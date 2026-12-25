package view

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zm/internal/testrepo"
)

// char gives the character in the cell of the terminal's cursor, or "" if it
// is hidden.
func (d *driver) char() string {
	f := d.Frame()
	if f.CurX < 0 {
		return ""
	}
	for _, o := range f.Over { // drawn over the cells
		if o.X == f.CurX && o.Y == f.CurY {
			return o.S
		}
	}
	return f.C[f.CurY*f.W+f.CurX].S
}

func (d *driver) sees(want string) {
	d.t.Helper()
	if got := d.char(); got != want {
		d.t.Fatalf("the cursor is on %q, want %q:\n%s", got, want, d.screen())
	}
}

// rest is the line from the cursor on.
func (d *driver) rest() string {
	u, ok := d.under()
	if !ok {
		return "none"
	}
	off, _ := u.at(d.col)
	return u.t.Line(u.l)[off:]
}

func (d *driver) reads(want string) {
	d.t.Helper()
	if got := d.rest(); got != want {
		d.t.Fatalf("the cursor is before %q, want %q", got, want)
	}
}

func TestCursorAlongALine(t *testing.T) {
	g := testrepo.New(t)
	line := "\tab(\u65e5\u672c, \u2764\ufe0f e\u0301x)\x01z"
	g.Write("a.txt", line+"\n\nend\n")
	for _, w := range []int{80, 160} {
		d := start(t, g.Dir, w, 30)
		d.sees("") // a header
		d.press("right", "ctrl+e", "x")
		d.has("Move to a line of text first")
		d.press("down", "ctrl+a")
		if d.char() == "" { // facts come first
			d.goTo("ab(")
		}
		var got []string
		for i := 0; i < 20; i++ {
			got = append(got, d.rest())
			d.press("right")
		}
		want := []string{line, line[1:], line[2:], line[3:]}
		for _, s := range []string{"\u65e5\u672c", "\u672c", ", ", " \u2764", "\u2764", " e", "e\u0301", "x)", ")", "\x01", "z"} {
			want = append(want, line[strings.Index(line, s):])
		}
		for i := range got {
			if i < len(want) && got[i] != want[i] || i >= len(want) && got[i] != "z" {
				t.Fatalf("step %d: before %q", i, got[i])
			}
		}
		for i := len(want) - 2; i >= 0; i-- {
			if d.press("left"); d.rest() != want[i] {
				t.Fatalf("back to step %d: before %q", i, d.rest())
			}
		}
		d.press("left")
		d.reads(line)
		d.press("right", "right", "right", "right")
		d.sees("\u65e5")
		d.press("ctrl+e")
		d.sees("z")
		d.press("down") // empty
		d.sees(" ")
		d.reads("")
		d.press("left", "right", "ctrl+a", "ctrl+e", "alt+f", "alt+b")
		d.reads("")
	}
}

func TestCursorByWord(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.go", "x := load(path, retry_2) // a\n")
	d := start(t, g.Dir, 80, 30)
	d.goTo("x := load")
	for i, k := range []string{"alt+f", "alt+right", "", ""} {
		if k == "" {
			d.press("esc", []string{"f", "right"}[i-2])
		} else {
			d.press(k)
		}
		d.reads([]string{"load(path, retry_2) // a", "path, retry_2) // a", "retry_2) // a", "a"}[i])
	}
	d.press("alt+f")
	d.sees("a")
	d.press("alt+b")
	d.reads("retry_2) // a")
	d.press("right", "right", "esc", "b")
	d.reads("retry_2) // a")
	d.press("esc", "left", "alt+left")
	d.reads("load(path, retry_2) // a")
	d.press("alt+b", "alt+b")
	d.reads("x := load(path, retry_2) // a")
	if d.cfg.full || !d.sideOn && d.W >= wide {
		t.Error("Esc f or Esc b did something else as well")
	}
}

