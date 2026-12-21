package snapshot

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestSafety(t *testing.T) {
	for _, f := range []Files{
		{{Name: "../a"}}, {{Name: ".git"}}, {{Name: "a", Mode: fs.ModeSetuid}}, {{Name: "a", Mode: fs.ModeNamedPipe}},
		{{Name: "a", Mode: fs.ModeSymlink, Data: []byte("/bad")}},
		{{Name: "a", Mode: fs.ModeSymlink, Data: []byte("b")}, {Name: "b", Mode: fs.ModeSymlink, Data: []byte("a")}},
		{{Name: "d", Mode: fs.ModeDir}, {Name: "d/a", Mode: fs.ModeSymlink, Data: []byte("..")}, {Name: "b", Mode: fs.ModeSymlink, Data: []byte("d/a/..")}},
	} {
		if f.Validate("") == nil {
			t.Fatal(f)
		}
	}
}
func TestApply(t *testing.T) {
	f := Files{{Name: "dir", Mode: fs.ModeDir}, {Name: "dir/run", Mode: 0755, Data: []byte("new")}, {Name: "link", Mode: fs.ModeSymlink, Data: []byte("dir/run")}}
	data, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Decode(bytes.NewReader(data), "link"); err == nil {
		t.Fatal("installer link")
	}
	if _, err = Decode(bytes.NewReader(data), "dir/run"); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.Mkdir("dir", 0700); err != nil {
		t.Fatal(err)
	}
	if err = root.WriteFile("dir/run", []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = root.Link("dir/run", "other"); err != nil {
		t.Fatal(err)
	}
	if err = f.Apply(root, false); err != nil {
		t.Fatal(err)
	}
	if err = f.Apply(root, true); err != nil {
		t.Fatal(err)
	}
	if err = f.Apply(root, true); err == nil {
		t.Fatal("merged staging")
	}
	for name, want := range map[string]string{"other": "old", "link": "new", ".dotfiles/link": "new"} {
		b, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || string(b) != want {
			t.Fatal(name, err)
		}
	}
	if err = root.Symlink("dir", "alias"); err != nil {
		t.Fatal(err)
	}
	if (Files{{Name: "alias", Mode: fs.ModeDir}}).Apply(root, false) == nil {
		t.Fatal("followed symlink")
	}
}
