package view

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// about is an invented description with HTML in it.
const about = `Updates two <b>modules</b>.

<details>
<summary>Release notes</summary>
<blockquote>
<h2>v2.0</h2>
<ul>
<li>Fix the <code>needle</code></li>
<li>Remove &lt;old&gt; things</li>
</ul>
</blockquote>

</details>

Between the sections.

<details>
<summary>Commits</summary>

- first commit
- a needle in a list

` + "```go\nfunc main() {}\n```" + `

<details><summary>Inner</summary>

deep words

</details>
</details>

<table><tr><th>Name</th><th>Size</th></tr><tr><td>one</td><td>2</td></tr></table>

The end.
`

// describe opens a pull request with a description.
func describe(t *testing.T, body string, w, h int) (*driver, *testrepo.Hub, map[string]any) {
	t.Helper()
	hub, one, _ := pulls(t)
	one["body"] = body
	hub.List(one)
	d := review(t, hub.Mine.Dir, w, h)
	d.press("enter")
	return d, hub, one
}

// row0 is the row of the screen that the current line is on.
func (d *driver) row0() int { return d.cur - d.top }

func (d *driver) onRow(what string, row int) {
	d.t.Helper()
	if !strings.Contains(d.here(), what) || d.row0() != row {
		d.t.Fatalf("row %d, not %d with %q: %s\n%s", d.row0(), row, what, d.here(), d.screen())
	}
}

// on is for lines near the start, which cannot stay on their row if there is
// less above them than before.
func (d *driver) on(what string) {
	d.t.Helper()
	d.onRow(what, d.row0())
}

func eachWidth(t *testing.T, fn func(t *testing.T, w int)) {
	for _, w := range []int{70, 170} {
		t.Run(fmt.Sprint(w), func(t *testing.T) { fn(t, w) })
	}
}

func TestDescriptionFolds(t *testing.T) {
	eachWidth(t, func(t *testing.T, w int) {
		d, _, _ := describe(t, about, w, 60)
		d.has("Updates two modules.", "\u25b8 Release notes", "\u25b8 Commits", "Name \u2502 Size", "one \u2502 2", "The end.")
		d.hasNot("<", "needle", "Inner", "deep", "description")

		d.goTo("Commits")
		row := d.row0()
		d.press("enter").has("\u25be Commits", "a needle in a list", "func main() {}", "\u25b8 Inner")
		d.hasNot("deep words", "Fix the")
		d.onRow("Commits", row)
		d.press("enter").hasNot("Inner")
		d.onRow("Commits", row)
		d.press("enter")

		// A click does the same.
		d.goTo("Inner")
		y := d.row0() + d.y0()
		d.Mouse(d.mainX()+6, y, "left")
		d.Mouse(d.mainX()+6, y, "release")
		d.settle()
		d.has("\u25be Inner", "deep words")
		if d.pick != nil {
			t.Error("the click selects")
		}
		d.Mouse(d.mainX()+6, y, "left")
		d.Mouse(d.mainX()+6, y, "release")
		d.settle()
		d.hasNot("deep words")

		// Elsewhere Enter does nothing, also on the row before a title.
		for _, s := range []string{"Between", "first commit", "The end."} {
			d.goTo(s)
			was := d.screen()
			d.press("enter")
			if d.screen() != was {
				t.Errorf("Enter on %q changed something", s)
			}
		}
		d.goTo("Release notes")
		d.press("up", "enter").hasNot("Fix the")
	})
}

func TestDescriptionAsText(t *testing.T) {
	eachWidth(t, func(t *testing.T, w int) {
		d, _, _ := describe(t, about, w, 30)
		d.goTo("Commits")
		d.press("enter")
		d.goTo("a needle in a list")
		row := d.row0()
		d.press("v").has("The original text", "<details>", "- a needle in a list")
		d.onRow("- a needle in a list", row)
		d.press("s").has("There is no other version of this file")
		d.press("enter").onRow("- a needle in a list", row)
		d.press("v")
		d.hasNot("<details>")
		d.onRow("a needle in a list", row)
		d.press("s").has("There is no other version of this file")

		// Text in a folded section leads to the section's title.
		d.press("v")
		d.goTo("Remove &lt;old")
		d.press("v").on("\u25b8 Release notes")
		d.press("v")
		d.goTo("deep words")
		d.press("v").on("\u25b8 Inner")

		// The end.
		d.press("v")
		d.goTo("The end.")
		d.press("v").on("The end.")
	})
}

