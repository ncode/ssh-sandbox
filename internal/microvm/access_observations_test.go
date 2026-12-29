//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type revocationTiming struct {
	Visibility int64 `json:"visibility_ns"`
	After      bool  `json:"post_visibility_data"`
	Last       int64 `json:"last_data_ns"`
	Closure    int64 `json:"closure_ns"`
}

type accessRow struct {
	Version    int                  `json:"version"`
	Policy     string               `json:"policy"`
	Root       string               `json:"root"`
	TLS        transportObservation `json:"tls"`
	MTLS       transportObservation `json:"mtls"`
	Checks     []string             `json:"checks"`
	Revocation *revocationTiming    `json:"revocation,omitempty"`
}

func (s fixtureStore) checkOutput(t *testing.T, data []byte) {
	t.Helper()
	admin := string(bytes.TrimSpace(fixtureBytes(t, os.Getenv("ACCESS_TOKEN"))))
	if containsFixture(data, admin, os.Getenv("ACCESS_SOCKET"), os.Getenv("ACCESS_TOKEN"), os.Getenv("ACCESS_CA"), os.Getenv("ACCESS_FGA")) || (s.link != nil && !s.link.clean(data)) {
		t.Fatal("fixture material in packaged output")
	}
}

func (s fixtureStore) preflight(t *testing.T, service *exec.Cmd, config, principal, expect, result string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, service.Path, "--config", config, "check-access", "--principal", principal, "--expect-login", "allow", "--service", "app", "--expect-connect", expect)
	cmd.Env = service.Env
	if s.link != nil && !s.link.isolated(cmd, fixtureBytes(t, config)) {
		t.Fatal("preflight separation")
	}
	var out, diagnostic bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	err := cmd.Run()
	s.checkOutput(t, out.Bytes())
	s.checkOutput(t, diagnostic.Bytes())
	want := Readiness{Result: result, Workload: "ready", Login: "allow", Connect: expect}
	switch result {
	case "mismatch":
		want.Connect = "deny"
	case "unavailable":
		want.Login, want.Connect = "error", "skipped"
	}
	var report struct {
		Version int    `json:"version"`
		Config  string `json:"config"`
		Readiness
	}
	decoder := json.NewDecoder(&out)
	decoder.DisallowUnknownFields()
	if (err == nil) != (result == "pass") || ctx.Err() != nil || bytes.Count(out.Bytes(), []byte("\n")) != 1 ||
		decoder.Decode(&report) != nil || decoder.Decode(new(any)) != io.EOF ||
		report.Version != 1 || report.Config != "valid" || report.Readiness != want {
		t.Fatal("packaged preflight disagreed with fixture", result)
	}
}

func (s fixtureStore) prepare(t *testing.T, cmd *exec.Cmd, config, identity string, plain, secure *measuredService, metrics bool) {
	if metrics {
		cmd.Args = append(cmd.Args, "--access-metrics")
	}
	s.preflight(t, cmd, config, "reader", "allow", "pass")
	s.preflight(t, cmd, config, "other", "deny", "pass")
	s.preflight(t, cmd, config, "other", "allow", "mismatch")
	if s.link != nil {
		s.link.offline.Store(true)
		s.preflight(t, cmd, config, "other", "deny", "unavailable")
		s.link.offline.Store(false)
		if !s.link.isolated(cmd, fixtureBytes(t, config)) || s.link.rejected.Load() || s.link.checks.Load() != 6 {
			t.Fatal("preflight routing")
		}
	}
	if _, err := os.Lstat(identity); !errors.Is(err, os.ErrNotExist) || plain.accepts.Load() != 0 || secure.accepts.Load() != 0 {
		t.Fatal("preflight created serving state or contacted a service")
	}
}

func (s fixtureStore) revoke(t *testing.T, svc *packagedService, config string, secure *measuredService, reader *ssh.Client) *revocationTiming {
	active := secure.live(t, reader, false)
	awaitAccess(t, 4*time.Second, func() bool { return secure.last.Load() != nil })
	if secure.active.Load() != 1 {
		t.Fatal("stream ended before membership removal")
	}
	write := s.removeMembership(t)
	visible := s.visible(t, "reader", "build", "app", false)
	timing := &revocationTiming{Visibility: visible.Sub(write).Nanoseconds()}
	if timing.Visibility < 0 || timing.Visibility > int64(10*time.Second) {
		t.Fatal("late membership visibility")
	}
	deadline := visible.Add(30 * time.Second)
	stopped := make(chan struct{})
	go func() { active.Wait(); close(stopped) }()
	s.preflight(t, svc.cmd, config, "reader", "deny", "pass")
	secure.probe(t, reader, false)
	awaitAccess(t, time.Until(deadline), func() bool {
		select {
		case <-stopped:
			return secure.active.Load() == 0
		default:
			return false
		}
	})
	timing.Closure = time.Since(visible).Nanoseconds()
	timing.Last = max(0, secure.last.Load().Sub(visible).Nanoseconds())
	timing.After = timing.Last > 0
	if timing.Closure > int64(30*time.Second) || timing.Last > timing.Closure {
		t.Fatal("late stream closure")
	}
	return timing
}

