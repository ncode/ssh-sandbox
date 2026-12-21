package dotfiles

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/ncode/ssh-sandbox/internal/snapshot"
)

type builder struct {
	files snapshot.Files
	size  int
}

func (b *builder) add(name string, mode fs.FileMode, r io.Reader) error {
	if len(b.files) >= snapshot.MaxEntries || len(name) > 3800 || !fs.ValidPath(name) {
		return errors.New("invalid or excessive dotfiles entries")
	}
	var data []byte
	if r != nil {
		var err error
		data, err = io.ReadAll(io.LimitReader(r, int64(snapshot.MaxBytes-b.size)+1))
		if err != nil {
			return err
		}
		b.size += len(data)
		if b.size > snapshot.MaxBytes {
			return errors.New("dotfiles exceed 32 MiB")
		}
	}
	b.files = append(b.files, snapshot.Entry{Name: name, Mode: mode, Data: data})
	return nil
}

func (b *builder) local(ctx context.Context, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil || name == "." {
			return ctx.Err()
		}
		if strings.EqualFold(d.Name(), ".git") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return b.add(name, info.Mode(), nil)
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := root.Readlink(name)
			if err != nil {
				return err
			}
			return b.add(name, info.Mode(), strings.NewReader(target))
		case info.Mode().IsRegular():
			file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			defer file.Close()
			st, err := file.Stat()
			if err != nil || !os.SameFile(info, st) {
				return errors.New("dotfiles source changed during snapshot")
			}
			return b.add(name, info.Mode(), file)
		default:
			return errors.New("special file in dotfiles")
		}
	})
}

func (b *builder) tree(ctx context.Context, t *object.Tree, dir string) error {
	for _, e := range t.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.EqualFold(e.Name, ".git") || e.Mode == filemode.Submodule {
			continue
		}
		if !fs.ValidPath(e.Name) || e.Name == "." || strings.Contains(e.Name, "/") {
			return errors.New("invalid tree entry")
		}
		name := path.Join(dir, e.Name)
		mode, err := e.Mode.ToOSFileMode()
		if err != nil {
			return err
		}
		if mode.IsDir() {
			if err = b.add(name, mode, nil); err != nil {
				return err
			}
			sub, err := t.Tree(e.Name)
			if err != nil {
				return err
			}
			if err = b.tree(ctx, sub, name); err != nil {
				return err
			}
		} else {
			file, err := t.TreeEntryFile(&e)
			if err != nil {
				return err
			}
			r, err := file.Reader()
			if err != nil {
				return err
			}
			if err = errors.Join(b.add(name, mode, r), r.Close()); err != nil {
				return err
			}
		}
	}
	return nil
}
