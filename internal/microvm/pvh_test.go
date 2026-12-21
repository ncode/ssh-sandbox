//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestPVHKernel(t *testing.T) {
	for _, tc := range []struct {
		name               string
		typ, entry, length uint32
		want               bool
	}{
		{"stripped kernel", 18, 0x1000, 20, true}, {"ordinary executable", 0, 0, 0, false}, {"unrelated note", 3, 0x1000, 20, false}, {"truncated", 18, 0x1000, 18, false}, {"outside code", 18, 0x2000, 20, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data bytes.Buffer
			header := elf.Header64{Type: uint16(elf.ET_EXEC), Machine: uint16(elf.EM_X86_64), Version: 1, Entry: 1 << 20, Phoff: 64, Ehsize: 64, Phentsize: 56, Phnum: 2}
			copy(header.Ident[:], "\x7fELF\x02\x01\x01")
			put := func(v any) {
				if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
					t.Fatal(err)
				}
			}
			put(header)
			put(elf.Prog64{Type: uint32(elf.PT_LOAD), Flags: uint32(elf.PF_R | elf.PF_W), Paddr: 0x1000, Filesz: 64, Memsz: 64})
			put(elf.Prog64{Type: uint32(elf.PT_NOTE), Off: 176, Filesz: uint64(16 + tc.length), Align: 4})
			put([4]uint32{4, 0, 3, 1})
			put([5]uint32{4, 4, tc.typ, 0x6e6558, tc.entry})
			f, err := elf.NewFile(bytes.NewReader(data.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			if hasPVHEntry(f) != tc.want {
				t.Errorf("unexpected PVH validation for %s", tc.name)
			}
		})
	}
}

func loadFixture(t *testing.T, extra elf.Prog64, beforeNote, truncatedEntry bool) []byte {
	t.Helper()
	// Three program headers, one 20-byte note, and 16 physical entry bytes.
	const noteOffset = 64 + 3*56
	const payload = noteOffset + 20
	header := elf.Header64{Type: uint16(elf.ET_EXEC), Machine: uint16(elf.EM_X86_64), Version: 1, Entry: 1 << 20, Phoff: 64, Ehsize: 64, Phentsize: 56, Phnum: 3}
	copy(header.Ident[:], "\x7fELF\x02\x01\x01")
	entry := elf.Prog64{Type: uint32(elf.PT_LOAD), Flags: uint32(elf.PF_R | elf.PF_W), Paddr: 0x1000, Off: payload, Filesz: 16, Memsz: 32}
	if truncatedEntry {
		entry.Filesz, entry.Memsz = 4096, 4096
	}
	note := elf.Prog64{Type: uint32(elf.PT_NOTE), Off: noteOffset, Filesz: 20, Align: 4}
	ph := []elf.Prog64{entry, note, extra}
	if beforeNote {
		ph[1], ph[2] = ph[2], ph[1]
	}
	var data bytes.Buffer
	for _, v := range []any{header, ph, [5]uint32{4, 4, 18, 0x6e6558, 0x1000}, [16]byte{}} {
		if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	return data.Bytes()
}

func TestPVHLoadExtents(t *testing.T) {
	const end = 64 + 3*56 + 20 + 16
	for _, tc := range []struct {
		name                     string
		off, filesz, memsz       uint64
		before, truncated, valid bool
	}{
		{"exact EOF", end - 1, 1, 1, false, false, true},
		{"memory only", end + 128, 0, 1024, false, false, true},
		{"truncated entry", 0, 0, 0, false, true, false},
		{"other load before note", end - 1, 2, 2, true, false, false},
		{"other load after note", end, 1, 1, false, false, false},
		{"file exceeds memory", 0, 2, 1, false, false, false},
		{"end overflows signed offset", 1<<63 - 1, 2, 2, false, false, false},
		{"unrepresentable start", 1 << 63, 8, 8, false, false, false},
		{"wraparound", ^uint64(0) - 1, 8, 8, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := loadFixture(t, elf.Prog64{Type: uint32(elf.PT_LOAD), Off: tc.off, Filesz: tc.filesz, Memsz: tc.memsz}, tc.before, tc.truncated)
			err := validatePVH(bytes.NewReader(data), int64(len(data)))
			if (err == nil) != tc.valid {
				t.Errorf("invalid acceptance for %s", tc.name)
			}
		})
	}
}

// ARM64 Image header, PE signature and COFF header, one section and its data.
func arm64EFIImage() []byte {
	data := make([]byte, 256)
	copy(data, "MZ")
	copy(data[56:], "ARM\x64")
	binary.LittleEndian.PutUint32(data[60:], 64)
	copy(data[64:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[68:], 0xaa64)
	binary.LittleEndian.PutUint16(data[70:], 1)
	copy(data[88:], ".text")
	binary.LittleEndian.PutUint32(data[96:], 4096) // virtual size includes BSS
	binary.LittleEndian.PutUint32(data[104:], 128)
	binary.LittleEndian.PutUint32(data[108:], 128)
	return data
}

func TestARM64KernelSections(t *testing.T) {
	for _, tc := range []struct {
		name          string
		size          int
		legacy, valid bool
	}{
		{"header only", 64, true, false}, {"exact EOF", 256, false, true}, {"truncated data", 255, false, false}, {"truncated section table", 100, false, false},
		{"legacy without EFI", 128, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := arm64EFIImage()[:tc.size]
			if tc.legacy {
				clear(data[:2])
				clear(data[60:64])
			}
			path := filepath.Join(t.TempDir(), "Image")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := validateKernel(f, false); (err == nil) != tc.valid {
				t.Fatalf("validate kernel = %v, want valid %t", err, tc.valid)
			}
		})
	}
}

