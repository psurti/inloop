package view

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/testrepo"
)

// beginAddress starts inloop as with review and an address, outside any clone. The
// second result is the folder for hidden copies.
func beginAddress(t testing.TB, h *testrepo.Hub, first, w, height int) (*driver, string) {
	t.Helper()
	h.Anywhere()
	below := filepath.Join(t.TempDir(), "projects")
	r, err := git.NewCopy(context.Background(), below, "https://github.com/acme/app", "gh")
	if err != nil {
		t.Fatal(err)
	}
	c, err := github.New(r.Top)
	if err != nil {
		t.Fatal(err)
	}
	c.Project = "github.com/acme/app"
	return beginPulls(t, r, c, first, w, height), below
}

func byAddress(t testing.TB, h *testrepo.Hub, first, w, height int) (*driver, string) {
	t.Helper()
	d, below := beginAddress(t, h, first, w, height)
	d.settle()
	return d, below
}

// quits closes inloop, which must leave nothing behind.
func (d *driver) quits(below string) {
	d.t.Helper()
	if notes := d.Close(); len(notes) != 0 {
		d.t.Error(notes)
	}
	if es, err := os.ReadDir(below); err != nil || len(es) != 0 {
		d.t.Error("left behind:", es, err)
	}
}

func TestAddress(t *testing.T) {
	for _, w := range []int{80, 170} {
		h, _, two := pulls(t)
		d, below := byAddress(t, h, 0, w, 40)
		d.has("The first", "The second")
		d.hasNot("Changes", "History")
		if h.Fetched() != 0 {
			t.Error("something was fetched before it was opened")
		}
		if h.Project() != "github.com/acme/app" {
			t.Error("gh was asked about", h.Project())
		}
		d.press("down", "enter").has("also first", "a.txt")
		d.press("f").has("line 1") // the whole file
		for _, k := range []string{"1", "2", "R"} {
			d.press(k).has("Without a clone of the project")
			if d.doc.pull == nil || d.doc.pull.Number != 1 || d.tab != tabCompare {
				t.Error(k, "leaves the pull request")
			}
		}
		d.press("3").has("The second")
		d.Mouse(2, 1, "down")
		d.Mouse(2, 1, "up")
		d.settle()
		d.has("The second")
		d.hasNot("Uncommitted")
		d.press("home", "enter").has("in second")
		d.press("?").has("the open pull request, or the list")
		d.hasNot("Changes, History", "resolve the conflicts")
		d.press("?")

		// A new version, and the return from an editor.
		h.List(h.Pull(2, "The second", h.Topic("second", map[string]string{"b.txt": "newer second\n"})), two)
		d.press("r").has("newer second", "Refreshed, with the pull requests")
		d.Edited("a note", nil)
		d.settle()
		d.has("a note")
		d.quits(below)
	}
}

func TestAddressOfOne(t *testing.T) {
	for _, w := range []int{80, 170} {
		for _, state := range []string{"OPEN", "CLOSED", "MERGED"} {
			h, one, two := pulls(t)
			one["state"] = state
			if state != "OPEN" {
				h.List(two)
			}
			h.One(one)
			d, below := byAddress(t, h, 1, w, 40)
			d.has("pull request #1", "also first")
			if d.sideFocus || w < wide && d.sideOn {
				t.Error("the list covers the pull request")
			}
			if state != "OPEN" {
				d.has("This pull request has been " + strings.ToLower(state))
			}
			if !strings.Contains(h.Asked(), "pr view https://github.com/acme/app/pull/1 ") {
				t.Error(h.Asked())
			}
			d.press("3").has("The second")
			d.quits(below)
		}
	}
}

func TestAddressOfMissing(t *testing.T) {
	h, _, _ := pulls(t)
	h.Fail("one", 1, "GraphQL: Could not resolve to a PullRequest with the number of 9.")
	d, below := byAddress(t, h, 9, 80, 40)
	d.has("Could not resolve to a PullRequest", "The first")
	d.press("home", "enter").has("in second")
	d.quits(below)

	h.Fail("list", 1, "GraphQL: Could not resolve to a Repository with the name 'acme/app'.")
	d, below = byAddress(t, h, 0, 170, 40)
	d.has("Could not resolve to a Repository")
	d.quits(below)
}

