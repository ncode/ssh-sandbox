//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"golang.org/x/crypto/ssh"
)

func fixtureBytes(t *testing.T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("missing access fixture")
	}
	return data
}

type fixtureStore struct {
	*OpenFGA
	config map[string]string
}

func (s fixtureStore) call(t *testing.T, method, path string, body any) map[string]string {
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, s.config["endpoint"]+"/stores"+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal("fixture request")
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	r, err := s.client.Do(req)
	if err != nil {
		t.Attr("access", "policy fixture unavailable")
		t.Fatal("fixture provider unavailable")
	}
	defer r.Body.Close()
	if r.StatusCode/100 != 2 {
		t.Attr("access", fmt.Sprintf("policy fixture returned HTTP %d", r.StatusCode))
		t.Fatal("fixture HTTP status", r.StatusCode)
	}
	result := map[string]string{}
	if method == "POST" && !strings.HasSuffix(path, "/write") {
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&result); err != nil {
			t.Fatal("fixture response")
		}
	}
	return result
}

func newFixtureStore(t *testing.T) fixtureStore {
	endpoint := os.Getenv("ACCESS_FGA")
	ca, token := os.Getenv("ACCESS_CA"), os.Getenv("ACCESS_TOKEN")
	if !strings.HasPrefix(endpoint, "https://127.0.0.1:") {
		t.Attr("access", "policy fixture must use loopback HTTPS")
		t.Fatal("dedicated local policy fixture required")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(fixtureBytes(t, ca)) {
		t.Attr("access", "invalid policy fixture trust file")
		t.Fatal("fixture CA")
	}
	f, err := NewOpenFGA(endpoint, testID, testID, token, roots)
	if err != nil {
		t.Attr("access", "invalid policy fixture origin or token file")
		t.Fatal(err)
	}
	s := fixtureStore{f, map[string]string{"endpoint": endpoint, "token_file": token, "ca_file": ca}}
	id := s.call(t, "POST", "", map[string]string{"name": "test-" + rand.Text()})["id"]
	if !ulid.MatchString(id) {
		t.Fatal("fixture store ID")
	}
	t.Cleanup(func() { s.call(t, "DELETE", "/"+id, nil) })
	model := s.call(t, "POST", "/"+id+"/authorization-models", json.RawMessage(fixtureBytes(t, "testdata/openfga/model.json")))["authorization_model_id"]
	if !ulid.MatchString(model) {
		t.Fatal("fixture model ID")
	}
	s.url = endpoint + "/stores/" + id + "/check"
	s.model = model
	s.config["store_id"] = id
	s.config["model_id"] = model
	s.membership(t, true)
	return s
}

func (s fixtureStore) membership(t *testing.T, allow bool) {
	var rows struct {
		Writes struct {
			Keys []map[string]string `json:"tuple_keys"`
		}
	}
	if err := json.Unmarshal(fixtureBytes(t, "testdata/openfga/tuples.json"), &rows); err != nil {
		t.Fatal(err)
	}
	keys := rows.Writes.Keys
	// Keep both shells and the ordinary TLS route independent of team membership.
	keys[1]["user"] = "user:reader"
	keys = append(keys, map[string]string{"user": "user:reader", "relation": "can_connect", "object": "service:build/plain"})
	action := "writes"
	if !allow {
		keys = keys[:1]
		action = "deletes"
	}
	s.call(t, "POST", "/"+s.config["store_id"]+"/write", map[string]any{"authorization_model_id": s.model, action: map[string]any{"tuple_keys": keys}})
	ok, err := s.check(t.Context(), decision{Principal: "reader", Sandbox: "build", Service: "app", checks: newChecks()})
	if err != nil || ok != allow {
		t.Fatal("membership not visible")
	}
}

type measuredService struct {
	last                                         atomic.Pointer[time.Time]
	leaf                                         atomic.Pointer[x509.Certificate]
	accepts, handshakes, hits, active, delivered atomic.Int64
	marker                                       string
	route                                        map[string]any
}

type localFixtureListener struct {
	net.Listener
	ip net.IP
}

func (l localFixtureListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if c.RemoteAddr().(*net.TCPAddr).IP.Equal(l.ip) {
			return c, nil
		}
		c.Close()
	}
}

func (m *measuredService) Write(data []byte) (int, error) {
	now := time.Now()
	m.last.Store(&now)
	return len(data), nil
}

