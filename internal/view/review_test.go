package view

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// beginReview starts inloop as with review.
func beginReview(t testing.TB, dir string, w, h int, grace ...time.Duration) *driver {
	t.Helper()
	r, err := git.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := github.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return beginPulls(t, r, c, 0, w, h, grace...)
}

// beginPulls lets the list wait as long as it takes for the pull requests that
// wait for a review, unless a test sets a limit.
func beginPulls(t testing.TB, r *git.Repo, c *github.Client, first, w, h int, grace ...time.Duration) *driver {
	t.Helper()
	d := &driver{t: t}
	d.App = New(r, colour.TreeSitter, Hooks{
		Copy:    func(s string) error { d.clip = s; return nil },
		Helper:  page.NewHelper(context.Background()),
		Support: support(t),
		Trees:   filepath.Join(support(t), "trees"),
		Review:  c,
		Pull:    first,
	})
	t.Cleanup(func() { d.Close(); close(d.paint) })
	if d.grace != 2*time.Second {
		t.Errorf("the list waits %v for the reviews, want 2 seconds", d.grace)
	}
	d.grace = append(grace, time.Minute)[0]
	d.Resize(w, h)
	d.Start()
	return d
}

func review(t testing.TB, dir string, w, h int) *driver {
	t.Helper()
	d := beginReview(t, dir, w, h)
	d.settle()
	return d
}

// until lets inloop work until something is true, while other tasks may hang.
func (d *driver) until(what string, ok func() bool) {
	d.t.Helper()
	for end := time.Now().Add(patience); !ok(); time.Sleep(time.Millisecond) {
		d.Run()
		if time.Now().After(end) {
			d.t.Fatalf("never: %s\n%s", what, d.screen())
		}
	}
}

// pulls makes a server with two pull requests, 1 and 2.
func pulls(t testing.TB) (h *testrepo.Hub, one, two map[string]any) {
	h = testrepo.NewHub(t)
	h.Write("a.txt", numbered(60))
	h.Write("b.txt", "b\n")
	h.Commit("one")
	h.Clone()
	one = h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": numbered(60, "30=in first", "50=also first"), "docs/new.md": "# Title\n"}))
	two = h.Pull(2, "The second", h.Topic("second", map[string]string{"b.txt": "in second\n"}))
	h.Write("later.txt", "not part of any pull request\n")
	h.Commit("later")
	h.Mine.Write("b.txt", "not committed\n")
	h.List(two, one)
	return h, one, two
}

