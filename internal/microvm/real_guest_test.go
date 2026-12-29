//go:build linux || (darwin && cgo)

package microvm

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"golang.org/x/crypto/ssh"
)

func serviceTestIP(t *testing.T) net.IP {
	var ip net.IP
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ip = n.IP
			break
		}
	}
	if ip == nil {
		if os.Getenv("SSHVM_ACCESS_TEST") != "1" {
			t.Attr("fixture", "no-private-ipv4")
			t.Skip("no private IPv4 service fixture")
		}
		t.Fatal("service test requires a private IPv4 interface")
	}
	return ip
}

func TestRealGuestSessions(t *testing.T) {
	binary, kernel, image := os.Getenv("SSHVM_TEST_BINARY"), os.Getenv("SSHVM_TEST_KERNEL"), os.Getenv("SSHVM_TEST_IMAGE")
	if binary == "" && kernel == "" && image == "" {
		t.Skip("run make test-vm with VM_KERNEL and VM_IMAGE")
	}
	if binary == "" || kernel == "" || image == "" {
		t.Fatal("make test-vm requires a built executable, VM_KERNEL and VM_IMAGE")
	}
	// On macOS the entitlement belongs to the packaged executable.
	if runtime.GOOS == "linux" {
		if err := CheckBackend(); err != nil {
			t.Fatal(err)
		}
	}
	control, err := OpenKernel(kernel)
	if err != nil {
		t.Fatal(err)
	}
	control.Close()
	if _, err := os.Stat(binary); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	scratch := t.TempDir()
	fixture := realGuestImage(t, ctx, image, scratch)
	t.Run("broker-egress", func(t *testing.T) {
		ip := serviceTestIP(t)
		var hits atomic.Int32
		path := "/" + rand.Text()
		endpoint := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if host != ip.String() || r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			hits.Add(1)
			io.WriteString(w, "ready")
		}))
		endpoint.Listener.Close()
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip})
		if err != nil {
			t.Fatal("test service bind failed")
		}
		endpoint.Listener = localFixtureListener{listener, ip}
		endpoint.StartTLS()
		defer endpoint.Close()
		ca := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: endpoint.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		service := map[string]any{"id": "app", "guest_port": 9090, "address": endpoint.Listener.Addr().String(), "tls": map[string]string{"server_name": "example.com", "ca_file": ca}}
		policy := map[string]any{"login": []string{"reader"}, "connect": map[string][]string{"app": {"reader"}}}
		access := map[string]any{"sandbox": "build", "policy": map[string]any{"static": policy}, "services": []any{service}}
		command := "wget -q -T 5 -O - http://127.0.0.1:9090" + path
		for _, fail := range []bool{true, false} {
			dir := t.TempDir()
			script := command + " && exit 1\nexit 0"
			if fail {
				script = command + "; exit 1"
			}
			if err := os.WriteFile(filepath.Join(dir, "setup.sh"), []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			svc, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), 512, 768, 1, map[string]any{"access": access, "dotfiles": map[string]string{"directory": dir, "install": "setup.sh"}})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := net.DialTimeout("tcp", svc.address, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			client := svc.login(t, conn)
			if _, _, err := client.OpenChannel("sandbox-service-v1", ssh.Marshal(struct{ ID string }{"app"})); err == nil {
				t.Fatal("outer open accepted")
			}
			if fail {
				if _, err := realGuestCommand(client, command); err == nil || hits.Load() != 0 {
					t.Fatal("failed setup exposed service")
				}
				client.Close()
				continue
			}
			results := make(chan bool, 2)
			for range 2 {
				go func() { out, err := realGuestCommand(client, command); results <- err == nil && out == "ready" }()
			}
			if !<-results || !<-results || hits.Load() != 2 {
				t.Fatalf("first commands failed, hits %d", hits.Load())
			}
			client.Close()
		}
	})
	for _, disk := range []uint64{0, 512} {
		t.Run(fmt.Sprintf("broker-%d", disk), func(t *testing.T) {
			access := map[string]any{"sandbox": "build", "policy": map[string]any{"static": map[string]any{"login": []string{"reader"}}}}
			svc, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), disk, 768, 1, map[string]any{"access": access})
			if err != nil {
				t.Fatal(err)
			}
			client := svc.connect(t)
			checkRealGuest(t, client)
		})
	}
	for _, phase := range []string{"boot", "output"} {
		t.Run("broker-interrupt-"+phase, func(t *testing.T) {
			selected := fixture
			if phase == "boot" {
				ref, err := name.ParseReference(fixture)
				if err != nil {
					t.Fatal(err)
				}
				base, err := remote.Image(ref, remote.WithContext(ctx))
				if err != nil {
					t.Fatal(err)
				}
				selected = shellFixture(t, ctx, base, "", "#!/bin/busybox sh\nexec /bin/busybox sleep 15\n", 0755)
			}
			access := map[string]any{"sandbox": "build", "policy": map[string]any{"static": map[string]any{"login": []string{"reader"}}}}
			svc, err := launchService(t, ctx, binary, kernel, selected, t.TempDir(), 512, 768, 1, map[string]any{"access": access})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := net.DialTimeout("tcp", svc.address, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			client := svc.login(t, conn)
			g := observeWorker(t, svc, conn)
			deadline := time.Now().Add(5 * time.Second)
			if phase == "boot" {
				opened := make(chan error, 1)
				go func() { _, err := client.NewSession(); opened <- err }()
				select {
				case <-opened:
					t.Fatal("session finished before readiness")
				case <-time.After(100 * time.Millisecond):
				}
				client.Close()
				select {
				case err := <-opened:
					if err == nil {
						t.Fatal("opened before readiness")
					}
				case <-time.After(time.Second):
					t.Fatal("open survived disconnect")
				}
			} else {
				session, err := client.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				out, err := session.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				if err := session.Start("yes"); err != nil {
					t.Fatal(err)
				}
				if _, err := io.CopyN(io.Discard, out, 1<<20); err != nil {
					t.Fatal(err)
				}
				deadline = time.Now().Add(5 * time.Second)
				if err := terminateOwner(g.worker); err != nil {
					t.Fatal(err)
				}
				stopped := make(chan struct{})
				go func() { client.Wait(); close(stopped) }()
				select {
				case <-stopped:
				case <-time.After(time.Until(deadline)):
					t.Fatal("client survived worker loss")
				}
			}
			if err := g.assertTeardown(deadline, svc.stopObservedService); err != nil {
				t.Fatal(err)
			}
			next, err := dialReplacement(svc.address, deadline)
			if err != nil {
				t.Fatal(err)
			}
			svc.login(t, next).Close()
		})
	}
	for _, mode := range []string{"copy", "install", "timeout", "failure"} {
		t.Run("dotfiles-"+mode, func(t *testing.T) {
			dir := t.TempDir()
			script := "set -eu\ntest \"$(id -u)\" = 1000\ntest \"$PWD\" = \"$HOME/.dotfiles\"\necho private-output\necho run >> \"$HOME/marker\""
			opts := map[string]any{"directory": dir}
			if mode != "copy" {
				opts["install"] = "setup.sh"
			}
			if mode == "timeout" {
				opts["timeout"] = "200ms"
				script = "sleep 30 & wait"
			}
			if mode == "failure" {
				script = "echo private-output;exit 1"
			}
			for name, value := range map[string]string{"marker": "run", "setup.sh": script} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var disk uint64
			if mode == "install" {
				disk = 512
			}
			svc, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), disk, 768, 1, map[string]any{"shell": "/bin/ash", "dotfiles": opts})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := net.DialTimeout("tcp", svc.address, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			c := svc.login(t, conn)
			if mode == "timeout" || mode == "failure" {
				start := time.Now()
				for range 2 {
					if out, err := realGuestCommand(c, "echo unwanted"); err == nil || out != "" || time.Since(start) > 5*time.Second {
						t.Fatal(mode, out, err)
					}
				}
				if mode == "timeout" {
					done := make(chan error, 1)
					go func() { done <- c.Wait() }()
					select {
					case <-done:
					case <-time.After(5 * time.Second):
						t.Fatal("installer timeout kept transport alive")
					}
				}
				return
			}
			login, err := c.NewSession()
			if err != nil {
				t.Fatal(err)
			}
			defer login.Close()
			var output bytes.Buffer
			login.Stdout = &output
			login.Stdin = strings.NewReader("cat marker; exit\n")
			var wg sync.WaitGroup
			wg.Go(func() {
				out, err := realGuestCommand(c, "grep -q '/bin/ash$' /etc/passwd && cat marker")
				if err != nil || out != "run" {
					t.Errorf("setup %q: %v", out, err)
				}
			})
			err = login.Shell()
			if err == nil {
				err = login.Wait()
			}
			wg.Wait()
			if err != nil || strings.TrimSpace(output.String()) != "run" {
				t.Fatal(output.String(), err)
			}
		})
	}
	t.Run("dotfiles-offline", func(t *testing.T) {
		home, dir := t.TempDir(), t.TempDir()
		ref, err := name.ParseReference(fixture)
		if err != nil {
			t.Fatal(err)
		}
		base, err := resolveOCIImage(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		reg := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
		defer reg.Close()
		tag, err := name.NewTag(strings.TrimPrefix(reg.URL, "http://") + "/fixture:latest")
		if err != nil {
			t.Fatal(err)
		}
		if err = remote.Write(tag, base, remote.WithContext(ctx)); err != nil {
			t.Fatal(err)
		}
		for _, offline := range []bool{false, true} {
			t.Run(fmt.Sprintf("offline-%t", offline), func(t *testing.T) {
				if offline {
					reg.Close()
				}
				marker := fmt.Sprint(offline)
				if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(marker), 0600); err != nil {
					t.Fatal(err)
				}
				svc, err := launchService(t, ctx, binary, kernel, tag.Name(), home, 0, 768, 1, map[string]any{"offline": offline, "dotfiles": map[string]string{"directory": dir}})
				if err != nil {
					t.Fatal(err)
				}
				if got, err := realGuestCommand(svc.connect(t), "cat marker"); err != nil || got != marker {
					t.Fatal(got, err)
				}
			})
		}
	})
	t.Run("login-key-selection", func(t *testing.T) {
		user := guestTestSigner(t)
		key := filepath.Join(t.TempDir(), "login.pub")
		if err := os.WriteFile(key, ssh.MarshalAuthorizedKey(user.PublicKey()), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MICROVM.SSH_PUBLIC_KEY", key)
		replacement := ssh.MarshalAuthorizedKey(guestTestSigner(t).PublicKey())
		host, ref, ok := strings.Cut(fixture, "/")
		if !ok {
			t.Fatal("expected registry fixture")
		}
		var rotate sync.Once
		reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rotate.Do(func() {
				if err := os.WriteFile(key, replacement, 0600); err != nil {
					t.Error(err)
				}
			})
			http.Redirect(w, r, "http://"+host+r.URL.RequestURI(), http.StatusTemporaryRedirect)
		}))
		defer reg.Close()
		svc, err := startPackagedService(t, ctx, binary, kernel, strings.TrimPrefix(reg.URL, "http://")+"/"+ref, 0)
		if err != nil {
			t.Fatal(err)
		}
		svc.sshConfig.Auth = []ssh.AuthMethod{ssh.PublicKeys(user)}
		svc.connect(t)
	})
	incomplete := buildIncompletePackage(t, ctx, scratch)
	t.Run("missing-bootstrap", func(t *testing.T) {
		_, err := startPackagedService(t, ctx, incomplete, kernel, fixture, 0)
		if err == nil || !strings.Contains(err.Error(), "guest bootstrap is not embedded") {
			t.Fatalf("incomplete release: %v", err)
		}
	})
	for _, mode := range []struct {
		name string
		disk uint64
	}{{"ext4", 1024}, {"ram", 0}} {
		t.Run(mode.name, func(t *testing.T) {
			svc, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), mode.disk, 768, 2)
			if err != nil {
				t.Fatal(err)
			}
			client := svc.connect(t)
			t.Run("loopback", func(t *testing.T) {
				output, err := realGuestCommand(client, "set -e; test \"$(cat /etc/hostname)\" = \"$(hostname)\"; hostname -i; getent ahostsv4 localhost | grep -q ^127; ls /sys/class/net; /bin/sshvm-pty-probe loopback")
				if err != nil || output != "127.0.0.1\nlo\nL" {
					t.Fatalf("guest loopback: %q, %v", output, err)
				}
			})
			t.Run("descriptor-paths", func(t *testing.T) {
				session, err := client.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				session.Stdin = strings.NewReader("input\n")
				var output, diagnostic bytes.Buffer
				session.Stdout, session.Stderr = &output, &diagnostic
				err = session.Run(`set -e
printf 'file\n' > descriptor-test
exec 3<descriptor-test
cat /dev/fd/3 > /dev/stdout
cat /dev/stdin > /dev/stderr`)
				if err != nil || output.String() != "file\n" || diagnostic.String() != "input\n" {
					t.Fatalf("descriptor paths: stdout %q, stderr %q, error %v", &output, &diagnostic, err)
				}
			})
			t.Run("exit-signal", func(t *testing.T) { checkExitSignal(t, client) })
			checkRealGuest(t, client)
			checkTerminalDrain(t, client)
			if mode.disk == 0 {
				space, err := realGuestCommand(client, "stat -f -c '%S %b' .")
				var block, count uint64
				_, parseErr := fmt.Sscan(space, &block, &count)
				if err != nil || parseErr != nil || block*count != 384*mib {
					t.Fatalf("explicit RAM mount: %s, %v", space, err)
				}
			}
			t.Run("writable-root-isolation", func(t *testing.T) {
				checkWritableRootIsolation(t, client, svc.connect(t))
			})
		})
	}
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		t.Run("ordinary-ELF", func(t *testing.T) {
			_, err := startPackagedService(t, ctx, binary, binary, "127.0.0.1:1/unavailable", 0)
			if err == nil || !strings.Contains(err.Error(), "microvm.kernel.path") || !strings.Contains(err.Error(), "PVH") {
				t.Fatalf("kernel preflight: %v", err)
			}
		})
	}
	t.Run("archive-generation", func(t *testing.T) {
		for _, disk := range []uint64{0, 512} {
			t.Run(fmt.Sprint(disk), func(t *testing.T) {
				home := t.TempDir()
				s, err := launchService(t, ctx, binary, kernel, fixture, home, disk, 768, 2)
				if err != nil {
					t.Fatal(err)
				}
				paths, err := filepath.Glob(filepath.Join(fixtureHostCache(home), "rootfs-v3-*.tar"))
				if err != nil || len(paths) != 1 {
					t.Fatal("expected one cached root archive", err)
				}
				path := paths[0]
				replacement := filepath.Join(filepath.Dir(path), "replacement")
				for _, invalid := range [][]byte{bytes.Repeat([]byte{'x'}, 512), make([]byte, 512)} {
					if err := os.WriteFile(replacement, invalid, 0400); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(replacement, path); err != nil {
						t.Fatal(err)
					}
					if _, err := launchService(t, ctx, binary, kernel, fixture, home, disk, 768, 1); err == nil || !strings.Contains(err.Error(), "tar") {
						t.Fatalf("fresh service accepted replacement: %v", err)
					}
				}
				a := s.connect(t)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				b := s.connect(t)
				for _, c := range []*ssh.Client{a, b} {
					if out, err := realGuestCommand(c, "id -u"); err != nil || out != "1000" {
						t.Fatalf("selected filesystem: %q, %v", out, err)
					}
				}
			})
		}
	})
	t.Run("kernel-generation", func(t *testing.T) { testKernelGeneration(t, ctx, binary, kernel, fixture) })
	t.Run("cancel-storage", func(t *testing.T) { testCancelStorage(t, ctx, binary, kernel, fixture) })
	t.Run("cancel-identity-lock", func(t *testing.T) { testCancelIdentityLock(t, ctx, binary, kernel, fixture) })
	t.Run("read-only-identity", func(t *testing.T) { testReadOnlyIdentity(t, ctx, binary, kernel, fixture) })
	for _, interruption := range []string{"disconnect-capacity", "worker-loss"} {
		t.Run(interruption, func(t *testing.T) {
			s, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), 512, 0, 2)
			if err != nil {
				t.Fatal(err)
			}
			socket, guest := observeGuest(t, s)
			affected := s.authenticate(t, socket)
			healthy := s.connect(t)
			excess, err := net.DialTimeout("tcp", s.address, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer excess.Close()
			excess.SetReadDeadline(time.Now().Add(time.Second))
			var first [1]byte
			if n, err := excess.Read(first[:]); n != 0 || !(errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET)) {
				t.Fatalf("excess connection: read %d, %v", n, err)
			}
			if id, err := nativeBackend(ctx, *guest); err != nil || id != guest.backend {
				t.Fatal("native guest not present before disconnect", err)
			}
			started := time.Now()
			deadline := started.Add(5 * time.Second)
			if interruption == "worker-loss" {
				if err := terminateOwner(guest.worker); err != nil {
					t.Fatal(err)
				}
			} else {
				affected.Close()
			}
			if err := guest.assertTeardown(deadline, s.stopObservedService); err != nil {
				t.Fatal(err)
			}
			reaped := time.Since(started)
			replacement, err := dialReplacement(s.address, deadline)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("released worker, native VM and state in %s; replacement banner in %s",
				reaped.Round(time.Millisecond), time.Since(started).Round(time.Millisecond))
			s.authenticate(t, replacement)
			if out, err := realGuestCommand(healthy, "echo alive"); err != nil || out != "alive" {
				t.Fatalf("healthy transport: %s %v", out, err)
			}
		})
	}
	t.Run("archive-lifetime", func(t *testing.T) {
		testArchiveLifetime(t, ctx, binary, kernel, fixture)
	})

	t.Run("final-paths", func(t *testing.T) { testGuestFinalPaths(t, ctx, binary, kernel, fixture) })
	t.Run("directory-fanout", func(t *testing.T) { testDirectoryFanout(t, ctx, binary, kernel, fixture) })
	t.Run("ext4-links", func(t *testing.T) { testGuestExt4Links(t, ctx, binary, kernel, fixture) })
	t.Run("ram-capacity", func(t *testing.T) {
		testRAMCapacity(t, ctx, binary, kernel, fixture)
	})

	t.Run("shell-readiness", func(t *testing.T) {
		ref, err := name.ParseReference(fixture)
		if err != nil {
			t.Fatal(err)
		}
		base, err := remote.Image(ref, remote.WithContext(ctx))
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, target, script string
			mode                 int64
			valid                bool
		}{
			{"relative", "busybox", "", 0777, true}, {"absolute", "/bin/busybox", "", 0777, true},
			{"dangling", "absent", "", 0777, false}, {"cycle", "sh", "", 0777, false},
			{"missing-interpreter", "", "#!/missing-interpreter\n", 0755, false},
			{"denied", "", "#!/bin/busybox sh\nexit 0\n", 0700, false},
			{"stalled", "", "#!/bin/busybox sh\nsleep 15 & wait\n", 0755, false},
			{"always-success", "", "#!/bin/busybox sh\nexit 0\n", 0755, false},
			{"wrong-marker", "", "#!/bin/busybox sh\nprintf wrong\nexit 37\n", 0755, false},
			{"wrong-status", "", "#!/bin/busybox sh\nprintf sshvm-ready\nexit 0\n", 0755, false},
			{"excess-output", "", "#!/bin/busybox sh\nprintf sshvm-ready-extra\nexit 37\n", 0755, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reference := shellFixture(t, ctx, base, tc.target, tc.script, tc.mode)
				for _, disk := range []uint64{0, 512} {
					svc, err := startPackagedService(t, ctx, binary, kernel, reference, disk)
					if err != nil {
						t.Fatal(err)
					}
					if tc.valid {
						client := svc.connect(t)
						out, err := realGuestCommand(client, "id -u")
						client.Close()
						if err != nil || out != "1000" {
							t.Fatalf("login account command: %q, %v", out, err)
						}
						continue
					}
					for attempt := 1; attempt <= 2; attempt++ {
						conn, err := net.DialTimeout("tcp", svc.address, time.Second)
						if err != nil {
							t.Fatal(err)
						}
						conn.SetDeadline(time.Now().Add(12 * time.Second))
						transport, _, _, err := ssh.NewClientConn(conn, svc.address, svc.sshConfig)
						conn.Close()
						if err == nil {
							transport.Close()
							t.Fatal("unusable shell authenticated")
						}
						deadline := time.Now().Add(time.Second)
						for {
							b, _ := os.ReadFile(svc.logPath)
							if strings.Count(string(b), "OCI image has no usable /bin/sh") >= attempt {
								break
							}
							if time.Now().After(deadline) {
								t.Fatalf("missing shell failure: %s", b)
							}
							time.Sleep(20 * time.Millisecond)
						}
					}
				}
			})
		}
	})
}

