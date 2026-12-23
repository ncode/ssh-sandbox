//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/spiffe/go-spiffe/v2/proto/spiffe/workload"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
)

func testIssuer(t *testing.T) func(spiffeid.ID, time.Duration) *workload.X509SVID {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return func(id spiffeid.ID, ttl time.Duration) *workload.X509SVID {
		p, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		leaf := &x509.Certificate{SerialNumber: big.NewInt(2), URIs: []*url.URL{id.URL()}, KeyUsage: x509.KeyUsageDigitalSignature, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(ttl)}
		der, err := x509.CreateCertificate(rand.Reader, leaf, ca, p, key)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return &workload.X509SVID{SpiffeId: id.String(), X509Svid: der, X509SvidKey: raw, Bundle: root, Hint: "same"}
	}
}

func TestWorkloadRotation(t *testing.T) {
	issue := testIssuer(t)
	client := spiffeid.RequireFromString("spiffe://example.org/client")
	peer := spiffeid.RequireFromString("spiffe://example.org/app")
	w := &Workload{Client: client}
	entry := issue(client, time.Minute)
	app := issue(peer, time.Minute)
	parse := func(items ...*workload.X509SVID) *credential {
		return w.parse(&workload.X509SVIDResponse{Svids: items})
	}
	if parse() != nil || parse(entry, entry) != nil || parse(app) != nil || parse(issue(client, -time.Second)) != nil || parse(&workload.X509SVID{}) != nil {
		t.Fatal("invalid snapshot")
	}
	if bound, _ := w.bind(peer); bound != nil {
		t.Fatal("missing source")
	}
	w.replace(t.Context(), parse(app, entry))
	bound, config := w.bind(peer)
	if bound == nil {
		t.Fatal("missing binding")
	}
	for _, item := range []*workload.X509SVID{entry, issue(peer, -time.Second), testIssuer(t)(peer, time.Minute), app} {
		chain, err := x509.ParseCertificates(item.X509Svid)
		if err != nil {
			t.Fatal(err)
		}
		if (config.VerifyConnection(tls.ConnectionState{PeerCertificates: chain}) == nil) != (item == app) {
			t.Fatal("incorrect peer validation")
		}
	}
	original := bound.expiry
	w.replace(t.Context(), parse(issue(client, 2*time.Minute)))
	if !bound.valid() || bound.expiry != original {
		t.Fatal("rotation changed stream deadline")
	}
	if _, err := config.GetClientCertificate(&tls.CertificateRequestInfo{}); err == nil {
		t.Fatal("stale handshake")
	}
	w.replace(t.Context(), parse(testIssuer(t)(client, time.Minute)))
	if bound.valid() {
		t.Fatal("lost trust retained")
	}
	b, _ := w.bind(peer)
	w.replace(t.Context(), nil)
	if b.valid() {
		t.Fatal("source loss retained")
	}
	broker, _ := testBroker(t)
	broker.access.Workload = w
	w.replace(t.Context(), parse(entry))
	var payload bytes.Buffer
	archive, err := broker.prepare(new(connection))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if _, err := payload.ReadFrom(archive); err != nil {
		t.Fatal(err)
	}
	for _, marker := range [][]byte{entry.X509SvidKey, entry.X509Svid, []byte(client.String())} {
		if bytes.Contains(payload.Bytes(), marker) {
			t.Fatal("workload material in guest")
		}
	}
}

func TestWorkloadHandshakeWithdrawal(t *testing.T) {
	issue := testIssuer(t)
	client := spiffeid.RequireFromString("spiffe://example.org/client")
	peer := spiffeid.RequireFromString("spiffe://example.org/app")
	w := &Workload{Client: client}
	app := &Workload{Client: peer}
	snapshot := &workload.X509SVIDResponse{Svids: []*workload.X509SVID{issue(client, time.Minute), issue(peer, time.Minute)}}
	server := app.parse(snapshot)
	for _, auth := range []tls.ClientAuthType{tls.NoClientCert, tls.RequireAndVerifyClientCert} {
		w.replace(t.Context(), w.parse(snapshot))
		bound, config := w.bind(peer)
		a, z := brokerPair(t)
		upstream := tls.Server(a, &tls.Config{Certificates: []tls.Certificate{server.cert}, ClientAuth: auth, ClientCAs: server.roots})
		result := make(chan error, 1)
		go func() { result <- upstream.Handshake() }()
		conn := tls.Client(z, config)
		if err := conn.Handshake(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if bound.sent != (auth != tls.NoClientCert) {
			t.Fatal("client authentication misreported")
		}
		stop := context.AfterFunc(bound.material.trust, func() { z.Close() })
		defer stop()
		go w.replace(t.Context(), nil)
		if _, err := conn.Read(make([]byte, 1)); err == nil || bound.valid() {
			t.Fatal("blocked stream survived withdrawal")
		}
		a.Close()
	}
}
