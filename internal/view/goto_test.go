package view

import (
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

// to types a place after ":".
func (d *driver) to(place string) *driver {
	d.t.Helper()
	d.Key(":")
	for _, r := range place {
		d.Key(string(r))
	}
	return d.press("enter")
}

// goAnywhere asks for some line. Tasks can end meanwhile, and the input can
// stay open.
func (d *driver) goAnywhere(r *rand.Rand) {
	d.Key(":")
	for range r.Intn(4) {
		d.Key(string("0123456789:,"[r.Intn(12)]))
		if r.Intn(4) == 0 {
			d.Run()
		}
	}
	if r.Intn(8) > 0 {
		d.Key("enter")
	}
}

// stands checks the line of the cursor, its side, and the text from it on.
func (d *driver) stands(line, side int, text string) {
	d.t.Helper()
	d.reads(text)
	if s := d.standing(); s.line != line || s.at.side != side {
		d.t.Fatalf("line %d of side %d, not %d of %d:\n%s", s.line, s.at.side, line, side, d.screen())
	}
	if d.covered() {
		d.t.Fatalf("the header covers the line:\n%s", d.screen())
	}
}

func TestGoToLine(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat("0123456789", 30)
	g.Write("a.txt", numbered(200, "3=\tt\u00e9 e\u0301x", "150="+long))
	g.Write("b.txt", numbered(100))
	g.Commit("one")
	g.Write("a.txt", numbered(200, "3=\tt\u00e9 e\u0301x", "50=changed", "150="+long))
	g.Write("b.txt", "added\n"+numbered(100))
	g.Level()
	for _, w := range []int{80, 120, 170} {
		d := start(t, g.Dir, w, 30)
		d.hasNot("line 120")
		d.to("120").stands(120, 1, "line 120") // it was hidden
		d.to("120:6").stands(120, 1, "120")
		d.to("121,6").stands(121, 1, "121")
		d.to(" 122: ").stands(122, 1, "line 122")
		d.to("122:99").stands(122, 1, "2")
		d.to("3:2").stands(3, 1, "t\u00e9 e\u0301x")
		d.to("3:4").stands(3, 1, " e\u0301x")
		d.to("3:6").stands(3, 1, "e\u0301x") // within a character
		d.to("3:7").stands(3, 1, "x")
		d.to("150:281").stands(150, 1, long[280:]) // on a wrapped row
		d.to("150:999").stands(150, 1, "9")
		d.to("201").stands(200, 1, "line 200")
		d.has("This text has only 200 lines")
		d.to("99999999999999999999999").stands(200, 1, "line 200")
		d.to("1").stands(1, 1, "line 1")
		d.says("")

		d.press("]").to("2").stands(2, 1, "line 1") // the second file
		if d.standing().path != "b.txt" {
			t.Error(d.standing().path)
		}
		d.press("[", "[", "c").to("60").stands(60, 1, "line 60") // collapsed
		d.press("f").to("61").stands(61, 1, "line 61")
	}
}

func TestGoToLineInput(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(200))
	d := start(t, g.Dir, 170, 30)
	d.to("20:3")
	const want = "Type a line such as 120, or a line and a column such as 120:8"
	for in, say := range map[string]string{
		"": want, "a.go:12": want, ":8": want, "1:2:3": want, "+4": want, "1 2": want, "q": want,
		"0": "Lines and columns are counted from 1", "5:0": "Lines and columns are counted from 1",
	} {
		d.to(in).has("Go to line: "+in, say)
		if !d.Typing() || d.Quit {
			t.Fatalf("%q closed the input", in)
		}
		if d.Frame().CurX >= 0 {
			t.Error("the cursor is still in the text")
		}
		d.press("esc")
		d.stands(20, 1, "ne 20")
	}
	d.to("4x")
	d.press("backspace", "backspace", "backspace", "3", "0", "enter")
	d.stands(30, 1, "line 30")
	for _, k := range []string{"esc", "ctrl+g", "alt+v"} {
		d.press(":", "4", k)
		if d.stands(30, 1, "line 30"); d.Typing() {
			t.Error(k, "does not close the input")
		}
	}
	d.press(":", "4", "space") // as pasted text ends
	d.press("enter").stands(4, 1, "line 4")
	d.press(":", "9")
	d.Mouse(100, 10, "left")
	if d.settle(); d.Typing() {
		t.Error("a click does not close the input")
	}
	d.hasNot("Go to line")

	// From the sidebar, and back.
	d.to("50").press("tab").to("60").stands(60, 1, "line 60")
	if d.sideFocus {
		t.Error("the sidebar keeps the keys")
	}
	d.press("backspace").stands(50, 1, "line 50")
	d.code("/").stands(60, 1, "line 60")
	d.press("m").to("62").press("y")
	if d.clip != "line 60\nline 61\nline 62\n" && d.clip != "line 60\nline 61\nline 62" {
		t.Errorf("selected %q", d.clip)
	}
}