func TestCursorColumnAndWrapping(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat("0123456789", 30)
	g.Write("a.txt", "abcdefghij\n\nabc\nABCDEFGHIJ\n"+long+"\nlast\n")
	g.Write("b.txt", "b\n")
	d := start(t, g.Dir, 100-1, 30)
	d.goTo("abcdefghij")
	d.press("ctrl+e", "down")
	d.sees(" ")
	d.stale = true // a file has loaded
	d.post(func() { d.stale = true })
	d.settle()
	d.press("down")
	d.sees("c")
	d.press("down")
	d.sees("J")
	d.press("ctrl+a", "down")
	first := d.cur
	cols := d.cfg.one
	if d.cfg.cols < cols {
		cols = d.cfg.width(d.lay[0].rowAt(d.cur - d.tops[0]))
	}
	for i := 0; i < cols; i++ {
		d.Key("right")
	}
	if d.cur != first+1 || d.rest() != long[cols:] {
		t.Fatalf("row %d, before %q", d.cur-first, d.rest())
	}
	d.press("left")
	if d.cur != first || d.rest() != long[cols-1:] {
		t.Fatalf("back on row %d, before %q", d.cur-first, d.rest())
	}
	d.press("ctrl+e")
	d.reads("9")
	d.press("ctrl+a")
	if d.cur != first {
		t.Error("Ctrl+A stays on a later row")
	}
	for i := 0; i < 123; i++ {
		d.Key("right")
	}
	want := d.rest()
	for _, w := range []int{60, 160, 45, 200, 99} { // also through side by side
		d.Resize(w, 30)
		d.settle()
		if d.rest() != want {
			t.Fatalf("at %d columns before %.10q, want %.10q", w, d.rest(), want)
		}
		d.sees("3")
	}
	d.Resize(170, 30) // where s and b have an effect
	d.settle()
	for _, k := range []string{"f", "s", "b", "f", "s", "b", "r"} {
		if d.press(k); d.rest() != want {
			t.Fatalf("after %s before %.10q", k, d.rest())
		}
	}
	g.Write("a.txt", "new\nabcdefghij\n\nabc\nABCDEFGHIJ\n"+long+"\nlast\n")
	if d.press("r"); d.rest() != want {
		t.Fatalf("after a line was added before %.10q", d.rest())
	}
	d.goTo("abcdefghij")
	d.press("ctrl+e")
	g.Write("a.txt", "new\nabcdefghij changed\n\nabc\nABCDEFGHIJ\n"+long+"\nlast\n")
	d.press("r")
	d.reads("abcdefghij changed")
}

func (L *fileLayout) rowAt(y int) *vrow {
	i, _ := L.at(y)
	return &L.rows[i]
}

func TestCursorUnderTheHeader(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60)+strings.Repeat("0123456789", 30)+"\n"+numbered(60))
	for _, k := range []string{"left", "ctrl+a", "alt+b"} {
		d := start(t, g.Dir, 80, 20)
		d.goTo("0123456789")
		d.press("down", "ctrl+a")
		d.press("down")
		d.top = d.cur - 1 // the first row of the line is below the header
		d.sees("0123456789"[d.cfg.width(d.lay[0].rowAt(d.cur-d.tops[0]))%10:][:1])
		if d.press(k); d.char() == "" {
			t.Errorf("%s moves the cursor under the header", k)
		}
		d.top = d.cur
		d.sees("")
		if d.press("right"); d.char() == "" {
			t.Error("the cursor stays under the header")
		}
	}
}

