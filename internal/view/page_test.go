package view

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

const before = `# Guide

The first paragraph
has two lines.

It stays.

To be removed.

Run **make install** now, see [the guide](https://a.b/c).

- one
- two

| Name | Size |
|------|-----:|
| a    | 1    |
| b    | 2    |

` + "```go\nfunc a() {}\nfunc b() {}\n```\n" + `
The last paragraph.
`

var after = strings.NewReplacer("two lines", "three lines", "To be removed.\n\n", "", "| b    | 2    |", "| b    | 22   |", "- two\n", "- two\n- three\n").Replace(before)

func pageRepo(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	g.Write("a.go", "package a\n")
	g.Write("guide.md", before)
	g.Write("z.go", "package z\n")
	g.Commit("one")
	g.Write("a.go", "package aa\n")
	g.Write("guide.md", after)
	g.Write("z.go", "package zz\n")
	return g
}

func TestPage(t *testing.T) {
	g := pageRepo(t)
	d := start(t, g.Dir, 120, 60)
	d.goTo("a.go")
	d.press("v")
	d.has("Only Markdown files have pages", "Diff [Page]")
	d.goTo("three lines")
	d.press("v")
	d.has("[Diff] Page")
	d.goTo("three lines")
	row := d.cur - d.top
	d.press("v")
	d.has("Diff [Page]", "Guide\n", "═════", "+  The first paragraph has three lines.", "the guide (https://a.b/c)", "• one", "+  • three",
		" Name │ Size", "+   b    │   22", "func a() {}", "- package a ", "+ package zz")
	d.hasNot("# Guide", "**", "To be removed", "```")
	if !strings.Contains(d.here(), "first paragraph") || d.cur-d.top != row {
		t.Fatalf("the place moved from row %d to %d: %s", row, d.cur-d.top, d.here())
	}
	d.press("home")
	var stops []string
	for range 6 {
		d.press("n")
		stops = append(stops, strings.TrimSpace(d.here()[:30]))
	}
	if got := strings.Join(stops, "/"); !strings.Contains(got, "three lines") && !strings.Contains(got, "The first") || !strings.Contains(got, "/-") || !strings.Contains(got, "• three") {
		t.Error("stops:", got)
	}
	d.goTo("The first")
	d.press("f")
	d.has("The last paragraph", "Diff [Page]")
	d.press("e")
	d.has("No hidden lines")
	d.press("v")
	d.has("[Diff] Page", "# Guide")
	if !strings.Contains(d.here(), "The first") {
		t.Error("not back at the line:", d.here())
	}
}

func TestTwoPages(t *testing.T) {
	g := pageRepo(t)
	g.Write("new.md", "# New\n")
	d := start(t, g.Dir, 120, 80)
	d.goTo("three lines")
	d.press("s")
	d.has("To be removed.", "Two pages")
	for _, l := range strings.Split(d.screen(), "\n") {
		if strings.Contains(l, "The last paragraph") && strings.Count(l, "The last paragraph.") != 2 || strings.Contains(l, "Run make") && strings.Count(l, "Run make") != 2 {
			t.Error("not level:", l)
		}
	}
	if d.unified {
		t.Error("the diffs' layout changed")
	}
	d.press("/")
	d.typed("removed")
	d.has("1 match")
	d.press("enter")
	if d.side != 0 {
		t.Error("the match is on the old side")
	}
	d.press("y")
	if d.clip != "To be removed." {
		t.Errorf("copied %q", d.clip)
	}
	d.press("/")
	d.typed("last paragraph")
	d.has("1 match")
	d.press("esc")
	d.Resize(90, 80)
	d.settle()
	d.hasNot("To be removed")
	d.goTo("The first")
	d.press("s")
	d.has("Two pages need 100 columns")
	d.Resize(120, 80)
	d.settle()
	d.has("To be removed.")
	d.press("v", "v")
	d.has("To be removed.", "Diff [Page]")
	d.goTo("new.md")
	d.press("s")
	d.has("There is no other version")
}