// Far below much HTML, a line is found by its place and not by its words.
func TestDescriptionKeepsPlace(t *testing.T) {
	var b strings.Builder
	b.WriteString("<details><summary>Much</summary>\n<ul>\n")
	for range 200 {
		b.WriteString("<li>the same</li>\n")
	}
	b.WriteString("</ul>\n</details>\n\n")
	for range 60 {
		b.WriteString("the same\n\n<p>the same</p>\n\n")
	}
	d, _, _ := describe(t, b.String(), 170, 30)
	d.goTo("Much")
	d.press("v")
	for _, down := range []int{230, 261, 300} {
		d.Key("home")
		for range down {
			d.Key("down")
		}
		unit := d.mark().unit
		if !strings.Contains(d.here(), "the same") {
			d.Key("down")
			unit = d.mark().unit
		}
		row := d.row0()
		d.press("v").onRow("the same", row)
		if u := d.mark().unit; u != unit {
			t.Errorf("line %d became %d", unit, u)
		}
		d.press("v").onRow("the same", row)
		if u := d.mark().unit; u != unit {
			t.Errorf("line %d became %d on the way back", unit, u)
		}
	}
}

func TestDescriptionSearch(t *testing.T) {
	eachWidth(t, func(t *testing.T, w int) {
		d, _, _ := describe(t, about, w, 60)
		d.goTo("Between")
		was := d.screen()

		// Esc restores everything.
		d.press("/").has("\u25be Release notes", "deep words")
		d.on("Between")
		d.typed("needle")
		d.has("2 matches")
		if !strings.Contains(d.here(), "a needle in a list") {
			t.Error(d.here())
		}
		if f := d.Frame(); !marked(f) {
			t.Error("no match is highlighted")
		}
		// A click on a title only moves there.
		y := -1
		for i, l := range strings.Split(d.screen(), "\n") {
			if strings.Contains(l, "\u25be Release notes") {
				y = i
			}
		}
		d.Mouse(d.mainX()+6, y, "left")
		d.Mouse(d.mainX()+6, y, "release")
		d.settle()
		d.has("\u25be Release notes", "Fix the")
		if !strings.Contains(d.here(), "Release notes") {
			t.Error(d.here())
		}
		d.press("esc")
		if d.screen() != was {
			t.Errorf("not restored:\n%s\n%s", was, d.screen())
		}

		// Also from inside a section.
		d.press("/")
		d.typed("deep")
		d.on("deep words")
		d.press("esc")
		if d.screen() != was {
			t.Errorf("not restored:\n%s\n%s", was, d.screen())
		}

		// Enter leaves open what is around the match, and what was open.
		d.press("/")
		d.typed("deep")
		d.press("enter").has("\u25be Commits", "\u25be Inner", "\u25b8 Release notes")
		if !strings.Contains(d.here(), "deep words") {
			t.Error(d.here())
		}
		d.goTo("Between")
		d.press("ctrl+r")
		d.typed("needle")
		d.press("enter").has("\u25be Release notes", "\u25be Inner")

		// The original text is searched as it is.
		d.press("v", "/")
		d.typed("<summary>")
		d.has("3 matches")
		if !marked(d.Frame()) {
			t.Error("no match is highlighted in the original text")
		}
		d.press("esc")

		// The message with the number stays out.
		d.press("/")
		d.typed("octocat")
		d.has("No matches")
		d.press("esc")
	})

	// A click in the sidebar is like Enter.
	d, _, _ := describe(t, about, 170, 60)
	d.press("/")
	d.typed("deep")
	d.Mouse(3, 40, "left")
	d.settle()
	d.has("\u25be Inner", "\u25b8 Release notes")

	// Another document leaves the sections as they were.
	d, _, _ = describe(t, about, 170, 60)
	d.press("/")
	d.typed("deep")
	d.showChanges()
	d.schedule()
	d.settle()
	d.has("not committed")
	d.press("3").has("\u25b8 Release notes", "\u25b8 Commits")
	d.hasNot("deep")
}

func marked(f *Frame) bool {
	for _, c := range f.C {
		if c.St.Mark == Match {
			return true
		}
	}
	return false
}

