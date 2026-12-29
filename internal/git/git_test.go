package git

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

func open(t testing.TB, dir string) *Repo {
	t.Helper()
	r, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func changes(t testing.TB, r *Repo) *State {
	t.Helper()
	s, err := r.Changes()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func list(fs []*doc.File) (out []string) {
	for _, f := range fs {
		out = append(out, fmt.Sprintf("%s %c %s +%d -%d", strings.ToLower(f.Group.String()), f.Status, f.Path, f.Added, f.Removed))
	}
	return
}

func TestOpen(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a/b/c.txt", "x\n")
	g.Commit("one")
	if r := open(t, filepath.Join(g.Dir, "a", "b")); r.Top != g.Dir {
		t.Errorf("top is %s", r.Top)
	}
	w := filepath.Join(t.TempDir(), "tree")
	g.Git("worktree", "add", "-q", w)
	os.WriteFile(filepath.Join(w, "new"), nil, 0o644)
	if s := changes(t, open(t, w)); len(s.Files) != 1 || s.Branch != "tree" {
		t.Errorf("linked worktree: %+v", s)
	}
	if _, err := Open(context.Background(), t.TempDir()); !errors.Is(err, ErrNoRepo) {
		t.Errorf("outside a repository: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Open(context.Background(), g.Dir); !errors.Is(err, ErrNoGit) {
		t.Errorf("without git: %v", err)
	}
}

// snapshot records every file of the repository, git's own files included.
func snapshot(t *testing.T, dir string) map[string]string {
	m := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		i, _ := d.Info()
		s := i.Mode().String()
		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			s += fmt.Sprintf(" %x %v", sha256.Sum256(b), i.ModTime().UnixNano())
		}
		m[p] = s
		return nil
	})
	return m
}

func readAll(t *testing.T, r *Repo) {
	s := changes(t, r)
	for _, f := range s.Files {
		l := r.Load("", "", []*doc.File{f})[0]
		if l.Text == nil || f.Group == doc.Untracked || f.Group == doc.Conflicted {
			continue
		}
		for side, p := range []string{f.OldPath, f.Path} {
			if _, err := r.Blame(context.Background(), Subject{Commit: s.Head, Path: p, Text: l.Text, Side: side}.Converted()); err != nil {
				t.Error(p, side, err)
			}
		}
	}
	es, err := r.Log(s.Head, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		c, err := r.Commit(e.ID)
		if err != nil {
			t.Fatal(err)
		}
		r.Load(c.Base, c.ID, c.Files)
		for _, q := range [][]string{{e.ID}, {e.ID, "HEAD"}, {e.ID + "..."}} {
			x := compared(t, r, q...)
			for _, l := range r.Load(x.Base, x.Commit, x.Files) {
				if l.Err != nil {
					t.Error(q, l.Err)
				}
			}
		}
	}
	r.Editor()
}

func TestReadingChangesNothing(t *testing.T) {
	g := testrepo.New(t)
	for i := range 5 {
		g.Write(fmt.Sprint("f", i), "x\n")
	}
	g.Commit("one")
	time.Sleep(1100 * time.Millisecond) // so that git trusts its recorded times
	g.Write("f1", "changed\n")
	g.Write("f2", "staged\n")
	g.Git("add", "f2")
	g.Write("new", "n\n")
	later := time.Now().Add(time.Second)
	os.Chtimes(filepath.Join(g.Dir, "f3"), later, later) // touched, not changed
	before := snapshot(t, g.Dir)
	r := open(t, g.Dir)
	if got := list(changes(t, r).Files); !slices.Equal(got, []string{"staged M f2 +1 -1", "unstaged M f1 +1 -1", "untracked ? new +0 -0"}) {
		t.Errorf("listed %q", got)
	}
	readAll(t, r)
	after := snapshot(t, g.Dir)
	for p, s := range before {
		if after[p] != s {
			t.Errorf("%s changed", p)
		}
	}
	for p := range after {
		if before[p] == "" {
			t.Errorf("%s was added", p)
		}
	}
	// Another git command holds the lock: reading still works.
	lock := filepath.Join(g.Dir, ".git", "index.lock")
	os.WriteFile(lock, nil, 0o644)
	readAll(t, r)
	if _, err := os.Stat(lock); err != nil {
		t.Error("the other command's lock is gone")
	}
}

