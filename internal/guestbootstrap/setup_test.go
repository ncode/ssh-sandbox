package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestSetupLifetime(t *testing.T) {
	for _, result := range []error{nil, errors.New("failed")} {
		var calls atomic.Int32
		gate := make(chan struct{})
		setup := &guestSetup{run: func(ctx context.Context) error { calls.Add(1); <-gate; return result }}
		closed := make(chan *ssh.Request)
		close(closed)
		if _, err := setup.wait(t.Context(), closed, nil); err != context.Canceled {
			t.Fatal("channel close")
		}
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				if _, err := setup.wait(t.Context(), nil, nil); err != result {
					t.Error("wrong shared result")
				}
			})
		}
		close(gate)
		wg.Wait()
		if _, err := setup.wait(t.Context(), nil, nil); err != result || calls.Load() != 1 {
			t.Fatal("setup repeated")
		}
	}
}

func TestSetupTransportLoss(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	setup := &guestSetup{run: func(parent context.Context) error { close(started); <-parent.Done(); return parent.Err() }}
	if setup.done != nil {
		t.Fatal("setup before request")
	}
	result := make(chan error, 1)
	go func() {
		_, err := setup.wait(ctx, nil, nil)
		result <- err
	}()
	<-started
	cancel()
	if <-result != context.Canceled {
		t.Fatal("transport cancellation")
	}
	<-setup.done
}

func TestSetupPendingReplies(t *testing.T) {
	setup := &guestSetup{run: func(context.Context) error { return nil }}
	requests := make(chan *ssh.Request, 2)
	resize := &ssh.Request{Type: "window-change", WantReply: true}
	exec := &ssh.Request{Type: "exec", WantReply: true}
	requests <- resize
	requests <- exec
	pending, err := setup.wait(t.Context(), requests, func([]byte) bool { return true })
	if err != nil || len(pending) != 2 || pending[0] != (pendingReply{resize, true}) || pending[1] != (pendingReply{exec, false}) {
		t.Fatal(pending, err)
	}
	close(requests)
	for range 100 {
		if _, err := setup.wait(t.Context(), requests, nil); err != context.Canceled {
			t.Fatal("closed channel accepted")
		}
	}
}

func TestSetupBoundsPendingReplies(t *testing.T) {
	setup := &guestSetup{run: func(context.Context) error { return nil }}
	requests := make(chan *ssh.Request, 65)
	for range cap(requests) {
		requests <- &ssh.Request{Type: "exec", WantReply: true}
	}
	pending, err := setup.wait(t.Context(), requests, nil)
	if err != context.Canceled || len(pending) != 64 {
		t.Fatal(len(pending), err)
	}
}
