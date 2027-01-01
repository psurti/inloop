package view

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

// filtered lists the matches as group and path, and checks the highlight.
func (d *driver) filtered() (out []string) {
	d.t.Helper()
	s := &d.sift
	if !s.open {
		d.t.Fatalf("the filter is not open, and inloop says %q", d.msg)
	}
	for _, r := range s.rows {
		if r.file >= 0 {
			f := s.doc.files[r.file]
			out = append(out, strings.TrimSpace(f.Group.String()+" "+f.Path))
		}
	}
	if len(out) == 0 != (s.sel < 0) || s.sel >= 0 && s.rows[s.sel].file < 0 {
		d.t.Fatalf("row %d is highlighted in %v", s.sel, s.rows)
	}
	return
}

func (d *driver) match() string {
	d.t.Helper()
	if d.filtered(); d.sift.sel < 0 {
		return ""
	}
	f := d.sift.doc.files[d.sift.rows[d.sift.sel].file]
	return strings.TrimSpace(f.Group.String() + " " + f.Path)
}

// stood is the file at the cursor.
func (d *driver) stood() string {
	f, _, _ := d.row(d.cur)
	return strings.TrimSpace(f.Group.String() + " " + f.Path)
}

// many has 40 staged files, one of them edited again, and two others.
func many(t testing.TB) *testrepo.Repo {
	g := testrepo.New(t)
	for i := range 40 {
		g.Write(fmt.Sprintf("docs/s%02d.txt", i), numbered(5))
	}
	g.Git("add", "-A")
	g.Write("docs/s07.txt", numbered(6))
	g.Write("src/New One.go", "package src\n")
	g.Write("src/other.go", "package src\n")
	g.Level()
	return g
}

func TestFilterMatches(t *testing.T) {
	d := &document{}
	for _, p := range []string{"a/Rule-set.json", "a/rules/x.txt", "json/rule", "\u00c9t\u00e9.md", "a[1]*.b", "ab"} {
		d.files = append(d.files, &file{File: &doc.File{Path: p, OldPath: "old", Group: doc.Unstaged}})
	}
	d.files = append(d.files, &file{File: &doc.File{Path: "rule", Group: doc.Staged}})
	for text, want := range map[string]string{
		"": "0 1 2 3 4 5 6", "rule": "0 1 2 6", "RULE": "0 1 2 6", "a/": "0 1", "json rule": "0 2", "rule  json ": "0 2", " ": "0 1 2 3 4 5 6",
		"old": "", "\u00e9T\u00c9": "3", "[1]": "4", "*": "4", "a.b": "", "r.le": "", "x.txt": "1",
	} {
		rows, all := rowsOf(d, text)
		var got []string
		for _, r := range rows {
			if r.file >= 0 {
				got = append(got, fmt.Sprint(r.file))
			}
		}
		if strings.Join(got, " ") != want || all != 7 {
			t.Errorf("%q finds %v of %d, not %s", text, got, all, want)
		}
	}
	rows, _ := rowsOf(d, "rule")
	if rows[0].head != "Unstaged  3 of 6 files" || rows[4].head != "Staged  1 file" {
		t.Errorf("headings: %+v", rows)
	}
	if rows, _ = rowsOf(d, "x.txt"); len(rows) != 2 {
		t.Errorf("a group without a match has a heading: %+v", rows)
	}
}

