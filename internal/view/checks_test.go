package view

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/testrepo"
)

// checked opens the second pull request of pulls, with these checks.
func checked(t *testing.T, w, height int, cs func(h *testrepo.Hub) []map[string]any) (*driver, *testrepo.Hub, string) {
	t.Helper()
	h, _, two := pulls(t)
	head := two["headRefOid"].(string)
	h.Checks(head, cs(h)...)
	d := review(t, h.Mine.Dir, w, height)
	d.press("enter")
	return d, h, head
}

func TestChecks(t *testing.T) {
	for _, w := range []int{70, 170} {
		d, h, head := checked(t, w, 40, func(h *testrepo.Hub) []map[string]any {
			return []map[string]any{h.Check("Tests", "Mac", 1, "SUCCESS"), h.Check("Tests", "Linux", 1, "FAILURE"), h.Check("Lint", "markdown", 1, "CANCELLED"),
				h.Check("Lint", "go", 1, "SKIPPED"), h.Check("Agree", "to\nterms \x1b[31m", 1, "ACTION_REQUIRED"), h.Status("ci/old", "FAILURE", "")}
		})
		d.has("Checks:   3 failed, 1 cancelled, 1 passed, 1 skipped", "needs action    Agree / to terms", "failed          Tests / Linux", "failed          ci/old", "cancelled       Lint / markdown", "in second")
		d.hasNot("skipped at", "passed at", "Tests / Mac", "\x1b", "more\n")

		if m := d.doc.files[0]; !strings.HasPrefix(m.text.Line(int32(m.meta+1)), "The second") {
			t.Errorf("the title is not where the header ends: %q", m.text.Line(int32(m.meta+1)))
		}
		d.goTo("Tests / Linux")
		if d.press("Y"); d.clip != "https://github.com/acme/app/actions/runs/1/job/Linux" {
			t.Errorf("copied %q", d.clip)
		}
		d.has("Copied the check's address")
		d.clip = ""
		d.goTo("ci/old")
		if d.press("Y").has("GitHub gives no address for this check"); d.clip != "" {
			t.Errorf("copied %q", d.clip)
		}
		for _, s := range []string{"Checks:", "Comments:", "pull request #2", "What it does"} {
			d.clip = ""
			d.goTo(s)
			if d.press("Y"); !strings.HasSuffix(d.clip, "/acme/app/pull/2") {
				t.Errorf("on %q: copied %q", s, d.clip)
			}
		}

		h.Checks(head, h.Check("Tests", "Linux", 2, ""), h.Status("ci/new", "SUCCESS", ""))
		d.press("r")
		if s := d.screen(); !regexp.MustCompile(`Checks:   1 not finished, 1 passed at \d\d:\d\d`).MatchString(s) || strings.Contains(s, "Tests / Linux") {
			t.Error(s)
		}
		h.Checks(head, h.Check("Tests", "Linux", 2, "SUCCESS"), h.Suite("Release", 3, 0, "ACTION_REQUIRED"))
		d.press("r").has("Checks:   1 waiting for approval, 1 passed at", "needs approval  Release")
		h.Checks(head)
		d.press("r").has("Checks:   none")
	}
}

func TestChecksMany(t *testing.T) {
	d, _, _ := checked(t, 170, 50, func(h *testrepo.Hub) (cs []map[string]any) {
		for i := range 15 {
			cs = append(cs, h.Check("Tests", fmt.Sprintf("job%02d", i), 1, "FAILURE"))
		}
		return append(cs, h.Check("Tests", "stopped", 1, "CANCELLED"))
	})
	d.has("15 failed, 1 cancelled", "job00", "job09", "and 6 more")
	d.hasNot("job10", "stopped")
	d.goTo("and 6 more")
	if d.press("Y"); !strings.HasSuffix(d.clip, "/pull/2") {
		t.Errorf("copied %q", d.clip)
	}
}

func TestChecksMoreThanRead(t *testing.T) {
	h, _, two := pulls(t)
	for i := range 10 {
		var cs []map[string]any
		for k := range 100 {
			cs = append(cs, h.Check("w", fmt.Sprint(i, "-", k), 1, "SUCCESS"))
		}
		name := fmt.Sprint("checks-p", i)
		if i == 0 {
			name = "checks-" + two["headRefOid"].(string)
		}
		h.Answer(name, h.ChecksPage(fmt.Sprint("p", i+1), cs...))
	}
	review(t, h.Mine.Dir, 170, 40).press("enter").has("Checks:   1000 passed, in the first 1000")
}

