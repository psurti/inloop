package view

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

func TestMain(m *testing.M) {
	if race { // which makes a slow computer need more than inloop's own limit
		page.Limit = 10 * time.Second
		patience = time.Minute
	}
	page.Child()
	testrepo.Child()
	// In a program with the race detector, each hidden copy sleeps a second at its end.
	os.Setenv("GORACE", "atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	if race { // more only makes the detector's own work slower
		runtime.GOMAXPROCS(min(4, runtime.GOMAXPROCS(0)))
	}
	rest = 0 // tests wait for the answer anyway
	os.Exit(m.Run())
}

// patience is how long a test waits before it says that inloop is stuck.
var patience = 20 * time.Second

type driver struct {
	*App
	t      testing.TB
	clip   string
	saved  []colour.Engine
	themes []*Theme
}

var supports = map[testing.TB]string{}

// support is the same folder for every start within a test.
func support(t testing.TB) string {
	if supports[t] == "" {
		supports[t] = t.TempDir()
	}
	return supports[t]
}

// start opens inloop. With words, it is started as with show.
func start(t testing.TB, dir string, w, h int, words ...string) *driver {
	t.Helper()
	d := begin(t, dir, w, h, words...)
	d.settle()
	return d
}

func begin(t testing.TB, dir string, w, h int, words ...string) *driver {
	t.Helper()
	r, err := git.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var c *git.Comparison
	if len(words) > 0 {
		q := git.Question{Dir: dir, Revisions: words}
		if i := slices.Index(words, "--"); i >= 0 {
			q.Revisions, q.Paths = words[:i], words[i+1:]
		}
		if c, err = r.Resolve(q); err != nil {
			t.Fatal(err)
		}
	}
	d := &driver{t: t}
	d.App = New(r, colour.TreeSitter, Hooks{
		Copy:       func(s string) error { d.clip = s; return nil },
		SaveEngine: func(e colour.Engine) { d.saved = append(d.saved, e) },
		SaveTheme:  func(t *Theme) { d.themes = append(d.themes, t) },
		Helper:     page.NewHelper(context.Background()),
		Support:    support(t),
		Trees:      filepath.Join(support(t), "trees"),
		Compare:    c,
	})
	t.Cleanup(func() { d.Close(); close(d.paint) }) // ends the goroutines that colour, which hold much memory
	d.Resize(w, h)
	d.Start()
	return d
}

func (d *driver) idle() bool {
	if d.running.Load() > 0 { // first, because a task posts before it ends
		return false
	}
	d.mu.Lock()
	n := len(d.jobs)
	d.mu.Unlock()
	return n == 0 && d.Ready() && !d.logging
}

// settle waits until nothing happens in the background.
func (d *driver) settle() {
	d.t.Helper()
	end := time.Now().Add(patience)
	for d.Run(); !d.idle(); d.Run() {
		if time.Now().After(end) {
			var files []string
			for i, f := range d.doc.files {
				if !d.pagesReady(i) || f.waiting() || f.queued || f.hasText() && !f.message && f.colours[d.engine] == nil {
					files = append(files, fmt.Sprintf("%s %c: page %v, next %v, missing %v, reading %v, waiting %v, queued %v, text %v, problem %q, group %v, facts %q, docs %v", f.Path, f.Status, f.md.paged, f.md.next, f.missing(), f.md.parsed.reading, f.waiting(), f.queued, f.hasText(), f.problem, f.Group, f.facts, f.md.parsed.docs))
				}
			}
			d.t.Fatalf("still busy after %v: %d tasks, %d answers, started %v, refreshing %v, opening %v, seeking %q, late %v, searching %v, busy %q, logging %v, files %q",
				patience, d.running.Load(), d.waiting(), d.started, d.refreshing, d.opening, d.seeking, d.late != nil, d.searching, d.busy, d.logging, files)
		}
		time.Sleep(time.Millisecond / 2)
	}
}

// waiting is how many tasks have handed in work.
func (d *driver) waiting() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.jobs)
}

// runOne is Run for only the first of them.
func (d *driver) runOne() {
	d.mu.Lock()
	rest := d.jobs[1:]
	d.jobs = d.jobs[:1:1]
	d.mu.Unlock()
	d.Run()
	d.mu.Lock()
	d.jobs = append(rest[:len(rest):len(rest)], d.jobs...)
	d.mu.Unlock()
}

