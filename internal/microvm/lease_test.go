//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLeaseRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls atomic.Int32
		stalled := make(chan struct{})
		b := &broker{metrics: &accessMetrics{}, check: func(_ context.Context, d decision) (bool, error) {
			if calls.Add(1) == 2 {
				<-stalled
			}
			return true, nil
		}}
		l := b.grant(ctx, cancel, decision{Connection: "first"})
		if l == nil {
			t.Fatal("denied")
		}
		time.Sleep(19 * time.Second)
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatal(calls.Load())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatal(calls.Load())
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if ctx.Err() == nil || l.valid() {
			t.Fatal("stalled renewal kept authority")
		}
		next, stop := context.WithCancel(t.Context())
		defer stop()
		replacement := b.grant(next, stop, decision{Connection: "replacement"})
		close(stalled)
		synctest.Wait()
		if l.valid() || !replacement.valid() {
			t.Fatal("stale result crossed owners")
		}
		s := b.metrics.snapshot(time.Now(), 0)
		if s.Active.Login != 1 || s.Decisions.Login.Renew != (decisionCounts{Timeout: 1}) || s.Latency.Login.Renew != (latency{0, 0, 0, 1, 1}) {
			t.Fatal("late result changed renewal accounting")
		}
		time.Sleep(31 * time.Second)
		synctest.Wait()
		if calls.Load() != 4 || !replacement.valid() {
			t.Fatal("idle renewal failed")
		}
	})
}

func TestIndependentGrants(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		policy := &Access{Sandbox: "demo", Login: map[string]bool{"reader": true}, Connect: map[string]map[string]bool{"one": {"reader": true}, "two": {"reader": true}}}
		var mu sync.Mutex
		b := &broker{metrics: &accessMetrics{}, check: func(ctx context.Context, d decision) (bool, error) {
			mu.Lock()
			defer mu.Unlock()
			return policy.check(ctx, d)
		}}
		d := decision{Principal: "reader", Sandbox: "demo"}
		if b.grant(ctx, cancel, d) == nil {
			t.Fatal("login denied")
		}
		open := func(service string) context.Context {
			child, stop := context.WithCancel(ctx)
			t.Cleanup(stop)
			q := d
			q.Service = service
			b.grant(child, stop, q)
			return child
		}
		one, two := open("one"), open("two")
		if got := b.metrics.snapshot(time.Now(), 0).Active; got.Login != 1 || got.Service != 2 {
			t.Fatalf("initial leases: %+v", got)
		}
		if open("other").Err() == nil {
			t.Fatal("unknown service")
		}
		synctest.Wait()
		mu.Lock()
		delete(policy.Connect, "one")
		mu.Unlock()
		if open("one").Err() == nil {
			t.Fatal("reused previous grant")
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if one.Err() == nil || two.Err() != nil || ctx.Err() != nil {
			t.Fatal("service denial crossed grant boundary")
		}
		s := b.metrics.snapshot(time.Now(), 0)
		if s.Active.Login != 1 || s.Active.Service != 1 || s.Decisions.Service.Renew != (decisionCounts{Allow: 1, Deny: 1}) {
			t.Fatal("partial revocation miscounted")
		}
		mu.Lock()
		delete(policy.Login, "reader")
		mu.Unlock()
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if ctx.Err() == nil || two.Err() == nil {
			t.Fatal("login denial failed to cancel children")
		}
		if got := b.metrics.snapshot(time.Now(), 0).Active; got.Login != 0 || got.Service != 0 {
			t.Fatalf("leases after owner loss: %+v", got)
		}
	})
}

func TestLeaseClock(t *testing.T) {
	now := time.Now()
	for _, elapsed := range []time.Duration{-time.Second, 30 * time.Second, time.Hour} {
		if within(now, now.Add(elapsed), leaseLimit) {
			t.Fatal(elapsed)
		}
	}
}

func TestBoundedAudit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	b := &broker{revision: "model", audit: newAudit(w, nil), check: func(context.Context, decision) (bool, error) { return true, errors.New("secret") }}
	defer b.audit.shutdown()
	d := decision{Principal: "reader", Connection: "owner"}
	child, stop := context.WithCancel(ctx)
	defer stop()
	if b.grant(child, stop, d) != nil {
		t.Fatal("provider failure allowed")
	}
	for range 500 {
		b.record(d, "renew", "deny", "unavailable")
	}
	if b.audit.dropped.Load() == 0 {
		t.Fatal("no backpressure")
	}
	decoder := json.NewDecoder(r)
	for range 2 {
		var e event
		if err := decoder.Decode(&e); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(e)
		if e.Outcome != "deny" || strings.Contains(string(data), "secret") {
			t.Fatal(e)
		}
		if e.Dropped > 0 {
			return
		}
	}
	t.Fatal("missing dropped event count")
}

func TestExpiredIO(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	l := new(lease)
	start := time.Now().Add(-leaseLimit)
	l.start.Store(&start)
	c := leasedConn{a, l}
	if _, err := c.Write(nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	go b.Write([]byte("x"))
	if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal(n, err)
	}
}

func TestAuditShutdown(t *testing.T) {
	var buf strings.Builder
	b := &broker{audit: newAudit(&buf, nil)}
	b.record(decision{Connection: "first"}, "teardown", "closed", "owner_done")
	b.audit.shutdown()
	b.record(decision{}, "renew", "deny", "expired")
	if !strings.Contains(buf.String(), "owner_done") {
		t.Fatal("missing final record")
	}
}
