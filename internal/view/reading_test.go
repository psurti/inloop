package view

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/files"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// readAt opens inloop on a path, as "inloop PATH" does. It has no repository.
func readAt(t testing.TB, path string, w, h int) *driver {
	t.Helper()
	d := beginRead(t, path, w, h)
	d.settle()
	return d
}

func beginRead(t testing.TB, path string, w, h int) *driver {
	t.Helper()
	to, err := files.Find(path)
	if err != nil {
		t.Fatal(err)
	}
	d := &driver{t: t}
	d.App = New(nil, colour.TreeSitter, Hooks{
		Copy:       func(s string) error { d.clip = s; return nil },
		SaveEngine: func(e colour.Engine) { d.saved = append(d.saved, e) },
		SaveTheme:  func(t *Theme) { d.themes = append(d.themes, t) },
		Helper:     page.NewHelper(context.Background()),
		Support:    support(t),
		Read:       &to,
	})
	t.Cleanup(func() { d.Close(); close(d.paint) })
	d.Resize(w, h)
	d.Start()
	return d
}

func shelfOf(t testing.TB, fs ...string) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		put(t, filepath.Join(d, f), "text of "+f+"\n")
	}
	return d
}

func put(t testing.TB, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (d *driver) says(want string) {
	d.t.Helper()
	if d.msg != want {
		d.t.Fatalf("the message is %q, not %q", d.msg, want)
	}
}

func TestReadMarkdown(t *testing.T) {
	dir := shelfOf(t, "other.txt")
	put(t, dir+"/a.md", "# Title\n\nSome *words* here.\n")
	for _, w := range []int{80, 120, 160} {
		d := readAt(t, dir+"/a.md", w, 24)
		d.has("Title", "Some words here.", " Text [Page]", "a.md")
		d.hasNot("*words*", "Diff", "Changed lines", "Full files", "Changes", "History", "other.txt", "+Some", "next change")
		d.press("s")
		d.says(otherVersion)
		d.press("v").has("*words*", "[Text] Page")
		d.says("Text")
		d.press("s")
		d.says(notCompared)
		d.press("v")
		d.says("Page")
		d.press("Y")
		if d.clip != dir+"/a.md" {
			t.Error("copied ", d.clip)
		}
	}
}

func TestReadHomePath(t *testing.T) {
	dir := shelfOf(t, "notes/a.txt")
	t.Setenv("HOME", dir)
	d := readAt(t, dir+"/notes/a.txt", 120, 24)
	d.has("~/notes")
	d.press("Y")
	if d.clip != dir+"/notes/a.txt" {
		t.Error("copied ", d.clip)
	}
}

func TestReadingKeys(t *testing.T) {
	d := readAt(t, shelfOf(t, "a.go")+"/a.go", 120, 24)
	for k, want := range map[string]string{
		"2": noRepo, "3": noRepo, "R": noRepo, "f": notCompared, "F": notCompared, "n": notCompared, "p": notCompared, "s": notCompared,
	} {
		d.press(k)
		d.says(want)
	}
	d.press("?")
	for range 3 {
		d.hasNot("Compare", "History", "conflict", "commit")
		d.press("pgdown")
	}
	d.press("q")
	d.Quit = false
	d.press("esc", "1").has("1 Files", "a.go")
}

func TestReadKeepsTheText(t *testing.T) {
	dir := shelfOf(t)
	p := dir + "/a.txt"
	put(t, p, numbered(100))
	d := readAt(t, p, 120, 24)
	d.goTo("line 50")
	put(t, p, "new\nnew\n"+numbered(100))
	d.press("r")
	d.says("Refreshed")
	if !strings.Contains(d.here(), "line 50") {
		t.Error("the line was lost: ", d.here())
	}
	for name, spoil := range map[string]func(){
		"gone":   func() { os.Remove(p) },
		"folder": func() { os.Remove(p); os.Mkdir(p, 0o755) },
		"locked": func() { os.Remove(p); put(t, p, "x"); os.Chmod(p, 0) },
	} {
		if name == "locked" && os.Getuid() == 0 {
			continue
		}
		spoil()
		d.press("r")
		if !strings.Contains(d.here(), "line 50") || !strings.HasPrefix(d.msg, "a.txt was not read again: ") {
			t.Errorf("%s: %q, %q", name, d.msg, d.here())
		}
		os.Remove(p)
	}
	put(t, p, "back\n")
	d.press("r").has("back")
	d.says("Refreshed")
}

// The page is read again too, at the same place.
func TestReadPageAgain(t *testing.T) {
	dir := shelfOf(t)
	p := dir + "/a.md"
	text := ""
	for i := range 60 {
		text += fmt.Sprintf("Part *%d* here.\n\n", i)
	}
	put(t, p, text)
	d := readAt(t, p, 120, 24)
	d.goTo("Part 40 here")
	put(t, p, "First.\n\n"+text)
	d.Edited("", nil)
	d.settle()
	if !d.doc.files[0].md.paged || !strings.Contains(d.here(), "Part 40 here") {
		t.Error(d.here())
	}
}

// A file that disappears before it is read can be read once it is back.
func TestReadAfterFailure(t *testing.T) {
	dir := shelfOf(t, "a.md")
	d := beginRead(t, dir+"/a.md", 120, 24)
	d.settle()
	d.doc = &document{} // as if it had not been read
	d.lay, d.tops = nil, []int{0}
	os.Remove(dir + "/a.md")
	d.press("r").has("Cannot open a.md: no such file")
	put(t, dir+"/a.md", "back\n")
	d.press("r").has("back")
	d.says("")
}

// If a page cannot be made, the text is there with the reason, also when the
// folder has a long name.
func TestReadWithoutPage(t *testing.T) {
	name := strings.Repeat("long folder/", 12) + "b.md"
	dir := shelfOf(t, "a.txt", name)
	d := readAt(t, dir+"/a.txt", 120, 24)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d.helper = page.NewHelper(ctx)
	d.openPath(dir + "/" + name)
	d.settle()
	d.has("[Text] Page", "text of long folder/", "The page of b.md could not be made: ")
	if !strings.Contains(d.msg, "cancel") && !strings.Contains(d.msg, "two seconds") {
		t.Error("there is no reason: ", d.msg)
	}
	d.has(d.msg) // all of it
	os.Remove(dir + "/" + name)
	d.press("o").has("Cannot open b.md: it cannot be found any more")
}

// A click where a diff has the button for full files does nothing.
func TestReadingHasNoFullButton(t *testing.T) {
	d := readAt(t, shelfOf(t, "a.txt")+"/a.txt", 120, 24)
	for x := 100; x < 120; x++ {
		d.Mouse(x, 0, "left")
		if !d.cfg.full {
			t.Fatal("a click at column ", x, " changed the view")
		}
	}
}

func TestListBeforeTheFile(t *testing.T) {
	dir := shelfOf(t, "a.md", "z.md", ".secret.md")
	for _, name := range []string{"z.md", ".secret.md"} {
		d := beginRead(t, dir+"/"+name, 120, 24)
		if !d.none() {
			t.Fatal("the file is there already")
		}
		d.Key("b")
		d.settle()
		if e := d.marked(); e == nil || e.name != name {
			t.Errorf("%s: the highlight is on %v", name, e)
		}
	}
}

func TestNameInOtherCapitals(t *testing.T) {
	dir := shelfOf(t, "a.md", "README.md", ".Secret.md", "Alpha/x", "Notes/n.md")
	if _, err := os.Stat(dir + "/readme.md"); err != nil {
		t.Skip("this disk tells the names apart")
	}
	for in, want := range map[string]string{"readme.md": "README.md", ".secret.md": ".Secret.md"} {
		d := readAt(t, dir+"/"+in, 160, 24)
		d.press("b")
		for range 2 {
			if e := d.marked(); e == nil || e.name != want || d.openIn(dir) != want {
				t.Fatalf("%s: the highlight is on %v", in, e)
			}
			d.press("r")
		}
		was := d.doc
		d.sideFocus = true
		if d.press("enter"); d.doc.files[0].abs != was.files[0].abs {
			t.Error("the open file was opened again")
		}
	}
	d := readAt(t, dir+"/notes", 160, 24)
	d.toRow("..")
	d.press("enter")
	if e := d.marked(); e == nil || e.name != "Notes" {
		t.Error("the highlight is on ", e)
	}
}

func TestOddNamesInTheList(t *testing.T) {
	dir := shelfOf(t, "a.md", "b.txt")
	os.Symlink("nowhere", dir+"/broken.md")
	if err := syscall.Mkfifo(dir+"/pipe", 0o644); err != nil {
		t.Fatal(err)
	}
	d := readAt(t, dir, 160, 24)
	group := ""
	for _, r := range d.shelf.rows {
		if r.head != "" {
			group = r.head
		} else if d.shelf.entries[r.file].name == "broken.md" && group != "Other files" {
			t.Error("a broken link is under ", group)
		}
	}
	for _, k := range []string{"o", "enter"} {
		d.sideFocus = true
		d.toRow("pipe")
		d.press(k)
		d.says("Cannot open pipe: this is neither a file nor a folder")
		if d.Edit != nil {
			t.Error("the editor gets a pipe")
		}
	}
}

func TestReadWithoutText(t *testing.T) {
	dir := shelfOf(t)
	put(t, dir+"/bin.md", "a\x00b")
	put(t, dir+"/empty.md", "")
	readAt(t, dir+"/bin.md", 120, 24).has("Binary file: 3 bytes")
	readAt(t, dir+"/empty.md", 120, 24)
	put(t, dir+"/empty.txt", "")
	readAt(t, dir+"/empty.txt", 120, 24).has("The file is empty")

	big := "# Big *title*\n\n" + strings.Repeat("word ", doc.MaxSize/5+1) + "\n"
	put(t, dir+"/big.md", big)
	d := readAt(t, dir+"/big.md", 120, 24)
	d.has("Enter loads it", "5.0 MB")
	d.press("r").has("Enter loads it")
	d.press("enter").has("Big title", "Text [Page]")
	d.press("r").has("Big title", "Text [Page]")
	d.says("Refreshed")

	// It is unreadable only when it is opened.
	put(t, dir+"/late.md", "x")
	d = beginRead(t, dir+"/late.md", 120, 24)
	d.settle()
	put(t, dir+"/z.md", "zebra\n")
	d.press("b")
	d.press("r")
	os.Remove(dir + "/late.md")
	os.Remove(dir + "/z.md")
	d.press("tab") // to the list
	d.toRow("z.md")
	d.press("enter")
	d.says("Cannot open z.md: no such file or directory")
	d.has("x")
}

// toRow moves the highlight to a name in the list.
func (d *driver) toRow(name string) {
	d.t.Helper()
	for i, r := range d.shelf.rows {
		if r.file >= 0 && d.shelf.entries[r.file].name == name {
			d.sel[tabFiles] = i
			d.reveal()
			return
		}
	}
	d.t.Fatalf("%s is not listed:\n%s", name, d.screen())
}

func TestFilesOfTheFolder(t *testing.T) {
	dir := shelfOf(t, "b.md", "A.md", "z.txt", ".secret.md", "sub/deep.md")
	for _, w := range []int{80, 120, 160} {
		d := readAt(t, dir+"/b.md", w, 24)
		if d.sideOn || d.shelf.dir != "" {
			t.Fatal("the folder is read before it is needed")
		}
		d.press("b")
		for i, want := range []string{filepath.Base(dir), "../", "Markdown", "A.md", "b.md", "Other files", "z.txt", "Folders", "sub/", ""} {
			row := []rune(d.line(d.y0() + 1 + i))[:d.sideW()-1]
			if got := strings.TrimSpace(string(row)); got != want {
				t.Fatalf("row %d is %q, not %q:\n%s", i, got, want, d.screen())
			}
		}
		d.hasNot(".secret.md")
		if e := d.marked(); e == nil || e.name != "b.md" {
			t.Fatalf("the highlight is on %v", e)
		}
		d.sideFocus = true
		d.toRow("A.md")
		d.press("Y")
		if d.clip != dir+"/A.md" {
			t.Error("copied ", d.clip)
		}
		d.press("o")
		if d.Edit == nil || d.Edit.Path != dir+"/A.md" {
			t.Error("the editor gets ", d.Edit)
		}
		d.Edit = nil
		d.press("enter").has("text of A.md")
		if d.sideFocus {
			t.Error("the list keeps the keys")
		}
	}
	d := readAt(t, dir+"/.secret.md", 120, 24) // it has a row while it is open
	d.press("b").has(".secret.md")
	if e := d.marked(); e == nil || e.name != ".secret.md" {
		t.Errorf("the highlight is on %v", e)
	}
	d.press("r").has(".secret.md")
}

func TestReadFolder(t *testing.T) {
	dir := shelfOf(t, "a.txt", "sub/deep.md", "sub/more.md", ".dot/in.md", "empty/x")
	os.Remove(dir + "/empty/x")
	for _, w := range []int{80, 120, 160} {
		d := readAt(t, dir, w, 24)
		d.has("a.txt", "sub/")
		if !d.sideOn || !d.sideFocus {
			t.Fatal("the list does not have the keys")
		}
		if d.doc.empty != chooseFile {
			t.Error(d.doc.empty)
		}
		d.press("s", "v", "o", "y", "f")
	}
	put(t, dir+"/ReadMe.md", "# Welcome *all*\n")
	d := readAt(t, dir, 160, 24)
	d.has("Welcome all", "a.txt")
	if !d.sideFocus {
		t.Error("the README takes the keys")
	}
	d.toRow("sub")
	d.press("Y")
	if d.clip != dir+"/sub" {
		t.Error("copied ", d.clip)
	}
	d.press("o")
	d.says("This is a folder. Enter lists its files")
	d.press("enter").has("deep.md", "Welcome all")
	if d.marked().name != "deep.md" {
		t.Error("the highlight is on ", d.marked())
	}
	d.toRow("..")
	d.press("enter")
	if e := d.marked(); e == nil || e.name != "sub" || d.shelf.dir != dir {
		t.Error("the highlight is on ", e)
	}
	d.toRow("empty")
	d.press("enter").has("Nothing to list here", "../")
	if d.marked().name != ".." {
		t.Error("the highlight is on ", d.marked())
	}

	d = readAt(t, dir+"/.dot", 160, 24) // up from a hidden folder
	d.toRow("..")
	d.press("enter").has(".dot/")
	if d.marked().name != ".dot" {
		t.Error("the highlight is on ", d.marked())
	}
	d.press("r").has(".dot/")

	d = readAt(t, dir+"/sub", 160, 24) // the folder disappears
	os.RemoveAll(dir + "/sub")
	d.press("r").has("deep.md")
	d.says("The folder was not read again: no such file or directory")
	d = readAt(t, "/", 160, 24)
	if d.shelf.entries[0].name == ".." {
		t.Error("something is above /")
	}
}

func TestLockedFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := shelfOf(t, "locked/a")
	os.Chmod(dir+"/locked", 0)
	defer os.Chmod(dir+"/locked", 0o755)
	d := readAt(t, dir, 160, 24)
	d.toRow("locked")
	d.press("enter").has("Cannot be read", "../", "Cannot list locked: permission denied")
	d.toRow("..")
	d.press("enter").has("locked/")
}

