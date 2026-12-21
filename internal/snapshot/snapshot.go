// Package snapshot defines the bounded dotfiles transfer shared by host and guest.
package snapshot

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

const (
	MaxBytes   = 32 << 20
	MaxEntries = 10000
	MaxArchive = 64 << 20
)

type Entry struct {
	Name string
	Mode fs.FileMode
	Data []byte
}

type Files []Entry

func (f Files) Validate(install string) error {
	if len(f) > MaxEntries {
		return errors.New("too many dotfiles")
	}
	entries := map[string]Entry{".": {Mode: fs.ModeDir}}
	total := 0
	for _, e := range f {
		total += len(e.Data)
		if total > MaxBytes {
			return errors.New("dotfiles exceed 32 MiB")
		}
		if !fs.ValidPath(e.Name) || len(e.Name) > 3800 || len(path.Base(e.Name)) > 255 || strings.ContainsRune(e.Name, 0) || strings.EqualFold(path.Base(e.Name), ".git") || !entries[path.Dir(e.Name)].Mode.IsDir() {
			return errors.New("invalid dotfiles path or parent")
		}
		if _, ok := entries[e.Name]; ok {
			return errors.New("duplicate dotfiles entry")
		}
		switch e.Mode &^ 0777 {
		case 0:
		case fs.ModeDir:
			if len(e.Data) > 0 {
				return errors.New("invalid directory")
			}
		case fs.ModeSymlink:
			if len(e.Data) == 0 || len(e.Data) > 4095 || bytes.IndexByte(e.Data, 0) >= 0 || e.Data[0] == '/' {
				return errors.New("invalid dotfiles link")
			}
		default:
			return errors.New("unsafe dotfiles mode")
		}
		entries[e.Name] = e
	}
	if install != "" {
		if e, ok := entries[install]; !ok || !e.Mode.IsRegular() {
			return errors.New("dotfiles installer must be a regular snapshot file")
		}
	}
	for _, e := range f {
		if e.Mode&fs.ModeSymlink != 0 {
			if err := resolve(entries, path.Dir(e.Name), string(e.Data)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Process link targets before subsequent ".." components, as the kernel does.
func resolve(entries map[string]Entry, dir, target string) error {
	hops := 0
	for target != "" {
		part, rest, _ := strings.Cut(target, "/")
		target = rest
		if !entries[dir].Mode.IsDir() {
			return errors.New("non-directory link parent")
		}
		if part == "" || part == "." {
			continue
		}
		if part == ".." && dir == "." {
			return errors.New("escaping dotfiles link")
		}
		name := path.Join(dir, part)
		e, ok := entries[name]
		if !ok {
			return errors.New("missing dotfiles link target")
		}
		if e.Mode&fs.ModeSymlink != 0 {
			hops++
			if hops > 40 || len(target)+len(e.Data) > 4095 {
				return errors.New("excessive dotfiles link chain")
			}
			target = string(e.Data) + "/" + target
		} else {
			dir = name
		}
	}
	return nil
}

func Decode(r io.Reader, install string) (Files, error) {
	d := json.NewDecoder(io.LimitReader(r, MaxArchive+1))
	var files Files
	for {
		var e Entry
		err := d.Decode(&e)
		if err == io.EOF {
			break
		}
		if err != nil || len(files) >= MaxEntries || d.InputOffset() > MaxArchive {
			return nil, errors.New("invalid dotfiles archive")
		}
		files = append(files, e)
	}
	return files, files.Validate(install)
}

func (f Files) Encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range f {
		if err := enc.Encode(e); err != nil {
			return nil, err
		}
		if buf.Len() > MaxArchive {
			return nil, errors.New("dotfiles archive too large")
		}
	}
	return buf.Bytes(), nil
}

// Apply runs before any user processes have access to the private home.
func (f Files) Apply(home *os.Root, stage bool) error {
	if stage {
		if err := home.Mkdir(".dotfiles", 0700); err != nil {
			return err
		}
		root, err := home.OpenRoot(".dotfiles")
		if err != nil {
			return err
		}
		defer root.Close()
		home = root
	}
	for _, e := range f {
		info, err := home.Lstat(e.Name)
		if err == nil {
			if info.IsDir() && e.Mode.IsDir() {
				continue
			}
			if !info.Mode().IsRegular() || !e.Mode.IsRegular() {
				return errors.New("dotfiles path conflict")
			}
			if err = home.Remove(e.Name); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		switch {
		case e.Mode.IsDir():
			err = home.Mkdir(e.Name, 0700)
		case e.Mode.IsRegular():
			file, openErr := home.OpenFile(e.Name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|e.Mode&0111)
			if openErr != nil {
				return openErr
			}
			_, err = file.Write(e.Data)
			err = errors.Join(err, file.Close())
		default:
			err = home.Symlink(string(e.Data), e.Name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
