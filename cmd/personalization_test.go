//go:build linux || (darwin && cgo)

package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
)

func TestPersonalization(t *testing.T) {
	for _, s := range []string{"{}", "{directory: /tmp, repository: bad}", "{repository: 'https://me:SECRET@example.org/x'}", "{directory: /tmp, timeout: -1s}", "{directory: /tmp, timeout: bad}", "{directory: /tmp, timeout: 30}", "{repository: 'ssh://git@example.org/x', cache: false}", "{directory: /tmp, install: ../bad}"} {
		v := viper.New()
		v.SetConfigType("yaml")
		if err := v.ReadConfig(strings.NewReader("microvm:\n  offline: true\n  dotfiles: " + s)); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := personalization(v); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("failed rejection: %v", err)
		}
	}
	v := viper.New()
	if shell, off, c, e := personalization(v); shell != "/bin/sh" || off || c != nil || e != nil {
		t.Fatal(shell, off, c, e)
	}
	v.Set("microvm.dotfiles.repository", "ssh://git@example.org/x")
	if _, _, c, e := personalization(v); e != nil || !c.Cache || c.Timeout != 30*time.Second {
		t.Fatal(c, e)
	}
	v.Set("microvm.dotfiles.timeout", "45s")
	if _, _, c, e := personalization(v); e != nil || c.Timeout != 45*time.Second {
		t.Fatal(c, e)
	}
}
