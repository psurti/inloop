package view

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// watcher is inloop watching a folder. Time passes only when a test calls tick.
type watcher struct {
	*driver
	plans []func()
	waits []time.Duration
}

func watch(t testing.TB, dir string, w, h int, elsewhere bool) *watcher {
	t.Helper()
	d := glance(t, dir, w, h, elsewhere)
	d.settle()
	if len(d.plans) != 1 {
		t.Fatalf("%d looks are planned", len(d.plans))
	}
	return d
}

func glance(t testing.TB, dir string, w, h int, elsewhere bool) *watcher {
	t.Helper()
	r, err := git.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	d := &watcher{driver: &driver{t: t}}
	d.App = New(r, colour.TreeSitter, Hooks{
		Copy:      func(s string) error { d.clip = s; return nil },
		Helper:    page.NewHelper(context.Background()),
		Support:   support(t),
		Trees:     filepath.Join(support(t), "trees"),
		Watch:     true,
		Elsewhere: elsewhere,
	})
	d.later = func(w time.Duration, fn func()) { d.plans, d.waits = append(d.plans, fn), append(d.waits, w) }
	t.Cleanup(func() { d.Close(); close(d.paint) })
	d.Resize(w, h)
	d.Start()
	return d
}

// begin starts the next look, which must be the only one.
func (d *watcher) begin() {
	d.t.Helper()
	if len(d.plans) != 1 {
		d.t.Fatalf("%d looks are planned", len(d.plans))
	}
	fn := d.plans[0]
	d.plans = nil
	fn()
}

func (d *watcher) tick() *watcher {
	d.t.Helper()
	d.begin()
	d.settle()
	if len(d.plans) != 1 {
		d.t.Fatalf("after a look, %d are planned", len(d.plans))
	}
	return d
}

// until runs the loop up to a moment within a refresh.
func (d *watcher) until(ok func() bool) {
	d.t.Helper()
	for end := time.Now().Add(patience); !ok(); time.Sleep(time.Millisecond / 10) {
		if time.Now().After(end) {
			d.t.Fatal("this moment does not come")
		}
		if d.waiting() > 0 {
			d.runOne()
		}
	}
}

func TestWatch(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Write("b.txt", "b\n")
	g.Commit("one")
	g.Write("a.txt", numbered(60, "30=thirty"))
	g.Write("z.txt", strings.Repeat("z\n", 60)) // so that there is room to scroll
	d := watch(t, g.Dir, 120, 30, false)
	d.has("Watching", "thirty")
	d.goTo("thirty")
	row, doc := d.cur-d.top, d.doc
	d.msg = "Copied"
	if d.tick(); d.doc != doc || d.waits[len(d.waits)-1] < time.Second {
		t.Error("refreshed without a change, or too soon", d.waits)
	}
	g.Write("a.txt", "new\nnew too\n"+numbered(60, "30=thirty", "31=thirty-one"))
	d.tick().has("thirty-one", "+4 -2", "Copied")
	if !strings.Contains(d.here(), "thirty") || !strings.Contains(d.here(), "32 +") || d.cur-d.top != row {
		t.Errorf("now at %q, row %d", d.here(), d.cur-d.top)
	}
	g.Git("add", "a.txt")
	d.tick().has("a.txt staged")
	d.press("r").has("Refreshed")
	g.Commit("two")
	d.tick().has("No uncommitted changes. They will appear here", "Refreshed")
	d.press("2").has("two")
	g.Commit("three")
	d.tick().has("three")
	d.took = time.Minute
	if d.watchSoon(); d.waits[len(d.waits)-1] != 5*time.Minute {
		t.Error("a slow repository is asked again after", d.waits[len(d.waits)-1])
	}
}

// Watching starts with the changes, even without any.
func TestWatchFromNothing(t *testing.T) {
	g := testrepo.New(t)
	d := watch(t, g.Dir, 170, 30, false)
	d.has("No uncommitted changes. They will appear here")
	g.Write("a.txt", "one\n")
	d.tick().has("a.txt untracked", "one")
	g.Commit("one")
	d.tick().has("No uncommitted changes. They")
	g.Write("a.txt", "two\n")
	d.tick().has("two", "+1 -1")
}