// A link to a folder leads to it, and ".." to the parent of what it names.
func TestLinkedFolder(t *testing.T) {
	dir := shelfOf(t, "real/sub/a.md", "home/x")
	os.Symlink(dir+"/real/sub", dir+"/home/link")
	d := readAt(t, dir+"/home", 160, 24)
	d.toRow("link")
	d.press("enter").has("a.md")
	d.toRow("..")
	d.press("enter")
	if d.shelf.dir != dir+"/real" {
		t.Error(d.shelf.dir)
	}
}

func TestOnlyTheLastFileOpens(t *testing.T) {
	dir := shelfOf(t, "a.md", "b.md", "c.md")
	for range 20 {
		d := readAt(t, dir+"/c.md", 160, 24)
		d.press("b")
		d.openPath(dir + "/a.md")
		d.openPath(dir + "/b.md")
		d.settle()
		d.has("text of b.md")
		d.openPath(dir + "/a.md")
		d.sideFocus = true
		d.toRow("b.md")
		d.Key("enter") // the open one, instead of a.md
		d.settle()
		d.has("text of b.md")
	}
}

// Whether a file is in a repository, and in which state, makes no difference.
func TestReadInRepository(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.md", "one\n")
	g.Commit("one")
	text := "# One\n\n<<<<<<< ours\nx\n=======\ny\n>>>>>>> theirs\n"
	g.Write("a.md", text)
	dir := shelfOf(t)
	put(t, dir+"/a.md", text)
	in, out := readAt(t, g.Dir+"/a.md", 79, 24), readAt(t, dir+"/a.md", 79, 24)
	for _, k := range []string{"t", "t", "v", "end", "R"} {
		a := strings.Split(in.press(k).screen(), "\n")
		b := strings.Split(out.press(k).screen(), "\n")
		if !slices.Equal(a[2:], b[2:]) { // the header has the folder
			t.Fatalf("after %s:\n%s\n%s", k, strings.Join(a, "\n"), strings.Join(b, "\n"))
		}
	}
}

