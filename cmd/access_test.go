//go:build linux || (darwin && cgo)

package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte(rand.Text()), 0600); err != nil {
		t.Fatal(err)
	}
	remote := "openfga: {endpoint: https://example.org, store_id: 01ARZ3NDEKTSV4RRFFQ69G5FAV, model_id: 01ARZ3NDEKTSV4RRFFQ69G5FAV, token_file: " + token + "}"
	for i, policy := range []string{remote, remote + ", static: {login: [reader]}", strings.Replace(remote, "01ARZ", "short", 1), remote} {
		if i == 3 {
			if err := os.Chmod(token, 0644); err != nil {
				t.Fatal(err)
			}
		}
		parsed, err := parseAccess("yaml", []byte("microvm:\n  access:\n    sandbox: build\n    principals: [{id: reader, public_key: "+keyPath+"}]\n    policy: {"+policy+"}"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parsed.enroll(false); (err == nil) != (i == 0) {
			t.Fatal(i, err)
		}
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

func TestServiceConfiguration(t *testing.T) {
	endpoint := httptest.NewTLSServer(nil)
	defer endpoint.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: endpoint.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "reader.pub")
	if err := os.WriteFile(path, ssh.MarshalAuthorizedKey(key.PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	input := "microvm:\n  access:\n    sandbox: build\n    principals: [{id: reader, public_key: " + path + "}]\n    policy: {static: {login: [reader], connect: {app: [reader]}}}\n    services: [{id: app, guest_port: 9090, address: '192.0.2.1:443', tls: {server_name: app.example.org, ca_file: " + ca + "}}]"
	cfg, err := parseAccess("yaml", []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.enroll(false); err != nil {
		t.Fatal(err)
	}
	short, err := os.MkdirTemp("/tmp", "api-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(short)
	socket, err := net.Listen("unix", filepath.Join(short, "api"))
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	source := "    spiffe: {socket: " + socket.Addr().String() + ", client_id: spiffe://example.org/client}\n"
	mtls := strings.Replace(input, "    services:", source+"    services:", 1)
	peer := "spiffe: {peer_id: spiffe://example.org/app}"
	valid := strings.Replace(mtls, "tls: {server_name: app.example.org, ca_file: "+ca+"}", peer, 1)
	for i, data := range []string{valid, mtls, strings.Replace(valid, source, "", 1), strings.Replace(valid, "example.org/app", "other.org/app", 1), strings.Replace(valid, socket.Addr().String(), path, 1), strings.Replace(mtls, "tls: {", peer+", tls: {", 1)} {
		parsed, err := parseAccess("yaml", []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parsed.enroll(false); (err == nil) != (i == 0) {
			t.Fatal(i, err)
		}
	}
	route := cfg.Services[0]
	for _, bad := range []string{"localhost:443", "127.0.0.1:443", "169.254.1.1:443", "[::ffff:192.0.2.1]:443", "0.0.0.0:0", "224.0.0.1:443"} {
		cfg.Services[0].Address = bad
		if _, err := cfg.enroll(false); err == nil {
			t.Fatal(bad)
		}
	}
	cfg.Services[0] = route
	cfg.Services = append(cfg.Services, route)
	cfg.Services[1].ID = "other"
	if _, err := cfg.enroll(false); err == nil {
		t.Fatal("shared port")
	}
	cfg.Services = cfg.Services[:1]
	cfg.Services[0].TLS.CAFile = ca + ".missing"
	if _, err := cfg.enroll(false); err == nil {
		t.Fatal("missing trust")
	}
}
