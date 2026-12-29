package view

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/testrepo"
)

const dot = "\u25cf"

// dotted is true if a row has a mark, a line number and then a text.
func dotted(s, text string) bool {
	return regexp.MustCompile(dot + `[ \d]*\d *[-+]? *` + regexp.QuoteMeta(text)).MatchString(s)
}

// The mark leaves all digits of a long file's numbers visible.
func TestCommentMarkInLongFile(t *testing.T) {
	for _, c := range []struct {
		line           int
		split, unified [2]string
	}{
		{1500, [2]string{dot + "1499   line 1499", dot + "1500 + changed"},
			[2]string{dot + "1499  1499   line 1499", dot + "      1500 + changed"}},
		{11500, [2]string{dot + "11499  line 11499", dot + "11500+ changed"},
			[2]string{dot + "11499 11499  line 11499", dot + "     11500 + changed"}},
		{100000, [2]string{dot + "99999  line 99999", "100000+" + dot + "changed"},
			[2]string{dot + "99999 99999  line 99999", dot + "     100000+ changed"}},
		{100500, [2]string{"100499 " + dot + "line 100499", "100500+" + dot + "changed"},
			[2]string{"100499100499 " + dot + "line 100499", dot + "     100500+ changed"}},
	} {
		t.Run(fmt.Sprint(c.line), func(t *testing.T) {
			h := testrepo.NewHub(t)
			h.Write("a.txt", numbered(c.line+20))
			h.Commit("one")
			h.Clone()
			head := h.Topic("first", map[string]string{"a.txt": numbered(c.line+20, fmt.Sprintf("%d=changed", c.line))})
			h.List(h.Pull(1, "The first", head))
			h.Threads(1, head, h.Thread("a.txt", c.line-1, "ann:before"), h.Thread("a.txt", c.line, "ann:here"))
			d := review(t, h.Mine.Dir, 170, 40)
			d.press("enter")
			see := func(key, want string) {
				t.Helper()
				if d.press(key); !strings.Contains(d.here(), want) {
					t.Errorf("%q is not in %q", want, d.here())
				}
			}
			see("N", c.split[0])
			see("N", c.split[1])
			d.press("s")
			see("P", c.unified[0])
			see("N", c.unified[1])
		})
	}
}

// talked opens a pull request with these comments. Its old text is that of
// pulls, with a line removed.
func talked(t *testing.T, w, h int, threads func(h *testrepo.Hub) []map[string]any) (*driver, *testrepo.Hub, string) {
	t.Helper()
	hub := testrepo.NewHub(t)
	hub.Write("a.txt", numbered(60))
	hub.Write("b.txt", numbered(60))
	hub.Write("doc.md", "# Title\n\nold text\n\nmore\n")
	hub.Commit("one")
	hub.Clone()
	head := hub.Topic("first", map[string]string{"a.txt": numbered(60, "30=thirty"), "b.txt": strings.Replace(numbered(60), "line 40\n", "", 1), "doc.md": "# Title\n\nnew text\n\nmore\n"})
	hub.List(hub.Pull(1, "The first", head))
	hub.Threads(1, head, threads(hub)...)
	hub.Desk.Do(func(k *testrepo.Desk) { k.Head = head })
	d := review(t, hub.Mine.Dir, w, h)
	d.press("enter")
	return d, hub, head
}