func TestGoToLineSides(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", "gone\n"+numbered(100))
	g.Write("deleted.txt", numbered(30))
	g.Commit("one")
	g.Write("a.txt", numbered(100, "50=altered"))
	os.Remove(filepath.Join(g.Dir, "deleted.txt"))
	g.Write("new.txt", numbered(30))
	d := start(t, g.Dir, 170, 40)
	d.goTo("altered")
	d.stands(50, 1, "altered")
	d.press("x").stands(51, 0, "line 50")
	d.to("81").stands(81, 0, "line 80")
	d.press("x").to("81").stands(81, 1, "line 81")
	d.press("]").to("12").stands(12, 0, "line 12") // no new text
	d.press("]").to("12").stands(12, 1, "line 12") // no old text, though that side was in use

	d = start(t, g.Dir, 80, 40)
	d.goTo("gone")
	d.stands(1, 0, "gone")
	d.to("81").stands(81, 1, "line 81") // unified: the new text, also from a removed line
	d.press("]").to("12").stands(12, 0, "line 12")
}

func TestGoToLineWithoutLines(t *testing.T) {
	g := testrepo.New(t)
	g.Write("moved.txt", numbered(20))
	g.Write("mode.sh", "x\n")
	in := testrepo.New(t)
	in.Write("x", "1\n")
	in.Commit("first")
	g.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", in.Dir, "sub")
	g.Commit("one")
	g.Git("mv", "moved.txt", "other.txt")
	g.Git("add", "-A")
	os.Chmod(filepath.Join(g.Dir, "mode.sh"), 0o755)
	g.Write("bin", "a\x00b")
	g.Write("empty", "")
	sub := &testrepo.Repo{Dir: filepath.Join(g.Dir, "sub"), T: t}
	sub.Write("x", "2\n")
	sub.Commit("second")
	d := start(t, g.Dir, 120, 40)
	seen := 0
	for i, f := range d.doc.files {
		d.rowTo(i)
		d.press(":")
		if f.Path == "sub" {
			d.press("1", "enter")
			if s := d.standing(); s.line != 1 || !strings.HasPrefix(d.rest(), "Subproject") {
				t.Errorf("%+v", s)
			}
			seen++
			continue
		}
		seen++
		if d.says(noNumbers); d.Typing() {
			t.Error(f.Path, "opens the input")
		}
	}
	if seen != 5 {
		t.Fatal(seen, d.screen())
	}

	d.press("2", "down", "enter") // the commit must be open before the next keys
	d.press("home", ":")          // its message
	if d.says(noNumbers); d.Typing() {
		t.Error("the input opens on a message")
	}
	d = start(t, testrepo.New(t).Dir, 120, 30)
	d.press(":").says(noNumbers)
	h, _, _ := describe(t, "Words\n\nMore\n", 120, 30)
	h.goTo("Words")
	h.press(":").says(noNumbers)
	h.press("v", ":").says(noNumbers)
}

