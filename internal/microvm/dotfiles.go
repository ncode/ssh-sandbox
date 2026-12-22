//go:build linux || (darwin && cgo)

package microvm

import (
	"errors"
	"os"

	"github.com/ncode/ssh-sandbox/internal/dotfiles"
)

// Allow for initramfs, decoder growth, decoded files and per-entry metadata.
func snapshotMemory(s dotfiles.Snapshot) uint64 {
	return 6*uint64(len(s.Data)) + uint64(len(s.Files))*2048
}
func (p *ramRootPlan) addSnapshot(s dotfiles.Snapshot, page uint64) {
	if len(s.Files) == 0 {
		return
	}
	p.names += uint64(len(s.Files)) + 1
	p.metadata += snapshotMemory(s)
	for _, e := range s.Files {
		n := uint64(len(e.Data))
		if e.Mode&os.ModeSymlink != 0 {
			n++
		}
		p.data += (n + page - 1) &^ (page - 1)
	}
}
func (p *rootDiskPlan) addSnapshot(s dotfiles.Snapshot, size uint64) error {
	if len(s.Files) == 0 {
		return nil
	}
	block := uint64(4096)
	if size < 512 {
		block = 1024
	}
	p.inodes += uint32(len(s.Files)) + 1
	p.blocks++
	for _, e := range s.Files {
		n := uint64(len(e.Data))
		if e.Mode&os.ModeSymlink != 0 {
			n++
			if n > block {
				return errors.New("dotfiles symlink exceeds ext4 block size")
			}
		}
		blocks := (n + block - 1) / block
		// Include space for directory growth and extent metadata.
		p.blocks += 1 + blocks + (blocks+63)/64
	}
	return nil
}
