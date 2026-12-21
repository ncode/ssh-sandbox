package dotfiles

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/memory"
)

func credentials(ctx context.Context, repo string) transport.AuthMethod {
	cmd := exec.CommandContext(ctx, "git", "-c", "credential.interactive=false", "credential", "fill")
	cmd.Dir = "/"
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=")
	cmd.Stdin = strings.NewReader("url=" + repo + "\n\n")
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		return nil
	}
	auth := new(githttp.BasicAuth)
	for line := range strings.SplitSeq(string(data), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "username":
			auth.Username = v
		case "password":
			auth.Password = v
		}
	}
	if auth.Password == "" {
		return nil
	}
	return auth
}

func openRemote(ctx context.Context, repo string, client *http.Client) (transport.UploadPackSession, error) {
	ep, err := transport.NewEndpoint(repo)
	if err != nil {
		return nil, err
	}
	switch ep.Protocol {
	case "https":
		bounded := *client
		bounded.Transport = limitedTransport{client.Transport}
		tr := githttp.NewClientWithOptions(&bounded, &githttp.ClientOptions{RedirectPolicy: githttp.NoFollowRedirects})
		return tr.NewUploadPackSession(ep, credentials(ctx, repo))
	case "ssh":
		return openSSH(ctx, ep)
	}
	return nil, errors.New("unsupported Git transport")
}

func resolveRef(refs *packp.AdvRefs, ref string) (plumbing.Hash, error) {
	if plumbing.IsHash(ref) {
		return plumbing.NewHash(ref), nil
	}
	if ref == "" && refs.Head != nil {
		return *refs.Head, nil
	}
	var found plumbing.Hash
	names := []string{"refs/heads/" + ref, "refs/tags/" + ref}
	if strings.HasPrefix(ref, "refs/heads/") || strings.HasPrefix(ref, "refs/tags/") {
		names = []string{ref}
	}
	for _, name := range names {
		if h, ok := refs.References[name]; ok {
			if !found.IsZero() {
				return found, errors.New("ambiguous dotfiles ref")
			}
			found = h
			if peeled, ok := refs.Peeled[name]; ok {
				found = peeled
			}
		}
	}
	if found.IsZero() {
		return found, errors.New("missing dotfiles ref")
	}
	return found, nil
}

const (
	packLimit = 64 << 20
	refLimit  = 4 << 20
)

type limitedTransport struct{ http.RoundTripper }

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.RoundTripper == nil {
		t.RoundTripper = http.DefaultTransport
	}
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	limit := int64(refLimit)
	if req.Method == http.MethodPost {
		limit += packLimit
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, limit), resp.Body}
	return resp, nil
}

// Git delta headers contain two unsigned varints, base size and result size.
type deltaHeader []byte

func (h *deltaHeader) Write(p []byte) (int, error) {
	*h = append(*h, p[:min(len(p), 2*binary.MaxVarintLen64-len(*h))]...)
	return len(p), nil
}

func (h deltaHeader) resultSize(remaining int64) (int64, error) {
	_, n := binary.Uvarint(h)
	if n <= 0 {
		return 0, errors.New("invalid Git delta base size")
	}
	size, n := binary.Uvarint(h[n:])
	if n <= 0 || size > uint64(remaining) {
		return 0, errors.New("invalid or oversized Git delta result")
	}
	return int64(size), nil
}

type objects struct {
	*memory.Storage
	remaining int64
	ctx       context.Context
}

func (s *objects) SetEncodedObject(o plumbing.EncodedObject) (plumbing.Hash, error) {
	if err := s.ctx.Err(); err != nil {
		return plumbing.ZeroHash, err
	}
	if o.Size() < 0 || o.Size() > s.remaining {
		return plumbing.ZeroHash, errors.New("Git object budget exceeded")
	}
	s.remaining -= o.Size()
	return s.Storage.SetEncodedObject(o)
}

func unpack(ctx context.Context, r io.Reader) (*memory.Storage, error) {
	data, err := io.ReadAll(io.LimitReader(r, packLimit+1))
	if err != nil || len(data) > packLimit {
		return nil, errors.New("invalid or oversized Git transfer")
	}
	// Check inflated sizes before letting the parser allocate object storage.
	scan := packfile.NewScanner(bytes.NewReader(data))
	_, count, err := scan.Header()
	if err != nil || count > 50000 {
		return nil, errors.New("invalid Git object count")
	}
	remaining := int64(packLimit)
	decoded := remaining
	for range count {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := scan.NextObjectHeader()
		if err != nil || h.Length < 0 || h.Length > remaining {
			return nil, errors.New("oversized Git object")
		}
		remaining -= h.Length
		var header deltaHeader
		var dst io.Writer = io.Discard
		if h.Type.IsDelta() {
			dst = &header
		}
		if _, _, err := scan.NextObject(dst); err != nil {
			return nil, err
		}
		size := h.Length
		if h.Type.IsDelta() {
			size, err = header.resultSize(decoded)
			if err != nil {
				return nil, err
			}
		}
		if size > decoded {
			return nil, errors.New("Git object budget exceeded")
		}
		decoded -= size
	}
	store := &objects{memory.NewStorage(), packLimit, ctx}
	parser, err := packfile.NewParserWithStorage(packfile.NewScanner(bytes.NewReader(data)), store)
	if err != nil {
		return nil, err
	}
	_, err = parser.Parse()
	return store.Storage, err
}

func (b *builder) fetch(ctx context.Context, s transport.UploadPackSession, refs *packp.AdvRefs, hash plumbing.Hash) error {
	req := packp.NewUploadPackRequest()
	req.Wants = []plumbing.Hash{hash}
	if refs.Capabilities.Supports(capability.Shallow) {
		req.Depth = packp.DepthCommits(1)
		if err := req.Capabilities.Set(capability.Shallow); err != nil {
			return err
		}
	}
	resp, err := s.UploadPack(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Close()
	store, err := unpack(ctx, resp)
	if err != nil {
		return err
	}
	commit, err := object.GetCommit(store, hash)
	if err != nil {
		return err
	}
	tree, err := commit.Tree()
	if err != nil {
		return err
	}
	return b.tree(ctx, tree, "")
}