func with(m map[string]any, kv ...any) map[string]any {
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func several(h *testrepo.Hub) []map[string]any {
	done := with(h.Thread("a.txt", 31, "ann:This is resolved"), "isResolved", true)
	return []map[string]any{
		h.Thread("a.txt", 30, "ann:Why **thirty**?", "bob:Because."),
		h.Thread("a.txt", 5, "ann:On a hidden line"),
		done,
		with(h.Thread("b.txt", 40, "ann:Why remove this?"), "diffSide", "LEFT"),
		with(h.Thread("b.txt", 1, "ann:About the file"), "subjectType", "FILE"),
		with(h.Thread("doc.md", 0, "ann:An old one"), "line", nil, "originalLine", 12, "isOutdated", true),
		h.Thread("doc.md", 3, "ann:Better text"),
		h.Thread("gone.txt", 2, "ann:On a file that is restored"),
	}
}

func TestComments(t *testing.T) {
	for _, w := range []int{70, 130, 170} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			d, _, _ := talked(t, w, 40, several)
			d.has("Comments: 7 unresolved, 1 of them here", "a.txt 2 comments")
			d.goTo("thirty")
			if !dotted(d.here(), "thirty") {
				t.Errorf("no mark: %q", d.here())
			}
			d.press("down")
			if strings.Contains(d.here(), dot) {
				t.Errorf("a resolved comment is marked: %q", d.here())
			}
			d.goTo("line 40") // only the old text of b.txt has it
			for !strings.Contains(d.here(), "-") {
				d.press("down")
				d.goToNext("line 40")
			}
			if strings.Count(d.here(), dot) != 1 || !dotted(d.here(), "line 40") {
				t.Errorf("the removed line: %q", d.here())
			}

			// All of them, forwards and backwards, in the order of the screen.
			want := []string{"On a file that is restored", "On a hidden line", "Because.", "About the file", "Why remove this?", "An old one", "Better text"}
			d.press("home", "C")
			for i, s := range want {
				if i > 0 {
					d.press("N").has(fmt.Sprintf("Comment %d of 7", i+1))
				}
				d.opened()
				d.has(s)
				for k, o := range want {
					if k != i && strings.Contains(d.screen(), o) {
						t.Errorf("%q is shown with %q", o, s)
					}
				}
			}
			d.press("N").has("This is the last comment", "Better text")
			for i := len(want) - 2; i >= 0; i-- {
				d.press("P").has(want[i])
			}
			d.press("P").has("This is the first comment", want[0], "gone.txt \u00b7 on line 2")
			d.press("C").shut("after C")
			d.press("N")
			d.shut("after N without one")
			if !dotted(d.here(), "line 5") {
				t.Errorf("N went to %q", d.here())
			}
		})
	}
}

// goToNext moves down to the next row that shows a text.
func (d *driver) goToNext(s string) {
	d.t.Helper()
	for ; d.cur < d.total()-1; d.Key("down") {
		if strings.Contains(d.here(), s) {
			return
		}
	}
	d.t.Fatalf("%q does not follow", s)
}

func TestCommentPanel(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		cs := []string{"ann:See:\n\n<details><summary>More</summary>\n\nA <b>bold</b> word\n\n</details>", "bob:Try\n```suggestion\nbetter()\n```", "eve:\x1b[2J\x1b]0;x\x07 control", "spam:buy", "ann:mine"}
		x := with(h.Thread("a.txt", 30, cs...), "startLine", 28, "isOutdated", true)
		n := x["comments"].(map[string]any)["nodes"].([]map[string]any)
		with(n[3], "isMinimized", true, "minimizedReason", "spam")
		with(n[4], "state", "PENDING")
		x["comments"].(map[string]any)["totalCount"] = 25
		return []map[string]any{x, h.Thread("a.txt", 30, "zoe:A second thread")}
	})
	d.goTo("thirty")
	at, top := d.cur, d.top
	d.press("C").opened()
	if d.cur != at || d.top != top {
		t.Error("the line moved")
	}
	all := ""
	for range 10 {
		s := d.screen()
		if strings.ContainsAny(s, "\x1b\x07") {
			t.Fatal("a control character is on the screen")
		}
		all += s
		d.press("ctrl+v")
	}
	for _, s := range []string{"on lines 28 to 30 \u00b7 outdated", "It was written about: the earlier code", "ann \u00b7 2 Dec 2026", "See:", "More", "A bold word",
		"Suggested change", "better()", "Hidden on GitHub: spam", "\u00b7 not sent", "20 more on GitHub", "A second thread", "Ctrl+V shows more"} {
		if !strings.Contains(all, s) {
			t.Errorf("%q was never shown:\n%s", s, all)
		}
	}
	for _, s := range []string{"<b>", "details>", "```", "buy"} {
		if strings.Contains(all, s) {
			t.Errorf("%q was shown", s)
		}
	}
	d.press("Y")
	d.has("Copied the comment's address")
	last := d.panel.talk.top
	d.Mouse(d.panel.talk.x+3, d.panel.talk.y+1, "up")
	if d.panel == nil || d.panel.talk.top >= last {
		t.Error("the wheel does not scroll the panel")
	}
	for range 10 {
		d.press("pgup")
	}
	if d.press("Y"); d.panel == nil || d.panel.talk.top != 0 || !strings.HasSuffix(d.clip, "a.txt-30-0") {
		t.Error("not at the start", d.clip)
	}
	d.Mouse(2, 5, "down")
	d.shut("after the wheel elsewhere")
	for _, k := range []string{"esc", "ctrl+g", "q", "C"} {
		d.goTo("thirty")
		d.press("C").opened()
		if d.press(k).shut("after " + k); d.Quit || d.esc {
			t.Errorf("%s did something else too", k)
		}
	}
	d.press("C").opened()
	if d.press("enter").opened(); !dotted(d.here(), "thirty") {
		t.Errorf("Enter folds the file: %q", d.here())
	}
	d.press("down").shut("after Down")
	d.press("C").shut("on another line")
	d.has("There is no comment here")
	d.goTo("thirty")
	d.press("C", "B")
	if d.panel != nil && d.panel.talk != nil {
		t.Error("B leaves the comments open")
	}
	d.press("esc", "C").opened()
	d.press("?").has("next, previous unresolved comment")
}

