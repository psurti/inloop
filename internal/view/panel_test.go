package view

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/testrepo"
)

// told has a line whose commit has a message with this body.
func told(t *testing.T, body string) *testrepo.Repo {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Commit("first\n\n" + body)
	g.Write("a.txt", numbered(60, "30=thirty"))
	return g
}

func (d *driver) shut(when string) {
	d.t.Helper()
	if d.panel != nil {
		d.t.Fatalf("the panel is open %s:\n%s", when, d.screen())
	}
}

func (d *driver) opened() {
	d.t.Helper()
	if d.panel == nil || !d.panel.ready {
		d.t.Fatalf("the panel is not open:\n%s", d.screen())
	}
}

func TestPanel(t *testing.T) {
	g := told(t, "The reason is long.\n\nAnd it has a second paragraph.")
	for _, size := range [][2]int{{80, 30}, {120, 30}, {170, 50}} {
		d := whole(t, g.Dir, size[0], size[1])
		for _, l := range []string{"line 3", "line 27", "line 60"} {
			d.goTo(l)
			d.settle()
			here, top := d.here(), d.top
			d.press("B").opened()
			d.has("Test Person · ", "The reason is long.", "And it has a second paragraph.")
			d.hasNot("Cut here")
			if d.here() != here || d.top != top {
				t.Errorf("%v: the line %q became %q", size, here, d.here())
			}
			d.press("B").shut("after B")
		}
	}
}

func TestPanelIsNeverTooLarge(t *testing.T) {
	g := told(t, strings.Repeat("A line of the message.\n", 80))
	for _, w := range []int{40, 80, 170} {
		for h := 10; h <= 40; h += 3 {
			d := whole(t, g.Dir, w, h)
			for _, l := range []string{"line 2", "line 28", "line 60"} {
				d.goTo(l)
				d.settle()
				here := d.here()
				d.press("B").opened()
				d.has("Cut here")
				if d.here() != here {
					t.Errorf("%dx%d: the line %q became %q", w, h, here, d.here())
				}
				if d.press("ctrl+g"); d.panel != nil {
					t.Fatal("Ctrl+G does not close it")
				}
			}
		}
	}
}

func TestPanelCloses(t *testing.T) {
	d := whole(t, told(t, "Why.").Dir, 170, 40)
	open := func() {
		t.Helper()
		d.goTo("line 27")
		d.press("B").opened()
	}
	for _, k := range []string{"q", "esc", "ctrl+g", "B"} {
		open()
		at := d.cur
		if d.press(k).shut("after " + k); d.Quit || d.cur != at || d.esc {
			t.Errorf("%s did something else too", k)
		}
	}
	open()
	at := d.cur
	if d.press("down").shut("after Down"); d.cur != at+1 {
		t.Error("Down does not move")
	}
	open()
	d.press("?").shut("below the help")
	d.has("who last changed the line")
	d.press("?")
	open()
	d.Mouse(100, 5, "left")
	if d.shut("after a click"); d.cur != at {
		t.Error("the click did something else too")
	}
	open()
	d.Mouse(100, 5, "down")
	d.shut("after the wheel")
	open()
	d.Resize(120, 40)
	d.shut("after a resize")
	d.settle()
	open()
	d.Key("r")
	d.settle()
	d.shut("after a refresh")
}

func TestPanelWaits(t *testing.T) {
	g := told(t, "Why.")
	bin, real := t.TempDir(), g.Git("--exec-path")+"/git"
	hang := filepath.Join(bin, "hang")
	os.WriteFile(hang, nil, 0o644)
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \"$*\" in *--no-textconv*--contents*) while [ -e '"+hang+"' ]; do sleep 0.01; done ;; esac\nexec '"+real+"' \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	d := begin(t, g.Dir, 120, 40)
	for d.Run(); d.none() || !d.doc.files[0].hasText(); d.Run() {
	}
	d.goTo("line 28")
	at := d.cur
	d.Key("B")
	d.has("Asking git")
	d.Key("enter")
	d.has("Asking git")
	if d.Key("ctrl+g"); d.panel != nil || d.cur != at {
		t.Error("Ctrl+G does not end the wait")
	}
	d.Key("B")
	os.Remove(hang)
	d.settle()
	d.opened()
	d.has("Why.")
}

