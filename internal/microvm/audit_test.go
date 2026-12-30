//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"golang.org/x/crypto/ssh"
)

func readAudit(t *testing.T, b *broker, buf *bytes.Buffer) []event {
	t.Helper()
	b.audit.shutdown()
	select {
	case <-b.audit.done:
	default:
		t.Fatal("audit writer did not drain")
	}
	var records []event
	for line := range bytes.Lines(buf.Bytes()) {
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(line, &fields); err != nil || len(fields) != 10 {
			t.Fatal("unexpected audit schema")
		}
		for _, k := range strings.Fields("Time Connection Principal Sandbox Service Revision Action Outcome Reason Dropped") {
			if fields[k] == nil {
				t.Fatalf("missing audit field %s", k)
			}
		}
		if e.Revision == "" || e.Revision != b.revision {
			t.Fatal("missing or inconsistent revision")
		}
		records = append(records, e)
	}
	return records
}

func TestAuditRemotePolicy(t *testing.T) {
	const payload = "private fixture response"
	for _, model := range []string{"01ARZ3NDEKTSV4RRFFQ69G5FAW", "01ARZ3NDEKTSV4RRFFQ69G5FAW", "01ARZ3NDEKTSV4RRFFQ69G5FAX"} {
		var calls atomic.Int32
		f := testPolicyModel(t, model, func(w http.ResponseWriter, r *http.Request) {
			var check struct {
				Model string `json:"authorization_model_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&check); err != nil || check.Model != model {
				t.Error("check did not use configured model")
			}
			switch calls.Add(1) {
			case 1:
				io.WriteString(w, `{"allowed":true}`)
			case 2:
				io.WriteString(w, `{"allowed":false}`)
			default:
				http.Error(w, payload, http.StatusServiceUnavailable)
			}
		})
		b := newBroker(&Access{Sandbox: "demo", Remote: f}, guestconfig.Account{}, []byte(payload), guestTestSigner(t))
		var buf bytes.Buffer
		b.audit = newAudit(&buf, nil)
		t.Cleanup(b.audit.shutdown)
		d := decision{Sandbox: "demo", Principal: "reader", Connection: "owner", Service: "app", checks: newChecks()}
		var l lease
		if !b.refresh(t.Context(), &l, d) || b.refresh(t.Context(), &l, d) || b.refresh(t.Context(), new(lease), d) {
			t.Fatal("unexpected decisions")
		}
		expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		b.refresh(expired, new(lease), d)
		cancel()
		records := readAudit(t, b, &buf)
		if calls.Load() != 3 || len(records) != 4 || records[0].Outcome != "allow" ||
			records[1].Action != "renew" || records[1].Outcome != "deny" ||
			records[2].Reason != "unavailable" || records[3].Reason != "timeout_or_cancel" {
			t.Fatal("missing decision evidence")
		}
		for _, e := range records {
			if e.Revision != model || e.Service != "app" {
				t.Fatal("audit revision differs from Check model or service")
			}
		}
		for _, value := range []string{payload, testID, f.token, strings.Split(f.url, "/stores/")[0]} {
			if strings.Contains(buf.String(), value) {
				t.Fatal("unexpected private data in audit")
			}
		}
	}
}

func TestAuditAdmission(t *testing.T) {
	b, cfg := testBroker(t)
	var buf bytes.Buffer
	b.audit = newAudit(&buf, nil)
	t.Cleanup(b.audit.shutdown)
	var checks atomic.Int32
	b.check = func(ctx context.Context, d decision) (bool, error) {
		checks.Add(1)
		return b.access.check(ctx, d)
	}
	// A zero boot budget ends the attempt after admission, before worker launch.
	for _, name := range []string{"unknown", "shell", "shell"} {
		cfg.User = name
		a, z := brokerPair(t)
		done := make(chan struct{})
		go func() {
			defer close(done)
			(&Server{broker: b}).handle(t.Context(), z, nil)
		}()
		client, _, _, err := ssh.NewClientConn(a, "host:22", cfg)
		<-done
		if err == nil {
			client.Close()
		}
		if (err == nil) != (name == "shell") {
			t.Fatal("unexpected authentication result")
		}
	}
	events := readAudit(t, b, &buf)
	if len(events) != 7 || checks.Load() != 2 || events[0].Reason != "authentication_failed" || events[0].Connection != "" || events[0].Principal != "" {
		t.Fatal("unexpected authentication evidence")
	}
	for _, records := range [][]event{events[1:4], events[4:]} {
		for i, action := range []string{"login", "grant", "teardown"} {
			e := records[i]
			if e.Action != action || e.Connection == "" || e.Connection != records[0].Connection || e.Principal != "reader" {
				t.Fatalf("missing attribution for %s", action)
			}
		}
	}
	next, _ := testBroker(t)
	if events[1].Connection == events[4].Connection || b.revision == next.revision {
		t.Fatal("reused connection or static generation")
	}
}

type intermittentSink struct {
	bytes.Buffer
	failures int
}

func (s *intermittentSink) Write(p []byte) (int, error) {
	if s.failures > 0 {
		s.failures--
		return 0, io.ErrShortWrite
	}
	return s.Buffer.Write(p)
}

func TestAuditRecovery(t *testing.T) {
	b, _ := testBroker(t)
	sink := &intermittentSink{failures: 2}
	b.audit = newAudit(sink, nil)
	for range 4 {
		b.record(decision{}, "login", "deny", "authentication_failed")
	}
	events := readAudit(t, b, &sink.Buffer)
	if len(events) != 2 || events[0].Dropped != 2 || events[1].Dropped != 0 {
		t.Fatal("lost events after sink recovery or reported drops more than once")
	}
}