func TestReviewKeys(t *testing.T) {
	for _, w := range []int{70, 170} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			h, one, two := pulls(t)
			two["isDraft"] = true
			h.List(two, one)
			h.Answer("waiting", `[{"number":1}]`)
			d := beginReview(t, h.Mine.Dir, w, 30)
			d.has("3 PRs", "Asking GitHub")
			d.settle()
			d.has("The second", "draft", "The first", "review", "octocat", "#1", "#2")
			if !d.sideFocus || !d.sideOn {
				t.Error("the list does not have the keys")
			}
			if w > wide {
				d.has("Choose a pull request")
			}
			d.press("Y") // the one that waits for the user is at the top
			if d.clip != "https://github.com/acme/app/pull/1" {
				t.Error(d.clip)
			}
			d.press("down", "Y") // and the draft at the bottom
			if d.clip != "https://github.com/acme/app/pull/2" {
				t.Error(d.clip)
			}
			d.press("o").has("Open the pull request first")
			d.press("up", "up", "down", "up")
			if d.cmpDoc != nil {
				t.Error("moving opened something")
			}
			d.press("enter")
			d.has("#1", "The first", "Author: octocat", "Into:   main from topic-1", "What it does", "and why", "https://github.com/acme/app/pull/1")
			d.hasNot("\\r", "later.txt")
			if d.sideFocus || w < wide && d.sideOn {
				t.Error("the diff does not have the keys")
			}
			if len(d.doc.files) != 4 || !d.doc.files[1].described { // the message, the description and two files
				t.Errorf("%d entries", len(d.doc.files))
			}
			d.press("home", "Y")
			if d.clip != "https://github.com/acme/app/pull/1" {
				t.Error(d.clip)
			}
			d.press("o").has("Move to a file first")
			d.press("]", "Y")
			if d.clip != "a.txt" {
				t.Error(d.clip)
			}
			d.goTo("also first")
			row := d.cur - d.top
			same := func(what string) {
				t.Helper()
				if !strings.Contains(d.here(), "also first") || d.cur-d.top != row || d.sideFocus {
					t.Errorf("%s: row %d became %d: %s", what, row, d.cur-d.top, d.here())
				}
			}
			d.press("1", "3") // the pull request was on the right all the time
			same("after 1")
			d.press("1", "enter").has("not committed")
			d.press("3")
			same("after another document")
			d.press("2", "enter").has("commit ")
			d.press("3")
			same("after a commit")
			d.press("3") // to the list
			if !d.sideFocus || !d.sideOn || d.tab != tabCompare {
				t.Error("the second 3 does not lead to the list")
			}
			d.has("The second")
			d.press("enter")
			same("after Enter on the open one")
			d.press("3", "end", "enter").has("in second", "This is a draft")
			d.hasNot("also first")

			d.press("1")
			x := d.tabAt()[2] + 1
			if !d.sideOn {
				t.Fatal("no sidebar")
			}
			d.Mouse(x, 1, "left")
			d.Mouse(x, 1, "release")
			d.settle()
			if d.tab != tabCompare || !d.sideFocus {
				t.Error("a click on the tab does not show the list")
			}
			d.Mouse(3, 3, "left") // the first entry
			d.Mouse(3, 3, "release")
			d.settle()
			d.has("The first", "What it does")
			d.press("?", "down", "down", "down", "down").has("the open pull request, or the list")
		})
	}
}

func TestReviewWhileFetching(t *testing.T) {
	h, _, _ := pulls(t)
	d := review(t, h.Mine.Dir, 170, 30)
	d.Key("enter") // 2
	d.has("Fetching pull request #2")
	d.Key("3") // does not cancel it
	d.settle()
	d.has("in second")

	h, _, _ = pulls(t)
	d = review(t, h.Mine.Dir, 170, 30)
	d.Key("enter")
	d.Key("tab")
	d.Key("down")
	d.Key("enter") // 1, before 2 arrives
	d.settle()
	d.has("The first", "What it does")
	if d.doc.pull.Number != 1 || d.cmpDoc != d.doc {
		t.Error("the later one did not win")
	}

	h, _, _ = pulls(t)
	d = review(t, h.Mine.Dir, 170, 30)
	d.Key("enter")
	d.Key("1")
	d.Key("enter")
	d.settle()
	d.has("not committed", "Uncommitted changes")
	if d.cmpDoc != nil {
		t.Error("a fetch that was left has opened something")
	}
	d.press("3").has("The second")
	if !d.sideFocus {
		t.Error("3 does not lead to the list")
	}
}

func TestReviewRefresh(t *testing.T) {
	h, one, two := pulls(t)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("down", "enter")
	d.goTo("in first")

	// New commits, and a new entry above.
	one = h.Pull(1, "The first, renamed", h.Topic("first", map[string]string{"a.txt": "top\n" + numbered(60, "30=in first", "50=and more")}))
	three := h.Pull(3, "The third", two["headRefOid"].(string))
	h.List(three, two, one)
	d.press("r").has("Refreshed, with the pull requests", "The first, renamed", "and more", "The third")
	d.hasNot("also first")
	if !strings.Contains(d.here(), "in first") {
		t.Errorf("another line: %s", d.here())
	}
	if n := d.pulls[d.sel[tabCompare]].Number; n != 1 {
		t.Errorf("the highlight moved to %d", n)
	}

	// While something else is open.
	d.press("1", "enter")
	one = h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": "top\n" + numbered(60, "30=in first", "50=even more")}))
	h.List(three, two, one)
	d.press("r").has("not committed")
	d.press("3").has("even more")
	if !strings.Contains(d.here(), "in first") {
		t.Errorf("another line: %s", d.here())
	}

	// It drops off the list, but is open and has a new commit.
	one = h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": "top\n" + numbered(60, "30=in first", "50=the last")}))
	one["state"] = "OPEN"
	answer := func() {
		b, _ := json.Marshal(one)
		h.Answer("one", string(b))
	}
	answer()
	h.List(three, two)
	d.press("r").has("the last", "Refreshed, with")
	one["state"] = "MERGED"
	answer()
	d.press("r").has("the last", "This pull request has been merged")

	h.Fail("list", 1, "HTTP 502")
	d.press("r").has("not refreshed: gh: HTTP 502", "the last", "The third")
	h.List(three, two, h.Pull(1, "The first", strings.Repeat("1", 40)))
	d.press("r").has("The pull request is not refreshed", "the last")

	// Closing the editor does not use the network.
	n := len(h.Asked())
	d.refresh()
	d.settle()
	if len(h.Asked()) != n {
		t.Error("GitHub was asked")
	}
}

