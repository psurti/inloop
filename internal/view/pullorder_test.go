package view

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/testrepo"
)

// asked describes pull requests from 9 down to 1, in GitHub's order. Those
// named are drafts.
func asked(h *testrepo.Hub, drafts ...int) (ps []map[string]any) {
	id := h.Git("rev-parse", "first")
	for n := 9; n > 0; n-- {
		p := h.Pull(n, fmt.Sprint("number ", n), id)
		for _, x := range drafts {
			if x == n {
				p["isDraft"] = true
			}
		}
		ps = append(ps, p)
	}
	return
}

// wait makes GitHub say which ones wait for the user's review.
func wait(h *testrepo.Hub, ns ...int) { h.Answer("waiting", waiting(ns...)) }

func waiting(ns ...int) string {
	var s []string
	for _, n := range ns {
		s = append(s, fmt.Sprintf(`{"number":%d}`, n))
	}
	return "[" + strings.Join(s, ",") + "]"
}

// order is the list as it is drawn.
func (d *driver) order() string {
	d.t.Helper()
	var s []string
	for y := range d.H {
		if _, after, ok := strings.Cut(d.line(y), "number "); ok {
			s = append(s, after[:1])
		}
	}
	return strings.Join(s, " ")
}

func (d *driver) ordered(want string) {
	d.t.Helper()
	if got := d.order(); got != want {
		d.t.Errorf("the order is %q, not %q", got, want)
	}
}

func (d *driver) chosenPull() int { return d.pulls[d.sel[tabCompare]].Number }

func TestPullOrder(t *testing.T) {
	h, _, _ := pulls(t)
	h.List(asked(h, 8, 5, 3)...)
	wait(h, 7, 2, 5) // 5 is also a draft
	const want = "7 2 9 6 4 1 8 5 3"
	d := review(t, h.Mine.Dir, 170, 30)
	d.ordered(want)
	if n := d.chosenPull(); n != 7 {
		t.Errorf("starts at %d", n)
	}
	for i, s := range strings.Fields(want) {
		for _, click := range []bool{false, true} {
			d.press("3")
			if !d.sideFocus {
				d.press("3")
			}
			if click {
				d.Mouse(3, d.y0()+1+2*i, "left")
				d.Mouse(3, d.y0()+1+2*i, "release")
				d.settle()
			} else {
				d.press("home")
				for range i {
					d.press("down")
				}
				d.press("enter")
			}
			if d.doc.pull == nil || fmt.Sprint(d.doc.pull.Number) != s {
				t.Errorf("row %d, click %v: does not open %s", i, click, s)
			}
		}
	}
}

// The list waits for both answers, so that its rows do not move.
func TestPullOrderWaits(t *testing.T) {
	h, _, _ := pulls(t)
	h.List(asked(h, 9)...)
	h.Hang("waiting")
	d := beginReview(t, h.Mine.Dir, 170, 30)
	d.until("GitHub is asked", func() bool { return strings.Contains(h.Asked(), "--state open") })
	for end := time.Now().Add(500 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if d.Run(); d.answered {
			t.Fatal("the list does not wait")
		}
	}
	d.has("Asking GitHub")
	wait(h, 4)
	d.settle()
	d.ordered("4 8 7 6 5 3 2 1 9")
}

func TestPullOrderLimit(t *testing.T) {
	h, _, _ := pulls(t)
	h.List(asked(h, 9)...)
	h.Hang("waiting")
	d := beginReview(t, h.Mine.Dir, 170, 30, 50*time.Millisecond)
	d.until("the list is there", func() bool { return d.answered })
	const late = "8 7 6 5 4 3 2 1 9"
	d.ordered(late)
	d.Key("down")
	wait(h, 4)
	d.settle()
	d.ordered(late)
	d.has("review")
	if n := d.chosenPull(); n != 7 {
		t.Errorf("the highlight moved to %d", n)
	}
	d.grace = time.Minute
	d.press("r")
	d.ordered("4 8 7 6 5 3 2 1 9")
	if n := d.chosenPull(); n != 7 {
		t.Errorf("after r, the highlight is on %d", n)
	}
}