func measureService(t *testing.T, name string, port int, source *Workload) *measuredService {
	ip := serviceTestIP(t)
	m := &measuredService{marker: rand.Text()}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if host != ip.String() || r.URL.Path != "/"+m.marker {
			http.NotFound(w, r)
			return
		}
		m.hits.Add(1)
		if r.URL.RawQuery == "stall" {
			m.active.Add(1)
			defer m.active.Add(-1)
			buf := make([]byte, 64<<10)
			for {
				n, err := w.Write(buf)
				if err != nil {
					return
				}
				m.delivered.Add(int64(n))
			}
		}
		if r.URL.RawQuery == "live" {
			m.active.Add(1)
			defer m.active.Add(-1)
			for {
				if _, err := io.WriteString(w, strings.Repeat("x", 4096)); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				m.delivered.Add(1)
				select {
				case <-r.Context().Done():
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
		}
		io.WriteString(w, m.marker)
	}))
	server.Listener.Close()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip})
	if err != nil {
		t.Fatal("fixture bind")
	}
	server.Listener = localFixtureListener{listener, ip}
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			m.accepts.Add(1)
		}
		if state == http.StateActive {
			m.handshakes.Add(1)
		}
	}
	m.route = map[string]any{"id": name, "guest_port": port, "address": listener.Addr().String()}
	if source != nil {
		m.route["spiffe"] = map[string]string{"peer_id": source.Client.String()}
		server.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			current := source.current.Load()
			if current == nil {
				return nil, errIdentity
			}
			return &tls.Config{Certificates: []tls.Certificate{current.cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: current.roots, VerifyConnection: func(state tls.ConnectionState) error {
				_, err := verifyIdentity(state.PeerCertificates, current.roots, spiffeid.RequireFromString("spiffe://example.org/client"), x509.ExtKeyUsageClientAuth)
				if err == nil {
					m.leaf.Store(state.PeerCertificates[0])
				}
				return err
			}}, nil
		}}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	if source == nil {
		ca := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		m.route["tls"] = map[string]string{"server_name": "example.com", "ca_file": ca}
	}
	return m
}

func (m *measuredService) command() string {
	return fmt.Sprintf("wget -q -T 60 -O - http://127.0.0.1:%d/%s", m.route["guest_port"], m.marker)
}

func (m *measuredService) probe(t *testing.T, client *ssh.Client, allow bool) {
	t.Helper()
	n, h, b := m.accepts.Load(), m.handshakes.Load(), m.hits.Load()
	out, err := realGuestCommand(client, m.command())
	if allow {
		if err != nil || out != m.marker || m.accepts.Load() != n+1 || m.handshakes.Load() != h+1 || m.hits.Load() != b+1 {
			t.Fatal("positive control failed", m.route["id"])
		}
	} else if err == nil || strings.Contains(out, m.marker) || m.accepts.Load() != n {
		t.Fatal("denied control failed", err == nil, len(out), m.accepts.Load()-n)
	}
}

