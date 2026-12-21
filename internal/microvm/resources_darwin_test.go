//go:build cgo

package microvm

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMacAggregateAdmission(t *testing.T) {
	if err := validateHostMemory(1025, 1024, 1, "Virtualization.framework"); err == nil || !strings.Contains(err.Error(), "1024 MiB (Virtualization.framework)") {
		t.Fatalf("single-VM limit diagnostic = %v", err)
	}
	physical, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		t.Fatal(err)
	}
	for _, disk := range []uint64{0, 1024} {
		for _, memory := range []uint64{0, 768} {
			r := Resources{CPUs: 1, DiskSizeMiB: disk, MemoryMiB: memory}
			resolve := func(slots int) (Resources, error) {
				if disk == 0 {
					return (ramRootPlan{names: 2}).resolve(r, 1024, slots)
				}
				return r.resolve(1024, slots)
			}
			guest, err := resolve(1)
			if err != nil {
				t.Fatal(err)
			}
			fit := int(physical / mib / guest.MemoryMiB)
			if _, err := resolve(fit); err != nil {
				t.Fatal("maximum fitting slot count rejected", err)
			}
			_, err = resolve(fit + 1)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d MiB (physical RAM)", physical/mib)) || !strings.Contains(err.Error(), fmt.Sprintf("use at most %d connections", fit)) {
				t.Fatalf("disk %d memory %d: overcommit diagnostic = %v", disk, memory, err)
			}
		}
	}
}