func TestPageCopy(t *testing.T) {
	g := pageRepo(t)
	d := start(t, g.Dir, 120, 80)
	copied := func(from string, n int, want string) {
		t.Helper()
		d.goTo(from)
		d.Key("m")
		for range n {
			d.Key("down")
		}
		d.press("y")
		if d.clip != want {
			t.Errorf("from %q copied %q, not %q", from, d.clip, want)
		}
	}
	copied("The first", 0, "The first paragraph\nhas three lines.\n")
	copied("The first", 2, "The first paragraph\nhas three lines.\n\nIt stays.\n")
	copied("func a", 0, "func a() {}\n")
	copied("func a", 1, "```go\nfunc a() {}\nfunc b() {}\n```\n")
	copied("func b", 2, "func b() {}\n```\n\nThe last paragraph.\n")
	copied(" a    │", 1, "| a    | 1    |\n| b    | 22   |\n")
	n := 0
	for i, f := range d.doc.files {
		if f.Path == "guide.md" {
			n = d.lay[i].h - 2
		}
	}
	d.goTo("Guide")
	for !strings.HasPrefix(strings.TrimSpace(d.here()), "Guide") {
		d.Key("down")
	}
	d.Key("m")
	for range n {
		d.Key("down")
	}
	d.press("y")
	if d.clip != after {
		t.Errorf("the whole page gave %q", d.clip)
	}
}

func TestPageSearchAndOpen(t *testing.T) {
	g := pageRepo(t)
	g.Git("config", "core.editor", "my-editor")
	d := start(t, g.Dir, 120, 80)
	d.goTo("three lines")
	d.press("/")
	d.typed("run make")
	d.has("1 match", "Pages leave out removed text")
	if !strings.Contains(d.here(), "Run make install") {
		t.Error(d.here())
	}
	d.press("enter", "o")
	for i := 0; i < 200 && d.Edit == nil; i++ {
		time.Sleep(5 * time.Millisecond)
		d.Run()
	}
	if d.Edit == nil || d.Edit.Line != 8 {
		t.Fatalf("%+v", d.Edit)
	}
	d.Edit = nil
	d.press("/")
	d.typed("removed")
	d.has("No matches")
}

func TestPageRefresh(t *testing.T) {
	g := pageRepo(t)
	d := start(t, g.Dir, 120, 80)
	d.goTo("The last")
	row := d.cur - d.top
	g.Write("guide.md", "Intro.\n\n"+after)
	d.press("r")
	d.has("Intro.", "Diff [Page]")
	if !strings.Contains(d.here(), "The last") {
		t.Errorf("row %d became %d: %s", row, d.cur-d.top, d.here())
	}
	g.Write("guide.md", "")
	d.press("r")
	d.has("This version has no text")
	g.Write("guide.md", strings.Repeat("*a_ ", 50000)+"\n")
	d.press("r")
	d.has("could not be made", "[Diff] Page")
	os.Remove(filepath.Join(g.Dir, "guide.md"))
	d.press("r")
	for i, f := range d.doc.files {
		if f.Path == "guide.md" {
			d.rowTo(i)
		}
	}
	d.press("v")
	d.has("-  The first paragraph has two lines.")
}

func TestPageRefused(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("c.md", "a\n", "b\n", "c\n")
	g.Write("b.md", "a\x00b")
	os.Symlink("c.md", filepath.Join(g.Dir, "l.md"))
	g.Write("s.md", "# Start\n\n"+strings.Repeat("*a_ ", 50000))
	d := start(t, g.Dir, 120, 40)
	for f, why := range map[string]string{"c.md": "conflicts", "b.md": "binary", "l.md": "symbolic link"} {
		for i, x := range d.doc.files {
			if x.Path == f {
				d.rowTo(i)
			}
		}
		d.press("v")
		d.has(why)
	}
	for i, x := range d.doc.files {
		if x.Path == "s.md" {
			d.rowTo(i)
		}
	}
	d.Key("v")
	d.has("Preparing the page", "# Start")
	d.Key("down")
	d.Key("v")
	d.has("stays a diff")
	d.press("v")
	d.has("could not be made: it took more than two seconds", "# Start")
}

