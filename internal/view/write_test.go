package view

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/draft"
	"github.com/psurti/inloop/internal/testrepo"
)

const ring = "\u25cb"

// writes presses keys that open the editor, and gives it a text to save.
func (d *driver) writes(text string, keys ...string) *driver {
	d.t.Helper()
	return d.ends(func(string) string { return text }, nil, keys...)
}

func (d *driver) ends(change func(string) string, err error, keys ...string) *driver {
	d.t.Helper()
	d.press(keys...)
	if d.Edit == nil || !d.Edit.Wait || filepath.Base(d.Edit.Path) != "comment.md" {
		d.t.Fatalf("no editor after %q: %s", keys, d.screen())
	}
	e := d.Edit
	d.Edit = nil
	if change != nil {
		b, _ := os.ReadFile(e.Path)
		os.WriteFile(e.Path, []byte(change(string(b))), 0o600)
	}
	d.Edited("", err)
	d.settle()
	return d
}

// slowly is writes for an editor that stays open for a while.
func (d *driver) slowly(text string, keys ...string) *driver {
	d.t.Helper()
	d.press(keys...)
	if d.Edit == nil {
		d.t.Fatalf("no editor after %q: %s", keys, d.screen())
	}
	e := d.Edit
	d.Edit = nil
	os.WriteFile(e.Path, []byte(text), 0o600)
	time.Sleep(quick)
	d.Edited("", nil)
	d.settle()
	return d
}

// refuses presses keys that must not open the editor.
func (d *driver) refuses(why string, keys ...string) {
	d.t.Helper()
	if d.press(keys...); d.Edit != nil {
		d.t.Fatalf("%q opens the editor", keys)
	}
	d.has(why)
}

func (d *driver) stored() []*draft.Draft {
	d.t.Helper()
	s, err := draft.New(support(d.t), "https://github.com/acme/app/pull/1")
	if err != nil {
		d.t.Fatal(err)
	}
	ds, err := s.List()
	if err != nil {
		d.t.Fatal(err)
	}
	return ds
}

// about checks what the only draft is about: side and line of both ends.
func (d *driver) about(side, first, endSide, last int) {
	d.t.Helper()
	ds := d.stored()
	if len(ds) != 1 {
		d.t.Fatalf("%d drafts", len(ds))
	}
	a, x := ds[0].First()
	b, y := ds[0].Last()
	if a != first || b != last || x != side || y != endSide {
		d.t.Errorf("from %d on side %d to %d on side %d", a, x, b, y)
	}
}

func ringed(s, text string) bool {
	return dotted(strings.ReplaceAll(s, ring, dot), text) && !strings.Contains(s, dot)
}

func none(h *testrepo.Hub) []map[string]any { return nil }

func TestWriteComment(t *testing.T) {
	for _, w := range []int{70, 170} {
		d, h, _ := talked(t, w, 40, none)
		d.goTo("thirty")
		at, top := d.cur, d.top
		d.writes("Why **thirty**?\n", "a").has("It is not sent", "a.txt 1 not sent")
		if d.cur != at || d.top != top || !ringed(d.here(), "thirty") {
			t.Errorf("%q", d.here())
		}
		d.about(1, 30, 1, 30)
		d.press("C").opened()
		d.has("You \u00b7", "\u00b7 not sent", "Why thirty?")
		d.press("Y")
		if d.clip != "Why **thirty**?" {
			t.Errorf("copied %q", d.clip)
		}
		d.press("esc", "home").has("Comments: none unresolved, 1 not sent")
		d.press("N").has("Comment 1 of 1")
		if !ringed(d.here(), "thirty") {
			t.Errorf("N goes to %q", d.here())
		}

		// The same key changes it, and an empty text drops it.
		d.ends(func(s string) string {
			if s != "Why **thirty**?\n" {
				t.Errorf("the editor shows %q", s)
			}
			return "Better"
		}, nil, "a")
		if ds := d.stored(); len(ds) != 1 || ds[0].Text != "Better" {
			t.Errorf("%+v", ds)
		}
		d.press("C").has("Better")
		d.press("esc").writes(" \n", "a").has("Dropped")
		if len(d.stored()) > 0 || strings.Contains(d.here(), ring) {
			t.Errorf("%q", d.here())
		}
		if s := h.Asked(); strings.Contains(s, "mutation") {
			t.Error(s)
		}
	}
}

