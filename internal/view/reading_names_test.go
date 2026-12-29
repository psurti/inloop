package view

import (
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/testrepo"
)

// project is a folder with code and without a repository.
func project(t testing.TB) string {
	testrepo.Gopls(t)
	dir := shelfOf(t, "go.mod", "README.md")
	put(t, dir+"/lib.go", lib)
	put(t, dir+"/main.go", mainGo("func Start() { Load() }", "func Hang() {}\n"))
	put(t, dir+"/use/far.go", "package use\n\nfunc Far() {\n\tLoad()\n}\n\nfunc Top() { Far() }\n")
	return dir
}

func TestFollowNamesInAPath(t *testing.T) {
	for _, w := range []int{80, 170} {
		dir := project(t)
		d := readAt(t, dir+"/use/far.go", w, 30) // the project is above the file's folder
		d.put("    Load()", "Load").press("d").has("Start gopls? Enter: yes, Esc: no. It may run code from ")
		d.press("esc")
		if d.doc.site != nil || len(d.back) > 0 {
			t.Fatal("Esc does not stop it")
		}
		d.press("d", "enter").has("lib.go", "func Load", "File")
		d.hasNot("Unchanged", "Diff")
		d.reads("Load() int {")
		d.press("d").has("This is the definition of Load") // and no second question
		if d.press("Y"); d.clip != dir+"/lib.go" {
			t.Error("copied ", d.clip)
		}
		d.put("return deep", "deep").press("d").reads("deep() int {")
		d.press("backspace").reads("deep()")
		d.press("backspace").reads("Load()")
		if d.doc.files[0].abs != dir+"/use/far.go" {
			t.Error("not back in the first file")
		}
		d.press("backspace").has("nothing to go back to")
		d.code("/").reads("deep()")

		d.put("func Load", "Load").press("u").has("2 references to Load", "main.go", "far.go use/")
		first := d.rest()
		d.press("n")
		if d.rest() == first && d.here() == "" {
			t.Error("n does not move")
		}
		d.press("p", "n", "r").has("2 references to Load") // a list is not read again
		if d.press("Y"); !strings.HasPrefix(d.clip, dir+"/") {
			t.Error("copied ", d.clip)
		}
		d.press("enter").reads("Load()")
		if d.doc.list {
			t.Error("Enter opens nothing")
		}
		d.press("backspace").has("2 references to Load")
		d.press("backspace").reads("Load() int {")
		d.press(",").has("2 callers of Load", "func Far")
		if d.press("b"); d.shelf.dir != dir+"/use" {
			t.Error("the list is of ", d.shelf.dir)
		}
	}
}

// The repository around the current folder needs no question, and others do.
func TestNoQuestionInYourRepository(t *testing.T) {
	mine, other := project(t), project(t)
	for _, dir := range []string{mine, other} {
		put(t, dir+"/.git/HEAD", "ref: refs/heads/main\n")
	}
	t.Chdir(mine + "/use")
	d := readAt(t, mine+"/main.go", 170, 30)
	d.put("func Start", "Load").press("d").reads("Load() int {")
	d = readAt(t, other+"/main.go", 170, 30)
	d.put("func Start", "Load").press("d").has("Start gopls?")
}

// Another file from the sidebar does not cut the way back.
func TestBackAfterTheSidebar(t *testing.T) {
	dir := project(t)
	d := readAt(t, dir+"/main.go", 170, 30)
	d.put("func Start", "Load").press("d", "enter").reads("Load() int {")
	d.openPath(dir + "/README.md")
	d.settle()
	d.has("text of README.md")
	d.press("backspace").reads("Load() int {")
	d.press("backspace").reads("Load() }")
}

// An answer that comes during a search waits for its end.
func TestAnswerDuringASearch(t *testing.T) {
	d := readAt(t, project(t)+"/main.go", 170, 30)
	d.put("func Start", "Load").press("d")
	d.Key("enter")
	d.Key("/")
	d.settle()
	if d.doc.site != nil {
		t.Fatal("the answer interrupts the search")
	}
	d.press("esc").reads("Load() int {")
}

// After r, the way back leads to the file as it is now, and names are looked
// for in the new text.
func TestNamesAfterRefresh(t *testing.T) {
	dir := project(t)
	d := readAt(t, dir+"/main.go", 170, 30)
	d.put("func Start", "Load").press("d", "enter").reads("Load() int {")
	put(t, dir+"/lib.go", "package app\n\n// new\n"+lib[13:])
	d.press("r").has("// new")
	d.reads("Load() int {")
	d.put("return deep", "deep").press("d").reads("deep() int {")
	d.press("backspace").has("// new")
	d.reads("deep()")
	d.press("backspace").reads("Load() }")
}

func TestNamesRefusedInAPath(t *testing.T) {
	dir := project(t)
	d := readAt(t, dir+"/README.md", 120, 24)
	d.press("d").has("Move the cursor to a name in the code first")
	d.press("v").put("text of", "text").press("d").has("inloop has no code navigation for .md files")
	t.Setenv("HOME", dir)
	put(t, dir+"/lib.go", lib)
	d = readAt(t, dir+"/lib.go", 120, 24)
	d.put("return deep", "deep").press("d").has("This file is in no project")
	if d.ask != nil {
		t.Error("inloop asks all the same")
	}
}

// An answer that comes while another file is being read is what stays.
func TestNameBeatsAFileOnItsWay(t *testing.T) {
	dir := project(t)
	for range 10 {
		d := readAt(t, dir+"/main.go", 170, 30)
		d.put("func Start", "Load").press("d", "enter").press("backspace").reads("Load() }")
		d.openPath(dir + "/README.md")
		d.code("/")
		d.settle()
		d.reads("Load() int {")
	}
}
