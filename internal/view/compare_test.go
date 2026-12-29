package view

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/testrepo"
)

func versions(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Write("b.txt", "b\n")
	g.Commit("one")
	g.Git("branch", "old")
	g.Write("a.txt", numbered(60, "30=in two"))
	g.Commit("two")
	g.Write("a.txt", numbered(60, "30=in two", "50=in three"))
	g.Commit("three")
	g.Write("b.txt", "not committed\n")
	return g
}

func TestCompareScreens(t *testing.T) {
	g := versions(t)
	d := begin(t, g.Dir, 120, 30, "old", "HEAD")
	d.has("Loading", "Reading the comparison") // drawn before git has listed anything
	d.settle()
	d.has("old \u2192 HEAD", "in two", "in three", "+2 -2")
	d.hasNot("not committed", "unstaged")
	d.goTo("in three")
	row := d.cur - d.top
	d.press("1", "enter").has("Uncommitted changes on main", "not committed")
	d.press("2", "enter").has("commit ", "three")
	d.press("3").has("old \u2192 HEAD")
	if !strings.Contains(d.here(), "in three") || d.cur-d.top != row {
		t.Errorf("row %d became %d: %s", row, d.cur-d.top, d.here())
	}

	d = start(t, g.Dir, 120, 30, "HEAD~1")
	d.has("HEAD~1 \u2192 working files", "in three", "not committed")
	d.hasNot("unstaged")
	d = start(t, g.Dir, 120, 30, "HEAD~1..old")
	d.has("HEAD~1 \u2192 old", "in two")
	d = start(t, g.Dir, 120, 30, "HEAD", "HEAD")
	d.has("There are no differences")
	d.press("n", "o", "y", "v", "R", "/", "esc", "esc", "3", "r").has("There are no differences")
	d = start(t, g.Dir, 120, 30)
	d.press("3").has("There is no comparison")
}

// The keys go to the diff, and the sidebar does not cover it.
func TestCompareTakesTheKeys(t *testing.T) {
	g := versions(t)
	for _, w := range []int{70, 160} {
		d := start(t, g.Dir, w, 30, "old", "HEAD")
		d.press("home", "1", "3")
		was := d.cur
		d.press("down")
		if d.sideFocus || d.cur != was+1 || w < wide && d.sideOn {
			t.Errorf("%d columns: focus %v, line %d then %d, sidebar %v", w, d.sideFocus, was, d.cur, d.sideOn)
		}
	}
}

func TestCompareRefresh(t *testing.T) {
	g := versions(t)
	d := start(t, g.Dir, 120, 30, "old")
	d.goTo("in three")
	d.press("f", "n", "p") // full files, so that there is room to scroll
	d.goTo("in three")
	row := d.cur - d.top
	g.Write("a.txt", "new first line\n"+numbered(60, "30=in two", "50=in three"))
	d.press("r").has("Refreshed", "in three")
	if !strings.Contains(d.here(), "in three") || d.cur-d.top != row {
		t.Errorf("row %d became %d: %s", row, d.cur-d.top, d.here())
	}

	// Refreshed while something else is open.
	d.press("1", "enter")
	g.Write("a.txt", "newer\nnew first line\n"+numbered(60, "30=in two", "50=in three"))
	d.press("r", "3").has("Refreshed")
	if !strings.Contains(d.here(), "in three") {
		t.Errorf("another line: %s", d.here())
	}
	d.press("home").has("newer")
	d.press("f")

	// The branch moves, and then goes away.
	g.Git("branch", "-f", "old", "HEAD")
	d.press("r").has("old \u2192 working files", "newer")
	d.hasNot("in two in two")
	if f := d.doc.files[0]; f.Added != 2 || f.Removed != 0 {
		t.Errorf("+%d -%d after the branch moved", f.Added, f.Removed)
	}
	g.Git("branch", "-D", "old")
	d.press("r").has("not refreshed: git cannot find the revision old", "newer")
	d.press("1", "enter", "r", "3").has("not refreshed", "newer")
	g.Git("branch", "old", "HEAD~2")
	d.press("r").has("Refreshed")
	if d.doc.files[0].Removed != 2 {
		t.Error("not refreshed after the branch came back")
	}
}