// What the user opens counts, and not what the address said.
func TestAddressArrivesLate(t *testing.T) {
	h, one, _ := pulls(t)
	h.One(one)
	h.Hang("one")
	d, below := beginAddress(t, h, 1, 170, 40)
	d.until("the list", func() bool { return len(d.pulls) == 2 })
	d.Key("3")
	d.setTab(tabCompare)
	d.Key("home")
	d.Key("enter")
	d.until("the second", func() bool { return d.doc.pull != nil })
	h.Go("one")
	d.settle()
	d.has("in second")
	d.hasNot("also first")
	d.quits(below)
}

func TestAddressBlame(t *testing.T) {
	testrepo.Gopls(t)
	h := testrepo.NewHub(t)
	h.Write("main.go", mainGo("func Old() { deep() }", ""))
	h.Commit("The old commit")
	h.Clone()
	h.List(h.Pull(1, "The first", h.Topic("first", map[string]string{"main.go": mainGo("func Start() { deep() }", "")})))
	d, below := byAddress(t, h, 0, 170, 40)
	d.press("enter").put("package app", "package").press("B")
	d.has("The old commit")
	d.press("enter").has("commit ", "func Old")

	// An older commit has no working file, but a worktree.
	d.put("func Old", "deep").press("o")
	if d.Edit == nil {
		t.Fatal(d.screen())
	}
	b, err := os.ReadFile(d.Edit.Path)
	if err != nil || !strings.Contains(string(b), "func Old") || !strings.HasPrefix(d.Edit.Path, d.repo.Trees()) {
		t.Error(d.Edit.Path, err)
	}
	d.Edit = nil
	d.Edited("", nil)
	d.code("d").has("You have no clone of this project. gopls may run code from it")
	d.press("esc")
	d.quits(below)
}

// stay waits until the cursor has rested, and for what follows.
func (d *driver) stay() {
	d.t.Helper()
	d.settle()
	time.Sleep(rest + 50*time.Millisecond)
	d.settle()
}