// A refresh waits while it would take something away.
func TestWatchWaits(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Commit("one")
	for name, x := range map[string]struct{ begin, end func(d *watcher) }{
		"search":    {func(d *watcher) { d.press("/", "l") }, func(d *watcher) { d.press("ctrl+g") }},
		"line":      {func(d *watcher) { d.press(":", "3") }, func(d *watcher) { d.press("ctrl+g") }},
		"selection": {func(d *watcher) { d.press("m", "down") }, func(d *watcher) { d.press("ctrl+g") }},
		"panel":     {func(d *watcher) { d.press("home", "down", "down", "down", "B") }, func(d *watcher) { d.press("ctrl+g") }},
		"Ctrl+C":    {func(d *watcher) { d.press("ctrl+c") }, func(d *watcher) { d.press("ctrl+g") }},
		"Esc":       {func(d *watcher) { d.press("esc") }, func(d *watcher) { d.press("ctrl+g") }},
		"question":  {func(d *watcher) { d.ask = &prompt{text: "Sure?"} }, func(d *watcher) { d.press("esc") }},
		"mouse":     {func(d *watcher) { d.Mouse(60, 8, "left") }, func(d *watcher) { d.Mouse(60, 8, "release") }},
		"edge":      {func(d *watcher) { d.dragging = true }, func(d *watcher) { d.Mouse(60, 8, "release") }},
		"conflict":  {func(d *watcher) { d.busy = "Opening the conflict" }, func(d *watcher) { d.busy = "" }},
	} {
		t.Run(name, func(t *testing.T) {
			g.Write("a.txt", numbered(60, "30=thirty"))
			d := watch(t, g.Dir, 120, 30, false)
			x.begin(d)
			if !d.engaged() {
				t.Fatal("inloop would refresh now")
			}
			doc := d.doc
			g.Write("a.txt", numbered(60, "30=thirty", "31=later"))
			d.begin() // a question leaves inloop busy, so this does not settle
			for d.Run(); d.running.Load() > 0 || d.waiting() > 0; d.Run() {
				time.Sleep(time.Millisecond)
			}
			if d.doc != doc || !d.engaged() {
				t.Error("refreshed meanwhile")
			}
			x.end(d)
			d.tick().has("later")
		})
	}
}

// What the user begins during a refresh is kept, and the change comes later.
func TestWatchGivesWay(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Commit("one")
	g.Write("a.txt", numbered(60, "30=thirty"))
	d := watch(t, g.Dir, 120, 30, false)
	doc := d.doc
	g.Write("a.txt", numbered(60, "30=thirty", "31=later"))
	d.begin()
	d.until(func() bool { return d.refreshing })
	d.Key("m")
	d.settle()
	if d.pick == nil || d.doc != doc {
		t.Error("the selection is gone")
	}
	d.press("ctrl+g")
	d.tick().has("later")

	// Pressing r during a refresh still says when it is done.
	g.Write("a.txt", numbered(60, "30=thirty", "31=again"))
	d.begin()
	d.until(func() bool { return d.refreshing })
	d.press("r").has("again", "Refreshed")
	if len(d.plans) != 1 {
		t.Errorf("%d looks are planned", len(d.plans))
	}
}

// No edit is lost, also one during a refresh.
func TestWatchMissesNothing(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Commit("one")
	d := watch(t, g.Dir, 120, 30, false)
	g.Write("a.txt", numbered(60, "30=thirty"))
	d.begin()
	d.until(func() bool { return d.refreshing })
	d.until(func() bool { return d.waiting() > 0 || !d.refreshing })
	g.Write("a.txt", numbered(60, "30=thirty", "31=meanwhile"))
	d.settle()
	d.tick().has("meanwhile")
}

