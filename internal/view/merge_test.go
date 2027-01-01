package view

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/merge"
	"github.com/psurti/inloop/internal/testrepo"
)

func body(name, n string, more ...string) string {
	return "package main\n\nfunc main() {\n\tprintln(\"" + name + "\")\n}\n\n// one\n// two\n// three\n// four\n\nfunc other() int {\n\treturn " + n + "\n}\n" + strings.Join(more, "")
}

func conflict(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	g.Write("b.txt", "1\n2\n3\n")
	g.Write("gone.txt", "1\n")
	g.Write("z.txt", "no conflict\n")
	g.Write("a.go", body("base", "1"))
	g.Commit("base")
	g.Git("checkout", "-q", "-b", "feature")
	g.Write("a.go", body("right", "3"))
	g.Write("b.txt", "1\nright\n3\n")
	os.Remove(filepath.Join(g.Dir, "gone.txt"))
	g.Commit("theirs")
	g.Git("checkout", "-q", "main")
	g.Write("a.go", body("left", "2"))
	g.Write("b.txt", "1\nleft\n3\n")
	g.Write("gone.txt", "changed\n")
	g.Commit("ours")
	g.Try("merge", "feature")
	g.Write("z.txt", "unstaged change\n")
	g.Level()
	return g
}

func read(t *testing.T, g *testrepo.Repo, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(g.Dir, p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestResolveAll(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 120, 40)
	d.press("R")
	d.has("Resolving a.go", "3 conflicted files", "2 of 2 undecided", "Take main", "Take feature", "0 Original", `println("left")`, `println("right")`)
	before := read(t, g, "a.go")
	d.press("W")
	d.has("Not yet: 2 conflicts are undecided")
	d.press(",")
	d.has("Conflict 1 of 2: main", "Add feature", "1 of 2 undecided", "not saved")
	d.press(">")
	d.has("main, then feature")
	d.press("x")
	d.has("feature, then main")
	d.press("0")
	d.has(`println("base")`, "Conflict 1 of 2: original")
	d.press("u", "u", "u", "U")
	d.has("main, then feature")
	if read(t, g, "a.go") != before {
		t.Fatal("the file changed before saving")
	}
	d.press("n", ".")
	d.has("Conflict 2 of 2: feature", "nothing is undecided")
	d.press("W")
	want := strings.Replace(body("left", "3"), "\tprintln(\"left\")\n", "\tprintln(\"left\")\n\tprintln(\"right\")\n", 1)
	if s := read(t, g, "a.go"); s != want {
		t.Errorf("%s", s)
	}
	d.has("Resolving b.txt", "a.go is resolved. 2 conflicted files remain")
	d.press(".", "W")
	d.has("Resolving gone.txt", "feature deleted this file, and main changed it", "Keep the edited file (main)", "Delete the file (feature)")
	d.press("W")
	d.has("Choose a version first")
	d.press(".")
	if read(t, g, "gone.txt") != "changed\n" {
		t.Error("choosing already changed the file")
	}
	d.press("W")
	d.has("No conflicts remain. The merge is not finished. In the shell: git merge --continue", "Uncommitted changes")
	d.hasNot("Resolving")
	if s := g.Git("status", "--porcelain"); s != "M  a.go\nM  b.txt\nD  gone.txt\n M z.txt" {
		t.Errorf("%q", s)
	}
}

func TestThreeColumns(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 200, 40)
	d.press("R")
	l := d.line(2)
	if a, b, c := strings.Index(l, "main"), strings.Index(l, "Result"), strings.Index(l, "feature"); a < 0 || b < a || c < b {
		t.Errorf("titles: %q", l)
	}
	d.press(",")
	found := false
	for _, l := range strings.Split(d.screen(), "\n") {
		found = found || strings.Count(l, `println("left")`) == 2 && strings.Contains(l, `println("right")`)
	}
	if !found {
		t.Errorf("the three texts are not on one row:\n%s", d.screen())
	}
	d.press("down", "y")
	if d.clip != "\tprintln(\"left\")" {
		t.Errorf("%q", d.clip)
	}
	d.press("right", "y")
	if d.clip != "\tprintln(\"right\")" {
		t.Errorf("%q", d.clip)
	}
	d.Resize(120, 30)
	d.settle()
	d.has("Take feature", `println("left")`)
	d.Resize(45, 12)
	d.settle()
	d.has("Conflict 1 of 2")
}

