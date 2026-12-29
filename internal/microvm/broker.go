//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"log"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"golang.org/x/crypto/ssh"
)

type Access struct {
	Metrics  bool
	Remote   *OpenFGA
	Workload *Workload
	Services map[string]Service
	Sandbox  string
	Keys     map[string]string
	Login    map[string]bool
	Connect  map[string]map[string]bool
}

type broker struct {
	access   *Access
	check    authorize
	revision string
	audit    *auditLog
	metrics  *accessMetrics
	account  guestconfig.Account
	payload  []byte
	server   ssh.ServerConfig
}

type connection struct {
	*ssh.ServerConn
	decision
	login         *lease
	broker        *broker
	armed, active atomic.Bool
	channels      <-chan ssh.NewChannel
	inner         ssh.ClientConfig
}

// Closing the socket alone cannot unblock an SSH mux delivering queued opens during boot.
func (c *connection) Close() error {
	err := c.ServerConn.Close()
	for range c.channels {
	}
	return err
}

func (s *Server) EnableAccess(ctx context.Context, a *Access, account guestconfig.Account, payload []byte) error {
	if len(bootstrap) == 0 {
		return errors.New("guest bootstrap is not embedded; build the service with make")
	}
	raw, err := persistentHostKey(ctx, (*os.File).Sync, true)
	if err != nil {
		return err
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return err
	}
	log.Printf("Access SSH host key fingerprint: %s", ssh.FingerprintSHA256(signer.PublicKey()))
	if a.Workload != nil {
		if err := a.Workload.start(ctx); err != nil {
			return err
		}
	}
	s.broker = newBroker(a, account, payload, signer)

	return nil
}

func newBroker(a *Access, account guestconfig.Account, payload []byte, signer ssh.Signer) *broker {
	if len(a.Services) > 0 {
		account.Services = make(map[string]uint16)
		for name, s := range a.Services {
			account.Services[name] = s.Port
		}
	}
	b := &broker{access: a, check: a.check, account: account, payload: payload}
	if a.Metrics {
		b.metrics = &accessMetrics{source: a.Workload}
	}
	if a.Remote != nil {
		b.revision = a.Remote.model
	} else {
		b.revision = rand.Text()
	}
	b.server.AddHostKey(signer)
	b.server.PublicKeyCallback = func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		principal := a.Keys[string(key.Marshal())]
		if c.User() != account.Username || principal == "" {
			return nil, errors.New("key rejected")
		}
		return &ssh.Permissions{Extensions: map[string]string{"principal": principal}}, nil
	}
	return b
}

func (b *broker) admit(ctx context.Context, client net.Conn, cancel context.CancelFunc, timeout time.Duration) (*connection, error) {
	if err := client.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	server, channels, requests, err := ssh.NewServerConn(client, &b.server)
	if err != nil {
		b.record(decision{Sandbox: b.access.Sandbox}, "login", "deny", "authentication_failed")
		return nil, errors.New("SSH authentication failed")
	}
	go ssh.DiscardRequests(requests)
	c := &connection{broker: b, ServerConn: server, channels: channels}
	if err := client.SetDeadline(time.Time{}); err != nil {
		c.Close()
		return nil, err
	}
	// Only the completed handshake binds a key. Unsigned probes can name any enrolled principal.
	c.decision = decision{checks: newChecks(), Principal: server.Permissions.Extensions["principal"], Connection: rand.Text(), Sandbox: b.access.Sandbox}
	b.record(c.decision, "login", "verified", "signature")
	go func() { server.Wait(); cancel() }()
	if tcp, ok := client.(*net.TCPConn); ok {
		raw, err := tcp.SyscallConn()
		if err != nil {
			c.Close()
			return nil, err
		}
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					var state error
					if err := raw.Control(func(fd uintptr) { state = checkTCPPeer(int(fd)) }); err != nil || state != nil {
						cancel()
						return
					}
				}
			}
		}()
	}
	c.login = b.grant(ctx, cancel, c.decision)
	if c.login == nil || ctx.Err() != nil {
		c.Close()
		return nil, errors.New("login denied")
	}
	return c, nil
}

func (b *broker) prepare(c *connection) (*os.File, error) {
	var guest bytes.Buffer
	if err := generateHostKey(&guest); err != nil {
		return nil, err
	}

	host, err := ssh.ParsePrivateKey(guest.Bytes())
	if err != nil {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, err
	}
	c.inner = ssh.ClientConfig{User: b.account.Username, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.FixedHostKey(host.PublicKey())}
	return bootArchive(signer.PublicKey(), guest.Bytes(), b.account, b.payload)
}

func (c *connection) bridge(ctx context.Context, guest net.Conn) error {
	stop := context.AfterFunc(ctx, func() { guest.Close() })
	defer stop()
	if err := guest.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return err
	}
	inner, channels, requests, err := ssh.NewClientConn(leasedConn{guest, c.login}, "guest:22", &c.inner)
	c.inner.Auth = nil
	if err != nil {
		return errors.New("inner SSH authentication failed")
	}
	defer inner.Close()
	if err := guest.SetDeadline(time.Time{}); err != nil {
		return err
	}
	streams, cancel := context.WithCancel(ctx)
	defer cancel()
	go c.activate(streams, requests)
	go c.serveStreams(streams, inner, channels)
	done := make(chan struct{})
	go func() { inner.Wait(); close(done) }()
	slots := make(chan struct{}, 16)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errors.New("guest SSH connection ended")
		case ch, ok := <-c.channels:
			if !ok {
				return nil
			}
			if ch.ChannelType() != "session" || len(ch.ExtraData()) != 0 {
				ch.Reject(ssh.Prohibited, "unsupported channel")
				continue
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); c.bridgeSession(inner, ch) }()
			default:
				ch.Reject(ssh.ResourceShortage, "session limit")
			}
		}
	}
}