func TestWatchFailures(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "a\n")
	g.Commit("one")
	g.Write("a.txt", "b\n")
	head := filepath.Join(g.Dir, ".git", "HEAD")
	hide := func() {
		if err := os.Rename(head, head+".away"); err != nil {
			t.Fatal(err)
		}
	}
	back := func() {
		if err := os.Rename(head+".away", head); err != nil {
			t.Fatal(err)
		}
	}
	d := watch(t, g.Dir, 120, 30, false)
	hide()
	d.tick().has("git status: ", "+1 -1") // what was there stays
	d.press("down")
	d.tick().hasNot("git status: ") // it is said once
	back()
	d.tick()
	hide()
	d.tick().has("git status: ")
	back()
	d.tick().hasNot("git status: ")

	// The look succeeds, and the refresh after it fails.
	g.Write("a.txt", "c\n")
	d.begin()
	d.until(func() bool { return d.waiting() > 0 })
	hide()
	d.settle()
	d.has("git status: ")
	back()
	d.tick().has("+ c")
	d.hasNot("git status: ")

	// The first reading fails.
	hideAll := filepath.Join(g.Dir, ".git")
	r := glanceBroken(t, g, func() { os.Rename(hideAll, hideAll+".away") })
	os.Rename(hideAll+".away", hideAll)
	r.tick().has("a.txt", "+ c")
}

// glanceBroken starts inloop on a repository that breaks after it was found.
func glanceBroken(t *testing.T, g *testrepo.Repo, breaks func()) *watcher {
	t.Helper()
	r, err := git.Open(context.Background(), g.Dir)
	if err != nil {
		t.Fatal(err)
	}
	breaks()
	d := &watcher{driver: &driver{t: t}}
	d.App = New(r, colour.TreeSitter, Hooks{Helper: page.NewHelper(context.Background()), Support: support(t), Watch: true})
	d.later = func(w time.Duration, fn func()) { d.plans = append(d.plans, fn) }
	t.Cleanup(func() { d.Close(); close(d.paint) })
	d.Resize(120, 30)
	d.Start()
	d.until(func() bool { return len(d.plans) > 0 })
	d.has("git status: ")
	return d
}

// The highlight of the sidebar stays on its file when others come and go.
func TestWatchKeepsTheHighlight(t *testing.T) {
	g := testrepo.New(t)
	for _, n := range []string{"b", "c", "d", "e"} {
		g.Write(n+".txt", n+"\n")
	}
	g.Commit("one")
	for _, n := range []string{"c", "d", "e"} {
		g.Write(n+".txt", "new\n")
	}
	g.Level()
	d := watch(t, g.Dir, 170, 30, false)
	d.press("tab", "home", "down")
	at := func(want string) {
		t.Helper()
		if f := d.chosen(); !d.sideFocus || f == nil || f.Path != want {
			t.Errorf("not at %s, but %+v", want, f)
		}
	}
	at("d.txt")
	g.Write("b.txt", "new\n")
	d.tick()
	at("d.txt")
	g.Git("add", "e.txt") // it moves to a group below
	d.tick()
	at("d.txt")
	g.Git("add", "d.txt")
	d.tick()
	at("d.txt")
	g.Git("reset", "-q")
	g.Git("checkout", "d.txt")
	d.tick()
	at("e.txt")
	g.Commit("two")
	d.tick()
	if d.chosen() != nil {
		t.Error("something is highlighted in an empty list")
	}
	g.Write("a.txt", "new\n")
	d.tick()
	at("a.txt")
}

// Lines that the reader opened stay open when the file changes elsewhere.
func TestWatchKeepsLinesOpen(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	g.Commit("one")
	g.Write("a.txt", numbered(200, "100=hundred"))
	g.Write("z.txt", strings.Repeat("z\n", 60)) // so that there is room to scroll
	d := watch(t, g.Dir, 120, 40, false)
	d.press(":").typed("50")
	d.press("enter")
	line := d.here()
	if !strings.Contains(line, " 50 ") {
		t.Fatalf("at %q", line)
	}
	d.goTo("hundred")
	d.press("e") // 20 more below
	d.goTo("line 115")
	row, below := d.cur-d.top, "line 120"
	d.has(below)
	for i, c := range [][]string{{"100=hundred", "190=far"}, {"100=hundred", "110=near"}, {"110=near"}, {"100=again", "190=far"}} {
		g.Write("a.txt", numbered(200, c...))
		d.tick().has(below)
		if !strings.Contains(d.here(), "line 115") || d.cur-d.top != row && d.top > 0 {
			t.Errorf("%d: at %q, row %d and not %d", i, d.here(), d.cur-d.top, row)
		}
		row = d.cur - d.top // less if there is too little above it
	}
	d.hasNot("line 135")
	if n := len(d.doc.files[0].visits); n > 25 {
		t.Errorf("%d lines are open", n)
	}
	d.goTo("line 50")
}

