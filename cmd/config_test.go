//go:build linux || (darwin && cgo)

package cmd

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestServeConfigDiagnostics(t *testing.T) {
	dir := t.TempDir()
	invalid := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(invalid, []byte("microvm: [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	unreadable := filepath.Join(dir, "unreadable.yaml")
	if err := os.WriteFile(unreadable, []byte("microvm: {}"), 0); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, filename, cause string
	}{
		{"missing", filepath.Join(dir, "missing.yaml"), "no such file"},
		{"malformed", invalid, "yaml: line"},
		{"unreadable", unreadable, "permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "unreadable" && os.Geteuid() == 0 {
				t.Skip("root can read mode-000 files")
			}
			command := exec.Command(os.Args[0], "-test.run=^TestServeCLIHelper$", "--", "--config", tc.filename, "serve")
			command.Env = append(os.Environ(), "SSHVM_TEST_CLI=1")
			output, err := command.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || strings.Count(string(output), tc.filename) != 1 ||
				!strings.Contains(string(output), tc.cause) {
				t.Fatalf("command output = %q, process = %v", output, err)
			}
		})
	}
	t.Run("worker skips config", func(t *testing.T) {
		command := exec.Command(os.Args[0], "-test.run=^TestServeCLIHelper$", "--",
			"--config", invalid, "_microvm-worker", "invalid", "512", "0", "0")
		command.Env = append(os.Environ(), "SSHVM_TEST_CLI=1")
		output, err := command.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "worker CPU count") || strings.Contains(string(output), "yaml:") {
			t.Fatalf("command output = %q, process = %v", output, err)
		}
	})
}

func TestInformationalCommandsWithoutConfig(t *testing.T) {
	home := t.TempDir()
	broken := filepath.Join(home, "broken.yaml")
	if err := os.WriteFile(broken, []byte("microvm: [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"help", "serve"}, "--boot-timeout"},
		{[]string{"completion", "zsh"}, "#compdef"},
	} {
		for _, config := range [][]string{nil, {"--config", broken}} {
			args := []string{"-test.run=^TestServeCLIHelper$", "--"}
			args = append(args, config...)
			command := exec.Command(os.Args[0], append(args, tc.args...)...)
			command.Env = append(os.Environ(), "SSHVM_TEST_CLI=1", "HOME="+home)
			output, err := command.CombinedOutput()
			if err != nil || !bytes.Contains(output, []byte(tc.want)) {
				t.Errorf("%v: expected %q, got %q (%v)", command.Args[2:], tc.want, output, err)
			}
		}
	}
}

func TestServeAdmissionFlags(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(config, []byte("microvm: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ flag, want string }{
		{"--max-connections=0", "max-connections must be positive"},
		{"--max-connections=-1", "max-connections must be positive"},
		{"--boot-timeout=0", "boot-timeout must be positive"},
		{"--boot-timeout=-1s", "boot-timeout must be positive"},
		{"--max-connections=1", "microvm.kernel.path"},
		{"--boot-timeout=1s", "microvm.kernel.path"},
		{"--access-metrics", "access metrics require brokered access"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			command := exec.Command(os.Args[0], "-test.run=^TestServeCLIHelper$", "--", "--config", config, "serve", tc.flag)
			command.Env = append(os.Environ(), "SSHVM_TEST_CLI=1", "MICROVM.KERNEL.PATH=")
			output, err := command.CombinedOutput()
			if err == nil || !strings.Contains(string(output), tc.want) {
				t.Fatalf("want %q, got %s (%v)", tc.want, output, err)
			}
		})
	}
}

func TestServeCLIHelper(t *testing.T) {
	if os.Getenv("SSHVM_TEST_CLI") == "" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			rootCmd.SetArgs(os.Args[i+1:])
			Execute()
			return
		}
	}
	t.Fatal("missing CLI arguments")
}