func (d *driver) press(keys ...string) *driver {
	for _, k := range keys {
		d.Key(k)
		if d.busy != "" {
			d.settle() // keys do nothing while a conflict opens or is saved
		}
	}
	d.settle()
	return d
}

func (d *driver) typed(s string) {
	for _, r := range s {
		d.Key(string(r))
	}
	d.settle()
}

func (d *driver) screen() string { return d.Frame().Dump() }

func (d *driver) line(y int) string { return strings.Split(d.screen(), "\n")[y] }

func (d *driver) here() string { return d.line(d.cur - d.top + d.y0()) }

func (d *driver) has(want ...string) *driver {
	d.t.Helper()
	s := d.screen()
	for _, w := range want {
		if !strings.Contains(s, w) {
			d.t.Fatalf("%q is not on the screen:\n%s", w, s)
		}
	}
	return d
}

func (d *driver) hasNot(bad ...string) {
	d.t.Helper()
	s := d.screen()
	for _, w := range bad {
		if strings.Contains(s, w) {
			d.t.Fatalf("%q is on the screen:\n%s", w, s)
		}
	}
}

// goTo moves the current line to the first row that shows a text.
func (d *driver) goTo(s string) {
	d.t.Helper()
	d.Key("home")
	for y := 0; y < d.total(); y++ {
		if strings.Contains(d.here(), s) {
			return
		}
		d.Key("down")
	}
	d.t.Fatalf("%q is nowhere:\n%s", s, d.screen())
}

func numbered(n int, change ...string) string {
	m := map[string]string{}
	for _, c := range change {
		k, v, _ := strings.Cut(c, "=")
		m[k] = v
	}
	var b strings.Builder
	for i := 1; i <= n; i++ {
		l := fmt.Sprint("line ", i)
		if v, ok := m[fmt.Sprint(i)]; ok {
			l = v
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}

func TestOpeningScreen(t *testing.T) {
	g := testrepo.New(t)
	start(t, g.Dir, 120, 30).has("There is nothing to show")
	g.Write("a.txt", "one\n")
	start(t, g.Dir, 120, 30).has("Uncommitted changes on main", "a.txt untracked", "+ one")
	id := g.Commit("Add a file\n\nWhy it was added.")
	d := start(t, g.Dir, 170, 30)
	d.has("commit "+id, "Author: Test Person <test@example.com>", "Why it was added.", "a.txt", "+ one", "2 History")
	if d.tab != tabHistory {
		t.Error("the sidebar does not show the history")
	}
}

func TestOpensOnConflicts(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "a\n")
	g.Conflict("z.txt", numbered(30), numbered(30, "15=ours"), numbered(30, "15=theirs"))
	g.Write("a.txt", "b\n")
	d := start(t, g.Dir, 120, 40)
	d.has("Merge in progress. To continue: git merge --continue", "Conflict: both modified. R resolves it.", "< ours", "> theirs", "unchanged lines")
	if !strings.Contains(d.line(2), "z.txt conflicted") {
		t.Errorf("first is %q", d.line(2))
	}
	d.press("n")
	if !strings.Contains(d.here(), "<<<<<<<") {
		t.Errorf("next change went to %q", d.here())
	}
	d.press("2", "enter").has("Merge in progress") // on every screen
}

func TestFullFilesKeepThePlace(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(100))
	g.Write("b.txt", numbered(100))
	g.Commit("one")
	g.Write("a.txt", numbered(100, "50=fifty"))
	g.Write("b.txt", numbered(100, "50=fifty"))
	d := start(t, g.Dir, 120, 30)
	d.has("46 unchanged lines")
	d.press("enter") // collapse the first file
	d.goTo("fifty")
	row, was := d.cur-d.top, d.here()
	d.press("f").hasNot("unchanged lines")
	if d.cur-d.top != row || d.here() != was {
		t.Errorf("row %d %q became row %d %q", row, was, d.cur-d.top, d.here())
	}
	if !d.doc.files[0].collapsed {
		t.Error("the collapsed file opened")
	}
	d.press("f")
	if d.cur-d.top != row || d.here() != was {
		t.Errorf("back: row %d %q became row %d %q", row, was, d.cur-d.top, d.here())
	}
	// Far from any change, the nearest visible line in the file is next.
	d.press("f")
	d.goTo("line 90")
	d.press("f")
	if !strings.Contains(d.here(), "unchanged") && !strings.Contains(d.here(), "line 53") {
		t.Errorf("hidden line became %q", d.here())
	}
	d.Mouse(d.W-5, 0, "left")
	d.hasNot("unchanged lines")
}

