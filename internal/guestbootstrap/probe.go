package main

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

func checkProbe(ctx context.Context, probe *exec.Cmd, marker string, status int) error {
	stdout, err := probe.StdoutPipe()
	if err != nil {
		return err
	}
	if err := probe.Start(); err != nil {
		return err
	}
	output, readErr := io.ReadAll(io.LimitReader(stdout, int64(len(marker)+1)))
	stdout.Close()
	runErr := probe.Wait()
	if err := errors.Join(readErr, ctx.Err()); err != nil {
		return err
	}
	var exit *exec.ExitError
	if !errors.As(runErr, &exit) || exit.ExitCode() != status || string(output) != marker {
		return errors.Join(errors.New("shell probe returned unexpected output or status"), runErr)
	}
	return nil
}