// Whatever the size, the line stays visible and the panel within the screen.
func TestCommentPanelSizes(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:"+strings.Repeat("Some words of a long comment. ", 60)), h.Thread("b.txt", 59, "ann:short")}
	})
	for _, w := range []int{40, 80, 100, 170} {
		for h := 10; h < 40; h += 3 {
			d.Resize(w, h)
			d.settle()
			d.goTo("thirty")
			here := d.here()
			d.press("C").opened()
			d.has("Rows 1 to")
			if d.here() != here {
				t.Errorf("%dx%d: %q became %q", w, h, here, d.here())
			}
			d.press("N").opened()
			d.has("short")
			if !strings.Contains(d.here(), "line 60") {
				t.Errorf("%dx%d: %q", w, h, d.here())
			}
		}
	}
}

func TestCommentSides(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:On the new"), with(h.Thread("a.txt", 30, "ann:On the old"), "diffSide", "LEFT"),
			with(h.Thread("b.txt", 40, "ann:Removed"), "diffSide", "LEFT"), with(h.Thread("b.txt", 38, "ann:Context"), "diffSide", "LEFT")}
	})
	d.goTo("thirty")
	if strings.Count(d.here(), dot) != 2 {
		t.Errorf("not two marks: %q", d.here())
	}
	d.press("C").has("On the new")
	d.hasNot("On the old")
	d.press("esc", "x", "C").has("On the old")
	d.hasNot("On the new")
	d.press("esc", "x", "home", "N").has("Comment 1 of 4")
	if d.side != 0 {
		t.Error("the old side does not come first")
	}
	if d.press("N").has("Comment 2 of 4"); d.side != 1 {
		t.Error("not on the new side")
	}
	d.press("N").has("Comment 3 of 4")
	d.press("C").has("Context")
	d.press("esc", "x", "C").shut("on the side without a comment")
	d.has("The comment is on the old text. Press x")

	d.press("s", "home") // unified
	d.press("C").has("There is no comment here")
	for i, s := range []string{"On the old", "On the new", "Context", "Removed"} {
		d.press("N").has(fmt.Sprintf("Comment %d of 4", i+1))
		d.press("C").has(s)
		d.press("esc")
	}
	for i, s := range []string{"Context", "On the new", "On the old"} {
		d.press("P").has(fmt.Sprintf("Comment %d of 4", 3-i))
		d.press("C").has(s)
		d.press("esc")
	}
}

func TestCommentsBehindSomething(t *testing.T) {
	d, _, _ := talked(t, 170, 40, several)
	i := 0
	for d.doc.files[i].Path != "doc.md" {
		i++
	}
	d.rowTo(i)
	d.has("[Page]", "doc.md 2 comments")
	d.press("down", "down", "C").has("Press v for the diff")
	d.press("home", "c") // all folded
	d.press("N", "N").has("Comment 3 of 7")
	if !dotted(d.here(), "thirty") {
		t.Errorf("a folded file: %q", d.here())
	}
	d.press("N", "N", "N", "N").has("Comment 7 of 7")
	if !dotted(d.here(), "new text") {
		t.Errorf("a page: %q", d.here())
	}
	d.press("z", "P", "P", "P").has("Maximized", "Comment 4 of 7", "b.txt")
	d.press("z", "tab", "C").has("Press Tab for the code first")
	d.press("N").has("Comment 5 of 7")
	if d.sideFocus {
		t.Error("the sidebar still has the keys")
	}
}

// In a narrow window the sidebar covers the diff.
func TestCommentsFromNarrowSidebar(t *testing.T) {
	d, _, _ := talked(t, 80, 30, several)
	if d.press("tab"); !d.sideOn {
		t.Fatal("no sidebar")
	}
	d.press("N").has("Comment 2 of 7")
	if d.sideOn || !dotted(d.here(), "line 5") {
		t.Error("the sidebar still covers the line")
	}
}