func TestLeaving(t *testing.T) {
	g := conflict(t)
	was := read(t, g, "a.go")
	d := start(t, g.Dir, 120, 40)
	d.press("R", ",", "q")
	d.has("s saves progress, d discards them, Esc stays")
	d.press("esc")
	d.has("Resolving a.go", "1 of 2 undecided")
	d.press("q", "d")
	d.hasNot("Resolving")
	if read(t, g, "a.go") != was {
		t.Error("discarding changed the file")
	}
	d.press("R")
	d.has("2 of 2 undecided")
	d.press(",", "w")
	d.has("Saved, not staged. 1 conflict is undecided")
	saved := read(t, g, "a.go")
	d.press("n", ".", "ctrl+g", "d")
	if read(t, g, "a.go") != saved || strings.Count(saved, "<<<<<<<") != 1 {
		t.Error("the saved progress is gone")
	}
	d.press("R")
	d.has("1 of 1 undecided")
	d.press("]")
	d.has("Resolving b.txt")
	d.press(",", "[", "s")
	d.has("Resolving a.go")
	if read(t, g, "b.txt") != "1\nleft\n3\n" {
		t.Errorf("%q", read(t, g, "b.txt"))
	}
	d.press("]")
	d.has("No conflict is left in this file")
}

func TestCrash(t *testing.T) {
	g := conflict(t)
	was := read(t, g, "a.go")
	d := start(t, g.Dir, 120, 40)
	d.press("R", ",", "n", ".")
	d = start(t, g.Dir, 120, 40) // inloop was killed, and starts again
	d.has("inloop has unsaved decisions for a.go")
	d.press("esc")
	d.press("R")
	d.has("Enter restores them")
	d.press("esc")
	d.hasNot("Resolving")
	d.press("R")
	d.Mouse(5, 5, "left") // a click must not lose them either
	d.settle()
	d.press("R", "enter")
	d.has("nothing is undecided", "not saved", "Conflict 2 of 2: feature")
	if read(t, g, "a.go") != was {
		t.Error("restoring changed the file")
	}
	g.Git("merge", "--abort")
	d = start(t, g.Dir, 120, 40)
	d.has("no longer fit it")
	d.press("s")
	d.has("Saved as")
	fs, _ := filepath.Glob(filepath.Join(support(t), "backups", "*", "*unsaved a.go"))
	if len(fs) != 1 {
		t.Fatal(fs)
	}
	if b, _ := os.ReadFile(fs[0]); string(b) != body("left", "3") {
		t.Errorf("%s", b)
	}
	start(t, g.Dir, 120, 40).hasNot("unsaved")
}

func (d *driver) edit(change func(string) string, err error) {
	d.t.Helper()
	d.press("o")
	if d.Edit == nil || !d.Edit.Wait {
		d.t.Fatalf("no editor: %s", d.screen())
	}
	e := d.Edit
	d.Edit = nil
	if change != nil {
		b, _ := os.ReadFile(e.Path)
		os.WriteFile(e.Path, []byte(change(string(b))), 0o600)
	}
	d.Edited("", err)
	d.settle()
}

func TestCorrecting(t *testing.T) {
	g := conflict(t)
	was := read(t, g, "a.go")
	d := start(t, g.Dir, 120, 40)
	d.press("R", ",", "down")
	d.edit(func(s string) string { return strings.Replace(s, `println("left")`, `println("corrected")`, 1) }, nil)
	d.has("The correction is in the result", `println("corrected")`, "edited by hand", "1 of 2 undecided")
	if read(t, g, "a.go") != was {
		t.Error("the editor changed the working file")
	}
	d.press("n")
	d.press("p", "home", "down", "down", "down", ".")
	d.has("replaces text that you edited by hand")
	d.press("esc")
	d.has("corrected")
	d.press("u")
	d.hasNot("corrected")
	d.press("U", "n")
	d.edit(func(s string) string {
		i, j := strings.Index(s, "<<<<<<<"), strings.Index(s, ">>>>>>> feature\n")
		return s[:i] + "\treturn 4\n" + s[j+len(">>>>>>> feature\n"):]
	}, nil)
	d.has("Conflict 2 is no longer in the text. i confirms", "to be confirmed")
	d.press("W")
	d.has("Not yet")
	d.press("i")
	d.has("nothing is undecided")
	d.press("u", "u")
	d.edit(func(s string) string { return strings.Replace(s, "=======\n", "", 1) }, nil)
	d.has("This marker belongs to no complete conflict")
	d.press("u")
	d.edit(nil, errors.New("exit status 1"))
	d.has("The editor failed, so the result is unchanged")
	d.edit(func(string) string { return "\xff\xfe" }, nil)
	d.has("not UTF-8")

	d.edit(nil, nil) // an editor whose command returns at once
	d.has("The editor returned at once")
	fs, _ := filepath.Glob(filepath.Join(support(t), "edits", "*", "*", "a.go"))
	if len(fs) != 1 {
		t.Fatal(fs)
	}
	b, _ := os.ReadFile(fs[0])
	os.WriteFile(fs[0], []byte("// later\n"+string(b)), 0o600)
	d.press("o")
	d.has("The correction is in the result", "// later")
}

