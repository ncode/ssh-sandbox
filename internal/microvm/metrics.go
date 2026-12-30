//go:build linux || (darwin && cgo)

package microvm

import (
	"sync"
	"time"
)

type byScope[T any] struct {
	Login   T `json:"login"`
	Service T `json:"service"`
}

type byPhase[T any] struct {
	Grant T `json:"grant"`
	Renew T `json:"renew"`
}

func (s *byScope[T]) scope(d decision) *T {
	if d.Service != "" {
		return &s.Service
	}
	return &s.Login
}

func (p *byPhase[T]) phase(d decision) *T {
	if d.renew {
		return &p.Renew
	}
	return &p.Grant
}

type decisionCounts struct {
	Allow       uint64 `json:"allow"`
	Deny        uint64 `json:"deny"`
	Unavailable uint64 `json:"unavailable"`
	Timeout     uint64 `json:"timeout"`
	Cancelled   uint64 `json:"cancelled"`
	Expired     uint64 `json:"expired"`
}

// Cumulative buckets in milliseconds, including the total in the last slot.
type latency [5]uint64

type metricSnapshot struct {
	Kind      string                           `json:"kind"`
	Version   int                              `json:"version"`
	Time      time.Time                        `json:"time"`
	Decisions byScope[byPhase[decisionCounts]] `json:"decisions"`
	Latency   byScope[byPhase[latency]]        `json:"latency_ms"`
	Active    byScope[int64]                   `json:"active_leases"`
	Workload  string                           `json:"workload"`
	Expires   *int64                           `json:"expires_in_seconds"`
	Dropped   uint64                           `json:"audit_dropped_total"`
}

type accessMetrics struct {
	source *Workload
	mu     sync.Mutex
	counts metricSnapshot
}

func (m *accessMetrics) active(d decision, delta int64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	*m.counts.Active.scope(d) += delta
	m.mu.Unlock()
}

func (m *accessMetrics) observe(d decision, outcome string, start, end time.Time) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.counts.Decisions.scope(d).phase(d)
	switch outcome {
	case "allow":
		c.Allow++
	case "deny":
		c.Deny++
	case "unavailable":
		c.Unavailable++
	case "timeout":
		c.Timeout++
	case "cancelled":
		c.Cancelled++
	case "expired":
		c.Expired++
	}
	if start.IsZero() {
		// Expired before dispatch. There was no provider latency to measure.
		return
	}
	buckets := m.counts.Latency.scope(d).phase(d)
	elapsed := end.Sub(start)
	for i, limit := range [...]time.Duration{50 * time.Millisecond, 250 * time.Millisecond, time.Second, 2 * time.Second} {
		if elapsed <= limit {
			buckets[i]++
		}
	}
	buckets[4]++
}

func (m *accessMetrics) snapshot(now time.Time, dropped uint64) metricSnapshot {
	m.mu.Lock()
	s := m.counts
	m.mu.Unlock()
	s.Kind, s.Version, s.Time = "access_metrics", 1, now.UTC()
	s.Dropped = dropped
	s.Workload = "disabled"
	if m.source != nil {
		s.Workload = "unavailable"
		if c := m.source.usable(now); c != nil {
			s.Workload = "ready"
			seconds := int64(c.expires.Sub(now) / time.Second)
			s.Expires = &seconds
		}
	}
	return s
}
