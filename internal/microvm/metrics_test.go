//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"github.com/spiffe/go-spiffe/v2/proto/spiffe/workload"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
)

func TestMetricsSnapshot(t *testing.T) {
	b, _ := testBroker(t)
	if b.metrics != nil {
		t.Fatal("enabled by default")
	}
	a := probeFixture()
	a.Metrics = true
	b = newBroker(a, guestconfig.Account{}, nil, guestTestSigner(t))
	d := decision{Principal: "private-user", Sandbox: "private-sandbox", Connection: "private-connection", Service: "private-service"}
	now := time.Now()
	for _, elapsed := range []time.Duration{50 * time.Millisecond, 250 * time.Millisecond, time.Second, 2 * time.Second, 2*time.Second + 1} {
		b.metrics.observe(d, "allow", now, now.Add(elapsed))
	}
	s := b.metrics.snapshot(now, 0)
	if s.Latency.Service.Grant != (latency{1, 2, 3, 4, 5}) || s.Decisions.Service.Grant.Allow != 5 || s.Workload != "disabled" || s.Expires != nil {
		t.Fatal("invalid buckets or source status")
	}
	raw, err := json.Marshal(s)
	var fields map[string]json.RawMessage
	if err != nil || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte(b.revision)) || json.Unmarshal(raw, &fields) != nil || len(fields) != 9 {
		t.Fatal("unexpected metric schema or dimensions")
	}
	for _, key := range []string{"kind", "version", "time", "decisions", "latency_ms", "active_leases", "workload", "expires_in_seconds", "audit_dropped_total"} {
		if fields[key] == nil {
			t.Fatalf("missing field %s", key)
		}
	}
}

func TestMetricsOutcomes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &accessMetrics{}
		b := &broker{metrics: m, check: func(context.Context, decision) (bool, error) { return false, errProvider }}
		d := decision{}
		b.refresh(t.Context(), new(lease), d)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		b.refresh(ctx, new(lease), d)
		remote := &OpenFGA{all: make(chan struct{})}
		queued := &broker{metrics: m, check: remote.check}
		queued.refresh(t.Context(), new(lease), d)
		s := m.snapshot(time.Now(), 0)
		if s.Decisions.Login.Grant != (decisionCounts{Unavailable: 1, Cancelled: 1, Timeout: 1}) || s.Latency.Login.Grant != (latency{2, 2, 2, 3, 3}) {
			t.Fatal("incorrect failure or queue timing")
		}

		allowed := &broker{metrics: m, check: func(context.Context, decision) (bool, error) { return true, nil }}
		ctx, cancel = context.WithCancel(t.Context())
		defer cancel()
		l := allowed.grant(ctx, cancel, d)
		start := time.Now().Add(-leaseLimit)
		l.start.Store(&start)
		time.Sleep(time.Second)
		synctest.Wait()
		s = m.snapshot(time.Now(), 0)
		if s.Decisions.Login.Renew.Expired != 1 || s.Latency.Login.Renew != (latency{}) || s.Active.Login != 0 {
			t.Fatal("undispatched expiry created a sample or retained a lease")
		}
	})
}

func TestMetricsWorkload(t *testing.T) {
	w := &Workload{Client: spiffeid.RequireFromString("spiffe://example.org/client")}
	m := &accessMetrics{source: w}
	issue := testIssuer(t)
	now := time.Now()
	for _, ttl := range []time.Duration{time.Minute, 2 * time.Hour} {
		entry := issue(w.Client, ttl)
		c := w.parse(&workload.X509SVIDResponse{Svids: []*workload.X509SVID{entry}})
		w.replace(t.Context(), c)
		s := m.snapshot(now, 0)
		if s.Workload != "ready" || s.Expires == nil || *s.Expires != int64(c.expires.Sub(now)/time.Second) || *s.Expires > 3600 {
			t.Fatal("incorrect effective chain lifetime")
		}
		if ttl > time.Hour && !c.expires.Before(c.cert.Leaf.NotAfter) {
			t.Fatal("issuer expiry ignored")
		}
		if m.snapshot(c.expires, 0).Workload != "unavailable" {
			t.Fatal("expired identity reported ready")
		}
	}
	w.current.Load().revoke()
	if m.snapshot(now, 0).Workload != "unavailable" {
		t.Fatal("withdrawn trust reported ready")
	}
	w.replace(t.Context(), nil)
	if s := m.snapshot(now, 0); s.Workload != "unavailable" || s.Expires != nil {
		t.Fatal("stale lifetime")
	}
}

func TestMetricsAuditLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Fail the first snapshot and two audit events. Only the events count.
		sink := &intermittentSink{failures: 3}
		m := &accessMetrics{}
		b := &broker{metrics: m, audit: newAudit(sink, m)}
		defer b.audit.shutdown()
		for range 2 {
			b.record(decision{}, "login", "deny", "authentication_failed")
		}
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		for range 2 {
			b.record(decision{}, "login", "deny", "authentication_failed")
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		dec := json.NewDecoder(&sink.Buffer)
		var first, last metricSnapshot
		var one, two event
		if dec.Decode(&first) != nil || dec.Decode(&one) != nil || dec.Decode(&two) != nil || dec.Decode(&last) != nil ||
			first.Kind != "access_metrics" || first.Version != 1 || first.Dropped != 2 || one.Dropped != 2 || two.Dropped != 0 || last.Dropped != 2 || last.Time.Sub(first.Time) != 30*time.Second {
			t.Fatal("snapshot consumed or duplicated pending losses")
		}
	})
}

func TestMetricsStalledSink(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		m := &accessMetrics{}
		b := &broker{metrics: m, audit: newAudit(writer, m), check: func(context.Context, decision) (bool, error) { return true, nil }}
		synctest.Wait()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 65 {
					b.record(decision{}, "login", "deny", "authentication_failed")
				}
			})
		}
		wg.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		b.grant(ctx, cancel, decision{Service: "app"})
		cancel()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if got := m.snapshot(time.Now(), b.audit.total.Load()); got.Dropped != 5 || got.Active.Service != 0 {
			t.Fatal("blocked output affected cleanup or lost counts")
		}
		start := time.Now()
		b.audit.shutdown()
		if time.Since(start) != 250*time.Millisecond {
			t.Fatal("unbounded shutdown")
		}
		reader.Close()
		<-b.audit.done
		if b.audit.total.Load() != 261 {
			t.Fatal("failed writes after overflow were miscounted")
		}
	})
}

func TestMetricsConcurrentLeases(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &accessMetrics{}
		b := &broker{metrics: m, check: func(context.Context, decision) (bool, error) { return true, nil }}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				login, stop := context.WithCancel(ctx)
				b.grant(login, stop, decision{})
				service, closeService := context.WithCancel(login)
				b.grant(service, closeService, decision{Service: "app"})
				// An allowed service can fail during the subsequent dial.
				failed, stopFailed := context.WithCancel(login)
				b.grant(failed, stopFailed, decision{Service: "app"})
				stopFailed()
			})
		}
		wg.Wait()
		time.Sleep(renewAfter)
		synctest.Wait()
		s := m.snapshot(time.Now(), 0)
		if s.Active.Login != 8 || s.Active.Service != 8 || s.Decisions.Service.Grant.Allow != 16 || s.Decisions.Service.Renew.Allow != 8 {
			t.Fatalf("unexpected leases after renewal: %+v", s)
		}
		cancel()
		synctest.Wait()
		if got := m.snapshot(time.Now(), 0).Active; got.Login != 0 || got.Service != 0 {
			t.Fatal("leases remained after cancellation")
		}
	})
}

func TestMetricsCoalesce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := io.Pipe()
		defer r.Close()
		defer w.Close()
		a := newAudit(w, &accessMetrics{})
		synctest.Wait()
		time.Sleep(95 * time.Second)
		dec := json.NewDecoder(r)
		var first, next metricSnapshot
		if dec.Decode(&first) != nil || dec.Decode(&next) != nil || first.Kind != "access_metrics" || next.Time.Sub(first.Time) != 95*time.Second {
			t.Fatal("expected startup and one fresh sample after recovery")
		}
		synctest.Wait()
		start := time.Now()
		a.shutdown()
		if !time.Now().Equal(start) {
			t.Fatal("missed samples were queued")
		}
		time.Sleep(time.Minute)
		select {
		case <-a.ticker.C:
			t.Fatal("ticker still running")
		default:
		}
	})
}
