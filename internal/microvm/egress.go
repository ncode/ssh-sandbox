//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"github.com/ncode/ssh-sandbox/internal/proxy"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"golang.org/x/crypto/ssh"
)

type Service struct {
	Peer    spiffeid.ID
	Address string
	Port    uint16
	TLS     *tls.Config
}

func (c *connection) activate(ctx context.Context, requests <-chan *ssh.Request) {
	for r := range requests {
		ok := r.Type == guestconfig.ReadyRequest && r.WantReply && len(r.Payload) == 0 && len(c.broker.access.Services) > 0 && c.armed.Load() && ctx.Err() == nil && c.login.valid() && c.active.CompareAndSwap(false, true)
		r.Reply(ok, nil)
	}
}

type openBudget struct {
	last   time.Time
	tokens float64
}

func (b *openBudget) allow(now time.Time) bool {
	if b.last.IsZero() {
		b.tokens = 32
	} else {
		b.tokens = min(32, b.tokens+now.Sub(b.last).Seconds()*32)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func serviceName(data []byte) string {
	var request struct{ ID string }
	if len(data) > 67 || ssh.Unmarshal(data, &request) != nil {
		return ""
	}
	return request.ID
}

func (c *connection) serveStreams(ctx context.Context, inner ssh.Conn, opens <-chan ssh.NewChannel) {
	slots := make(chan struct{}, guestconfig.MaxStreams)
	var budget openBudget
	for open := range opens {
		if !budget.allow(time.Now()) || !c.active.Load() || ctx.Err() != nil || open.ChannelType() != guestconfig.ServiceChannel {
			open.Reject(ssh.Prohibited, "service unavailable")
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				c.connect(ctx, inner, open)
			}()
		default:
			open.Reject(ssh.ResourceShortage, "stream limit")
		}
	}
}

func (c *connection) connect(parent context.Context, inner ssh.Conn, open ssh.NewChannel) {
	name := serviceName(open.ExtraData())
	service, ok := c.broker.access.Services[name]
	if !ok || !c.login.valid() || parent.Err() != nil {
		open.Reject(ssh.Prohibited, "service unavailable")
		return
	}
	d := c.decision
	d.Service = name
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	grant := c.broker.grant(ctx, cancel, d)
	if grant == nil || ctx.Err() != nil || !c.login.valid() {
		open.Reject(ssh.Prohibited, "service unavailable")
		return
	}
	config := service.TLS
	var bound *binding
	if !service.Peer.IsZero() {
		bound, config = c.broker.access.Workload.bind(service.Peer)
		if bound == nil {
			open.Reject(ssh.ConnectionFailed, "service unavailable")
			return
		}
		defer context.AfterFunc(bound.material.trust, cancel)()
	}
	dial, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	raw, err := new(net.Dialer).DialContext(dial, "tcp", service.Address)
	if err != nil {
		open.Reject(ssh.ConnectionFailed, "service unavailable")
		return
	}
	defer raw.Close()
	interrupt := context.AfterFunc(ctx, func() { raw.Close() })
	defer interrupt()
	upstream := tls.Client(raw, config)
	err = upstream.HandshakeContext(dial)
	stop()
	if bound != nil {
		if !bound.sent || !bound.valid() || bound.source.current.Load() != bound.material {
			err = errIdentity
		}
		timer := time.AfterFunc(time.Until(bound.expiry), cancel)
		defer timer.Stop()
	}
	if err != nil || ctx.Err() != nil || !grant.valid() || !c.login.valid() {
		open.Reject(ssh.ConnectionFailed, "service unavailable")
		return
	}
	// A peer that stops reading the open confirmation cannot keep a dial alive.
	watchdog := time.AfterFunc(5*time.Second, func() { inner.Close() })
	ch, requests, err := open.Accept()
	watchdog.Stop()
	if err != nil {
		return
	}
	if !bound.valid() || ctx.Err() != nil || !grant.valid() || !c.login.valid() {
		ch.Close()
		return
	}
	c.broker.record(d, "stream", "open", "authorized")
	defer c.broker.record(d, "stream", "closed", "finished")
	drained := make(chan struct{})
	go func() { ssh.DiscardRequests(requests); close(drained); cancel() }()
	finished := make(chan struct{})
	go func() { proxy.Stream(ch, &serviceConn{upstream, grant, c.login, bound}); close(finished) }()
	select {
	case <-finished:
	case <-ctx.Done():
	}
	raw.Close()
	cancel()
	timeout := time.AfterFunc(4*time.Second, func() { inner.Close() })
	defer timeout.Stop()
	ch.Close()
	<-drained
}

type serviceConn struct {
	*tls.Conn
	grant, login *lease
	bound        *binding
}

func (c *serviceConn) Write(p []byte) (int, error) {
	if !c.bound.valid() || !c.grant.valid() || !c.login.valid() {
		return 0, context.Canceled
	}
	return c.Conn.Write(p)
}
func (c *serviceConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if !c.bound.valid() || !c.grant.valid() || !c.login.valid() {
		return 0, context.Canceled
	}
	return n, err
}