func TestContext(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(100))
	g.Commit("one")
	g.Write("a.txt", numbered(100, "50=fifty"))
	d := start(t, g.Dir, 120, 60)
	d.goTo("fifty")
	row := d.cur - d.top
	d.press("E").has("line 27", "26 unchanged lines")
	if !strings.Contains(d.here(), "fifty") || d.cur-d.top != row && d.top != 0 {
		t.Errorf("now at %q", d.here())
	}
	d.press("f", "f").has("26 unchanged lines") // the expansion is remembered
	d.press("E", "E", "E")
	if strings.Count(d.screen(), "unchanged lines") > 1 {
		t.Error("a gap without lines is still shown")
	}
}

func TestSearch(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(100, "3=Error early", "50=x"))
	g.Write("b.txt", "one\n")
	g.Write("c.bin", "a\x00b")
	g.Commit("one")
	g.Write("a.txt", numbered(100, "3=Error early", "50=an error, an Error"))
	g.Write("b.txt", "one \u00c9t\u00e9\n")
	g.Write("c.bin", "a\x00c")
	d := start(t, g.Dir, 140, 30)
	d.press("c")
	was := d.screen()
	d.Key("/")
	d.typed("error")
	d.has("2 matches", "1 file not searched", "Full-file view searches more", "an error, an Error")
	d.press("esc")
	if d.screen() != was {
		t.Errorf("cancelling does not go back:\n%s\n%s", was, d.screen())
	}
	d.Key("ctrl+s")
	d.typed("Error")
	d.has("1 match")
	d.press("ctrl+g", "f", "/")
	d.typed("Error")
	d.has("2 matches", "Error early")
	if strings.Contains(d.screen(), "searches more") {
		t.Error("full files cannot search more")
	}
	at := d.cur
	d.press("ctrl+s")
	if d.cur <= at || !strings.Contains(d.here(), "an Error") {
		t.Errorf("next match is %q", d.here())
	}
	d.press("ctrl+r")
	if d.cur != at {
		t.Errorf("the match before is %q", d.here())
	}
	d.press("enter")
	if d.searching || d.cur != at {
		t.Error("Enter does not stay at the match")
	}
	d.Key("/")
	d.typed("\u00e9t\u00e9")
	d.has("1 match")
	d.press("backspace", "backspace", "backspace")
	d.typed("zzz")
	d.has("No matches")
	d.press("esc", "/", "ctrl+s")
	d.has("Search: zzz")
	d.typed("r")
	if d.query != "zzzr" {
		t.Errorf("r was not added: %q", d.query)
	}
}

func TestRefresh(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Write("b.txt", "b\n")
	g.Commit("one")
	g.Write("a.txt", numbered(60, "30=thirty"))
	g.Write("b.txt", "bb\n")
	g.Write("z.txt", numbered(50))
	d := start(t, g.Dir, 120, 30)
	d.goTo("thirty")
	row := d.cur - d.top
	g.Write("a.txt", "new\nnew too\n"+numbered(60, "30=thirty", "31=thirty-one"))
	d.press("r").has("thirty-one", "+4 -2")
	if !strings.Contains(d.here(), "thirty") || !strings.Contains(d.here(), "32 +") {
		t.Errorf("now at %q", d.here())
	}
	if d.cur-d.top != row {
		t.Errorf("row %d became %d", row, d.cur-d.top)
	}
	g.Git("add", "a.txt") // the same file, now in another group
	d.press("r").has("a.txt staged")
	if !strings.Contains(d.here(), "thirty") {
		t.Errorf("after staging at %q", d.here())
	}
	g.Write("a.txt", numbered(60))
	g.Git("add", "a.txt") // the file is gone from the list
	d.press("r").has("b.txt")
	g.Write("b.txt", "b\n")
	os.Remove(filepath.Join(g.Dir, "z.txt"))
	d.press("r").has("No uncommitted changes")
	g.Write("c.txt", "c\n")
	d.press("r").has("c.txt untracked")
	d.press("b", "2", "enter").has("commit ")
	g.Write("a.txt", "x\n")
	g.Commit("two")
	d.press("r").has("commit ", "one") // the open commit stays
	d.press("2").has("two")
}