func TestWriteEditor(t *testing.T) {
	d, _, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	left := func(n int) {
		t.Helper()
		fs, _ := filepath.Glob(filepath.Join(support(t), "comments/github.com/acme/app/pull/1/writing/*/comment.md"))
		if len(fs) != n || len(d.stored()) > 0 {
			t.Fatalf("%q, and %d drafts", fs, len(d.stored()))
		}
	}
	// It returned at once, and the user writes in its window afterwards.
	d.ends(nil, nil, "a").has("returned at once")
	left(1)
	fs, _ := filepath.Glob(filepath.Join(support(t), "comments/github.com/acme/app/pull/1/writing/*/comment.md"))
	os.WriteFile(fs[0], []byte("late"), 0o600)
	d.ends(nil, nil, "a").has("It is not sent")
	if ds := d.stored(); len(ds) != 1 || ds[0].Text != "late" {
		t.Fatalf("%+v", ds)
	}
	// That window is still open, and the user writes more.
	if err := os.WriteFile(fs[0], []byte("late and later"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.ends(nil, nil, "a").has("It is not sent")
	if ds := d.stored(); len(ds) != 1 || ds[0].Text != "late and later" {
		t.Fatalf("%+v", ds)
	}
	d.slowly("", "a").has("Dropped")
	left(0)

	d.ends(nil, errors.New("exit status 1"), "a").has("The editor failed")
	left(0)
	d.ends(func(string) string { return "half" }, errors.New("exit status 1"), "a").has("again for the text")
	left(1)
	d.slowly("half done", "a")
	if ds := d.stored(); len(ds) != 1 || ds[0].Text != "half done" {
		t.Fatalf("%+v", ds)
	}
	d.ends(func(s string) string { return "" }, errors.New("exit status 1"), "a") // it does not drop
	if ds := d.stored(); len(ds) != 1 || ds[0].Text != "half done" {
		t.Fatalf("%+v", ds)
	}

	// Closing it later without writing is no comment.
	d.press("down", "a")
	e := d.Edit
	d.Edit = nil
	time.Sleep(quick)
	d.Edited("", nil)
	d.settle()
	d.has("Nothing was written")
	// If its window is open all the same, what comes later is not lost.
	if err := os.WriteFile(e.Path, []byte("much later"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.slowly("much later", "a").has("It is not sent")
	if ds := d.stored(); len(ds) != 2 || ds[1].Text != "much later" {
		t.Errorf("%+v", ds)
	}
}

func TestWritePlaces(t *testing.T) {
	d, _, _ := talked(t, 170, 40, none)
	drop := func() { t.Helper(); d.writes("", "a").has("Dropped") }

	d.refuses("] goes to the next file", "a")
	d.press("]").writes("On all of it", "a").has("a.txt 1 not sent")
	if ds := d.stored(); len(ds) != 1 || !ds[0].OnFile || ds[0].Path != "a.txt" {
		t.Fatalf("%+v", ds)
	}
	d.press("C").has("about the whole file", "On all of it")
	d.press("esc")
	drop()

	// Side by side, the cursor's side counts.
	d.goTo("line 30")
	d.press("x").writes("old", "a")
	d.about(0, 30, 0, 30)
	drop()
	d.press("x").goTo("line 28")
	d.writes("three", "m", "down", "down", "a")
	d.about(1, 28, 1, 30)
	if !ringed(d.here(), "thirty") {
		t.Errorf("%q", d.here())
	}
	d.press("C").has("on lines 28 to 30")
	d.press("esc")
	drop()

	// Up to three lines from a change.
	d.press("f").goTo("line 27")
	d.writes("near", "a")
	d.about(1, 27, 1, 27)
	drop()
	d.press("up").refuses("up to 3 lines from a change", "a")
	d.refuses("up to 3 lines from a change", "m", "down", "down", "a")
	d.press("esc", "esc")
	d.goTo("line 33")
	d.writes("near", "a")
	drop()
	d.press("down").refuses("up to 3 lines from a change", "a")
	d.press("f")

	// In unified, a removed line is an old one, and a range can lead to a new one.
	d.press("s").goTo("line 30")
	d.writes("removed", "a")
	d.about(0, 30, 0, 30)
	d.press("C").has("removed")
	d.press("esc")
	drop()
	d.writes("both", "m", "down", "a")
	d.about(0, 30, 1, 30)
	d.press("C").has("line 30 of the old text to line 30 of the new text")
	d.press("esc")
	drop()
	d.goTo("line 29")
	d.writes("old again", "m", "down", "a")
	d.about(0, 29, 0, 30)
	drop()
	d.press("s")

	d.goTo("line 32")
	d.refuses("one file only", "m", "]", "down", "down", "a")
	d.press("esc", "esc", "home").goTo("doc.md")
	d.press("down").refuses("Press v for the diff", "a")
	d.press("v").goTo("new text")
	if d.side == 0 {
		d.press("x")
	}
	d.writes("In Markdown", "a")
	d.about(1, 3, 1, 3)
	d.press("tab").refuses("Press Tab", "a")
}

// A line that only the other side has.
func TestWriteOtherSide(t *testing.T) {
	d, _, _ := talked(t, 170, 40, none)
	d.goTo("line 40") // of b.txt, which removes it
	for !strings.Contains(d.here(), "- line 40") {
		d.press("down")
	}
	d.refuses("Press x for the other side", "a")
	d.press("x").writes("Why?", "a")
	d.about(0, 40, 0, 40)
	d.press("C").has("Why?")
}

func TestWriteElsewhere(t *testing.T) {
	h, _, _ := pulls(t)
	start(t, h.Mine.Dir, 170, 40).refuses("only in the pull requests of inloop review", "a")
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").press("1", "enter").refuses("Press 3 for it", "a")
}

func TestReply(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:first", "bob:second"), h.Thread("b.txt", 38, "eve:third"), h.Thread("b.txt", 38, "zoe:fourth")}
	})
	d.press("N", "C").writes("I agree", "a").has("It is not sent", "first", "second", "I agree", "a.txt 1 comment, 1 not sent")
	if ds := d.stored(); len(ds) != 1 || ds[0].To != "ann" || ds[0].Thread != "PRRT_a.txt_30_ann:first" || len(ds[0].Blocks) > 0 {
		t.Fatalf("%+v", ds)
	}
	if !dotted(d.here(), "thirty") || strings.Contains(d.here(), ring) {
		t.Errorf("%q", d.here())
	}
	d.ends(func(s string) string { return "No, " + s }, nil, "a").has("No, I agree")
	if len(d.stored()) != 1 {
		t.Error("a second reply")
	}
	// Without the panel, it is a comment of its own.
	d.press("esc").writes("Something else", "a")
	d.press("C").has("1 of 2", "2 of 2", "first", "Something else")
	d.press("a", "2")
	if b, _ := os.ReadFile(d.Edit.Path); strings.TrimSpace(string(b)) != "Something else" {
		t.Errorf("%q", b)
	}
	d.Edit = nil
	d.Edited("", errors.New("no"))
	d.settle()

	d.press("esc", "N", "C").has("1 of 2", "third", "fourth")
	d.press("a").has("Press 1 to 2")
	d.refuses("third", "enter")
	d.writes("To the second", "a", "2").has("To the second")
	if ds := d.stored(); len(ds) != 3 || ds[2].To != "zoe" {
		t.Errorf("%+v", ds)
	}
	d.press("esc", "home").has("3 unresolved, 3 not sent")
}

// Drafts stay after quitting, and two windows do not take each other's.
func TestDraftsStay(t *testing.T) {
	d, h, _ := talked(t, 170, 40, none)
	o := review(t, h.Mine.Dir, 170, 40)
	o.press("enter").goTo("thirty")
	o.writes("from the other", "a")
	d.goTo("line 31")
	d.writes("from this", "a").has("a.txt 2 not sent")
	if len(d.stored()) != 2 {
		t.Fatal("one is lost")
	}
	o.press("r").has("a.txt 2 not sent")
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("2 not sent")
	d.goTo("thirty")
	if !ringed(d.here(), "thirty") {
		t.Errorf("%q", d.here())
	}
}

func TestDraftsFollow(t *testing.T) {
	d, h, _ := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:first")}
	})
	d.goTo("thirty")
	d.writes("about thirty", "a")
	d.press("C").writes("reply", "a", "1")
	d.press("esc", "]").goTo("b.txt")
	d.writes("about b", "a")
	push := func(files map[string]string, ts ...map[string]any) {
		t.Helper()
		next := h.Topic("first", files)
		h.List(h.Pull(1, "The first", next))
		h.Threads(1, next, ts...)
		d.press("r")
	}
	done := with(h.Thread("a.txt", 40, "ann:first"), "id", "PRRT_a.txt_30_ann:first", "isResolved", true)
	push(map[string]string{"a.txt": strings.Repeat("new\n", 10) + numbered(60, "30=thirty")}, done)
	d.press("home").has("none unresolved, 3 not sent").goTo("thirty")
	if !dotted(d.here(), "thirty") {
		t.Errorf("not moved: %q", d.here())
	}
	d.press("C").has("about thirty", "resolved", "first", "reply")
	d.hasNot("lost its place")
	d.press("esc")

	// The line has changed, and the comment that was answered is deleted.
	push(map[string]string{"a.txt": numbered(60, "30=thirty-one"), "b.txt": numbered(60)})
	d.press("home").has("3 not sent").press("C").has("b.txt", "about b", "not changed any more")
	d.press("N").has("lost its place", "was on line 30", "written about: thirty", "about thirty", "reply to ann", "not on GitHub any more")
	if !strings.Contains(d.here(), "a.txt") {
		t.Errorf("%q", d.here())
	}
	// It is still possible to copy, change and drop it.
	d.ends(func(string) string { return "" }, nil, "a", "1").has("Dropped", "reply to ann")
	if len(d.stored()) != 2 {
		t.Error("not dropped")
	}

	// Back at the version it was written for, everything is in its place.
	push(map[string]string{"a.txt": numbered(60, "30=thirty"), "b.txt": strings.Replace(numbered(60), "line 40\n", "", 1)}, h.Thread("a.txt", 30, "ann:first"))
	d.press("esc").goTo("thirty")
	d.press("C").has("first", "reply")
}