// What the user opened last stays, whatever arrives later.
func TestCompareOrder(t *testing.T) {
	g := versions(t)
	for range 5 {
		d := begin(t, g.Dir, 120, 30, "old", "HEAD")
		d.openCommit("HEAD") // before the comparison arrives
		d.settle()
		d.has("commit ", "three")
		d.hasNot("old \u2192 HEAD")
		d.openCommit("HEAD~1")
		d.press("3").has("old \u2192 HEAD") // before the commit arrives
		d.goTo("in three")

		d.Key("r")
		d.openCommit("HEAD") // during the refresh
		d.settle()
		d.has("commit ")
		d.press("3").has("old \u2192 HEAD")
		if !strings.Contains(d.here(), "in three") {
			t.Fatalf("another line: %s", d.here())
		}

		d = begin(t, g.Dir, 120, 30, "old", "HEAD")
		d.openCommit("HEAD")
		d.Key("3") // while both are on their way
		d.settle()
		d.has("old \u2192 HEAD", "in two")
	}
}

func TestCompareLeftWhileLoading(t *testing.T) {
	g := testrepo.New(t)
	for i := range 90 {
		g.Write(fmt.Sprintf("f%02d.md", i), "# one\n")
	}
	g.Commit("one")
	for i := range 90 {
		g.Write(fmt.Sprintf("f%02d.md", i), "# two\n")
	}
	g.Commit("two")
	loaded := func(d *driver) {
		t.Helper()
		d.press("3") // settle fails if something is asked for and never comes
		for _, f := range d.doc.files {
			if !f.hasText() {
				t.Fatalf("%s was not loaded", f.Path)
			}
		}
	}
	d := begin(t, g.Dir, 120, 30, "HEAD~1..")
	for d.cmpDoc == nil {
		d.Run()
	}
	if !d.cmpDoc.files[0].queued {
		t.Fatal("nothing is being loaded")
	}
	d.showChanges() // at once
	loaded(d)

	f := d.doc.files[0]
	f.md.parsed = parsed{} // so that its page is read again
	d.change([]int{0}, func() {})
	if !f.md.parsed.reading[1] {
		t.Fatal("no page is being read")
	}
	d.showChanges()
	d.settle()
	loaded(d)
	if !f.md.paged || !f.ready(false) {
		t.Errorf("the page did not come: %s", d.screen())
	}
}

func TestCompareLeftDuringRefresh(t *testing.T) {
	g := versions(t)
	d := start(t, g.Dir, 120, 30, "HEAD")
	g.Write("b.txt", "written later\n")
	d.Key("r")
	d.showChanges()
	d.settle()
	if !d.outdated {
		t.Error("not marked as out of date")
	}
	d.press("3").has("written later")
	if d.outdated {
		t.Error("still marked as out of date")
	}

	// Later: the new version has been listed, and its text is loading.
	g.Write("b.txt", "written last\n")
	d.Key("r")
	for n := 0; n == 0; {
		d.mu.Lock()
		n = len(d.jobs)
		d.mu.Unlock()
	}
	d.Run()
	if !d.refreshing {
		t.Fatal("the refresh was over too soon")
	}
	d.showChanges()
	d.settle()
	if !d.outdated {
		t.Error("not marked as out of date in the second step")
	}
	d.press("3").has("written last")
}