// The current line, a selection and the ways back stay where they are when rows
// come and go above them.
func TestChecksKeepTheLine(t *testing.T) {
	h, one, two := pulls(t)
	two["body"] = "" // the title and a note stand below the checks, in the same text
	head := two["headRefOid"].(string)
	h.List(two, one)
	name := "checks-" + head
	h.Hang(name)
	fail := []map[string]any{h.Check("Tests", "a", 1, "FAILURE"), h.Check("Tests", "b", 1, "FAILURE"), h.Check("Tests", "c", 1, "FAILURE")}
	d := review(t, h.Mine.Dir, 170, 13)
	d.Key("enter")
	d.until("the diff is there", func() bool { return d.cmpDoc != nil && len(d.doc.files) == 2 && d.doc.files[1].hasText() })
	d.has("Checks:   being read")
	d.goTo("It has no description")
	row := d.cur - d.top
	d.Key("m")
	d.Key("up")
	d.Key("up")
	at := d.here()
	h.Checks(head, fail...)
	d.settle()
	d.has("Tests / c")
	if d.here() != at || d.cur-d.top != row-2 || !strings.Contains(d.here(), "\u2502  The second") {
		t.Errorf("%q in row %d became %q in row %d", at, row-2, d.here(), d.cur-d.top)
	}
	if d.press("y"); strings.Count(d.clip, "\n") > 3 || !strings.Contains(d.clip, "It has no description") || !strings.Contains(d.clip, "The second") {
		t.Errorf("copied %q", d.clip)
	}

	// A failed check that the cursor is on passes.
	d.goTo("Tests / c")
	h.Checks(head, h.Check("Tests", "c", 2, "SUCCESS"))
	if d.press("r"); !strings.Contains(d.here(), "Checks:   1 passed") {
		t.Errorf("the cursor is on %q", d.here())
	}

	// They arrive while something else is open.
	d.goTo("It has no description")
	h.Checks(head, fail...)
	h.Hang(name)
	d.Key("r")
	d.Key("1")
	d.Key("enter")
	h.Go(name)
	d.settle()
	if d.press("3"); !strings.Contains(d.here(), "It has no description") {
		t.Errorf("3 leads to %q", d.here())
	}

	// The same by Backspace, and with a search open.
	h.Checks(head)
	h.Hang(name)
	d.Key("r")
	d.visit()
	d.enterDoc(&document{title: "Unchanged file", still: true, site: d.siteOf(d.doc), home: d.doc, files: []*file{d.doc.files[1]}})
	h.Go(name)
	d.settle()
	if d.press("backspace").has("Checks:   none"); !strings.Contains(d.here(), "It has no description") {
		t.Errorf("Backspace leads to %q", d.here())
	}
	h.Checks(head, fail...)
	h.Hang(name)
	d.Key("r")
	d.Key("/")
	d.Key("z")
	h.Go(name)
	d.settle()
	if d.press("esc").has("Tests / c"); !strings.Contains(d.here(), "It has no description") {
		t.Errorf("Esc leads to %q", d.here())
	}
}

func TestChecksRefresh(t *testing.T) {
	d, h, head := checked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Check("Tests", "Linux", 1, "FAILURE")}
	})
	name := "checks-" + head
	h.Fail(name, 1, "HTTP 502")
	d.press("r").has("The checks are not refreshed: gh: HTTP 502", "Checks:   1 failed")

	// The same version with another title is a new document.
	one, two := h.Pull(1, "The first", h.Git("rev-parse", "first")), h.Pull(2, "Another title", head)
	h.List(two, one)
	d.press("r").has("Another title", "The checks are not refreshed", "Checks:   1 failed", "Tests / Linux")

	// New commits: the earlier result is gone at once.
	next := h.Topic("second", map[string]string{"b.txt": "newer second\n"})
	h.Checks(next, h.Check("Tests", "Linux", 2, "SUCCESS"))
	h.Hang("checks-" + next)
	two = h.Pull(2, "Another title", next)
	h.List(two, one)
	d.Key("r")
	d.until("the new version is there", func() bool { return d.doc.pull != nil && d.doc.pull.HeadID == next })
	d.has("Checks:   being read")
	d.hasNot("Tests / Linux")
	h.Go("checks-" + next)
	d.settle()
	d.has("Checks:   1 passed")

	// It is merged. The checks after that count too.
	h.List(one)
	two["state"] = "MERGED"
	b, _ := json.Marshal(two)
	h.Answer("one", string(b))
	h.Checks(next, h.Check("Tests", "Linux", 3, "FAILURE"))
	d.press("r").has("This pull request has been merged", "Checks:   1 failed")
}

func TestChecksFailOrLate(t *testing.T) {
	h, _, two := pulls(t)
	name := "checks-" + two["headRefOid"].(string)
	h.Fail(name, 1, "Resource not accessible")
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("The checks could not be read: gh: Resource not accessible", "Checks:   could not be read", "Comments: none unresolved", "in second")
	h.Fail(name, 1, "HTTP 502")
	d.Key("r")
	d.settle()
	d.has("Checks:   could not be read")
	h.Checks(two["headRefOid"].(string))
	d.press("r").has("Checks:   none")

	// Those of one arrive after another was opened.
	h.Checks(two["headRefOid"].(string), h.Check("Tests", "Linux", 1, "FAILURE"))
	h.Hang(name)
	d = review(t, h.Mine.Dir, 170, 40)
	d.Key("enter")
	d.until("the first is there", func() bool { return d.cmpDoc != nil })
	d.press("3", "down", "enter").has("The first", "Checks:   none")
	h.Go(name)
	d.settle()
	d.has("Checks:   none")
}