func TestFilterOpensTheMatch(t *testing.T) {
	for _, w := range []int{70, 120, 170} {
		d := start(t, many(t).Dir, w, 20)
		for _, c := range []struct{ text, want string }{
			{"s33", "Staged docs/s33.txt"}, {"NEW one", "Untracked src/New One.go"}, {"s07", "Unstaged docs/s07.txt"}, {"docs s2", "Staged docs/s20.txt"},
		} {
			d.press("F")
			d.typed(c.text)
			if got := d.match(); got != c.want {
				t.Fatalf("%q highlights %q", c.text, got)
			}
			d.has("Filter: "+c.text, "of 43 files")
			d.press("enter")
			if d.stood() != c.want || d.sift.open || d.sideFocus || d.Typing() {
				t.Errorf("%d columns, %q: on %q", w, c.text, d.stood())
			}
			d.hasNot("Filter:")
			if w > wide {
				if n := len(d.items()); n != 46 {
					t.Errorf("the whole list has %d rows", n)
				}
				if f := d.chosen(); strings.TrimSpace(f.Group.String()+" "+f.Path) != c.want {
					t.Errorf("the whole list highlights %s", f.Path)
				}
			}
		}
		d.press("F", "s", "0", "7", "down", "enter") // the staged entry of the same file
		if d.stood() != "Staged docs/s07.txt" {
			t.Errorf("on %q", d.stood())
		}
		d.press("F")
		d.typed("docs/s")
		d.press("end", "up", "pgup", "ctrl+v")
		want := d.match()
		if want != "Staged docs/s38.txt" && want != "Staged docs/s39.txt" {
			t.Errorf("the last row is %q", want)
		}
		d.press("enter")
		if d.stood() != want {
			t.Errorf("after scrolling: on %q, not %q", d.stood(), want)
		}
	}
}

func TestFilterKeys(t *testing.T) {
	d := start(t, many(t).Dir, 170, 20)
	d.press("F").typed("qn?F/:1")
	if d.Quit || d.help || d.sift.text != "qn?F/:1" {
		t.Errorf("typed %q", d.sift.text)
	}
	d.has("No file matches")
	d.press("enter", "down", "up", "pgup", "end").has("No file matches")
	d.press("enter").has("Nothing to open")
	for range 9 {
		d.press("backspace")
	}
	d.has("43 files")
	if len(d.filtered()) != 43 {
		t.Error("the list is not whole again")
	}
	d.press("home")
	first := d.match()
	d.press("tab", "left", "right", "ctrl+a", "up")
	if d.match() != first || first != "Unstaged docs/s07.txt" || d.sift.from != 0 {
		t.Errorf("%q is highlighted", d.match())
	}
	d.press("down", "ctrl+p", "down")
	if d.match() != "Untracked src/New One.go" {
		t.Errorf("a heading stops the highlight at %q", d.match())
	}
	for _, k := range []string{"alt+v", "esc", "ctrl+g"} {
		if d.press(k); d.sift.open || d.esc {
			t.Errorf("%s does not cancel", k)
		}
		d.press("F", "s")
	}
}

// Without a choice, everything is as it was.
func TestFilterCancels(t *testing.T) {
	type state struct {
		screen                    string
		tab, cur, top, sel, from  int
		on, hid, focus, maximized bool
	}
	now := func(d *driver) state {
		s := d.screen() // it can move the highlight
		return state{s, d.tab, d.cur, d.top, d.sel[d.tab], d.from[d.tab], d.sideOn, d.sideHid, d.sideFocus, d.maxed}
	}
	for _, w := range []int{70, 120, 170} {
		for name, keys := range map[string]string{
			"diff": "] ] ] down", "list": "1 end up", "hidden": "b ] ] down", "shown again": "b b ] ]", "maximized": "] ] z down", "history": "2 tab", "list end": "1 end tab",
		} {
			d := start(t, many(t).Dir, w, 20)
			d.press(strings.Fields(keys)...)
			if d.tab == tabHistory && d.sideFocus {
				d.press("tab")
			}
			was := now(d)
			if d.press("F", "s", "3", "down", "down"); !d.sift.open {
				t.Fatalf("%d %s: not open: %s", w, name, d.msg)
			}
			d.has("10 of", "Staged  ")
			d.press("esc")
			if got := now(d); got != was {
				t.Errorf("%d %s: before\n%+v\n%s\nafter\n%+v\n%s", w, name, was, was.screen, got, got.screen)
			}
		}
	}
}