func awaitAccess(t *testing.T, limit time.Duration, ok func() bool) {
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("access deadline exceeded")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func secondPrincipal(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	other := guestTestSigner(t)
	path := filepath.Join(t.TempDir(), "other.pub")
	if err := os.WriteFile(path, ssh.MarshalAuthorizedKey(other.PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	return other, path
}

func TestAccessMatrix(t *testing.T) {
	if os.Getenv("SSHVM_ACCESS_TEST") != "1" {
		t.Skip("requires test-access")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	binary, kernel, image := os.Getenv("SSHVM_TEST_BINARY"), os.Getenv("SSHVM_TEST_KERNEL"), os.Getenv("SSHVM_TEST_IMAGE")
	socket := os.Getenv("ACCESS_SOCKET")
	app := &Workload{Socket: socket, Client: spiffeid.RequireFromString("spiffe://example.org/app")}
	if err := app.start(ctx); err != nil {
		t.Attr("access", "workload fixture unavailable")
		t.Fatal("test agent unavailable")
	}
	serviceTestIP(t)
	fixture := realGuestImage(t, ctx, image, t.TempDir())
	home := t.TempDir()
	var pinned ssh.HostKeyCallback
	t.Run("relay", func(t *testing.T) {
		svc, err := launchService(t, ctx, binary, kernel, fixture, home, 0, 768, 1)
		if err != nil {
			t.Fatal("relay prewarm")
		}
		pinned = svc.sshConfig.HostKeyCallback
		svc.connect(t)
	})
	t.Run("parent-loss", func(t *testing.T) { parentLoss(t, ctx, binary, kernel, fixture) })
	t.Run("watch-faults", func(t *testing.T) { watchFaults(t, ctx, binary, kernel, fixture) })
	t.Run("early-activation", func(t *testing.T) {
		peer := buildAccessPeer(t, ctx, binary)
		plain := measureService(t, "plain", 9090, nil)
		secondRoute := measureService(t, "second", 9091, nil)
		other, path := secondPrincipal(t)
		dir := t.TempDir()
		// Both early-activating peers try both valid aliases, including the other owner's grant.
		script := plain.command() + " > first || true\n" + secondRoute.command() + " > second || true"
		if err := os.WriteFile(filepath.Join(dir, "setup.sh"), []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		policy := map[string]any{"login": []string{"reader", "other"}, "connect": map[string][]string{"plain": {"reader"}, "second": {"other"}}}
		access := map[string]any{"sandbox": "build", "principals": []map[string]string{{"id": "other", "public_key": path}}, "services": []any{plain.route, secondRoute.route}, "policy": map[string]any{"static": policy}}
		svc, err := launchService(t, ctx, peer, kernel, fixture, t.TempDir(), 512, 768, 2, map[string]any{"access": access, "dotfiles": map[string]string{"directory": dir, "install": "setup.sh"}})
		if err != nil {
			t.Fatal("peer startup")
		}
		first := svc.connect(t)
		if plain.accepts.Load() != 1 || plain.hits.Load() != 1 || secondRoute.accepts.Load() != 0 {
			t.Fatal("first setup crossed grants")
		}
		original := svc.sshConfig.Auth
		svc.sshConfig.Auth = []ssh.AuthMethod{ssh.PublicKeys(other)}
		second := svc.connect(t)
		svc.sshConfig.Auth = original
		if plain.accepts.Load() != 1 || secondRoute.accepts.Load() != 1 || secondRoute.hits.Load() != 1 {
			t.Fatal("second setup crossed grants")
		}
		plain.probe(t, first, true)
		secondRoute.probe(t, second, true)
		plain.probe(t, second, false)
		secondRoute.probe(t, first, false)
		plain.probe(t, first, true)
		secondRoute.probe(t, second, true)
		first.Close()
		plain.probe(t, second, false)
		secondRoute.probe(t, second, true)
		if plain.accepts.Load() != 3 || secondRoute.accepts.Load() != 4 {
			t.Fatal("unexpected cross-worker dial")
		}
	})
	for _, disk := range []uint64{0, 512} {
		for _, policy := range []string{"static", "remote"} {
			t.Run(fmt.Sprintf("%s-%d", policy, disk), func(t *testing.T) {
				plain := measureService(t, "plain", 9090, nil)
				secure := measureService(t, "app", 9091, app)
				other, path := secondPrincipal(t)
				access := map[string]any{"sandbox": "build", "principals": []map[string]string{{"id": "other", "public_key": path}}, "spiffe": map[string]string{"socket": socket, "client_id": "spiffe://example.org/client"}, "services": []any{plain.route, secure.route}}
				var store fixtureStore
				var offline atomic.Bool
				if policy == "remote" {
					store = newFixtureStore(t)
					config := maps.Clone(store.config)
					if disk == 0 {
						config["endpoint"] = policyLink(t, config["endpoint"], &offline)
					}
					access["policy"] = map[string]any{"openfga": config}
				} else {
					access["policy"] = map[string]any{"static": map[string]any{"login": []string{"reader", "other"}, "connect": map[string][]string{"plain": {"reader"}, "app": {"reader"}}}}
				}
				svc, err := launchService(t, ctx, binary, kernel, fixture, home, disk, 768, 2, map[string]any{"access": access})
				if err != nil {
					t.Fatal("broker startup failed")
				}
				reader := svc.connect(t)
				terminal, err := reader.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				if err := terminal.RequestPty("xterm", 24, 80, nil); err != nil {
					t.Fatal("terminal allocation")
				}
				if err := terminal.Run("test -t 0"); err != nil {
					t.Fatal("terminal command")
				}
				terminal.Close()
				original := svc.sshConfig.Auth
				svc.sshConfig.Auth = []ssh.AuthMethod{ssh.PublicKeys(other)}
				denied := svc.connect(t)
				svc.sshConfig.Auth = original
				for _, m := range []*measuredService{plain, secure} {
					m.probe(t, reader, true)
					m.probe(t, denied, false)
					m.probe(t, reader, true)
				}
				if policy == "remote" {
					active := secure.live(t, reader, false)
					awaitAccess(t, 4*time.Second, func() bool { return secure.last.Load() != nil })
					store.membership(t, false)
					start := time.Now()
					secure.probe(t, reader, false)
					deadline := start.Add(30 * time.Second)
					awaitAccess(t, time.Until(deadline), func() bool { return secure.active.Load() == 0 })
					stopped := make(chan struct{})
					go func() { active.Wait(); close(stopped) }()
					select {
					case <-stopped:
					case <-time.After(time.Until(deadline)):
						t.Fatal("client still receiving after denial")
					}
					if time.Now().After(deadline) {
						t.Fatal("late closure")
					}
					t.Attr("access", fmt.Sprintf("stream closed after visible denial %s last client write %s", time.Since(start), secure.last.Load().Sub(start)))
					plain.probe(t, reader, true)
					if out, err := realGuestCommand(denied, "echo alive"); err != nil || out != "alive" {
						t.Fatal("other shell lost")
					}
				}
				if policy == "static" && disk == 512 {
					old := secure.leaf.Load()
					awaitAccess(t, 80*time.Second, func() bool {
						time.Sleep(time.Second)
						out, err := realGuestCommand(reader, secure.command())
						return err == nil && out == secure.marker && !old.Equal(secure.leaf.Load())
					})
					t.Attr("access", "observed fresh agent-issued client leaf")
				}
				logs := fixtureBytes(t, svc.logPath)
				if !bytes.Contains(logs, []byte(`"Action":"stream"`)) || bytes.Contains(logs, bytes.TrimSpace(fixtureBytes(t, os.Getenv("ACCESS_TOKEN")))) || bytes.Contains(logs, []byte(secure.marker)) || bytes.Contains(logs, []byte(socket)) {
					t.Fatal("audit boundary")
				}
				if policy == "remote" && disk == 0 {
					offline.Store(true)
					plain.probe(t, reader, false)
					failed := make(chan struct{})
					go func() { reader.Wait(); denied.Wait(); close(failed) }()
					select {
					case <-failed:
					case <-time.After(30 * time.Second):
						t.Fatal("outage kept login alive")
					}
				}
				if policy == "remote" && disk == 512 {
					store.call(t, "POST", "/"+store.config["store_id"]+"/write", map[string]any{"authorization_model_id": store.model, "deletes": map[string]any{"tuple_keys": []map[string]string{{"user": "user:reader", "relation": "can_login", "object": "sandbox:build"}}}})
					if ok, err := store.check(t.Context(), decision{Sandbox: "build", Principal: "reader"}); ok || err != nil {
						t.Fatal("login removal not visible")
					}
					lost := make(chan struct{})
					go func() { reader.Wait(); close(lost) }()
					select {
					case <-lost:
					case <-time.After(30 * time.Second):
						t.Fatal("login survived denial")
					}
					if out, err := realGuestCommand(denied, "echo alive"); err != nil || out != "alive" {
						t.Fatal("sibling lost")
					}
				}
				t.Attr("access", fmt.Sprintf("%s %s %d %s TLS and mTLS response bytes %d denied dials 0",
					runtime.GOOS, runtime.GOARCH, disk, policy, len(plain.marker)+len(secure.marker)))
			})
		}
	}
	t.Run("offline-rollback", func(t *testing.T) {
		if pinned == nil {
			t.Fatal("no relay pin")
		}
		svc, err := launchService(t, ctx, binary, kernel, fixture, home, 0, 768, 1, map[string]any{"offline": true})
		if err != nil {
			t.Fatal("offline relay unavailable")
		}
		svc.sshConfig.HostKeyCallback = pinned
		svc.connect(t)
	})
}

// Keep TLS end-to-end and interrupt only the broker's test path, leaving cleanup reachable.
func policyLink(t *testing.T, endpoint string, offline *atomic.Bool) string {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal("policy link")
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			if offline.Load() {
				c.Close()
				continue
			}
			go func() {
				defer c.Close()
				target, err := net.DialTimeout("tcp", strings.TrimPrefix(endpoint, "https://"), time.Second)
				if err != nil {
					return
				}
				defer target.Close()
				c.SetDeadline(time.Now().Add(4 * time.Second))
				target.SetDeadline(time.Now().Add(4 * time.Second))
				go io.Copy(target, c)
				io.Copy(c, target)
			}()
		}
	}()
	return "https://" + listener.Addr().String()
}