func TestPanelSaysWhyNot(t *testing.T) {
	g := told(t, "Why.")
	g.Write("new.bin", "\x00\x01")
	why := func(d *driver, want string) {
		t.Helper()
		d.press("B").shut("without a commit")
		if !strings.Contains(d.msg, want) {
			t.Errorf("%q, not %q", d.msg, want)
		}
	}
	d := start(t, g.Dir, 170, 40)
	d.goTo("a.txt unstaged")
	why(d, "Move to a line of text first")
	d.goTo("thirty")
	why(d, "Not committed yet. Press x for the old text")
	d.press("x", "B").opened()
	d.press("q", "x")
	d.press("]")
	why(d, "binary")
	d.press("tab")
	why(d, "Press Tab for the code first")
	d.press("tab", "s")
	d.goTo("thirty")
	why(d, "Not committed yet. The old text is above")

	g.Git("config", "blame.ignoreRevsFile", "missing-list")
	d = start(t, g.Dir, 170, 40)
	d.goTo("line 28")
	why(d, "missing-list")
	g.Git("config", "--unset", "blame.ignoreRevsFile")

	g.Write("a.txt", numbered(60, "30=thirty")+"added\n")
	id := g.Commit("second")
	to := filepath.Join(t.TempDir(), "clone")
	g.Git("clone", "-q", "--depth=1", "file://"+g.Dir, to)
	os.WriteFile(filepath.Join(to, "a.txt"), []byte(numbered(60, "30=dreissig")), 0o644)
	d = start(t, to, 170, 40)
	d.goTo("line 28")
	why(d, "The history of this clone stops")

	d = start(t, g.Dir, 170, 40)
	d.openCommit(id)
	d.settle()
	d.goTo("thirty")
	why(d, "The commit that is open wrote this line")
	d.goTo("line 60")
	d.press("x", "down")
	why(d, "There is no old text on this line")

	c := testrepo.New(t)
	c.Conflict("z.txt", numbered(30), numbered(30, "15=ours"), numbered(30, "15=theirs"))
	for _, words := range [][]string{nil, {"HEAD~1"}} {
		d = start(t, c.Dir, 170, 60, words...)
		d.goTo("line 13")
		why(d, "conflicted")
	}

	p := testrepo.New(t)
	p.Write("read.md", "# One\n\nText\n")
	p.Commit("one")
	p.Write("read.md", "# One\n\nOther\n")
	d = start(t, p.Dir, 170, 40)
	d.goTo("Other")
	why(d, "Press v for the diff first")
}

// Neither the bottom line nor the panel may download anything.
func TestPanelDownloadsNothing(t *testing.T) {
	g := told(t, "Why.")
	g.Commit("second")
	g.Write("a.txt", numbered(60, "30=thirty", "40=forty"))
	g.Commit("third")
	g.Git("config", "uploadpack.allowFilter", "true")
	to := filepath.Join(t.TempDir(), "clone")
	g.Git("clone", "-q", "--filter=blob:none", "file://"+g.Dir, to)
	d := start(t, to, 170, 40)
	d.goTo("line 38")
	before := g.Git("-C", to, "count-objects", "-v")
	d.settle()
	if d.press("B").shut("without an answer"); !strings.Contains(d.msg, "may lack older versions") {
		t.Error(d.msg)
	}
	if after := g.Git("-C", to, "count-objects", "-v"); after != before {
		t.Errorf("objects were %s, now %s", before, after)
	}
}

func TestPanelOpensTheCommit(t *testing.T) {
	for _, w := range []int{80, 120, 170} {
		g := testrepo.New(t)
		for _, n := range []string{"a", "b", "c"} {
			g.Write(n+".txt", "start\n")
		}
		g.Write("old.txt", numbered(200))
		g.Commit("first")
		for _, n := range []string{"a", "b", "c"} {
			g.Write(n+".txt", numbered(40))
		}
		g.Write("old.txt", numbered(200, "150=  line 150"))
		g.Commit("indent")
		g.Git("mv", "old.txt", "new.txt")
		g.Commit("rename")
		g.Write("new.txt", "one more\n"+numbered(200, "150=  line 150", "152=loose"))
		d := start(t, g.Dir, w, 30)
		d.goTo("  line 150")
		here := d.here()
		d.press("B").opened()
		d.press("enter").shut("after Enter")
		d.has("indent", "old.txt")
		if h := d.here(); !strings.Contains(h, "+   line 150") || d.doc.commit == nil {
			t.Fatalf("%d columns: at %q", w, h)
		}

		// The old line leads past the commit that only indented it.
		if w >= 100 {
			d.press("x")
		} else {
			d.press("up")
		}
		d.press("B").opened()
		d.has("first")
		d.press("enter")
		if h := d.here(); !strings.Contains(h, "+ line 150") || d.doc.commit.Message != "first" {
			t.Fatalf("%d columns: at %q", w, h)
		}
		d.press("backspace")
		if h := d.here(); !strings.Contains(h, "line 150") || d.doc.commit == nil || d.doc.commit.Message != "indent" {
			t.Errorf("%d columns: back at %q", w, h)
		}
		d.press("backspace")
		if d.here() != here || d.doc != d.changes {
			t.Errorf("%d columns: back at %q, not %q", w, d.here(), here)
		}
		d.code("/")
		if h := d.here(); !strings.Contains(h, "line 150") || d.doc.commit == nil {
			t.Errorf("%d columns: forward at %q", w, h)
		}
	}
}

