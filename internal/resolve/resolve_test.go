package resolve

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/merge"
	"github.com/psurti/inloop/internal/testrepo"
)

type bench struct {
	*testrepo.Repo
	t     *testing.T
	repo  *git.Repo
	store *Store
}

func setup(t *testing.T) *bench {
	g := testrepo.New(t)
	return &bench{Repo: g, t: t}
}

func (b *bench) open(path string) *File {
	b.t.Helper()
	if b.repo == nil {
		r, err := git.Open(context.Background(), b.Dir)
		if err != nil {
			b.t.Fatal(err)
		}
		b.repo, b.store = r, NewStore(b.t.TempDir(), r.Top)
	}
	f, err := Open(b.repo, b.store, path)
	if err != nil {
		b.t.Fatal(err)
	}
	return f
}

func (b *bench) read(p string) string {
	b.t.Helper()
	s, err := os.ReadFile(filepath.Join(b.Dir, p))
	if err != nil {
		b.t.Fatal(err)
	}
	return string(s)
}

func (b *bench) do(f *File, k merge.Kind, nth, side int) {
	b.t.Helper()
	for i, p := range f.Session.Parts() {
		if p.State != merge.Plain {
			if nth--; nth < 0 {
				if err := f.Session.Do(merge.Step{Kind: k, At: i, Side: side}, false); err != nil {
					b.t.Fatal(err)
				}
				return
			}
		}
	}
	b.t.Fatal("no such conflict")
}

// all records every file of the working folder and git's folder.
func (b *bench) all() map[string]string {
	m := map[string]string{}
	filepath.WalkDir(b.Dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			s, _ := os.ReadFile(p)
			i, _ := d.Info()
			m[strings.TrimPrefix(p, b.Dir+"/")] = i.Mode().String() + string(s)
		}
		return nil
	})
	return m
}

func (b *bench) changed(was map[string]string) (out []string) {
	now := b.all()
	for p, s := range now {
		if was[p] != s && !strings.HasPrefix(p, ".git/objects/") {
			out = append(out, p)
		}
	}
	for p := range was {
		if _, ok := now[p]; !ok {
			out = append(out, "-"+p)
		}
	}
	return
}

const (
	base   = "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\n"
	ours   = "a\nLEFT\nc\nd\ne\nf\ng\nh\ni\nleft2\nk\n"
	theirs = "a\nRIGHT\nc\nd\ne\nCLEAN\ng\nh\ni\nright2\nk\n"
)