func TestDescriptionRefresh(t *testing.T) {
	d, h, one := describe(t, about, 170, 60)
	d.goTo("Commits")
	d.press("enter")
	row := d.row0()
	d.press("r").has("\u25be Commits", "\u25b8 Release notes")
	d.onRow("Commits", row)

	// New commits, with the same description.
	one = h.Pull(1, "The first", h.Topic("first", map[string]string{"a.txt": numbered(60, "30=pushed later")}))
	one["body"] = about
	h.List(one)
	d.press("r").has("pushed later", "\u25be Commits", "\u25b8 Release notes")
	d.onRow("Commits", row)

	// During a search all stay open, until it ends.
	d.press("/")
	d.typed("needle")
	d.refresh()
	d.readPulls()
	d.settle()
	d.has("deep words", "Fix the")
	d.press("esc").has("\u25be Commits", "\u25b8 Release notes", "\u25b8 Inner")
	d.onRow("Commits", row)

	// Another text folds everything.
	one["body"] = "A new first line.\n\n" + about
	h.List(one)
	d.press("r").has("A new first line", "\u25b8 Commits", "\u25b8 Release notes")
	if !strings.Contains(d.here(), "Commits") {
		t.Error(d.here())
	}
	d.press("/")
	one["body"] = "Another first line.\n\n" + about
	h.List(one)
	d.refresh()
	d.readPulls()
	d.settle()
	d.has("Another first line", "deep words")
	d.press("esc").hasNot("deep words")

	// The original text stays the original text.
	d.press("v").has("<details>")
	one["body"] = "Words.\n\n" + about
	h.List(one)
	d.press("r", "home").has("Words.", "<details>")

	// It goes away, and comes back while searching.
	one["body"] = " \r\n"
	h.List(one)
	d.press("r").has("It has no description")
	d.press("/")
	one["body"] = about
	h.List(one)
	d.refresh()
	d.readPulls()
	d.settle()
	d.has("deep words")
	d.press("esc").has("\u25b8 Commits")
	d.hasNot("deep words")
}

func TestDescriptionCopies(t *testing.T) {
	eachWidth(t, func(t *testing.T, w int) {
		d, _, _ := describe(t, about, w, 60)
		d.goTo("Between")
		d.press("Y")
		if d.clip != "https://github.com/acme/app/pull/1" {
			t.Error(d.clip)
		}
		d.press("o").has("Move to a file first")
		d.goTo("Updates two")
		d.press("y")
		if d.clip != "Updates two <b>modules</b>." {
			t.Errorf("%q", d.clip)
		}
		d.goTo("Updates two")
		d.press("m")
		for !strings.Contains(d.here(), "Between") {
			d.Key("down")
		}
		d.press("y")
		if want := about[:strings.Index(about, "Between")] + "Between the sections.\n"; d.clip != want {
			t.Errorf("%q", d.clip)
		}
	})
}

func TestDescriptionKeepsPlaceInHTML(t *testing.T) {
	eachWidth(t, func(t *testing.T, w int) {
		d, _, _ := describe(t, "<h2>v1.3.0</h2>\n<h2>Changed</h2>\n<p>Some words</p>\n\nCommands:\n- `rebase` it\n", w, 24)
		for _, s := range []string{"v1.3.0", "Changed", "Some words", "Commands", "it"} {
			d.goTo(s)
			d.press("v")
			d.on(s)
			d.press("v")
			d.on(s)
		}
	})
}

func TestDescriptionKeepsIndentation(t *testing.T) {
	d, _, _ := describe(t, " \r\n\r\n  - one\r\n  - two\r\n\r\n", 60, 24)
	f := d.doc.files[1]
	if s := strings.ReplaceAll(f.text.Buf, "\r", ""); s != "  - one\n  - two\n" {
		t.Errorf("the description is %q", s)
	}
}