func TestCurrentLineRemoved(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(40))
	g.Commit("one")
	g.Write("a.txt", numbered(40, "20=here\nafter"))
	d := start(t, g.Dir, 120, 40)
	d.goTo("+ here")
	g.Write("a.txt", numbered(40, "20=after"))
	d.press("r")
	if h := d.here(); !strings.Contains(h, "after") && !strings.Contains(h, "line 19") && !strings.Contains(h, "line 21") {
		t.Errorf("now at %q", h)
	}
}

func TestCopy(t *testing.T) {
	long := strings.Repeat("abcdefghij", 12)
	g := testrepo.New(t)
	g.Write("a.go", "x\r\ny\nz\n")
	id := g.Commit("one")
	g.Write("a.go", "x\r\n\t"+long+"\nnew \u2764\ufe0f\nz\n")
	d := start(t, g.Dir, 120, 30)
	d.goTo("    1   x")
	d.press("m", "end", "y")
	if want := "x\r\n\t" + long + "\nnew \u2764\ufe0f\nz\n"; d.clip != want {
		t.Errorf("copied %q", d.clip)
	}
	d.goTo("    1   x")
	d.press("x", "m", "end", "esc", "w")
	if d.clip != "x\r\ny\nz\n" {
		t.Errorf("Esc w copied %q", d.clip)
	}
	d.press("Y")
	if d.clip != "a.go" {
		t.Errorf("copied %q", d.clip)
	}
	d.goTo("    1   x")
	d.press("m", "end", "y")
	if d.clip != "x\r\ny\nz\n" {
		t.Errorf("old side: copied %q", d.clip)
	}
	d.goTo("    1   x")
	d.press("y")
	if d.clip != "x" {
		t.Errorf("one line: copied %q", d.clip)
	}
	d.press("2", "Y")
	if d.clip != id {
		t.Errorf("copied %q", d.clip)
	}
}

func TestEscAndCtrlG(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	d := start(t, g.Dir, 120, 30)
	d.press("end")
	at := d.cur
	d.Key("esc")
	d.has("waiting for a second key")
	d.Key("v")
	if d.cur >= at || d.cur < at-40 {
		t.Errorf("Esc v moved from %d to %d", at, d.cur)
	}
	d.Key("esc")
	d.escN++ // as after two seconds, when the timer ends
	d.escN--
	time.Sleep(escWait + 100*time.Millisecond)
	d.settle()
	d.hasNot("waiting")
	d.press("?")
	d.has("next, previous change")
	d.press("esc")
	d.hasNot("next, previous change", "waiting")
	d.press("2")
	d.press("ctrl+g")
	if d.sideOn || d.Quit {
		t.Error("Ctrl+G does not close only the sidebar")
	}
	was := d.screen()
	d.press("ctrl+g")
	if d.screen() != was || d.Quit {
		t.Error("Ctrl+G with nothing open does something")
	}
	d.Key("alt+<")
	if d.cur != 0 {
		t.Error("Option+< does not go to the start")
	}
	d.Key("esc")
	d.Key("q")
	if !d.Quit {
		t.Error("Esc q does not quit")
	}
}

func TestStagingKeysDoNothing(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one\n")
	g.Commit("one")
	g.Write("a.txt", "two\n")
	d := start(t, g.Dir, 120, 30)
	was := g.Git("status", "--porcelain")
	d.press("space", "backspace", "1", "space", "backspace")
	if s := g.Git("status", "--porcelain"); s != was {
		t.Errorf("%q became %q", was, s)
	}
}

