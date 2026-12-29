//go:build linux || (darwin && cgo)

package cmd

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/ncode/ssh-sandbox/internal/microvm"
	"github.com/spf13/viper"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"
)

type accessConfig struct {
	SPIFFE *struct {
		Socket   string
		ClientID string `yaml:"client_id"`
	}
	Sandbox    string
	Principals []struct {
		ID        string
		PublicKey string `yaml:"public_key"`
	}
	Policy struct {
		OpenFGA *struct {
			CAFile    string `yaml:"ca_file"`
			Endpoint  string
			StoreID   string `yaml:"store_id"`
			ModelID   string `yaml:"model_id"`
			TokenFile string `yaml:"token_file"`
		}
		Static *struct {
			Login   []string
			Connect map[string][]string
		}
	}
	Services []struct {
		ID     string
		SPIFFE *struct {
			PeerID string `yaml:"peer_id"`
		}
		GuestPort uint16 `yaml:"guest_port"`
		Address   string
		TLS       *struct {
			ServerName string `yaml:"server_name"`
			CAFile     string `yaml:"ca_file"`
		}
	}
}

var alias = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func loadAccess() (*accessConfig, error) {
	var c *accessConfig
	err := initConfig(func(ext string, data []byte) error {
		var err error
		c, err = parseAccess(ext, data)
		return err
	})
	return c, err
}

func configuredAccess(c *accessConfig, offline bool) (*microvm.Access, error) {
	if c == nil {
		if viper.IsSet("microvm.access") {
			return nil, errors.New("access requires a YAML or JSON mapping")
		}
		return nil, nil
	}
	if viper.IsSet("microvm.ssh_public_key") {
		return nil, errors.New("access conflicts with ssh_public_key")
	}
	a, err := c.enroll(offline)
	if err != nil {
		return nil, fmt.Errorf("microvm.access: %w", err)
	}
	return a, nil
}

func preflightAccess() (*microvm.Access, error) {
	c, err := loadAccess()
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errors.New("access configuration required")
	}
	offline, err := offlineMode(viper.GetViper())
	if err != nil {
		return nil, err
	}
	return configuredAccess(c, offline)
}

// Leave legacy YAML (including anchors) to the existing loader.
func hasAccess(root *yaml.Node) bool {
	type visit struct {
		node *yaml.Node
		vm   bool
	}
	seen := map[visit]bool{}
	var walk func(*yaml.Node, bool) bool
	walk = func(n *yaml.Node, vm bool) bool {
		if n == nil || seen[visit{n, vm}] {
			return false
		}
		seen[visit{n, vm}] = true
		switch n.Kind {
		case yaml.AliasNode:
			return walk(n.Alias, vm)
		case yaml.SequenceNode:
			for _, v := range n.Content {
				if walk(v, vm) {
					return true
				}
			}
		case yaml.MappingNode:
			for i := 0; i < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				if k.Kind == yaml.AliasNode {
					k = k.Alias
				}
				key := strings.ToLower(k.Value)
				if vm && key == "access" || !vm && key == "microvm.access" {
					return true
				}
				if key == "<<" && walk(v, vm) || !vm && key == "microvm" && walk(v, true) {
					return true
				}
			}
		}
		return false
	}
	return walk(root, false)
}

