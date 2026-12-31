package view

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/testrepo"
)

// put moves the cursor to a text on the line that holds another.
func (d *driver) put(line, at string) *driver {
	d.t.Helper()
	d.goTo(line)
	d.press("ctrl+a")
	for i := 0; !strings.HasPrefix(d.rest(), at); i++ {
		if i == 200 {
			d.t.Fatalf("%q is not after %q:\n%s", at, line, d.screen())
		}
		d.press("right")
	}
	return d
}

func (d *driver) code(k string) *driver { return d.press("ctrl+c", k) }

const lib = "package app\n\nfunc Load() int {\n\treturn deep()\n}\n"

func mainGo(first, last string) string {
	return "package app\n\n" + first + "\n" + strings.Repeat("// nothing here\n", 40) +
		"\nfunc deep() int {\n\treturn 1\n}\n" + strings.Repeat("// nor here\n", 20) + last
}

// coded makes a pull request, 1, whose unchanged files call its changed ones.
func coded(t testing.TB) (*testrepo.Hub, map[string]any) {
	testrepo.Gopls(t)
	h := testrepo.NewHub(t)
	h.Write("lib.go", lib)
	h.Write("main.go", mainGo("func Old() { Load() }", ""))
	h.Write("use/far.go", "package use\n\nfunc Far() {\n\tLoad()\n}\n\nfunc Top() { Far() }\n")
	h.Commit("one")
	h.Clone()
	one := h.Pull(1, "The first", h.Topic("first", map[string]string{"main.go": mainGo("func Start() { Load() }", "func Hang() {}\nfunc Crash() {}\n")}))
	h.List(one)
	// The user's own files are another version.
	h.Mine.Write("lib.go", "package app\n\n// mine\n"+lib[13:])
	return h, one
}

func TestFollowNames(t *testing.T) {
	for _, w := range []int{80, 170} {
		h, _ := coded(t)
		before := h.Mine.Git("status", "--porcelain") + h.Mine.Git("branch", "-a")
		d := review(t, h.Mine.Dir, w, 30)
		d.press("enter")
		if s := h.Mine.Git("worktree", "list"); strings.Count(s, "\n") != 0 {
			t.Error("a worktree exists before it is needed", s)
		}

		// To an unchanged file, as the pull request has it.
		d.put("func Start", "Load").code("d")
		d.has("lib.go", "Unchanged file", "func Load")
		d.hasNot("mine", "+")
		d.reads("Load() int {")
		if s := h.Mine.Git("worktree", "list"); strings.Count(s, "\n") != 1 {
			t.Error("no worktree", s)
		}

		// From there to lines of the pull request that are hidden.
		d.put("return deep", "deep").code("d")
		d.reads("deep() int {")
		d.has("unchanged lines", "main.go")
		if d.doc != d.cmpDoc {
			t.Error("a changed file is not shown in the diff")
		}
		d.code("d").has("This is the definition of deep")

		d.code(",").reads("deep()")
		d.code(",").reads("Load() }")
		if d.doc != d.cmpDoc {
			t.Error("not back in the pull request")
		}
		d.code(",").has("nothing to go back to")
		d.code("/").reads("deep()")
		d.code("/").reads("deep() int {")
		d.code("/").has("nothing to go forward to")
		d.code(",")

		// Where it is used, and from there on.
		d.put("func Load", "Load").code("r")
		d.has("2 references to Load", "main.go", "far.go use/", "func Start")
		d.hasNot("+")
		d.reads("Load() }")
		d.press("n").reads("Load()")
		d.press("enter").has("Unchanged file", "far.go use/")
		d.reads("Load()")
		d.code(",").has("2 references to Load")
		d.reads("Load()")

		d.put("func Start", "Load").code("<")
		d.has("2 callers of Load", "func Start", "func Far")
		d.reads("Start() { Load() }")
		d.press("n").reads("Far() {")
		d.code("<").has("1 caller of Far", "func Top") // calls of calls
		d.reads("Top() { Far() }")
		d.code(">").has("1 callee of Top")
		d.reads("Far() {")
		d.code("<").code("<").has("There are no callers of Top")

		d.press("3")
		if d.doc != d.cmpDoc {
			t.Error("3 does not lead back")
		}
		d.code(",").has("1 caller of Far")

		if after := h.Mine.Git("status", "--porcelain") + h.Mine.Git("branch", "-a"); after != before {
			t.Error("the repository has changed:", after)
		}
		if s := d.Close(); len(s) != 0 {
			t.Error(s)
		}
		if s := h.Mine.Git("worktree", "list"); strings.Count(s, "\n") != 0 {
			t.Error("the worktree is still there", s)
		}
		if es, _ := os.ReadDir(d.hooks.Trees); len(es) != 0 {
			t.Error("a folder is still there")
		}
	}
}