func TestSidebar(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "a\n")
	title := "A title that is much longer than the sidebar is wide when inloop starts"
	g.Commit(title)
	g.Write("a.txt", "b\n")
	g.Write("sub/new.txt", "n\n")
	d := start(t, g.Dir, 200, 30)
	d.has("Unstaged  1 file", "Untracked  1 file", "M a.txt", "? new.txt sub")
	d.press("2")
	d.hasNot(title)
	d.Mouse(d.sideW()-1, 10, "left")
	for x := 40; x < 95; x++ {
		d.Mouse(x, 10, "drag")
	}
	d.Mouse(94, 10, "release")
	d.has(title)
	if d.sideW() != 95 {
		t.Errorf("the width is %d", d.sideW())
	}
	d.press("b", "b")
	if d.sideW() != 95 {
		t.Error("the width is forgotten")
	}
	d.Mouse(d.sideW()-1, 10, "left")
	d.Mouse(199, 10, "drag")
	d.Mouse(199, 10, "release")
	d.screen()
	if d.mainW() != mainMin {
		t.Errorf("the diff has %d columns", d.mainW())
	}
	d.Mouse(d.sideW()-1, 10, "left")
	d.Mouse(0, 10, "drag")
	d.Mouse(0, 10, "release")
	d.screen()
	if d.sideW() != sideMin {
		t.Errorf("the sidebar has %d columns", d.sideW())
	}
	d.has("\u00b7 " + g.Git("rev-parse", "--short", "HEAD")) // never cut
	// Hiding: by the window, and by the user.
	d.Resize(120, 30)
	if d.sideOn {
		t.Error("the sidebar stays at 120 columns")
	}
	d.Resize(200, 30)
	if !d.sideOn {
		t.Error("the sidebar does not come back")
	}
	d.press("b")
	d.Resize(120, 30)
	d.Resize(200, 30)
	if d.sideOn {
		t.Error("the sidebar comes back although the user hid it")
	}
	d.Resize(120, 30)
	d.press("2")
	cols := d.cfg.cols
	d.press("}", "}")
	if d.cfg.cols != cols {
		t.Error("lines wrap differently below the sidebar")
	}
	d.press("enter").has("commit ")
	if d.sideOn {
		t.Error("the sidebar still covers the commit")
	}
}

func TestHighlightDoesNotOpen(t *testing.T) {
	g := testrepo.New(t)
	g.Commits(450)
	d := start(t, g.Dir, 200, 40)
	d.has("number 449")
	d.press("2", "down", "down", "down")
	if d.doc.subject() != "number 449" {
		t.Error("moving opened a commit")
	}
	for range 4 { // older commits load as the end comes near
		d.press("end")
	}
	d.has("number 0")
	d.press("enter").has("This commit changes no files", "number 0")
	d.Mouse(5, 5, "up")
	d.Mouse(5, 5, "left")
	d.settle()
	if d.doc.subject() == "number 0" {
		t.Error("a click did not open a commit")
	}
}

func TestLayouts(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "x\nold "+strings.Repeat("o", 20)+"\ny\n")
	g.Commit("one")
	g.Write("a.txt", "x\nnew "+strings.Repeat("n", 150)+"\ny\n")
	d := start(t, g.Dir, 120, 30)
	d.goTo("    3   y")
	if h := d.here(); strings.Count(h, "    3   y") != 2 {
		t.Errorf("a pair after a wrapped line is not on one row: %q", h)
	}
	d.press("s").hasNot("\u2502")
	d.press("s").has("\u2502")
	d.Resize(90, 30)
	d.hasNot("\u2502")
	d.press("s").has("From 100 columns: unified")
	d.press("s")
	d.Resize(120, 30)
	d.has("\u2502")
	d.Resize(39, 30)
	d.has("Please enlarge")
	d.Resize(40, 10)
	d.has("a.txt")
	d.Resize(5, 2)
	d.screen()
	d.Resize(120, 30)
	d.has("\u2502")
}

func TestLargeFile(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "a\n")
	g.Write("big.txt", strings.Repeat("0123456789abcde\n", 6<<16))
	g.Level()
	d := start(t, g.Dir, 140, 30)
	d.has("Large file: no old version, new 6.0 MB. Enter loads it")
	d.press("c", "c")
	if d.doc.files[1].loaded {
		t.Error("expanding all files loaded it")
	}
	d.press("]", "enter").has("0123456789abcde")
	d.press("r").has("0123456789abcde") // still open after a refresh
}