// Use the original mapping because Viper folds case and drops null entries.
func parseAccess(ext string, data []byte) (*accessConfig, error) {
	if ext != "yaml" && ext != "yml" && ext != "json" {
		return nil, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err == io.EOF {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !hasAccess(doc.Content[0]) {
		return nil, nil
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, errors.New("expected a single configuration document")
	}
	var block *yaml.Node
	var legacy bool
	var scan func(*yaml.Node, string) error
	scan = func(node *yaml.Node, path string) error {
		if node.Kind == yaml.AliasNode || node.Tag == "!!merge" {
			return errors.New("configuration aliases and merges are unsupported")
		}
		if node.Kind == yaml.MappingNode {
			seen := map[string]bool{}
			for i := 0; i < len(node.Content); i += 2 {
				k, v := node.Content[i], node.Content[i+1]
				key := strings.ToLower(k.Value)
				if k.Tag != "!!str" || seen[key] {
					return errors.New("invalid or duplicate configuration field")
				}
				seen[key] = true
				name := path + "." + key
				if name == ".microvm.access" {
					if path != ".microvm" || k.Value != "access" || v.Kind != yaml.MappingNode {
						return errors.New("invalid microvm.access mapping")
					}
					block = v
				}
				if name == ".microvm.ssh_public_key" {
					legacy = true
				}
				if err := scan(v, name); err != nil {
					return err
				}
			}
		} else {
			if strings.HasPrefix(path, ".microvm.access") && node.Kind == yaml.ScalarNode && node.Tag != "!!str" && !(strings.HasSuffix(path, ".guest_port") && node.Tag == "!!int") {
				return errors.New("invalid access field type")
			}
			for _, child := range node.Content {
				if err := scan(child, path); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := scan(doc.Content[0], ""); err != nil {
		return nil, err
	}
	if block == nil {
		return nil, nil
	}
	if legacy {
		return nil, errors.New("microvm.access conflicts with ssh_public_key")
	}
	raw, err := yaml.Marshal(block)
	if err != nil {
		return nil, err
	}
	dec = yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var c accessConfig
	if err := dec.Decode(&c); err != nil {
		return nil, errors.New("invalid microvm.access fields")
	}
	return &c, nil
}

func (c *accessConfig) enroll(offline bool) (*microvm.Access, error) {
	if offline || !alias.MatchString(c.Sandbox) || len(c.Principals) == 0 || (c.Policy.Static == nil) == (c.Policy.OpenFGA == nil) || c.Policy.Static != nil && c.Policy.Static.Login == nil {
		return nil, errors.New("expected online access with a sandbox, principals and one policy")
	}
	a := &microvm.Access{Sandbox: c.Sandbox, Keys: map[string]string{}, Connect: map[string]map[string]bool{}}
	ids := map[string]bool{}
	for _, p := range c.Principals {
		if !alias.MatchString(p.ID) || ids[p.ID] {
			return nil, errors.New("invalid or duplicate principal")
		}
		key, err := microvm.ReadLoginKey(p.PublicKey)
		if err != nil {
			return nil, fmt.Errorf("enroll %s: %w", p.ID, err)
		}
		if _, cert := key.(*ssh.Certificate); cert || a.Keys[string(key.Marshal())] != "" {
			return nil, errors.New("expected distinct raw public keys")
		}
		ids[p.ID] = true
		a.Keys[string(key.Marshal())] = p.ID
	}
	var err error
	if remote := c.Policy.OpenFGA; remote != nil {
		var roots *x509.CertPool
		if remote.CAFile != "" {
			roots, err = serviceRoots(remote.CAFile)
			if err != nil {
				return nil, err
			}
		}
		a.Remote, err = microvm.NewOpenFGA(remote.Endpoint, remote.StoreID, remote.ModelID, remote.TokenFile, roots)
	} else {
		a.Login, err = grants(ids, c.Policy.Static.Login)
	}
	if err != nil {
		return nil, err
	}
	a.Services = make(map[string]microvm.Service)
	ports := map[uint16]bool{}
	catalog := map[string]bool{}
	if c.SPIFFE != nil {
		path := c.SPIFFE.Socket
		id, err := spiffeid.FromString(c.SPIFFE.ClientID)
		info, statErr := os.Lstat(path)
		if err != nil || id.Path() == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path || statErr != nil || info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("invalid workload identity or local socket")
		}
		a.Workload = &microvm.Workload{Socket: path, Client: id}
	}
	used := false
	for _, s := range c.Services {
		target, err := netip.ParseAddrPort(s.Address)
		ip := target.Addr()
		if err != nil || !ip.IsGlobalUnicast() || ip.Is4In6() || ip.Zone() != "" || target.Port() == 0 || !alias.MatchString(s.ID) || catalog[s.ID] || s.GuestPort < 1024 || ports[s.GuestPort] {
			return nil, errors.New("invalid or duplicate service binding")
		}
		ports[s.GuestPort] = true
		catalog[s.ID] = true
		if s.SPIFFE != nil {
			peer, err := spiffeid.FromString(s.SPIFFE.PeerID)
			if err != nil || peer.Path() == "" || s.TLS != nil || a.Workload == nil || peer.TrustDomain() != a.Workload.Client.TrustDomain() {
				return nil, errors.New("invalid workload service peer")
			}
			used = true
			a.Services[s.ID] = microvm.Service{Address: target.String(), Port: s.GuestPort, Peer: peer}
			continue
		}
		if s.TLS == nil || s.TLS.ServerName == "" || strings.ContainsAny(s.TLS.ServerName, "*/ \t\n") {
			return nil, errors.New("expected explicit TLS server identity")
		}
		roots, err := serviceRoots(s.TLS.CAFile)
		if err != nil {
			return nil, err
		}
		a.Services[s.ID] = microvm.Service{Address: target.String(), Port: s.GuestPort, TLS: &tls.Config{ServerName: s.TLS.ServerName, RootCAs: roots, MinVersion: tls.VersionTLS12}}
	}
	if a.Workload != nil && !used {
		return nil, errors.New("unused workload identity")
	}
	if a.Remote != nil {
		return a, nil
	}
	if err := c.serviceGrants(a, ids, catalog); err != nil {
		return nil, err
	}
	return a, nil
}

func (c *accessConfig) serviceGrants(a *microvm.Access, ids, catalog map[string]bool) error {
	for name, list := range c.Policy.Static.Connect {
		if !catalog[name] {
			return errors.New("unknown service grant")
		}
		allowed, err := grants(ids, list)
		if err != nil {
			return err
		}
		a.Connect[name] = allowed
	}
	return nil
}

func grants(ids map[string]bool, list []string) (map[string]bool, error) {
	allowed := map[string]bool{}
	for _, id := range list {
		if !ids[id] || allowed[id] {
			return nil, errors.New("invalid or duplicate principal grant")
		}
		allowed[id] = true
	}
	return allowed, nil
}

func serviceRoots(path string) (*x509.CertPool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open service roots: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("expected regular service roots file")
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	roots := x509.NewCertPool()
	if err != nil || len(data) > limit || !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("invalid service roots")
	}
	return roots, nil
}
