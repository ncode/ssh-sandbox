//go:build linux || (darwin && cgo)

package cmd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"golang.org/x/crypto/ssh"
)

func accessFixture(t *testing.T, home string) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(home, "reader.pub")
	if err := os.WriteFile(key, ssh.MarshalAuthorizedKey(signer.PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	return "microvm:\n  access:\n    sandbox: build\n    principals: [{id: reader, public_key: " + key + "}]\n    policy: {static: {login: [reader]}}\n"
}

func TestLocalAccessValidation(t *testing.T) {
	home := t.TempDir()
	base := accessFixture(t, home)
	token := filepath.Join(home, "fixture")
	if err := os.WriteFile(token, []byte(rand.Text()), 0600); err != nil {
		t.Fatal(err)
	}
	remote := strings.Replace(base, "static: {login: [reader]}", "openfga: {endpoint: https://example.org, store_id: 01ARZ3NDEKTSV4RRFFQ69G5FAV, model_id: 01ARZ3NDEKTSV4RRFFQ69G5FAW, token_file: "+token+"}", 1)
	old := cfgFile
	t.Cleanup(func() { cfgFile = old; viper.Reset() })
	cfgFile = filepath.Join(home, "config.yaml")
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"static", base, true},
		{"remote", remote, true},
		{"relay", "microvm: {ssh_public_key: unused}", false},
		{"both", base + "  ssh_public_key: unused\n", false},
		{"offline", base + "  offline: true\n", false},
		{"wrong type", base + "  offline: 'false'\n", false},
		{"duplicate", base + "    sandbox: other\n", false},
		{"duplicate key", strings.Replace(base, "}]", "}, {id: other, public_key: "+filepath.Join(home, "reader.pub")+"}]", 1), false},
		{"alias", strings.Replace(base, "reader", "Invalid", 1), false},
		{"grant", strings.Replace(base, "[reader]", "[other]", 1), false},
		{"missing trust", strings.Replace(remote, "openfga: {", "openfga: {ca_file: "+token+", ", 1), false},
		{"missing socket", base + "    spiffe: {client_id: spiffe://example.org/client, socket: " + token + "}\n", false},
		{"public token", remote, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			viper.Reset()
			if tc.name == "public token" {
				if err := os.Chmod(token, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(cfgFile, []byte(tc.input), 0600); err != nil {
				t.Fatal(err)
			}
			a, err := preflightAccess()
			if (a != nil && err == nil) != tc.valid {
				t.Fatalf("want valid=%v, got %v", tc.valid, err)
			}
		})
	}
}

func TestCheckAccessCLI(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".ssh-sandbox.yaml")
	if err := os.WriteFile(path, []byte(accessFixture(t, home)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, args, result, login string
	}{
		{"default", "check-access --principal reader --expect-login allow", "pass", "allow"},
		{"explicit", "--config CONFIG check-access --principal reader --expect-login deny", "mismatch", "allow"},
		{"missing", "check-access --principal reader", "invalid_input", "skipped"},
		{"bad flag", "check-access --fixture-private", "invalid_input", "skipped"},
		{"extra", "check-access --principal reader --expect-login allow fixture-private", "invalid_input", "skipped"},
		{"repeat", "check-access --principal reader --principal reader --expect-login allow", "invalid_input", "skipped"},
		{"empty", "check-access --principal= --expect-login allow", "invalid_input", "skipped"},
		{"repeat config", "--config CONFIG check-access --config CONFIG --principal reader --expect-login allow", "invalid_input", "skipped"},
		{"bad login", "check-access --principal reader --expect-login invalid --config missing.yaml", "invalid_input", "skipped"},
		{"unknown", "check-access --principal fixture-private --expect-login deny", "invalid_input", "skipped"},
		{"service", "check-access --principal reader --expect-login allow --service app", "invalid_input", "skipped"},
		{"connect", "check-access --principal reader --expect-login allow --expect-connect deny", "invalid_input", "skipped"},
		{"unknown service", "check-access --principal reader --expect-login allow --service app --expect-connect deny", "invalid_input", "skipped"},
		{"wrong pair", "check-access --principal reader --expect-login deny --service app --expect-connect deny", "invalid_input", "skipped"},
		{"bad file", "check-access --config fixture-private.yaml --principal reader --expect-login allow", "invalid_config", "skipped"},
		{"help", "check-access --config fixture-private.yaml --help", "help", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := strings.Fields(tc.args)
			for i, arg := range args {
				if arg == "CONFIG" {
					args[i] = path
				}
			}
			binary := os.Getenv("SSHVM_TEST_BINARY")
			helper := binary == ""
			if helper {
				binary = os.Args[0]
				args = append([]string{"-test.run=^TestServeCLIHelper$", "--"}, args...)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, args...)
			cmd.Dir = home
			cmd.Env = append(os.Environ(), "SSHVM_TEST_CLI=1", "HOME="+home, "XDG_CONFIG_HOME="+home, "XDG_CACHE_HOME="+home, "GORACE=atexit_sleep_ms=0")
			var out, diag bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diag
			err := cmd.Run()
			if tc.result == "help" {
				if err != nil || !strings.Contains(out.String(), "--expect-connect") || diag.Len() != 0 {
					t.Fatal("help unavailable")
				}
				return
			}
			data := out.String()
			if helper {
				data = strings.TrimSuffix(data, "PASS\n")
			}
			for _, secret := range []string{"fixture-private", home, "reader", "Usage:"} {
				if strings.Contains(data+diag.String(), secret) {
					t.Fatal("unexpected input in diagnostics")
				}
			}
			var result accessReport
			if json.Unmarshal([]byte(data), &result) != nil || strings.Count(data, "\n") != 1 || result.Version != 1 || result.Result != tc.result || result.Login != tc.login || result.Connect != "skipped" || result.Workload != "skipped" {
				t.Fatalf("unexpected result for %q: %+v", tc.name, result)
			}
			if tc.result == "pass" {
				if err != nil || diag.Len() != 0 || result.Config != "valid" {
					t.Fatal("unexpected preflight failure")
				}
			} else if err == nil || cmd.ProcessState.ExitCode() != 1 || diag.String() != "access check failed\n" {
				t.Fatal("expected a bounded failure")
			}
		})
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 2 {
		t.Fatal("preflight created persistent state")
	}
}

func TestAccessReportWriteFailure(t *testing.T) {
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	var report accessReport
	report.Result = "pass"
	if err := report.write(writer); err == nil {
		t.Fatal("write failure reported success")
	}
}
