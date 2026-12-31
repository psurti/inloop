package view

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// at makes a file's header the current line.
func (d *driver) at(path string) *file {
	d.t.Helper()
	for i, f := range d.doc.files {
		if f.Path == path {
			d.rowTo(i)
			return f
		}
	}
	d.t.Fatalf("%s is not listed", path)
	return nil
}

// Markdown starts as a page in changes, commits and comparisons.
func TestPagesFirst(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "# not Markdown\n")
	g.Write("b.md", "# One\n")
	g.Write("gone.MARKDOWN", "# Gone\n")
	g.Commit("one")
	g.Write("a.txt", "# still not Markdown\n")
	g.Write("b.md", "# Two\n")
	g.Git("rm", "-q", "gone.MARKDOWN")
	g.Write("new.md", "# New\n")
	check := func(name string, d *driver) {
		t.Helper()
		d.has("# still not Markdown", "+  Two", "-  Gone", "+  New")
		d.hasNot("# Two", "# Gone", "# New")
		if d.msg != "" {
			t.Errorf("%s: %q", name, d.msg)
		}
	}
	check("changes", start(t, g.Dir, 120, 40))
	g.Commit("two")
	check("commit", start(t, g.Dir, 120, 40))
	check("comparison", start(t, g.Dir, 120, 40, "HEAD~1..HEAD"))
}

// The source is not shown before the page.
func TestSourceIsNotShownFirst(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", "# Two\n")
	d := begin(t, g.Dir, 120, 30)
	for d.Run(); !d.idle(); d.Run() {
		d.hasNot("# Two")
	}
	d.has("Two", "Diff [Page]")
}

// A refresh keeps what the reader chose, for each file.
func TestRefreshKeepsTheSource(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", "# Bee\n")
	g.Write("c.md", "# Sea\n")
	d := start(t, g.Dir, 120, 30)
	d.at("b.md")
	d.press("v").has("# Bee", "+  Sea")
	g.Write("b.md", "# Bees\n")
	g.Write("c.md", "# Seas\n")
	d.press("r").has("# Bees", "+  Seas")
	d.hasNot("# Seas")
	d.press("v").has("+  Bees")
}

func TestCollapsedPage(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", "# Bee\n")
	d := start(t, g.Dir, 120, 30)
	d.press("enter").hasNot("Bee")
	d.press("v").has("+  Bee")
	d.press("v").has("# Bee")
	d.press("enter", "v").has("+  Bee")
}

// A large file becomes a page when Enter loads it. Until then, and for a file
// that cannot be one, a refresh has nothing to complain about.
func TestLargeAndBinaryMarkdown(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", "a\x00b")
	// Code is quick to read, also for a slow computer with the race detector.
	g.Write("big.md", "# Big\n\n```\n"+strings.Repeat(strings.Repeat("words ", 200)+"\n", 4500)+"```\n")
	d := start(t, g.Dir, 120, 30)
	d.press("r")
	if d.msg != "Refreshed" {
		t.Error(d.msg)
	}
	d.at("b.md")
	d.press("v").has("A binary file cannot be shown as a page")
	d.press("s").has("Layout: unified")
	f := d.at("big.md")
	d.press("v").has("This is a large file. Enter loads it")
	d.press("enter")
	if !f.md.paged || !f.ready(false) {
		t.Fatalf("no page: %s", d.screen())
	}
	d.has("+  Big")
}

// Pages that are not ready count as loading in a search, and only a few are
// read at once.
func TestManyPages(t *testing.T) {
	g := testrepo.New(t)
	const n = 30
	for i := range n {
		g.Write(fmt.Sprintf("f%02d.md", i), fmt.Sprintf("# Title %d\n", i))
	}
	d := begin(t, g.Dir, 120, 30)
	most, waited := 0, false
	for d.Run(); !d.idle(); d.Run() {
		most = max(most, d.pageReads)
		if !d.searching && len(d.doc.files) == n && d.doc.files[0].hasText() {
			d.Key("/")
			d.Key("t")
		}
		waited = waited || d.searching && d.pending > 0
	}
	if most == 0 || most > mostReads {
		t.Errorf("%d were read at once", most)
	}
	if !waited {
		t.Error("the search never waited")
	}
	if d.pageReads != 0 || d.pending != 0 || d.hits < n {
		t.Errorf("%d are being read, %d are pending, %d matches", d.pageReads, d.pending, d.hits)
	}
}

// If a page cannot be made, the diff comes instead and says why.
func TestFirstPageCannotBeMade(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", "# Bee\n")
	d := begin(t, g.Dir, 120, 30)
	gone, stop := context.WithCancel(context.Background())
	stop()
	d.helper = page.NewHelper(gone)
	d.settle()
	d.has("# Bee", "[Diff] Page", "The page of b.md could not be made")
}

// long is Markdown with n paragraphs, of which some differ.
func long(n int, changes ...string) string {
	return "# Long\n\n" + strings.ReplaceAll(numbered(n, changes...), "\n", "\n\n")
}