// Only B downloads the history.
func TestAddressHistory(t *testing.T) {
	h, _, _ := pulls(t)
	d, below := byAddress(t, h, 0, 170, 40)
	d.press("down", "enter").put("line 27", "line")
	d.stay()
	if h.Fetched() != 1 || d.blameLine(80) != "" {
		t.Fatal("a resting cursor downloads", h.Fetched(), d.blameLine(80))
	}

	// It can be stopped, and the next B tries again.
	h.Hang("fetch")
	d.Key("B")
	d.until("a download", func() bool { return h.Fetched() == 2 })
	d.has("Downloading the history")
	d.Key("ctrl+g")
	d.stay()
	d.has("Stopped")
	d.Key("B")
	d.until("a second download", func() bool { return h.Fetched() == 3 })
	d.Key("B") // starts no other one
	d.Key("down")
	d.Key("up")
	d.has("Downloading the history") // reading goes on
	h.Go("fetch")
	d.settle()
	if h.Fetched() != 3 {
		t.Error(h.Fetched(), "downloads")
	}
	d.press("esc").stay()
	d.has("one") // now a resting cursor is enough

	// A new version comes, with the history.
	h.List(h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": numbered(60, "30=in newer")})))
	d.press("r").has("in newer")
	d.put("line 27", "line").press("B").has("Test Person")
	d.press("esc")
	d.quits(below)
}

// A failure of the network is no lasting answer.
func TestAddressBlameAgain(t *testing.T) {
	h, _, _ := pulls(t)
	d, below := byAddress(t, h, 0, 170, 40)
	d.press("down", "enter").put("line 27", "line").press("B").has("Test Person")
	d.press("esc")
	v, _, _ := d.atLine()
	for _, k := range []string{"B", "r"} {
		d.blames[v] = &blamed{err: errors.New("no network")}
		d.watchLine()
		d.stay()
		if d.blames[v].err == nil {
			t.Fatal("a resting cursor asks again and again")
		}
		d.press(k).stay()
		if b := d.blames[v]; b == nil || b.err != nil {
			t.Errorf("%s does not ask again: %+v", k, b)
		}
		if k == "B" {
			d.has("Test Person")
			d.press("esc")
		}
	}
	d.quits(below)
}

func TestAddressHistoryElsewhere(t *testing.T) {
	h, _, _ := pulls(t)
	d, below := byAddress(t, h, 0, 170, 40)
	d.press("down", "enter").put("line 27", "line")
	h.Hang("fetch")
	d.Key("B")
	d.until("a download", func() bool { return h.Fetched() == 2 })
	d.Key("down") // the answer is no longer wanted there
	h.Go("fetch")
	d.settle()
	d.has("The history is here")
	if d.panel != nil {
		t.Error("a panel opens for another line")
	}
	d.quits(below)

	// Another pull request ends the download, and quitting too.
	d, below = byAddress(t, h, 0, 170, 40)
	d.press("down", "enter").put("line 27", "line")
	h.Hang("fetch")
	n := h.Fetched()
	d.Key("B")
	d.until("a download", func() bool { return h.Fetched() == n+1 })
	d.Key("3")
	d.setTab(tabCompare)
	d.Key("home")
	d.Key("enter")
	d.until("the next one", func() bool { return h.Fetched() == n+2 })
	if d.digging != nil {
		t.Error("the history still comes")
	}
	h.Go("fetch")
	d.settle()
	d.has("in second")
	d.put("in second", "in").press("B")
	d.until("the answer", func() bool { return d.panel != nil })
	d.press("esc")
	d.quits(below)

	d, below = byAddress(t, h, 0, 170, 40)
	d.press("down", "enter").put("line 27", "line")
	h.Hang("fetch")
	n = h.Fetched()
	d.Key("B")
	d.until("a download", func() bool { return h.Fetched() == n+1 })
	d.quits(below)
	h.Go("fetch")

	// GitHub's reason, if there is no common commit.
	h.Fail("common", 1, "gh: No common ancestor between a and b. (HTTP 404)")
	d, below = byAddress(t, h, 0, 170, 40)
	d.press("enter").has("No common ancestor between a and b")
	d.quits(below)
}

func TestAddressNeedsConsent(t *testing.T) {
	h, _ := coded(t) // not from a fork
	d, below := byAddress(t, h, 0, 170, 40)
	d.press("enter").put("func Start", "Load").code("d")
	d.has("You have no clone of this project. gopls may run code from it")
	d.press("esc").has("func Start")
	if _, err := os.Stat(d.repo.Trees()); err == nil {
		t.Error("it was checked out")
	}
	d.code("d").press("enter").has("Unchanged file")
	d.put("return deep", "deep").code("d").reads("deep() int {") // asked only once

	// Nor for the commits that this one leads to.
	d.press("B").press("enter")
	if d.doc.commit == nil {
		t.Fatal(d.screen())
	}
	if s := d.siteOf(d.doc); !s.fork || !s.consent.given {
		t.Error("the answer is forgotten", s.fork, s.consent.given)
	}
	d.quits(below)
}

func TestAddressKeepsWork(t *testing.T) {
	h, _ := coded(t)
	d, below := byAddress(t, h, 0, 170, 40)
	d.press("enter").put("func Start", "Load").press("o")
	if d.Edit == nil {
		t.Fatal(d.screen())
	}
	p := d.Edit.Path
	os.WriteFile(p, []byte("my work"), 0o644)
	notes := strings.Join(d.Close(), "\n")
	if !strings.Contains(notes, "so it was kept") || !strings.Contains(notes, "Delete "+filepath.Dir(filepath.Dir(d.repo.Top))) || strings.Contains(notes, "git worktree remove") {
		t.Error(notes)
	}
	if b, _ := os.ReadFile(p); string(b) != "my work" {
		t.Error("work was lost")
	}
	if es, _ := os.ReadDir(below); len(es) != 1 {
		t.Error(es)
	}
}

// inloop names the folder that is really there.
func TestAddressCannotBeRemoved(t *testing.T) {
	h, _, _ := pulls(t)
	d, below := byAddress(t, h, 0, 170, 40)
	os.Chmod(d.repo.Dir, 0o500)
	notes := strings.Join(d.Close(), "\n")
	es, _ := os.ReadDir(below)
	if len(es) != 1 {
		t.Fatal(es)
	}
	left := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(d.repo.Top))), es[0].Name())
	defer os.Chmod(filepath.Join(left, "copy", "app", ".git"), 0o700)
	if !strings.Contains(notes, "in "+left+" could not be removed") {
		t.Error(notes)
	}
}

