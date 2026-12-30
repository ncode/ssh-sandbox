//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/spiffe/go-spiffe/v2/proto/spiffe/workload"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"github.com/spiffe/go-spiffe/v2/svid/x509svid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
)

type Workload struct {
	Socket  string
	Client  spiffeid.ID
	current atomic.Pointer[credential]
}

type credential struct {
	cert    tls.Certificate
	roots   *x509.CertPool
	expires time.Time
	trust   context.Context
	revoke  context.CancelFunc
}

var errIdentity = errors.New("workload identity unavailable")

func verifyIdentity(chain []*x509.Certificate, roots *x509.CertPool, id spiffeid.ID, usage x509.ExtKeyUsage) (time.Time, error) {
	if len(chain) == 0 || roots == nil {
		return time.Time{}, errIdentity
	}
	leaf := chain[0]
	got, err := x509svid.IDFromCert(leaf)
	if err != nil || got != id || leaf.IsCA || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || leaf.KeyUsage&(x509.KeyUsageCertSign|x509.KeyUsageCRLSign) != 0 {
		return time.Time{}, errIdentity
	}
	intermediates := x509.NewCertPool()
	for _, cert := range chain[1:] {
		intermediates.AddCert(cert)
	}
	paths, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{usage}})
	if err != nil {
		return time.Time{}, errIdentity
	}
	expiry := leaf.NotAfter
	for _, cert := range paths[0] {
		if cert.NotAfter.Before(expiry) {
			expiry = cert.NotAfter
		}
	}
	return expiry, nil
}

// Inspect every entry before hint selection so duplicates cannot hide behind a shared hint.
func (w *Workload) parse(update *workload.X509SVIDResponse) *credential {
	if update == nil || len(update.Crl) != 0 {
		return nil
	}
	var result *credential
	for _, item := range update.Svids {
		if item == nil {
			return nil
		}
		s, err := x509svid.ParseRaw(item.X509Svid, item.X509SvidKey)
		if err != nil || s.ID.String() != item.SpiffeId {
			return nil
		}
		if s.ID != w.Client {
			continue
		}
		if result != nil {
			return nil
		}
		authorities, err := x509.ParseCertificates(item.Bundle)
		if err != nil || len(authorities) == 0 {
			return nil
		}
		roots := x509.NewCertPool()
		for _, ca := range authorities {
			if !ca.IsCA {
				return nil
			}
			roots.AddCert(ca)
		}
		expiry, err := verifyIdentity(s.Certificates, roots, w.Client, x509.ExtKeyUsageClientAuth)
		if err != nil {
			return nil
		}
		result = &credential{roots: roots, expires: expiry}
		result.cert.PrivateKey = s.PrivateKey
		result.cert.Leaf = s.Certificates[0]
		for _, cert := range s.Certificates {
			result.cert.Certificate = append(result.cert.Certificate, cert.Raw)
		}
	}
	return result
}

// The single watch owns replacement. Leaf rotation preserves the old stream deadlines.
func (w *Workload) replace(ctx context.Context, next *credential) {
	old := w.current.Load()
	if old != nil && next != nil && !next.expires.Before(old.expires) && old.roots.Equal(next.roots) && time.Now().Before(old.expires) {
		next.trust, next.revoke = old.trust, old.revoke
	} else {
		if old != nil {
			old.revoke()
		}
		if next != nil {
			next.trust, next.revoke = context.WithCancel(ctx)
		}
	}
	w.current.Store(next)
}

func (w *Workload) start(parent context.Context) error {
	if _, err := w.watch(parent); err != nil {
		return errIdentity
	}
	return nil
}

func (w *Workload) usable(now time.Time) *credential {
	c := w.current.Load()
	if c == nil || c.trust.Err() != nil || !now.Before(c.expires) {
		return nil
	}
	return c
}

// watch returns a completion signal for callers that must join the watch.
func (w *Workload) watch(parent context.Context) (<-chan struct{}, error) {
	ctx, cancel := context.WithCancel(parent)
	ready := make(chan struct{}, 1)
	done := make(chan struct{})
	addr := url.URL{Scheme: "unix", Path: w.Socket}
	conn, err := grpc.NewClient(addr.String(), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithNoProxy(), grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 30 * time.Second, Timeout: 5 * time.Second}))
	if err != nil {
		cancel()
		return nil, errIdentity
	}
	go func() {
		defer close(done)
		defer conn.Close()
		defer cancel()
		client := workload.NewSpiffeWorkloadAPIClient(conn)
		for ctx.Err() == nil {
			stream, err := client.FetchX509SVID(metadata.NewOutgoingContext(ctx, metadata.Pairs("workload.spiffe.io", "true")), &workload.X509SVIDRequest{})
			for err == nil {
				update, recvErr := stream.Recv()
				if recvErr != nil {
					break
				}
				next := w.parse(update)
				w.replace(ctx, next)
				if next != nil {
					select {
					case ready <- struct{}{}:
					default:
					}
				}
			}
			w.replace(ctx, nil)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	err = errIdentity
	select {
	case <-ready:
		if w.usable(time.Now()) != nil && ctx.Err() == nil {
			return done, nil
		}
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(10 * time.Second):
		err = context.DeadlineExceeded
	}
	cancel()
	<-done
	return nil, err
}

type binding struct {
	source   *Workload
	material *credential
	expiry   time.Time
	sent     bool
}

func (b *binding) valid() bool {
	if b == nil {
		return true
	}
	current := b.source.current.Load()
	return current != nil && b.material.trust.Err() == nil && time.Now().Before(current.expires) && time.Now().Before(b.expiry)
}

func (w *Workload) bind(peer spiffeid.ID) (*binding, *tls.Config) {
	if w == nil {
		return nil, nil
	}
	c := w.current.Load()
	if c == nil {
		return nil, nil
	}
	b := &binding{source: w, material: c, expiry: c.expires}
	if !b.valid() {
		return nil, nil
	}
	return b, &tls.Config{
		MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
		// URI SAN and dedicated chain verification replace DNS verification.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			expiry, err := verifyIdentity(state.PeerCertificates, c.roots, peer, x509.ExtKeyUsageServerAuth)
			if err != nil {
				return err
			}
			if expiry.Before(b.expiry) {
				b.expiry = expiry
			}
			return nil
		},
		GetClientCertificate: func(req *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			if !b.valid() || w.current.Load() != c || req.SupportsCertificate(&c.cert) != nil {
				return nil, errIdentity
			}
			b.sent = true
			return &c.cert, nil
		},
	}
}