// What arrives while the reader types must not make commands of the rest.
func TestArrivalsWaitForTheLine(t *testing.T) {
	wait := func(d *driver, after string) {
		t.Helper()
		d.Key("1")
		d.until("it has arrived", func() bool { return d.late != nil })
		d.settle()
		if d.press("2"); !d.Typing() || d.toLine.text != "12" || d.ask != nil || d.mg != nil {
			t.Fatalf("the input was closed:\n%s", d.screen())
		}
		d.press("esc").has(after)
	}
	t.Run("commit", func(t *testing.T) {
		g := testrepo.New(t)
		g.Write("a.txt", numbered(50))
		g.Commit("one")
		g.Write("a.txt", numbered(50, "9=later"))
		g.Commit("two")
		for _, k := range []string{":", "/"} {
			d := start(t, g.Dir, 170, 30)
			d.goTo("line 7")
			d.press("2")
			d.sel[2] = 1
			d.Key("enter")
			d.Key(k)
			d.Key("1")
			d.until("it has arrived", func() bool { return d.late != nil })
			if d.press("2"); !d.Typing() {
				t.Fatal(k, "was closed")
			}
			d.press("esc").has("one")
			d.hasNot("later")
		}
	})
	t.Run("file", func(t *testing.T) {
		d := readAt(t, shelfOf(t, "a.txt", "b.txt")+"/a.txt", 170, 30)
		d.openPath(filepath.Dir(d.doc.files[0].abs) + "/b.txt")
		d.Key(":")
		wait(d, "text of b.txt")
	})
	t.Run("pull request", func(t *testing.T) {
		h, _, _ := pulls(t)
		d := review(t, h.Mine.Dir, 170, 30)
		d.press("1", "enter", "3")
		h.Hang("fetch")
		d.Key("enter")
		d.Key(":")
		h.Go("fetch")
		wait(d, "in second")
	})
	t.Run("name", func(t *testing.T) {
		d := readAt(t, project(t)+"/main.go", 170, 30)
		d.put("func Start", "Load").press("d")
		d.Key("enter")
		d.Key(":")
		wait(d, "func Load() int")
	})
	t.Run("conflict", func(t *testing.T) {
		g := conflict(t)
		d := start(t, g.Dir, 120, 40)
		d.goTo("no conflict")
		d.resolveFile("a.go", "")
		d.Key(":")
		wait(d, "Resolving a.go")
		d.press(",")
		d.Close() // keeps the decision
		d = start(t, g.Dir, 120, 40, "HEAD")
		d.press("esc")
		d.goTo("unstaged change")
		d.Key(":")
		d.Start()
		wait(d, "inloop has unsaved decisions for a.go")
	})
	t.Run("comparison", func(t *testing.T) {
		g := testrepo.New(t)
		g.Write("a.txt", numbered(50))
		g.Commit("one")
		g.Write("a.txt", numbered(50, "9=later"))
		g.Commit("two")
		g.Write("a.txt", numbered(50, "9=now"))
		d := start(t, g.Dir, 170, 30, "HEAD")
		d.openCommit(g.Git("rev-parse", "HEAD"))
		d.settle()
		if d.doc.commit == nil {
			t.Fatal(d.screen())
		}
		d.goTo("line 7")
		d.startCompare()
		d.Key(":")
		wait(d, "now")
		if d.doc != d.cmpDoc {
			t.Error("the comparison did not open")
		}
	})
	t.Run("editor from the list", func(t *testing.T) {
		dir := shelfOf(t, "a.txt", "b.txt")
		d := readAt(t, dir+"/a.txt", 170, 30)
		d.press("b", "tab")
		if !d.sideFocus {
			d.press("tab")
		}
		d.toRow("b.txt")
		d.Key("o")
		d.Key(":")
		d.Key("1")
		d.until("it has arrived", func() bool { return d.late != nil })
		if d.Edit != nil || !d.Typing() {
			t.Fatal("the editor did not wait")
		}
		if d.press("esc"); d.Edit == nil || d.Edit.Path != dir+"/b.txt" {
			t.Error("the editor does not open afterwards")
		}
	})
	t.Run("editor", func(t *testing.T) {
		d := readAt(t, shelfOf(t, "a.txt")+"/a.txt", 170, 30)
		d.Key("o")
		d.Key(":")
		wait(d, "text of a.txt")
		if d.Edit == nil {
			t.Error("the editor does not open afterwards")
		}
	})
}