func TestFilterStartsAtTheFile(t *testing.T) {
	d := start(t, many(t).Dir, 120, 20)
	d.press("]", "]", "]", "]", "]")
	want := d.stood()
	if d.press("F"); d.match() != want {
		t.Errorf("starts at %q, not %q", d.match(), want)
	}
	if d.press("enter"); d.stood() != want {
		t.Errorf("leads to %q", d.stood())
	}
	d.press("1", "end", "up", "F")
	if d.match() != "Staged docs/s38.txt" {
		t.Errorf("from the list, it starts at %q", d.match())
	}
}

func TestFilterAfterResize(t *testing.T) {
	d := start(t, many(t).Dir, 170, 20)
	d.press("b", "F", "s")
	d.Resize(160, 24)
	d.has("Filter: s", "Staged")
	d.press("esc")
	if d.sideOn || !d.sideHid {
		t.Error("the sidebar that the user hid is there")
	}
	d.Resize(180, 24)
	if d.sideOn {
		t.Error("the sidebar comes back with the next size")
	}
	d.press("b", "F", "s")
	d.Resize(120, 20)
	if d.sift.open || d.sideOn || d.sideFocus {
		t.Error("the filter stays without a sidebar")
	}
	was := d.cur
	if d.press("down"); d.cur != was+1 {
		t.Error("the keys do not work")
	}
	d.press("F") // hidden here, because the window is narrow
	d.Resize(170, 20)
	d.has("Filter: ")
	if d.press("esc"); !d.sideOn {
		t.Error("the sidebar is missing in a wide window")
	}
}

func TestFilterMouse(t *testing.T) {
	g := many(t)
	open := func(w int, keys ...string) *driver {
		d := start(t, g.Dir, w, 20)
		d.press(keys...)
		d.press("F").typed("s3")
		return d
	}
	row := func(d *driver, s string) int {
		for y := range d.H - 1 {
			if l := []rune(d.line(y)); y > d.y0() && strings.Contains(string(l[:min(len(l), d.sideW())]), s) {
				return y
			}
		}
		t.Fatalf("no row with %q:\n%s", s, d.screen())
		return 0
	}
	for _, w := range []int{120, 170} {
		d := open(w, "1", "end")
		at := d.stood()
		d.Mouse(5, row(d, "Staged"), "left")
		d.Mouse(5, d.H-3, "left") // below the matches, where the whole list has files
		if d.settle(); !d.sift.open || d.stood() != at {
			t.Errorf("%d: a click beside the matches leads to %q", w, d.stood())
		}
		d.Mouse(5, row(d, "s34.txt"), "left")
		if d.settle(); d.sift.open || d.stood() != "Staged docs/s34.txt" {
			t.Errorf("%d: a click leads to %q", w, d.stood())
		}

		d = open(w)
		at = d.stood()
		d.Mouse(d.sideW()-1, 8, "left")
		if d.sift.open || d.dragging || d.stood() != at {
			t.Errorf("%d: a click on the edge", w)
		}

		d = open(w)
		d.Mouse(d.tabAt()[1]+2, d.y0(), "left")
		if d.sift.open || d.tab != tabHistory || !d.sideOn {
			t.Errorf("%d: a click on a tab leads to %d", w, d.tab)
		}

		d = open(w, map[bool]string{true: "b", false: "]"}[w > wide]) // the sidebar is hidden
		cur := d.cur
		d.Mouse(w-5, 9, "left")
		if d.sift.open || d.cur != cur || d.sideOn {
			t.Errorf("%d: a click reaches the diff that has moved", w)
		}
	}
	for _, w := range []int{120, 170} { // the top row does not move
		d := open(w, map[bool]string{true: "b", false: "]"}[w > wide])
		full := d.cfg.full
		d.Mouse(w-3, 0, "left")
		if d.settle(); d.sift.open || d.cfg.full == full {
			t.Errorf("%d: a click at the top does not switch to full files", w)
		}
	}
	d := open(170)
	d.Mouse(160, 9, "left")
	if d.sift.open || d.cur != d.top+9-d.y0() {
		t.Error("a click in the diff does not act there")
	}
	d = open(170)
	for range 7 {
		d.press("backspace")
	}
	d.Mouse(5, 9, "down")
	d.Mouse(5, 9, "down")
	if d.sift.from != 6 || d.top != 0 {
		t.Errorf("the wheel leads to %d, and the diff to %d", d.sift.from, d.top)
	}
	want := d.sift.doc.files[d.sift.rows[6+4].file].Path
	d.Mouse(5, d.y0()+1+4, "left")
	if d.settle(); !strings.HasSuffix(d.stood(), want) {
		t.Errorf("after scrolling, a click leads to %q, not %s", d.stood(), want)
	}
}