// A line that inloop does not have, and a file without text.
func TestCommentsWithoutAPlace(t *testing.T) {
	d, h, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 999, "ann:Far below")}
	})
	d.press("home", "N").has("Comment 1 of 1")
	d.press("C").has("Far below", "on line 999")
	head := h.Topic("first", map[string]string{"pic": "\x00\x01"})
	h.Git("checkout", "-q", "first")
	h.Git("mv", "b.txt", "c.txt")
	head = h.Commit("rename")
	h.Git("checkout", "-q", "main")
	h.List(h.Pull(1, "The first", head))
	h.Threads(1, head, h.Thread("pic", 3, "ann:On a picture"), h.Thread("b.txt", 3, "ann:By its old name"))
	d.press("esc", "r").has("Comments: 2 unresolved")
	d.hasNot("of them here")
	d.press("home", "N", "C").has("By its old name")
	d.press("N").has("On a picture", "on line 3")
}

func TestCommentsRefresh(t *testing.T) {
	d, h, head := talked(t, 170, 40, several)
	d.goTo("thirty")
	row := d.cur - d.top
	same := func(mark bool) {
		t.Helper()
		if !strings.Contains(d.here(), "thirty") || strings.Contains(d.here(), dot) != mark || d.cur-d.top != row {
			t.Errorf("%q, row %d instead of %d", d.here(), d.cur-d.top, row)
		}
	}
	same(true)
	h.Fail("threads-1", 1, "HTTP 502")
	d.press("r").has("The comments are not refreshed: gh: HTTP 502")
	same(true)
	h.Fail("list", 1, "HTTP 502")
	d.press("r").has("The pull requests, their comments and their checks are not refreshed")
	same(true)
	h.List(h.Pull(1, "Another title", head)) // the same version in a new document
	h.Fail("threads-1", 1, "HTTP 502")
	d.press("r").has("Another title", "The comments are not refreshed")
	same(true)
	h.Threads(1, head, h.Thread("a.txt", 5, "ann:the only one"))
	d.press("r").has("Refreshed")
	same(false)
	h.Threads(1, head)
	d.press("r").press("N").has("There are no unresolved comments")
	d.press("home").has("Comments: none unresolved")

	// A new version, read while something else is open.
	next := h.Topic("first", map[string]string{"a.txt": "top\n" + numbered(60, "30=thirty")})
	h.Threads(1, next, h.Thread("a.txt", 31, "ann:again"))
	d.goTo("thirty")
	d.press("r").has("This pull request has new commits. Press r")
	same(false)
	h.List(h.Pull(1, "The first", next))
	d.press("1", "enter").press("r").press("3")
	d.goTo("thirty")
	if !strings.Contains(d.here(), dot) {
		t.Errorf("the new version has no mark: %q", d.here())
	}
}

func TestCommentsNewerThanOpened(t *testing.T) {
	d, h, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any { return nil })
	next := h.Topic("first", map[string]string{"a.txt": "top\n" + numbered(60, "30=thirty")})
	h.Threads(1, next, h.Thread("a.txt", 31, "ann:again"))
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("Press r for them", "Comments: for a newer version")
	d.press("C").has("The comments are for a newer version")
	d.press("N").has("The comments are for a newer version")
	d.hasNot(dot)
	h.List(h.Pull(1, "The first", next))
	d.press("r").has("Comments: 1 unresolved")
	if !dotted(d.screen(), "thirty") {
		t.Error("no mark")
	}
}

func TestCommentsLateOrNever(t *testing.T) {
	h, _, two := pulls(t)
	h.Threads(2, two["headRefOid"].(string), h.Thread("b.txt", 1, "ann:late"))
	h.Hang("threads-2")
	d := review(t, h.Mine.Dir, 170, 40)
	d.Key("enter")
	d.until("the diff is there", func() bool { return d.cmpDoc != nil && len(d.doc.files) == 3 && d.doc.files[2].hasText() })
	d.has("Comments: being read", "in second")
	d.Key("N")
	d.has("The comments are still being read")
	d.until("the description is formatted", func() bool { return d.pagesReady(1) }) // it can take more rows then
	d.goTo("in second")
	row := d.cur - d.top
	if s := d.screen(); !strings.Contains(s, "Comments: being read") || !strings.Contains(s, "and why") {
		t.Fatalf("too late, or too early:\n%s", s)
	}
	h.Go("threads-2")
	d.settle()
	if !dotted(d.here(), "in second") || d.cur-d.top != row {
		t.Errorf("row %d became %d: %q", row, d.cur-d.top, d.here())
	}

	// The comments of one arrive after another was opened.
	h.Hang("threads-2")
	d = review(t, h.Mine.Dir, 170, 40)
	d.Key("enter")
	d.until("the first is there", func() bool { return d.cmpDoc != nil })
	d.press("3", "down", "enter").has("The first", "Comments: none unresolved")
	h.Go("threads-2")
	d.settle()
	d.has("Comments: none unresolved")
	d.hasNot(dot)

	h.Fail("threads-2", 1, "HTTP 502")
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("in second", "The comments could not be read: gh: HTTP 502", "Comments: could not be read")
	d.press("C").has("could not be read: gh: HTTP 502")
	d.press("1", "enter", "C").has("Comments belong to the pull request. Press 3")
}