func TestProgramsInSettingsDoNotRun(t *testing.T) {
	g := testrepo.New(t)
	ran := filepath.Join(t.TempDir(), "ran")
	bad := filepath.Join(t.TempDir(), "bad")
	os.WriteFile(bad, []byte("#!/bin/sh\necho \"$0 $@\" >> '"+ran+"'\ncat \"$1\" 2>/dev/null\n"), 0o755)
	g.Write("a.x", "one\n")
	g.Write("touched.x", "\x00same")
	g.Write("changed.x", "\x00one")
	g.Write(".gitattributes", "*.x diff=bad\n")
	g.Commit("one")
	g.Write("a.x", "two\n")
	g.Commit("two")
	g.Write("a.x", "three\n")
	g.Write("changed.x", "\x00two")
	for _, k := range []string{"diff.external", "diff.bad.command", "diff.bad.textconv", "core.fsmonitor", "core.pager", "pager.diff", "pager.log", "pager.status", "gpg.program", "interactive.diffFilter"} {
		g.Git("config", k, bad)
	}
	g.Git("config", "log.showSignature", "true")
	h := filepath.Join(g.Dir, ".git", "hooks")
	os.MkdirAll(h, 0o755)
	os.WriteFile(filepath.Join(h, "post-index-change"), []byte("#!/bin/sh\necho hook >> '"+ran+"'\n"), 0o755)
	os.Remove(ran) // the commits above may have run the hook
	r := open(t, g.Dir)
	later := time.Now().Add(time.Second)
	os.Chtimes(filepath.Join(g.Dir, ".gitattributes"), later, later)
	os.Chtimes(filepath.Join(g.Dir, "touched.x"), later, later)
	if got := list(compared(t, r, "HEAD").Files); !slices.Equal(got, []string{" M a.x +1 -1", " M changed.x +0 -0"}) {
		t.Errorf("compared %q", got)
	}
	readAll(t, r)
	if _, err := r.Blame(context.Background(), Subject{Commit: g.Git("rev-parse", "HEAD"), Path: "a.x", Text: doc.Plain("two\n"), Side: 1, Stored: true}); err != nil {
		t.Error(err)
	}
	if b, err := os.ReadFile(ran); err == nil {
		t.Errorf("these ran: %s", b)
	}
	s := changes(t, r)
	if l := r.Load("", "", s.Files); len(l) != 2 || l[0].Err != nil || strings.Join(l[0].Text.SideLines(1), "") != "three" {
		t.Errorf("loaded %+v", l[0])
	}
}

