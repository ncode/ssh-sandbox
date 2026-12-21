package dotfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/ncode/ssh-sandbox/internal/snapshot"
)

type Snapshot struct {
	Files snapshot.Files
	Data  []byte
}

func (c Config) Prepare(ctx context.Context, offline bool) (Snapshot, error) {
	return c.prepare(ctx, offline, &http.Client{Timeout: time.Minute})
}

func (c Config) prepare(ctx context.Context, offline bool, client *http.Client) (Snapshot, error) {
	if err := c.Validate(offline); err != nil {
		return Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var b builder
	if c.Directory != "" {
		if err := b.local(ctx, c.Directory); err != nil {
			return Snapshot{}, err
		}
		return b.finish(c.Install)
	}
	var cached Snapshot
	var old plumbing.Hash
	var dir string
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(c.Repository+"\x00"+c.Ref)))
	if c.Cache {
		base, err := os.UserCacheDir()
		if err != nil {
			return Snapshot{}, err
		}
		dir = filepath.Join(base, "ssh-sandbox-dotfiles-v1")
		if !offline {
			if err = os.MkdirAll(dir, 0700); err != nil {
				return Snapshot{}, err
			}
		}
		if err = private(dir, true); err != nil {
			return Snapshot{}, err
		}
		cached, old, err = load(dir, key)
		if err != nil && (!errors.Is(err, os.ErrNotExist) || offline) {
			return Snapshot{}, errors.New("missing or invalid Git dotfiles cache")
		}
		if !old.IsZero() && plumbing.IsHash(c.Ref) && plumbing.NewHash(c.Ref) != old {
			return Snapshot{}, errors.New("cached dotfiles commit mismatch")
		}
		if offline || (!old.IsZero() && plumbing.IsHash(c.Ref)) {
			return cached, cached.Files.Validate(c.Install)
		}
	}
	session, err := openRemote(ctx, c.Repository, client)
	if err != nil {
		return Snapshot{}, errors.New("open dotfiles repository: check transport and credentials")
	}
	defer session.Close()
	refs, err := session.AdvertisedReferencesContext(ctx)
	if err != nil {
		return Snapshot{}, errors.New("cannot list dotfiles refs")
	}
	hash, err := resolveRef(refs, c.Ref)
	if err != nil || hash.IsZero() {
		return Snapshot{}, errors.New("invalid or ambiguous dotfiles ref")
	}
	if hash == old {
		return cached, cached.Files.Validate(c.Install)
	}
	if err = b.fetch(ctx, session, refs, hash); err != nil {
		return Snapshot{}, errors.New("fetch dotfiles commit failed")
	}
	result, err := b.finish(c.Install)
	if err != nil {
		return Snapshot{}, err
	}
	if err = ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if c.Cache {
		err = publish(dir, key, hash, result.Data)
	}
	return result, err
}

func (b *builder) finish(install string) (Snapshot, error) {
	if err := b.files.Validate(install); err != nil {
		return Snapshot{}, err
	}
	data, err := b.files.Encode()
	return Snapshot{b.files, data}, err
}

func private(name string, dir bool) error {
	st, err := os.Lstat(name)
	if err != nil {
		return err
	}
	mode := os.FileMode(0600)
	if dir {
		mode = os.ModeDir | 0700
	}
	if st.Mode() != mode || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("unsafe dotfiles cache ownership or permissions")
	}
	return nil
}

// Store the mapping and content together so a rename publishes both.
func publish(dir, key string, commit plumbing.Hash, data []byte) error {
	f, err := os.CreateTemp(dir, ".snapshot-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	h.Write([]byte(key))
	_, err = io.MultiWriter(f, h).Write(commit[:])
	if err == nil {
		_, err = io.MultiWriter(f, h).Write(data)
	}
	if err == nil {
		_, err = f.Write(h.Sum(nil))
	}
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, key)); err != nil {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(parent.Sync(), parent.Close())
}

func load(dir, key string) (Snapshot, plumbing.Hash, error) {
	var commit plumbing.Hash
	name := filepath.Join(dir, key)
	if err := private(name, false); err != nil {
		return Snapshot{}, commit, err
	}
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Snapshot{}, commit, err
	}
	defer f.Close()
	const overhead = len(commit) + sha256.Size
	raw, err := io.ReadAll(io.LimitReader(f, int64(snapshot.MaxArchive+overhead+1)))
	if err != nil || len(raw) < overhead || len(raw) > snapshot.MaxArchive+overhead {
		return Snapshot{}, commit, errors.New("bad cache size")
	}
	payload := raw[:len(raw)-sha256.Size]
	h := sha256.New()
	h.Write([]byte(key))
	h.Write(payload)
	copy(commit[:], payload)
	if commit.IsZero() || !bytes.Equal(raw[len(payload):], h.Sum(nil)) {
		return Snapshot{}, commit, errors.New("bad cache record")
	}
	data := payload[len(commit):]
	files, err := snapshot.Decode(bytes.NewReader(data), "")
	return Snapshot{files, data}, commit, err
}
