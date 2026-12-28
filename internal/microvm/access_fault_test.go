//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spiffe/go-spiffe/v2/proto/spiffe/workload"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc"
)

// Fault injection uses only synthetic keys. Never re-serve the real agent's credentials.
type controlledWatch struct {
	workload.UnimplementedSpiffeWorkloadAPIServer
	changes chan *workload.X509SVIDResponse
}

func (w *controlledWatch) FetchX509SVID(_ *workload.X509SVIDRequest, stream grpc.ServerStreamingServer[workload.X509SVIDResponse]) error {
	for {
		select {
		case <-stream.Context().Done():
			return stream.Context().Err()
		case next := <-w.changes:
			if next == nil {
				return nil
			}
			if err := stream.Send(next); err != nil {
				return err
			}
		}
	}
}

func watchFaults(t *testing.T, ctx context.Context, binary, kernel, fixture string) {
	dir, err := os.MkdirTemp("/tmp", "watch-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "api")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := grpc.NewServer()
	defer server.Stop()
	watch := &controlledWatch{changes: make(chan *workload.X509SVIDResponse, 1)}
	workload.RegisterSpiffeWorkloadAPIServer(server, watch)
	go server.Serve(listener)
	issue := testIssuer(t)
	client := spiffeid.RequireFromString("spiffe://example.org/client")
	app := &Workload{Client: spiffeid.RequireFromString("spiffe://example.org/app")}
	material := func(entry *workload.X509SVID) *workload.X509SVIDResponse {
		return &workload.X509SVIDResponse{Svids: []*workload.X509SVID{entry}}
	}
	app.replace(ctx, app.parse(material(issue(app.Client, 5*time.Minute))))
	service := measureService(t, "app", 9091, app)
	watch.changes <- material(issue(client, 2*time.Minute))
	access := map[string]any{"sandbox": "build", "services": []any{service.route}, "spiffe": map[string]string{"socket": path, "client_id": client.String()}, "policy": map[string]any{"static": map[string]any{"login": []string{"reader"}, "connect": map[string][]string{"app": {"reader"}}}}}
	svc, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), 512, 768, 1, map[string]any{"access": access})
	if err != nil {
		t.Fatal("watch fixture startup")
	}
	reader := svc.connect(t)
	service.probe(t, reader, true)
	for _, update := range []*workload.X509SVIDResponse{nil, material(testIssuer(t)(client, 3*time.Minute))} {
		session := service.live(t, reader, true)
		before := service.leaf.Load()
		watch.changes <- material(issue(client, 4*time.Minute))
		awaitAccess(t, 3*time.Second, func() bool {
			realGuestCommand(reader, service.command())
			return !before.Equal(service.leaf.Load())
		})
		if service.active.Load() != 1 {
			t.Fatal("overlap disrupted active stream")
		}
		watch.changes <- update
		awaitAccess(t, 5*time.Second, func() bool { return service.active.Load() == 0 })
		session.Close()
		if update == nil {
			service.probe(t, reader, false)
			watch.changes <- material(issue(client, 3*time.Minute))
			awaitAccess(t, 6*time.Second, func() bool {
				out, err := realGuestCommand(reader, service.command())
				return err == nil && out == service.marker
			})
		}
	}
	if out, err := realGuestCommand(reader, "echo alive"); err != nil || out != "alive" {
		t.Fatal("watch fault affected login")
	}
}

func (m *measuredService) live(t *testing.T, reader *ssh.Client, stall bool) *ssh.Session {
	session, err := reader.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	before := m.delivered.Load()
	query, threshold := "?live", int64(5)
	if stall {
		query, threshold = "?stall", 3<<20
		if _, err := session.StdoutPipe(); err != nil {
			t.Fatal(err)
		}
	}
	if !stall {
		session.Stdout = m
	}
	if err := session.Start(m.command() + query); err != nil {
		t.Fatal(err)
	}
	awaitAccess(t, 4*time.Second, func() bool { return m.delivered.Load() > before+threshold })
	return session
}

func parentLoss(t *testing.T, ctx context.Context, binary, kernel, fixture string) {
	service := measureService(t, "plain", 9090, nil)
	access := map[string]any{"sandbox": "build", "services": []any{service.route}, "policy": map[string]any{"static": map[string]any{"login": []string{"reader"}, "connect": map[string][]string{"plain": {"reader"}}}}}
	svc, err := launchService(t, ctx, binary, kernel, fixture, t.TempDir(), 512, 768, 1, map[string]any{"access": access})
	if err != nil {
		t.Fatal("broker startup")
	}
	conn, err := net.DialTimeout("tcp", svc.address, time.Second)
	if err != nil {
		t.Fatal("broker connect")
	}
	reader := svc.login(t, conn)
	guest := observeWorker(t, svc, conn)
	service.live(t, reader, false)
	for range 24 {
		excess, err := net.DialTimeout("tcp", svc.address, time.Second)
		if err != nil {
			t.Fatal("capacity dial")
		}
		excess.SetReadDeadline(time.Now().Add(time.Second))
		n, err := excess.Read(make([]byte, 1))
		excess.Close()
		if n != 0 || err != io.EOF {
			t.Fatal("excess admission")
		}
	}
	service.probe(t, reader, true)
	deadline := time.Now().Add(5 * time.Second)
	if err := svc.cmd.Process.Kill(); err != nil {
		t.Fatal("parent interruption")
	}
	svc.killed = true
	if err := guest.assertTeardown(deadline, svc.stopObservedService); err != nil {
		t.Fatal("orphaned backend")
	}
	awaitAccess(t, time.Until(deadline), func() bool { return service.active.Load() == 0 })
	if c, err := net.DialTimeout("tcp", svc.address, time.Second); err == nil {
		c.Close()
		t.Fatal("broker listener survived")
	}
}