func TestOutside(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 120, 40)
	d.press("R", "r")
	d.has("Nothing changed outside inloop")
	d.press(",", "n", ",")
	g.Write("a.go", "another program\n")
	d.press("r")
	d.has("another program changed the file. Your decisions are kept", "nothing is undecided")
	d.press("W")
	d.has("Nothing was written", "another program changed the file")
	d.press("s")
	d.has("Your result is in")
	d.press("w", "R")
	d.has("Read again", "another program")
	if read(t, g, "a.go") != "another program\n" {
		t.Error("the other program's text is gone")
	}
	d.press("A")
	d.has("Start this file again")
	d.press("enter")
	d.has("2 of 2 undecided", "Started again")
	d.press("u")
	d.has("another program")
	g.Git("merge", "--abort")
	d.press("w")
	d.has("Nothing was written", "the conflict has ended")
}

// A file that is resolved as a whole has no result to save, but it can be read
// again.
func TestOutsideWhole(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 120, 40)
	d.sel[tabChanges] = 3 // gone.txt in the sidebar
	d.press("1", "R")
	d.has("Resolving gone.txt", "Delete the file (feature)")
	g.Write("gone.txt", "another program\n")
	d.press(".", "W")
	d.has("Changed outside inloop: another program changed the file. R reads the file again, Esc stays")
	d.press("esc")
	d.has("Resolving gone.txt", "\u2713 . Delete the file")
	if read(t, g, "gone.txt") != "another program\n" {
		t.Error("the other program's text is gone")
	}
	d.press("W", "R")
	d.has("Resolving gone.txt", "Read again")
	d.hasNot("\u2713")
	d.press(",", "W")
	d.has("gone.txt is resolved")
	if read(t, g, "gone.txt") != "another program\n" {
		t.Error("the kept file is not the one that was read again")
	}
}

func TestOutsideWholeEnded(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 120, 40)
	d.sel[tabChanges] = 3 // gone.txt in the sidebar
	d.press("1", "R", ".")
	g.Git("merge", "--abort")
	d.press("W")
	d.has("the conflict has ended. R reads the file again")
	d.press("R")
	d.has("git records no conflict for this file")
	d.hasNot("Resolving")
}

func TestStageFails(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 120, 40)
	lock := filepath.Join(g.Dir, ".git", "index.lock")
	d.press("R", ",", "n", ",")
	os.WriteFile(lock, nil, 0o600)
	d.press("W")
	d.has("written, but not staged", "Resolving a.go")
	os.Remove(lock)
	d.press("W")
	d.has("a.go is resolved")
}

func TestResolveKeysElsewhere(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 160, 40)
	d.goTo("▾ z.txt")
	d.press("R")
	d.has("This file has no conflict")
	d.press("1", "home")
	d.sel[tabChanges] = 2 // b.txt in the sidebar
	d.press("R")
	d.has("Resolving b.txt")
	d.press("/")
	d.has("This key works in the diff view")
	d.press("?")
	d.has("take the left, the right side alone", "for 14 days")
	d.press("q")
	d.has("Resolving b.txt")
	d.press("q")
	d.hasNot("Resolving")
}

func TestMergeMouse(t *testing.T) {
	g := conflict(t)
	d := start(t, g.Dir, 120, 40)
	click := func(s string) {
		t.Helper()
		for y, l := range strings.Split(d.screen(), "\n") {
			if i := strings.Index(l, s); i >= 0 {
				d.Mouse(len([]rune(l[:i]))+1, y, "left")
				d.Mouse(0, y, "release")
				d.settle()
				return
			}
		}
		t.Fatalf("%q is not there:\n%s", s, d.screen())
	}
	click("Resolve  Open")
	d.has("Resolving a.go")
	click(". Take feature")
	d.has("Conflict 1 of 2: feature")
	d.Mouse(5, 30, "down")
	click("// three")
	d.press("y")
	if d.clip != "// three" {
		t.Errorf("%q", d.clip)
	}
	d.press("n", ",")
	click("W Mark resolved")
	d.has("Resolving b.txt")
}