func TestOpenFile(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(40, "20=twenty"))
	g.Write("gone.txt", "x\n")
	g.Commit("one")
	g.Git("config", "core.editor", "my-editor")
	g.Write("a.txt", "extra\n"+numbered(40, "20=twenty"))
	os.Remove(filepath.Join(g.Dir, "gone.txt"))
	d := start(t, g.Dir, 120, 60)
	d.press("f")
	d.goTo("line 30")
	d.press("esc", "enter")
	for i := 0; i < 200 && d.Edit == nil; i++ {
		time.Sleep(5 * time.Millisecond)
		d.Run()
	}
	if e := d.Edit; e == nil || e.Command != "my-editor" || e.Line != 31 || e.Path != filepath.Join(g.Dir, "a.txt") {
		t.Fatalf("%+v", e)
	}
	d.Edit = nil
	d.press("2", "enter")
	d.goTo("+ twenty")
	d.press("o")
	for i := 0; i < 200 && d.ask == nil; i++ {
		time.Sleep(5 * time.Millisecond)
		d.Run()
	}
	d.has("the line may have moved")
	d.Key("enter")
	if d.Edit == nil || d.Edit.Line != 21 {
		t.Fatalf("%+v", d.Edit)
	}
	d.Edit = nil
	d.goTo("gone.txt")
	d.Key("o")
	for i := 0; i < 200 && d.msg == ""; i++ {
		time.Sleep(5 * time.Millisecond)
		d.Run()
	}
	d.has("not in the working folder")
}

func TestSwitchingEngines(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.go", "package a\n")
	d := start(t, g.Dir, 120, 30)
	was := d.screen()
	d.press("t").has("Colours: TextMate")
	if d.doc.files[0].colours[colour.TextMate] == nil || len(d.saved) != 1 || d.saved[0] != colour.TextMate {
		t.Error("the engine was not used or not saved")
	}
	d.press("home")
	if d.screen() != was {
		t.Error("text moved")
	}
}

func TestMouse(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(100))
	g.Write("b.txt", "b\n")
	g.Commit("one")
	g.Write("a.txt", numbered(100, "50=fifty"))
	g.Write("b.txt", "bb\n")
	d := start(t, g.Dir, 170, 40)
	find := func(s string) int {
		for y, l := range strings.Split(d.screen(), "\n") {
			if i := strings.Index(l, s); i > 60 || i >= 0 && s != "a.txt" {
				return y
			}
		}
		t.Fatalf("%q is not shown:\n%s", s, d.screen())
		return 0
	}
	d.Mouse(60, find("46 unchanged"), "left")
	d.has("26 unchanged")
	y := find("fifty")
	d.Mouse(50, y, "left")
	if d.side != 0 {
		t.Error("the left side is not chosen")
	}
	d.Mouse(140, y, "left")
	d.Mouse(140, y+2, "drag")
	d.Mouse(140, y+2, "release")
	d.Key("y")
	if d.clip != "fifty\nline 51\nline 52\n" {
		t.Errorf("dragging copied %q", d.clip)
	}
	d.Mouse(60, find("b.txt unstaged"), "left")
	d.hasNot("+ bb")
	top := d.top
	d.Mouse(100, 20, "down")
	if d.top != top && d.top != top+3 {
		t.Errorf("scrolled from %d to %d", top, d.top)
	}
	d.Mouse(5, 1, "left")
	d.Mouse(25, 1, "left")
	d.settle()
	d.has("\u00b7 ")
}

// Whatever the user does, the current line stays on the screen, and changes of
// view leave it on its row unless the start or end of the content is near.
//
// It is one test for each seed, so that test/all can run them side by side.
func TestAnything0(t *testing.T) { anything(t, 0) }
func TestAnything1(t *testing.T) { anything(t, 1) }
func TestAnything2(t *testing.T) { anything(t, 2) }
func TestAnything3(t *testing.T) { anything(t, 3) }
func TestAnything4(t *testing.T) { anything(t, 4) }

