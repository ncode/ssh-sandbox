package main

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"github.com/ncode/ssh-sandbox/internal/proxy"
	"golang.org/x/crypto/ssh"
)

type guestServices struct {
	once sync.Once
	err  error
}

func (s *guestServices) activate(ctx context.Context, conn ssh.Conn, ports map[string]uint16) error {
	if len(ports) == 0 {
		return nil
	}
	s.once.Do(func() {
		listeners := map[string]net.Listener{}
		closeAll := func() {
			for _, l := range listeners {
				l.Close()
			}
		}
		for name, port := range ports {
			l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(int(port)))
			if err != nil {
				s.err = err
				closeAll()
				conn.Close()
				return
			}
			listeners[name] = l
		}
		ok, _, err := conn.SendRequest(guestconfig.ReadyRequest, true, nil)
		if err != nil || !ok || ctx.Err() != nil {
			s.err = errors.New("service activation failed")
			closeAll()
			conn.Close()
			return
		}
		context.AfterFunc(ctx, closeAll)
		slots := make(chan struct{}, guestconfig.MaxStreams)
		for name, l := range listeners {
			go func() {
				for {
					client, err := l.Accept()
					if err != nil {
						return
					}
					select {
					case slots <- struct{}{}:
						go func() {
							defer func() { <-slots }()
							defer client.Close()
							ch, reqs, err := conn.OpenChannel(guestconfig.ServiceChannel, ssh.Marshal(struct{ ID string }{name}))
							if err != nil {
								return
							}
							defer ch.Close()
							go func() {
								ssh.DiscardRequests(reqs)
								// Bound the final drain if a local process stops reading.
								client.SetDeadline(time.Now().Add(4 * time.Second))
							}()
							proxy.Stream(client.(*net.TCPConn), ch)
						}()
					default:
						client.Close()
					}
				}
			}()
		}
	})
	return s.err
}