func TestLongSides(t *testing.T) {
	g := testrepo.New(t)
	many := func(s string) string {
		var b strings.Builder
		for i := range 60 {
			fmt.Fprintf(&b, "%s %d\n", s, i)
		}
		return b.String()
	}
	g.Conflict("f", "x\n", many("left"), many("right"))
	d := start(t, g.Dir, 100, 30)
	d.press("R")
	d.has("rows 1 to", "of 60", "left 0", "right 0")
	d.press("}")
	d.hasNot("left 0 ")
	for range 30 {
		d.press("}")
	}
	d.has("left 59", "right 59", "to 60 of 60")
	d.press("{")
	d.hasNot("left 59")
}

// Whatever the user does, the file in the repository only changes on w and W,
// and the screen can always be drawn.
func TestMergeAnything(t *testing.T) {
	for seed := range int64(4) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(seed))
			g := testrepo.New(t)
			mk := func(who string) string {
				var b strings.Builder
				for i := range 12 {
					fmt.Fprintf(&b, "plain %d\nstays\n", i)
					if i%2 == 0 {
						b.WriteString(strings.Repeat(who+" \u65e5\u672c \U0001f44d ", r.Intn(12)) + "\n")
					}
					b.WriteString("stays too\n")
				}
				return b.String()
			}
			g.Conflict("f.md", mk("base"), mk("ours"), mk("theirs"))
			d := start(t, g.Dir, 120, 30)
			d.press("R")
			keys := strings.Fields(", . < > 0 x i n p u U down down up ctrl+v pgup home end left right } { m y Y ? t T r w esc ctrl+g A enter o / b")
			file := read(t, g, "f.md")
			for i := range 150 {
				if d.mg == nil {
					d.press("R", "enter")
					if d.mg == nil {
						return // every conflict is saved
					}
				}
				k := keys[r.Intn(len(keys))]
				asked := d.ask != nil
				d.press(k)
				if d.Edit != nil {
					e := d.Edit
					d.Edit = nil
					b, _ := os.ReadFile(e.Path)
					ls := strings.SplitAfter(string(b), "\n")
					n := r.Intn(len(ls))
					os.WriteFile(e.Path, []byte(strings.Join(ls[:n], "")+"edit\n"+strings.Join(ls[min(len(ls), n+r.Intn(3)):], "")), 0o600)
					d.Edited("", nil)
				}
				switch r.Intn(20) {
				case 0:
					d.Resize([]int{40, 90, 120, 180, 230}[r.Intn(5)], []int{10, 24, 50}[r.Intn(3)])
				case 1:
					d.Mouse(r.Intn(d.W), 1+r.Intn(d.H-1), []string{"left", "drag", "release", "up", "down"}[r.Intn(5)])
				}
				d.settle()
				d.Frame()
				if now := read(t, g, "f.md"); now != file {
					if k != "w" && !asked && d.mg != nil && d.mg.f.Session.Unsaved() {
						t.Fatalf("step %d: %s changed the file", i, k)
					}
					file = now
				}
				if m := d.mg; m != nil && m.f.Session != nil && (m.cur < m.top || m.cur >= m.top+d.mergeBody()) {
					t.Fatalf("step %d, %s: row %d is not on the screen from %d", i, k, m.cur, m.top)
				}
			}
			if u := g.Git("ls-files", "-u"); u == "" {
				t.Error("the file was staged without W")
			}
		})
	}
}

func TestLargeConflict(t *testing.T) {
	g := testrepo.New(t)
	lines := 90000
	if race {
		lines = 3000 // the detector makes everything slow, so only "make test" measures
	}
	mk := func(who string) string {
		var b strings.Builder
		for i := range lines {
			fmt.Fprintf(&b, "\tline %d of a large file, which is long enough\n", i)
			if i%(lines/100) == 0 {
				b.WriteString("\t" + who + "\n")
			}
		}
		return b.String()
	}
	g.Conflict("big.go", mk("base"), mk("ours"), mk("theirs"))
	d := start(t, g.Dir, 200, 50)
	d.goTo("big.go")
	d.press("R")
	d.has("of 100 undecided")
	var worst time.Duration
	for range 30 {
		for _, k := range []string{",", "n", "down", "u", "U"} {
			began := time.Now()
			d.Key(k)
			d.Frame()
			worst = max(worst, time.Since(began))
		}
	}
	t.Logf("%d lines, slowest key %v", lines, worst)
	if !race && worst > 400*time.Millisecond {
		t.Error("too slow")
	}
	if d.mg.f.Session.Parts()[1].State != merge.Taken {
		t.Error("not decided")
	}
}
