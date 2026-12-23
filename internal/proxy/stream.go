package proxy

import "io"

type stream interface {
	io.ReadWriteCloser
	CloseWrite() error
}

// Stream preserves client write EOF until the upstream finishes its response.
// The caller owns both endpoints and must close them when this returns.
func Stream(client, upstream stream) {
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(upstream, client)
		if err == nil {
			err = upstream.CloseWrite()
		}
		done <- err
	}()
	response := make(chan struct{})
	go func() { io.Copy(client, upstream); close(response) }()
	select {
	case <-response:
	case err := <-done:
		if err == nil {
			<-response
		}
	}
}