func TestReviewFailures(t *testing.T) {
	h, one, two := pulls(t)
	h.Fail("list", 4, "log in")
	h.Fail("waiting", 1, "no")
	d := review(t, h.Mine.Dir, 170, 30)
	d.has("gh is not logged in", "Run gh auth login")
	d.press("enter", "Y", "down", "o")
	h.List(two, one)
	d.press("r").has("The second", "Choose a pull request")
	h.List()
	d.press("r").has("No open pull requests", "There are no open pull requests")
	d.press("enter", "Y", "3")

	bad := h.Pull(5, "Gone\x1b[31m\nred", strings.Repeat("1", 40))
	h.List(bad, two)
	d.press("r")
	if s := d.screen(); strings.Contains(s, "\x1b") {
		t.Error("a control character is on the screen")
	}
	d.press("enter").has("not our ref", "Choose a pull request")
	d.press("3", "down", "enter").has("in second")
	d.press("3", "up", "enter").has("not our ref", "in second") // what was there stays

	// The project had another name when the remote was added.
	h, _, _ = pulls(t)
	h.Mine.Git("remote", "set-url", "origin", "https://github.com/old/name")
	h.Mine.Git("config", "--add", "url."+h.Dir+".insteadOf", "https://github.com/old/name")
	h.Answer("name", `{"url":"https://github.com/else/where"}`)
	d = review(t, h.Mine.Dir, 170, 30)
	d.press("enter").has("no remote leads to github.com/acme/app")
	h.Answer("name", `{"url":"https://github.com/acme/app"}`)
	d.press("3", "enter").has("in second")

	empty := h.Pull(6, "Nothing", h.Git("rev-parse", "main"))
	h.Mine.Git("remote", "set-url", "origin", "https://github.com/acme/app")
	empty["body"] = ""
	h.List(empty)
	d = review(t, h.Mine.Dir, 170, 30)
	d.press("enter").has("This pull request changes no files", "It has no description")
}

// A reason that the sidebar cuts off is readable in the bottom line.
func TestReviewStartFailsNarrow(t *testing.T) {
	h, _, _ := pulls(t)
	h.Fail("list", 4, "log in")
	d := review(t, h.Mine.Dir, 80, 24)
	d.has("gh is not logged in to GitHub. Run gh auth login")
	d.press("r").has("gh is not logged in to GitHub. Run gh auth login")
}

// A failed opening stays readable when a refresh ends after it.
func TestReviewFailureDuringRefresh(t *testing.T) {
	h, _, _ := pulls(t)
	h.List(h.Pull(5, "Gone", strings.Repeat("1", 40)))
	d := review(t, h.Mine.Dir, 170, 30)
	d.refreshing = true
	d.Key("enter")
	d.until("the opening failed", func() bool { return d.getting == 0 })
	d.refreshed("Refreshed")
	d.has("not our ref")
}