// Drafts do not wait for GitHub's comments.
func TestDraftsWithoutComments(t *testing.T) {
	d, h, head := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:first")}
	})
	d.press("N", "C").writes("reply", "a").press("esc", "down").writes("mine", "a")
	h.Fail("threads-1", 1, "gh: no network")
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("could not be read, 2 not sent")
	d.press("N", "C").has("reply to ann")
	d.hasNot("not on GitHub any more")
	d.press("N").has("mine").press("N").has("could not be read")
	h.Threads(1, head, h.Thread("a.txt", 30, "ann:first"))
	d.press("esc", "r").press("P", "C").has("first", "reply")
}

func TestStrayDrafts(t *testing.T) {
	h, one, two := pulls(t)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("down", "enter").goTo("in first")
	d.writes("left behind", "a")
	for _, ps := range [][]map[string]any{{two}, {}} {
		h.List(ps...)
		d = review(t, h.Mine.Dir, 170, 40)
		d.has("comments that are not sent on #1", "They are in")
		if dir := filepath.Join(support(t), "comments/github.com/acme/app/pull"); !strings.Contains(d.msg, dir) {
			t.Error(d.msg)
		}
		d.press("r").hasNot("not sent on")
	}
	h.List(two, one)
	review(t, h.Mine.Dir, 170, 40).hasNot("not sent")
}