// Staging a file keeps what the reader chose, and the line.
func TestStagingKeepsPageAndDiff(t *testing.T) {
	for _, diff := range []bool{false, true} {
		g := testrepo.New(t)
		g.Write("b.md", long(60))
		g.Commit("one")
		g.Write("b.md", long(60, "20=twenty", "40=forty"))
		d := start(t, g.Dir, 120, 30)
		label := "Diff [Page]"
		if diff {
			d.at("b.md")
			d.press("v")
			label = "[Diff] Page"
		}
		d.goTo("forty")
		row := d.cur - d.top
		g.Git("add", "b.md")
		d.press("r")
		if !strings.Contains(d.here(), "forty") || d.cur-d.top != row {
			t.Errorf("diff %v: row %d became %d: %q", diff, row, d.cur-d.top, d.here())
		}
		f := d.at("b.md")
		d.has("b.md staged", label)
		if f.md.paged == diff {
			t.Errorf("diff %v: paged %v", diff, f.md.paged)
		}
	}
}

// When its conflict is resolved, a file becomes a page at the same line.
func TestResolvedFileBecomesAPage(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("c.md", long(60), long(60, "30=ours"), long(60, "30=theirs"))
	d := start(t, g.Dir, 120, 30)
	d.hasNot("[Page]")
	d.goTo("line 31")
	g.Write("c.md", long(60, "30=both"))
	g.Git("add", "c.md")
	d.press("r")
	if f, _, _ := d.row(d.cur); !f.md.paged || !strings.Contains(d.here(), "line 31") {
		t.Errorf("paged %v, at %q", f.md.paged, d.here())
	}
}

// A file that has not been read is replaced by a link, which is never a page.
func TestLinkInsteadOfAPage(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", "# One\n")
	g.Commit("one")
	g.Write("b.md", "# Two\n")
	path := filepath.Join(g.Dir, "b.md")
	d := start(t, g.Dir, 120, 30)
	d.doc.files[0] = newFile(d.doc.files[0].File)
	d.lay = nil
	d.relayout(place{}, 0)
	os.Remove(path)
	if err := os.Symlink("elsewhere", path); err != nil {
		t.Fatal(err)
	}
	d.press("r")
	for _, f := range d.doc.files {
		if f.md.paged {
			t.Errorf("a link is a page: %s", d.screen())
		}
	}
	d.press("v").has("symbolic link")
}

// A file is a page again when what prevented it is over, unless the reader
// had chosen the diff.
func TestPageReturns(t *testing.T) {
	for _, diff := range []bool{false, true} {
		g := testrepo.New(t)
		g.Write("b.md", "# One\n")
		g.Commit("one")
		g.Write("b.md", "# Two\n")
		d := start(t, g.Dir, 120, 30)
		if diff {
			d.press("v")
		}
		g.Write("b.md", "a\x00b")
		d.press("r")
		d.hasNot("Two")
		g.Write("b.md", "# Three\n")
		d.press("r").has("Three", map[bool]string{false: "Diff [Page]", true: "[Diff] Page"}[diff])
	}
}

// The way back leads to the line of a page, also after its text was dropped.
func TestBackToAPage(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one\n")
	g.Write("b.md", long(60))
	g.Commit("one")
	g.Write("a.txt", "two\n")
	g.Write("b.md", long(60, "40=forty"))
	d := start(t, g.Dir, 120, 30)
	d.goTo("line 43")
	row := d.cur - d.top
	d.visit()
	d.openCommit("HEAD")
	d.settle()
	d.press("backspace").has("Diff [Page]")
	if !strings.Contains(d.here(), "line 43") || d.cur-d.top != row {
		t.Errorf("row %d became %d: %q", row, d.cur-d.top, d.here())
	}

	d.visit() // and if the page cannot be made this time, to the line of the diff
	d.openCommit("HEAD")
	d.settle()
	gone, stop := context.WithCancel(context.Background())
	stop()
	d.helper = page.NewHelper(gone)
	d.press("backspace").has("[Diff] Page")
	if !strings.Contains(d.here(), "line 43") {
		t.Errorf("at %q", d.here())
	}
}

// Leaving while pages are read does not keep the next ones from coming.
func TestLeavingWhilePagesAreRead(t *testing.T) {
	g := testrepo.New(t)
	for i := range 30 {
		g.Write(fmt.Sprintf("f%02d.md", i), "# One\n")
	}
	g.Commit("one")
	for i := range 30 {
		g.Write(fmt.Sprintf("f%02d.md", i), "# Two\n")
	}
	d := begin(t, g.Dir, 120, 30)
	d.until("pages are being read", func() bool { return d.pageReads == mostReads })
	d.openCommit("HEAD")
	d.settle()
	if d.pageReads != 0 {
		t.Errorf("%d are still being read", d.pageReads)
	}
	d.at("f00.md")
	d.has("+  One", "Diff [Page]")
}