// The list gets a new version of a pull request while the old one is fetched.
func TestReviewRefreshWhileFetching(t *testing.T) {
	newer := func(h *testrepo.Hub) map[string]any {
		return h.Pull(2, "The second", h.Topic("second", map[string]string{"b.txt": "newer second\n"}))
	}
	listed := func(d *driver, id any) func() bool {
		return func() bool { return d.pulls[0].HeadID == id }
	}
	t.Run("first", func(t *testing.T) {
		h, one, _ := pulls(t)
		d := review(t, h.Mine.Dir, 170, 30)
		h.Hang("fetch")
		d.Key("enter")
		d.until("fetching", func() bool { return h.Fetched() == 1 })
		two := newer(h)
		h.List(two, one)
		d.Key("r")
		d.until("listed", listed(d, two["headRefOid"]))
		h.Go("fetch")
		d.settle()
		d.has("newer second", "Refreshed, with the pull requests")
		d.hasNot("in second")
	})
	t.Run("another is being refreshed", func(t *testing.T) {
		h, _, _ := pulls(t)
		d := review(t, h.Mine.Dir, 170, 30)
		d.press("down", "enter").has("The first")
		n := h.Fetched()
		h.Hang("fetch")
		d.press("3")
		d.Key("up")
		d.Key("enter")
		d.until("fetching", func() bool { return h.Fetched() == n+1 })
		two := newer(h)
		h.List(two) // 1 is asked for by itself
		h.Hang("one")
		d.Key("r")
		d.until("listed", listed(d, two["headRefOid"]))
		h.Go("fetch")
		d.until("open", func() bool { return strings.Contains(d.screen(), "in second") })
		h.Answer("one", "{")
		d.settle()
		d.has("newer second", "Refreshed, with the pull requests")
	})
}

// What GitHub says about an earlier pull request does not concern this one.
func TestReviewLateRefresh(t *testing.T) {
	h, one, two := pulls(t)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("down", "enter").has("The first")
	h.List(two)
	h.Hang("one")
	d.Key("r")
	d.until("asked", func() bool { return strings.Contains(h.Asked(), "pr view") })
	d.Key("3")
	d.Key("home")
	d.Key("enter")
	d.until("open", func() bool { return d.doc.pull.Number == 2 })
	one["state"] = "MERGED"
	b, _ := json.Marshal(one)
	h.Answer("one", string(b))
	d.settle()
	d.has("in second")
	d.hasNot("has been merged")
}