// Before a server reads a repository that the user is not in, inloop asks once.
func TestWatchAsksForConsent(t *testing.T) {
	testrepo.Gopls(t)
	g := testrepo.New(t)
	g.Write("go.mod", "module example.com/app\n\ngo 1.21\n")
	g.Write("lib.go", "package app\n\nfunc Load() int { return 1 }\n")
	g.Commit("one")
	g.Write("main.go", "package app\n\nfunc Start() { Load() }\n")
	g.Commit("two")
	g.Write("main.go", "package app\n\nfunc Start() { Load() }\n\nfunc More() { Load() }\n")
	const question = "Start gopls? Enter: yes, Esc: no. It may run code from "

	d := watch(t, g.Dir, 120, 30, true)
	d.put("func More", "Load").press("d").has(question)
	d.press("esc").hasNot("Asking")
	d.press("d").has(question)
	d.press("enter").has("func Load")
	d.press("backspace", "b", "2", "enter").has("commit ")
	d.put("func Start", "Load").press("d").hasNot(question)
	d.has("func Load")

	t.Chdir(g.Dir)
	d = watch(t, g.Dir, 120, 30, true)
	d.put("func More", "Load").press("d").hasNot(question)
	d.has("func Load")
}

// Without watch, inloop never looks.
func TestNoWatch(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "a\n")
	g.Commit("one")
	d := begin(t, g.Dir, 120, 30)
	d.later = func(time.Duration, func()) { t.Error("a look is planned") }
	d.settle()
	d.press("r").has("commit ", "Refreshed")
	d.hasNot("Watching")
}

// opens lists the opened lines of a file, by their new numbers.
func (d *watcher) opens(name string) (out []int) {
	d.t.Helper()
	for i, f := range d.doc.files {
		if f.Path != name {
			continue
		}
		for _, r := range d.lay[i].rows {
			if r.kind == kCode && !r.change {
				out = append(out, f.text.Number(r.unit, 1))
			}
		}
		return out
	}
	d.t.Fatal(name, "is not listed")
	return nil
}

func holds(got []int, want ...int) bool {
	for _, n := range want {
		if !slices.Contains(got, n) {
			return false
		}
	}
	return true
}

// What the user opened or collapsed stays so off the screen, and after staging.
func TestWatchKeepsOtherFiles(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	g.Write("b.txt", numbered(200))
	g.Write("c.txt", numbered(200))
	g.Commit("one")
	g.Write("a.txt", numbered(200, "100=hundred"))
	g.Write("c.txt", numbered(200, "100=hundred"))
	g.Write("z.txt", strings.Repeat("z\n", 300))
	g.Level()
	d := watch(t, g.Dir, 120, 30, false)
	d.goTo("hundred")
	d.press("e")
	if !holds(d.opens("a.txt"), 104, 123) {
		t.Fatal(d.opens("a.txt"))
	}
	check := func(what string, by int) {
		t.Helper()
		d.tick()
		if got := d.opens("a.txt"); !holds(got, 104+by, 123+by) || len(got) > 40 {
			t.Errorf("%s: open are %v", what, got)
		}
	}
	d.press("end")
	g.Write("b.txt", numbered(200, "5=five"))
	check("another file changes", 0)
	g.Write("a.txt", "new\n"+numbered(200, "100=hundred"))
	check("the file changes off the screen", 1)
	g.Git("add", "a.txt")
	check("staging", 1)
	g.Git("reset", "-q")
	check("unstaging", 1)

	// Two refreshes before the text of the file is there.
	i := slices.IndexFunc(d.doc.files, func(f *file) bool { return f.Path == "a.txt" })
	old := d.doc.files[i]
	mid, last := newFile(old.File), newFile(old.File)
	mid.inherit(old)
	last.inherit(mid)
	last.take(git.Loaded{Text: old.text})
	if last.before != nil || len(last.visits)+len(last.expand) == 0 {
		t.Error("lines are lost when two refreshes follow each other")
	}

	d.press("home", "]")
	for d.doc.files[d.fileAt()].Path != "c.txt" {
		d.press("]")
	}
	d.press("enter")
	for _, do := range [][]string{{"add", "c.txt"}, {"reset", "-q"}} {
		g.Git(do...)
		d.tick()
		for _, f := range d.doc.files {
			if f.collapsed != (f.Path == "c.txt") {
				t.Errorf("after git %v, %s is collapsed: %v", do, f.Path, f.collapsed)
			}
		}
	}
}