// The cursor follows the check that it is on.
func TestChecksFollowTheCheck(t *testing.T) {
	d, h, head := checked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Check("Tests", "Linux", 1, "FAILURE"), h.Check("Tests", "Mac", 1, "FAILURE")}
	})
	d.goTo("Tests / Linux")
	h.Checks(head, h.Check("Tests", "Android", 2, "FAILURE"), h.Check("Tests", "Linux", 2, "FAILURE"), h.Check("Tests", "Mac", 1, "FAILURE"))
	if d.press("r").press("Y"); !strings.Contains(d.here(), "Tests / Linux") || !strings.HasSuffix(d.clip, "runs/2/job/Linux") {
		t.Errorf("on %q, copied %q", d.here(), d.clip)
	}
	// It is cancelled now, and so comes last.
	h.Checks(head, h.Check("Tests", "Android", 2, "FAILURE"), h.Check("Tests", "Linux", 3, "CANCELLED"), h.Check("Tests", "Mac", 1, "FAILURE"))
	if d.press("r").press("Y"); !strings.Contains(d.here(), "cancelled       Tests / Linux") || !strings.HasSuffix(d.clip, "runs/3/job/Linux") {
		t.Errorf("on %q, copied %q", d.here(), d.clip)
	}
	h.Checks(head, h.Check("Tests", "Android", 2, "FAILURE"), h.Check("Tests", "Mac", 1, "FAILURE"))
	if d.press("r"); !strings.Contains(d.here(), "Checks:   2 failed") {
		t.Errorf("on %q", d.here())
	}

	many := func(n int) (cs []map[string]any) {
		for i := range n {
			cs = append(cs, h.Check("Tests", fmt.Sprintf("job%02d", i), 1, "FAILURE"))
		}
		return cs
	}
	h.Checks(head, many(12)...)
	d.press("r")
	d.goTo("and 2 more")
	h.Checks(head, many(14)...)
	if d.press("r"); !strings.Contains(d.here(), "and 4 more") {
		t.Errorf("on %q", d.here())
	}
	h.Checks(head, many(10)...)
	if d.press("r"); !strings.Contains(d.here(), "Checks:   10 failed") {
		t.Errorf("on %q", d.here())
	}
}

// Places in the text at the top stay right when a refresh brings a new document
// or when checks arrive while that text is maximized.
func TestChecksKeepOtherPlaces(t *testing.T) {
	const note = "It has no description"
	begin := func(t *testing.T, height int) (d *driver, h *testrepo.Hub, one, two map[string]any, fail []map[string]any) {
		h, one, two = pulls(t)
		two["body"] = ""
		h.List(two, one)
		fail = []map[string]any{h.Check("Tests", "a", 1, "FAILURE"), h.Check("Tests", "b", 1, "FAILURE"), h.Check("Tests", "c", 1, "FAILURE")}
		h.Checks(two["headRefOid"].(string), fail...)
		d = review(t, h.Mine.Dir, 170, height)
		d.press("enter")
		d.goTo(note)
		return
	}
	t.Run("search", func(t *testing.T) {
		d, h, one, two, _ := begin(t, 40)
		two["title"] = "Another title"
		h.List(two, one)
		h.Hang("list")
		d.Key("r")
		d.Key("/")
		d.Key("z")
		h.Go("list")
		d.settle()
		if d.press("esc").has("Another title", "3 failed"); !strings.Contains(d.here(), note) {
			t.Errorf("Esc leads to %q", d.here())
		}
	})
	for _, name := range []string{"backspace", "forward"} {
		t.Run(name, func(t *testing.T) {
			d, h, one, _, _ := begin(t, 40)
			d.visit()
			if name == "forward" {
				d.back, d.ahead = d.ahead, d.back
			}
			next := h.Topic("second", map[string]string{"b.txt": "newer second\n"})
			two := h.Pull(2, "The second", next)
			two["body"] = ""
			h.List(two, one)
			d.press("r", "home").has("Checks:   none")
			if name == "forward" {
				d.press("ctrl+c", "/")
			} else {
				d.press("backspace")
			}
			if !strings.Contains(d.here(), note) {
				t.Errorf("it leads to %q", d.here())
			}
		})
	}
	t.Run("maximized", func(t *testing.T) {
		d, h, _, two, fail := begin(t, 12)
		row := d.cur - d.top
		d.press("z")
		h.Checks(two["headRefOid"].(string), append(fail, h.Check("Tests", "d", 1, "FAILURE"), h.Check("Tests", "e", 1, "FAILURE"))...)
		d.press("r")
		if d.maxAt.unit != d.mark().unit {
			t.Errorf("the place is %d, not %d", d.maxAt.unit, d.mark().unit)
		}
		if d.press("z"); !strings.Contains(d.here(), note) || d.cur-d.top != row {
			t.Errorf("%q in row %d, not %d", d.here(), d.cur-d.top, row)
		}
	})
}
