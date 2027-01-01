package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/testrepo"
)

func maxRepo(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	for _, n := range []string{"a", "b", "c"} {
		g.Write(n+".txt", "old "+n+"\n")
	}
	g.Commit("one")
	for _, n := range []string{"a", "b", "c"} {
		var s strings.Builder
		for i := range 30 {
			fmt.Fprintf(&s, "%s line %d\n", n, i)
		}
		g.Write(n+".txt", s.String())
	}
	g.Level()
	return g
}

func TestMaximize(t *testing.T) {
	g := maxRepo(t)
	for _, w := range []int{80, 120, 170} {
		d := start(t, g.Dir, w, 24)
		d.goTo("b line 3")
		d.scroll(-2) // so that a.txt is on the screen too
		d.settle()
		was, side := d.screen(), d.sideOn
		if !strings.Contains(was, "a line 29") {
			t.Fatalf("%d columns: a.txt is not on the screen:\n%s", w, was)
		}
		d.press("z").has("Maximized", "b.txt", "b line 3")
		if s := d.screen(); d.sideOn || strings.Contains(s, "a line") || strings.Contains(s, "c line") {
			t.Errorf("%d columns: other things are shown:\n%s", w, s)
		}
		if d.press("z"); d.screen() != was || d.sideOn != side {
			t.Errorf("%d columns: before\n%s\nafter\n%s", w, was, d.screen())
		}

		// No key that moves by lines leaves the file, and those for files do.
		d.press("z")
		for _, k := range []string{"end", "down", "ctrl+v", "home", "up", "pgup"} {
			d.press(k)
			if f, _, _ := d.row(d.cur); f.Path != "b.txt" {
				t.Errorf("%s leads to %s", k, f.Path)
			}
		}
		d.scroll(1000)
		if s := d.screen(); !strings.Contains(s, "b line 29") || strings.Contains(s, "c line") {
			t.Errorf("scrolled to\n%s", s)
		}
		d.press("]").has("Maximized", "c.txt", "c line 0")
		d.press("[", "[").has("Maximized", "a.txt", "a line 0")
		d.press("n", "n").has("b.txt", "b line 0")
		if s := d.screen(); strings.Contains(s, "a line") {
			t.Errorf("the file before is still shown:\n%s", s)
		}
		d.press("/", "c", "space", "l", "i", "n", "e", "space", "7", "enter").has("Maximized", "c line 7")
		d.press("z")
		if h := d.here(); !strings.Contains(h, "c line 7") {
			t.Errorf("restored at %q", h)
		}
	}
}

func TestMaximizeAndSidebar(t *testing.T) {
	d := start(t, maxRepo(t).Dir, 170, 24)
	d.press("z")
	d.Resize(120, 24)
	d.Resize(170, 24)
	if !d.maxed || d.sideOn {
		t.Error("resizing brings the sidebar back")
	}
	if d.press("b"); d.maxed || !d.sideOn {
		t.Error("b does not restore the view")
	}
	d.press("b", "z", "z")
	if d.sideOn {
		t.Error("restoring shows a sidebar that the user hid")
	}
	d.press("2", "z")
	if d.sideFocus || !d.maxed {
		t.Error("the sidebar keeps the keys")
	}
}

func TestMaximizeLimitsSelection(t *testing.T) {
	d := start(t, maxRepo(t).Dir, 120, 24)
	d.goTo("a line 28")
	d.press("m")
	d.goTo("b line 1")
	d.press("z", "y")
	if d.clip != "b line 0\nb line 1\n" {
		t.Errorf("copied %q", d.clip)
	}
}

func TestMaximizeAndRefresh(t *testing.T) {
	g := maxRepo(t)
	d := start(t, g.Dir, 170, 24)
	d.goTo("b line 3")
	d.press("z", "r").has("Maximized", "b line 3")
	d.hasNot("a line", "c line")
	g.Write("b.txt", "old b\n") // it has no changes any more
	d.press("r").has("Maximized", "c line 0")
	d.hasNot("a line")
	g.Commit("two")
	d.press("r").has("No uncommitted changes")
	d.hasNot("Maximized")
	if d.maxed || !d.sideOn {
		t.Error("an empty view stays maximized")
	}
	g.Write("a.txt", "x\n")
	g.Write("b.txt", "y\n")
	d.press("r").has("a.txt", "b.txt")
}

