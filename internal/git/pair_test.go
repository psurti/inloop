package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func paired(t *testing.T, old, now, name string) (*Repo, *Comparison) {
	t.Helper()
	r, c, err := OpenPair(context.Background(), old, now, name)
	if err == nil {
		err = r.Compare(c)
	}
	if err != nil {
		t.Fatal(err)
	}
	return r, c
}

// sketch is a short form of a text: a sign and the line for each unit.
func sketch(t *doc.Text) string {
	var b strings.Builder
	for _, u := range t.Units {
		if !u.Change {
			fmt.Fprintf(&b, " %s\n", t.Line(u.N))
			continue
		}
		if u.O >= 0 {
			fmt.Fprintf(&b, "-%s\n", t.Line(u.O))
		}
		if u.N >= 0 {
			fmt.Fprintf(&b, "+%s\n", t.Line(u.N))
		}
	}
	return b.String()
}

func TestPairOfFiles(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a b.txt"), filepath.Join(d, "-c.txt")
	write(t, a, "one\ntwo\n", 0o644)
	write(t, b, "one\n2\r\n", 0o755)
	for _, x := range []struct{ old, now, name, path, status, text string }{
		{a, b, "", b, "M", " one\n-two\n+2\n"},
		{a, b, "src/x.go", "src/x.go", "M", " one\n-two\n+2\n"},
		{os.DevNull, a, "", a, "A", "+one\n+two\n"},
		{a, os.DevNull, "", a, "D", "-one\n-two\n"},
	} {
		r, c := paired(t, x.old, x.now, x.name)
		if len(c.Files) != 1 {
			t.Fatalf("%v: %d files", x, len(c.Files))
		}
		f := c.Files[0]
		if f.Path != x.path || string(f.Status) != x.status || len(f.Facts()) > 0 {
			t.Errorf("%v: %s %c %q", x, f.Path, f.Status, f.Facts())
		}
		g := r.Load(c.Base, c.Commit, c.Files)[0]
		if g.Err != nil {
			t.Errorf("%v: %v", x, g.Err)
		} else if got := sketch(g.Text); got != x.text {
			t.Errorf("%v: %q", x, got)
		}
	}
	if _, c := paired(t, a, a, ""); len(c.Files) != 0 {
		t.Error("a file differs from itself")
	}
}

