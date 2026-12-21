package dotfiles

import (
	"context"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Own the socket so cancellation interrupts even the SSH handshake and session open.
type sshRemote struct {
	io.Closer
	in  io.WriteCloser
	out io.Reader
}

func openSSH(ctx context.Context, ep *transport.Endpoint) (*sshRemote, error) {
	dial := net.Dialer{Timeout: 15 * time.Second}
	sock, err := dial.DialContext(ctx, "unix", os.Getenv("SSH_AUTH_SOCK"))
	if err != nil {
		return nil, err
	}
	defer sock.Close()
	stop := context.AfterFunc(ctx, func() { sock.Close() })
	defer stop()
	user := ep.User
	if user == "" {
		user = "git"
	}
	auth := &gitssh.PublicKeysCallback{User: user, Callback: agent.NewClient(sock).Signers}
	config, err := auth.ClientConfig()
	if err != nil {
		return nil, err
	}
	host, port := ep.Host, ep.Port
	if cfg := gitssh.DefaultSSHConfig; cfg != nil {
		if alias := cfg.Get(host, "Hostname"); alias != "" {
			if n, err := strconv.Atoi(cfg.Get(host, "Port")); err == nil {
				port = n
			}
			host = alias
		}
	}
	if port <= 0 {
		port = gitssh.DefaultPort
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	raw, err := dial.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { raw.Close() })
	remote, err := startUpload(raw, addr, config, ep.Path)
	if err != nil {
		raw.Close()
	}
	return remote, err
}

func startUpload(raw net.Conn, addr string, config *ssh.ClientConfig, path string) (*sshRemote, error) {
	conn, chans, requests, err := ssh.NewClientConn(raw, addr, config)
	if err != nil {
		return nil, err
	}
	client := ssh.NewClient(conn, chans, requests)
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	in, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	quoted := strings.NewReplacer("'", "'\\''", "!", "'\\!'").Replace(path)
	if err := session.Start("git-upload-pack '" + quoted + "'"); err != nil {
		return nil, err
	}
	return &sshRemote{raw, in, out}, nil
}

func (s *sshRemote) AdvertisedReferences() (*packp.AdvRefs, error) {
	refs := packp.NewAdvRefs()
	return refs, refs.Decode(io.LimitReader(s.out, refLimit))
}

func (s *sshRemote) AdvertisedReferencesContext(context.Context) (*packp.AdvRefs, error) {
	return s.AdvertisedReferences()
}

func (s *sshRemote) UploadPack(_ context.Context, req *packp.UploadPackRequest) (*packp.UploadPackResponse, error) {
	if err := req.UploadRequest.Encode(s.in); err != nil {
		return nil, err
	}
	if err := pktline.NewEncoder(s.in).Encodef("done\n"); err != nil {
		return nil, err
	}
	if err := s.in.Close(); err != nil {
		return nil, err
	}
	resp := packp.NewUploadPackResponse(req)
	return resp, resp.Decode(io.NopCloser(io.LimitReader(s.out, packLimit+refLimit)))
}
