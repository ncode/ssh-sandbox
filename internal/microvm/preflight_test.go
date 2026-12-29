//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/spiffe/go-spiffe/v2/proto/spiffe/workload"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"google.golang.org/grpc"
)

func probeFixture() *Access {
	return &Access{
		Sandbox: "build", Keys: map[string]string{"key": "reader"},
		Login: map[string]bool{"reader": true}, Services: map[string]Service{"app": {}},
	}
}

func TestProbeDecisions(t *testing.T) {
	for _, tc := range []struct {
		login, service                           bool
		wantLogin, wantConnect, result, observed string
	}{
		{true, false, "allow", "", "pass", "skipped"},
		{true, false, "deny", "", "mismatch", "skipped"},
		{false, false, "deny", "", "pass", "skipped"},
		{false, true, "allow", "allow", "mismatch", "skipped"},
		{true, true, "allow", "allow", "pass", "allow"},
		{true, true, "allow", "deny", "mismatch", "allow"},
		{true, false, "allow", "allow", "mismatch", "deny"},
		{true, false, "allow", "deny", "pass", "deny"},
	} {
		a := probeFixture()
		a.Login["reader"] = tc.login
		a.Connect = map[string]map[string]bool{"app": {"reader": tc.service}}
		want := Expectations{Principal: "reader", Login: tc.wantLogin, Connect: tc.wantConnect}
		if want.Connect != "" {
			want.Service = "app"
		}
		got := a.Probe(t.Context(), want)
		if got.Result != tc.result || got.Connect != tc.observed || got.Workload != "skipped" || (got.Login == "allow") != tc.login {
			t.Errorf("%+v: got %+v", tc, got)
		}
	}
}

func TestProbeRemote(t *testing.T) {
	a := probeFixture()
	var accepts atomic.Int32
	service := httptest.NewUnstartedServer(nil)
	service.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			accepts.Add(1)
		}
	}
	service.StartTLS()
	defer service.Close()
	a.Services["app"] = Service{Address: service.Listener.Addr().String(), TLS: &tls.Config{ServerName: "example.org"}}
	var calls atomic.Int32
	a.Remote = testPolicy(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		relation, object := "can_login", "sandbox:build"
		if n == 2 {
			relation, object = "can_connect", "service:build/app"
		}
		data, err := io.ReadAll(r.Body)
		want, _ := json.Marshal(map[string]any{"authorization_model_id": testID, "consistency": "HIGHER_CONSISTENCY", "tuple_key": map[string]string{"relation": relation, "object": object, "user": "user:reader"}})
		if err != nil || r.Method != "POST" || r.URL.RequestURI() != "/stores/"+testID+"/check" || string(data) != string(want) || r.Header.Get("Authorization") != "Bearer "+a.Remote.token {
			t.Error("unexpected preflight request")
		}
		fmt.Fprintf(w, `{"allowed":%t}`, n == 1)
	})
	want := Expectations{Principal: "reader", Login: "allow", Service: "app", Connect: "deny"}
	if got := a.Probe(t.Context(), want); got.Result != "pass" || got.Connect != "deny" || calls.Load() != 2 {
		t.Fatalf("got %+v", got)
	}
	// The next real login must check again, even after a successful probe.
	b := &broker{check: a.check}
	if b.refresh(t.Context(), new(lease), decision{Principal: "reader", Sandbox: "build"}) || calls.Load() != 3 {
		t.Fatal("preflight authorization was reused")
	}
	if got := a.Probe(t.Context(), want); got.Result != "mismatch" || got.Connect != "skipped" || calls.Load() != 4 {
		t.Fatalf("login denial: %+v", got)
	}
	want.Principal = "other"
	if got := a.Probe(t.Context(), want); got.Result != "invalid_input" || calls.Load() != 4 {
		t.Fatal("unenrolled check reached provider")
	}
	if accepts.Load() != 0 {
		t.Fatal("preflight dialed a service")
	}
}

func TestProbeDenialRequiresDecision(t *testing.T) {
	for _, tc := range []string{"malformed", "model", "tls", "cancel"} {
		t.Run(tc, func(t *testing.T) {
			a := probeFixture()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls atomic.Int32
			a.Remote = testPolicy(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				switch tc {
				case "model":
					http.Error(w, "fixture response", http.StatusNotFound)
				case "cancel":
					cancel()
					<-r.Context().Done()
				default:
					io.WriteString(w, `{"allowed":null}`)
				}
			})
			expected, requests := "unavailable", int32(1)
			if tc == "tls" {
				requests = 0
				a.Remote.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool()}
			}
			if tc == "cancel" {
				expected = "cancelled"
			}
			got := a.Probe(ctx, Expectations{Principal: "reader", Login: "deny"})
			if got.Result != expected || got.Login != "error" || calls.Load() != requests {
				t.Fatalf("got %+v", got)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		a := probeFixture()
		a.Remote = &OpenFGA{all: make(chan struct{})}
		start := time.Now()
		got := a.Probe(t.Context(), Expectations{Principal: "reader", Login: "deny"})
		if got.Result != "timeout" || got.Login != "error" || time.Since(start) != checkLimit {
			t.Fatalf("queued decision: %+v", got)
		}
	})
}

func TestProbeWorkload(t *testing.T) {
	// Keep the socket name below the platform's Unix address limit.
	dir, err := os.MkdirTemp("/tmp", "probe-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "api")
	id := spiffeid.RequireFromString("spiffe://example.org/client")
	issue := testIssuer(t)
	valid := issue(id, time.Minute)
	want := Expectations{Principal: "reader", Login: "allow"}
	for _, tc := range []struct {
		name    string
		entries []*workload.X509SVID
	}{
		{"missing", nil}, {"expired", []*workload.X509SVID{issue(id, -time.Minute)}}, {"ambiguous", []*workload.X509SVID{valid, valid}},
		{"ready", []*workload.X509SVID{valid}}, {"disconnect", []*workload.X509SVID{valid}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			server := grpc.NewServer()
			defer server.Stop()
			watch := &controlledWatch{changes: make(chan *workload.X509SVIDResponse, 1)}
			workload.RegisterSpiffeWorkloadAPIServer(server, watch)
			go server.Serve(l)
			a := probeFixture()
			a.Workload = &Workload{Socket: path, Client: id}
			watch.changes <- &workload.X509SVIDResponse{Svids: tc.entries}
			limit := 500 * time.Millisecond
			if tc.name == "ready" || tc.name == "disconnect" {
				limit = 5 * time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			defer cancel()
			if tc.name == "disconnect" {
				a.Remote = testPolicy(t, func(w http.ResponseWriter, r *http.Request) {
					watch.changes <- nil
					for a.Workload.current.Load() != nil {
						select {
						case <-r.Context().Done():
							return
						case <-time.After(time.Millisecond):
						}
					}
					io.WriteString(w, `{"allowed":true}`)
				})
			}
			got := a.Probe(ctx, want)
			if a.Workload.current.Load() != nil {
				t.Fatal("credential retained after probe")
			}
			switch tc.name {
			case "ready":
				if got.Result != "pass" || got.Workload != "ready" {
					t.Fatalf("ready: %+v", got)
				}
			case "disconnect":
				if got.Login != "allow" || got.Result != "unavailable" || got.Workload != "unavailable" {
					t.Fatalf("withdrawn: %+v", got)
				}
			default:
				if got.Result != "timeout" || got.Workload != "unavailable" || got.Login != "skipped" {
					t.Fatalf("invalid: %+v", got)
				}
			}
		})
	}
}
