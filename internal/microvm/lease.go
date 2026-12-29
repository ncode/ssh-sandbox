//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

type decision struct {
	checks                                  *serviceChecks
	renew                                   bool
	Connection, Principal, Sandbox, Service string
}
type authorize func(context.Context, decision) (bool, error)

func (a *Access) check(ctx context.Context, d decision) (bool, error) {
	if d.Sandbox != a.Sandbox {
		return false, nil
	}
	if a.Remote != nil {
		return a.Remote.check(ctx, d)
	}
	if d.Service == "" {
		return a.Login[d.Principal], nil
	}
	return a.Connect[d.Service][d.Principal], nil
}

type event struct {
	decision
	Time                              time.Time
	Revision, Action, Outcome, Reason string
	Dropped                           uint64
}

type auditLog struct {
	mu      sync.Mutex
	closed  bool
	done    chan struct{}
	queue   chan event
	dropped atomic.Uint64
	total   atomic.Uint64
	ticker  *time.Ticker
}

func newAudit(w io.Writer, metrics *accessMetrics) *auditLog {
	a := &auditLog{queue: make(chan event, 256), done: make(chan struct{})}
	var ticks <-chan time.Time
	if metrics != nil {
		a.ticker = time.NewTicker(30 * time.Second)
		ticks = a.ticker.C
	}
	go func() {
		defer close(a.done)
		enc := json.NewEncoder(w)
		write := func(record any) bool {
			if enc.Encode(record) != nil {
				// Encoder retains write errors even after the sink recovers.
				enc = json.NewEncoder(w)
				return false
			}
			return true
		}
		if metrics != nil {
			write(metrics.snapshot(time.Now(), a.total.Load()))
		}
		for {
			select {
			case <-ticks:
				write(metrics.snapshot(time.Now(), a.total.Load()))
			case e, ok := <-a.queue:
				if !ok {
					return
				}
				e.Dropped = a.dropped.Swap(0)
				if !write(e) {
					a.drop(e.Dropped)
				}
			}
		}
	}()
	return a
}

func (a *auditLog) drop(pending uint64) {
	// Only the new loss belongs in the lifetime total.
	a.total.Add(1)
	a.dropped.Add(pending + 1)
}

// A stalled sink must not block worker shutdown.
func (a *auditLog) shutdown() {
	a.mu.Lock()
	if !a.closed {
		a.closed = true
		if a.ticker != nil {
			a.ticker.Stop()
		}
		close(a.queue)
	}
	a.mu.Unlock()
	select {
	case <-a.done:
	case <-time.After(250 * time.Millisecond):
	}
}

func (b *broker) record(d decision, action, outcome, reason string) {
	if b.audit == nil {
		return
	}
	b.audit.mu.Lock()
	defer b.audit.mu.Unlock()
	if b.audit.closed {
		return
	}
	e := event{decision: d, Time: time.Now().UTC(), Revision: b.revision, Action: action, Outcome: outcome, Reason: reason}
	select {
	case b.audit.queue <- e:
	default:
		b.audit.drop(0)
	}
}

const (
	renewAfter = 20 * time.Second
	leaseLimit = 30 * time.Second
	checkLimit = 2 * time.Second
)

// Compare wall time as well because the monotonic clock can pause during sleep.
func within(start, now time.Time, limit time.Duration) bool {
	elapsed := now.Sub(start)
	wall := now.Round(0).Sub(start.Round(0))
	return elapsed >= 0 && elapsed < limit && wall >= 0 && wall < limit && elapsed-wall < 50*time.Millisecond
}

type lease struct {
	start atomic.Pointer[time.Time]
}

func (l *lease) valid() bool {
	start := l.start.Load()
	return start != nil && within(*start, time.Now(), leaseLimit)
}

func (b *broker) grant(ctx context.Context, cancel context.CancelFunc, d decision) *lease {
	l := new(lease)
	if !b.refresh(ctx, l, d) {
		cancel()
		return nil
	}
	b.metrics.active(d, 1)
	go func() {
		defer cancel()
		defer b.metrics.active(d, -1)
		defer l.start.Store(nil)
		// One renewal loop owns the grant. Late results cannot target a replacement owner.
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				now := time.Now()
				if !l.valid() {
					d.renew = true
					b.metrics.observe(d, "expired", time.Time{}, now)
					b.record(d, "renew", "deny", "expired")
					return
				}
				if !within(*l.start.Load(), now, renewAfter) && !b.refresh(ctx, l, d) {
					return
				}
			}
		}
	}()
	return l
}

func (b *broker) refresh(parent context.Context, l *lease, d decision) bool {
	start := time.Now()
	action := "grant"
	deadline := start.Add(checkLimit)
	if prev := l.start.Load(); prev != nil {
		action = "renew"
		d.renew = true
		if expiry := prev.Add(leaseLimit); expiry.Before(deadline) {
			deadline = expiry
		}
	}
	ctx, stop := context.WithDeadline(parent, deadline)
	defer stop()
	type result struct {
		allow bool
		err   error
	}
	done := make(chan result, 1)
	go func() { ok, err := b.check(ctx, d); done <- result{ok, err} }()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
	}
	now := time.Now()
	reason, outcome := "policy", "deny"
	switch {
	case ctx.Err() != nil || !within(start, now, checkLimit):
		reason = "timeout_or_cancel"
		outcome = "timeout"
		if parent.Err() == context.Canceled {
			outcome = "cancelled"
		} else if d.renew && !l.valid() {
			outcome = "expired"
		}
	case action == "renew" && !l.valid():
		reason, outcome = "expired", "expired"
	case r.err != nil:
		reason, outcome = "unavailable", "unavailable"
	case r.allow:
		l.start.Store(&start)
		b.metrics.observe(d, "allow", start, now)
		b.record(d, action, "allow", reason)
		return true
	}
	b.metrics.observe(d, outcome, start, now)
	b.record(d, action, "deny", reason)
	return false
}

// Check again at the I/O boundary on wake, before the renewal loop can run.
type leasedConn struct {
	net.Conn
	login *lease
}

func (c leasedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if !c.login.valid() {
		return 0, context.Canceled
	}
	return n, err
}

func (c leasedConn) Write(p []byte) (int, error) {
	if !c.login.valid() {
		return 0, context.Canceled
	}
	return c.Conn.Write(p)
}