func TestMerge(t *testing.T) {
	b := setup(t)
	b.Write("other.txt", "unrelated\n")
	b.Write("run.sh", base)
	os.Chmod(filepath.Join(b.Dir, "run.sh"), 0o755)
	b.Conflict("run.sh", base, ours, theirs)
	b.Write("other.txt", "changed, not staged\n")
	before := b.read("run.sh")
	was := b.all()
	f := b.open("run.sh")
	if f.Kind != Lines || f.Name != [2]string{"main", "other"} || f.Session.Open() != 2 {
		t.Fatalf("%+v %d", f, f.Session.Open())
	}
	if f.Fresh != strings.ReplaceAll(before, "<<<<<<< HEAD", "<<<<<<< main") {
		t.Errorf("git's conflicts were not repeated:\n%s", f.Fresh)
	}
	b.do(f, merge.Only, 0, merge.Left)
	if err := f.Resolve(0); err == nil {
		t.Error("resolved with an undecided conflict")
	}
	if c := b.changed(was); len(c) != 0 {
		t.Errorf("changed before saving: %v", c)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if c := b.changed(was); len(c) != 1 || c[0] != "run.sh" {
		t.Errorf("saving changed %v", c)
	}
	if s, _ := os.ReadFile(f.Backup); string(s) != before {
		t.Error("the backup differs from the file")
	}
	f = b.open("run.sh") // as after a new start
	if f.Session.Open() != 1 || !strings.Contains(f.Session.Text(), "LEFT\nc\nd\ne\nCLEAN\n") {
		t.Errorf("%d open:\n%s", f.Session.Open(), f.Session.Text())
	}
	b.do(f, merge.Orig, 0, 0)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestDecideAndResolve(t *testing.T) {
	b := setup(t)
	b.Write("other.txt", "unrelated\n")
	b.Conflict("f.txt", base, ours, theirs)
	b.Write("other.txt", "changed, not staged\n")
	f := b.open("f.txt")
	b.do(f, merge.Only, 0, merge.Right)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	b.do(f, merge.Add, 0, merge.Left) // a second save must know its own file
	b.do(f, merge.Orig, 1, 0)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	was := b.all()
	if err := f.Resolve(0); err != nil {
		t.Fatal(err)
	}
	want := "a\nRIGHT\nLEFT\nc\nd\ne\nCLEAN\ng\nh\ni\nj\nk\n"
	if g := b.read("f.txt"); g != want {
		t.Errorf("%q", g)
	}
	if c := b.changed(was); len(c) != 1 || c[0] != ".git/index" {
		t.Errorf("resolving changed %v", c)
	}
	if s := b.Git("status", "--porcelain"); s != "M  f.txt\n M other.txt" {
		t.Errorf("%q", s)
	}
	if g := b.Git("show", ":f.txt"); g+"\n" != want {
		t.Errorf("staged %q", g)
	}
	if _, err := Open(b.repo, b.store, "f.txt"); !errors.Is(err, ErrGone) {
		t.Errorf("a resolved file opened: %v", err)
	}
	if n := Next(b.repo, false); !strings.Contains(n, "git merge --continue") {
		t.Error(n)
	}
}

func TestNames(t *testing.T) {
	two := func(b *bench) {
		b.Write("f", base)
		b.Commit("base")
		b.Git("checkout", "-q", "-b", "topic")
		b.Write("f", theirs)
		b.Commit("My work")
		b.Git("checkout", "-q", "main")
		b.Write("f", ours)
		b.Commit("Theirs")
	}
	for _, c := range []struct {
		name        string
		run         func(b *bench)
		left, right string
		next        string
	}{
		{"merge", func(b *bench) { b.Try("merge", "topic") }, "main", "topic", "git merge --continue"},
		{"rebase", func(b *bench) { b.Git("checkout", "-q", "topic"); b.Try("rebase", "main") }, "main", " My work", "git rebase --continue"},
		{"rebase apply", func(b *bench) { b.Git("checkout", "-q", "topic"); b.Try("rebase", "--apply", "main") }, "main", " My work", "git rebase --continue"},
		{"cherry-pick", func(b *bench) { b.Try("cherry-pick", "topic") }, "main", " My work", "git cherry-pick --continue"},
		{"revert", func(b *bench) {
			b.Write("f", strings.Replace(ours, "LEFT", "later", 1))
			b.Commit("Later")
			b.Try("revert", "--no-edit", "HEAD~1")
		}, "main", " Theirs", "git revert --continue"},
		{"stash", func(b *bench) {
			b.Write("f", strings.Replace(ours, "LEFT", "stashed", 1))
			b.Git("stash")
			b.Write("f", strings.Replace(ours, "LEFT", "newer", 1))
			b.Commit("Newer")
			b.Try("stash", "pop")
		}, "Updated upstream", "Stashed changes", "git stash drop"},
		{"detached", func(b *bench) { b.Git("checkout", "-q", "--detach"); b.Try("merge", "topic") }, "?", "topic", "git merge --continue"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := setup(t)
			two(b)
			c.run(b)
			f := b.open("f")
			left := c.left
			if left == "?" {
				left = b.Git("rev-parse", "--short", "HEAD")
			}
			if f.Name[0] != left || !strings.HasSuffix(f.Name[1], c.right) {
				t.Errorf("sides are %q", f.Name)
			}
			if c.name == "revert" && !strings.HasPrefix(f.Name[1], "before ") {
				t.Errorf("%q", f.Name[1])
			}
			for f.Session.Open() > 0 {
				for i, p := range f.Session.Parts() {
					if p.State.Open() {
						f.Session.Do(merge.Step{Kind: merge.Only, At: i, Side: merge.Right}, true)
						break
					}
				}
			}
			if err := f.Resolve(0); err != nil {
				t.Fatal(err)
			}
			if n := Next(b.repo, f.Stash); !strings.Contains(n, c.next) {
				t.Error(n)
			}
		})
	}
}

func TestConversions(t *testing.T) {
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	for _, c := range []struct {
		name string
		set  func(b *bench)
		conv func(string) string
	}{
		{"attribute", func(b *bench) { b.Write(".gitattributes", "* text eol=crlf\n") }, crlf},
		{"autocrlf", func(b *bench) { b.Git("config", "core.autocrlf", "true") }, crlf},
		{"stored with CRLF", func(b *bench) {}, crlf},
		{"filter", func(b *bench) {
			b.Git("config", "filter.up.clean", "tr A-Z a-z")
			b.Git("config", "filter.up.smudge", "tr a-z A-Z")
			b.Write(".gitattributes", "*.txt filter=up\n")
		}, strings.ToUpper},
		{"marker length", func(b *bench) { b.Write(".gitattributes", "*.txt conflict-marker-size=12\n") }, func(s string) string { return s }},
		{"diff3 style", func(b *bench) { b.Git("config", "merge.conflictStyle", "diff3") }, func(s string) string { return s }},
		{"zdiff3 style", func(b *bench) { b.Git("config", "merge.conflictStyle", "zdiff3") }, func(s string) string { return s }},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := setup(t)
			c.set(b)
			b.Conflict("f.txt", c.conv(base), c.conv(strings.Replace(ours, "LEFT", "one", 1)), c.conv(strings.Replace(theirs, "RIGHT", "two", 1)))
			f := b.open("f.txt")
			if f.Session.Open() != 2 {
				t.Fatalf("%d open", f.Session.Open())
			}
			b.do(f, merge.Orig, 0, 0)
			b.do(f, merge.Only, 1, merge.Left)
			b.do(f, merge.Add, 1, merge.Right)
			if err := f.Resolve(0); err != nil {
				t.Fatal(err)
			}
			want := c.conv("a\nb\nc\nd\ne\nCLEAN\ng\nh\ni\nleft2\nright2\nk\n")
			if g := b.read("f.txt"); g != want {
				t.Errorf("%q\n%q", g, want)
			}
		})
	}
}

