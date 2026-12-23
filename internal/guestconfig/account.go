package guestconfig

import (
	"errors"
	"io/fs"
	"math"
	"path"
	"regexp"
	"strings"
	"time"
)

var usernamePattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

const (
	ReadyRequest   = "sandbox-ready-v1"
	ServiceChannel = "sandbox-service-v1"
	MaxStreams     = 16
)

type Account struct {
	Services     map[string]uint16 `json:"services,omitempty"`
	Install      string            `json:"install,omitempty"`
	SetupTimeout time.Duration     `json:"setup_timeout,omitempty"`
	Shell        string            `json:"shell,omitempty"`
	Username     string            `json:"username"`
	UID          uint64            `json:"uid"`
}

func (a Account) LoginShell() string {
	if a.Shell == "" {
		return "/bin/sh"
	}
	return a.Shell
}

func (a Account) Validate() error {
	if a.SetupTimeout < 0 || a.Install != "" && (a.SetupTimeout == 0 || !fs.ValidPath(a.Install) || a.Install == "." || strings.ContainsRune(a.Install, 0)) {
		return errors.New("invalid guest dotfiles setup")
	}
	if s := a.LoginShell(); !path.IsAbs(s) || s == "/" || path.Clean(s) != s || strings.ContainsAny(s, ":\n\r\x00") {
		return errors.New("microvm.shell requires a clean absolute path")
	}
	if !usernamePattern.MatchString(a.Username) || a.Username == "root" {
		return errors.New("microvm.username must be a non-root Linux username (1-32 lowercase letters, digits, underscores or hyphens, starting with a letter or underscore)")
	}
	if a.UID == 0 || a.UID >= math.MaxUint32 {
		return errors.New("microvm.uid must be between 1 and 4294967294")
	}
	return nil
}

func (a Account) Home() string { return "/home/" + a.Username }

// ValidOwnership reports whether both tar IDs represent Linux inode owners.
func ValidOwnership(uid, gid int) bool {
	return uint64(uid) < math.MaxUint32 && uint64(gid) < math.MaxUint32
}