// Settings that change the look of git's output must not confuse inloop.
func TestOddSettings(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b", "one\n\ntwo\n")
	g.Write("a", "one\n")
	g.Commit("one")
	g.Write("b", "one\n\nthree\n")
	g.Write("a", "uno\n")
	g.Write("order", "b\na\n")
	for _, kv := range []string{"diff.noprefix true", "diff.mnemonicPrefix true", "color.ui always", "color.diff always", "diff.context 0", "diff.interHunkContext 9",
		"diff.orderFile order", "diff.submodule log", "diff.relative true", "diff.suppressBlankEmpty true", "diff.renames copies", "diff.wordRegex .", "diff.algorithm patience",
		"status.showUntrackedFiles no", "status.relativePaths true", "status.short true", "status.branch true", "core.quotePath true", "core.abbrev 4", "log.date raw", "log.decorate full", "format.pretty oneline", "log.follow true"} {
		k, v, _ := strings.Cut(kv, " ")
		g.Git("config", k, v)
	}
	r := open(t, g.Dir)
	s := changes(t, r)
	if got := list(s.Files); !slices.Equal(got, []string{"unstaged M b +1 -1", "unstaged M a +1 -1", "untracked ? order +0 -0"}) {
		t.Fatalf("%q", got)
	}
	l := r.Load("", "", s.Files[:2])
	if l[0].Err != nil || strings.Join(l[0].Text.SideLines(1), "|") != "one||three" || strings.Join(l[1].Text.SideLines(0), "|") != "one" {
		t.Errorf("%+v", l)
	}
	if es, err := r.Log(s.Head, 0, 5); err != nil || len(es) != 1 || es[0].Title != "one" {
		t.Errorf("%v %v", es, err)
	}
	if c, err := r.Commit(s.Head); err != nil || c.Message != "one" || len(c.Files) != 2 {
		t.Errorf("%+v %v", c, err)
	}
}

func TestGroups(t *testing.T) {
	g := testrepo.New(t)
	g.Write("both", "a\n")
	g.Write("old name", "some text that is long enough\n")
	g.Commit("one")
	g.Write("both", "a\nb\n")
	g.Git("add", "both")
	g.Write("both", "a\nb\nc\n")
	g.Git("mv", "old name", "new\tname\nodd")
	g.Write(".gitignore", "ignored\n")
	g.Write("ignored", "x")
	names := []string{"-dash", "sp ace", ":(top)x", "*.star", "\xc3\xa9t\xc3\xa9", "dir/in/side"}
	for _, n := range names {
		g.Write(n, "1\n2\n")
	}
	r := open(t, g.Dir)
	s := changes(t, r)
	got := list(s.Files)
	for _, w := range []string{"staged M both +1 -0", "staged R new\tname\nodd +0 -0", "unstaged M both +1 -0", "untracked ? -dash +0 -0", "untracked ? dir/in/side +0 -0", "untracked ? .gitignore +0 -0"} {
		if !slices.Contains(got, w) {
			t.Errorf("%q is missing from %q", w, got)
		}
	}
	for _, x := range got {
		if strings.Contains(x, "ignored ") {
			t.Errorf("listed %q", x)
		}
	}
	for _, f := range s.Files {
		l := r.Load("", "", []*doc.File{f})[0]
		if l.Err != nil {
			t.Errorf("%q: %v", f.Path, l.Err)
		}
		if f.Group == doc.Unstaged && strings.Join(l.Text.SideLines(0), "") != "ab" {
			t.Errorf("an unstaged change is compared with %q", l.Text.SideLines(0))
		}
	}
	g.Git("add", "-A") // the same names, now through git's own diff
	s = changes(t, r)
	for i, l := range r.Load("", "", s.Files) {
		if l.Err != nil {
			t.Errorf("%q: %v", s.Files[i].Path, l.Err)
		}
	}
}

func TestConflicts(t *testing.T) {
	g := testrepo.New(t)
	g.Write("gone", "a\n")
	g.Write("dir/x[1]", "a\n")
	g.Conflict("f", "a\nb\nc\n", "a\nours\nc\n", "a\ntheirs\nc\n")
	r := open(t, g.Dir)
	g.Write("other", "not part of it\n")
	s := changes(t, r)
	if s.Op == nil || s.Op.Name != "Merge" || s.Op.Next != "git merge --continue" {
		t.Errorf("operation %+v", s.Op)
	}
	if got := list(s.Files); !slices.Equal(got, []string{"conflicted U f +0 -0", "untracked ? other +0 -0"}) {
		t.Fatalf("%q", got)
	}
	f := s.Files[0]
	if f.ConflictText() != "both modified" || len(f.Versions) != 4 {
		t.Errorf("%s %+v", f.ConflictText(), f.Versions)
	}
	if l := r.Load("", "", s.Files[:1])[0]; l.Err != nil || len(l.Text.Starts) != 1 {
		t.Errorf("%+v", l)
	}
	// Marker text alone is not a conflict, and a conflict needs no markers.
	g.Write("tutorial", "<<<<<<< a\n=======\n>>>>>>> b\n")
	g.Write("f", "solved, but not marked as resolved\n")
	s = changes(t, r)
	if s.Files[0].Path != "f" || s.Files[0].Group != doc.Conflicted || s.Files[1].Group == doc.Conflicted {
		t.Errorf("%q", list(s.Files))
	}
	os.Remove(filepath.Join(g.Dir, "f"))
	if l := r.Load("", "", changes(t, r).Files[:1])[0]; l.Err == nil {
		t.Error("a missing file has text")
	}
	g.Write("f", "solved\n")
	g.Git("add", "f")
	if s := changes(t, r); s.Op == nil || s.Files[0].Group != doc.Staged {
		t.Errorf("after resolving: %+v", s)
	}
}