// A push that is undone before the reader returns is not shown.
func TestReviewUndonePush(t *testing.T) {
	h, one, two := pulls(t)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("down", "enter").has("also first")
	d.press("1", "enter")
	h.List(two, h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": numbered(60, "50=a mistake")})))
	d.press("r")
	if d.fresh == nil {
		t.Fatal("no new version")
	}
	h.List(two, one)
	d.press("r")
	d.press("3").has("also first")
	d.hasNot("a mistake")
}

// Once its commits are there, a pull request opens without the server.
func TestReviewFetchesOnce(t *testing.T) {
	h, _, _ := pulls(t)
	review(t, h.Mine.Dir, 170, 30).press("enter").has("in second")
	if n := h.Fetched(); n != 1 {
		t.Errorf("%d fetches", n)
	}
	h.Mine.Git("remote", "remove", "origin")
	review(t, h.Mine.Dir, 170, 30).press("enter").has("in second")
}

func TestReviewLeavingStopsFetch(t *testing.T) {
	h, _, _ := pulls(t)
	d := review(t, h.Mine.Dir, 170, 30)
	h.Hang("fetch")
	d.Key("enter")
	d.until("fetching", func() bool { return h.Fetched() == 1 })
	start := time.Now()
	d.press("1", "enter").has("not committed")
	if s := time.Since(start); d.online.Load() > 0 || s > 10*time.Second {
		t.Errorf("still fetching after %v", s)
	}
}

// What arrives during a search must not close it.
func TestReviewArrivesDuringSearch(t *testing.T) {
	for _, bad := range []bool{false, true} {
		h, _, _ := pulls(t)
		want := "in second"
		if bad {
			want = "not our ref"
			h.List(h.Pull(5, "Gone", strings.Repeat("1", 40)))
		}
		d := review(t, h.Mine.Dir, 170, 30)
		h.Hang("fetch")
		d.press("1", "enter", "3")
		d.Key("enter")
		d.until("fetching", func() bool { return h.Fetched() == 1 })
		d.Key("/")
		d.Key("e")
		h.Go("fetch")
		d.settle()
		d.press("q")
		if d.Quit || !d.searching || d.query != "eq" {
			t.Fatalf("the search was closed: %q", d.query)
		}
		d.press("esc").has(want)
	}

	// Something else that is opened still wins, also if the search has just closed.
	for _, closed := range []bool{false, true} {
		h, _, _ := pulls(t)
		d := review(t, h.Mine.Dir, 170, 30)
		d.press("1", "enter", "3")
		h.Hang("fetch")
		d.Key("enter")
		d.Key("/")
		h.Go("fetch")
		d.until("it has arrived", func() bool { return d.late != nil })
		if closed {
			d.Key("esc")
		}
		d.showChanges()
		d.Key("esc")
		d.settle()
		d.has("not committed")
		if d.cmpDoc != nil {
			t.Error("the pull request opened too")
		}
	}
}

func TestReviewConflictStopsFetch(t *testing.T) {
	h, _, _ := pulls(t)
	h.Mine.Git("checkout", "-q", "--", ".")
	h.Mine.Conflict("c.txt", "base\n", "ours\n", "theirs\n")
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("1", "enter", "3")
	h.Hang("fetch")
	d.Key("enter")
	d.until("fetching", func() bool { return h.Fetched() == 1 })
	d.Key("1")
	d.Key("R")
	d.until("the conflict is open", func() bool { return d.mg != nil })
	h.Go("fetch")
	d.settle()
	d.press("q").has("Uncommitted changes")
	if d.cmpDoc != nil {
		t.Error("the pull request opened behind the conflict")
	}
}

// A failure stays readable however often r was pressed.
func TestReviewRefreshTwice(t *testing.T) {
	h, one, _ := pulls(t)
	d := review(t, h.Mine.Dir, 170, 30)
	h.Fail("list", 1, "HTTP 502")
	d.press("r", "r").has("not refreshed: gh: HTTP 502")
	d.refresh()
	d.refresh() // again
	d.warn("Something failed")
	d.settle()
	d.has("Something failed")

	// A key removes the message, and then the end of the refresh is reported.
	plain := start(t, h.Mine.Dir, 170, 30)
	plain.refresh()
	plain.warn("Something failed")
	plain.press("r").has("Refreshed")

	// The second asks GitHub again.
	asked := func() int { return strings.Count(h.Asked(), "--state open") }
	h.Hang("list")
	n := asked()
	d.Key("r")
	d.until("asked", func() bool { return asked() == n+1 })
	d.Key("r")
	h.List(one)
	d.settle()
	if asked() != n+2 {
		t.Errorf("asked %d times, not twice", asked()-n)
	}

	// Its answer counts, and not an earlier failure.
	d.msg, d.pulling, d.pullAgain = "Refreshing", true, true
	d.notPulled("An earlier failure")
	d.settle()
	d.has("Refreshed, with the pull requests")
}

func TestReviewListScrolls(t *testing.T) {
	h, _, _ := pulls(t)
	id := h.Git("rev-parse", "first")
	var ps []map[string]any
	for i := range 60 {
		ps = append(ps, h.Pull(100-i, fmt.Sprint("number ", 100-i), id))
	}
	h.List(ps...)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("end", "up", "up")
	row := d.sel[tabCompare] - d.from[tabCompare]
	h.List(append([]map[string]any{h.Pull(200, "newest", id)}, ps...)...)
	d.press("r")
	if n := d.pulls[d.sel[tabCompare]].Number; n != 43 || d.sel[tabCompare]-d.from[tabCompare] != row {
		t.Errorf("number %d is in row %d, not %d", n, d.sel[tabCompare]-d.from[tabCompare], row)
	}
	d.press("1") // the other tab has rows of another height
	h.List(ps[:20]...)
	d.press("r", "3")
	if from, want := d.from[tabCompare], 20-d.sideRows(); from != want {
		t.Errorf("starts at %d, not %d", from, want)
	}
	h.List(ps[:8]...)
	d.press("r").has("number 100", "number 93")

	// A refresh while another tab is on the screen keeps the row too.
	h.List(ps[:20]...)
	d.press("r").press("end", "up")
	from := d.from[tabCompare]
	d.press("1").press("r").press("3")
	if d.from[tabCompare] != from || from == 0 {
		t.Errorf("starts at %d, not %d", d.from[tabCompare], from)
	}
}

// The reader returns during a refresh that fails. The version that was already
// there is shown, and the failure too.
func TestReviewWaitingVersionAfterFailure(t *testing.T) {
	h, _, two := pulls(t)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("down", "enter").has("also first")
	d.press("1", "enter")
	h.List(two, h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": numbered(60, "50=a newer line")})))
	d.press("r")
	h.Hang("list")
	h.Fail("list", 1, "HTTP 502")
	d.Key("r")
	d.Key("3")
	h.Go("list")
	d.settle()
	d.has("a newer line", "not refreshed: gh: HTTP 502")
}

func TestReviewShallow(t *testing.T) {
	h, one, _ := pulls(t)
	h.List(h.Pull(1, "The first", one["headRefOid"].(string))) // into the newest commit
	dir := filepath.Join(t.TempDir(), "s")
	h.Git("clone", "-q", "--depth", "1", "file://"+h.Dir, dir)
	h.Git("-C", dir, "config", "url.file://"+h.Dir+".insteadOf", "https://github.com/acme/app")
	h.Git("-C", dir, "remote", "set-url", "origin", "https://github.com/acme/app")
	review(t, dir, 170, 30).press("enter").has("git fetch --unshallow gets them")
}

// Without an answer from GitHub, everything else still works.
func TestReviewHangs(t *testing.T) {
	h, _, _ := pulls(t)
	h.Hang("list")
	d := beginReview(t, h.Mine.Dir, 170, 30)
	d.until("changes are read", func() bool { return d.state != nil })
	for i := range 2 {
		h.Mine.Write("b.txt", fmt.Sprint("version ", i, "\n"))
		d.Key("1")
		d.Key("enter")
		d.Key("r")
		d.until("refreshed", func() bool { return !d.refreshing })
		d.until("read", func() bool { return strings.Contains(d.screen(), fmt.Sprint("version ", i)) })
	}
	start := time.Now()
	d.Close()
	if s := time.Since(start); s > time.Second {
		t.Errorf("closing took %v", s)
	}
}

func TestReviewMany(t *testing.T) {
	h, _, _ := pulls(t)
	id := h.Git("rev-parse", "first")
	var ps []map[string]any
	for i := range github.Most + 1 {
		ps = append(ps, h.Pull(500-i, fmt.Sprint("number ", 500-i), id))
	}
	h.List(ps...)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("end").has("number 401", "Only the newest 100 are listed")
	d.hasNot("number 400")
	d.press("enter", "Y", "o")
	if d.doc.pull != nil || d.clip != "" {
		t.Error("the last row is no pull request")
	}
	d.press("up", "enter").has("number 401")
	d.press("}", "}", "}", "}", "}", "}", "}").has("3 Pull Requests")
	for _, w := range []int{39, 40, 60, 100, 149, 150} {
		d.Resize(w, 20)
		d.press("3")
		d.screen()
	}
}

func TestAge(t *testing.T) {
	day := 24 * time.Hour
	for want, d := range map[string]time.Duration{
		"1 second ago": 1500 * time.Millisecond, "119 seconds ago": 119500 * time.Millisecond, "3 hours ago": 3*time.Hour + time.Minute,
		"13 days ago": 13*day + time.Hour, "2 weeks ago": 15 * day, "3 months ago": 95 * day, "2 years ago": 800 * day, "0 seconds ago": -day,
	} {
		if got := age(time.Now().Add(-d)); got != want {
			t.Errorf("%v: %s, not %s", d, got, want)
		}
	}
}