func TestCommentsElsewhere(t *testing.T) {
	h, _, _ := pulls(t)
	d := start(t, h.Mine.Dir, 170, 40)
	for _, k := range []string{"C", "N", "P"} {
		d.press(k).has("Comments are shown only in the pull requests of inloop review")
	}
	if h.Asked() != "" {
		t.Error("GitHub was asked")
	}
}

// The first screen of inloop review shows no document.
func TestCommentsBeforeOpening(t *testing.T) {
	h, _, _ := pulls(t)
	d := review(t, h.Mine.Dir, 170, 40)
	for _, k := range []string{"C", "N", "P"} {
		d.press(k).has("Comments are shown only in the pull requests of inloop review")
	}
}

// oneFile opens a pull request that changes one file and then z.txt.
func oneFile(t *testing.T, w int, name, old, new string, threads func(h *testrepo.Hub) []map[string]any) *driver {
	t.Helper()
	h := testrepo.NewHub(t)
	h.Write(name, old)
	h.Write("z.txt", "z\n")
	h.Commit("one")
	h.Clone()
	head := h.Topic("first", map[string]string{name: new, "z.txt": "zz\n"})
	h.List(h.Pull(1, "The first", head))
	h.Threads(1, head, threads(h)...)
	d := review(t, h.Mine.Dir, w, 40)
	d.press("enter")
	return d
}

// N and P start from the middle of a change on a page, and from a row that
// stands for hidden lines.
func TestCommentsFromPageAndGap(t *testing.T) {
	for _, w := range []int{90, 170} {
		start := func() *driver {
			d := oneFile(t, w, "doc.md", "# Title\n\n- a\n- b\n- c\n- d\n", "# Title\n\n- one\n- two\n- three\n- four\n", func(h *testrepo.Hub) []map[string]any {
				return []map[string]any{h.Thread("doc.md", 3, "ann:first"), h.Thread("doc.md", 6, "ann:fourth"), h.Thread("z.txt", 1, "ann:other")}
			})
			d.goTo("doc.md 2 comments")
			d.has("[Page]")
			for !strings.Contains(d.here(), "two") {
				if d.cur == d.total()-1 {
					t.Fatal("the page has no second item")
				}
				d.press("down")
			}
			return d
		}
		d := start()
		if d.press("N").has("Comment 2 of 3"); !dotted(d.here(), "- four") {
			t.Errorf("%d: N went to %q", w, d.here())
		}
		d = start()
		if d.press("P").has("Comment 1 of 3"); !dotted(d.here(), "- one") {
			t.Errorf("%d: P went to %q", w, d.here())
		}

		gap := func() *driver {
			d := oneFile(t, w, "a.txt", numbered(60), numbered(60, "20=twenty", "50=fifty"), func(h *testrepo.Hub) []map[string]any {
				return []map[string]any{h.Thread("a.txt", 20, "ann:before"), h.Thread("a.txt", 35, "ann:hidden"), h.Thread("a.txt", 50, "ann:after")}
			})
			d.goTo("twenty")
			for {
				if _, r, _ := d.row(d.cur); r.kind == kGap {
					return d
				}
				d.press("down")
			}
		}
		d = gap()
		if d.press("N").has("Comment 2 of 3"); !dotted(d.here(), "line 35") {
			t.Errorf("%d: N went to %q", w, d.here())
		}
		d = gap()
		if d.press("P").has("Comment 1 of 3"); !dotted(d.here(), "twenty") {
			t.Errorf("%d: P went to %q", w, d.here())
		}
	}
}

