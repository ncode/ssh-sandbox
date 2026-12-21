//go:build linux || (darwin && cgo)

/*
Copyright © 2020 Juliano Martinez <juliano@martinez.io>

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package microvm

import (
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// PrepareOCI resolves an OCI image and caches its flattened root filesystem.
func PrepareOCI(ctx context.Context, reference string, offline bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	ref, err := name.ParseReference(reference)
	if err != nil {
		return "", fmt.Errorf("microvm.image: %w", err)
	}
	cache, err := cachePath()
	if err != nil {
		return "", err
	}
	pin, pinned := ref.(name.Digest)
	record := filepath.Join(cache, fmt.Sprintf("tag-v1-linux-%s-%x", runtime.GOARCH, sha256.Sum256([]byte(ref.Name()))))
	if pinned {
		record = pinRecordPath(cache, pin, runtime.GOARCH)
	}
	if offline || pinned {
		selected, err := readPinnedDigest(record)
		switch {
		case err == nil:
			disk, err := prepareCachedRootFS(ctx, cache, nil, selected)
			if err != nil || disk != "" {
				return disk, err
			}
		case !errors.Is(err, os.ErrNotExist):
			return "", fmt.Errorf("read cached OCI pin: %w", err)
		}
	}
	if offline {
		return "", errors.New("offline OCI mapping or archive missing")
	}
	img, err := resolveOCIImage(ctx, ref)
	if err != nil {
		return "", err
	}
	digest, err := img.Digest()
	if err != nil {
		return "", fmt.Errorf("read OCI image digest: %w", err)
	}
	disk, err := prepareCachedRootFS(ctx, cache, img, digest)
	if err != nil {
		return "", err
	}
	if !pinned {
		if err := publishTag(ctx, record, digest); err != nil {
			if !readOnlyCache(err) || errors.Is(err, errSyncTag) {
				return "", err
			}
			log.Print("read-only cache: offline OCI tag mapping was not updated")
		}
	} else {
		if err := publishPinnedDigest(record, digest); err != nil {
			return "", fmt.Errorf("record resolved OCI pin: %w", err)
		}
	}
	return disk, nil
}

func pinRecordPath(cache string, pin name.Digest, arch string) string {
	return filepath.Join(cache, fmt.Sprintf("pin-v1-linux-%s-%x", arch, sha256.Sum256([]byte(pin.Name()))))
}

func archiveName(digest v1.Hash) string {
	return "rootfs-v3-" + digest.Algorithm + "-" + digest.Hex + ".tar"
}

// Read the link text without following it. Only canonical cache basenames are valid.
func readPinnedDigest(record string) (v1.Hash, error) {
	target, err := os.Readlink(record)
	if err != nil {
		return v1.Hash{}, err
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(target, "rootfs-v3-"), ".tar")
	digest, err := v1.NewHash(strings.Replace(raw, "-", ":", 1))
	if err != nil || target != archiveName(digest) {
		return v1.Hash{}, errors.New("invalid cached OCI pin target")
	}
	return digest, nil
}

var errSyncTag = errors.New("sync OCI tag directory")

func publishTag(ctx context.Context, record string, digest v1.Hash) error {
	current, err := readPinnedDigest(record)
	if err == nil && current == digest {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// A cache hit may only have passed the size check. Keep the old tag on malformed input.
	archive, err := os.OpenFile(filepath.Join(filepath.Dir(record), archiveName(digest)), os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer archive.Close()
	if _, err := readFinalArchive(ctx, archive); err != nil {
		return fmt.Errorf("validate OCI tag archive: %w", err)
	}
	dir, err := os.MkdirTemp(filepath.Dir(record), ".tag-*")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	link := filepath.Join(dir, "record")
	if err := os.Symlink(archiveName(digest), link); err != nil {
		return err
	}
	defer os.Remove(link)
	if err := os.Rename(link, record); err != nil {
		return err
	}
	if err := syncRecordDir(record); err != nil {
		return errors.Join(errSyncTag, err)
	}
	return nil
}

func publishPinnedDigest(record string, digest v1.Hash) error {
	// Symlink creation publishes a complete mapping without retaining archive blocks.
	err := os.Symlink(archiveName(digest), record)
	if errors.Is(err, os.ErrExist) {
		got, err := readPinnedDigest(record)
		if err != nil {
			return err
		}
		if got != digest {
			return errors.New("cached OCI pin disagrees with registry")
		}
		return nil
	}
	if readOnlyCache(err) {
		// Older read-only caches can still resolve and serve their archive online.
		return nil
	}
	if err != nil {
		return err
	}
	return syncRecordDir(record)
}

func syncRecordDir(record string) error {
	dir, err := os.Open(filepath.Dir(record))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func resolveOCIImage(ctx context.Context, ref name.Reference) (v1.Image, error) {
	img, err := remote.Image(ref, remote.WithContext(ctx), remote.WithAuthFromKeychain(authn.DefaultKeychain), remote.WithPlatform(v1.Platform{OS: "linux", Architecture: runtime.GOARCH}))
	if err != nil {
		return nil, fmt.Errorf("resolve OCI image: %w", err)
	}
	imageConfig, err := img.ConfigFile()
	if err != nil {
		return nil, fmt.Errorf("read OCI image config: %w", err)
	}
	if imageConfig.OS != "linux" || imageConfig.Architecture != runtime.GOARCH {
		return nil, fmt.Errorf("microvm.image must target linux/%s, got %s/%s", runtime.GOARCH, imageConfig.OS, imageConfig.Architecture)
	}
	return img, nil
}

func prepareCachedRootFS(ctx context.Context, cache string, img v1.Image, digest v1.Hash) (result string, err error) {
	name := archiveName(digest)
	disk := filepath.Join(cache, name)
	hit, err := cachedArchive(disk)
	if err != nil {
		return "", err
	}
	dir, err := os.Open(cache)
	if err != nil {
		if hit && errors.Is(err, os.ErrPermission) {
			return disk, nil
		}
		return "", err
	}
	defer dir.Close()
	stage, err := registerExport(ctx, dir, name, hit)
	if err != nil {
		return "", err
	}
	if stage == nil {
		log.Printf("using cached OCI image %s", digest)
		return disk, nil
	}
	defer func() {
		if releaseErr := stage.release(ctx); releaseErr != nil {
			result = ""
			err = errors.Join(err, releaseErr)
		}
	}()
	// A pin may outlive its archive. Wait for any active export before reporting a miss.
	if img == nil {
		return "", nil
	}
	log.Printf("preparing OCI image %s", digest)
	if err := stage.write(ctx, img); err != nil {
		return "", fmt.Errorf("export OCI root filesystem: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := stage.publish(ctx, (*os.File).Sync); err != nil {
		return "", err
	}
	return disk, nil
}

func cachedArchive(path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxRootFSBytes || info.Size()%512 != 0 {
		return false, fmt.Errorf("invalid cached root filesystem %s", path)
	}
	return true, nil
}

func cachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	// Keep the original cache path so upgrades reuse prepared root filesystems.
	dir = filepath.Join(dir, "ssh-container-on-demand")
	return dir, os.MkdirAll(dir, 0700)
}

// OpenKernel pins the validated kernel for the lifetime of this service generation.
func OpenKernel(path string) (*os.File, error) {
	format := "an uncompressed ARM64 Linux Image"
	x86 := runtime.GOOS == "linux" && runtime.GOARCH == "amd64"
	if x86 {
		format = "an x86-64 Linux ELF kernel built with PVH support"
	}
	if path == "" {
		return nil, fmt.Errorf("set microvm.kernel.path to %s", format)
	}
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("microvm.kernel.path: %w", err)
	}
	if err := validateKernel(file, x86); err != nil {
		file.Close()
		return nil, fmt.Errorf("microvm.kernel.path must be %s: %w", format, err)
	}
	return file, nil
}

func validateKernel(file *os.File, x86 bool) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular file")
	}
	if x86 {
		return validatePVH(file, info.Size())
	}
	var header [64]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return err
	}
	if string(header[56:60]) != "ARM\x64" {
		return errors.New("invalid ARM64 Image magic")
	}
	if info.Size() == int64(len(header)) {
		return errors.New("missing ARM64 Image payload")
	}
	if string(header[:2]) == "MZ" {
		return validateARM64Sections(file, info.Size(), int64(binary.LittleEndian.Uint32(header[60:])))
	}
	return nil
}

// EFI section sizes describe the bytes on disk. The Linux runtime image size includes BSS.
func validateARM64Sections(file io.ReaderAt, size, offset int64) error {
	var signature [4]byte
	if _, err := file.ReadAt(signature[:], offset); err != nil || string(signature[:]) != "PE\x00\x00" {
		return errors.New("invalid ARM64 PE signature")
	}
	r := io.NewSectionReader(file, offset+4, size-offset-4)
	var coff pe.FileHeader
	if err := binary.Read(r, binary.LittleEndian, &coff); err != nil {
		return fmt.Errorf("read ARM64 PE header: %w", err)
	}
	if coff.Machine != pe.IMAGE_FILE_MACHINE_ARM64 || coff.NumberOfSections == 0 {
		return errors.New("invalid ARM64 PE section table")
	}
	if _, err := r.Seek(int64(coff.SizeOfOptionalHeader), io.SeekCurrent); err != nil {
		return err
	}
	for range coff.NumberOfSections {
		var section pe.SectionHeader32
		if err := binary.Read(r, binary.LittleEndian, &section); err != nil {
			return fmt.Errorf("read ARM64 PE section: %w", err)
		}
		if section.SizeOfRawData != 0 && int64(section.PointerToRawData)+int64(section.SizeOfRawData) > size {
			return errors.New("ARM64 PE section extends beyond kernel file")
		}
	}
	return nil
}