func TestDraftNotStored(t *testing.T) {
	d, _, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	d.press("a")
	e := d.Edit
	d.Edit = nil
	os.WriteFile(e.Path, []byte("precious"), 0o600)
	dir := filepath.Dir(filepath.Dir(filepath.Dir(e.Path)))
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	d.Edited("", nil)
	d.settle()
	d.has("could not be stored")
	if b, _ := os.ReadFile(e.Path); string(b) != "precious" {
		t.Errorf("%q", b)
	}
	if !slices.ContainsFunc(strings.Split(d.msg, " "), func(s string) bool { return s == e.Path }) {
		t.Error(d.msg)
	}
	os.Chmod(dir, 0o700)
	d.ends(nil, nil, "a").has("It is not sent")
}

// After a restart, the file is loaded only once its new version is open.
func TestDraftsFollowLater(t *testing.T) {
	d, h, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	d.writes("about thirty", "a")
	d.goTo("line 33")
	d.writes("on the edge", "a")
	push := func(text string) {
		h.List(h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": text})))
		d = review(t, h.Mine.Dir, 170, 40)
		d.press("enter")
	}
	push(strings.Repeat("new\n", 10) + numbered(60, "30=thirty"))
	for _, s := range []string{"thirty", "line 33"} {
		if d.goTo(s); !ringed(d.here(), s) {
			t.Errorf("not moved: %q", d.here())
		}
	}
	// Line 33 is as it was, but GitHub no longer takes a comment there.
	push(numbered(60, "20=twenty"))
	d.press("N", "C").has("1 of 2", "2 of 2", "about thirty", "on the edge", "lost its place")
	if !strings.Contains(d.here(), "a.txt") {
		t.Errorf("%q", d.here())
	}
}

// A selection moves the comment that its last line has.
func TestWriteSelected(t *testing.T) {
	d, _, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	d.writes("one line", "a")
	d.about(1, 30, 1, 30)
	d.goTo("line 28")
	d.ends(nil, errors.New("exit status 1"), "m", "down", "down", "a")
	d.about(1, 30, 1, 30)
	d.goTo("line 28")
	d.ends(func(s string) string { return "three: " + s }, nil, "m", "down", "down", "a")
	d.about(1, 28, 1, 30)
	if s := d.stored()[0].Text; s != "three: one line" {
		t.Errorf("%q", s)
	}
	d.ends(nil, nil, "a") // without one, it keeps its lines
	d.about(1, 28, 1, 30)
	d.goTo("line 29")
	d.ends(nil, nil, "m", "down", "a").has("It is not sent") // the text can stay the same
	d.about(1, 29, 1, 30)
}

// Text that inloop did not take in is found again, also in another version.
func TestWriteLeftBehind(t *testing.T) {
	d, h, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	d.ends(func(string) string { return "long text" }, errors.New("exit status 1"), "a").has("again for the text")
	push := func(text string) {
		t.Helper()
		next := h.Topic("first", map[string]string{"a.txt": text})
		h.List(h.Pull(1, "The first", next))
		h.Threads(1, next)
	}
	push(strings.Repeat("new\n", 10) + numbered(60, "30=thirty"))
	d.press("r").has("What you wrote on a.txt, line 30 was not kept")
	d.goTo("line 31")
	d.press("a")
	if b, _ := os.ReadFile(d.Edit.Path); len(b) > 0 {
		t.Errorf("another line shows %q", b)
	}
	d.Edit = nil
	d.Edited("", errors.New("no"))
	d.settle()
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("What you wrote on a.txt, line 30 was not kept")
	d.goTo("thirty")
	d.ends(func(s string) string { return s + ", finished" }, nil, "a").has("It is not sent")
	if ds := d.stored(); len(ds) != 1 || ds[0].Text != "long text, finished" || !ringed(d.here(), "thirty") {
		t.Errorf("%+v %q", ds, d.here())
	}

	// The place is gone, so the file is named.
	d.ends(func(string) string { return "more" }, errors.New("exit status 1"), "a")
	push(numbered(60, "30=other"))
	d.press("r").has("was not kept")
	if !strings.Contains(d.msg, "comment.md") {
		t.Error(d.msg)
	}
}

// Two inloop write at one place at once. Nothing is lost.
func TestWriteTwice(t *testing.T) {
	d, h, _ := talked(t, 170, 40, none)
	o := review(t, h.Mine.Dir, 170, 40)
	o.press("enter").goTo("thirty")
	d.goTo("thirty")
	finish := func(text string) {
		t.Helper()
		o.press("a")
		e := o.Edit
		o.Edit = nil
		d.writes("from d", "a")
		if err := os.WriteFile(e.Path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		o.Edited("", nil)
		o.settle()
	}
	texts := func(want ...string) {
		t.Helper()
		var got []string
		for _, x := range d.stored() {
			got = append(got, x.Text)
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Fatalf("%q", got)
		}
	}
	finish("from o")
	texts("from d", "from o")
	o.press("C").has("from d", "from o")
	o.press("esc")
	for len(d.stored()) > 0 {
		o.slowly("", "a")
	}

	// The same for one that is changed on both sides, or dropped on one.
	o.slowly("shared", "a")
	d.press("r")
	finish("changed by o")
	o.has("this is another one")
	texts("changed by o", "from d")
	for len(d.stored()) > 0 {
		o.slowly("", "a")
	}
	o.slowly("shared", "a")
	d.press("r")
	finish("")
	o.has("so it is not dropped")
	texts("from d")
}

// Comments that are not read yet are not deleted.
func TestReplyUnread(t *testing.T) {
	d, h, head := talked(t, 170, 40, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("gone.txt", 3, "ann:first")}
	})
	d.press("home", "C").writes("reply", "a")
	h.Fail("threads-1", 1, "gh: no network")
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").press("S").has("reply to ann", "y sends").hasNot("not on GitHub any more")
	h.Threads(1, head)
	d.press("esc", "r").press("S").has("not on GitHub any more")
}