func TestNoFinalNewline(t *testing.T) {
	b := setup(t)
	b.Conflict("f", "a\nb", "a\nL", "a\nR\n")
	f := b.open("f")
	b.do(f, merge.Only, 0, merge.Left)
	if err := f.Resolve(0); err != nil {
		t.Fatal(err)
	}
	if g := b.read("f"); g != "a\nL" {
		t.Errorf("%q", g)
	}
}

func TestFixedByHandBefore(t *testing.T) {
	b := setup(t)
	b.Conflict("f", base, ours, theirs)
	s := b.read("f")
	i, j := strings.Index(s, "<<<<<<<"), strings.Index(s, ">>>>>>> other\n")+len(">>>>>>> other\n")
	b.Write("f", s[:i]+"by hand\n"+s[j:])
	f := b.open("f")
	if f.Session.Open() != 1 || !strings.Contains(f.Session.Text(), "by hand") {
		t.Fatal("the earlier fix is gone")
	}
	was := b.read("f")
	if err := f.Restart(); err != nil {
		t.Fatal(err)
	}
	if f.Session.Open() != 2 || b.read("f") != was {
		t.Error("starting again is wrong, or changed the file")
	}
	if s, _ := os.ReadFile(f.Backup); string(s) != was {
		t.Error("no backup")
	}
	f.Session.Undo()
	if f.Session.Text() != was {
		t.Error("undo does not bring the earlier result back")
	}
}

