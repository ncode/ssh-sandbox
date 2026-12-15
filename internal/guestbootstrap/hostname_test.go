package main

import (
	"os"
	"strings"
	"testing"
)

func TestGuestNames(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(root.Mkdir("etc", 0755))
	check := func(path, want string) {
		t.Helper()
		got, err := root.ReadFile(path)
		must(err)
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
	}
	const managed = "127.0.0.1\tlocalhost\n127.0.0.1\tguest-1\n"
	must(provisionGuestNames(root, "guest-1"))
	check("etc/hosts", managed)
	check("etc/hostname", "guest-1\n")
	const old = "# header\n::1 localhost\n192.0.2.1 LOCALHOST alias Guest-1 # keep\n127.0.0.1 localhost"
	must(root.WriteFile("etc/hosts", []byte(old), 0644))
	must(root.Link("etc/hosts", "saved"))
	must(root.WriteFile("etc/hostname", []byte("builder\n"), 0644))
	must(provisionGuestNames(root, "guest-1"))
	check("etc/hostname", "guest-1\n")
	check("etc/hosts", managed+"# header\n::1 localhost\n192.0.2.1 alias # keep\n")
	check("saved", old)
	for _, path := range []string{"etc/hosts", "etc/hostname"} {
		for _, kind := range []string{"link", "directory", "oversized"} {
			must(root.Remove(path))
			switch kind {
			case "link":
				must(root.Symlink("../saved", path))
			case "directory":
				must(root.Mkdir(path, 0755))
			case "oversized":
				must(root.WriteFile(path, make([]byte, 1<<20+1), 0644))
			}
			if err := provisionGuestNames(root, "guest-1"); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("%s %s: %v", path, kind, err)
			}
			check("saved", old)
		}
		must(root.Remove(path))
	}
}
