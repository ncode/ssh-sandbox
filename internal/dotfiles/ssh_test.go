package dotfiles

import (
	"context"
	"crypto/ed25519"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	server "github.com/gliderlabs/ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestSSHSource(t *testing.T) {
	c, _, _, _ := fixture(t, false)
	repo := filepath.Join(os.Getenv("HOME"), "fixture")
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ring := agent.NewKeyring()
	if err = ring.Add(agent.AddedKey{PrivateKey: key}); err != nil {
		t.Fatal(err)
	}
	sock, err := net.Listen("unix", filepath.Join(os.Getenv("HOME"), "agent"))
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	t.Setenv("SSH_AUTH_SOCK", sock.Addr().String())
	go func() {
		for {
			conn, err := sock.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); agent.ServeAgent(ring, conn) }()
		}
	}()
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &server.Server{HostSigners: []server.Signer{signer}, PublicKeyHandler: func(ctx server.Context, k server.PublicKey) bool {
		return ctx.User() == "git" && server.KeysEqual(k, signer.PublicKey())
	}, Handler: func(s server.Session) {
		cmd := exec.CommandContext(s.Context(), "git", "upload-pack", repo)
		cmd.Stdin = s
		cmd.Stdout = s
		cmd.WaitDelay = time.Second
		if cmd.Run() != nil {
			s.Exit(1)
		}
	}}
	go srv.Serve(ln)
	defer srv.Close()
	known := filepath.Join(os.Getenv("HOME"), "known_hosts")
	t.Setenv("SSH_KNOWN_HOSTS", known)
	c.Repository = "ssh://git@" + ln.Addr().String() + "/fixture"
	if _, err = c.Prepare(t.Context(), false); err == nil {
		t.Fatal("untrusted server")
	}
	if err = os.WriteFile(known, []byte(knownhosts.Line([]string{ln.Addr().String()}, signer.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Prepare(t.Context(), false); err != nil {
		t.Fatal(err)
	}
}

func TestCancelSSHHandshake(t *testing.T) {
	dir := t.TempDir()
	sock, err := net.Listen("unix", filepath.Join(dir, "sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	t.Setenv("SSH_AUTH_SOCK", sock.Addr().String())
	hosts := filepath.Join(dir, "hosts")
	if err := os.WriteFile(hosts, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_KNOWN_HOSTS", hosts)
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := (Config{Repository: "ssh://git@" + ln.Addr().String() + "/fixture", Timeout: time.Second}).Prepare(ctx, false)
		done <- err
	}()
	ln.SetDeadline(time.Now().Add(5 * time.Second))
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled fetch succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("handshake did not stop")
	}
}