func TestWholeFiles(t *testing.T) {
	png := func(s string) string { return "\x89PNG\x00" + s }
	lfs := func(s string) string {
		return "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat(s, 64) + "\nsize 5\n"
	}
	for _, c := range []struct {
		name     string
		b, l, r  string
		choice   int
		want     string
		fact     string
		attr     string
		rightOpt string
	}{
		{"binary", png("0"), png("1"), png("2"), 1, png("2"), "binary", "", "Keep the complete version of other"},
		{"lfs", lfs("a"), lfs("b"), lfs("c"), 0, lfs("b"), "Git LFS", "", ""},
		{"latin", "caf\xe9\n", "th\xe9\n", "\xe9t\xe9\n", 1, "\xe9t\xe9\n", "UTF-8", "", ""},
		{"attribute", "1\n", "2\n", "3\n", 1, "3\n", "settings", "f -merge\n", ""},
		{"they deleted it", "1\n", "2\n", "", 0, "2\n", "other deleted this file, and main changed it", "", "Delete the file (other)"},
		{"we deleted it", "1\n", "", "3\n", 1, "3\n", "main deleted this file, and other changed it", "", "Keep the edited file (other)"},
		{"they deleted it, delete", "1\n", "2\n", "", 1, "", "", "", ""},
		{"we deleted it, delete", "1\n", "", "3\n", 0, "", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := setup(t)
			b.Write("keep", "x")
			if c.attr != "" {
				b.Write(".gitattributes", c.attr)
			}
			b.Write("d/f", c.b)
			b.Write("f", c.b)
			b.Commit("base")
			side := func(s string) {
				for _, p := range []string{"f", "d/f"} {
					if s == "" {
						os.Remove(filepath.Join(b.Dir, p))
					} else {
						b.Write(p, s)
					}
				}
			}
			b.Git("checkout", "-q", "-b", "other")
			side(c.r)
			b.Commit("theirs")
			b.Git("checkout", "-q", "main")
			side(c.l)
			b.Commit("ours")
			b.Try("merge", "other")
			f := b.open("f")
			if f.Kind != Whole || !strings.Contains(strings.Join(f.Facts, ""), c.fact) {
				t.Fatalf("%v %q", f.Kind, f.Facts)
			}
			if c.rightOpt != "" && f.Options[1].Text != c.rightOpt {
				t.Errorf("%q", f.Options[1].Text)
			}
			if f.Resolve(2) == nil {
				t.Error("an option that is not there was accepted")
			}
			if err := f.Resolve(c.choice); err != nil {
				t.Fatal(err)
			}
			s, err := os.ReadFile(filepath.Join(b.Dir, "f"))
			if string(s) != c.want || (c.want == "") != errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%q %v", s, err)
			}
			u := b.Git("ls-files", "-u")
			if strings.Contains(u, "\tf") || !strings.Contains(u, "\td/f") {
				t.Errorf("unmerged:\n%s", u)
			}
		})
	}
}

func TestHandEditOfWholeFile(t *testing.T) {
	b := setup(t)
	b.Conflict("i.png", "\x00a", "\x00b", "\x00c")
	b.Write("i.png", "\x00by hand")
	f := b.open("i.png")
	if f.Options[2] == nil {
		t.Fatal("the present file is not offered")
	}
	if err := f.Resolve(2); err != nil || b.read("i.png") != "\x00by hand" {
		t.Error(err, b.read("i.png"))
	}
}

func TestOnlyRenamed(t *testing.T) {
	b := setup(t)
	b.Write("f", base)
	b.Commit("base")
	b.Git("checkout", "-q", "-b", "other")
	b.Git("mv", "f", "g")
	b.Commit("rename")
	b.Git("checkout", "-q", "main")
	b.Git("rm", "-q", "f")
	b.Commit("delete")
	b.Try("merge", "other")
	f := b.open("g")
	if f.Kind != Whole || f.Options[1].Text != "Keep the file (other)" {
		t.Errorf("%v %+v %+v", f.Kind, f.Options[1], f.Facts)
	}
}