func TestReadingNeverMeetsGit(t *testing.T) {
	testrepo.Gopls(t)
	dir := shelfOf(t, "sub/d.md", "sub/e.txt", ".hid/f.md")
	r := rand.New(rand.NewSource(5))
	put(t, dir+"/README.md", markup(r))
	put(t, dir+"/b.txt", numbered(200))
	put(t, dir+"/lib.go", lib)
	put(t, dir+"/main.go", mainGo("func Old() { Load() }", ""))
	followed := 0
	keys := strings.Fields("ctrl+n ctrl+p ctrl+v pgup home end n p ] [ enter enter enter c e E f s b { } 1 2 3 R tab tab t m y Y left right right esc f esc b ctrl+a ctrl+e x esc ctrl+g / ctrl+s ctrl+r n i ? r o down down up v v w W d u , . backspace ctrl+c")
	bad := []string{"History", "Changes  ", "commit ", "Uncommitted", "onflict", "Compare", "pull request", "Changed lines", "Full files", "Diff"}
	steps := 5000
	if race {
		steps = 1500
	}
	contents := func() string {
		var b strings.Builder
		filepath.WalkDir(dir, func(p string, e os.DirEntry, _ error) error {
			if p != dir+"/sub/d.md" { // this test writes it
				text, _ := os.ReadFile(p)
				fmt.Fprintf(&b, "%s %q\n", p, text)
			}
			return nil
		})
		return b.String()
	}
	before := contents()
	d := readAt(t, dir, 160, 24)
	for i := range steps {
		switch r.Intn(12) {
		case 0:
			d.Resize([]int{39, 60, 80, 100, 120, 150, 200}[r.Intn(7)], []int{9, 10, 24, 50}[r.Intn(4)])
		case 1, 2:
			d.Mouse(r.Intn(d.W), r.Intn(d.H), []string{"left", "left", "drag", "release", "up", "down"}[r.Intn(6)])
		case 3:
			d.settle()
		case 4:
			if r.Intn(4) == 0 {
				put(t, dir+"/sub/d.md", markup(r))
			} else if r.Intn(4) == 0 {
				os.Remove(dir + "/sub/d.md")
			}
		case 5:
			// Stay near the files that this test made.
			if !strings.HasPrefix(d.shelf.dir, dir) {
				d.list(dir, "", nil)
				d.settle()
			}
		default:
			d.Key(keys[r.Intn(len(keys))])
		}
		if r.Intn(40) == 0 {
			d.goAnywhere(r)
		}
		if r.Intn(25) == 0 { // to a name, and along it
			for d.help || d.Typing() || d.ask != nil {
				d.Key("ctrl+g")
			}
			if r.Intn(2) == 0 {
				d.openPath(dir + "/lib.go")
				d.settle()
			}
			if d.sideFocus {
				d.Key("tab")
			}
			if !d.none() {
				d.toName(r)
				d.Key([]string{"d", "u", "i", ",", "."}[r.Intn(5)])
				d.Key("enter")
			}
			if r.Intn(3) > 0 {
				d.settle()
			}
			if d.doc.site != nil {
				followed++
			}
		}
		d.Quit, d.Edit = false, nil
		s := d.Frame().Dump()
		if d.tab != tabFiles {
			t.Fatalf("step %d: tab %d", i, d.tab)
		}
		for _, b := range bad {
			if strings.Contains(s, b) {
				t.Fatalf("step %d: %q is on the screen:\n%s", i, b, s)
			}
		}
		if !d.none() && (d.cur < d.top || d.cur >= d.top+d.body() || d.cur >= d.total()) {
			t.Fatalf("step %d: line %d is not on the screen, which starts at %d", i, d.cur, d.top)
		}
	}
	d.settle()
	if followed == 0 {
		t.Error("no name led anywhere")
	}
	if contents() != before {
		t.Error("a key wrote a file")
	}
}