func TestPullOrderFailures(t *testing.T) {
	h, _, _ := pulls(t)
	h.List(asked(h, 9)...)
	h.Fail("waiting", 1, "no")
	d := review(t, h.Mine.Dir, 170, 30) // settle ends long before the limit
	d.ordered("8 7 6 5 4 3 2 1 9")
	wait(h, 4)
	d.press("r")
	d.ordered("4 8 7 6 5 3 2 1 9")
	h.Fail("waiting", 1, "no")
	d.press("r")
	d.ordered("4 8 7 6 5 3 2 1 9")

	h, _, _ = pulls(t)
	h.Hang("waiting")
	h.Fail("list", 1, "HTTP 502")
	d = beginReview(t, h.Mine.Dir, 170, 30)
	d.until("the message is there", func() bool { return d.listErr != "" })
	d.has("HTTP 502")
	start := time.Now()
	d.Close()
	if s := time.Since(start); s > time.Second {
		t.Errorf("closing took %v", s)
	}

	h, _, _ = pulls(t) // quitting while the list waits
	h.Hang("waiting")
	d = beginReview(t, h.Mine.Dir, 170, 30)
	d.until("GitHub is asked", func() bool { return strings.Contains(h.Asked(), "--state open") })
	start = time.Now()
	d.Close()
	if s := time.Since(start); s > time.Second {
		t.Errorf("closing took %v", s)
	}
}

// A list that fails does not wait. The next answer can then be faster than the
// one before.
func TestPullOrderOldAnswer(t *testing.T) {
	h, _, _ := pulls(t)
	dir := t.TempDir()
	// The first question about reviews is answered when the test says so.
	script := fmt.Sprintf("#!/bin/sh\nPATH=%q\ncase \"$*\" in *review-requested*)\n\tif mkdir %q/first 2>/dev/null; then\n\t\twhile [ ! -e %q/go ]; do sleep 0.01; done\n\t\techo '%s'; exit\n\tfi ;;\nesac\nexec gh \"$@\"\n",
		os.Getenv("PATH"), dir, dir, waiting(1))
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	h.Fail("list", 1, "HTTP 502")
	wait(h, 4)
	d := beginReview(t, h.Mine.Dir, 170, 30)
	first := func() bool { _, err := os.Stat(dir + "/first"); return err == nil }
	d.until("the list has failed", func() bool { return d.listErr != "" && first() })
	h.List(asked(h)...)
	d.Key("r")
	const want = "4 9 8 7 6 5 3 2 1"
	d.until("the list is there", func() bool { return len(d.pulls) == 9 })
	d.ordered(want)
	os.WriteFile(dir+"/go", nil, 0o600)
	d.settle()
	if !d.waits[4] || d.waits[1] {
		t.Errorf("the old answer counts: %v", d.waits)
	}
	d.ordered(want)
}

func TestPullOrderKeepsTheHighlight(t *testing.T) {
	for _, height := range []int{30, 12} { // the lower one scrolls
		h, _, _ := pulls(t)
		h.List(asked(h, 9, 5)...)
		wait(h, 2)
		d := review(t, h.Mine.Dir, 170, height)
		at := func(what string, n int) {
			t.Helper()
			i := d.sel[tabCompare] - d.from[tabCompare]
			if d.chosenPull() != n || i < 0 || i >= d.sideRows() || !strings.Contains(d.order(), fmt.Sprint(n)) {
				t.Errorf("%d rows, %s: on %d in row %d, not on %d", height, what, d.chosenPull(), i, n)
			}
		}
		d.press("end")
		at("the last draft", 5)
		h.List(asked(h, 9)...)
		d.press("r")
		at("a draft that became ready", 5)
		wait(h, 2, 5)
		d.press("r")
		at("a review that was asked for", 5)
		d.press("enter")
		if d.doc.pull == nil || d.doc.pull.Number != 5 {
			t.Error("Enter opens another one")
		}
		d.press("3")
		wait(h, 2)
		d.press("r")
		at("a review that was given", 5)
		h.List(asked(h, 9, 5)...)
		d.press("r")
		at("a draft again", 5)
	}
}

func TestPullOrderMany(t *testing.T) {
	h, _, _ := pulls(t)
	id := h.Git("rev-parse", "first")
	var ps []map[string]any
	for i := range github.Most + 1 {
		p := h.Pull(500-i, fmt.Sprint("number ", 500-i), id)
		p["isDraft"] = i == 0
		ps = append(ps, p)
	}
	h.List(ps...)
	wait(h, 401, 400) // the second is not among the newest
	d := review(t, h.Mine.Dir, 170, 30)
	if n := d.chosenPull(); n != 401 {
		t.Errorf("starts at %d", n)
	}
	d.press("end").has("number 500", "Only the newest 100 are listed")
	d.press("up", "enter").has("number 500", "This is a draft")
}
