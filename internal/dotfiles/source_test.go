package dotfiles

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/ncode/ssh-sandbox/internal/snapshot"
)

func fixture(t testing.TB, private bool) (Config, *http.Client, *atomic.Int32, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := filepath.Join(root, "fixture")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("config", "user.name", "Fixture")
	git("config", "user.email", "fixture@example.org")
	if err := os.WriteFile(filepath.Join(repo, "install.sh"), []byte("echo test"), 0700); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "fixture")
	git("tag", "-a", "release", "-m", "release")
	id := git("rev-parse", "HEAD")
	if private {
		git("config", "--global", "credential.helper", "!f() { echo username=fixture; echo password=example; }; f")
	}
	h := &cgi.Handler{Stderr: io.Discard, Path: filepath.Join(git("--exec-path"), "git-http-backend"), Dir: root, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	calls := new(atomic.Int32)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if private {
			u, p, _ := r.BasicAuth()
			if u != "fixture" || p != "example" {
				w.WriteHeader(401)
				return
			}
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(root, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)
	return Config{Repository: srv.URL + "/fixture", Cache: true, Timeout: time.Second, Install: "install.sh"}, srv.Client(), calls, id
}

func TestGit(t *testing.T) {
	for _, private := range []bool{false, true} {
		c, client, calls, id := fixture(t, private)
		for _, ref := range []string{"", "main", "release", id} {
			c.Ref = ref
			before := calls.Load()
			got, err := c.prepare(t.Context(), false, client)
			if err != nil || len(got.Files) != 1 || got.Files[0].Mode&0100 == 0 {
				t.Fatalf("private=%v ref=%q: %v files=%v", private, ref, err, got.Files)
			}
			if calls.Load() != before+2 {
				t.Fatal(calls.Load())
			}
			if _, err = c.prepare(t.Context(), true, nil); err != nil || calls.Load() != before+2 {
				t.Fatal("offline", err)
			}
			if _, err = c.prepare(t.Context(), false, client); err != nil {
				t.Fatal(err)
			}
			want := before + 3
			if ref == id {
				want--
			}
			if calls.Load() != want {
				t.Fatal("unexpected ref lookup")
			}
		}
		c.Ref = "missing"
		if _, err := c.prepare(t.Context(), true, nil); err == nil {
			t.Fatal("offline miss")
		}
		c.Ref = "main"
		c.Cache = false
		if _, err := c.prepare(t.Context(), false, client); err != nil {
			t.Fatal(err)
		}
		c.Cache = true
		if _, err := c.prepare(t.Context(), false, http.DefaultClient); err == nil || strings.Contains(err.Error(), "example") {
			t.Fatal("untrusted TLS", err)
		}
		if _, err := c.prepare(t.Context(), true, nil); err != nil {
			t.Fatal("lost cache", err)
		}
	}
}

func TestRefsAndLimits(t *testing.T) {
	refs := packp.NewAdvRefs()
	h := plumbing.NewHash(strings.Repeat("a", 40))
	refs.References["refs/heads/same"] = h
	refs.References["refs/tags/same"] = h
	if _, err := resolveRef(refs, "same"); err == nil {
		t.Fatal("ambiguous")
	}
	if _, err := unpack(t.Context(), strings.NewReader("PACK\x00\x00\x00\x02\xff\xff\xff\xff")); err == nil {
		t.Fatal("object count")
	}
	b := builder{size: snapshot.MaxBytes - 1}
	if b.add("a", 0600, bytes.NewReader([]byte{1})) != nil || b.add("b", 0600, bytes.NewReader([]byte{1})) == nil {
		t.Fatal("size limit")
	}
	b.files = make(snapshot.Files, snapshot.MaxEntries)
	if b.add("b", 0600, nil) == nil {
		t.Fatal("entry limit")
	}
}

func TestLocal(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dir/.git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dir/.git/config"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dir", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	c := Config{Directory: root, Timeout: time.Second}
	got, err := c.Prepare(t.Context(), true)
	if err != nil || len(got.Files) != 2 {
		t.Fatal(got, err)
	}
	if err := os.Mkdir(filepath.Join(root, "module"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".git", "profile"} {
		if err := os.WriteFile(filepath.Join(root, "module", name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err = c.Prepare(t.Context(), true)
	if err != nil || len(got.Files) != 4 || got.Files[3].Name != "module/profile" {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.Prepare(ctx, false); err == nil {
		t.Fatal("cancel")
	}
}

func TestCache(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	commit := plumbing.NewHash(strings.Repeat("b", 40))
	files := snapshot.Files{{Name: "a", Data: []byte("safe")}}
	data, err := files.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err = publish(dir, "one", commit, data); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "one")
	if err = os.Link(name, filepath.Join(dir, "two")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = load(dir, "two"); err == nil {
		t.Fatal("wrong key")
	}
	if err = os.Chmod(name, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = load(dir, "one"); err == nil {
		t.Fatal("permissions")
	}
	if err = os.Symlink(name, filepath.Join(dir, "three")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = load(dir, "three"); err == nil {
		t.Fatal("symlink")
	}
}

func TestRedirect(t *testing.T) {
	c, _, _, _ := fixture(t, true)
	var reached atomic.Bool
	dest := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached.Store(true) }))
	defer dest.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, 302) }))
	defer srv.Close()
	c.Repository = srv.URL + "/fixture"
	if _, err := c.prepare(t.Context(), false, srv.Client()); err == nil || reached.Load() {
		t.Fatal("followed redirect")
	}
}

func BenchmarkPrepare(b *testing.B) {
	c, client, _, id := fixture(b, false)
	for _, mode := range []string{"cold", "unchanged", "pinned", "offline", "git-cli"} {
		b.Run(mode, func(b *testing.B) {
			cfg := c
			if mode == "pinned" {
				cfg.Ref = id
			}
			if mode == "cold" {
				cfg.Cache = false
			}
			if _, err := cfg.prepare(b.Context(), false, client); err != nil {
				b.Fatal(err)
			}
			dest := b.TempDir()
			for b.Loop() {
				if mode == "git-cli" {
					dir := filepath.Join(dest, "checkout")
					cmd := exec.CommandContext(b.Context(), "git", "clone", "--depth=1", "--no-tags", cfg.Repository, dir)
					if out, err := cmd.CombinedOutput(); err != nil {
						b.Fatal(err, string(out))
					}
					if _, err := (Config{Directory: dir, Timeout: time.Second}).Prepare(b.Context(), false); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					if err := os.RemoveAll(dir); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				} else if _, err := cfg.prepare(b.Context(), mode == "offline", client); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestMovedRefAndOffline(t *testing.T) {
	c, client, calls, _ := fixture(t, false)
	original, err := c.prepare(t.Context(), false, client)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(os.Getenv("HOME"), "fixture")
	if err = os.WriteFile(filepath.Join(dir, "install.sh"), []byte("echo next"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "commit", "-am", "next")
	cmd.Dir = dir
	if err = cmd.Run(); err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	t.Run("disconnected", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		got, err := c.prepare(t.Context(), true, nil)
		if err != nil || calls.Load() != before || !bytes.Equal(original.Data, got.Data) {
			t.Fatal("offline", err)
		}
	})
	fresh, err := c.prepare(t.Context(), false, client)
	if err != nil || bytes.Equal(original.Data, fresh.Data) {
		t.Fatal("stale", err)
	}
	c.Ref = strings.Repeat("b", 40)
	if _, err = c.prepare(t.Context(), false, client); err == nil {
		t.Fatal("missing commit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.prepare(ctx, false, client); err == nil {
		t.Fatal("cancelled fetch")
	}
}

func TestGitTransferLimits(t *testing.T) {
	var data bytes.Buffer
	enc := pktline.NewEncoder(&data)
	id := strings.Repeat("a", 40)
	if err := enc.Encodef("%s HEAD\x00shallow\n", id); err != nil {
		t.Fatal(err)
	}
	name := strings.Repeat("x", 8192)
	for data.Len() <= refLimit {
		if err := enc.Encodef("%s refs/heads/%s\n", id, name); err != nil {
			t.Fatal(err)
		}
	}
	data.WriteString("0000")
	if err := packp.NewAdvRefs().Decode(bytes.NewReader(data.Bytes())); err != nil {
		t.Fatal(err)
	}
	if _, err := (&sshRemote{out: bytes.NewReader(data.Bytes())}).AdvertisedReferences(); err == nil {
		t.Fatal("oversized SSH advertisement")
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(data.Bytes()) }))
	defer srv.Close()
	client := srv.Client()
	client.Transport = limitedTransport{client.Transport}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if n, err := io.Copy(io.Discard, resp.Body); err != nil || n != refLimit {
		t.Fatal(n, err)
	}

	// A tiny REF_DELTA declares a result larger than the entire decoded budget.
	var pack bytes.Buffer
	pack.WriteString("PACK\x00\x00\x00\x02\x00\x00\x00\x01")
	delta := binary.AppendUvarint([]byte{1}, packLimit+1)
	pack.WriteByte(0x70 | byte(len(delta)))
	pack.Write(make([]byte, 20))
	zw := zlib.NewWriter(&pack)
	if _, err := zw.Write(delta); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := unpack(t.Context(), &pack); err == nil || !strings.Contains(err.Error(), "delta result") {
		t.Fatal(err)
	}
}