func TestReplyMany(t *testing.T) {
	d, _, _ := talked(t, 170, 40, func(h *testrepo.Hub) (ts []map[string]any) {
		for _, c := range "abcdefghijk" {
			ts = append(ts, h.Thread("a.txt", 30, "ann:"+string(c)))
		}
		return ts
	})
	d.press("N", "C", "a").has("Press 1 to 9", "only be answered on GitHub")
}

// Another inloop moves a comment to other lines, with the same text.
func TestWriteMovedMeanwhile(t *testing.T) {
	d, h, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	d.writes("text", "a")
	o := review(t, h.Mine.Dir, 170, 40)
	o.press("enter").goTo("line 28")
	d.press("S").has("a.txt, line 30", "y sends")
	o.ends(nil, nil, "m", "down", "down", "a")
	d.press("y").has("have changed, so nothing is sent", "a.txt, lines 28 to 30", "y sends")
	d.seen(h, "", 1)
	d.press("esc", "r").goTo("thirty")
	d.press("a")
	e := d.Edit
	d.Edit = nil
	o.goTo("line 29")
	o.ends(nil, nil, "m", "down", "a")
	os.WriteFile(e.Path, []byte("new text"), 0o600)
	d.Edited("", nil)
	d.settle()
	d.has("this is another one")
	if len(d.stored()) != 2 {
		t.Errorf("%+v", d.stored())
	}
	d.press("S").has("lines 29 to 30", "lines 28 to 30", "new text")
}