func (d *watcher) fileAt() int {
	i, _, _ := d.locate(d.cur)
	return i
}

func TestWatchKeepsLinesOpenEverywhere(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	g.Write("n.md", numbered(200))
	g.Commit("one")
	for _, unified := range []bool{false, true} {
		for _, name := range []string{"a.txt", "n.md"} {
			g.Git("checkout", "-q", ".")
			g.Write(name, numbered(200, "100=hundred"))
			d := watch(t, g.Dir, 120, 40, false)
			if d.cfg.split == unified {
				d.press("s")
			}
			if name == "n.md" {
				d.press("v") // from the page to the diff
			}
			d.press("home", "down", "down") // in the first gap
			if _, r, _ := d.row(d.cur); r.kind != kGap {
				d.press("up")
			}
			d.press("e").goTo("hundred")
			d.press("e", "E")
			d.press("end")
			if _, r, _ := d.row(d.cur); r.kind == kGap {
				d.press("E")
			}
			want := []int{1, 20, 77, 96, 104, 123, 181, 200}
			if got := d.opens(name); !holds(got, want...) {
				t.Fatalf("%s, unified %v: %v", name, unified, got)
			}
			before := d.opens(name)
			g.Write(name, numbered(200, "100=hundred", "50=fifty"))
			d.tick()
			if got := d.opens(name); !holds(got, before...) || holds(got, 60) {
				t.Errorf("%s, unified %v: %v became %v", name, unified, before, got)
			}
			// The only change is undone, and another made. The reader's line stays.
			d.goTo("line 110")
			g.Write(name, numbered(200, "20=twenty"))
			if d.tick(); !strings.Contains(d.here(), "line 110") {
				t.Errorf("%s, unified %v: now at %q", name, unified, d.here())
			}
		}
	}
}

// A line next to a change stays visible when that change is undone.
func TestWatchKeepsTheLineVisible(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	g.Commit("one")
	g.Write("a.txt", numbered(200, "100=hundred", "150=far"))
	d := watch(t, g.Dir, 120, 40, false)
	d.goTo("line 102")
	g.Write("a.txt", numbered(200, "150=far"))
	if d.tick(); !strings.Contains(d.here(), "line 102") {
		t.Errorf("now at %q", d.here())
	}
}