func TestAddressEndsEarly(t *testing.T) {
	h, _, _ := pulls(t)
	h.Hang("fetch")
	d, below := beginAddress(t, h, 0, 170, 40)
	d.until("the list", func() bool { return len(d.pulls) == 2 })
	d.Key("enter")
	d.until("a fetch", func() bool { return h.Fetched() > 0 })
	d.quits(below)

	// During a checkout that does not stop when it is told to.
	h, _ = coded(t)
	d, below = byAddress(t, h, 0, 170, 40)
	d.press("enter").put("func Start", "Load")
	slow := t.TempDir()
	begun := filepath.Join(slow, "begun")
	os.WriteFile(filepath.Join(slow, "smudge"), []byte("#!/bin/sh\ntrap '' TERM\ntouch '"+begun+"'\nsleep 4\ncat\n"), 0o755)
	os.WriteFile(filepath.Join(slow, "attributes"), []byte("* filter=slow\n"), 0o644)
	h.Git("config", "--global", "filter.slow.smudge", "'"+filepath.Join(slow, "smudge")+"'")
	h.Git("config", "--global", "core.attributesFile", filepath.Join(slow, "attributes"))
	d.Key("o")
	d.until("a checkout", func() bool { _, err := os.Stat(begun); return err == nil })
	d.quits(below)
	time.Sleep(5 * time.Second)
	if es, _ := os.ReadDir(below); len(es) != 0 {
		t.Error("the checkout has come back:", es)
	}
}

// Comments outlive the hidden copy, and are sent to the project of the address.
func TestAddressComments(t *testing.T) {
	for _, w := range []int{80, 170} {
		h, one, _ := pulls(t)
		h.One(one)
		h.Desk.Do(func(k *testrepo.Desk) { k.Head = one["headRefOid"].(string) })
		d, below := byAddress(t, h, 1, w, 40)
		d.has("pull request #1")
		d.goTo("also first")
		d.writes("Why this?", "a").has("Kept on this computer")
		d.quits(below)

		d, below = byAddress(t, h, 1, w, 40)
		if len(d.stored()) != 1 {
			t.Fatal("the comment is gone")
		}
		d.goTo("also first")
		d.press("C").has("Why this?").press("esc")
		d.press("S").has("Not sent: 1 comment on acme/app #1", "Send 1 comment as me? y sends")
		d.press("y").has("Sent 1 comment on #1 as me")
		if s, n := h.Desk.Seen(); n != 1 || !strings.Contains(s, "Why this?") {
			t.Error(n, s)
		}
		if n := len(d.stored()); n != 0 {
			t.Error(n, "comments are left")
		}
		d.quits(below)
	}
}

// Without a list, the address says whose comments to look for. The hidden copy
// has no remote that gh could read.
func TestAddressStrayComments(t *testing.T) {
	h, one, _ := pulls(t)
	h.One(one)
	h.Desk.Do(func(k *testrepo.Desk) { k.Head = one["headRefOid"].(string) })
	d, below := byAddress(t, h, 1, 170, 40)
	d.goTo("also first")
	d.writes("Why this?", "a")
	d.quits(below)
	h.List()
	d, below = byAddress(t, h, 0, 170, 40)
	d.has("comments that are not sent on #1")
	if !strings.Contains(h.Asked(), "repo view --json url github.com/acme/app") {
		t.Error(h.Asked())
	}
	d.quits(below)
}