func TestDescriptionIsNoFile(t *testing.T) {
	eachWidth(t, func(t *testing.T, w int) {
		d, _, _ := describe(t, about, w, 24)
		first := d.tops[2]
		for range 2 { // a blank row before the first file, on the page and in the text
			d.goTo("The end.")
			d.Key("down")
			if _, r, _ := d.row(d.cur); r.kind != kInfo || d.cur != d.tops[2]-1 {
				t.Errorf("no blank row before the first file: %s", d.here())
			}
			d.goTo("The end.")
			d.press("v")
		}
		d.press("home", "]")
		if d.cur != first {
			t.Errorf("] went to %d, not %d", d.cur, first)
		}
		d.press("[")
		if d.cur != 0 {
			t.Errorf("[ went to %d", d.cur)
		}
		d.goTo("Between")
		d.press("[")
		if d.cur != 0 {
			t.Errorf("[ from the description went to %d", d.cur)
		}
		d.goTo("Between")
		d.press("]")
		if d.cur != first {
			t.Errorf("] from the description went to %d", d.cur)
		}
		d.press("home", "p").has("This is the first change")
		d.press("n")
		if d.cur <= first {
			t.Errorf("n went to %d", d.cur)
		}
		n := 0
		for _, f := range d.doc.files {
			if !f.message {
				n++
			}
		}
		d.press("c")
		if n != 2 || d.doc.files[1].collapsed || !d.doc.files[2].collapsed {
			t.Error("c collapses the wrong ones")
		}
	})

	h, one, _ := pulls(t)
	one["body"], one["headRefOid"] = about, one["baseRefOid"]
	h.List(one)
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").has("changes no files", "Release notes")
	d.press("]").has("This is the last file")
	d.goTo("Between")
	d.press("]").has("This is the last file")
}

func TestDescriptionWithoutPage(t *testing.T) {
	d, _, _ := describe(t, "<!-- only a comment -->", 170, 30)
	d.has("It has no visible description. v shows the original text")
	d.goTo("It has no visible")
	d.press("enter", "v").has("<!-- only a comment -->")
	d.press("v").has("It has no visible description")

	h, one, _ := pulls(t) // the page of docs/new.md fails too, but is not on the screen
	one["body"] = about
	h.List(one)
	d = review(t, h.Mine.Dir, 170, 40)
	good := d.helper
	gone, stop := context.WithCancel(context.Background())
	stop()
	d.helper = page.NewHelper(gone)
	d.press("enter").has("<details>", "The page of the description could not be made")
	d.goTo("Between")
	d.press("v").has("The page of the description could not be made")
	d.helper = good
	d.press("v").has("\u25b8 Commits", "Page")
	d.on("Between")
}

// The page is made while the reader does something else.
func TestDescriptionWhilePreparing(t *testing.T) {
	open := func() *driver {
		h, one, _ := pulls(t)
		one["body"] = about
		h.List(one)
		d := beginReview(t, h.Mine.Dir, 170, 40)
		d.settle()
		d.Key("enter")
		d.until("it is open", func() bool { return strings.Contains(d.screen(), "Preparing the page") })
		d.hasNot("<details>")
		return d // its page counts only when inloop works again
	}
	d := open()
	for d.Key("home"); !strings.Contains(d.here(), "Preparing"); d.Key("down") {
	}
	d.Key("v")
	d.has("The original text", "<details>")
	d.settle()
	d.has("<details>")
	d.press("v").has("\u25b8 Commits")

	d = open() // leave, and return
	d.Key("1")
	d.Key("enter")
	d.settle()
	d.has("not committed")
	d.press("3").has("\u25b8 Commits")
}

// Colours belong to the parts of the whole page, whatever is folded.
func TestDescriptionColours(t *testing.T) {
	d, _, _ := describe(t, "<details><summary>One</summary>\n\n```go\nvar a = \"text\"\n```\n\n</details>\n\n```go\nfunc main() {}\n```\n", 170, 40)
	colours := func(line string) string {
		f := d.Frame()
		for y, l := range strings.Split(f.Dump(), "\n") {
			if strings.Contains(l, line) {
				var b strings.Builder
				for x := d.mainX(); x < f.W-1; x++ {
					if c := f.C[y*f.W+x]; c.S != " " && c.S != "" {
						fmt.Fprintf(&b, "%s%06x ", c.S, c.St.FG)
					}
				}
				return b.String()
			}
		}
		t.Fatalf("no %q:\n%s", line, f.Dump())
		return ""
	}
	folded := colours("func main")
	d.goTo("One")
	d.press("enter")
	if colours("func main") != folded {
		t.Error("the colours changed")
	}
	str := colours("var a")
	d.Key("t")
	d.Key("enter")
	d.Key("enter")
	d.settle()
	d.press("t")
	if colours("var a") != str || colours("func main") != folded {
		t.Error("other colours after folding during colouring")
	}
	seen := map[string]bool{}
	for _, c := range strings.Fields(str) {
		seen[c[len(c)-6:]] = true
	}
	if len(seen) < 2 {
		t.Error("no colours at all")
	}
}