func TestDeletedByUs(t *testing.T) {
	g := testrepo.New(t)
	g.Write("f", "a\n")
	g.Commit("base")
	g.Git("checkout", "-q", "-b", "other")
	g.Write("f", "b\n")
	g.Commit("theirs")
	g.Git("checkout", "-q", "main")
	g.Git("rm", "-q", "f")
	g.Commit("ours")
	g.Try("cherry-pick", "other")
	s := changes(t, open(t, g.Dir))
	if len(s.Files) != 1 || s.Files[0].ConflictText() != "deleted by us" || s.Op == nil || s.Op.Name != "Cherry-pick" {
		t.Errorf("%q %+v", list(s.Files), s.Op)
	}
}

func TestRebaseWithoutConflicts(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("f", "a\n", "b\n", "c\n")
	g.Git("merge", "--abort")
	g.Try("rebase", "other")
	g.Write("f", "d\n")
	g.Git("add", "f")
	if s := changes(t, open(t, g.Dir)); s.Op == nil || s.Op.Next != "git rebase --continue" {
		t.Errorf("%+v", s.Op)
	}
}

func TestCommits(t *testing.T) {
	g := testrepo.New(t)
	r := open(t, g.Dir)
	if s := changes(t, r); s.Head != "" || len(s.Files) != 0 {
		t.Errorf("new repository: %+v", s)
	}
	g.Write("a", "1\n")
	first := g.Commit("first")
	g.Git("checkout", "-q", "-b", "side")
	g.Write("b", "2\n")
	g.Commit("on the side")
	g.Git("checkout", "-q", "main")
	g.Write("c", "3\n")
	g.Commit("on main")
	g.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	c, err := r.Commit("HEAD")
	if err != nil || len(c.Parents) != 2 || !slices.Equal(list(c.Files), []string{" A b +1 -0"}) {
		t.Errorf("merge: %+v %v %q", c, err, list(c.Files))
	}
	if c, err = r.Commit(first); err != nil || c.ParentMissing || !slices.Equal(list(c.Files), []string{" A a +1 -0"}) {
		t.Errorf("first: %+v %v", c, err)
	}
	d := filepath.Join(t.TempDir(), "shallow")
	g.Git("clone", "-q", "--depth", "1", "file://"+g.Dir, d)
	r = open(t, d)
	if c, err = r.Commit("HEAD"); err != nil || !c.ParentMissing || len(c.Files) != 0 {
		t.Errorf("shallow: %+v %v", c, err)
	}
}

