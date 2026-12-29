//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"golang.org/x/crypto/ssh"
)

func TestAccessIdentity(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(k, home)
	}
	read := func(access bool) []byte {
		t.Helper()
		b, err := persistentHostKey(t.Context(), (*os.File).Sync, access)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	relay, access := read(false), read(true)
	if bytes.Equal(relay, access) {
		t.Fatal("reused relay signer")
	}
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "ssh-sandbox-access")
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(access, read(true)) {
		t.Fatal("changed on restart")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, canonicalKey), filepath.Join(dir, "retired")); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(access, read(true)) || !bytes.Equal(relay, read(false)) {
		t.Fatal("rotation not isolated")
	}
}

func brokerPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	a, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	a.SetDeadline(time.Now().Add(10 * time.Second))
	b.SetDeadline(time.Now().Add(10 * time.Second))
	return a, b
}

func testBroker(t *testing.T) (*broker, *ssh.ClientConfig) {
	t.Helper()
	host, key := guestTestSigner(t), guestTestSigner(t)
	b := newBroker(&Access{Sandbox: "demo", Keys: map[string]string{string(key.PublicKey().Marshal()): "reader"}, Login: map[string]bool{"reader": true}}, guestconfig.Account{Username: "shell"}, nil, host)
	return b, &ssh.ClientConfig{User: "shell", HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Auth: []ssh.AuthMethod{ssh.PublicKeys(guestTestSigner(t), key)}}
}

type badSignature struct{ ssh.Signer }

func (s badSignature) Sign(r io.Reader, b []byte) (*ssh.Signature, error) {
	sig, err := s.Signer.Sign(r, b)
	if err == nil {
		sig.Blob[0] ^= 1
	}
	return sig, err
}

func TestBrokerDenial(t *testing.T) {
	for _, test := range []string{"username", "signature", "login", "timeout"} {
		t.Run(test, func(t *testing.T) {
			b, cfg := testBroker(t)
			a, z := brokerPair(t)
			switch test {
			case "username":
				cfg.User = "another"
			case "signature":
				key := guestTestSigner(t)
				b.access.Keys[string(key.PublicKey().Marshal())] = "reader"
				cfg.Auth = []ssh.AuthMethod{ssh.PublicKeys(badSignature{key})}
			case "login":
				delete(b.access.Login, "reader")
			case "timeout":
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if _, err := b.admit(ctx, z, cancel, 50*time.Millisecond); err == nil {
					t.Fatal("silent client accepted")
				}
				return
			}
			launched := make(chan bool, 1)
			done := make(chan error, 1)
			go func() {
				done <- (&Server{broker: b}).handle(t.Context(), z, func(*exec.Cmd) error { launched <- true; return errors.New("unexpected worker") })
			}()
			ssh.NewClientConn(a, "host:22", cfg)
			if err := <-done; err == nil || len(launched) != 0 {
				t.Fatal("invalid admission")
			}
		})
	}
}