func privateRecords(t *testing.T, data []byte) ([]event, []metricSnapshot) {
	var events []event
	var samples []metricSnapshot
	for {
		line, rest, complete := bytes.Cut(data, []byte("\n"))
		if !complete {
			break
		}
		data = rest
		if !bytes.HasPrefix(line, []byte("{")) {
			continue
		}
		var e event
		if json.Unmarshal(line, &e) != nil {
			t.Fatal("malformed diagnostic")
		}
		if e.Action != "" {
			events = append(events, e)
			continue
		}
		var sample metricSnapshot
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&sample) != nil || sample.Kind != "access_metrics" || sample.Version != 1 || sample.Time.IsZero() || sample.Dropped != 0 {
			t.Fatal("invalid metric snapshot")
		}
		samples = append(samples, sample)
	}
	return events, samples
}

func observeRenewal(t *testing.T, svc *packagedService, plain *measuredService, reader *ssh.Client) {
	stream := plain.live(t, reader, false)
	awaitAccess(t, 65*time.Second, func() bool {
		_, samples := privateRecords(t, fixtureBytes(t, svc.logPath))
		if len(samples) < 2 {
			return false
		}
		s := samples[len(samples)-1]
		d := s.Decisions
		if d.Login.Renew.Allow < 2 || d.Service.Renew.Allow < 1 {
			return false
		}
		if s.Active.Login != 2 || s.Active.Service != 1 || d.Login.Grant.Allow != 2 || d.Service.Grant.Allow != 5 || d.Service.Grant.Deny != 2 ||
			s.Latency.Login.Renew[4] != d.Login.Renew.Allow || s.Latency.Service.Renew[4] != d.Service.Renew.Allow ||
			s.Workload != "ready" || s.Expires == nil || *s.Expires < 0 || *s.Expires > 120 || plain.active.Load() != 1 {
			t.Fatal("metrics disagree with active fixture")
		}
		return true
	})
	stream.Close()
	awaitAccess(t, 5*time.Second, func() bool { return plain.active.Load() == 0 })
}

func (s fixtureStore) finishRow(t *testing.T, svc *packagedService, row accessRow, plain, secure *measuredService) {
	if err := svc.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal("service stop")
	}
	select {
	case <-svc.done:
	case <-time.After(6 * time.Second):
		t.Fatal("service did not stop")
	}
	data := fixtureBytes(t, svc.logPath)
	s.checkOutput(t, data)
	if !svc.cmd.ProcessState.Success() || containsFixture(data, plain.marker, secure.marker) || plain.active.Load() != 0 || secure.active.Load() != 0 {
		t.Fatal("incomplete service teardown")
	}
	events, samples := privateRecords(t, data)
	if row.Root == "ram" && len(samples) < 2 || row.Root == "ext4" && len(samples) != 0 {
		t.Fatal("metric opt-in")
	}
	revision := ""
	if s.link != nil {
		revision = s.model
		if s.link.rejected.Load() || s.link.checks.Load() <= 6 {
			t.Fatal("unexpected packaged check")
		}
	}
	owners := map[string]string{}
	closed := map[string]bool{}
	denied := map[string]bool{}
	streams := map[string]int{}
	opens := map[string]int{}
	var renewed, revoked, freshDenial bool
	for _, e := range events {
		if revision == "" {
			revision = e.Revision
		}
		if e.Time.IsZero() || e.Connection == "" || e.Sandbox != "build" || e.Revision == "" || e.Revision != revision || e.Dropped != 0 {
			t.Fatal("audit attribution")
		}
		if e.Action == "login" && e.Outcome == "verified" {
			if owners[e.Principal] != "" {
				t.Fatal("duplicate owner")
			}
			owners[e.Principal] = e.Connection
		}
		if owners[e.Principal] != e.Connection {
			t.Fatal("audit correlation")
		}
		switch e.Action {
		case "renew":
			if e.Principal == "reader" && e.Service == "plain" && e.Outcome == "allow" {
				renewed = true
			}
			if e.Principal == "reader" && e.Service == "app" && e.Outcome == "deny" && e.Reason == "policy" {
				revoked = true
			}
		case "grant":
			if e.Principal == "reader" && e.Service == "app" && e.Outcome == "deny" && e.Reason == "policy" {
				freshDenial = true
			}
			if e.Outcome == "deny" && e.Principal == "other" && e.Reason == "policy" {
				denied[e.Service] = true
			}
		case "stream":
			if e.Principal != "reader" {
				t.Fatal("unexpected stream owner")
			}
			switch e.Outcome {
			case "open":
				streams[e.Service]++
				opens[e.Service]++
			case "closed":
				streams[e.Service]--
			}
			if streams[e.Service] < 0 {
				t.Fatal("unexpected stream closure")
			}
		case "teardown":
			if e.Outcome != "closed" || closed[e.Principal] {
				t.Fatal("owner teardown")
			}
			closed[e.Principal] = true
		}
	}
	if len(owners) != 2 || owners["reader"] == owners["other"] || !closed["reader"] || !closed["other"] {
		t.Fatal("missing owner lifetime")
	}
	if row.Root == "ram" && !renewed || row.Policy == "remote" && (!revoked || !freshDenial) {
		t.Fatal("missing lease decision")
	}
	for _, service := range []string{"plain", "app"} {
		if !denied[service] || opens[service] < 2 || streams[service] != 0 {
			t.Fatal("incomplete service records")
		}
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	t.Attr("access_row", string(encoded))
}