// The history can arrive while the list of comments is open.
func TestAddressHistoryBehindList(t *testing.T) {
	h, one, _ := pulls(t)
	h.One(one)
	h.Desk.Do(func(k *testrepo.Desk) { k.Head = one["headRefOid"].(string) })
	d, below := byAddress(t, h, 1, 170, 40)
	d.goTo("also first")
	d.writes("Why this?", "a")
	h.Hang("fetch")
	n := h.Fetched()
	d.Key("B")
	d.until("a download", func() bool { return h.Fetched() == n+1 })
	d.Key("S")
	h.Go("fetch")
	d.settle()
	d.has("Not sent: 1 comment")
	if d.panel != nil {
		t.Error("a panel opens behind the list")
	}
	d.press("esc", "B").has("work on first")
	d.press("esc")
	d.quits(below)
}

// agedPulls has a pull request with a file whose older versions blame needs, and
// another one above it in the list.
func agedPulls(t *testing.T) *testrepo.Hub {
	h := testrepo.NewHub(t)
	for i := range 4 {
		h.Write("a.txt", numbered(60, fmt.Sprintf("%d=version %d", 10+i, i)))
		h.Write("z.txt", fmt.Sprintln("z", i))
		h.Commit(fmt.Sprint("number ", i))
	}
	one := h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": numbered(60, "30=in first")}))
	two := h.Pull(2, "The second", h.Topic("second", map[string]string{"b.txt": "in second\n"}))
	h.List(two, one)
	h.One(one)
	return h
}

// opensTwo starts to open the second pull request.
func (d *driver) opensTwo() {
	d.t.Helper()
	d.Key("3")
	d.Key("home")
	d.Key("enter")
	if d.getting != 2 {
		d.t.Fatal("opening", d.getting)
	}
}

// An older commit on its way must not hold up a pull request.
func TestAddressOpensBeforeCommit(t *testing.T) {
	h := agedPulls(t)
	d, below := byAddress(t, h, 1, 170, 40)
	d.put("line 27", "line").press("B").has("number")
	h.Hang("fetch")
	n := h.Fetched()
	d.Key("enter")
	d.until("the commit", func() bool { return h.Fetched() == n+1 })
	d.opensTwo()
	d.until("the pull request", func() bool { return h.Fetched() == n+2 })
	h.Go("fetch")
	d.settle()
	d.has("in second")
	d.quits(below)
}

// What needs a download waits until the pull request is there.
func TestAddressWaitsForPull(t *testing.T) {
	h := agedPulls(t)
	d, below := byAddress(t, h, 1, 170, 40)
	d.put("line 27", "line")
	h.Hang("common")
	n := h.Fetched()
	d.opensTwo()
	d.sideFocus = false
	for _, k := range []string{"B", "o"} {
		d.msg = ""
		d.Key(k)
		d.has("Pull request #2 is still being opened")
	}
	d.msg = ""
	d.start(query{})
	d.has("Pull request #2 is still being opened")
	if d.digging != nil || d.seeking != "" || h.Fetched() != n {
		t.Error("something else is downloaded")
	}
	h.Go("common")
	d.settle()
	d.has("in second")
	d.quits(below)
}

// Only one download runs at a time. A resting cursor must not take the turn
// from a pull request that the user opens.
func TestAddressOpensBeforeBlame(t *testing.T) {
	h := agedPulls(t)
	for _, fails := range []bool{false, true} {
		d, below := byAddress(t, h, 1, 170, 40)
		c := d.cmpDoc.compare
		if err := d.repo.History(context.Background(), c.Base, c.Commit); err != nil {
			t.Fatal(err)
		}
		d.put("line 27", "line")
		h.Hang("fetch")
		n := h.Fetched()
		d.whole = true
		d.watchLine()
		d.until("a blame", func() bool { return h.Fetched() == n+1 })
		h.Hang("common")
		d.opensTwo()
		for end := time.Now().Add(rest + 300*time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
			d.Run()
		}
		if d.asking != nil || h.Fetched() != n+1 {
			t.Error("the blame began again", h.Fetched()-n)
		}
		if fails {
			h.Fail("common", 1, "gh: not now")
		}
		h.Go("common")
		if fails {
			d.until("the blame", func() bool { return d.asking != nil })
			d.has("not now")
		} else {
			d.until("the fetch", func() bool { return h.Fetched() == n+2 })
		}
		h.Go("fetch")
		d.settle()
		if !fails {
			d.has("in second")
		}
		d.quits(below)
	}
}
