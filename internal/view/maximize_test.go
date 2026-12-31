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
