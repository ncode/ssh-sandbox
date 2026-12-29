//go:build linux || (darwin && cgo)

package microvm

import (
	"io"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

func (c *connection) bridgeSession(inner ssh.Conn, ch ssh.NewChannel) {
	guest, replies, err := inner.OpenChannel("session", nil)
	if err != nil {
		ch.Reject(ssh.ConnectionFailed, "guest session unavailable")
		return
	}
	defer guest.Close()
	client, requests, err := ch.Accept()
	if err != nil {
		go ssh.DiscardRequests(replies)
		return
	}
	closed := make(chan struct{})
	defer func() {
		// An unacknowledged close retains mux state. Bound it before returning the slot.
		timer := time.AfterFunc(5*time.Second, func() { c.ServerConn.Close() })
		defer timer.Stop()
		client.Close()
		<-closed
	}()
	// Keep observing outer close while the guest waits for setup to finish.
	pending := make(chan *ssh.Request, 64)
	go func() {
		defer close(closed)
		defer close(pending)
		defer guest.Close()
		for r := range requests {
			select {
			case pending <- r:
			default:
				guest.Close()
				client.Close()
				ssh.DiscardRequests(requests)
				return
			}
		}
	}()
	var reply sync.Mutex
	go func() {
		for r := range pending {
			// Allocate the PTY synchronously before any resize. The guest accepts
			// resizes both before exec and while setup holds the startup reply.
			if r.Type == "window-change" && !r.WantReply {
				guest.SendRequest(r.Type, false, r.Payload)
				continue
			}
			reply.Lock()
			if (r.Type == "exec" || r.Type == "shell") && r.WantReply {
				go func() { defer reply.Unlock(); c.forwardSessionRequest(guest, r) }()
				continue
			}
			c.forwardSessionRequest(guest, r)
			reply.Unlock()
		}
	}()
	go func() { io.Copy(guest, client); guest.CloseWrite() }()
	var output sync.WaitGroup
	output.Go(func() { io.Copy(client, guest) })
	output.Go(func() { io.Copy(client.Stderr(), guest.Stderr()) })
	// The guest sends the exit request before closing its output streams.
	var exit *ssh.Request
	for r := range replies {
		if (r.Type == "exit-status" || r.Type == "exit-signal") && !r.WantReply && exit == nil {
			exit = r
		} else {
			r.Reply(false, nil)
		}
	}
	output.Wait()
	// A short command can finish before the start acknowledgment reaches the client.
	reply.Lock()
	defer reply.Unlock()
	client.CloseWrite()
	if exit != nil {
		client.SendRequest(exit.Type, false, exit.Payload)
	}
}

func (c *connection) forwardSessionRequest(guest ssh.Channel, r *ssh.Request) {
	ok := false
	switch r.Type {
	case "shell", "exec":
		var exec struct{ Command string }
		if r.Type == "shell" && len(r.Payload) != 0 || r.Type == "exec" && ssh.Unmarshal(r.Payload, &exec) != nil {
			break
		}
		c.armed.Store(true)
		fallthrough
	case "pty-req", "window-change":
		ok, _ = guest.SendRequest(r.Type, r.WantReply, r.Payload)
	}
	r.Reply(ok, nil)
}