func TestMaximizeEndsWithAnotherCommit(t *testing.T) {
	g := maxRepo(t)
	d := start(t, g.Dir, 170, 24)
	d.press("z")
	d.openCommit(g.Git("rev-parse", "HEAD"))
	d.settle()
	d.has("commit ", "a.txt", "b.txt")
	if d.maxed || !d.sideOn {
		t.Error("another commit is maximized")
	}
}

func TestMaximizeInTallWindow(t *testing.T) {
	d := start(t, maxRepo(t).Dir, 120, 80)
	d.goTo("b line 3")
	d.press("f", "z")
	cur := d.cur
	d.Mouse(20, 50, "left") // below the file, where the next one is hidden
	if d.cur != cur {
		t.Errorf("a click below the file leads from line %d to %d", cur, d.cur)
	}
	d.Frame()
	_, _, fi := d.row(d.cur)
	n := 0
	for _, on := range d.barMarks {
		if on {
			n++
		}
	}
	if want := len(d.lay[fi].marks); n != want {
		t.Errorf("the scrollbar has %d marks, not the %d of this file", n, want)
	}
}

func TestMaximizeAndNames(t *testing.T) {
	h, _ := coded(t)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("enter")
	d.goTo("func Start")
	d.press("z").has("Maximized")
	d.put("func Start", "Load").code("r")
	d.has("2 references to Load", "main.go", "far.go use/") // a list shows all its files
	d.hasNot("Maximized")
	d.press("z").has("A list cannot be maximized")
	d.press("n", "enter").has("Maximized", "Unchanged file", "far.go use/")
	d.code(",").has("2 references to Load")
	d.code(",").has("Maximized", "main.go")
	if d.doc != d.cmpDoc || !d.maxed || d.sideOn {
		t.Error("going back does not lead to the maximized file")
	}
	d.press("z")
	if d.maxed || !d.sideOn {
		t.Error("z does not restore the view")
	}
}

// A file with text on one side only takes the full width.
func TestMaximizeHidesEmptySide(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat("word ", 20) + "tail" // wraps on half the width, but not on all of it
	g.Write("both.txt", "old\n")
	g.Write("gone.txt", "gone first\n"+long+"\ngone last\n")
	g.Commit("one")
	g.Write("both.txt", "new\n")
	g.Git("rm", "-q", "gone.txt")
	g.Write("made.txt", "made first\n"+long+"\nmade last\n")
	g.Level()
	for _, c := range []struct {
		name, sign string
		side       int
	}{{"gone", "-", 0}, {"made", "+", 1}} {
		for _, side := range []int{0, 1} { // the cursor can also be on the empty side
			d := start(t, g.Dir, 120, 24)
			d.goTo(c.name + " first")
			d.side = side
			diff := func() string { // without the last row, where the line's commit appears later
				s := strings.TrimRight(d.screen(), "\n")
				return s[:strings.LastIndexByte(s, '\n')]
			}
			was := diff()
			if strings.Contains(was, long) {
				t.Fatalf("%s: the long line already fits:\n%s", c.name, was)
			}
			d.press("z").has("Maximized", "1 "+c.sign+" "+c.name+" first", "2 "+c.sign+" "+long)
			if s := d.screen(); strings.Contains(s, "\u2502") {
				t.Errorf("%s: two sides are shown:\n%s", c.name, s)
			}
			if _, r, fi := d.row(d.cur); d.sideOf(fi, r) != c.side {
				t.Errorf("%s: the cursor is on side %d", c.name, d.sideOf(fi, r))
			}
			if f := d.Frame(); f.CurX != gutter {
				t.Errorf("%s: the cursor is in column %d", c.name, f.CurX)
			}
			d.press("down", "ctrl+e")
			if f := d.Frame(); f.CurX != gutter+len(long)-1 {
				t.Errorf("%s: the end of the line is in column %d", c.name, f.CurX)
			}
			if d.press("y"); d.clip != long {
				t.Errorf("%s: copied %q", c.name, d.clip)
			}
			d.press("x").has("There is no other version")
			d.press("up", "ctrl+a")
			if d.press("z"); diff() != was {
				t.Errorf("%s: before\n%s\nafter\n%s", c.name, was, diff())
			}
			if d.side != c.side {
				t.Errorf("%s: the cursor is on side %d, without text", c.name, d.side)
			}
		}
	}

	// Files with two sides keep both, also when they follow another one.
	d := start(t, g.Dir, 120, 24)
	d.goTo("made first")
	d.press("z")
	for range 3 {
		f, _, _ := d.row(d.cur)
		if two := strings.Contains(d.screen(), "\u2502"); two != (f.Path == "both.txt") {
			t.Errorf("%s: two sides: %v", f.Path, two)
		}
		d.press("[")
	}
}

