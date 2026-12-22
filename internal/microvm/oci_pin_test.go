//go:build linux || (darwin && cgo)

package microvm

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

func TestPinnedImageRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("DOCKER_CONFIG", home)
	var requests atomic.Int32
	reg := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); reg.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	repo, err := name.NewRepository(strings.TrimPrefix(srv.URL, "http://") + "/fixture")
	if err != nil {
		t.Fatal(err)
	}
	var adds []mutate.IndexAddendum
	var native v1.Hash
	for _, arch := range []string{"amd64", "arm64"} {
		img, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: arch, RootFS: v1.RootFS{Type: "layers"}})
		if err != nil {
			t.Fatal(err)
		}
		adds = append(adds, mutate.IndexAddendum{Add: img, Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: arch}}})
		if arch == runtime.GOARCH {
			native, err = img.Digest()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	idx := mutate.AppendManifests(empty.Index, adds...)
	index, err := idx.Digest()
	if err != nil {
		t.Fatal(err)
	}
	tag := repo.Tag("current")
	if err := remote.WriteIndex(tag, idx); err != nil {
		t.Fatal(err)
	}
	cache, err := cachePath()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cache, "rootfs-v3-sha256-"+native.Hex+".tar")
	prepare := func(ref name.Reference) {
		t.Helper()
		got, err := PrepareOCI(t.Context(), ref.Name(), false)
		if err != nil || got != want {
			t.Errorf("prepared %s as %s, want native archive: %v", ref.Identifier(), got, err)
		}
	}
	direct, multi := repo.Digest(native.String()), repo.Digest(index.String())
	var starts sync.WaitGroup
	for _, pin := range []name.Digest{multi, multi, direct} {
		starts.Go(func() { prepare(pin) })
	}
	starts.Wait()
	if t.Failed() {
		return
	}
	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	prepare(multi)
	prepare(tag)
	for range 4 {
		starts.Go(func() { prepare(tag) })
	}
	starts.Wait()
	before := requests.Load()
	if got, err := PrepareOCI(t.Context(), tag.Name(), true); err != nil || got != want {
		t.Fatal(got, err)
	}
	if _, err := PrepareOCI(t.Context(), repo.Tag("other").Name(), true); err == nil {
		t.Fatal("offline miss")
	}
	if requests.Load() != before {
		t.Fatal("offline startup contacted registry")
	}
	if err := os.Chmod(cache, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(cache, 0700)
	prepare(tag)
	srv.Close()
	prepare(direct)
	prepare(multi)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := PrepareOCI(ctx, tag.Name(), false); err == nil {
		t.Fatal("tag unexpectedly resolved offline")
	}
	if err := os.Chmod(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if got, err := PrepareOCI(ctx, tag.Name(), true); err != nil || got != want {
		t.Fatal("offline tag after failed refresh", got, err)
	}
	record := pinRecordPath(cache, multi, runtime.GOARCH)
	if err := os.Rename(record, pinRecordPath(cache, multi, "other-arch")); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareOCI(ctx, multi.Name(), false); err == nil {
		t.Fatal("used another platform's mapping")
	}
	other, err := name.NewRepository(repo.RegistryStr() + "/other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareOCI(ctx, other.Digest(native.String()).Name(), false); err == nil {
		t.Fatal("used another repository's mapping")
	}
	if err := os.Symlink("../"+filepath.Base(want), record); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareOCI(ctx, multi.Name(), false); err == nil || !strings.Contains(err.Error(), "invalid cached OCI pin") {
		t.Fatal("accepted malformed mapping", err)
	}
	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareOCI(ctx, direct.Name(), false); err == nil {
		t.Fatal("missing archive served offline")
	}
}

func TestRefreshRejectsBrokenTagArchive(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "tag")
	old := v1.Hash{Algorithm: "sha256", Hex: strings.Repeat("1", 64)}
	next := v1.Hash{Algorithm: "sha256", Hex: strings.Repeat("2", 64)}
	if err := os.Symlink(archiveName(old), record); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, archiveName(next)), []byte(strings.Repeat("x", 512)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publishTag(t.Context(), record, next); err == nil {
		t.Fatal("published damaged archive")
	}
	if got, err := readPinnedDigest(record); err != nil || got != old {
		t.Fatal("lost prior mapping", err)
	}
}