// Both sides rebuilt from every diff must equal the files git has stored, and
// the counts must equal git's. INLOOP_REPOS adds more repositories to compare.
func TestAgreesWithGit(t *testing.T) {
	g := testrepo.New(t)
	g.Write("typ", "text\n")
	g.Write("l", "one\r\ntwo\n\nthree")
	g.Commit("1")
	os.Remove(filepath.Join(g.Dir, "typ"))
	os.Symlink("l", filepath.Join(g.Dir, "typ"))
	g.Write("l", "one\ntwo\n\nthree\n")
	g.Write("empty", "")
	g.Commit("2")
	g.Git("mv", "l", "moved")
	g.Write("moved", "one\ntwo\n\nthree\nfour\n")
	g.Commit("3")
	dirs := append([]string{g.Dir}, filepath.SplitList(os.Getenv("INLOOP_REPOS"))...)
	files, commits := 0, 0
	for _, d := range dirs {
		r := open(t, d)
		es, err := r.Log("HEAD", 0, 400)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			c, err := r.Commit(e.ID)
			if err != nil {
				t.Fatal(err)
			}
			commits++
			for i := 0; i < len(c.Files); i += 16 {
				part := c.Files[i:min(i+16, len(c.Files))]
				for k, l := range r.Load(c.Base, c.ID, part) {
					f := part[k]
					if f.Binary {
						continue
					}
					if l.Err != nil {
						t.Errorf("%s %s: %v", e.Short, f.Path, l.Err)
						continue
					}
					files++
					compare(t, r, c, f, l.Text)
				}
			}
		}
	}
	t.Log(files, "files in", commits, "commits agree")
}

func compare(t *testing.T, r *Repo, c *Commit, f *doc.File, x *doc.Text) {
	var side [2]strings.Builder
	n := [2]int{}
	for _, u := range x.Units {
		for s, l := range []int32{u.O, u.N} {
			if l >= 0 {
				side[s].WriteString(x.Original(l))
				if u.Change {
					n[s]++
				}
			}
		}
	}
	if n[0] != f.Removed || n[1] != f.Added {
		t.Errorf("%s %s: +%d -%d, git says +%d -%d", c.Short, f.Path, n[1], n[0], f.Added, f.Removed)
	}
	if len(x.Units) == 0 {
		return // only a rename or a permission
	}
	for s, v := range []doc.Version{f.Old(), f.New()} {
		if v.Mode == "160000" || !v.Exists() {
			continue
		}
		want, err := r.git("cat-file", "blob", v.ID)
		if err != nil || string(want) != side[s].String() {
			t.Errorf("%s %s: side %d differs from git's file", c.Short, f.Path, s)
		}
	}
}

func TestOneFileFails(t *testing.T) {
	g := testrepo.New(t)
	for _, n := range []string{"a", "b", "c"} {
		g.Write(n, "1\n")
	}
	g.Commit("one")
	for _, n := range []string{"a", "b", "c"} {
		g.Write(n, "2\n")
	}
	r := open(t, g.Dir)
	s := changes(t, r)
	g.Write("b", "1\n") // changes back after the list was made
	l := r.Load("", "", s.Files)
	if l[0].Err != nil || l[1].Err == nil || l[2].Err != nil {
		t.Errorf("%v %v %v", l[0].Err, l[1].Err, l[2].Err)
	}
}

func TestSubmodule(t *testing.T) {
	in := testrepo.New(t)
	in.Write("s", "1\n")
	old := in.Commit("inner")
	g := testrepo.New(t)
	g.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", in.Dir, "sub")
	g.Commit("add")
	sub := &testrepo.Repo{T: t, Dir: filepath.Join(g.Dir, "sub")}
	sub.Write("s", "2\n")
	now := sub.Commit("inner two")
	r := open(t, g.Dir)
	s := changes(t, r)
	if len(s.Files) != 1 {
		t.Fatalf("%q", list(s.Files))
	}
	l := r.Load("", "", s.Files)[0]
	if l.Err != nil || !strings.Contains(l.Text.SideLines(0)[0], old) || !strings.Contains(l.Text.SideLines(1)[0], now) {
		t.Errorf("%+v", l)
	}
	if f := s.Files[0].Facts(); len(f) != 1 || !strings.HasPrefix(f[0], "Submodule") {
		t.Errorf("%q", f)
	}
}