func TestLeftToTheShell(t *testing.T) {
	b := setup(t)
	b.Write("a", base)
	os.Symlink("one", filepath.Join(b.Dir, "l"))
	b.Commit("base")
	link := func(s string) {
		os.Remove(filepath.Join(b.Dir, "l"))
		os.Symlink(s, filepath.Join(b.Dir, "l"))
	}
	b.Git("checkout", "-q", "-b", "other")
	b.Git("mv", "a", "theirs")
	link("two")
	b.Commit("theirs")
	b.Git("checkout", "-q", "main")
	b.Git("mv", "a", "ours")
	link("three")
	b.Commit("ours")
	b.Try("merge", "other")
	for p, fact := range map[string]string{"l": "Target in other: two", "theirs": "only one version", "ours": "only one version"} {
		f := b.open(p)
		if f.Kind != Shell || !strings.Contains(strings.Join(f.Facts, "\n"), fact) {
			t.Errorf("%s: %v %q", p, f.Kind, f.Facts)
		}
		was := b.all()
		if f.Resolve(0) == nil || len(b.changed(was)) != 0 {
			t.Errorf("%s was resolved", p)
		}
	}
}

// Whatever happens outside inloop between any two steps, inloop writes nothing over it.
func TestOutsideChanges(t *testing.T) {
	for name, change := range map[string]func(b *bench){
		"file":    func(b *bench) { b.Write("f", "from another program\n") },
		"removed": func(b *bench) { os.Remove(filepath.Join(b.Dir, "f")) },
		"link": func(b *bench) {
			os.Remove(filepath.Join(b.Dir, "f"))
			os.Symlink("elsewhere", filepath.Join(b.Dir, "f"))
		},
		"abort": func(b *bench) { b.Git("merge", "--abort") },
		"added": func(b *bench) { b.Git("add", "f") },
	} {
		for _, at := range []string{"", "checked", "backed up", "written"} {
			if at != "" && (name == "abort" || name == "added") {
				continue // these are only looked at first
			}
			t.Run(name+" "+at, func(t *testing.T) {
				b := setup(t)
				b.Conflict("f", base, ours, theirs)
				f := b.open("f")
				b.do(f, merge.Only, 0, 0)
				b.do(f, merge.Only, 1, 0)
				result := f.Session.Text()
				var was map[string]string
				step = func(s string) {
					if s == at {
						step = func(string) {}
						change(b)
						was = b.all()
					}
				}
				defer func() { step = func(string) {} }()
				step("")
				err := f.Resolve(0)
				if !errors.Is(err, ErrOutside) {
					t.Errorf("%v", err)
				}
				for _, c := range b.changed(was) {
					t.Errorf("%s changed", c)
				}
				if f.Session.Text() != result {
					t.Error("the result is gone")
				}
				p, err := f.SaveCopy()
				if s, _ := os.ReadFile(p); err != nil || string(s) != result {
					t.Error("the result could not be saved apart")
				}
			})
		}
	}
}

func TestIndexLocked(t *testing.T) {
	b := setup(t)
	b.Conflict("f", base, ours, theirs)
	f := b.open("f")
	b.do(f, merge.Only, 0, 0)
	b.do(f, merge.Only, 1, 0)
	lock := filepath.Join(b.Dir, ".git", "index.lock")
	os.WriteFile(lock, nil, 0o644)
	if err := f.Resolve(0); !errors.Is(err, ErrNotStaged) {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(b.read("f"), "LEFT") || !strings.Contains(b.Git("ls-files", "-u"), "f") {
		t.Error("the file is not written, or the conflict is gone")
	}
	os.Remove(lock)
	if err := f.Resolve(0); err != nil {
		t.Error("trying again:", err)
	}
}

func TestBackupFails(t *testing.T) {
	b := setup(t)
	b.Conflict("f", base, ours, theirs)
	f := b.open("f")
	b.do(f, merge.Only, 0, 0)
	os.WriteFile(filepath.Dir(b.store.backups), nil, 0o600) // a file where the folder should be
	was := b.all()
	if err := f.Save(); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Errorf("%v", err)
	}
	if c := b.changed(was); len(c) != 0 {
		t.Errorf("%v changed", c)
	}
}

