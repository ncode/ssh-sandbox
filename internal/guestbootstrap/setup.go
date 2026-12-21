package main

import (
	"context"
	"sync"

	"golang.org/x/crypto/ssh"
)

type guestSetup struct {
	once sync.Once
	done chan struct{}
	run  func(context.Context) error
	err  error
}

type pendingReply struct {
	req *ssh.Request
	ok  bool
}

type pendingReplies []pendingReply

func (pending pendingReplies) reply(start *ssh.Request, ok bool) {
	start.Reply(ok, nil)
	for _, r := range pending {
		r.req.Reply(r.ok, nil)
	}
}

// The transport owns setup. A channel can leave while its siblings wait.
func (s *guestSetup) wait(parent context.Context, requests <-chan *ssh.Request, termResize func([]byte) bool) (pendingReplies, error) {
	if s == nil {
		return nil, parent.Err()
	}
	s.once.Do(func() {
		s.done = make(chan struct{})
		go func() { defer close(s.done); s.err = s.run(parent) }()
	})
	var pending pendingReplies
	done := s.done
	drained := 0
	for {
		var req *ssh.Request
		if done != nil {
			select {
			case <-parent.Done():
				return pending, parent.Err()
			case <-done:
				done = nil
				continue
			case req = <-requests:
			}
		} else {
			// A queued close takes precedence over successful setup.
			select {
			case req = <-requests:
				// Continuous resize traffic must not delay launch indefinitely.
				drained++
				if drained > cap(requests)+1 {
					return pending, context.Canceled
				}
			default:
				if err := parent.Err(); err != nil {
					return pending, err
				}
				return pending, s.err
			}
		}
		if req == nil || parent.Err() != nil {
			return pending, context.Canceled
		}
		ok := req.Type == "window-change" && termResize(req.Payload)
		if req.WantReply {
			// Channel replies have no IDs. Keep them behind the startup reply.
			if len(pending) >= 64 {
				return pending, context.Canceled
			}
			req.Type, req.Payload = "", nil
			pending = append(pending, pendingReply{req, ok})
		}
	}
}