func TestDefaultConfigDiagnostics(t *testing.T) {
	for _, scenario := range []string{"absent", "priority", "legacy only", "new before legacy", "malformed", "unreadable first", "unsearchable home", "inaccessible symlink target", "symlink loop", "dangling link", "removed link", "explicit with dangling link", "supported symlink", "directory candidate", "explicit bypass", "explicit fifo", "discovered fifo", "unsupported extension"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			base := filepath.Join(home, ".ssh-sandbox")
			first, second := base+".json", base+".yaml"
			write := func(path, content string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			link := func(target, name string) {
				t.Helper()
				if err := os.Symlink(target, name); err != nil {
					t.Fatal(err)
				}
			}
			deny := func(dir string) {
				t.Helper()
				if os.Geteuid() == 0 {
					t.Skip("mode-bit denial needs an unprivileged subprocess")
				}
				if err := os.Chmod(dir, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(dir, 0700) })
			}
			const jsonConfig = `{"microvm":{"kernel":{"path":"selected-json-kernel"}}}`
			const yamlConfig = "microvm:\n  kernel:\n    path: selected-yaml-kernel\n"
			args := []string{"serve"}
			var want, cause string
			if scenario != "absent" && scenario != "legacy only" && scenario != "dangling link" {
				write(second, yamlConfig)
			}
			switch scenario {
			case "absent":
				want, cause = base, "not found"
			case "priority":
				write(first, jsonConfig)
				want, cause = "selected-json-kernel", "microvm.kernel.path"
			case "legacy only":
				write(filepath.Join(home, ".ssh-container-on-demand.json"), jsonConfig)
				want, cause = "selected-json-kernel", "microvm.kernel.path"
			case "new before legacy":
				write(filepath.Join(home, ".ssh-container-on-demand.json"), jsonConfig)
				want, cause = "selected-yaml-kernel", "microvm.kernel.path"
			case "malformed":
				write(first, "{")
				want, cause = first, "unexpected end"
			case "unreadable first":
				write(first, jsonConfig)
				deny(first)
				want, cause = first, "permission denied"
			case "unsearchable home":
				deny(home)
				want, cause = first, "permission denied"
			case "inaccessible symlink target":
				dir := filepath.Join(home, "hidden")
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(dir, "config")
				write(file, jsonConfig)
				link(file, first)
				deny(dir)
				want, cause = first, "permission denied"
			case "symlink loop":
				link(first, first)
				want, cause = first, "too many levels"
			case "dangling link", "removed link", "explicit with dangling link":
				legacy := filepath.Join(home, ".ssh-container-on-demand.json")
				write(legacy, jsonConfig)
				link("missing.json", first)
				want, cause = first, "no such file"
				if scenario == "removed link" {
					if err := os.Remove(first); err != nil {
						t.Fatal(err)
					}
					want, cause = "selected-yaml-kernel", "microvm.kernel.path"
				}
				if scenario == "explicit with dangling link" {
					args = []string{"--config", legacy, "serve"}
					want, cause = "selected-json-kernel", "microvm.kernel.path"
				}
			case "supported symlink":
				file := filepath.Join(home, "config")
				link(file, first)
				write(file, jsonConfig)
				want, cause = "selected-json-kernel", "microvm.kernel.path"
			case "directory candidate":
				if err := os.Mkdir(first, 0700); err != nil {
					t.Fatal(err)
				}
				want, cause = "selected-yaml-kernel", "microvm.kernel.path"
			case "explicit fifo", "discovered fifo":
				if err := unix.Mkfifo(first, 0600); err != nil {
					t.Fatal(err)
				}
				if scenario == "explicit fifo" {
					args = []string{"--config", first, "serve"}
				}
				want, cause = first, "regular file"
			case "unsupported extension":
				path := filepath.Join(home, "config.unknown")
				write(path, yamlConfig)
				args = []string{"--config", path, "serve"}
				want, cause = path, "unsupported config"
			case "explicit bypass":
				link(first, first)
				args = []string{"--config", second, "serve"}
				want, cause = "selected-yaml-kernel", "microvm.kernel.path"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestServeCLIHelper$", "--"}, args...)...)
			command.Dir = t.TempDir()
			command.Env = append(os.Environ(), "SSHVM_TEST_CLI=1", "HOME="+home)
			output, err := command.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			msg := string(output)
			if !ok || exit.ExitCode() != 1 || strings.Count(msg, want) != 1 || !strings.Contains(strings.ToLower(msg), cause) || strings.Contains(msg, "listening for SSH connections") {
				t.Fatalf("command output %q, exit %v", output, err)
			}
		})
	}
}

func TestCanceledStartupSuppressesListener(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var logged bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(previous)
	if err := listenAndServe(ctx, "invalid listen address", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if logged.Len() != 0 {
		t.Fatal("canceled startup published readiness", logged.String())
	}
}