// A stop at any step leaves the old or the new file in full, and the draft.
func TestStoppedHalfway(t *testing.T) {
	for _, at := range []string{"checked", "backed up", "written", "renamed", "staged"} {
		t.Run(at, func(t *testing.T) {
			b := setup(t)
			b.Conflict("f", base, ours, theirs)
			f := b.open("f")
			old := b.read("f")
			b.do(f, merge.Only, 0, 0)
			b.do(f, merge.Only, 1, 1)
			f.Keep()
			result := f.Session.Text()
			step = func(s string) {
				if s == at {
					panic("stop")
				}
			}
			func() {
				defer func() { recover(); step = func(string) {} }()
				f.Resolve(0)
			}()
			now := b.read("f")
			if now != old && now != result {
				t.Fatalf("half written: %q", now)
			}
			if s := b.Git("status", "--porcelain"); strings.Contains(s, "inloop") {
				t.Errorf("something is left in the working folder: %s", s)
			}
			ds := b.store.Drafts()
			if len(ds) != 1 {
				t.Fatalf("%d drafts", len(ds))
			}
			if at == "staged" {
				return
			}
			g := b.open("f")
			d, fits := g.Draft()
			if fits != (now == old) {
				t.Errorf("the draft fits: %v", fits)
			}
			if fits {
				if err := g.Restore(d); err != nil || g.Session.Text() != result || !g.Session.Unsaved() {
					t.Error("not restored", err)
				}
				return
			}
			p, err := b.store.Export(d)
			if s, _ := os.ReadFile(p); err != nil || string(s) != result {
				t.Errorf("%v %q", err, s)
			}
			if len(b.store.Drafts()) != 0 {
				t.Error("the draft is still there")
			}
		})
	}
}

func TestPrivateAndSwept(t *testing.T) {
	b := setup(t)
	b.Conflict("f", base, ours, theirs)
	f := b.open("f")
	b.do(f, merge.Only, 0, 0)
	f.Keep()
	f.Save()
	if len(b.store.Drafts()) != 0 {
		t.Error("a draft is left after saving")
	}
	c, err := b.store.Copy("d/x.go", "text")
	if err != nil || filepath.Base(c) != "x.go" {
		t.Fatal(c, err)
	}
	for _, p := range []string{f.Backup, c} {
		if i, _ := os.Stat(p); i.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", p, i.Mode())
		}
		if i, _ := os.Stat(filepath.Dir(p)); i.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v", filepath.Dir(p), i.Mode())
		}
	}
	b.store.Sweep(b.repo.Dir)
	if _, err := os.Stat(f.Backup); err != nil {
		t.Error("a new backup was deleted")
	}
	past := time.Now().Add(-15 * 24 * time.Hour)
	os.Chtimes(f.Backup, past, past)
	// What an interrupted write left in git's folder goes after an hour, also if
	// the program was still called zm.
	for _, n := range []string{".inloop-1", ".zm-1", ".inloop-new", ".zm-new", "zm-1"} {
		p := filepath.Join(b.repo.Dir, n)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(n, "new") {
			os.Chtimes(p, past, past)
		}
	}
	b.store.Sweep(b.repo.Dir)
	if _, err := os.Stat(f.Backup); err == nil {
		t.Error("an old backup is left")
	}
	for n, stays := range map[string]bool{".inloop-1": false, ".zm-1": false, ".inloop-new": true, ".zm-new": true, "zm-1": true} {
		if _, err := os.Stat(filepath.Join(b.repo.Dir, n)); (err == nil) != stays {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestUnusualPaths(t *testing.T) {
	for _, p := range []string{"a b.txt", "*.txt", ":(top)x", "-n", "日本/ü.txt", "q\"uote", "[a]"} {
		t.Run(p, func(t *testing.T) {
			b := setup(t)
			b.Write("axtxt", "bystander\n")
			b.Conflict(p, base, ours, theirs)
			f := b.open(p)
			b.do(f, merge.Only, 0, 0)
			b.do(f, merge.Only, 1, 0)
			if err := f.Resolve(0); err != nil {
				t.Fatal(err)
			}
			if u := b.Git("ls-files", "-u"); u != "" {
				t.Error(u)
			}
		})
	}
}