func TestReadingIsQuick(t *testing.T) {
	if race {
		t.Skip("the race detector makes everything slow")
	}
	dir := shelfOf(t)
	for i := range 10000 {
		if err := os.WriteFile(fmt.Sprintf("%s/file %d.txt", dir, i), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(t, dir+"/big.md", strings.Repeat("## Title\n\nSome *text* that wraps, and `code`.\n\n", (doc.MaxSize-5000)/48))
	keys := strings.Fields(strings.Repeat("down pgdown up pgup ", 25))
	measure := func(d *driver, what string) {
		t.Helper()
		var ts []time.Duration
		for _, k := range keys {
			began := time.Now()
			d.Key(k)
			d.Frame()
			ts = append(ts, time.Since(began))
			d.Run()
		}
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		if p := ts[len(ts)*95/100]; p > 100*time.Millisecond {
			t.Errorf("%s: 95 of 100 within %v", what, p)
		}
	}
	began := time.Now()
	d := beginRead(t, dir, 160, 50)
	d.Frame()
	if n := time.Since(began); n > 100*time.Millisecond {
		t.Error("the first frame took ", n)
	}
	d.settle()
	n := time.Since(began)
	if t.Logf("the list took %v", n); n > time.Second {
		t.Error("the list is slow")
	}
	measure(d, "the list")
	d = readAt(t, dir+"/big.md", 160, 50)
	measure(d, "the page")
	measure(d.press("v"), "the text")
}

// startOf is the column at which a text begins on the screen, or -1.
func (d *driver) startOf(s string) int {
	for _, l := range strings.Split(d.screen(), "\n") {
		if i := strings.Index(l, s); i >= 0 {
			return len([]rune(l[:i]))
		}
	}
	return -1
}

func TestListBesideTheFile(t *testing.T) {
	dir := shelfOf(t, "b.txt")
	put(t, dir+"/README.md", "First words of it.\n")
	for _, w := range []int{99, 100, 149, 150} {
		d := readAt(t, dir, w, 24)
		if !d.sideOn || !d.sideFocus {
			t.Fatalf("%d columns: the list does not have the keys", w)
		}
		if at := d.startOf("First words of it."); w < 100 && at >= 0 || w >= 100 && at < d.sideW() {
			t.Errorf("%d columns: the text begins at %d:\n%s", w, at, d.screen())
		}
	}

	d := readAt(t, dir, 120, 24)
	d.Resize(99, 24)
	if d.sideOn {
		t.Error("the list stays at 99 columns")
	}
	d.Resize(120, 24)
	if !d.sideOn {
		t.Error("the list does not come back")
	}
	d.press("b")
	d.Resize(99, 24)
	d.Resize(120, 24)
	if d.sideOn {
		t.Error("the list comes back although the user hid it")
	}

	d = readAt(t, dir, 100, 24)
	d.press("}", "}", "}")
	if d.mainW() != mainMin {
		t.Errorf("the text has %d columns", d.mainW())
	}
}

func TestKeysBesideTheFile(t *testing.T) {
	dir := shelfOf(t, "b.txt")
	put(t, dir+"/README.md", "First words of it.\n\nThe last ones.\n")
	d := readAt(t, dir, 120, 24)
	is := func(after string, on, focus bool) {
		t.Helper()
		if d.sideOn != on || d.sideFocus != focus {
			t.Fatalf("after %s: shown %v, with the keys %v", after, d.sideOn, d.sideFocus)
		}
	}
	d.press("esc")
	is("Esc", true, true)
	d.press("tab")
	is("Tab", true, false)
	d.press("esc")
	is("Esc in the text", true, false)
	d.press("down") // ends the wait for a key after Esc
	d.press("tab")
	is("a second Tab", true, true)
	d.press("b")
	is("b", false, false)
	d.press("b")
	is("a second b", true, false)
	d.press("z")
	is("z", false, false)
	d.press("z")
	is("a second z", true, false)

	d.press("v") // a page has no cursor in its lines
	x, y := d.startOf("The last ones."), 0
	for i, l := range strings.Split(d.screen(), "\n") {
		if strings.Contains(l, "The last ones.") {
			y = i
		}
	}
	d.press("tab")
	d.Mouse(x+4, y, "left")
	d.Mouse(x+4, y, "release")
	d.settle()
	is("a click in the text", true, false)
	if f := d.Frame(); f.CurX != x+4 || f.CurY != y {
		t.Errorf("the cursor is at %d, %d, not %d, %d", f.CurX, f.CurY, x+4, y)
	}

	d.press("tab")
	d.toRow("b.txt")
	d.press("enter").has("text of b.txt", "README.md")
	is("Enter", true, false)
}

func TestButtonsBesideTheFile(t *testing.T) {
	dir := shelfOf(t)
	put(t, dir+"/README.md", "First words of it.\n")
	d := readAt(t, dir, 118, 24)
	d.has("Text [Page]", openText)
	d.Resize(117, 24)
	d.settle()
	d.hasNot("Text [Page]", openText)
	d.press("b").has("Text [Page]", openText)
}
