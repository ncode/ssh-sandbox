//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

func testPolicy(t *testing.T, handler http.HandlerFunc) *OpenFGA {
	t.Helper()
	return testPolicyModel(t, testID, handler)
}

func testPolicyModel(t *testing.T, model string, handler http.HandlerFunc) *OpenFGA {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(rand.Text()), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := NewOpenFGA(s.URL, testID, model, path, roots)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func TestOpenFGA(t *testing.T) {
	for _, bad := range []string{"http://example.org", "https://user@example.org", "https://example.org/", "https://example.org:0", "https://example.org:99999", "https://example.org?x", "https://a_b"} {
		if validOrigin(bad) {
			t.Fatal(bad)
		}
	}
	var calls atomic.Int32
	type response struct {
		code int
		body string
	}
	replies := make(chan response, 1)
	f := testPolicy(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		expected, _ := json.Marshal(map[string]any{"authorization_model_id": testID, "consistency": "HIGHER_CONSISTENCY", "tuple_key": map[string]string{"user": "user:reader", "relation": "can_connect", "object": "service:build/app"}})
		if r.Method != "POST" || r.URL.RequestURI() != "/stores/"+testID+"/check" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || string(data) != string(expected) {
			t.Error("wrong request")
		}
		select {
		case reply := <-replies:
			w.Header().Set("Location", "/other")
			w.WriteHeader(reply.code)
			io.WriteString(w, reply.body)
		default:
			t.Error("retried")
		}
	})
	d := decision{Principal: "reader", Sandbox: "build", Service: "app", checks: newChecks()}
	const good = `{"allowed":true,"resolution":""}`
	for i, r := range []response{{200, good}, {200, `{"allowed":false}`}, {200, `{"allowed":false,"allowed":true}`}, {200, `{"allowed":null}`}, {200, good + "{}"}, {200, good + strings.Repeat(" ", 16384)}, {200, `{"allowed":true,"extra":1}`}, {307, good}, {429, good}, {503, good}} {
		replies <- r
		ok, err := f.check(t.Context(), d)
		if ok != (i == 0) || (err != nil) != (i >= 2) || int(calls.Load()) != i+1 {
			t.Fatal(i, err)
		}
	}
	f.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = x509.NewCertPool()
	if ok, err := f.check(t.Context(), d); ok || err != errProvider {
		t.Fatal("untrusted provider")
	}
}

func TestPolicyCapacity(t *testing.T) {
	entered := make(chan struct{}, 64)
	unblock := make(chan struct{})
	defer func() { close(unblock) }()
	f := testPolicy(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		select {
		case <-unblock:
		case <-r.Context().Done():
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var wg sync.WaitGroup
	start := func(d decision) { wg.Go(func() { f.check(ctx, d) }) }
	await := func(n int) {
		deadline := time.After(1500 * time.Millisecond)
		for range n {
			select {
			case <-entered:
			case <-deadline:
				t.Fatal("reserved slots unavailable")
			}
		}
	}
	for range 8 {
		d := decision{Service: "app", checks: newChecks()}
		for range 6 {
			start(d)
		}
	}
	await(24)
	for range 5 {
		start(decision{Service: "app", renew: true, checks: newChecks()})
	}
	await(4)
	for range 5 {
		start(decision{})
	}
	await(4)
	if len(f.all) != 32 || len(f.services) != 28 || len(f.newServices) != 24 {
		t.Fatal("capacity")
	}
	cancel()
	wg.Wait()
	if len(f.all)+len(f.services)+len(f.newServices) != 0 {
		t.Fatal("leaked check")
	}
}
