package dotfiles

import (
	"errors"
	"io/fs"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	Directory  string
	Repository string
	Ref        string
	Install    string
	Timeout    time.Duration
	Cache      bool
}

func (c Config) Validate(offline bool) error {
	if (c.Directory == "") == (c.Repository == "") {
		return errors.New("microvm.dotfiles requires exactly one directory or repository")
	}
	if c.Timeout <= 0 || (c.Install != "" && (!fs.ValidPath(c.Install) || c.Install == "." || strings.ContainsRune(c.Install, 0))) {
		return errors.New("invalid dotfiles timeout or installer path")
	}
	if c.Directory != "" {
		if c.Ref != "" {
			return errors.New("dotfiles ref requires a repository")
		}
		return nil
	}
	u, err := url.Parse(c.Repository)
	if err != nil || u.Hostname() == "" || u.Path == "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "ssh") || (u.User != nil && (u.Scheme != "ssh" || strings.Contains(u.User.String(), ":"))) || strings.ContainsAny(u.Path, "\r\n\x00") {
		return errors.New("use a credential-free HTTPS or SSH dotfiles repository URL")
	}
	if offline && !c.Cache {
		return errors.New("offline Git dotfiles require caching")
	}
	return nil
}