// The wheel can lead to text without line numbers while the input is open.
func TestGoToLineAfterTheWheel(t *testing.T) {
	d, _, _ := describe(t, strings.Repeat("Some *words* here.\n\n", 40), 120, 20)
	d.goTo("in first")
	d.press(":", "3")
	for i := 0; !d.doc.files[0].message || d.standing().path != d.doc.files[1].Path; i++ {
		if i == 100 {
			t.Fatal("the description is out of reach", d.screen())
		}
		d.Mouse(50, 10, "up")
	}
	if d.press("enter").says(noNumbers); !d.doc.files[1].md.paged || len(d.back) > 0 {
		t.Error("the description became text")
	}
	d.has("Some words here.")
}

// Backspace leads back to a page, also if its text was read again meanwhile.
func TestBackToThePage(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Title\n\n")
	for i := range 60 {
		b.WriteString("Part " + numbered(1, "1=number *"+string(rune('a'+i%26))+string(rune('a'+i/26))+"*") + "\n")
	}
	text := b.String()
	onPage := func(d *driver) {
		t.Helper()
		if f, _, _ := d.row(d.cur); !f.md.paged || !strings.Contains(d.here(), "number ea") {
			t.Fatalf("page %v, at %q:\n%s", f.md.paged, d.here(), d.screen())
		}
	}
	dir := shelfOf(t)
	for _, change := range []bool{false, true} {
		put(t, dir+"/a.md", text)
		d := readAt(t, dir+"/a.md", 120, 24)
		d.goTo("number ea")
		d.to("83")
		if change {
			put(t, dir+"/a.md", text+"\nMore\n")
		}
		d.press("r").press("backspace")
		onPage(d)
		d.code("/")
		if s := d.standing(); s.paged || s.line != 83 {
			t.Errorf("forward leads to %+v", s)
		}
	}

	g := testrepo.New(t)
	g.Write("a.md", text)
	g.Write("b.txt", numbered(40))
	g.Commit("one")
	g.Write("b.txt", numbered(40, "9=later"))
	g.Commit("two")
	g.Write("a.md", strings.ReplaceAll(text, "Part", "Piece"))
	for _, w := range []int{80, 170} {
		d := start(t, g.Dir, w, 24)
		for _, commit := range []bool{false, true} {
			if commit {
				d.openCommit(g.Git("rev-parse", "HEAD~1"))
				d.settle()
			}
			d.rowTo(slices.IndexFunc(d.doc.files, func(f *file) bool { return f.Path == "a.md" }))
			d.goTo("number ea")
			d.to("83").hasNot("[Page]")
			if commit {
				d.openCommit(g.Git("rev-parse", "HEAD"))
				d.settle()
				d.has("later")
			} else {
				d.press("r")
			}
			d.press("backspace")
			onPage(d)
		}

		// Two pages, and the header of a page.
		if w == 170 {
			d.showChanges()
			d.press("s")
			d.goTo("number ea")
			d.to("83").press("r").press("backspace")
			if f := d.doc.files[0]; !f.md.paged || !f.md.two || !strings.Contains(d.here(), "number ea") {
				t.Errorf("two pages: %v %v %q", f.md.paged, f.md.two, d.here())
			}
			d.press("home").to("83").press("r").press("backspace")
			if !d.doc.files[0].md.paged || d.cur != 0 {
				t.Error("the header is not back", d.cur)
			}
		}
	}
}

// A file that has conflicts by now is no page any more.
func TestBackToAConflict(t *testing.T) {
	for _, header := range []bool{false, true} {
		g := testrepo.New(t)
		text := func(s string) string { return "# Title\n\n" + strings.Repeat("Some *words*.\n\n", 20) + s + "\n" }
		g.Write("a.md", text("base"))
		g.Commit("one")
		g.Git("checkout", "-q", "-b", "side")
		g.Write("a.md", text("theirs"))
		g.Commit("theirs")
		g.Git("checkout", "-q", "main")
		g.Write("a.md", text("ours"))
		d := start(t, g.Dir, 170, 30)
		if d.goTo("Some words."); header {
			d.press("home")
		}
		d.to("21")
		g.Commit("ours")
		d.openCommit(g.Git("rev-parse", "HEAD"))
		d.settle()
		g.Try("merge", "side")
		d.press("r").press("backspace")
		f, _, _ := d.row(d.cur)
		if f.Group != doc.Conflicted || !f.hasText() {
			t.Fatalf("group %v, text %v:\n%s", f.Group, f.hasText(), d.screen())
		}
		if f.md.paged || f.md.next != nil {
			t.Errorf("the conflict is a page:\n%s", d.screen())
		}
	}
}