func TestOtherSide(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat("abcdefghij", 30)
	g.Write("a.txt", "same words\nload(path, 3)\nshort\nz\n")
	g.Write("gone.txt", "was here\n")
	g.Commit("one")
	g.Write("a.txt", "same words\nload(path, retries)\n"+long+"\nz\nadded\n")
	os.Remove(filepath.Join(g.Dir, "gone.txt"))
	g.Write("new.txt", "fresh\n")
	d := start(t, g.Dir, 170, 40)

	d.goTo("same words")
	d.press("alt+f", "down", "ctrl+e")
	d.reads(")")
	d.press("x")
	d.reads(")")
	d.press("y")
	if d.clip != "load(path, 3)" || !strings.Contains(d.msg, "Copied 1 old line") {
		t.Errorf("%q, %q", d.clip, d.msg)
	}
	d.press("left")
	d.sees("3")
	d.press("x")
	d.sees("r")
	d.press("y")
	if d.clip != "load(path, retries)" || d.msg != "Copied 1 new line" {
		t.Errorf("%q, %q", d.clip, d.msg)
	}

	// The old side is shorter than the new one.
	d.press("down", "ctrl+a", "down", "down")
	row := d.cur
	d.press("x")
	if d.reads("short"); d.cur == row {
		t.Error("x stays beside the text")
	}
	at := d.cur
	d.press("down", "down")
	d.sees("")
	d.press("left", "right", "ctrl+a")
	d.post(func() { d.stale = true })
	d.settle()
	if d.cur != at+2 {
		t.Errorf("the row went from %d to %d", at+2, d.cur)
	}
	d.press("x")
	d.sees("abcdefghij"[2*d.cfg.cols%10:][:1])

	d.goTo("added")
	d.press("x").has("There is no old text on this line")
	d.sees("a")
	d.goTo("was here") // the new side is current, and empty
	d.sees("")
	d.press("x")
	d.sees("w")
	d.press("x").has("There is no new text on this line")
	d.press("y")
	if d.clip != "was here" || d.msg != "Copied 1 line" {
		t.Errorf("%q, %q", d.clip, d.msg)
	}
	d.goTo("fresh") // the old side is current, and empty
	d.sees("")
	d.press("x")
	d.sees("f")

	// Unified, and back to the side of the text.
	d.goTo("load(path, 3)")
	d.press("s", "x").has("only in side by side")
	d.goTo("- load(path, 3)")
	d.press("ctrl+e", "s")
	if d.side != 0 {
		t.Error("the removed line is not on the current side")
	}
	d.sees(")")
}

func TestOneColumnHasNoOtherSide(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("f.txt", "x\n", "ours\n", "theirs\n")
	d := start(t, g.Dir, 170, 40)
	d.goTo("ours")
	d.side = 0 // chosen in another file
	d.sees("o")
	d.press("x").has("There is no other version of this text")
	d.press("y")
	if d.msg != "Copied 1 line" {
		t.Error(d.msg)
	}
}

func TestClickPlacesTheCursor(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one two\nx\n")
	g.Commit("one")
	g.Write("a.txt", "one two\ny\n")
	d := start(t, g.Dir, 170, 30)
	d.goTo("one two")
	y := d.cur - d.top + d.y0()
	half := (d.mainW() - 2) / 2
	for _, c := range []struct {
		x, side int
		want    string
	}{{d.mainX() + gutter + 4, 0, "two"}, {d.mainX() + half + 1 + gutter + 5, 1, "wo"}, {d.mainX() + gutter + 40, 0, "o"}, {d.mainX() + half + 3, 1, "one two"}} {
		d.Mouse(c.x, y, "left")
		d.Mouse(c.x, y, "release")
		if d.side != c.side || d.rest() != c.want {
			t.Errorf("a click at %d gives side %d, before %q", c.x, d.side, d.rest())
		}
	}
}

func TestCursorAndSearch(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "first line\nold word, word\nz\n")
	g.Commit("one")
	g.Write("a.txt", "first line\nnew thing\nz\n")
	d := start(t, g.Dir, 170, 30)
	d.goTo("first line")
	d.press("alt+f")
	d.press("/")
	d.typed("word")
	d.sees("") // the search line has the attention
	d.press("esc")
	d.reads("line")
	if d.side != 1 {
		t.Error("Esc does not restore the side")
	}
	for _, k := range []string{"/", "ctrl+r"} {
		d.goTo(map[string]string{"/": "first line", "ctrl+r": "z"}[k])
		d.press(k)
		d.typed("word")
		d.press("enter")
		if d.reads("word, word"); d.side != 0 {
			t.Error("the match is on the old side")
		}
	}
}