func TestPairOfFolders(t *testing.T) {
	d := t.TempDir()
	l, r := filepath.Join(d, "left"), filepath.Join(d, "right")
	write(t, l+"/same", "x\n", 0o644)
	write(t, r+"/same", "x\n", 0o644)
	write(t, l+"/sub/changed", "1\n2\n", 0o644)
	write(t, d+"/work/changed", "1\n3\n", 0o644) // as git difftool links the working files
	if err := os.MkdirAll(r+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	link := func(to, path string) {
		if err := os.Symlink(to, path); err != nil {
			t.Fatal(err)
		}
	}
	link(d+"/work/changed", r+"/sub/changed")
	write(t, l+"/run", "x\n", 0o644)
	write(t, r+"/run", "x\n", 0o755)
	write(t, l+"/before", "moved\n", 0o644)
	write(t, r+"/after", "moved\n", 0o644)
	write(t, l+"/gone", "g\n", 0o644)
	write(t, r+"/new", "", 0o644)
	write(t, l+"/bin", "a\x00", 0o644)
	write(t, r+"/bin", "b\x00", 0o644)
	write(t, l+"/.git/config", "no\n", 0o644)
	write(t, r+"/.hidden", "h\n", 0o644)
	link("nowhere", l+"/lost")
	link("elsewhere", r+"/lost")
	link(".", r+"/loop") // is not followed
	write(t, l+"/kind", "text\n", 0o644)
	link("nowhere", r+"/kind")
	p, c := paired(t, l, r, "")
	var got []string
	for i, g := range p.Load(c.Base, c.Commit, c.Files) {
		f := c.Files[i]
		s := fmt.Sprintf("%c %s", f.Status, f.Path)
		if f.OldPath != f.Path {
			s += " from " + f.OldPath
		}
		switch {
		case g.Err != nil:
			t.Errorf("%s: %v", s, g.Err)
			continue
		case g.Binary:
			s += " binary"
		default:
			s += " " + strings.ReplaceAll(sketch(g.Text), "\n", "|")
		}
		got = append(got, s)
	}
	want := []string{"A .hidden +h|", "R after from before ", "M bin binary", "D gone -g|", "T kind -text|+nowhere|", "A loop +.|", "M lost -nowhere|+elsewhere|", "A new ", "M run ", "M sub/changed  1|-2|+3|"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nand not\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	real, _ := filepath.EvalSymlinks(d + "/work/changed")
	for _, f := range c.Files {
		if f.Path == "sub/changed" && p.NewFile(f) != real {
			t.Errorf("the editor would open %s", p.NewFile(f))
		}
		if f.Path == "gone" && p.NewFile(f) != "" {
			t.Errorf("a removed file is %s", p.NewFile(f))
		}
	}
}

func TestPairMistakes(t *testing.T) {
	d := t.TempDir()
	write(t, d+"/a", "x", 0o644)
	for _, x := range [][3]string{{d + "/a", d + "/none", "no such file"}, {d, d + "/a", "only with another folder"}, {d, os.DevNull, "only with another folder"},
		{os.DevNull, os.DevNull, "nothing to compare"}, {d + "/a", "/dev/tty", "neither"}, {"", d + "/a", "no such file"}} {
		if _, _, err := OpenPair(context.Background(), x[0], x[1], ""); err == nil || !strings.Contains(err.Error(), x[2]) {
			t.Errorf("%q: %v", x, err)
		}
	}
}

// The settings and variables of a repository do not reach the comparison.
func TestPairInARepository(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one\r\ntwo\r\n")
	g.Write("b.txt", "one\ntwo\n")
	g.Write(".gitattributes", "*.txt -diff\n")
	g.Git("config", "core.autocrlf", "true")
	t.Chdir(g.Dir)
	t.Setenv("GIT_DIR", g.Dir+"/.git")
	t.Setenv("GIT_EXTERNAL_DIFF", "false")
	r, c := paired(t, "a.txt", "b.txt", "")
	got := r.Load("", "", c.Files)[0]
	if got.Err != nil || got.Binary || len(got.Text.Notes) != 1 || !strings.Contains(got.Text.Notes[0], "CRLF to LF on 2 lines") {
		t.Errorf("%+v", got)
	}
}

// listed gives each file with its status, its old name, and its lines or error.
func listed(t *testing.T, old, now string) string {
	t.Helper()
	p, c := paired(t, old, now, "")
	var b strings.Builder
	for i, g := range p.Load(c.Base, c.Commit, c.Files) {
		f := c.Files[i]
		fmt.Fprintf(&b, "%c %s<%s ", f.Status, f.Path, f.OldPath)
		if g.Err != nil {
			fmt.Fprintf(&b, "error: %v\n", g.Err)
		} else {
			fmt.Fprintf(&b, "%s\n", strings.ReplaceAll(sketch(g.Text), "\n", "|"))
		}
	}
	return b.String()
}

func folders(t *testing.T) (l, r string) {
	d := t.TempDir()
	for _, s := range []string{"/l", "/r"} {
		if err := os.Mkdir(d+s, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d + "/l", d + "/r"
}

// A link that leads to no ordinary file counts as itself.
func TestPairOfLinks(t *testing.T) {
	l, r := folders(t)
	for path, to := range map[string]string{l + "/a": "nowhere", r + "/b": "nowhere", r + "/masked": os.DevNull, r + "/new": os.DevNull} {
		if err := os.Symlink(to, path); err != nil {
			t.Fatal(err)
		}
	}
	write(t, l+"/masked", "text\n", 0o644)
	want := "R b<a  nowhere|\nT masked<masked -text|+/dev/null|\nA new<new +/dev/null|\n"
	if got := listed(t, l, r); got != want {
		t.Errorf("got\n%sand not\n%s", got, want)
	}
}

// Attributes of the user must not hide a difference.
func TestPairWithAttributes(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("XDG_CONFIG_HOME", d+"/config")
	write(t, d+"/config/git/attributes", "* text=auto\n", 0o644)
	write(t, d+"/crlf", "a\r\n", 0o644)
	write(t, d+"/lf", "a\n", 0o644)
	r, c := paired(t, d+"/crlf", d+"/lf", "")
	g := r.Load("", "", c.Files)[0]
	if g.Err != nil || sketch(g.Text) != "-a\n+a\n" || len(g.Text.Notes) != 1 {
		t.Errorf("%+v", g)
	}
}

// What cannot be read is listed with the reason, and does not hide the rest.
func TestPairUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	l, r := folders(t)
	shut := func(path string) {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(path, 0o755) })
	}
	write(t, l+"/changed", "1\n", 0o644)
	write(t, r+"/changed", "2\n", 0o644)
	write(t, l+"/file", "x\n", 0o755)
	write(t, r+"/file", "x\n", 0o755)
	shut(r + "/file")
	write(t, l+"/new/below", "x\n", 0o644)
	write(t, r+"/new/below", "x\n", 0o644)
	shut(r + "/new")
	write(t, l+"/old/below", "x\n", 0o644)
	write(t, r+"/old/below", "x\n", 0o644)
	write(t, r+"/older", "o\n", 0o644)
	shut(l + "/old")
	write(t, l+"/only/below", "x\n", 0o644)
	shut(l + "/only")
	folder := "error: this folder cannot be read: permission denied\n"
	want := "M changed<changed -1|+2|\nM file<file error: permission denied\nM new<new " + folder + "M old<old " + folder + "A older<older +o|\nD only<only " + folder
	if got := listed(t, l, r); got != want {
		t.Errorf("got\n%sand not\n%s", got, want)
	}
}

// Files of one size are told apart by their content, and each has one old name.
func TestPairOfManyRenames(t *testing.T) {
	l, r := folders(t)
	const n = 300
	for i := range n {
		write(t, fmt.Sprintf("%s/l%03d", l, i), fmt.Sprintf("%03d\n", i), 0o644)
		write(t, fmt.Sprintf("%s/r%03d", r, i), fmt.Sprintf("%03d\n", n+9-i), 0o644) // ten of them are new
	}
	write(t, l+"/x1", "same text\n", 0o644)
	write(t, l+"/x2", "same text\n", 0o644)
	write(t, r+"/y1", "same text\n", 0o644)
	_, c := paired(t, l, r, "")
	count := map[byte]int{}
	for _, f := range c.Files {
		count[f.Status]++
		if f.Path == "r020" && f.OldPath != "l289" || f.Path == "y1" && f.OldPath != "x1" || f.Path == "r000" && f.Status != 'A' {
			t.Errorf("%c %s from %s", f.Status, f.Path, f.OldPath)
		}
	}
	if count['R'] != n-10+1 || count['A'] != 10 || count['D'] != 10+1 {
		t.Errorf("%v", count)
	}
}
