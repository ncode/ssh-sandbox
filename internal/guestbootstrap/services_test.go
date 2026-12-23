package main

import (
	"golang.org/x/crypto/ssh"
	"net"
	"testing"
)

type blockedActivation struct {
	ssh.Conn
	closed bool
}

func (c *blockedActivation) Close() error { c.closed = true; return nil }
func TestPortCollision(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := new(blockedActivation)
	s := new(guestServices)
	ports := map[string]uint16{"occupied": uint16(l.Addr().(*net.TCPAddr).Port), "other": 0}
	if s.activate(t.Context(), c, ports) == nil || !c.closed {
		t.Fatal("failed activation did not retire owner")
	}
}