// markup makes a random Markdown document.
func markup(r *rand.Rand) string {
	var b strings.Builder
	for range r.Intn(30) {
		n := r.Intn(9)
		b.WriteString([]string{
			fmt.Sprintf("## Title %d\n\n", n), "Some *text* with a [link](http://a.b) \nand more of it " + strings.Repeat("words ", n*9) + "\n\n",
			fmt.Sprintf("- item %d\n- other\n  - inner\n\n", n), "| a | b |\n|---|--:|\n| 1 | " + strings.Repeat("wide ", n*6) + "|\n| x | y | z |\n\n",
			"```go\nfunc x() {}\n\n\treturn " + strings.Repeat("long", n*20) + "\n```\n\n", "> quoted\n> \u65e5\u672c \U0001f44d\U0001f3fd\n\n", "\n\n---\n\n<b>\n\n",
			fmt.Sprintf("```mermaid\nflowchart LR\n  a%d[One] -->|go| b[Two]\n```\n\n", n), "[d]: http://x.y\n", "Note[^1]\r\n\r\n[^1]: Foot\r\n\r\n",
		}[r.Intn(10)])
	}
	return b.String()
}

// toName moves to a random name in Go code, if there is one.
func (d *driver) toName(r *rand.Rand) {
	d.settle()
	if d.none() {
		return
	}
	d.side = 1
	for y, n := r.Intn(d.total()), 0; n < d.total(); y, n = (y+1)%d.total(), n+1 {
		d.leap(y)
		if f, v, _ := d.row(y); strings.HasSuffix(f.Path, ".go") && d.newLine(f, v, 1) > 0 {
			d.Key("ctrl+a")
			if s := d.rest(); s != "" && isWord(s[0]) && s[0] < 0x80 {
				return
			}
		}
	}
}