func TestFilterElsewhere(t *testing.T) {
	g := many(t)
	g.Commit("one")
	g.Write("a.txt", "new\n")
	d := start(t, g.Dir, 170, 20, "HEAD")
	d.has("3 Compare")
	g.Write("docs/s01.txt", "x\n")
	d = start(t, g.Dir, 170, 20, "HEAD")
	d.press("F").typed("s01")
	if d.match() != "docs/s01.txt" || d.sift.all != 1 {
		t.Errorf("%q of %d", d.match(), d.sift.all)
	}
	d.press("enter")
	if d.doc != d.cmpDoc || d.stood() != "docs/s01.txt" {
		t.Errorf("on %q", d.stood())
	}
	d.press("1", "F").typed("a.txt") // from the comparison to the list with the keys
	d.press("enter")
	if d.doc != d.changes || d.stood() != "Untracked a.txt" {
		t.Errorf("on %q", d.stood())
	}
	d.press("2", "F").has("There is no list of files here. 1 leads to your changes. 3 leads to the comparison")
	d.press("enter") // the commit must be open before the next key
	d.press("F").has("There is no list of files here")
	g.Commit("two")
	d = start(t, g.Dir, 170, 20)
	d.press("1", "F").has("There are no files to filter")
	d.press("2", "enter")
	d.press("F").has("There is no list of files here. 1 leads to your changes")

	old, now := t.TempDir(), t.TempDir()
	for _, n := range []string{"one", "two", "three"} {
		os.WriteFile(filepath.Join(old, n), []byte("a\n"), 0o600)
		os.WriteFile(filepath.Join(now, n), []byte("b\n"), 0o600)
	}
	d = startPair(t, 170, old, now, "")
	d.press("F").typed("tw")
	if d.press("enter"); d.stood() != "two" {
		t.Errorf("on %q", d.stood())
	}
}

func TestFilterPullRequest(t *testing.T) {
	for _, w := range []int{120, 170} {
		h := testrepo.NewHub(t)
		h.Write("a.txt", "a\n")
		h.Commit("one")
		h.Clone()
		files := map[string]string{}
		for i := range 30 {
			files[fmt.Sprintf("docs/p%02d.txt", i)] = "x\n"
		}
		one := h.Pull(1, "The first", h.Topic("first", files))
		one["body"] = "Some words about it."
		h.List(h.Pull(2, "The second", h.Topic("second", map[string]string{"b.txt": "b\n"})), one)
		d := review(t, h.Mine.Dir, w, 20)
		d.press("F").has("There is no list of files here")
		d.press("down", "enter")
		if d.press("F"); len(d.filtered()) != 30 || d.match() != "docs/p00.txt" {
			t.Fatalf("starts at %q of %q", d.match(), d.filtered())
		}
		d.has("30 files", "p00.txt docs", "p14.txt docs")
		d.press("pgdown")
		if d.match() != "docs/p16.txt" {
			t.Errorf("a page leads to %q", d.match())
		}
		d.typed("desc")
		if len(d.filtered()) != 0 {
			t.Errorf("it finds %q", d.filtered())
		}
		d.press("esc")
		d.press("F").typed("p2")
		y := d.y0() + 1 + 3 - d.sift.from
		d.Mouse(5, y, "left")
		if d.settle(); d.stood() != "docs/p23.txt" {
			t.Errorf("a click leads to %q", d.stood())
		}
		d.press("F").typed("p29")
		if d.press("enter"); d.stood() != "docs/p29.txt" || d.doc != d.cmpDoc {
			t.Errorf("on %q", d.stood())
		}
		d.press("3").has("The first", "The second")
		d.press("F").has("There is no list of files here. 1 leads to your changes. Tab leads to the open pull request")
		d.press("tab", "F")
		if len(d.filtered()) != 30 {
			t.Errorf("the key that the message names does not lead to the files")
		}
		d.press("esc", "2", "F").has("3 leads to the open pull request")
		d.press("3", "F")
		if len(d.filtered()) != 30 {
			t.Errorf("3 does not lead to the files")
		}
		d.press("esc", "3")
		if d.sel[tabCompare] != 1 || !d.inPulls() {
			t.Errorf("the list of pull requests is at %d", d.sel[tabCompare])
		}
	}
}