// oneSided has a new and a deleted file of three short lines.
func oneSided(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	g.Write("gone.txt", "gone first\ngone middle\ngone last\n")
	g.Commit("one")
	g.Git("rm", "-q", "gone.txt")
	g.Write("made.txt", "made first\nmade middle\nmade last\n")
	g.Level()
	return g
}

// The cursor stays on the text when the full width ends, also if it was on the
// empty side before.
func TestMaximizeEndsOnText(t *testing.T) {
	g := oneSided(t)
	for side, name := range []string{"gone", "made"} {
		on := func(d *driver, how, line string) {
			t.Helper()
			if f := d.Frame(); f.CurX < 0 || d.side != side {
				t.Errorf("%s, %s: the cursor is in column %d on side %d", name, how, f.CurX, d.side)
			}
			if d.press("y"); d.clip != line {
				t.Errorf("%s, %s: copied %q", name, how, d.clip)
			}
		}
		begin := func() *driver {
			d := start(t, g.Dir, 170, 24) // room for the sidebar that b shows
			d.goTo(name + " first")
			d.side = 1 - side
			d.press("z")
			return d
		}
		for _, k := range []string{"z", "b"} {
			d := begin()
			d.press("down", k)
			on(d, "down and "+k, name+" middle")
		}
		d := begin()
		d.press("right", "z")
		on(d, "right and z", name+" first")

		// Without a move, and after a search that ends where it began.
		d = begin()
		d.press("z")
		on(d, "z", name+" first")
		d = begin()
		d.press("/", "f", "i", "r", "s", "t", "enter", "z")
		on(d, "search and z", name+" first")

		// The layout can change before the full width ends.
		d = start(t, g.Dir, 120, 24)
		d.press("s")
		d.goTo(name + " middle")
		d.side = 1 - side
		d.press("z", "s", "z")
		on(d, "unified, z, s and z", name+" middle")
		d = start(t, g.Dir, 90, 24)
		d.goTo(name + " middle")
		d.side = 1 - side
		d.press("z")
		d.Resize(120, 24)
		d.press("z")
		on(d, "z, a wider window and z", name+" middle")

		// A place that is saved here leads to the text too.
		d = begin()
		d.press("down")
		d.visit()
		d.press("z", "up")
		d.side = 1 - side
		d.retrace(&d.back, &d.ahead, "")
		on(d, "going back", name+" middle")
	}
}

// A refresh can give a file a second side while it is maximized.
func TestMaximizeAndSecondSide(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "")
	g.Commit("one")
	g.Write("a.txt", "first\nmiddle\nlast\n")
	g.Level()
	d := start(t, g.Dir, 120, 24)
	d.goTo("middle")
	d.side = 0
	d.press("z")
	d.hasNot("\u2502")
	g.Commit("two")
	g.Write("a.txt", "first\nmiddle\nlast\nmore\n")
	d.press("r").has("Maximized", "\u2502", "more")
	if f := d.Frame(); f.CurX < 0 || d.side != 1 {
		t.Errorf("the cursor is in column %d on side %d", f.CurX, d.side)
	}
}

// In unified, a refresh on a removed line does not change the side that is used
// later in side by side.
func TestRefreshInUnifiedKeepsSide(t *testing.T) {
	d := start(t, oneSided(t).Dir, 120, 24)
	d.press("s")
	d.goTo("gone last")
	d.press("r") // press waits after its last key, and so until the refresh is over
	d.press("home", "s")
	if d.side != 1 {
		t.Errorf("the side is %d", d.side)
	}
	d.goTo("made first")
	if f := d.Frame(); f.CurX < 0 {
		t.Error("the cursor is on the empty side")
	}
}

// In a file with two sides, the cursor can stay beside a line that its side
// does not have.
func TestMaximizeKeepsSideOfTwo(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "same\n")
	g.Commit("one")
	g.Write("a.txt", "same\nextra\n")
	g.Level()
	d := start(t, g.Dir, 120, 24)
	d.goTo("extra")
	d.side = 0
	d.press("z", "z")
	if d.side != 0 {
		t.Error("the cursor moved to the new side")
	}
}
