//go:build linux || (darwin && cgo)

package cmd

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/ncode/ssh-sandbox/internal/microvm"
	"github.com/spf13/cobra"
)

type accessReport struct {
	Version int    `json:"version"`
	Config  string `json:"config"`
	microvm.Readiness
}

func (r accessReport) write(w io.Writer) error {
	if err := json.NewEncoder(w).Encode(r); err != nil {
		return errors.New("cannot write access check result")
	}
	if r.Result != "pass" {
		return errors.New("access check failed")
	}
	return nil
}

func init() {
	var want microvm.Expectations
	invalid := accessReport{Version: 1, Config: "skipped", Readiness: microvm.Readiness{
		Result: "invalid_input", Workload: "skipped", Login: "skipped", Connect: "skipped",
	}}
	check := &cobra.Command{
		Use:          "check-access",
		Short:        "Check access configuration and expected decisions without starting a guest",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if len(args) != 0 || !want.Valid() {
				return invalid.write(out)
			}
			a, err := preflightAccess()
			if err != nil {
				report := invalid
				report.Config, report.Result = "invalid", "invalid_config"
				return report.write(out)
			}
			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			return accessReport{Version: 1, Config: "valid", Readiness: a.Probe(ctx, want)}.write(out)
		},
	}
	check.SetFlagErrorFunc(func(cmd *cobra.Command, _ error) error {
		return invalid.write(cmd.OutOrStdout())
	})
	// Each expectation must have exactly one unambiguous value.
	option := func(name, usage string, dest *string) {
		check.Flags().Func(name, usage, func(value string) error {
			if *dest != "" || value == "" {
				return errors.New("empty or repeated value")
			}
			*dest = value
			return nil
		})
	}
	option("config", "configuration `file`", &cfgFile)
	option("principal", "enrolled principal `alias`", &want.Principal)
	option("expect-login", "expected login `allow|deny`", &want.Login)
	option("service", "configured service `alias`", &want.Service)
	option("expect-connect", "expected service `allow|deny`", &want.Connect)
	rootCmd.AddCommand(check)
}