func TestFollowNamesRefuses(t *testing.T) {
	h, _ := coded(t)
	d := review(t, h.Mine.Dir, 170, 30)
	d.code("d").has("Press Tab for the code first")
	d.press("enter").code("d").has("Move the cursor to a name in the code first")
	d.put("func Start", "Start").press("x").code("d").has("The new text does not have Old on this line")
	d.put("func Start", "Load").press("x", "ctrl+a")
	for !strings.HasPrefix(d.rest(), "Load") {
		d.press("right")
	}
	d.code("d").has("Unchanged file") // the new line has it too
	d.code(",").put("func Start", "{ Load").code("d").has("Move the cursor to a name first")
	d.code("z").has("Ctrl+C z has no meaning")
	d.Key("ctrl+c")
	d.has("d definition", "back")
	d.press("ctrl+g").hasNot("d definition")

	d.put("func Start", "Start").code("i").has("gopls cannot find implementations")
	d.put("func Crash", "Crash").code("d").has("gopls has stopped: panic: out of ideas")
	d.put("func Start", "Load").code("d").has("Unchanged file") // it starts again
	d.code(",").put("func Hang", "Hang")
	d.Key("ctrl+c")
	d.Key("d")
	d.has("Asking gopls about Hang")
	d.press("ctrl+g").has("Stopped")
	d.Key("ctrl+c")
	d.Key("d")
	d.press("1", "enter").has("mine") // opening something else ends it too

	t.Setenv("PATH", "/usr/bin:/bin")
	d.refresh() // ends the running server
	d.settle()
	if _, err := exec.LookPath("gopls"); err == nil {
		t.Skip("gopls is in a system folder")
	}
	d.put("func Load", "Load").code("d").has("Go needs gopls, which was not found")
}

func TestForkNeedsConsent(t *testing.T) {
	h, one := coded(t)
	one["isCrossRepository"] = true
	h.List(one)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("enter").put("func Start", "Load").code("d")
	d.has("comes from a fork. gopls may run code from it")
	d.press("esc").has("func Start")
	if len(h.Mine.Git("worktree", "list", "--porcelain", "-z")) == 0 || strings.Contains(h.Mine.Git("worktree", "list"), "trees") {
		t.Error("it was checked out")
	}
	d.code("d").press("enter").has("Unchanged file")
	d.put("return deep", "deep").code("d").reads("deep() int {") // asked only once
}

func TestOpenPullInEditor(t *testing.T) {
	h, _ := coded(t)
	d := review(t, h.Mine.Dir, 170, 30)
	d.press("enter").put("func Start", "Load").press("o")
	e := d.Edit
	if e == nil || e.Line != 3 || e.Before != "func Start() { " {
		t.Fatalf("%+v", e)
	}
	b, err := os.ReadFile(e.Path)
	if err != nil || !strings.Contains(string(b), "func Start") || strings.HasPrefix(e.Path, h.Mine.Dir) {
		t.Fatal(e.Path, err)
	}
	d.Edit = nil
	os.WriteFile(e.Path, []byte("my work"), 0o644)
	d.Edited("", nil)
	d.settle()
	notes := d.Close()
	if len(notes) != 1 || !strings.Contains(notes[0], "so it was kept") {
		t.Error(notes)
	}
	if b, _ := os.ReadFile(e.Path); string(b) != "my work" {
		t.Error("work was lost")
	}
}