func TestCompareTitleSideAndError(t *testing.T) {
	g := versions(t)
	d := start(t, g.Dir, 170, 30, "old", "HEAD", "--", "a.txt", "nothing*")
	d.has("old \u2192 HEAD  only a.txt nothing*", "in three")
	d.press("n", "x", "1", "enter")
	if d.side != 1 {
		t.Error("another document starts on the old side")
	}
	d.press("3")
	if d.side != 0 {
		t.Error("the side was not kept")
	}

	sub := filepath.Join(g.Dir, "sub")
	g.Write("sub/x", "1\n")
	r, err := git.Open(context.Background(), sub)
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.Resolve(git.Question{Dir: sub, Revisions: []string{"HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(sub) // so that git cannot start there
	d = start(t, g.Dir, 120, 30)
	d.cmp = c
	d.startCompare()
	d.settle()
	d.has("git diff: chdir")
	d.hasNot("no differences")
}

func TestCounterparts(t *testing.T) {
	f := func(p string, g doc.Group) *file { return newFile(&doc.File{Path: p, Group: g}) }
	old := []*file{f("a", doc.Unstaged), f("b", doc.Unstaged), f("gone", doc.Staged), f("c", doc.Staged)}
	next := []*file{f("a", doc.Staged), f("b", doc.Staged), f("c", doc.Staged), f("a", doc.Unstaged), f("b", doc.Untracked)}
	if to := counterparts(old, next); to[0] != 3 || to[1] != 1 || to[2] != -1 || to[3] != 2 {
		t.Errorf("%v", to)
	}
}

func TestCompareOpensAndResolves(t *testing.T) {
	g := versions(t)
	d := start(t, g.Dir, 120, 30, "old", "HEAD~1")
	d.goTo("in two")
	d.press("o").has("This file has changed since this commit")
	d.press("esc")
	d = start(t, g.Dir, 120, 30, "old")
	d.goTo("in three")
	d.press("o")
	if d.Edit == nil || d.Edit.Line != 50 {
		t.Errorf("%+v", d.Edit)
	}
	g.Write("a.txt", numbered(60)) // changes back, but the list still has it
	d = begin(t, g.Dir, 120, 30, "HEAD")
	for d.cmpDoc == nil {
		d.Run()
	}
	d.settle()
	os.Remove(filepath.Join(g.Dir, "b.txt"))
	d.press("r").has("deleted")

	g = conflict(t)
	d = start(t, g.Dir, 120, 40, "HEAD")
	d.has("HEAD \u2192 working files", "<<<<<<<")
	d.goTo("a.go")
	d.press("R").has("Resolving a.go")
	d.press("3").has("This key works in the diff view")
	d.press("q").has("HEAD \u2192 working files")
	d = start(t, g.Dir, 120, 40, "HEAD~1", "HEAD")
	d.goTo("a.go")
	d.press("R").has("This file has no conflict")
}

func TestCompareTab(t *testing.T) {
	g := versions(t)
	d := start(t, g.Dir, 170, 30, "old", "HEAD")
	d.has("1 Changes", "2 History", "3 Compare", "M a.txt")
	d.hasNot("b.txt") // only uncommitted
	d.press("1").has("M b.txt", "Unstaged  1 file", "old \u2192 HEAD")
	d.press("3").has("M a.txt")
	d.hasNot("Unstaged")
	d.Resize(100, 30)
	d.settle()
	d.hasNot("3 Compare")
	d.press("b").has("3 Compare", "M a.txt")
	d.press("1").has("M b.txt")
	d.Mouse(30, 1, "left") // shows the list, as for the other tabs
	d.Mouse(30, 1, "release")
	d.settle()
	d.has("3 Compare", "M a.txt")
	d.press("b")
	d.Resize(170, 30)
	d.press("{", "{", "{", "{").has("1 Cha", "2 His", "3 Com") // the narrowest sidebar
	d.Mouse(17, 1, "left")
	d.Mouse(17, 1, "release")
	d.settle()
	if d.tab != tabCompare || d.sideFocus {
		t.Error("a click on the tab did not open it")
	}
	d = start(t, g.Dir, 170, 30)
	d.hasNot("Compare")

	g = testrepo.New(t)
	for i := range 50 {
		g.Write(fmt.Sprintf("d/f%02d", i), "1\n")
	}
	g.Commit("one")
	os.Remove(filepath.Join(g.Dir, "d/f00"))
	for i := 1; i < 50; i++ {
		g.Write(fmt.Sprintf("d/f%02d", i), "2\n")
	}
	g.Commit("two")
	d = start(t, g.Dir, 170, 30, "HEAD~1..")
	d.has("D f00 d", "M f01 d")
	d.press("end").has("M f49 d") // the highlight follows the reader
	if d.sel[tabCompare] != 49 {
		t.Errorf("highlight on %d", d.sel[tabCompare])
	}
	d.press("tab", "home", "down", "down", "enter")
	if f, _, _ := d.row(d.cur); f.Path != "d/f02" || d.sideFocus {
		t.Errorf("opened %s", f.Path)
	}
	d.press("2", "enter", "3")
	if f, _, _ := d.row(d.cur); f.Path != "d/f02" {
		t.Errorf("returned to %s", f.Path)
	}
	d.press("1", "2", "enter") // a commit is open, and the list is used directly
	d.tab, d.sideFocus = tabCompare, true
	d.press("home", "enter").has("HEAD~1 \u2192 HEAD")
	if f, _, _ := d.row(d.cur); f.Path != "d/f00" {
		t.Errorf("opened %s", f.Path)
	}

	g = conflict(t)
	d = start(t, g.Dir, 170, 40, "HEAD")
	d.press("tab", "home", "R").has("Resolving a.go")
}