func shellFixture(t *testing.T, ctx context.Context, base v1.Image, target, script string, mode int64) string {
	t.Helper()
	var raw bytes.Buffer
	w := tar.NewWriter(&raw)
	h := tar.Header{Name: "bin/sh", Mode: mode, Size: int64(len(script))}
	if target != "" {
		h.Typeflag = tar.TypeSymlink
		h.Linkname = target
	}
	if err := w.WriteHeader(&h); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, script); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := tarball.LayerFromReader(&raw)
	if err != nil {
		t.Fatal(err)
	}
	img, err := mutate.AppendLayers(base, l)
	if err != nil {
		t.Fatal(err)
	}
	return publishGuestImage(t, ctx, img)
}

func testArchiveLifetime(t *testing.T, ctx context.Context, binary, kernel, image string) {
	home := t.TempDir()
	start := func(t *testing.T, disk uint64, slots int) *packagedService {
		t.Helper()
		s, err := launchService(t, ctx, binary, kernel, image, home, disk, 0, slots)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	survivor := start(t, 0, 2)
	// Admit both workers before either SSH handshake waits for boot.
	socket := func(t *testing.T, s *packagedService) net.Conn {
		c, err := net.DialTimeout("tcp", s.address, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	first, second := socket(t, survivor), socket(t, survivor)
	active := survivor.authenticate(t, first)
	peer := survivor.authenticate(t, second)
	peer.Close()
	t.Run("launch-handoff", func(t *testing.T) {
		archives, err := filepath.Glob(filepath.Join(fixtureHostCache(home), "rootfs-v3-*.tar"))
		if err != nil || len(archives) != 1 {
			t.Fatal("expected one shared canonical archive", err)
		}
		checkWorkerHandoff(t, archives[0], func(t *testing.T) {
			if out, err := realGuestCommand(active, "echo alive"); err != nil || out != "alive" {
				t.Fatal("independent guest failed", err)
			}
		})
	})
	for _, phase := range []string{"idle", "boot", "relay", "interrupted-authentication"} {
		t.Run(phase, func(t *testing.T) {
			selected := image
			if phase == "boot" {
				ref, err := name.ParseReference(image)
				if err != nil {
					t.Fatal(err)
				}
				base, err := remote.Image(ref, remote.WithContext(ctx))
				if err != nil {
					t.Fatal(err)
				}
				// Hold the guest's mandatory shell probe so it cannot announce SSH readiness.
				selected = shellFixture(t, ctx, base, "", "#!/bin/busybox sh\nexec /bin/busybox sleep 15\n", 0755)
			}
			s, err := launchService(t, ctx, binary, kernel, selected, home, 512, 0, 1)
			if err != nil {
				t.Fatal(err)
			}
			s.sshConfig.HostKeyCallback = survivor.sshConfig.HostKeyCallback
			var guest *observedGuest
			if phase != "idle" {
				var conn net.Conn
				conn, guest = observeGuest(t, s)
				switch phase {
				case "relay":
					client := s.authenticate(t, conn)
					if out, err := realGuestCommand(client, "echo connected"); err != nil || out != "connected" {
						t.Fatalf("relay command: %s %v", out, err)
					}
				case "interrupted-authentication":
					config := *s.sshConfig
					config.HostKeyCallback = func(string, net.Addr, ssh.PublicKey) error { return errors.New("test interrupted authentication") }
					conn.SetDeadline(time.Now().Add(8 * time.Second))
					transport, _, _, err := ssh.NewClientConn(conn, s.address, &config)
					if err == nil {
						transport.Close()
						t.Fatal("interrupted login authenticated")
					}
					if !strings.Contains(err.Error(), "test interrupted authentication") {
						t.Fatalf("unexpected authentication error: %v", err)
					}
					conn.Close()
					if err := guest.assertTeardown(time.Now().Add(5*time.Second), s.stopObservedService); err != nil {
						t.Fatal(err)
					}
				}
			}
			if phase != "interrupted-authentication" {
				if guest != nil {
					id, err := nativeBackend(ctx, *guest)
					if err != nil || id != guest.backend {
						t.Fatal("native VM exited before interruption", err)
					}
				}
				interrupted := time.Now()
				deadline := interrupted.Add(5 * time.Second)
				if err := s.cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				s.killed = true
				if guest != nil {
					if err := guest.assertTeardown(deadline, s.stopObservedService); err != nil {
						t.Fatal(err)
					}
					t.Logf("worker, native VM owner and state released in %s", time.Since(interrupted).Round(time.Millisecond))
				}
			}
			files, err := os.ReadDir(s.scratch)
			if err != nil || len(files) != 0 {
				t.Fatalf("crashed service left %d temporary names: %v", len(files), err)
			}
			if out, err := realGuestCommand(active, "echo alive"); err != nil || out != "alive" {
				t.Fatalf("surviving guest: %s %v", out, err)
			}
		})
	}
	survivor.connect(t)
	restarted := start(t, 512, 1)
	restarted.sshConfig.HostKeyCallback = survivor.sshConfig.HostKeyCallback
	restarted.connect(t)
}

func testRAMCapacity(t *testing.T, ctx context.Context, binary, kernel, fixture string) {
	ref, err := name.ParseReference(fixture)
	if err != nil {
		t.Fatal(err)
	}
	base, err := remote.Image(ref, remote.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		count, size int
	}{
		{"empty", 65000, 0}, {"small", 65536, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw bytes.Buffer
			w := tar.NewWriter(&raw)
			for i := range tc.count {
				if err := w.WriteHeader(&tar.Header{Name: fmt.Sprintf("dense/%d", i), Mode: 0644, Size: int64(tc.size)}); err != nil {
					t.Fatal(err)
				}
				if tc.size > 0 {
					if _, err := w.Write([]byte{'x'}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			layer, err := tarball.LayerFromReader(&raw)
			if err != nil {
				t.Fatal(err)
			}
			img, err := mutate.AppendLayers(base, layer)
			if err != nil {
				t.Fatal(err)
			}
			image := publishGuestImage(t, ctx, img)
			home := t.TempDir()
			if tc.size > 0 {
				var cold string
				for range 2 {
					_, err := launchService(t, ctx, binary, kernel, image, home, 0, 512, 1)
					if err == nil {
						t.Fatal("insufficient memory admitted")
					}
					_, reason, ok := strings.Cut(err.Error(), "microvm.memory_mib 512 needs at least ")
					if !ok || (cold != "" && reason != cold) {
						t.Fatalf("RAM admission: %v", err)
					}
					cold = reason
				}
			}
			svc, err := launchService(t, ctx, binary, kernel, image, home, 0, 0, 1)
			if err != nil {
				t.Fatal(err)
			}
			c := svc.connect(t)
			output, err := realGuestCommand(c, "set -e; touch capacity-test; find /dense -type f | wc -l; stat -f -c '%S %b %a %c %d' .; cat /proc/cmdline")
			if err != nil {
				t.Fatalf("inspect tmpfs: %v %s", err, output)
			}
			var count, blockSize, blocks, available, inodes, free uint64
			if _, err := fmt.Sscan(output, &count, &blockSize, &blocks, &available, &inodes, &free); err != nil {
				t.Fatal(err)
			}
			if count != uint64(tc.count) || free < 512 || available*blockSize < 16*mib ||
				!strings.Contains(output, fmt.Sprintf("sshvm.tmpfs_mib=%d ", blocks*blockSize/mib)) ||
				!strings.Contains(output, fmt.Sprintf("sshvm.tmpfs_inodes=%d", inodes)) {
				t.Fatalf("unexpected guest capacity: %s", output)
			}
			t.Logf("tmpfs %d MiB, %d blocks of %d bytes, %d inode slots, %d free", blocks*blockSize/mib, blocks, blockSize, inodes, free)
		})
	}
}

func buildIncompletePackage(t *testing.T, ctx context.Context, dir string) string {
	t.Helper()
	binary := filepath.Join(dir, "missing-bootstrap")
	cmd := fixtureCommand(ctx, "go", "build", "-o", binary, ".")
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build negative control: %s: %v", out, err)
	}
	if runtime.GOOS == "darwin" {
		cmd = fixtureCommand(ctx, "codesign", "--force", "--sign", "-", "--entitlements", "../../virtualization.entitlements", binary)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sign negative control: %s: %v", out, err)
		}
	}
	return binary
}

func writeFixtureJSON(t *testing.T, path string, value any) {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

type packagedService struct {
	address   string
	sshConfig *ssh.ClientConfig
	logPath   string
	cmd       *exec.Cmd
	scratch   string
	done      <-chan struct{}
	killed    bool
}

func fixtureHostCache(home string) string {
	cache := filepath.Join(home, ".cache")
	if runtime.GOOS == "darwin" {
		cache = filepath.Join(home, "Library", "Caches")
	}
	return filepath.Join(cache, "ssh-container-on-demand")
}

func fixtureIdentityDir(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "ssh-sandbox")
	}
	return filepath.Join(home, ".config", "ssh-sandbox")
}

func testReadOnlyIdentity(t *testing.T, ctx context.Context, binary, kernel, image string) {
	home := t.TempDir()
	cache := fixtureHostCache(home)
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	var key bytes.Buffer
	if err := generateHostKey(&key); err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(key.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	expected := ssh.FixedHostKey(signer.PublicKey())
	if err := os.WriteFile(filepath.Join(cache, canonicalKey), key.Bytes(), 0400); err != nil {
		t.Fatal(err)
	}
	t.Run("prewarm", func(t *testing.T) {
		if _, err := launchService(t, ctx, binary, kernel, image, home, 0, 768, 1); err != nil {
			t.Fatal(err)
		}
	})
	identity := fixtureIdentityDir(home)
	lock := filepath.Join(identity, ".host-key.lock")
	if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	// An optional launcher can additionally mount this fixture cache read-only.
	if wrapper := os.Getenv("SSHVM_TEST_READONLY_SERVICE"); wrapper != "" {
		binary = wrapper
	}
	for _, tc := range []string{"no-lock", "read-only-lock"} {
		t.Run(tc, func(t *testing.T) {
			if tc == "read-only-lock" {
				if err := os.WriteFile(lock, nil, 0400); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(cache, 0500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(cache, 0700) })
			if err := os.Chmod(identity, 0500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(identity, 0700) })
			keysBefore := cacheSnapshot(t, identity)
			before := cacheSnapshot(t, cache)
			t.Run("serve", func(t *testing.T) {
				svc, err := launchService(t, ctx, binary, kernel, image, home, 0, 768, 1)
				if err != nil {
					t.Fatal(err)
				}
				svc.sshConfig.HostKeyCallback = expected
				svc.connect(t)
			})
			if !maps.Equal(keysBefore, cacheSnapshot(t, identity)) || !maps.Equal(before, cacheSnapshot(t, cache)) {
				t.Fatal("starting with a warm cache changed its entries")
			}
		})
	}
}

func startPackagedService(t *testing.T, ctx context.Context, binary, kernel, image string, disk uint64) (*packagedService, error) {
	t.Helper()
	return launchService(t, ctx, binary, kernel, image, t.TempDir(), disk, 0, 1)
}

func launchService(t *testing.T, ctx context.Context, binary, kernel, image, home string, disk, memory uint64, slots int, settings ...map[string]any) (*packagedService, error) {
	t.Helper()
	return launchPrepared(t, ctx, binary, kernel, image, home, disk, memory, slots, nil, settings...)
}

func fixtureCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	// Ordinary VM tests supply their own login key and cgroup launcher settings.
	if os.Getenv("SSHVM_ACCESS_TEST") != "1" {
		return cmd
	}
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	if name == "go" || name == "codesign" {
		for _, k := range []string{"HOME", "TMPDIR", "GOPATH", "GOROOT", "GOCACHE", "GOMODCACHE", "GOENV", "GOWORK", "CGO_ENABLED", "SDKROOT", "GOARCH", "GOOS"} {
			if v, ok := os.LookupEnv(k); ok {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
	}
	return cmd
}

func launchPrepared(t *testing.T, ctx context.Context, binary, kernel, image, home string, disk, memory uint64, slots int, prepare func(*exec.Cmd, string, string), settings ...map[string]any) (*packagedService, error) {
	t.Helper()
	scratch := t.TempDir()
	configDir := t.TempDir()
	hostDir := fixtureHostCache(home)
	cache := filepath.Dir(hostDir)
	if err := os.MkdirAll(hostDir, 0700); err != nil {
		t.Fatal(err)
	}
	user := guestTestSigner(t)
	keyPath := filepath.Join(configDir, "authorized.pub")
	if err := os.WriteFile(keyPath, ssh.MarshalAuthorizedKey(user.PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(configDir, "config.json")
	vm := map[string]any{"kernel": map[string]string{"path": kernel}, "image": image, "ssh_public_key": keyPath, "disk_size_mib": disk, "memory_mib": memory}
	for _, opts := range settings {
		maps.Copy(vm, opts)
	}
	identityDir := fixtureIdentityDir(home)
	if access, ok := vm["access"].(map[string]any); ok {
		delete(vm, "ssh_public_key")
		access = maps.Clone(access)
		vm["access"] = access
		extra, _ := access["principals"].([]map[string]string)
		access["principals"] = append([]map[string]string{{"id": "reader", "public_key": keyPath}}, extra...)
		identityDir += "-access"
	}
	writeFixtureJSON(t, config, map[string]any{"microvm": vm})
	cmd := fixtureCommand(ctx, binary, "--config", config, "serve", "--listen", "127.0.0.1:0", "--boot-timeout", "90s", "--max-connections", strconv.Itoa(slots))
	cmd.Env = append(cmd.Environ(), "HOME="+home, "XDG_CACHE_HOME="+cache, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "TMPDIR="+scratch, "DOCKER_CONFIG="+home)
	if prepare != nil {
		prepare(cmd, config, identityDir)
	}
	logPath := filepath.Join(configDir, "service.log")
	logs, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logs, logs
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Start()
	logs.Close()
	if err != nil {
		return nil, err
	}
	done := make(chan struct{})
	var exitErr error
	go func() { exitErr = cmd.Wait(); close(done) }()
	starting := true
	svc := &packagedService{done: done, logPath: logPath, cmd: cmd, scratch: scratch, sshConfig: &ssh.ClientConfig{User: "shell", Auth: []ssh.AuthMethod{ssh.PublicKeys(user)}}}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("service teardown timed out")
		}
		if !starting && exitErr != nil && !svc.killed {
			t.Errorf("service shutdown: %v", exitErr)
		}
		files, err := os.ReadDir(scratch)
		if err != nil || len(files) != 0 {
			t.Errorf("service scratch after shutdown: %v, %v", files, err)
		}
	})
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		logs, err := os.ReadFile(logPath)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(logs), "\n") {
			if _, addr, ok := strings.Cut(line, "listening for SSH connections on "); ok {
				host, err := os.ReadFile(filepath.Join(identityDir, canonicalKey))
				if err != nil {
					return nil, err
				}
				signer, err := ssh.ParsePrivateKey(host)
				if err != nil {
					return nil, err
				}
				svc.sshConfig.HostKeyCallback = ssh.FixedHostKey(signer.PublicKey())
				starting = false
				svc.address = addr
				return svc, nil
			}
		}
		select {
		case <-done:
			logs, _ = os.ReadFile(logPath)
			return nil, fmt.Errorf("service startup: %v: %s", exitErr, logs)
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("service listen timeout: %s", logs)
		case <-tick.C:
		}
	}
}