// A failure that nobody sees does not replace a message.
func TestFailureOffScreen(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	g.Write("b.md", "# Bee\n")
	g.Level()
	d := begin(t, g.Dir, 120, 30)
	gone, stop := context.WithCancel(context.Background())
	stop()
	good := d.helper
	d.helper = page.NewHelper(gone)
	d.msg = "Copied 1 line"
	d.settle()
	d.has("Copied 1 line")
	f := d.at("b.md")
	d.has("# Bee", "[Diff] Page")
	if f.md.paged {
		t.Error("it still waits for its page")
	}
	d.press("v").has("The page of b.md could not be made")
	d.helper = good
	d.press("v").has("+  Bee")
}

// The panel leads to a line of the diff, not to a page.
func TestPanelOpensMarkdown(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", long(60))
	g.Commit("first")
	g.Write("b.md", long(60, "30=thirty"))
	g.Commit("second")
	g.Write("b.md", long(60, "30=thirty", "32=other"))
	d := start(t, g.Dir, 120, 40).press("v", "f")
	d.goTo("thirty")
	d.press("B").opened()
	d.press("enter").has("[Diff] Page")
	if d.doc.commit == nil || !strings.Contains(d.here(), "thirty") {
		t.Errorf("at %q", d.here())
	}
}

// Two entries of a partly staged file become one. The one at the cursor
// decides, also if the other one is not on the screen.
func TestStagingTheRest(t *testing.T) {
	for _, reset := range []bool{false, true} {
		for _, h := range []int{20, 400} {
			for _, diff := range []bool{false, true} {
				g := testrepo.New(t)
				g.Write("b.md", long(60))
				g.Commit("one")
				g.Write("b.md", long(60, "20=twenty"))
				g.Git("add", "b.md")
				g.Write("b.md", long(60, "20=twenty", "40=forty"))
				d := start(t, g.Dir, 120, h).press("f")
				mine, other := -1, -1 // the entry that goes away, and the one that stays
				for i, f := range d.doc.files {
					if (f.Group == doc.Staged) == reset {
						mine = i
					} else {
						other = i
					}
				}
				change := other
				if diff {
					change = mine
				}
				d.rowTo(change)
				d.press("v")
				d.rowTo(mine)
				for !strings.Contains(d.here(), "line 45") {
					d.Key("down")
				}
				d.settle()
				if reset {
					g.Git("reset", "-q")
				} else {
					g.Git("add", "b.md")
				}
				d.press("r")
				f, _, _ := d.row(d.cur)
				if len(d.doc.files) != 1 || f.md.paged == diff || !strings.Contains(d.here(), "line 45") {
					t.Errorf("reset %v, height %d, diff %v: %d files, paged %v, at %q", reset, h, diff, len(d.doc.files), f.md.paged, d.here())
				}
			}
		}
	}
}

// A comparison with the working files shows conflicts as they are written.
func TestConflictInComparisonIsNoPage(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("c.md", long(9), long(9, "3=ours"), long(9, "3=theirs"))
	for range 3 { // whichever is read first
		d := start(t, g.Dir, 120, 40, "HEAD")
		d.has("<<<<<<<", "=======", ">>>>>>>")
		d.at("c.md")
		d.press("v").has("conflicts cannot be shown", "<<<<<<<")
		d.press("r").has("<<<<<<<")
	}
	d := start(t, g.Dir, 120, 40, "HEAD")
	g.Write("c.md", long(9, "3=both"))
	g.Git("add", "c.md")
	d.press("r").has("+  both", "Diff [Page]")
}

// n stops at a file whose page is still being prepared.
func TestNextChangeWhilePreparing(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "one\n")
	g.Write("b.md", "# Bee\n")
	g.Level()
	d := start(t, g.Dir, 120, 30)
	f := d.at("b.md")
	f.md.parsed = parsed{}
	d.change([]int{1}, func() {})
	if f.ready(false) {
		t.Fatal("the page is ready")
	}
	d.Key("n")
	if !strings.Contains(d.here(), "Preparing the page") {
		t.Errorf("n went to %q, and says %q", d.here(), d.msg)
	}
	d.settle()
	d.press("n")
	if !strings.Contains(d.here(), "Bee") {
		t.Errorf("then to %q", d.here())
	}
}

// The page of a deleted file has only the old side, which must not become the
// current one of the diffs.
func TestBackToADeletedPage(t *testing.T) {
	g := testrepo.New(t)
	g.Write("b.md", long(20))
	g.Write("a.txt", "one\n")
	g.Commit("one")
	g.Write("a.txt", "two\n")
	os.Remove(filepath.Join(g.Dir, "b.md"))
	d := start(t, g.Dir, 120, 30)
	d.goTo("line 5")
	d.visit()
	d.openCommit("HEAD")
	d.settle()
	d.press("backspace")
	if !strings.Contains(d.here(), "line 5") || d.side != 1 {
		t.Errorf("side %d, at %q", d.side, d.here())
	}
}
