//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"errors"
	"time"
)

// Expectations identifies an enrolled principal and the policy decisions to verify.
type Expectations struct {
	Principal, Service string
	Login, Connect     string
}

// Valid checks the request shape before any configuration or provider work.
func (e Expectations) Valid() bool {
	if e.Principal == "" || e.Login != "allow" && e.Login != "deny" {
		return false
	}
	if e.Service == "" {
		return e.Connect == ""
	}
	return e.Login == "allow" && (e.Connect == "allow" || e.Connect == "deny")
}

// Readiness contains only bounded statuses suitable for machine output.
type Readiness struct {
	Result   string `json:"result"`
	Workload string `json:"workload"`
	Login    string `json:"login"`
	Connect  string `json:"connect"`
}

func probeFailure(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "unavailable"
	}
}

// Probe checks an isolated enrollment without starting a broker or granting leases.
func (a *Access) Probe(parent context.Context, want Expectations) Readiness {
	r := Readiness{Result: "invalid_input", Workload: "skipped", Login: "skipped", Connect: "skipped"}
	enrolled := false
	for _, id := range a.Keys {
		if id == want.Principal {
			enrolled = true
			break
		}
	}
	_, known := a.Services[want.Service]
	if !want.Valid() || !enrolled || want.Service != "" && !known {
		return r
	}

	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	if a.Workload != nil {
		done, err := a.Workload.watch(ctx)
		if err != nil {
			r.Workload = "unavailable"
			r.Result = probeFailure(err)
			return r
		}
		defer func() {
			cancel()
			<-done
		}()
		r.Workload = "ready"
	}
	d := decision{Sandbox: a.Sandbox, Principal: want.Principal, checks: newChecks()}
	r.Login, r.Result = a.probeDecision(ctx, d, want.Login)
	if r.Result == "pass" && want.Service != "" {
		d.Service = want.Service
		r.Connect, r.Result = a.probeDecision(ctx, d, want.Connect)
	}
	if a.Workload != nil && a.Workload.usable(time.Now()) == nil {
		r.Workload = "unavailable"
		r.Result = "unavailable"
	}
	if ctx.Err() != nil {
		r.Result = probeFailure(ctx.Err())
	}
	return r
}

func (a *Access) probeDecision(parent context.Context, d decision, want string) (string, string) {
	start := time.Now()
	ctx, cancel := context.WithDeadline(parent, start.Add(checkLimit))
	defer cancel()
	allow, err := a.check(ctx, d)
	if ctx.Err() != nil {
		return "error", probeFailure(ctx.Err())
	}
	if !within(start, time.Now(), checkLimit) {
		return "error", "timeout"
	}
	if err != nil {
		return "error", probeFailure(err)
	}
	got := "deny"
	if allow {
		got = "allow"
	}
	if got != want {
		return got, "mismatch"
	}
	return got, "pass"
}