func TestRefreshWhileTypingALine(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(50))
	d := start(t, g.Dir, 120, 30)
	d.to("20")
	g.Write("a.txt", "first\n"+numbered(50))
	d.Key("r")
	d.press(":", "3", "0")
	if !d.Typing() {
		t.Fatal("the refresh closed the input")
	}
	d.press("enter").stands(30, 1, "line 29")
}

func TestGoToLineInAList(t *testing.T) {
	dir := project(t)
	d := readAt(t, dir+"/main.go", 170, 30)
	d.put("func Start", "Load").press("u", "enter")
	if !d.doc.list {
		t.Fatal(d.screen())
	}
	d.to("1")
	if s := d.standing(); s.line != 1 {
		t.Errorf("line %d:\n%s", s.line, d.screen())
	}
}

func TestReadAtLine(t *testing.T) {
	dir := shelfOf(t, "b.txt")
	put(t, dir+"/a.go", "package a\n\n"+strings.Repeat("// more\n", 80)+"func F() {}\n")
	put(t, dir+"/a.md", "# Title\n\n"+strings.Repeat("Some *words*.\n\n", 40))
	put(t, dir+"/bin", "a\x00b")
	big := strings.Repeat("0123456789 some words\n", doc.MaxSize/20)
	put(t, dir+"/big.txt", big)
	put(t, dir+"/big.md", big)
	for _, w := range []int{80, 170} {
		d := readAt(t, dir+"/a.go:83:6", w, 24)
		d.stands(83, 1, "F() {}")
		d.press("backspace").stands(83, 1, "F() {}") // there was no place before it
		d.press("up", "r").stands(82, 1, "re")       // it counts once
		d.openPath(dir + "/b.txt")
		d.settle()
		d.has("text of b.txt")
		if d.cur != 0 {
			t.Error("another file starts at", d.cur)
		}

		// A page has no line numbers.
		d = readAt(t, dir+"/a.md:41", w, 24)
		d.stands(41, 1, "Some *words*.")
		d.has("[Text] Page")
		d.press("r").stands(41, 1, "Some *words*.")
		d.press("v").has("[Page]")
		d.to("43:6").stands(43, 1, "*words*.")
		d.press("backspace").has("[Page]", "Some words.")
		d.code("/").stands(43, 1, "*words*.")

		// Nor one that is still being made.
		d.press("home")
		d.doc.files[0].md.parsed = parsed{}
		d.Key("v")
		d.to("43").stands(43, 1, "Some *words*.")

		for _, n := range []string{"big.txt", "big.md"} {
			d = readAt(t, dir+"/"+n+":90000:12", w, 24)
			d.stands(90000, 1, "some words")
			d = readAt(t, dir+"/"+n, w, 24)
			d.to("90000:12").stands(90000, 1, "some words")
		}
		d = readAt(t, dir+"/bin:3", w, 24)
		d.says(noNumbers)
		d.has("Binary file")
	}
}

func TestReadAtLineAfterFailure(t *testing.T) {
	dir := shelfOf(t)
	put(t, dir+"/a.txt", numbered(90))
	d := beginRead(t, dir+"/a.txt:50", 120, 24)
	os.Rename(dir+"/a.txt", dir+"/away")
	d.settle()
	if !d.none() { // it was read before it went away
		d.doc = &document{}
		d.lay, d.tops = nil, []int{0}
	}
	d.press("r").has("Cannot open a.txt: no such file")
	os.Rename(dir+"/away", dir+"/a.txt")
	d.press("r").stands(50, 1, "line 50")
}

func TestGoToLineInHelp(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(9))
	for _, d := range []*driver{start(t, g.Dir, 120, 60), readAt(t, g.Dir+"/a.txt", 120, 60)} {
		d.press("?").has("go to a line, such as 120 or 120:8")
	}
}