func TestBrokerBridge(t *testing.T) {
	b, cfg := testBroker(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, z := brokerPair(t)
	got := make(chan *connection, 1)
	go func() {
		c, err := b.admit(ctx, z, cancel, 3*time.Second)
		if err != nil {
			t.Error(err)
		}
		got <- c
	}()
	transport, chans, reqs, err := ssh.NewClientConn(a, "host:22", cfg)
	if err != nil {
		t.Fatal(err)
	}
	client := ssh.NewClient(transport, chans, reqs)
	defer client.Close()
	c := <-got
	if c == nil || c.Principal != "reader" || c.Connection == "" {
		t.Fatal("incorrect binding")
	}
	archive, err := b.prepare(c)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(archive)
	archive.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive.Name()); !os.IsNotExist(err) {
		t.Fatal("named boot archive")
	}
	pos := bytes.Index(data, []byte("-----BEGIN "))
	if pos < 0 {
		t.Fatal("no guest key")
	}
	signer, err := ssh.ParsePrivateKey(data[pos:])
	if err != nil {
		t.Fatal(err)
	}
	pos = bytes.Index(data, []byte("ssh-ed25519 "))
	if pos < 0 {
		t.Fatal("no inner login key")
	}
	login, _, _, _, err := ssh.ParseAuthorizedKey(data[pos:])
	if err != nil {
		t.Fatal(err)
	}
	other := &connection{}
	f, err := b.prepare(other)
	if err != nil {
		t.Fatal(err)
	}
	second, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if other.inner.HostKeyCallback("guest:22", z.RemoteAddr(), signer.PublicKey()) == nil || bytes.Contains(second, ssh.MarshalAuthorizedKey(login)) {
		t.Fatal("guest keys reused")
	}
	guest, peer := brokerPair(t)
	server := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(k.Marshal(), login.Marshal()) {
			return nil, errors.New("wrong key")
		}
		return nil, nil
	}}
	server.AddHostKey(signer)
	done := make(chan error, 1)
	go func() { done <- c.bridge(ctx, guest) }()
	inner, opens, global, err := ssh.NewServerConn(peer, server)
	if err != nil {
		t.Fatal(err)
	}
	defer inner.Close()
	go ssh.DiscardRequests(global)
	waiting, abandoned := make(chan struct{}), make(chan struct{})
	resizing := make(chan struct{})
	go func() {
		for open := range opens {
			go testGuestChannel(open, waiting, abandoned, resizing)
		}
	}()
	if _, _, err := client.OpenChannel("direct-tcpip", nil); err == nil {
		t.Fatal("forwarding accepted")
	}
	if _, _, err := inner.OpenChannel("session", nil); err == nil {
		t.Fatal("reverse channel accepted")
	}
	pipeline, _, err := client.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"pty-req", "exec", "window-change"} {
		var payload []byte
		if kind == "exec" {
			payload = ssh.Marshal(struct{ Command string }{"true"})
		}
		if _, err := pipeline.SendRequest(kind, false, payload); err != nil {
			t.Fatal(err)
		}
	}
	order, err := io.ReadAll(pipeline)
	if err != nil || string(order) != "pty-req exec window-change " {
		t.Fatalf("request order %q %v", order, err)
	}
	pipeline.Close()
	pending, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() { started <- pending.Start("setup") }()
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("setup not reached")
	}
	pending.Close()
	select {
	case <-abandoned:
	case <-time.After(2 * time.Second):
		t.Fatal("guest did not see channel close during setup")
	}
	if <-started == nil {
		t.Fatal("abandoned command started")
	}
	resize, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := resize.RequestPty("xterm", 24, 80, nil); err != nil {
		t.Fatal(err)
	}
	go func() { started <- resize.Start("resize") }()
	select {
	case <-resizing:
	case <-time.After(2 * time.Second):
		t.Fatal("setup not reached")
	}
	if err := resize.WindowChange(42, 100); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-started:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("resize blocked by setup")
	}
	resize.Close()
	terminal, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := terminal.Setenv("UNSUPPORTED", "value"); err == nil {
		t.Fatal("env accepted")
	}
	if err := terminal.RequestPty("xterm", 24, 80, ssh.TerminalModes{ssh.ECHO: 0}); err != nil {
		t.Fatal(err)
	}
	if err := terminal.Shell(); err != nil {
		t.Fatal(err)
	}
	if err := terminal.WindowChange(25, 81); err != nil {
		t.Fatal(err)
	}
	failed, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := failed.Start("fail"); err == nil {
		t.Fatal("misreported start")
	}
	failed.Close()
	blocked, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocked.StderrPipe(); err != nil {
		t.Fatal(err)
	}
	if err := blocked.Start("blocked"); err != nil {
		t.Fatal(err)
	}
	command, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	command.Stdout = &out
	command.Stderr = &stderr
	command.Stdin = bytes.NewBufferString("input")
	err = command.Run("echo")
	var exit *ssh.ExitError
	if !errors.As(err, &exit) || exit.ExitStatus() != 23 || out.String() != "input" || stderr.Len() != 3<<20 {
		t.Fatalf("bad result %v %q %d", err, out.String(), stderr.Len())
	}
	if err := terminal.Wait(); !errors.As(err, &exit) || exit.Signal() != "TERM" {
		t.Fatalf("signal %v", err)
	}
	client.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("bridge leaked")
	}
}

func testGuestChannel(open ssh.NewChannel, waiting, abandoned, resizing chan struct{}) {
	ch, reqs, err := open.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for r := range reqs {
		if !r.WantReply && (len(r.Payload) == 0 || r.Type == "exec") {
			io.WriteString(ch, r.Type+" ")
			if r.Type == "window-change" {
				return
			}
			continue
		}
		switch r.Type {
		case "pty-req", "shell":
			r.Reply(true, nil)
		case "window-change":
			ch.SendRequest("exit-signal", false, ssh.Marshal(struct {
				Signal            string
				Core              bool
				Message, Language string
			}{"TERM", false, "", ""}))
			return
		case "exec":
			if bytes.HasSuffix(r.Payload, []byte("resize")) {
				close(resizing)
				size := <-reqs
				var dims struct{ Cols, Rows, W, H uint32 }
				r.Reply(size != nil && size.Type == "window-change" && ssh.Unmarshal(size.Payload, &dims) == nil && dims.Cols == 100 && dims.Rows == 42, nil)
				return
			}
			if bytes.HasSuffix(r.Payload, []byte("setup")) {
				close(waiting)
				if _, ok := <-reqs; !ok {
					close(abandoned)
				}
				return
			}
			if bytes.HasSuffix(r.Payload, []byte("fail")) {
				r.Reply(false, nil)
				return
			}
			r.Reply(true, nil)
			io.Copy(ch, ch)
			ch.Stderr().Write(make([]byte, 3<<20))
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{23}))
			return
		default:
			r.Reply(true, nil)
		}
	}
}

func TestBrokerPendingCapacity(t *testing.T) {
	b, _ := testBroker(t)
	s := &Server{broker: b, maxConnections: 1}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, l) }()
	dial := func() net.Conn {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(2 * time.Second))
		return c
	}
	first := dial()
	defer first.Close()
	if _, err := first.Read(make([]byte, 64)); err != nil {
		t.Fatal(err)
	}
	excess := dial()
	defer excess.Close()
	if _, err := excess.Read(make([]byte, 64)); !errors.Is(err, io.EOF) {
		t.Fatalf("expected rejection, got %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handshake blocked shutdown")
	}
}

func TestBrokerInterruptedBoot(t *testing.T) {
	b, cfg := testBroker(t)
	a, z := brokerPair(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	admitted := make(chan struct{})
	go func() {
		c, err := b.admit(ctx, z, cancel, time.Second)
		if err == nil {
			defer c.Close()
			close(admitted)
			<-ctx.Done()
		}
	}()
	client, _, _, err := ssh.NewClientConn(a, "host:22", cfg)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-admitted:
	case <-time.After(2 * time.Second):
		t.Fatal("no admission")
	}
	client.Close()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("boot still running")
	}
}