func TestDiagrams(t *testing.T) {
	g := testrepo.New(t)
	long := "```mermaid\nflowchart LR\n"
	for i := range 9 {
		long += fmt.Sprintf("  a%d[Station number %d] --> a%d[Station number %d]\n", i, i, i+1, i+1)
	}
	g.Write("d.md", "# D\n\n```mermaid\nsequenceDiagram\n  Alice->>Bob: Hello there\n```\n\nBetween.\n\n"+long+"```\n\n```mermaid\nflowchart LR\n  A[Start --> B\n```\n\n```mermaid\nwibble\n```\n\nEnd.\n")
	d := start(t, g.Dir, 120, 200)
	d.press("v")
	d.goTo("End.")
	row := d.cur - d.top
	d.press("v")
	d.has("│  Alice   │", "Hello there", "Turned to run from top to bottom", "This diagram has a mistake", "cannot draw this type of diagram: wibble", "A[Start --> B")
	d.hasNot("sequenceDiagram", "line 2")
	if !strings.Contains(d.here(), "End.") {
		t.Errorf("row %d became %d: %s", row, d.cur-d.top, d.here())
	}
	d.press("home", "/")
	d.typed("alice->>")
	d.has("1 match")
	d.press("enter", "y")
	if d.clip != "```mermaid\nsequenceDiagram\n  Alice->>Bob: Hello there\n```" {
		t.Errorf("%q", d.clip)
	}
	d.Resize(300, 200)
	d.settle()
	d.hasNot("Turned to run")
}

func TestDiagramPictures(t *testing.T) {
	g := testrepo.New(t)
	g.Write("d.md", "# D\n\nBefore.\n\n```mermaid\nsequenceDiagram\n  Alice->>Bob: Hello there\n```\n\nEnd.\n")
	d := start(t, g.Dir, 120, 60)
	d.SetCell(page.Cell{W: 18, H: 34})
	d.settle()
	shown := func() (n int, x int) {
		f := d.Frame()
		x = f.W
		for i, c := range f.C {
			if c.Pic != nil {
				n, x = n+1, min(x, i%f.W)
			}
		}
		return
	}
	all, left := shown()
	if all == 0 {
		t.Fatalf("no picture:\n%s", d.screen())
	}
	d.has("Before.", "End.")
	d.hasNot("Alice", "sequenceDiagram")

	d.goTo("Before.")
	d.press("down", "down", "down")
	if !strings.Contains(d.here(), "\u25b8") {
		t.Errorf("no pointer: %s", d.here())
	}
	d.press("y")
	if d.clip != "```mermaid\nsequenceDiagram\n  Alice->>Bob: Hello there\n```" {
		t.Errorf("%q", d.clip)
	}
	d.press("?")
	if n, _ := shown(); n >= all {
		t.Errorf("help covers nothing: %d of %d", n, all)
	}
	d.press("esc")
	if n, _ := shown(); n != all {
		t.Errorf("%d of %d are back", n, all)
	}
	d.press("home", "/")
	d.typed("alice->>")
	d.has("1 match")
	d.press("enter")
	if !strings.Contains(d.here(), "\u25b8") {
		t.Errorf("not found in the picture: %s", d.here())
	}
	d.Resize(170, 60)
	d.settle()
	if n, x := shown(); n != all || x <= left {
		t.Errorf("beside the sidebar: %d cells from column %d, before %d from %d", n, x, all, left)
	}
	d.SetCell(page.Cell{})
	d.settle()
	d.has("Alice", "Hello there")
}

func TestPageButton(t *testing.T) {
	g := pageRepo(t)
	d := start(t, g.Dir, 120, 60).press("v")
	d.goTo("three lines")
	d.press("v")
	for y, l := range strings.Split(d.screen(), "\n") {
		if i := strings.Index(l, "[Diff] Page"); i >= 0 {
			d.Mouse(len([]rune(l[:i]))+8, y, "left")
			break
		}
	}
	d.settle()
	d.has("Diff [Page]")
}
