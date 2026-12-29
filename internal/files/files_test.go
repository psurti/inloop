package files

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/psurti/inloop/internal/doc"
)

func write(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

func folder(t *testing.T) string {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Find names the file that the system opens, whatever links lead there.
func TestFind(t *testing.T) {
	d := folder(t)
	write(t, d+"/real/a.md", "real")
	write(t, d+"/real/sub/b.md", "b")
	write(t, d+"/home/a.md", "home")
	write(t, d+"/home/-x.md", "x")
	link(t, d+"/real/sub", d+"/home/notes")
	link(t, d+"/real/a.md", d+"/home/named.md")
	at := func(dir string) { t.Chdir(dir) } // sets PWD too, as a shell does
	for _, x := range []struct{ in, path, want string }{
		{"home", "a.md", "home/a.md"},
		{"home", "./a.md", "home/a.md"},
		{"home", "-x.md", "home/-x.md"},
		{"home", "named.md", "home/named.md"},
		{"home", "notes/b.md", "real/sub/b.md"},
		{"home", "notes/../a.md", "real/a.md"},
		{"home/notes", "../a.md", "real/a.md"},
		{"home/notes", "..", "real"},
		{"home", "notes", "real/sub"},
		{"home", "notes/", "real/sub"},
		{"home", ".", "home"},
		{"home", d + "/home/notes/b.md", "real/sub/b.md"},
	} {
		at(d + "/" + x.in)
		got, err := Find(x.path)
		if err != nil || got.Path != d+"/"+x.want {
			t.Errorf("%s in %s: %v %v", x.path, x.in, got, err)
			continue
		}
		if i, _ := os.Stat(x.path); i.IsDir() != got.Dir {
			t.Errorf("%s: folder %v", x.path, got.Dir)
		}
		if !got.Dir {
			a, _ := os.ReadFile(x.path)
			b, _ := os.ReadFile(got.Path)
			if string(a) != string(b) {
				t.Errorf("%s in %s is another file", x.path, x.in)
			}
		}
	}
}

func TestFindRefuses(t *testing.T) {
	d := folder(t)
	t.Chdir(d)
	write(t, "a.md", "")
	write(t, "locked.md", "")
	os.Chmod("locked.md", 0)
	os.Mkdir("closed", 0)
	link(t, "nowhere", "broken")
	if err := syscall.Mkfifo("pipe", 0o644); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"": "empty", "none.md": "no such file or folder. To compare", "broken": "no such file", "a.md/": "not a directory",
		"pipe": "neither", "/dev/null": "neither", "locked.md": "permission denied", "closed": "permission denied",
	} {
		if os.Getuid() == 0 && want == "permission denied" {
			continue
		}
		if got, err := Find(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
}

// A place at the end counts only if no file has the whole name.
func TestFindAtLine(t *testing.T) {
	d := folder(t)
	t.Chdir(d)
	for _, n := range []string{"a.go", "b.go", "b.go:12", "sub/c,1.go", "x:y"} {
		write(t, n, "")
	}
	link(t, "a.go", "link")
	link(t, "nowhere", "broken")
	os.Mkdir("dir:3", 0o755)
	for in, want := range map[string]Target{
		"a.go:12": {Path: "a.go", At: doc.Spot{Line: 12}}, "a.go:12:5": {Path: "a.go", At: doc.Spot{Line: 12, Column: 5}},
		"a.go:12,5": {Path: "a.go", At: doc.Spot{Line: 12, Column: 5}}, "a.go:12:": {Path: "a.go", At: doc.Spot{Line: 12}},
		"b.go:12": {Path: "b.go:12"}, "b.go:12:5": {Path: "b.go:12", At: doc.Spot{Line: 5}}, "b.go:13:5": {Path: "b.go", At: doc.Spot{Line: 13, Column: 5}},
		"sub/c,1.go:2": {Path: "sub/c,1.go", At: doc.Spot{Line: 2}}, "x:y:7": {Path: "x:y", At: doc.Spot{Line: 7}}, "link:3": {Path: "link", At: doc.Spot{Line: 3}},
		"dir:3": {Path: "dir:3", Dir: true},
	} {
		want.Path = d + "/" + want.Path
		if got, err := Find(in); err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
	write(t, "locked", "")
	os.Chmod("locked", 0)
	for in, want := range map[string]string{
		"a.go:0": "a.go:0: lines and columns are counted from 1", "a.go:12:0": "a.go:12:0: lines and", ".:3": ".:3: a folder has no lines", "sub:3:4": "a folder has",
		"none.go:12": "none.go: no such file", "none.go:12:5": "none.go: no such file", "none.go:0": "none.go: no such file", "broken:3": "broken: no such file",
		"HEAD:a": "HEAD:a: no such file", "a.go:1:2:3": "a.go:1: no such file", "a.go:": "a.go:: no such file", "a.go:x": "a.go:x: no such", ":12": ":12: no such file",
		"a.go,12": "a.go,12: no such file", "a.go/:3": "not a directory", "locked:3": "locked: permission denied",
	} {
		if os.Getuid() == 0 && strings.Contains(want, "denied") {
			continue
		}
		if got, err := Find(in); err == nil || !strings.HasPrefix(err.Error(), want) && !strings.Contains(err.Error(), ": "+want) {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
}

// macOS's own protection cannot be set up in a test, so this makes its error.
func TestBlockedByMacOS(t *testing.T) {
	want := error(syscall.EPERM)
	if runtime.GOOS == "darwin" {
		want = errBlocked
	}
	if err := reason(&os.PathError{Op: "open", Path: "x", Err: syscall.EPERM}); err != want {
		t.Error(err)
	}
	if err := reason(&os.PathError{Op: "open", Path: "x", Err: syscall.EACCES}); err != syscall.EACCES {
		t.Error(err)
	}
}

func TestRead(t *testing.T) {
	d := folder(t)
	if x, err := Read(write(t, d+"/a", "one\ntwo\n")); err != nil || len(x.Lines) != 2 {
		t.Error(x, err)
	}
	if x, err := Read(write(t, d+"/empty", "")); err != nil || x == nil || len(x.Lines) != 0 {
		t.Error(x, err)
	}
	if x, err := Read(write(t, d+"/bin", "a\x00b")); err != nil || x != nil {
		t.Error(x, err)
	}
	if _, err := Read(d); err == nil {
		t.Error("a folder was read")
	}
	if _, err := Describe(d); err == nil {
		t.Error("a folder was described as a file")
	}
	syscall.Mkfifo(d+"/pipe", 0o644)
	if _, err := Read(d + "/pipe"); err == nil {
		t.Error("a pipe was read")
	}
	if _, err := Describe(d + "/pipe"); err != errOther {
		t.Error("a pipe was described: ", err)
	}
}

func TestList(t *testing.T) {
	d := folder(t)
	for _, n := range []string{"b.md", "A.md", "c", ".hidden", ".kept", "sub/x", ".git/y", "bad\x1b[31m\nname"} {
		write(t, d+"/"+n, "")
	}
	link(t, "sub", d+"/to-sub")
	link(t, "c", d+"/to-c")
	link(t, "nowhere", d+"/broken")
	l, err := List(d, ".kept", ".git", ".none", "")
	names, dirs := l.Names, l.Dirs
	if want := []string{".kept", "A.md", "b.md", "bad\x1b[31m\nname", "broken", "c", "to-c"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("%q %v", names, err)
	}
	if !slices.Equal(dirs, []string{".git", "sub", "to-sub"}) {
		t.Errorf("%q", dirs)
	}
	if len(l.Broken) != 1 || !l.Broken["broken"] {
		t.Error(l.Broken)
	}
	if _, err := List(d + "/none"); err == nil || strings.Contains(err.Error(), d) {
		t.Error(err)
	}
}

func TestSpelling(t *testing.T) {
	d := folder(t)
	write(t, d+"/README.md", "")
	write(t, d+"/caf\u00e9.md", "")
	link(t, "README.md", d+"/Link")
	same := func(in, want string) {
		t.Helper()
		if _, err := os.Lstat(d + "/" + in); err != nil {
			t.Skip("this disk tells the names apart")
		}
		if got := Spelling(d, in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for in, want := range map[string]string{"README.md": "README.md", "none": "none", "": ""} {
		if got := Spelling(d, in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	same("readme.md", "README.md")
	same("cafe\u0301.md", "caf\u00e9.md")
	same("LINK", "Link") // the link itself, and not its target
}

func TestReadme(t *testing.T) {
	for want, names := range map[string][]string{
		"":                {"a.md", "readme.go"},
		"ReadMe.md":       {"README", "README.txt", "ReadMe.md", "readme.markdown"},
		"readme.markdown": {"README", "readme.markdown"},
		"README":          {"README.txt", "README"},
		"README.txt":      {"README.txt", "z"},
	} {
		if got := Readme(names); got != want {
			t.Errorf("%q: %q", names, got)
		}
	}
}
