package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestProbe(t *testing.T) {
	shell := filepath.Join(t.TempDir(), "sh")
	if err := os.Symlink("/bin/sh", shell); err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{"printf ok; exit 37", "printf bad; exit 37", "printf ok; exit 0", "exit 0", "exec sleep 10"} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		cmd := exec.CommandContext(ctx, shell, "-c", script)
		err := checkProbe(ctx, cmd, "ok", 37)
		cancel()
		if (err == nil) != (script == "printf ok; exit 37") || script == "exec sleep 10" && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(script, err)
		}
	}
}