func TestFollowNamesInWorkingFiles(t *testing.T) {
	testrepo.Gopls(t)
	g := testrepo.New(t)
	g.Write("lib.go", lib)
	g.Write("main.go", mainGo("func Start() { Load() }", ""))
	g.Commit("one")
	g.Write("main.go", mainGo("func Begin() { Load() }", ""))
	d := start(t, g.Dir, 120, 30)
	d.put("func Begin", "Load").code("d").has("lib.go", "Unchanged file")
	d.reads("Load() int {")
	d.press("o")
	if d.Edit == nil || d.Edit.Path != filepath.Join(g.Dir, "lib.go") || d.Edit.Line != 3 {
		t.Fatalf("%+v", d.Edit)
	}
	g.Write("lib.go", "package app\n\n// new\n"+lib[13:]) // the editor's work
	d.Edit = nil
	d.Edited("", nil)
	d.settle()
	d.has("// new")
	d.reads("Load() int {")
	d.code(",").reads("Load() }") // the list was read again meanwhile, and has another file now
	if d.doc != d.changes {
		t.Error("not the present changes")
	}

	g.Write("main.go", "package app\n")
	d.code("d").has("not in the file any more")
	if s := g.Git("worktree", "list"); strings.Contains(s, "\n") {
		t.Error("the user's own files need no worktree")
	}

	// A commit, whose text is dropped when something else opens.
	g.Commit("two")
	d.press("r", "2", "down", "enter").has("commit ")
	d.goTo("func Load")
	d.press("ctrl+a", "right", "right", "right", "right", "right").code("r").has("1 reference to Load")
	d.press("1", "enter")
	d.code(",").code(",")
	d.reads("Load() int {")
	if d.doc.commit == nil {
		t.Error("not back in the commit")
	}
}

func TestSweep(t *testing.T) {
	h, _ := coded(t)
	r, err := git.Open(context.Background(), h.Mine.Dir)
	if err != nil {
		t.Fatal(err)
	}
	id := h.Mine.Git("rev-parse", "HEAD")
	c := exec.Command("true")
	c.Run()
	gone := c.Process.Pid // no longer a process
	trees, _ := filepath.EvalSymlinks(t.TempDir())
	var dirs []string
	for i, pid := range []int{gone, gone, os.Getpid()} {
		d := filepath.Join(trees, strings.Join([]string{strconv.Itoa(pid), id[:10], strconv.Itoa(i)}, "-"), "app")
		h.Mine.Git("worktree", "add", "-q", "--detach", d, id)
		dirs = append(dirs, d)
	}
	os.WriteFile(filepath.Join(dirs[1], "new.txt"), nil, 0o644)
	r.SweepTrees(trees)
	for i, want := range []bool{false, true, true} {
		if _, err := os.Stat(dirs[i]); (err == nil) != want {
			t.Errorf("worktree %d: %v", i, err)
		}
	}
}

func TestShortKeys(t *testing.T) {
	for _, w := range []int{80, 170} {
		h, _ := coded(t)
		d := review(t, h.Mine.Dir, w, 30)
		d.press("enter")
		d.press("w").reads("app") // from the description to the first name in the code
		d.press("w").reads("Start() { Load() }")
		d.press("w").reads("Load() }")
		d.press("w").reads("Hang() {}") // past comments, hidden lines and keywords
		d.press("w", "w").has("This is the last name")
		d.press("W", "W").reads("Load() }")

		d.press("d").reads("Load() int {")
		d.press("W", "W").has("This is the first name")
		d.goTo("return deep")
		d.press("ctrl+a", "w").reads("deep()")
		d.press("d").reads("deep() int {")
		d.press("backspace").reads("deep()")
		d.press("backspace").reads("Load() }")
		d.press("backspace").has("nothing to go back to")

		d.press("u").has("2 references to Load")
		d.press("backspace")
		d.press(",").has("2 callers of Load")
		d.press("n", ",").has("1 caller of Far")
		d.press(".").has("1 callee of Top")
		d.press("backspace", "backspace").has("2 callers of Load")
		d.press("backspace").reads("Load() }")
		d.press("i").has("gopls cannot find implementations")

		d.press("enter").hasNot("func Start") // Enter folds the file, also from its code
		d.press("enter").has("func Start")
	}
}

// A name in a file that is staged and edited again leads to the latest edits.
func TestFollowNamesPrefersUnstaged(t *testing.T) {
	testrepo.Gopls(t)
	g := testrepo.New(t)
	g.Write("lib.go", lib)
	g.Write("main.go", mainGo("func Start() { Load() }", ""))
	g.Commit("one")
	g.Write("lib.go", lib+"\n// staged\n")
	g.Git("add", "lib.go")
	g.Write("lib.go", lib+"\n// staged\n// edited\n")
	g.Write("main.go", mainGo("func Begin() { Load() }", ""))
	d := start(t, g.Dir, 120, 30)
	d.put("func Begin", "Load").code("d").reads("Load() int {")
	if f, _, _ := d.row(d.cur); d.doc != d.changes || f.Path != "lib.go" || f.Group != doc.Unstaged {
		t.Errorf("it leads to %s, %s", f.Path, f.Group)
	}
}
