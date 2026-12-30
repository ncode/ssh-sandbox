//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"golang.org/x/crypto/ssh"
)

func FuzzServiceName(f *testing.F) {
	good := ssh.Marshal(struct{ ID string }{"build"})
	f.Add(good)
	f.Add(append(good, 1))
	f.Add([]byte{0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		s := serviceName(b)
		if s != "" && (len(s) > 63 || !bytes.Equal(b, ssh.Marshal(struct{ ID string }{s}))) {
			t.Fatal("noncanonical selector")
		}
	})
}

func TestStreamBudget(t *testing.T) {
	var budget openBudget
	now := time.Now()
	for range 32 {
		if !budget.allow(now) {
			t.Fatal("initial burst")
		}
	}
	if budget.allow(now) || !budget.allow(now.Add(time.Second/32)) {
		t.Fatal("rate limit")
	}
}

func TestServiceChannels(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	var accepts atomic.Int32
	endpoint := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bulk" {
			w.Write(make([]byte, 4<<20))
		}
		io.WriteString(w, "served")
	}))
	endpoint.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			accepts.Add(1)
		}
	}
	endpoint.StartTLS()
	defer endpoint.Close()
	roots := x509.NewCertPool()
	roots.AddCert(endpoint.Certificate())
	address := endpoint.Listener.Addr().String()
	good := Service{Address: address, TLS: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1"}}
	stall, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stall.Close()
	b, cfg := testBroker(t)
	var audit bytes.Buffer
	b.audit = newAudit(&audit, nil)
	t.Cleanup(b.audit.shutdown)
	b.access.Connect = map[string]map[string]bool{}
	b.access.Services = map[string]Service{
		"stall": {Address: stall.Addr().String(), TLS: good.TLS}, "one": good, "denied": good,
		"wrong": {Address: address, TLS: &tls.Config{RootCAs: roots, ServerName: "wrong.invalid"}},
		"roots": {Address: address, TLS: &tls.Config{RootCAs: x509.NewCertPool(), ServerName: "127.0.0.1"}},
	}
	for _, name := range []string{"stall", "one", "wrong", "roots"} {
		b.access.Connect[name] = map[string]bool{"reader": true}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, z := brokerPair(t)
	peer := make(chan *ssh.ServerConn, 1)
	go func() {
		inner, opens, global, err := ssh.NewServerConn(z, &b.server)
		if err != nil {
			close(peer)
			return
		}
		go ssh.DiscardRequests(global)
		go func() {
			for o := range opens {
				o.Reject(ssh.Prohibited, "denied")
			}
		}()
		peer <- inner
	}()
	sshConn, opens, global, err := ssh.NewClientConn(a, "guest:22", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer sshConn.Close()
	guest := <-peer
	if guest == nil {
		t.Fatal("missing peer")
	}
	defer guest.Close()
	c := &connection{broker: b, decision: decision{Principal: "reader", Sandbox: "demo", Connection: "owner"}}
	c.login = b.grant(ctx, cancel, c.decision)
	go c.activate(ctx, global)
	go c.serveStreams(ctx, sshConn, opens)
	ready := func(want bool) {
		t.Helper()
		ok, _, err := guest.SendRequest(guestconfig.ReadyRequest, true, nil)
		if err != nil || ok != want {
			t.Fatal("activation", ok, err)
		}
	}
	selector := func(s string) []byte { return ssh.Marshal(struct{ ID string }{s}) }
	reject := func(data []byte) {
		t.Helper()
		if _, _, err := guest.OpenChannel(guestconfig.ServiceChannel, data); err == nil {
			t.Fatal("unauthorized channel")
		}
	}
	ready(false)
	reject(selector("one"))
	c.armed.Store(true)
	ready(true)
	ready(false)
	reject(selector("denied"))
	reject(selector("other"))
	reject(append(selector("one"), 0))
	if accepts.Load() != 0 {
		t.Fatal("unauthorized dial")
	}
	reject(selector("wrong"))
	reject(selector("roots"))
	ch, reqs, err := guest.OpenChannel(guestconfig.ServiceChannel, selector("one"))
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	if _, err := io.WriteString(ch, "GET / HTTP/1.0\r\nHost: service\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := ch.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(ch)
	if err != nil || !bytes.Contains(data, []byte("served")) {
		t.Fatalf("missing response after EOF: %v %q", err, data)
	}

	ch.Close()
	time.Sleep(time.Second)
	var held []ssh.Channel
	for range guestconfig.MaxStreams {
		stream, requests, err := guest.OpenChannel(guestconfig.ServiceChannel, selector("one"))
		if err != nil {
			t.Fatal(err)
		}
		go ssh.DiscardRequests(requests)
		held = append(held, stream)
	}
	before := accepts.Load()
	reject(selector("one"))
	if accepts.Load() != before {
		t.Fatal("dial at saturation")
	}
	for _, stream := range held {
		stream.Close()
	}
	time.Sleep(100 * time.Millisecond)
	pending := make(chan error, 1)
	go func() { _, _, err := guest.OpenChannel(guestconfig.ServiceChannel, selector("stall")); pending <- err }()
	stall.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
	blocked, err := stall.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Close()
	for i := range 4 {
		stream, requests, err := guest.OpenChannel(guestconfig.ServiceChannel, selector("one"))
		if err != nil {
			t.Fatal(err)
		}
		go ssh.DiscardRequests(requests)
		if _, err := io.WriteString(stream, "GET /bulk HTTP/1.0\r\nHost: service\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		if i == 3 {
			defer stream.Close()
			break
		}
		if n, err := io.Copy(io.Discard, stream); err != nil || n < 4<<20 {
			t.Fatal(n, err)
		}
		stream.Close()
	}
	cancel()
	select {
	case err := <-pending:
		if err == nil {
			t.Fatal("stalled handshake accepted")
		}
	case <-time.After(time.Second):
		t.Fatal("stalled handshake survived cancellation")
	}
	var opened, closed bool
	for _, e := range readAudit(t, b, &audit) {
		if e.Action == "stream" && e.Service == "one" && e.Connection == c.Connection {
			opened = opened || e.Outcome == "open"
			closed = closed || e.Outcome == "closed"
		}
	}
	if !opened || !closed {
		t.Fatal("missing attributed stream events")
	}
}