func TestWatchKeepsLinesOpenInConflicts(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("a.txt", numbered(100), numbered(100, "50=ours"), numbered(100, "50=theirs"))
	d := watch(t, g.Dir, 120, 40, false)
	d.goTo("theirs")
	d.press("e").has("line 70")
	d.goTo("line 65")
	b, err := os.ReadFile(filepath.Join(g.Dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	g.Write("a.txt", strings.Replace(string(b), "line 5\n", "line 5\nnew\n", 1))
	d.tick().has("line 70")
	if !strings.Contains(d.here(), "line 65") {
		t.Errorf("now at %q", d.here())
	}
}

// A refresh gives way at its last moment too, when it has loaded the files.
func TestWatchGivesWayLate(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Commit("one")
	g.Write("a.txt", numbered(60, "30=thirty"))
	for _, asked := range []bool{false, true} { // whether r is pressed meanwhile
		d := watch(t, g.Dir, 120, 30, false)
		doc, state := d.doc, d.state
		g.Write("a.txt", numbered(60, "30=thirty", "31="+map[bool]string{false: "later", true: "asked"}[asked]))
		d.begin()
		d.until(func() bool { return d.refreshing })
		// The answer with the list has come, and the swap now loads the file.
		for end := time.Now().Add(patience); d.waiting() == 0; time.Sleep(time.Millisecond / 10) {
			if time.Now().After(end) {
				t.Fatal("no answer")
			}
		}
		d.runOne()
		if !d.quiet || d.state != state {
			t.Fatal("the refresh is not loading files")
		}
		if asked {
			d.Key("r")
		}
		d.Key("m")
		if !asked {
			d.settle()
			if d.pick == nil || d.doc != doc {
				t.Error("the selection is gone")
			}
			d.press("ctrl+g")
			d.tick().has("later")
			continue
		}
		d.settle() // what the user asked for comes anyway
		d.has("asked")
		if len(d.plans) != 1 {
			t.Errorf("%d looks are planned", len(d.plans))
		}
	}
}

// Older commits can be asked for at any moment of a refresh.
func TestWatchKeepsTheHistory(t *testing.T) {
	g := testrepo.New(t)
	g.Commits(700)
	g.Git("reset", "-q", "--hard")
	d := watch(t, g.Dir, 170, 30, false)
	d.press("2")
	g.Commit("first")
	d.begin()
	d.until(func() bool { return d.refreshing })
	d.Key("end")
	d.settle()
	if len(d.entries) != 2*logPage || d.logged {
		t.Errorf("%d commits, all: %v", len(d.entries), d.logged)
	}

	// They are on their way when the user refreshes.
	d.Key("end")
	if !d.logging {
		t.Fatal("no older commits were asked for")
	}
	g.Commit("second")
	d.Key("r")
	d.settle()
	d.press("end")
	d.press("end").press("end").press("end")
	if len(d.entries) != 702 || !d.logged {
		t.Errorf("%d commits, all: %v", len(d.entries), d.logged)
	}
	for i, e := range d.entries[2:] {
		if e.Title != fmt.Sprint("number ", 699-i) {
			t.Fatalf("%d is %q", i, e.Title)
		}
	}
	d.Key("home")
	d.logging = true // while more are read, no look begins
	d.begin()
	d.Run()
	if d.running.Load() > 0 || len(d.plans) != 1 {
		t.Error("a look began")
	}
	d.logging = false
}

// toLoading runs a refresh up to where it reads the files on the screen.
func (d *watcher) toLoading() {
	d.t.Helper()
	d.begin()
	d.until(func() bool { return d.refreshing })
	for end := time.Now().Add(patience); d.waiting() == 0; time.Sleep(time.Millisecond / 10) {
		if time.Now().After(end) {
			d.t.Fatal("no answer")
		}
	}
}

// A file can be staged after a refresh has listed it, and before it is read.
func TestWatchWhileStaging(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Commit("one")
	g.Write("a.txt", numbered(60, "30=thirty"))
	d := watch(t, g.Dir, 120, 30, false)
	d.goTo("thirty")
	at, doc := d.here(), d.doc
	g.Write("a.txt", numbered(60, "30=thirty", "31=later"))
	d.toLoading()
	g.Git("add", "a.txt")
	d.settle()
	if d.here() != at || d.doc != doc || len(d.plans) != 1 {
		t.Errorf("at %q, %d looks are planned", d.here(), len(d.plans))
	}
	d.hasNot("Could not load")
	d.tick().has("a.txt staged", "later")
	if d.here() != at || d.misses != 0 {
		t.Errorf("then at %q after %d misses", d.here(), d.misses)
	}

	// If it happens each time, the refresh is not dropped for ever.
	for i := range 4 {
		g.Git("reset", "-q")
		g.Write("a.txt", numbered(60, "30=thirty", fmt.Sprint("31=again", i)))
		d.toLoading()
		g.Git("add", "a.txt")
		d.settle()
		if shown := strings.Contains(d.screen(), "Could not load"); shown != (i == 3) {
			t.Errorf("%d: the error is shown: %v", i, shown)
		}
	}
	d.tick().has("again3")
}

// A file that cannot be read any more does not hold back the others.
func TestWatchUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	g := testrepo.New(t)
	g.Commit("one")
	g.Write("a.txt", "a\n")
	g.Write("b.txt", "b\n")
	d := watch(t, g.Dir, 120, 30, false)
	if err := os.Chmod(filepath.Join(g.Dir, "a.txt"), 0); err != nil {
		t.Fatal(err)
	}
	d.tick().hasNot("Could not load")
	d.tick().has("Could not load") // nothing has changed since
	g.Write("b.txt", "more\n")
	d.tick().has("more")
}

// Collapsed files stay so while a commit is on the screen.
func TestWatchKeepsCollapsed(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(60))
	g.Write("b.txt", "b\n")
	g.Commit("one")
	g.Write("a.txt", numbered(60, "30=thirty"))
	d := watch(t, g.Dir, 170, 30, false)
	d.press("home", "enter").hasNot("thirty")
	d.press("2", "enter").has("commit ")
	g.Write("b.txt", "bb\n")
	d.tick()
	g.Git("add", "a.txt")
	d.tick()
	d.press("1", "enter").has("a.txt staged", "bb")
	d.hasNot("thirty")
	for _, f := range d.changes.files {
		if f.collapsed != (f.Path == "a.txt") {
			t.Errorf("%s is collapsed: %v", f.Path, f.collapsed)
		}
	}
}