// The order in a file is known only once it is loaded.
func TestCommentsInLargeFile(t *testing.T) {
	old := numbered(500_000)
	d := oneFile(t, 170, "big.txt", old, strings.Repeat("added\n", 1000)+old, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{with(h.Thread("big.txt", 100, "ann:On the old"), "diffSide", "LEFT"), h.Thread("big.txt", 140, "ann:On the new"), h.Thread("z.txt", 1, "ann:other")}
	})
	if f := d.doc.files[2]; !f.tooLarge || f.loaded {
		t.Fatal("the file is not large")
	}
	d.press("home", "C")
	d.press("N").has("Comment 1 of 3")
	if !dotted(d.here(), "added") {
		t.Errorf("N went to %q", d.here())
	}
	d.press("N").has("Comment 2 of 3")
	if d.side != 0 || !dotted(d.here(), "line 100") {
		t.Errorf("N went to %q", d.here())
	}
	d.press("N").has("Comment 3 of 3")

	// Backwards, and with the panel.
	d = oneFile(t, 170, "big.txt", old, strings.Repeat("added\n", 1000)+old, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{with(h.Thread("big.txt", 100, "ann:On the old"), "diffSide", "LEFT"), h.Thread("big.txt", 140, "ann:On the new"), h.Thread("z.txt", 1, "ann:other")}
	})
	d.goTo("zz")
	d.press("C").opened()
	d.press("P").opened()
	d.has("Comment 2 of 3", "On the old")
}

// A range can begin in the old text and end in the new.
func TestCommentAcrossSides(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{with(h.Thread("a.txt", 30, "ann:both"), "startLine", 30, "startDiffSide", "LEFT")}
	})
	d.goTo("thirty")
	d.press("C").has("on line 30 of the old text to line 30 of the new text")
}

func TestCommentsMoreThanRead(t *testing.T) {
	h, _, two := pulls(t)
	head := two["headRefOid"].(string)
	fill := func(resolved bool) {
		for i := range 10 {
			var ts []map[string]any
			for range 100 {
				ts = append(ts, with(h.Thread("b.txt", 1, "ann:x"), "isResolved", resolved))
			}
			name := fmt.Sprint("threads-p", i)
			if i == 0 {
				name = "threads-2"
			}
			h.Answer(name, h.ThreadsPage(head, fmt.Sprint("p", i+1), ts...))
		}
	}
	fill(false)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("Comments: 1000 unresolved, in the first 1000")
	fill(true)
	d.press("r").has("Comments: none unresolved, in the first 1000")
	d.press("N").has("There are no unresolved comments in the first 1000")
}

// The pull request opens in an older version, and the newer one cannot be read.
func TestCommentsNewerFails(t *testing.T) {
	h, _, two := pulls(t)
	d := review(t, h.Mine.Dir, 170, 40)
	n := h.Fetched()
	h.Hang("fetch")
	d.Key("enter")
	d.until("fetching", func() bool { return h.Fetched() == n+1 })
	gone := strings.Repeat("1", 40)
	two["headRefOid"] = gone
	h.List(two)
	d.Key("r")
	d.until("listed", func() bool { return len(d.pulls) == 1 && d.pulls[0].HeadID == gone })
	h.Go("fetch")
	d.settle()
	d.has("in second", "The pull request is not refreshed", "Comments: could not be read")
	d.press("C").has("The comments could not be read: ")
}

// Comments that could not be read are read after the pull request was closed.
func TestCommentsOfClosed(t *testing.T) {
	h, one, two := pulls(t)
	h.Threads(2, two["headRefOid"].(string), h.Thread("b.txt", 1, "ann:late"))
	b := h.ThreadsPage(two["headRefOid"].(string), "", h.Thread("b.txt", 1, "ann:late"))
	h.Fail("threads-2", 1, "HTTP 502")
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("Comments: could not be read")
	h.Answer("threads-2", b)
	h.List(one)
	two["state"] = "MERGED"
	s, _ := json.Marshal(two)
	h.Answer("one", string(s))
	d.press("r").has("This pull request has been merged", "Comments: 1 unresolved")
}

// A closed pull request never gets a newer version, so r cannot help.
func TestCommentsOfClosedAndNewer(t *testing.T) {
	h, one, two := pulls(t)
	next := h.Topic("second", map[string]string{"b.txt": "newer second\n"})
	h.Threads(2, next, h.Thread("b.txt", 1, "ann:late"))
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("Press r for them", "Comments: for a newer version")
	h.List(one)
	two["state"], two["headRefOid"] = "MERGED", next
	s, _ := json.Marshal(two)
	h.Answer("one", string(s))
	for range 2 {
		d.press("r").has("This pull request has been merged", "Comments: for a newer version")
	}
	d.press("N").has("which inloop cannot show. The pull request has been merged")
	d.hasNot("Press r")

	// It was reopened.
	two["state"] = "OPEN"
	h.List(one, two)
	d.press("r").has("newer second", "Comments: 1 unresolved")
}