func TestPanelOpensLargeFiles(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat(strings.Repeat("x", 100)+"\n", 60000)
	g.Write("big.txt", long+"the end\n")
	g.Commit("first")
	g.Write("big.txt", long+"the end\nmore\n")
	d := start(t, g.Dir, 120, 30)
	d.press("enter")
	d.goTo("the end")
	d.press("B").opened()
	d.press("enter")
	if h := d.here(); d.doc.commit == nil || !strings.Contains(h, "+ the end") {
		t.Errorf("at %q, %q", h, d.msg)
	}
}

func TestPanelStopsAndReplaces(t *testing.T) {
	g := told(t, "Why.")
	first := g.Git("rev-parse", "HEAD")
	g.Commit("second")
	second := g.Git("rev-parse", "HEAD")
	g.Write("a.txt", numbered(60, "30=loose"))
	d := start(t, g.Dir, 120, 30)
	open := func() {
		t.Helper()
		d.goTo("line 28")
		d.press("B").opened()
	}
	open()
	d.Key("enter")
	d.has("Opening the commit")
	d.press("ctrl+g").has("Stopped")
	if d.doc != d.changes || len(d.back) != 0 {
		t.Error("the commit opened after Ctrl+G")
	}

	// A commit from History must not replace it.
	open()
	d.openCommit(second)
	d.Key("enter")
	d.settle()
	if d.doc.commit == nil || d.doc.commit.ID != first {
		t.Errorf("open is %q", d.doc.title)
	}
	d.press("backspace")

	// The way back leads to the line of the panel, also if the reader moves on.
	open()
	here := d.here()
	d.Key("enter")
	d.Key("down")
	d.settle()
	if d.press("backspace"); d.here() != here {
		t.Errorf("back at %q, not %q", d.here(), here)
	}

	// The rest of a search must not become commands.
	open()
	d.Key("enter")
	d.Key("/")
	d.settle()
	if d.doc != d.changes {
		t.Error("the commit replaced a search")
	}
	if d.press("esc"); d.doc.commit == nil {
		t.Error("the commit did not open after the search")
	}
}

func TestPanelHandsOnTheFork(t *testing.T) {
	h, one := coded(t)
	one["isCrossRepository"] = true
	h.List(one)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("enter")
	d.goTo("func Start")
	d.press("B").opened()
	d.press("enter").has("work on first")
	d.put("func Start", "Load").code("d")
	d.has("comes from a fork. gopls may run code from it")
	d.press("esc", "x", "B").opened() // further back, to a commit of the target branch
	d.press("enter")
	d.put("func Old", "Load").code("d")
	d.has("comes from a fork")
	d.press("esc", "backspace", "backspace")

	d.put("func Start", "Load").code("d").press("enter").has("Unchanged file")
	d.press("backspace")
	d.goTo("func Start")
	d.press("B").opened()
	d.press("enter").has("work on first")
	d.put("func Start", "Load").code("d")
	d.hasNot("comes from a fork")
}

// The question is asked once for a pull request and the commits opened from
// it, wherever the answer was given.
func TestPanelSharesTheAnswer(t *testing.T) {
	for _, there := range []bool{false, true} {
		h, one := coded(t)
		one["isCrossRepository"] = true
		h.List(one)
		d := review(t, h.Mine.Dir, 170, 30)
		d.press("enter")
		older := func() { // a commit of the target branch, and so another folder
			t.Helper()
			d.goTo("func Start")
			d.press("x", "B").opened()
			d.press("enter")
			if d.doc.commit == nil {
				t.Fatal("no commit is open")
			}
		}
		if there {
			older()
			d.put("func Old", "Load").code("d")
			d.has("comes from a fork")
			d.press("enter").has("func Load")
			for d.doc != d.cmpDoc {
				d.press("backspace")
			}
			d.press("x")
			d.put("func Start", "Load").code("d")
		} else {
			d.put("func Start", "Load").code("d")
			d.has("comes from a fork")
			d.press("enter").has("Unchanged file")
			d.press("backspace")
			older()
			d.put("func Old", "Load").code("d")
		}
		d.hasNot("comes from a fork")
		d.has("func Load")
	}
}

func TestPanelDuringRefresh(t *testing.T) {
	g := told(t, "Why.")
	g.Write("new.txt", "brand new\n")
	d := start(t, g.Dir, 170, 40)
	d.press("]")
	d.Key("r")
	d.Key("down")
	d.Key("B")
	if d.shut("during a refresh"); !strings.Contains(d.msg, "Not committed yet") {
		t.Errorf("it says %q", d.msg)
	}
	d.settle()
}

func TestPanelCommitWithoutTheFile(t *testing.T) {
	g := told(t, "Why.")
	d := start(t, g.Dir, 170, 40)
	d.goTo("line 28")
	d.press("B").opened()
	d.panel.at.Path = "gone.txt"
	d.press("enter").has("This commit does not list gone.txt")
	if d.doc.commit == nil || d.cur != 0 {
		t.Error("the commit is not open at its start")
	}
}