func TestCursorIsHidden(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one\ntwo\n")
	d := start(t, g.Dir, 170, 30)
	d.goTo("two")
	d.sees("t")
	d.press("?")
	d.sees("")
	d.press("esc")
	d.sees("t")
	d.press("tab")
	d.sees("")
	d.press("right", "x", "tab")
	d.sees("t")
	if d.side != 1 {
		t.Error("x acts from the sidebar")
	}
	d.press("home")
	d.sees("")
}

func TestOpenAtTheCursor(t *testing.T) {
	g := testrepo.New(t)
	t.Setenv("GIT_EDITOR", "vim")
	g.Write("a.txt", "a\n\tl\u00f6ad(name)\nz\n")
	g.Commit("one")
	g.Write("a.txt", "a\n\tl\u00f6ad(name) x\nz\n")
	d := start(t, g.Dir, 170, 30)
	open := func(before string, line int) {
		t.Helper()
		d.press("o")
		if d.Edit == nil || d.Edit.Before != before || d.Edit.Line != line {
			t.Fatalf("opens %+v", d.Edit)
		}
		d.Edit = nil
	}
	d.goTo("name) x")
	open("", 2)
	d.press("alt+f", "alt+f")
	d.reads("name) x")
	open("\tl\u00f6ad(", 2)
	d.press("x")
	open("", 2)
	d.press("x")
	g.Write("a.txt", "new\na\n\tl\u00f6ad(name) x\nz\n") // since zm read it
	open("\tl\u00f6ad(", 3)
	g.Write("a.txt", "new\na\n\tl\u00f6ad(other)\nz\n")
	d.press("o")
	if d.Edit == nil || d.Edit.Before != "" {
		t.Fatalf("opens a changed line at %+v", d.Edit)
	}
}

func TestCursorPassesUnusualCharacters(t *testing.T) {
	g := testrepo.New(t)
	line := "a #\ufe0f\u20e3 b -\u0301c \u65e5\u672c, d"
	g.Write("a.txt", line+"\n")
	d := start(t, g.Dir, 120, 30)
	d.goTo("a ")
	words := []string{line, "b -\u0301c \u65e5\u672c, d", "c \u65e5\u672c, d", "\u65e5\u672c, d", "d"}
	for _, w := range words[1:] {
		d.press("alt+f")
		d.reads(w)
	}
	for i := len(words) - 2; i >= 0; i-- {
		d.press("alt+b")
		d.reads(words[i])
	}
}

func TestCursorByWordOverWrappedRows(t *testing.T) {
	g := testrepo.New(t)
	line := "first" + strings.Repeat(" .", 200) + strings.Repeat("w", 300) + " z"
	g.Write("a.txt", line+"\n")
	d := start(t, g.Dir, 80, 30)
	d.goTo("first")
	at := d.cur
	d.press("alt+f")
	d.reads(line[405:])
	d.press("alt+f")
	d.reads("z")
	d.press("alt+b")
	d.reads(line[405:])
	d.press("alt+b")
	if d.reads(line); d.cur != at {
		t.Error("not back on the first row")
	}
}

// The side that is restored is that of the text the cursor was on, also if
// the layout has two sides only later.
func TestSideAfterUnified(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "same\nload(path, 3)\nz\n")
	g.Commit("one")
	g.Write("a.txt", "same\nload(path, retries)\nz\n")
	g.Commit("two")
	g.Write("a.txt", "dirty\n")
	d := start(t, g.Dir, 120, 30, "HEAD~1", "HEAD")
	d.press("s")
	d.goTo("- load(path, 3)")
	d.press("ctrl+e", "left")
	d.press("1", "enter")
	if d.doc == d.cmpDoc || d.col != 0 {
		t.Fatal("another document starts in the first column")
	}
	d.press("s", "3")
	if d.reads("3)"); !d.cfg.split {
		t.Error("not side by side")
	}
	d.Resize(90, 30)
	d.goTo("- load(path, 3)")
	d.press("ctrl+e", "left", "/")
	d.Resize(120, 30)
	d.press("esc")
	d.reads("3)")
}