// Keys and the wheel can come before the panel is drawn.
func TestCommentPanelBeforeDrawing(t *testing.T) {
	d, _, _ := talked(t, 170, 30, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:"+strings.Repeat("Some words of a long comment. ", 200))}
	})
	d.goTo("thirty")
	at := d.cur
	d.Key("C")
	d.Key("pgdown")
	if d.panel == nil || d.panel.talk.top == 0 || d.cur != at {
		t.Fatal("Page Down did not scroll the panel")
	}
	d.settle()
	d.screen()
	top := d.panel.talk.top
	d.panel.talk.rows = nil // as when the formatted text arrives
	d.Mouse(d.panel.talk.x+3, d.panel.talk.y+1, "up")
	if d.panel == nil || d.panel.talk.top >= top || d.cur != at {
		t.Fatal("the wheel did not scroll the panel")
	}
}

// While N waits for a file, the comments or the whole document can change.
func TestCommentsChangeWhileLoading(t *testing.T) {
	old := numbered(500_000)
	begin := func(t *testing.T) (*driver, *testrepo.Hub, string) {
		h := testrepo.NewHub(t)
		h.Write("big.txt", old)
		h.Write("z.txt", "z\n")
		h.Commit("one")
		h.Clone()
		head := h.Topic("first", map[string]string{"big.txt": "added\n" + old, "z.txt": "zz\n"})
		h.List(h.Pull(1, "The first", head))
		h.Threads(1, head, h.Thread("big.txt", 1, "ann:here"))
		d := review(t, h.Mine.Dir, 170, 40)
		d.press("enter", "home")
		h.Hang("list")
		d.Key("r")
		d.loading = 3 // as if other files were being loaded
		d.Key("N")
		if d.goal == nil || !d.goal.load {
			t.Fatal("N does not wait for the file")
		}
		return d, h, head
	}
	t.Run("resolved", func(t *testing.T) {
		d, h, head := begin(t)
		h.Threads(1, head)
		h.List(h.Pull(1, "The first", head))
		d.until("resolved", func() bool { return d.doc.talk.total == 0 })
		if d.goal == nil {
			t.Fatal("the file was loaded too early")
		}
		d.loading = 0
		d.schedule()
		d.settle()
		d.has("There are no unresolved comments")
		d.hasNot("This is the last comment")
	})
	t.Run("moved", func(t *testing.T) {
		d, h, _ := begin(t)
		next := h.Topic("first", map[string]string{"a.txt": "new\n"})
		h.Threads(1, next, h.Thread("big.txt", 1, "ann:here"))
		h.Hang("threads-1")
		h.List(h.Pull(1, "The first", next))
		d.until("there", func() bool { return len(d.doc.files) == 5 && d.goal == nil })
		if f, _, _ := d.row(d.cur); f.Path != "big.txt" {
			t.Errorf("N went to %s", f.Path)
		}
		d.has("The comments are still being read")
		h.Go("threads-1")
		d.settle()
		if d.press("N").has("Comment 1 of 1"); !dotted(d.here(), "added") {
			t.Errorf("N went to %q", d.here())
		}
	})
	t.Run("gone", func(t *testing.T) {
		d, h, _ := begin(t)
		next := h.Topic("first", map[string]string{"big.txt": old})
		h.Threads(1, next)
		h.List(h.Pull(1, "The first", next))
		d.settle()
		d.has("big.txt is not listed any more")
	})
}

// A newer version arrives while a commit is open. Backspace leads to it.
func TestCommentsAfterBackspace(t *testing.T) {
	d, h, _ := talked(t, 170, 40, several)
	d.goTo("thirty")
	next := h.Topic("first", map[string]string{"a.txt": numbered(60, "30=thirty", "31=newer")})
	h.Threads(1, next, h.Thread("a.txt", 31, "ann:again"))
	h.List(h.Pull(1, "The first", next))
	n := h.Fetched()
	h.Hang("fetch")
	d.Key("r")
	d.until("fetching", func() bool { return h.Fetched() == n+1 })
	d.Key("B")
	d.until("the message is there", func() bool { return strings.Contains(d.screen(), "work on first") })
	d.Key("enter")
	d.until("the commit is open", func() bool { return d.doc.commit != nil })
	h.Go("fetch")
	d.settle()
	if d.fresh == nil {
		t.Fatal("the new version does not wait")
	}
	d.press("backspace").has("newer", "Comments: 1 unresolved")
	if !strings.Contains(d.here(), "thirty") {
		t.Errorf("back at %q", d.here())
	}
	if d.press("N"); !dotted(d.here(), "newer") {
		t.Errorf("N went to %q", d.here())
	}
}

