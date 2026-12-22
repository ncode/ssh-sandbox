//go:build linux || (darwin && cgo)

package microvm

import (
	"testing"

	"github.com/ncode/ssh-sandbox/internal/dotfiles"
	"github.com/ncode/ssh-sandbox/internal/snapshot"
)

func TestSnapshotCapacity(t *testing.T) {
	s := dotfiles.Snapshot{Files: make(snapshot.Files, 10000), Data: make([]byte, 1024)}
	for i := range s.Files {
		s.Files[i].Data = []byte("x")
	}
	var ram ramRootPlan
	ram.addSnapshot(s, 65536)
	if ram.data < 65536*10000 || ram.names < 10000 || ram.metadata < 1024 {
		t.Fatal(ram)
	}
	if _, err := ram.resolve(Resources{MemoryMiB: 512}, 1, 1); err == nil {
		t.Fatal("RAM overcommit")
	}
	var disk rootDiskPlan
	if err := disk.addSnapshot(s, 160); err != nil || disk.blocks < 10000 || disk.inodes < 10000 {
		t.Fatal(disk, err)
	}
}