func TestChangesAndFilesKeepTheColumn(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(20))
	g.Write("b.txt", numbered(20))
	g.Commit("one")
	g.Write("a.txt", numbered(20, "3=line three", "15=line fifteen"))
	g.Write("b.txt", numbered(20, "3=line three"))
	d := start(t, g.Dir, 170, 40)
	d.goTo("line three")
	d.press("alt+f")
	d.press("n")
	d.reads("fifteen")
	d.press("p")
	d.reads("three")
	d.press("]", "[", "]", "n")
	d.reads("three")
}

func TestSideOfPages(t *testing.T) {
	g := pageRepo(t)
	g.Write("new.md", "# New\n")
	d := start(t, g.Dir, 120, 80)
	d.goTo("three lines")
	d.press("v") // and wait until it is ready
	d.press("x")
	d.has("There is no other version on this page. Press s for old and new")
	d.sees("")
	d.press("s")
	for _, c := range []struct {
		k    string
		side int
	}{{"x", 0}, {"x", 1}, {"left", 0}, {"left", 0}, {"right", 1}, {"ctrl+b", 0}, {"ctrl+f", 1}} {
		if d.press(c.k); d.side != c.side {
			t.Errorf("%s: side %d", c.k, d.side)
		}
	}
	d.press("x", "y")
	if !strings.Contains(d.clip, "two lines") || !strings.HasPrefix(d.msg, "Copied ") || !strings.Contains(d.msg, " old line") {
		t.Errorf("%q, %q", d.msg, d.clip)
	}
	d.goTo("# New")
	d.press("v")
	d.press("x")
	d.has("There is no other version of this file")
}

func TestDescriptionHasNoOtherSide(t *testing.T) {
	d, _, _ := describe(t, "Some words", 170, 40)
	d.goTo("Some words")
	for range 2 { // as a page, and as original text
		d.press("x")
		d.has("There is no other version of this text")
		d.press("v")
	}
	d.press("v")
	d.sees("S")
}

func TestCopyNamesTheSide(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "a\nb\nc\nd\n")
	g.Commit("one")
	g.Write("a.txt", "a\nB\nC\nd\n")
	d := start(t, g.Dir, 170, 40)
	d.goTo("  a")
	d.press("m", "down", "down", "y")
	if d.msg != "Copied 3 new lines" {
		t.Error(d.msg)
	}
	d.press("s")
	d.goTo("  a")
	d.press("y")
	if d.msg != "Copied 1 line" {
		t.Error(d.msg)
	}
}

func TestHelpIsNotCutOff(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "x\n")
	d := start(t, g.Dir, 160, 60)
	d.press("?")
	d.has("along the line, or side of two pages", "open in your editor, at the cursor", "Esc b  Esc f")
}

// Drawing the end of one long line must not read the line from its start for
// each row.
func TestLongLineWithATab(t *testing.T) {
	if race {
		t.Skip("measures time")
	}
	g := testrepo.New(t)
	g.Write("a.txt", "\t"+strings.Repeat("0123456789", 480000)+"\n")
	d := start(t, g.Dir, 120, 40)
	d.press("down")
	for d.char() == "" {
		d.press("down")
	}
	d.press("ctrl+e")
	d.reads("9")
	best := time.Hour
	for range 5 {
		from := time.Now()
		d.Key("left")
		d.Frame()
		best = min(best, time.Since(from))
	}
	t.Log("a key and a frame:", best)
	if best > 50*time.Millisecond {
		t.Errorf("a key and a frame take %v", best)
	}
}