// If a text cannot be formatted, it is shown as it was written.
func TestCommentAsWritten(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:<b>raw</b> \x1b[31m", "bob:")}
	})
	for _, f := range d.doc.files {
		for _, th := range d.doc.talk.of[f] {
			d.doc.talk.docs[th.Comments[0].Body] = nil
		}
	}
	d.goTo("thirty")
	d.press("C").has("<b>raw</b>", "This comment has no text")
	if strings.Contains(d.screen(), "\x1b") {
		t.Error("a control character is on the screen")
	}
}

// earlier makes a thread that was written on another version, on a line of it.
func earlier(h *testrepo.Hub, path string, line int, hunk, text string, kv ...any) map[string]any {
	x := with(h.Thread(path, line, "ann:"+text), kv...)
	with(x["comments"].(map[string]any)["nodes"].([]map[string]any)[0], "commit", map[string]any{"oid": strings.Repeat("1", 40)}, "diffHunk", hunk)
	return x
}

// GitHub gives the old line for a comment on an earlier version. It is shown
// beside its code, or at the header if that is not certain.
func TestCommentOnEarlierVersion(t *testing.T) {
	const top = "@@ -17,7 +17,7 @@\n"
	for _, w := range []int{70, 170} {
		d, _, _ := talked(t, w, 40, func(h *testrepo.Hub) []map[string]any {
			return []map[string]any{
				earlier(h, "a.txt", 20, top+" line 27\n line 28\n line 29\n-line 30\n+thirty", "It moved"),
				earlier(h, "a.txt", 23, top+" line 28\n line 29\n-line 30\n+thirty\n line 31\n line 32\n line 33", "Several lines", "startLine", 31, "originalStartLine", 21),
				earlier(h, "a.txt", 29, top+" line 26\n line 27\n line 28\n+something else", "It is gone"),
				earlier(h, "b.txt", 35, top+" line 37\n line 38\n line 39\n-line 40", "On the old text", "diffSide", "LEFT"),
				earlier(h, "gone.txt", 2, top+" line 1\n+line 2", "On a restored file"),
			}
		})
		d.has("Comments: 5 unresolved, 1 of them here")
		if n := strings.Count(d.screen(), dot); n != 3 {
			t.Errorf("%d marks:\n%s", n, d.screen())
		}
		d.goTo("thirty")
		if !dotted(d.here(), "thirty") {
			t.Errorf("no mark: %q", d.here())
		}
		d.press("C").opened()
		d.has("It moved")
		d.hasNot("earlier version")
		d.press("esc", "N", "C").has("Several lines", "on lines 31 to 33")
		if !dotted(d.here(), "line 33") {
			t.Errorf("no mark: %q", d.here())
		}
		d.press("esc", "N", "C").has("On the old text")
		if !strings.Contains(d.here(), "line 40") {
			t.Errorf("no mark: %q", d.here())
		}
		d.press("esc", "home", "C").has("On a restored file", "gone.txt \u00b7 was on line 2 \u00b7 written on an earlier version")
		d.press("esc", "N", "C").has("It is gone", "was on line 29 \u00b7 written on an earlier version", "It was written about: something else")
	}
}

func TestFindEarlier(t *testing.T) {
	text := strings.Split("a b c } x a b c } y q b c } z only", " ")
	for _, c := range []struct {
		hunk     string
		more     int
		from, to int
	}{
		{"x a b c }", 0, 9, 9},
		{"y a b c }", 0, 0, 0}, // twice, and never all of it
		{"a b c }", 0, 0, 0},
		{"q b c }", 0, 14, 14},
		{"? c } z", 0, 0, 0}, // the lines before have changed
		{"b c } z", 1, 14, 15},
		{"? c } z", 1, 0, 0},
		{"only", 0, 16, 16}, // where the hunk begins
		{"}", 0, 0, 0},
		{"a", 1, 0, 0},
		{"", 0, 0, 0},
	} {
		x := &github.Thread{Side: 1, FirstSide: 1, WasFirst: 50, WasLine: 50 + c.more, Hunk: strings.Fields(c.hunk)}
		if from, to := findEarlier(text, x); from != c.from || to != c.to {
			t.Errorf("%q: %d to %d", c.hunk, from, to)
		}
	}
	x := &github.Thread{Side: 1, FirstSide: 0, WasFirst: 50, WasLine: 50, Hunk: []string{"only"}}
	if _, to := findEarlier(text, x); to != 0 {
		t.Error("a range across both sides")
	}
}
