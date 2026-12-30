package main

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"golang.org/x/crypto/ssh"
)

var firstSession, firstActivation sync.Once

func probeOwner(conn *ssh.ServerConn, account guestconfig.Account) {
	firstSession.Do(func() {
		data, err := json.Marshal(account)
		if err != nil || strings.Contains(string(data), "spiffe://") || strings.Contains(string(data), "PRIVATE KEY") {
			conn.Close()
			return
		}
		ok, _, err := conn.SendRequest(guestconfig.ReadyRequest, true, nil)
		if err != nil || ok || !rejectSelector(conn, ssh.Marshal(struct{ ID string }{"plain"})) {
			conn.Close()
		}
	})
}

func rejectSelector(conn *ssh.ServerConn, data []byte) bool {
	ch, _, err := conn.OpenChannel(guestconfig.ServiceChannel, data)
	if err == nil {
		ch.Close()
		return false
	}
	_, rejected := err.(*ssh.OpenChannelError)
	return rejected
}

func probeSelectors(conn *ssh.ServerConn) {
	// Repeating these on each exec would consume the same open budget as the controls.
	firstActivation.Do(func() {
		for _, data := range [][]byte{{0xff}, ssh.Marshal(struct{ ID string }{"foreign-owner-probe-v1"}), ssh.Marshal(struct{ ID, Principal string }{"plain", "reader"})} {
			if !rejectSelector(conn, data) {
				conn.Close()
				return
			}
		}
	})
}