// A refresh can end while the user types, if it began before.
func TestFilterDuringRefresh(t *testing.T) {
	for name, c := range map[string]struct {
		change func(g *testrepo.Repo)
		want   string
	}{
		"new files above": {func(g *testrepo.Repo) { g.Write("docs/s00.txt", "new\n"); g.Write("docs/s01.txt", "new\n") }, "Staged docs/s33.txt"},
		"another group":   {func(g *testrepo.Repo) { g.Git("rm", "-q", "-f", "--cached", "docs/s33.txt") }, "Untracked docs/s33.txt"},
		"gone":            {func(g *testrepo.Repo) { g.Git("rm", "-q", "-f", "docs/s33.txt") }, "Staged docs/s34.txt"},
		"last ones gone": {func(g *testrepo.Repo) {
			for i := 33; i < 40; i++ {
				g.Git("rm", "-q", "-f", fmt.Sprintf("docs/s%d.txt", i))
			}
		}, "Staged docs/s32.txt"},
		"all gone": {func(g *testrepo.Repo) { g.Commit("all") }, ""},
	} {
		for _, elsewhere := range []bool{false, true} { // also if another document is on the screen
			g := many(t)
			g.Write("x.txt", "x\n")
			g.Commit("zero")
			g.Git("rm", "-q", "-r", "--cached", "docs")
			g.Git("commit", "-q", "-m", "one")
			g.Git("add", "docs")
			g.Level()
			d := start(t, g.Dir, 170, 20)
			if elsewhere {
				d.press("2", "enter", "1")
			}
			c.change(g)
			if name != "new files above" {
				g.Level()
			}
			d.Key("r")
			d.Key("F")
			for _, k := range strings.Fields("d o c s space s 3 down down down") { // without letting it end
				d.Key(k)
			}
			old := d.sift.doc
			if got := d.match(); got != "Staged docs/s33.txt" {
				t.Fatalf("%s: starts at %q", name, got)
			}
			d.settle()
			d.Frame()
			if d.sift.doc == old {
				t.Fatalf("%s %v: the refresh has not ended: %v %q", name, elsewhere, d.refreshing, d.msg)
			}
			if got := d.match(); got != c.want {
				t.Errorf("%s: %q is highlighted, not %q", name, got, c.want)
			}
			if d.press("enter"); c.want != "" && (d.stood() != c.want || d.doc != d.changes) {
				t.Errorf("%s: leads to %q", name, d.stood())
			} else if c.want == "" && !d.sift.open {
				t.Errorf("%s: opened something", name)
			}
		}
	}
}