// The second key arrives while the editor is asked for, or later.
func TestWriteKeyTwice(t *testing.T) {
	d, _, _ := talked(t, 170, 40, none)
	d.goTo("thirty")
	d.Key("a")
	d.Key("a")
	d.until("the editor", func() bool { return d.Edit != nil })
	d.Key("a")
	e := d.Edit
	d.Edit = nil
	os.WriteFile(e.Path, []byte("once"), 0o600)
	d.Edited("", nil)
	d.settle()
	if d.Edit != nil || len(d.stored()) != 1 {
		t.Error("it opens again")
	}
	d.ends(nil, nil, "a")
}

func TestWriteLeftRenamed(t *testing.T) {
	h := testrepo.NewHub(t)
	h.Write("old.txt", numbered(60))
	h.Commit("one")
	h.Clone()
	head := h.Topic("first", map[string]string{"old.txt": numbered(60, "30=thirty")})
	h.List(h.Pull(1, "The first", head))
	h.Threads(1, head)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").goTo("thirty")
	d.ends(func(string) string { return "long" }, errors.New("exit status 1"), "a")
	h.Git("checkout", "-q", "first")
	h.Git("mv", "old.txt", "new.txt")
	head = h.Commit("move")
	h.Git("checkout", "-q", "main")
	h.List(h.Pull(1, "The first", head))
	h.Threads(1, head)
	d.press("r").has("was not kept").goTo("thirty")
	d.ends(func(s string) string { return s + "er" }, nil, "a")
	if ds := d.stored(); len(ds) != 1 || ds[0].Text != "longer" || !ringed(d.here(), "thirty") {
		t.Errorf("%+v %q", ds, d.here())
	}
}
