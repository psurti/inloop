package view

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/page"
)

// startPair opens inloop as inloop diff does.
func startPair(t *testing.T, w int, old, now, name string) *driver {
	t.Helper()
	r, c, err := git.OpenPair(context.Background(), old, now, name)
	if err != nil {
		t.Fatal(err)
	}
	d := &driver{t: t}
	d.App = New(r, colour.TreeSitter, Hooks{
		Copy: func(s string) error { d.clip = s; return nil }, Helper: page.NewHelper(context.Background()),
		Support: support(t), Compare: c,
	})
	t.Cleanup(func() { d.Close(); close(d.paint) })
	d.Resize(w, 40)
	d.Start()
	d.settle()
	return d
}

func TestPairOfFolders(t *testing.T) {
	top := t.TempDir()
	l, r := filepath.Join(top, "l"), filepath.Join(top, "r")
	put(t, l+"/a.go", "package a\n\nvar one = 1\n")
	put(t, r+"/a.go", "package a\n\nvar two = 2\n")
	put(t, l+"/gone.txt", "gone\n")
	put(t, l+"/n.md", "# Title\n\nOld words.\n")
	put(t, r+"/n.md", "# Title\n\nNew words.\n")
	d := startPair(t, 180, l, r, "")
	d.has("3 Compare", "a.go", "gone.txt", "n.md", "+1 -1", "+0 -1", "var one", "var two", "New words.")
	d.hasNot("1 Changes", "2 History", "[ ]")
	d.press("n")
	if d.under(); d.doc.files[0].abs == "" {
		t.Error("the new file is not known")
	}
	for _, k := range []string{"1", "2", "R"} {
		d.press(k).has(onlyPaths)
	}
	d.press("n", "B").has("there is no blame")
	d.press("d").has("follows no names")
	d.press("C").has(notPull)
	d.press("a", "S", "N", "P", "3", "f", "s", "v", "c", "c", "z", "z", "u", "i", ",", ".", "backspace")
	d.press("home", "n", "o")
	real, _ := filepath.EvalSymlinks(r + "/a.go")
	if d.Edit == nil || d.Edit.Path != real || d.Edit.Line != 3 {
		t.Errorf("the editor gets %+v", d.Edit)
	}
	d.Edit = nil
	d.press("]", "o").has("there is no new version")
	if d.Edit != nil {
		t.Errorf("the editor gets %+v", d.Edit)
	}
	d.press("?")
	d.hasNot("who last changed", "callers", "Changes, History")
	d.press("?")

	put(t, r+"/a.go", "package a\n\nvar three = 3\n")
	put(t, r+"/later.txt", "later\n")
	d.press("r").has("Refreshed", "var three", "later.txt")
	if err := os.RemoveAll(r); err != nil {
		t.Fatal(err)
	}
	d.press("r").has("The comparison is not refreshed", "var three")
}

func TestPairOfFiles(t *testing.T) {
	top := t.TempDir()
	put(t, top+"/git-blob-x/m.go", "package m\n\nvar a = 1\n")
	put(t, top+"/m.go", "package m\n\nvar a = 2\n")
	d := startPair(t, 120, top+"/git-blob-x/m.go", top+"/m.go", "src/m.go")
	d.has("old \u2192 new", "m.go src/", "+1 -1", "var a = 2")
	d.hasNot("git-blob")
	d.press("n", "Y")
	if d.clip != "src/m.go" {
		t.Errorf("copied %q", d.clip)
	}
	d = startPair(t, 120, os.DevNull, top+"/m.go", "src/m.go")
	d.has("+3 -0")
	d = startPair(t, 120, top+"/m.go", top+"/m.go", "")
	d.has("There are no differences")
	d.press("n", "]", "o", "y", "enter", "B", "d", "r", "v")
	put(t, top+"/large.txt", strings.Repeat("0123456789abcde\n", 400<<10))
	d = startPair(t, 120, top+"/m.go", top+"/large.txt", "")
	d.has("6.2 MB")
	d.press("n", "enter").has("0123456789abcde")
}

func TestPairSaysWhy(t *testing.T) {
	top := t.TempDir()
	l, r := filepath.Join(top, "l"), filepath.Join(top, "r")
	put(t, l+"/gone.txt", "")
	put(t, r+"/new.txt", "")
	for path, to := range map[string]string{l + "/z1": "nowhere", r + "/z2": "nowhere", r + "/z3": os.DevNull} {
		if err := os.Symlink(to, path); err != nil {
			t.Fatal(err)
		}
	}
	d := startPair(t, 180, l, r, "")
	d.has("gone.txt", "new.txt", "The file is empty", "Renamed from z1. The content is unchanged.")
	d.hasNot("Could not load")
	for _, f := range d.doc.files[:2] {
		if strings.Join(f.facts, "|") != "The file is empty" {
			t.Errorf("%s: %q", f.Path, f.facts)
		}
	}
	d.press("home", "]", "]", "o").has("Cannot open z2: the link leads to no file")
	d.press("]", "o").has("Cannot open z3: the link leads to no file")
	if d.Edit != nil {
		t.Errorf("the editor gets %+v", d.Edit)
	}
}