func anything(t *testing.T, seed int64) {
	testrepo.Gopls(t)
	g := testrepo.New(t)
	r := rand.New(rand.NewSource(seed))
	text := func() string {
		var b strings.Builder
		for i := 0; i < r.Intn(120); i++ {
			b.WriteString([]string{"\tif x {", "}", "", strings.Repeat("long ", 60), "\u65e5\u672c \U0001f44d\U0001f3fd " + strings.Repeat("\u2764\ufe0f", r.Intn(90)), fmt.Sprint("n", r.Intn(50))}[r.Intn(6)])
			b.WriteString([]string{"\n", "\n", "\n", "\r\n"}[r.Intn(4)])
		}
		return b.String()
	}
	change := func() {
		for i := range 14 {
			if r.Intn(3) > 0 {
				if i%2 == 0 {
					g.Write(fmt.Sprintf("d%d/f%d.md", i%3, i), markup(r))
					continue
				}
				g.Write(fmt.Sprintf("d%d/f%d.go", i%3, i), text())
			}
		}
	}
	change()
	g.Commit("one")
	change()
	g.Commit("two")
	change()
	var d *driver
	if seed < 4 {
		d = start(t, g.Dir, 160, 30, [][]string{nil, {"HEAD~1"}, {"HEAD~1..HEAD"}, {"HEAD~1"}}[seed]...)
	} else { // the pull requests are commits that the repository already has
		h := testrepo.NewHub(t)
		h.Write("x", "x\n")
		h.Commit("one")
		two, one := h.Pull(2, "Two \u65e5\u672c", g.Git("rev-parse", "HEAD")), h.Pull(1, "One", g.Git("rev-parse", "HEAD~1"))
		two["body"] = strings.Join([]string{about, markup(r), about, markup(r)}, "\n\n")
		two["baseRefOid"], one["baseRefOid"] = one["headRefOid"], one["headRefOid"]
		h.List(two, one)
		d = review(t, g.Dir, 160, 30)
	}
	if seed%2 == 1 {
		d.SetCell(page.Cell{W: 18, H: 34})
	}
	keys := strings.Fields("ctrl+n ctrl+p ctrl+v pgup home end n p ] [ enter c e E f s b { } 1 2 tab t z z m y Y left right right esc f esc b alt+f alt+left ctrl+a ctrl+e ctrl+e x x esc ctrl+g / ctrl+s ctrl+r n i f ? r o 1 enter down down up v v v v s T T 3 3 w w W d u , . backspace")
	kept, edges, seen, trail := 0, 0, 0, 0
	steps := 6000
	if race {
		steps = 2500 // slow with the detector. "make test" does them all
	}
	i := 0
	check := func(row int, before *document) { // after a change of view
		t.Helper()
		if d.none() || d.doc != before {
			return
		}
		lo, _ := d.window()
		if d.cur-d.top == row {
			kept++
		} else if d.top == lo || d.top == d.limit() || row >= d.body() {
			edges++
		} else {
			t.Fatalf("step %d: row %d became %d", i, row, d.cur-d.top)
		}
	}
	for ; i < steps; i++ {
		if r.Intn(60) == 0 {
			change()
			if r.Intn(2) == 0 {
				g.Try("add", "d1")
			}
		}
		if r.Intn(40) == 0 {
			d.goAnywhere(r)
		}
		if r.Intn(40) == 0 {
			d.filterAnywhere(r)
		}
		row, view, before := d.cur-d.top, false, d.doc
		searching := d.Typing()
		switch r.Intn(13) {
		case 12:
			if d.Key("ctrl+g"); r.Intn(3) > 0 { // to a name
				if d.sideFocus {
					d.Key("tab")
				}
				d.toName(r)
			}
			d.Key("ctrl+c")
			d.Key([]string{"d", "r", "r", "<", ">", ",", ",", "/", "n", "esc"}[r.Intn(10)])
			if r.Intn(3) > 0 { // otherwise the next key often comes before the answer
				d.until("an answer", func() bool { return d.seeking == "" || d.Typing() })
			}
			if d.doc.still {
				trail++
			}
		case 0:
			d.Resize([]int{39, 60, 99, 100, 120, 150, 200}[r.Intn(7)], d.H)
			view = true
		case 1:
			d.Resize(d.W, []int{9, 10, 24, 50}[r.Intn(4)])
		case 2:
			d.Mouse(r.Intn(d.W), r.Intn(d.H), []string{"left", "drag", "release", "up", "down"}[r.Intn(5)])
		case 3:
			// One task at a time, because the first may lead to an edge, and the
			// next away from it.
			for n := d.waiting(); n > 0; n-- {
				row, before, searching := d.cur-d.top, d.doc, d.Typing() || d.seeking != "" || d.goal != nil
				d.runOne()
				if !searching {
					check(row, before)
				}
			}
		default:
			k := keys[r.Intn(len(keys))]
			view = !searching && !d.esc && !d.sideFocus && d.ask == nil && !d.help && strings.Contains(" f s b t { } v ", " "+k+" ")
			d.Key(k)
		}
		d.Quit, d.Edit = false, nil
		d.Frame()
		if d.none() {
			continue
		}
		if lo, hi := d.window(); d.top < lo || d.cur < d.top || d.cur >= d.top+d.body() || d.cur >= hi {
			t.Fatalf("step %d: line %d is not on the screen, which starts at %d", i, d.cur, d.top)
		}
		if f := d.Frame(); f.CurX >= 0 {
			u, ok := d.under()
			off, _ := u.at(d.col)
			if !ok || f.CurY != d.cur-d.top+d.y0() || f.CurX < d.mainX() || f.CurX >= d.W-1 {
				t.Fatalf("step %d: the cursor is at %d, %d", i, f.CurX, f.CurY)
			}
			if s := u.t.Line(u.l)[off:]; s != "" && s[0] > ' ' && s[0] < 0x7f && (len(s) == 1 || s[1] < 0x80) && f.C[f.CurY*f.W+f.CurX].S != s[:1] {
				t.Fatalf("step %d: the cursor is on %q, before %.20q", i, f.C[f.CurY*f.W+f.CurX].S, s)
			}
			seen++
		}
		if view {
			check(row, before)
		}
	}
	if seen < steps/50 {
		t.Errorf("only %d steps showed the cursor", seen)
	}
	if trail == 0 {
		t.Error("no name led anywhere")
	}
	t.Log(kept, "changes of view kept the row,", edges, "were next to an edge. Names led away", trail, "times")
}
