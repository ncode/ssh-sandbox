//go:build linux || (darwin && cgo)

package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestAccessConfig(t *testing.T) {
	if c, err := parseAccess("yaml", []byte("metadata: {access: private}\nkey: &key public\nmicrovm: {ssh_public_key: *key}")); err != nil || c != nil {
		t.Fatal(c, err)
	}
	for _, vm := range []string{"*vm", "{<<: *vm}", "{<<: [*vm]}"} {
		if _, err := parseAccess("yaml", []byte("defaults: &vm {ssh_public_key: key.pub, access: null}\nmicrovm: "+vm)); err == nil {
			t.Fatalf("accepted inherited access via %s", vm)
		}
	}
	for _, bad := range []string{"access: null", "access: {}\n  access: {}", "access: {}\n  ssh_public_key: null", "access: {other: a}", "access: {sandbox: 1}", "access: {policy: {static: {login: [null]}}}", "access: {sandbox: a, sandbox: b}", "ACCESS: {}"} {
		if _, err := parseAccess("yaml", []byte("microvm:\n  "+bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	key := ssh.MarshalAuthorizedKey(signer.PublicKey())
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(keyPath, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(key)
	cfg, err := parseAccess("yaml", []byte("microvm:\n  access:\n    sandbox: build\n    principals: [{id: reader, public_key: "+keyPath+"}]\n    policy: {static: {login: [reader]}}"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.enroll(true); err == nil {
		t.Fatal("offline access")
	}
	a, err := cfg.enroll(false)
	if err != nil {
		t.Fatal(err)
	}
	other := cfg.Principals[0]
	other.ID = "other"
	cfg.Principals = append(cfg.Principals, other)
	if _, err := cfg.enroll(false); err == nil {
		t.Fatal("duplicate key")
	}
	cfg.Principals[1].PublicKey = keyPath + ".missing"
	if _, err := cfg.enroll(false); err == nil {
		t.Fatal("missing second key")
	}
	cfg.Principals = cfg.Principals[:1]
	cert := &ssh.Certificate{Key: signer.PublicKey(), CertType: ssh.UserCert, ValidPrincipals: []string{"shell"}}
	if err := cert.SignCert(rand.Reader, signer); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{append([]byte("restrict "), key...), ssh.MarshalAuthorizedKey(cert)} {
		write(bad)
		if _, err := cfg.enroll(false); err == nil {
			t.Fatal("accepted invalid key")
		}
	}
	if a.Keys[string(signer.PublicKey().Marshal())] != "reader" {
		t.Fatal("validated key changed")
	}
}

func TestStaticGrants(t *testing.T) {
	ids := map[string]bool{"reader": true}
	for _, list := range [][]string{{"*"}, {"other"}, {"reader", "reader"}} {
		if _, err := grants(ids, list); err == nil {
			t.Fatal(list)
		}
	}
	if got, err := grants(ids, nil); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	cfg, err := parseAccess("yaml", []byte("microvm: {access: {policy: {static: {connect: {build: [reader]}}}}}"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.serviceGrants(nil, ids, nil) == nil {
		t.Fatal("dangling service")
	}
}