func guestTestSigner(t *testing.T) ssh.Signer {
	t.Helper()
	b, err := stableHostKey(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	user, err := ssh.ParsePrivateKey(b)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// Worker state can disappear just before Serve releases the connection slot.
func dialReplacement(address string, deadline time.Time) (net.Conn, error) {
	dialer := net.Dialer{Deadline: deadline}
	for time.Now().Before(deadline) {
		conn, err := dialer.Dial("tcp", address)
		if err != nil {
			return nil, err
		}
		if err := conn.SetReadDeadline(deadline); err != nil {
			conn.Close()
			return nil, err
		}
		reader := bufio.NewReader(conn)
		prefix, err := reader.Peek(4)
		if err == nil && string(prefix) == "SSH-" {
			return &readerConn{Conn: conn, reader: reader}, nil
		}
		conn.Close()
		if len(prefix) != 0 || !(errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET)) {
			return nil, fmt.Errorf("replacement guest banner %q: %v", prefix, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, errors.New("replacement guest was not admitted before the teardown deadline")
}

func TestDialReplacement(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for _, banner := range []string{"", "SSH-test\r\n", "SS"} {
			c, err := l.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, banner)
			c.Close()
		}
	}()
	addr := l.Addr().String()
	deadline := time.Now().Add(3 * time.Second)
	c, err := dialReplacement(addr, deadline)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if line, err := bufio.NewReader(c).ReadString('\n'); err != nil || line != "SSH-test\r\n" {
		t.Fatalf("banner %q: %v", line, err)
	}
	if _, err := dialReplacement(addr, deadline); err == nil || !strings.Contains(err.Error(), "replacement guest banner") {
		t.Fatalf("partial banner: %v", err)
	}
}

func (s *packagedService) connect(t *testing.T) *ssh.Client {
	t.Helper()
	conn, err := net.DialTimeout("tcp", s.address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return s.authenticate(t, conn)
}

func (s *packagedService) login(t *testing.T, conn net.Conn) *ssh.Client {
	t.Helper()
	t.Cleanup(func() { conn.Close() })
	limit := 100 * time.Second
	if os.Getenv("SSHVM_ACCESS_TEST") == "1" {
		limit = 3 * time.Minute
	}
	if err := conn.SetDeadline(time.Now().Add(limit)); err != nil {
		t.Fatal(err)
	}
	transport, ch, reqs, err := ssh.NewClientConn(conn, s.address, s.sshConfig)
	if err != nil {
		logs, _ := os.ReadFile(s.logPath)
		t.Fatalf("SSH authentication: %v; %s", err, logs)
	}
	client := ssh.NewClient(transport, ch, reqs)
	t.Cleanup(func() { client.Close() })
	return client
}
func (s *packagedService) authenticate(t *testing.T, conn net.Conn) *ssh.Client {
	t.Helper()
	client := s.login(t, conn)
	hostname, err := realGuestCommand(client, "hostname")
	suffix := hostname[strings.LastIndex(hostname, "-")+1:]
	if _, parseErr := strconv.ParseUint(suffix, 10, 32); err != nil || parseErr != nil {
		t.Fatalf("guest hostname %q: %v", hostname, err)
	}
	state := filepath.Join("/tmp", stateDirPrefix+suffix)
	if _, err := os.Stat(state); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.Close()
		deadline := time.Now().Add(6 * time.Second)
		for {
			_, err := os.Stat(state)
			if errors.Is(err, os.ErrNotExist) {
				return
			}
			if err != nil || time.Now().After(deadline) {
				t.Errorf("worker state survived disconnect: %v", err)
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	})
	return client
}

func TestPrivateAcceptanceFixture(t *testing.T) {
	password := rand.Text()
	h := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "reader" || pass != password {
			w.Header().Set("WWW-Authenticate", `Basic realm="fixture"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	repo, err := name.NewRepository(host + "/fixture")
	if err != nil {
		t.Fatal(err)
	}
	base, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{Architecture: runtime.GOARCH, OS: "linux", RootFS: v1.RootFS{Type: "layers"}})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := base.Digest()
	if err != nil {
		t.Fatal(err)
	}
	ref := repo.Digest(digest.String())
	if err := remote.Write(ref, base, remote.WithAuth(&authn.Basic{Username: "reader", Password: password})); err != nil {
		t.Fatal(err)
	}
	config := t.TempDir()
	t.Setenv("DOCKER_CONFIG", config)
	configPath := filepath.Join(config, "config.json")
	writeFixtureJSON(t, configPath, map[string]any{"auths": map[string]any{}})
	if _, err := resolveOCIImage(t.Context(), ref); err == nil {
		t.Fatal("private base accepted without credentials")
	}
	auth := base64.StdEncoding.EncodeToString([]byte("reader:" + password))
	writeFixtureJSON(t, configPath, map[string]any{"auths": map[string]any{host: map[string]string{"auth": auth}}})
	if fixture := realGuestImage(t, t.Context(), ref.Name(), t.TempDir()); fixture == ref.Name() {
		t.Fatal("expected a derived fixture")
	}
}

func realGuestImage(t *testing.T, ctx context.Context, reference, scratch string) string {
	t.Helper()
	ref, err := name.ParseReference(reference)
	if err != nil {
		t.Fatal(err)
	}
	image, err := resolveOCIImage(ctx, ref)
	if err != nil {
		t.Fatalf("load VM_IMAGE: %v", err)
	}
	probe := filepath.Join(scratch, "pty-probe")
	build := fixtureCommand(ctx, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", probe, "./testdata/ptyprobe")
	build.Env = append(build.Environ(), "GOOS=linux", "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build nested PTY probe: %v\n%s", err, output)
	}
	program, err := os.ReadFile(probe)
	if err != nil {
		t.Fatal(err)
	}
	var fixture bytes.Buffer
	writer := tar.NewWriter(&fixture)
	for _, entry := range []struct {
		header tar.Header
		data   []byte
	}{
		{tar.Header{Name: "var/work", Typeflag: tar.TypeDir, Mode: 0755, ModTime: time.Unix(946684801, 0)}, nil},
		{tar.Header{Name: "var/work/only", Mode: 0644}, nil},
		{tar.Header{Name: "var/old", Mode: 0644}, nil},
		{tar.Header{Name: "tmp", Typeflag: tar.TypeDir, Mode: 01777}, nil},
		{tar.Header{Name: "bin/sshvm-pty-probe", Mode: 0755}, program},
		{tar.Header{Name: "var/sshvm-owner", Mode: 0640, ModTime: time.Unix(946684800, 0), Uid: 123, Gid: 456}, []byte("owned\n")},
	} {
		entry.header.Size = int64(len(entry.data))
		if err := writer.WriteHeader(&entry.header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	layer, err := tarball.LayerFromReader(&fixture)
	if err != nil {
		t.Fatal(err)
	}
	image, err = mutate.AppendLayers(image, layer)
	if err != nil {
		t.Fatal(err)
	}
	upper := testLayer(t, tar.Header{Name: "var/work/.wh.only"}, tar.Header{Name: "var/old", Typeflag: tar.TypeSymlink, Linkname: "sshvm-owner"})
	image, err = mutate.AppendLayers(image, upper)
	if err != nil {
		t.Fatal(err)
	}
	return publishGuestImage(t, ctx, image)
}

func publishGuestImage(t *testing.T, ctx context.Context, image v1.Image) string {
	t.Helper()
	srv := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(srv.Close)
	repo, err := name.NewRepository(strings.TrimPrefix(srv.URL, "http://") + "/fixture")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := image.Digest()
	if err != nil {
		t.Fatal(err)
	}
	dest := repo.Digest(digest.String())
	if err := remote.Write(dest, image, remote.WithContext(ctx)); err != nil {
		t.Fatal(err)
	}
	return dest.Name()
}

func realGuestCommand(client *ssh.Client, command string) (string, error) {
	output, err := realGuestOutput(client, command)
	return strings.TrimSpace(string(output)), err
}

func realGuestOutput(client *ssh.Client, command string) ([]byte, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return session.CombinedOutput(command)
}

func checkWritableRootIsolation(t *testing.T, a, b *ssh.Client) {
	t.Helper()
	marker := fmt.Sprintf("isolation-%d", time.Now().UnixNano())
	check := func(client *ssh.Client, command, want string) {
		t.Helper()
		channel, err := client.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		defer channel.Close()
		out, err := channel.CombinedOutput(command)
		if err != nil || string(out) != want {
			t.Fatalf("command %q returned %q, want %q, error %v", command, out, want, err)
		}
	}
	home := "cd /home/shell && test \"$(id -u)\" = 1000 && "
	shm := "/dev/shm/" + marker
	check(a, "stat -c '%a %u %g' /dev/shm; stat -f -c %T /dev/shm", "1777 0 0\ntmpfs\n")
	check(a, "set -- $(stat -f -c '%S %b' /dev/shm); test \"$(($1 * $2))\" -eq 67108864", "")
	check(a, "printf shared > "+shm, "")
	check(b, "test ! -e "+shm, "")
	check(a, "cat "+shm+" && rm "+shm, "shared")
	read := home + "cat " + marker
	check(a, home+"printf first > "+marker, "")
	check(a, read, "first")
	check(b, home+"touch "+marker+".probe && test ! -e "+marker+" && test ! -L "+marker, "")
	check(b, home+"printf second > "+marker, "")
	check(a, read, "first")
	check(b, read, "second")
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	check(b, read, "second")
}

func checkExitSignal(t *testing.T, client *ssh.Client) {
	for _, tc := range []struct {
		name, command, signal string
		status                int
	}{
		{"terminated", "kill -TERM $$", "TERM", 143},
		{"normal", "exit 1", "", 1},
	} {
		for _, terminal := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/pty-%t", tc.name, terminal), func(t *testing.T) {
				session, err := client.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				if terminal {
					if err := session.RequestPty("xterm", 24, 80, nil); err != nil {
						t.Fatal(err)
					}
				}
				var stderr bytes.Buffer
				session.Stderr = &stderr
				output, err := session.Output("printf done; " + tc.command)
				var exit *ssh.ExitError
				if !errors.As(err, &exit) || exit.Signal() != tc.signal || exit.ExitStatus() != tc.status || string(output) != "done" || stderr.Len() != 0 {
					t.Fatalf("stdout %q, stderr %q, termination %v", output, stderr.String(), err)
				}
			})
		}
	}
}

func checkRealGuest(t *testing.T, client *ssh.Client) {
	t.Helper()
	for _, code := range []int{0, 23} {
		started := time.Now()
		result, err := realGuestCommand(client, fmt.Sprintf("echo marker; sleep 8 & exit %d", code))
		var exit *ssh.ExitError
		if result != "marker" || (code == 0 && err != nil) || (code != 0 && (!errors.As(err, &exit) || exit.ExitStatus() != code)) || time.Since(started) > 5*time.Second {
			t.Fatalf("foreground status %d with inherited pipes: %q, %v", code, result, err)
		}
	}
	eof, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	eof.Stdin = strings.NewReader("input")
	copied, err := eof.Output("cat; exit 17")
	eof.Close()
	var eofStatus *ssh.ExitError
	if string(copied) != "input" || !errors.As(err, &eofStatus) || eofStatus.ExitStatus() != 17 {
		t.Fatalf("stdin EOF: %q, %v", copied, err)
	}

	output, err := realGuestCommand(client, "set -e; test -d /var/work; test ! -e /var/work/only; test \"$(readlink /var/old)\" = sshvm-owner; id -u; id -g; pwd; touch smoke; test ! -w /bin/sshvm-pty-probe; stat -c '%u:%g %a' /bin/sshvm-pty-probe /tmp /var/sshvm-owner")
	if err != nil || output != "1000\n1000\n/home/shell\n0:0 755\n0:0 1777\n123:456 640" {
		t.Fatalf("guest identity and filesystem metadata = %q, %v", output, err)
	}
	times, err := realGuestCommand(client, "stat -c %Y /var/sshvm-owner /var/work")
	if err != nil || times != "946684800\n946684801" {
		t.Fatalf("image modification times = %q, %v", times, err)
	}
	terminal, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	if err := terminal.RequestPty("xterm", 24, 80, nil); err != nil {
		t.Fatal(err)
	}
	out, err := terminal.CombinedOutput("/bin/sshvm-pty-probe")
	if err != nil || strings.TrimSpace(string(out)) != "nested PTY passed" {
		t.Fatalf("nested terminal I/O: %q, %v", out, err)
	}
	foreground, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer foreground.Close()
	stdout, err := foreground.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := foreground.Start("echo $$; exec sleep 15"); err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err := fmt.Fscanln(stdout, &pid); err != nil || pid < 2 {
		t.Fatalf("read foreground process identity: %d, %v", pid, err)
	}
	if err := foreground.Close(); err != nil {
		t.Fatal(err)
	}
	orphan, err := realGuestCommand(client, "sleep 0.15 </dev/null >/dev/null 2>&1 & echo $!")
	orphanID, parseErr := strconv.Atoi(orphan)
	if err != nil || parseErr != nil || orphanID < 2 {
		t.Fatalf("launch adopted child: %q, %v", orphan, err)
	}
	wait := fmt.Sprintf("for i in 1 2 3 4 5 6 7 8 9 10; do test ! -e /proc/%d && test ! -e /proc/%d && { echo clean; exit 23; }; sleep 0.1; done; exit 1", pid, orphanID)
	result, err := realGuestCommand(client, wait)
	var exit *ssh.ExitError
	if !errors.As(err, &exit) || exit.ExitStatus() != 23 || result != "clean" {
		t.Fatalf("foreground and adopted process cleanup from a sibling channel: %q, %v", result, err)
	}
}

func testKernelGeneration(t *testing.T, ctx context.Context, exe, kernel, image string) {
	data, err := os.ReadFile(kernel)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"current", "legacy"} {
		if mode == "legacy" && runtime.GOARCH != "arm64" {
			continue
		}
		t.Run(mode, func(t *testing.T) {
			if mode == "legacy" {
				// The legacy ARM64 Image header has a zero runtime image size.
				binary.LittleEndian.PutUint64(data[8:16], 0x80000)
				clear(data[16:32])
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "kernel")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "legacy" && runtime.GOOS == "darwin" {
				control, err := OpenKernel(path)
				if err != nil {
					t.Fatal(err)
				}
				defer control.Close()
				if page, err := guestPageSize(control); err != nil || page != 65536 {
					t.Fatalf("legacy kernel page size = %d, error = %v", page, err)
				}
				t.Skip("Apple’s native loader rejects this zero-image-size fixture after successful preflight")
			}
			svc, err := launchService(t, ctx, exe, path, image, t.TempDir(), 0, 768, 3)
			if err != nil {
				t.Fatal(err)
			}
			replacement := filepath.Join(dir, "replacement")
			if err := os.WriteFile(replacement, []byte("invalid replacement"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(replacement, path); err != nil {
				t.Fatal(err)
			}
			var clients []net.Conn
			for range 2 {
				conn, err := net.DialTimeout("tcp", svc.address, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { conn.Close() })
				clients = append(clients, conn)
			}
			for _, conn := range clients {
				svc.authenticate(t, conn)
			}
			if _, err := startPackagedService(t, ctx, exe, path, "127.0.0.1:1/unavailable", 0); err == nil || !strings.Contains(err.Error(), "microvm.kernel.path") {
				t.Fatalf("restarted with replaced kernel: %v", err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			svc.connect(t)
			if _, err := startPackagedService(t, ctx, exe, path, "127.0.0.1:1/unavailable", 0); err == nil || !strings.Contains(err.Error(), "microvm.kernel.path") {
				t.Fatalf("restarted with missing kernel: %v", err)
			}
		})
	}
}

func testCancelStorage(t *testing.T, ctx context.Context, binary, kernel, image string) {
	home := t.TempDir()
	first, err := launchService(t, ctx, binary, kernel, image, home, 512, 768, 1)
	if err != nil {
		t.Fatal(err)
	}
	archives, err := filepath.Glob(filepath.Join(fixtureHostCache(home), "rootfs-v3-*.tar"))
	if err != nil || len(archives) != 1 {
		t.Fatal("cache prewarm", err)
	}
	f, err := os.CreateTemp(home, "archive")
	if err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(f)
	for i := range 40000 {
		if err := w.WriteHeader(&tar.Header{Name: fmt.Sprintf("d/%d", i), Typeflag: tar.TypeDir, Mode: 0755}); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.Name(), archives[0]); err != nil {
		t.Fatal(err)
	}
	childCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	worker := exec.CommandContext(childCtx, binary, first.cmd.Args[1:]...)
	worker.Env = first.cmd.Env
	stderr, err := worker.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if worker.ProcessState == nil {
			worker.Process.Kill()
			worker.Wait()
		}
	}()
	scanner := bufio.NewScanner(stderr)
	signaled, canceled, announced := false, false, false
	for scanner.Scan() {
		line := scanner.Text()
		if !signaled && strings.Contains(line, "SSH host key fingerprint") {
			if err := worker.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			signaled = true
		}
		canceled = canceled || strings.Contains(line, "context canceled")
		announced = announced || strings.Contains(line, "listening for SSH")
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if err := worker.Wait(); err == nil || !signaled || !canceled || announced || childCtx.Err() != nil {
		t.Fatalf("startup shutdown: signaled=%t canceled=%t announced=%t exit=%v", signaled, canceled, announced, err)
	}
}
