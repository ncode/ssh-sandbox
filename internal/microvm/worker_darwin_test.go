//go:build cgo

package microvm

import (
	"context"
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRetryBootLookup(t *testing.T) {
	file := func() *os.File {
		t.Helper()
		f, err := os.CreateTemp(t.TempDir(), "boot")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	kernel, initrd, root, closed := file(), file(), file(), file()
	boot := []*os.File{kernel, initrd}
	disk := []*os.File{root}
	bad := func(f *os.File) error {
		return &os.PathError{Op: "stat", Path: fmt.Sprintf("/dev/fd/%d", f.Fd()), Err: unix.EBADF}
	}
	lookup, persistent, invalid := bad(root), bad(root), bad(closed)
	closed.Close()
	cancelled, cancel := context.WithCancel(t.Context())
	defer cancel()

	for _, tc := range []struct {
		name          string
		files         []*os.File
		first, second error
		calls         int
	}{
		{"success", boot, nil, nil, 1},
		{"kernel", boot, fmt.Errorf("kernel: %w", bad(kernel)), nil, 2},
		{"initial RAM disk", boot, fmt.Errorf("initrd: %w", bad(initrd)), nil, 2},
		{"root archive", disk, lookup, nil, 2},
		{"persistent", disk, lookup, persistent, 2},
		{"closed during lookup", []*os.File{closed}, invalid, nil, 1},
		{"already closed", []*os.File{closed}, bad(closed), nil, 1},
		{"unrelated file", boot, lookup, nil, 1},
		{"unrelated operation", disk, &os.PathError{Op: "open", Path: bootFilePath(root), Err: unix.EBADF}, nil, 1},
		{"different cause", disk, &os.PathError{Op: "stat", Path: bootFilePath(root), Err: unix.ENOENT}, nil, 1},
		{"bare error", disk, unix.EBADF, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := retryBootLookup(t.Context(), func() (int, error) {
				calls++
				if calls == 1 {
					return calls, tc.first
				}
				return calls, tc.second
			}, tc.files...)
			want := tc.first
			if tc.calls == 2 {
				want = tc.second
			}
			if calls != tc.calls || got != calls || err != want {
				t.Fatalf("got %d calls, result %d, error %v, want %d calls and %v", calls, got, err, tc.calls, want)
			}
		})
	}

	calls := 0
	_, err := retryBootLookup(cancelled, func() (int, error) {
		calls++
		cancel()
		return 0, lookup
	}, root)
	if calls != 1 || err != context.Canceled {
		t.Fatalf("cancelled lookup made %d calls, returned %v", calls, err)
	}
}