// A file that is edited moves to the top of its group, and the reader stays.
func TestWatchMovesTheNewest(t *testing.T) {
	g := testrepo.New(t)
	names := []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"}
	text := func(n, more string) string {
		var s strings.Builder
		for i := range 60 {
			fmt.Fprintf(&s, "%s line %d\n", n, i)
		}
		return s.String() + more
	}
	for i, n := range names {
		g.Write(n, text(n, ""))
		g.Age(n, 10+i)
	}
	d := watch(t, g.Dir, 170, 30, false)
	d.goTo("c.txt line 30")
	row := d.cur - d.top
	stays := func(what, want string) {
		t.Helper()
		if !strings.Contains(d.here(), "c.txt line 30") {
			t.Errorf("%s: now at %q", what, d.here())
		}
		if f := d.chosen(); f == nil || f.Path != "c.txt" {
			t.Errorf("%s: %+v is highlighted", what, f)
		}
		if got := d.doc.files[0].Path; got != want {
			t.Errorf("%s: %s is first, not %s", what, got, want)
		}
	}
	stays("at first", "a.txt")
	g.Write("e.txt", text("e.txt", "more\n"))
	d.tick()
	stays("a file below is edited", "e.txt")
	if d.cur-d.top != row {
		t.Errorf("the line moved from row %d to %d", row, d.cur-d.top)
	}
	g.Write("c.txt", text("c.txt", "more\n"))
	d.tick()
	stays("the reader's file is edited", "c.txt")
	if d.cur < d.top || d.cur >= d.top+d.body() {
		t.Error("the line is off the screen")
	}
}

// From the top of a long list, newly edited files stay visible.
func TestWatchShowsTheNewest(t *testing.T) {
	g := testrepo.New(t)
	for i := range 60 {
		g.Write(fmt.Sprintf("f%02d.txt", i), "x\n")
	}
	g.Git("add", "-A")
	g.Write("mine.txt", "x\n")
	g.Git("add", "-N", "mine.txt")
	g.Level()
	d := watch(t, g.Dir, 170, 20, false)
	d.press("tab", "home")
	for i, n := range []string{"f40.txt", "f50.txt"} {
		g.Write(n, "edited\n")
		d.tick()
		if f := d.chosen(); f == nil || f.Path != "mine.txt" || d.sel[tabChanges] != i+2 {
			t.Errorf("%+v is highlighted, at %d", f, d.sel[tabChanges])
		}
		if d.from[tabChanges] != 0 || !strings.Contains(d.line(2), "Unstaged") || !strings.Contains(d.line(3), n) {
			t.Errorf("%s is not at the top of the list:\n%s", n, d.screen())
		}
	}
	d.press("end") // from further down, the highlight keeps its row
	row, f := d.sel[tabChanges]-d.from[tabChanges], d.chosen().Path
	g.Write("f20.txt", "edited\n")
	d.tick()
	if d.chosen().Path != f || d.sel[tabChanges]-d.from[tabChanges] != row {
		t.Errorf("%s moved from row %d to %d", f, row, d.sel[tabChanges]-d.from[tabChanges])
	}
}
