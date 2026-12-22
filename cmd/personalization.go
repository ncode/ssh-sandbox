//go:build linux || (darwin && cgo)

package cmd

import (
	"errors"
	"time"

	"github.com/mitchellh/mapstructure"
	"github.com/ncode/ssh-sandbox/internal/dotfiles"
	"github.com/spf13/viper"
)

func personalization(v *viper.Viper) (string, bool, *dotfiles.Config, error) {
	shell := "/bin/sh"
	offline := false
	var ok bool
	if v.IsSet("microvm.shell") {
		shell, ok = v.Get("microvm.shell").(string)
		if !ok || shell == "" {
			return "", false, nil, errors.New("invalid microvm.shell")
		}
	}
	if v.IsSet("microvm.offline") {
		offline, ok = v.Get("microvm.offline").(bool)
		if !ok {
			return "", false, nil, errors.New("microvm.offline must be boolean")
		}
	}
	if !v.IsSet("microvm.dotfiles") {
		return shell, offline, nil, nil
	}
	if v.IsSet("microvm.dotfiles.timeout") {
		if _, ok := v.Get("microvm.dotfiles.timeout").(string); !ok {
			return "", false, nil, errors.New("microvm.dotfiles.timeout requires a duration such as 30s")
		}
	}
	c := dotfiles.Config{Cache: true, Timeout: 30 * time.Second}
	if v.UnmarshalKey("microvm.dotfiles", &c, func(d *mapstructure.DecoderConfig) { d.ErrorUnused = true; d.WeaklyTypedInput = false }) != nil {
		return "", false, nil, errors.New("invalid microvm.dotfiles settings")
	}
	return shell, offline, &c, c.Validate(offline)
}
