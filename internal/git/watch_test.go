package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/testrepo"
)

// A look differs whenever inloop would show something else, and only then.
func TestLook(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one\n")
	g.Write("b.txt", "b\n")
	g.Write(".gitignore", "*.log\n")
	g.Commit("one")
	r, err := Open(context.Background(), g.Dir)
	if err != nil {
		t.Fatal(err)
	}
	look := func() string {
		t.Helper()
		s, err := r.Look()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	index := func() string {
		b, err := os.ReadFile(filepath.Join(r.Dir, "index"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	was := look()
	step := func(what string, differs bool, do func()) {
		t.Helper()
		do()
		before := index()
		now := look()
		if index() != before {
			t.Errorf("%s: a look wrote the index", what)
		}
		if (now != was) != differs {
			t.Errorf("%s: %q, then %q", what, was, now)
		}
		if look() != now {
			t.Errorf("%s: a second look differs", what)
		}
		was = now
	}
	step("nothing", false, func() {})
	step("an ignored file", false, func() { g.Write("x.log", "x\n") })
	step("a touched file", false, func() { os.Chtimes(filepath.Join(g.Dir, "b.txt"), time.Now(), time.Now().Add(time.Hour)) })
	step("an edit", true, func() { g.Write("a.txt", "two\n") })
	step("an edit of the same size", true, func() { time.Sleep(20 * time.Millisecond); g.Write("a.txt", "six\n") })
	step("staging", true, func() { g.Git("add", "a.txt") })
	step("an edit of a staged file", true, func() { g.Write("a.txt", "ten\n") })
	step("a new file", true, func() { g.Write("new name\n.txt", "n\n") })
	step("a new file that grows", true, func() { g.Write("new name\n.txt", "n\nn\n") })
	step("a commit", true, func() { g.Commit("two") })
	step("an empty commit", true, func() { g.Commit("three") })
	step("a branch", true, func() { g.Git("checkout", "-q", "-b", "side") })
	step("another branch that moves", false, func() { g.Git("branch", "-f", "main", "HEAD~1") })
	step("a deletion", true, func() { os.Remove(filepath.Join(g.Dir, "b.txt")) })
	step("a rename", true, func() { g.Git("checkout", "-q", "b.txt"); g.Git("mv", "b.txt", "c d.txt") })
	step("an edit of a renamed file", true, func() { g.Write("c d.txt", "b\nmore\n") })
	step("a clean folder", true, func() { g.Commit("four") })
	g.Git("checkout", "-q", "main")
	was = look()
	step("a merge", true, func() { g.Git("merge", "-q", "--no-ff", "--no-commit", "side") })
	step("the end of a merge", true, func() { g.Git("merge", "--abort") })
	g.Conflict("a.txt", "1\n", "2\n", "3\n")
	was = look()
	step("an edit of a conflicted file", true, func() { g.Write("a.txt", "resolved\n") })
	if err := os.RemoveAll(g.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Look(); err == nil {
		t.Error("a folder that is gone gives no error")
	}
}

// git gives the same line after a second commit in a submodule.
func TestLookIntoSubmodules(t *testing.T) {
	lib := testrepo.New(t)
	lib.Write("a.txt", "one\n")
	lib.Commit("one")
	g := testrepo.New(t)
	g.Git("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", lib.Dir, "sub")
	g.Commit("one")
	r, err := Open(context.Background(), g.Dir)
	if err != nil {
		t.Fatal(err)
	}
	sub := testrepo.Repo{T: t, Dir: filepath.Join(g.Dir, "sub")}
	was := ""
	for _, s := range []string{"two\n", "six\n", "ten\n"} {
		sub.Write("a.txt", s)
		sub.Commit(s)
		now, err := r.Look()
		if err != nil || now == was {
			t.Errorf("%q: %v, %q", s, err, now)
		}
		was = now
	}
}