// A file that was alone in the window can be gone when the filter ends.
func TestFilterNothingLeft(t *testing.T) {
	g := many(t)
	d := start(t, g.Dir, 170, 20)
	d.press("z")
	g.Commit("all")
	d.Key("r")
	d.Key("F")
	if !d.sift.open || !d.sift.was.maxed {
		t.Fatalf("not started: %q", d.msg)
	}
	d.settle()
	if len(d.changes.files) != 0 {
		t.Fatal("the refresh has not ended")
	}
	if d.press("esc"); d.maxed || !d.sideOn {
		t.Errorf("maximized %v, sidebar %v, with no files", d.maxed, d.sideOn)
	}
}

func TestFilterOneFile(t *testing.T) {
	g := testrepo.New(t)
	g.Write("only.txt", "x\n")
	d := start(t, g.Dir, 170, 20)
	d.press("F").has("Filter: ", "1 file")
	d.press("down", "pgdown", "end", "up", "pgup", "home")
	if d.match() != "Untracked only.txt" {
		t.Errorf("%q is highlighted", d.match())
	}
	if d.press("enter"); d.sift.open || d.stood() != "Untracked only.txt" {
		t.Errorf("on %q", d.stood())
	}
}

func TestFilterConflicts(t *testing.T) {
	g := conflict(t)
	for i := range 5 {
		g.Write(fmt.Sprintf("new%d.txt", i), "x\n")
	}
	d := start(t, g.Dir, 170, 20)
	var want string
	for _, f := range d.changes.files {
		if f.Group == doc.Conflicted {
			want = f.Path
		}
	}
	d.press("G", "F").typed(want)
	if d.match() != "Conflicted "+want {
		t.Fatalf("%q is highlighted, not %q", d.match(), want)
	}
	if d.press("enter"); d.stood() != "Conflicted "+want {
		t.Errorf("on %q", d.stood())
	}
}

func TestFilterWhileWatching(t *testing.T) {
	g := many(t)
	d := watch(t, g.Dir, 170, 20, false)
	d.press("F").typed("s1")
	was := d.changes
	g.Write("docs/s15.txt", "edited\n")
	d.tick()
	if d.changes != was || slices.Contains(d.filtered(), "Unstaged docs/s15.txt") {
		t.Error("the list changes while the user types")
	}
	d.press("esc")
	d.tick().has("Unstaged  2 files")
}

// Each key must be drawn within 100 ms, also with very many files.
func TestFilterSpeed(t *testing.T) {
	if race {
		t.Skip("the race detector makes everything slow")
	}
	d := start(t, many(t).Dir, 170, 50)
	big := &document{}
	for i := range 10_000 {
		big.files = append(big.files, newFile(&doc.File{Path: fmt.Sprintf("some/folder%d/with a long name/file%d.txt", i%97, i), Status: 'A', Group: doc.Staged}))
	}
	d.press("2", "enter", "1")
	d.changes = big
	var ts []time.Duration
	for _, k := range strings.Fields("F f i l e 9 space f o l d down up pgdown end home backspace backspace") {
		began := time.Now()
		d.Key(k)
		d.Frame()
		ts = append(ts, time.Since(began))
	}
	if len(d.filtered()) == 0 {
		t.Error("nothing matches")
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	t.Logf("slowest %v", ts[len(ts)-1])
	if ts[len(ts)*95/100] > 100*time.Millisecond {
		t.Error("too slow")
	}
}

// filterAnywhere types into the filter. Tasks can end meanwhile, and it can stay
// open.
func (d *driver) filterAnywhere(r *rand.Rand) {
	d.Key("F")
	for range r.Intn(6) {
		d.Key([]string{"d", "1", "f", "/", ".", "space", "backspace", "down", "up", "pgdown", "end"}[r.Intn(11)])
		if r.Intn(3) == 0 {
			d.Run()
		}
		d.Frame()
		if d.sift.open {
			d.filtered()
		}
	}
	if r.Intn(8) > 0 {
		d.Key([]string{"enter", "esc"}[r.Intn(2)])
	}
}
