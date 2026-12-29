//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Build a separate test-only bootstrap without adding any probe switches to the release.
func buildAccessPeer(t *testing.T, ctx context.Context, release string) string {
	dir := t.TempDir()
	guest := "internal/guestbootstrap/"
	source := guest + "ssh_linux.go"
	text := string(fixtureBytes(t, "../../"+source))
	patch := func(old, new string) {
		if strings.Count(text, old) != 1 {
			t.Fatal("guest fixture injection point changed")
		}
		text = strings.Replace(text, old, new, 1)
	}
	patch("handleSessionChannel(parent, ch", "probeOwner(conn,account)\nhandleSessionChannel(parent, ch")
	patch("return services.activate(parent, conn, account.Services)", `
 if err:=services.activate(parent,conn,account.Services);err!=nil{return err}
 probeSelectors(conn)
 return nil`)
	patch("pending, err := setup.wait", "if activate()!=nil{return}\npending, err := setup.wait")
	modified := filepath.Join(dir, "ssh_linux.go")
	if err := os.WriteFile(modified, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	probe, err := filepath.Abs("testdata/access/peer.go")
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	run := func(linux bool, name string, args ...string) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = "../.."
		if linux {
			cmd.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
		}
		if err := cmd.Run(); err != nil {
			t.Fatal("test peer build", err)
		}
	}
	bootstrap := filepath.Join(dir, "probe")
	binary := filepath.Join(dir, "fixture")
	writeFixtureJSON(t, overlay, map[string]any{"Replace": map[string]string{source: modified, guest + "peer_linux.go": probe}})
	run(true, "go", "build", "-overlay", overlay, "-o", bootstrap, "./internal/guestbootstrap")
	writeFixtureJSON(t, overlay, map[string]any{"Replace": map[string]string{"internal/microvm/assets/bootstrap": bootstrap}})
	run(false, "go", "build", "-overlay", overlay, "-o", binary, ".")
	if runtime.GOOS == "darwin" {
		run(false, "codesign", "--force", "--sign", "-", "--entitlements", "virtualization.entitlements", binary)
	}
	marker := []byte("foreign-owner-probe-v1")
	if bytes.Contains(fixtureBytes(t, release), marker) || !bytes.Contains(fixtureBytes(t, binary), marker) {
		t.Fatal("fixture isolation")
	}
	return binary
}