func TestPackagedKernelPreflight(t *testing.T) {
	binary, kernel := os.Getenv("SSHVM_TEST_BINARY"), os.Getenv("SSHVM_TEST_KERNEL")
	if binary == "" {
		t.Skip("requires packaged service")
	}
	if kernel == "" {
		t.Fatal("missing control kernel")
	}
	var requests atomic.Int32
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); http.NotFound(w, r) }))
	defer registry.Close()
	dir := t.TempDir()
	if runtime.GOOS == "darwin" {
		t.Run("missing-entitlement", func(t *testing.T) {
			plain := filepath.Join(dir, "plain-service")
			if out, err := exec.Command("cp", binary, plain).CombinedOutput(); err != nil {
				t.Fatalf("copy package: %s, %v", out, err)
			}
			if out, err := exec.Command("codesign", "--force", "--sign", "-", plain).CombinedOutput(); err != nil {
				t.Fatalf("re-sign package: %s, %v", out, err)
			}
			image := strings.TrimPrefix(registry.URL, "http://") + "/fixture:v1"
			_, err := startPackagedService(t, t.Context(), plain, kernel, image, 0)
			if err == nil || !strings.Contains(err.Error(), "com.apple.security.virtualization") ||
				!strings.Contains(err.Error(), "sign") || requests.Load() != 0 {
				t.Fatalf("signing preflight: %v, registry requests=%d", err, requests.Load())
			}
		})
	}
	partial := filepath.Join(dir, "partial")
	data := arm64EFIImage()[:200]
	want := "section"
	if runtime.GOARCH == "amd64" {
		data = loadFixture(t, elf.Prog64{}, false, true)
		want = "invalid PVH load extent"
	}
	if err := os.WriteFile(partial, data, 0600); err != nil {
		t.Fatal(err)
	}
	publicKey := filepath.Join(dir, "login.pub")
	if err := os.WriteFile(publicKey, ssh.MarshalAuthorizedKey(guestTestSigner(t).PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	malformed := filepath.Join(dir, "malformed.pub")
	if err := os.WriteFile(malformed, []byte("invalid record"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kernel, key, diagnostic string }{
		{partial, publicKey, want}, {kernel, filepath.Join(dir, "absent.pub"), "microvm.ssh_public_key"},
		{kernel, malformed, "microvm.ssh_public_key"}, {kernel, publicKey, ""},
	} {
		requests.Store(0)
		config := filepath.Join(dir, "config.json")
		writeFixtureJSON(t, config, map[string]any{"microvm": map[string]any{"kernel": map[string]string{"path": tc.kernel}, "ssh_public_key": tc.key, "image": strings.TrimPrefix(registry.URL, "http://") + "/fixture:v1"}})
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		cmd := exec.CommandContext(ctx, binary, "--config", config, "serve", "--listen", "127.0.0.1:0")
		home := t.TempDir()
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, ".cache"), "DOCKER_CONFIG="+home)
		output, err := cmd.CombinedOutput()
		cancel()
		log := string(output)
		if err == nil || strings.Contains(log, "listening for SSH connections") {
			t.Fatalf("unexpected listener startup: %v", err)
		}
		if tc.diagnostic != "" {
			if !strings.Contains(log, tc.diagnostic) || requests.Load() != 0 || tc.kernel == partial && !strings.Contains(log, "microvm.kernel.path") {
				t.Fatalf("local input preflight: requests=%d, %s", requests.Load(), log)
			}
			if _, err := os.Stat(fixtureHostCache(home)); !os.IsNotExist(err) {
				t.Fatalf("local input failure touched the cache: %v", err)
			}
		} else if requests.Load() == 0 {
			t.Fatalf("compatible kernel did not reach fixture registry: %s", log)
		}
	}
}

func TestPVHBackendEntryAndNoteSelection(t *testing.T) {
	// The extra note points at an unrelated, empty note header in the zero-filled segment.
	const payload = 64 + 3*56 + 20
	note := elf.Prog64{Type: uint32(elf.PT_NOTE), Off: payload, Filesz: 12, Align: 4}
	for _, tc := range []struct {
		name          string
		entry         uint64
		before, valid bool
	}{
		{"at floor, final PVH note", 1 << 20, true, true},
		{"entry below high memory", 1<<20 - 1, true, false},
		{"trailing unrelated note", 1 << 20, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := loadFixture(t, note, tc.before, false)
			binary.LittleEndian.PutUint64(data[24:32], tc.entry)
			err := validatePVH(bytes.NewReader(data), int64(len(data)))
			if (err == nil) != tc.valid {
				t.Fatalf("unexpected preflight result %v", err)
			}
		})
	}
}
