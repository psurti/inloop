package git

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

const address = "https://github.com/acme/app"

func hidden(t *testing.T, below string) *Repo {
	t.Helper()
	r, err := NewCopy(context.Background(), below, address, "/a path/it's gh")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func there(p string) bool { _, err := os.Lstat(p); return err == nil }

func names(t *testing.T, dir string) string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var ns []string
	for _, e := range es {
		ns = append(ns, e.Name())
	}
	return strings.Join(ns, " ")
}

// orphan makes a copy look as if its process had ended.
func orphan(t *testing.T, r *Repo) *Repo {
	t.Helper()
	c := exec.Command("true")
	c.Run()
	dead := func(p string) string { // the names of worktrees begin with the process too
		name := strings.Replace(filepath.Base(p), strconv.Itoa(os.Getpid())+"-", strconv.Itoa(c.Process.Pid)+"-", 1)
		next := filepath.Join(filepath.Dir(p), name)
		if next == p { // the user made it
			return p
		}
		if err := os.Rename(p, next); err != nil {
			t.Fatal(err)
		}
		return next
	}
	c2 := *r
	c2.folder = dead(r.folder)
	c2.Top = filepath.Join(c2.folder, "copy", filepath.Base(r.Top))
	c2.Dir = filepath.Join(c2.Top, ".git")
	es, _ := os.ReadDir(c2.Trees())
	for _, e := range es {
		if p := dead(filepath.Join(c2.Trees(), e.Name())); e.IsDir() {
			if _, err := c2.git("worktree", "repair", filepath.Join(p, filepath.Base(r.Top))); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &c2
}

func TestCopy(t *testing.T) {
	h, base, head := hub(t)
	hooks, template := t.TempDir(), t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	hook := "#!/bin/sh\necho x >> '" + ran + "'\n"
	os.MkdirAll(filepath.Join(template, "hooks"), 0o755)
	for _, p := range []string{filepath.Join(hooks, "reference-transaction"), filepath.Join(hooks, "post-checkout"), filepath.Join(template, "hooks", "reference-transaction")} {
		if err := os.WriteFile(p, []byte(hook), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h.Anywhere([2]string{"core.hooksPath", hooks}, [2]string{"init.templateDir", template})
	// Whatever the shell says, git must work in the copy and nowhere else.
	other := testrepo.New(t)
	h.Anywhere([2]string{"core.hooksPath", hooks}, [2]string{"init.templateDir", template})
	other.Write("a", "1\n")
	other.Commit("one")
	os.Remove(ran)
	before := other.Git("for-each-ref") + other.Git("config", "--local", "--list") + other.Git("worktree", "list") + other.Git("count-objects", "-v")
	stray := filepath.Join(t.TempDir(), "stray")
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	t.Setenv("GIT_WORK_TREE", other.Dir)
	t.Setenv("GIT_CONFIG", stray)
	t.Setenv("GIT_DEFAULT_HASH", "sha256")

	below := filepath.Join(t.TempDir(), "projects")
	r := hidden(t, below)
	for _, p := range []string{below, r.folder} {
		if i, err := os.Stat(p); err != nil || i.Mode().Perm() != 0o700 {
			t.Error(p, i.Mode(), err)
		}
	}
	if err := r.Fetch(context.Background(), "origin", base, head); err != nil || !r.Has(base, head) {
		t.Fatal(err)
	}
	c, err := r.Resolve(Question{Dir: r.Top, Revisions: []string{base, head}})
	if err == nil {
		err = r.Compare(c)
	}
	if err != nil || len(c.Files) == 0 {
		t.Fatal(c, err)
	}
	tree, err := r.AddTree(context.Background(), r.Trees(), head)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tree.Dir, r.folder) {
		t.Error("the worktree is in", tree.Dir)
	}
	out, _ := r.git("config", "--local", "--list")
	for _, want := range []string{"credential.https://github.com.helper=\n", `credential.https://github.com.helper=!'/a path/it'\''s gh' auth git-credential`, "remote.origin.url=" + address, "core.logallrefupdates=true", "http.lowspeedlimit=1\n", "http.lowspeedtime=30\n"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%q is missing in\n%s", want, out)
		}
	}
	if stays, err := tree.Drop(); stays || err != nil {
		t.Error(stays, err)
	}
	if s := names(t, r.Trees()); s != "" {
		t.Error("left:", s)
	}
	if left, err := r.RemoveCopy(); left != "" || err != nil {
		t.Error(left, err)
	}
	if s := names(t, below); s != "" {
		t.Error("left:", s)
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_CONFIG", "GIT_DEFAULT_HASH"} {
		os.Unsetenv(v)
	}
	if after := other.Git("for-each-ref") + other.Git("config", "--local", "--list") + other.Git("worktree", "list") + other.Git("count-objects", "-v"); after != before {
		t.Errorf("another repository has changed:\n%s\n%s", before, after)
	}
	if there(stray) {
		t.Error("the settings went to another file")
	}
	if there(ran) {
		t.Error("a hook of the user ran")
	}
}

// Many users let git turn https into ssh.
func TestCopyKeepsAddress(t *testing.T) {
	g := testrepo.New(t)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "global"))
	g.Git("config", "--global", "url.git@github.com:.insteadOf", "https://github.com/")
	r := hidden(t, t.TempDir())
	if out, err := r.git("ls-remote", "--get-url", "origin"); err != nil || strings.TrimSpace(string(out)) != address {
		t.Errorf("%s %v", out, err)
	}
	if n, err := r.RemoteFor("github.com/Acme/App", nil); n != "origin" || err != nil {
		t.Error(n, err)
	}
}

func TestCopyNamedLikeItsFolders(t *testing.T) {
	testrepo.New(t)
	for _, n := range []string{"worktrees", "copy", "ready", ".status"} {
		below := t.TempDir()
		r, err := NewCopy(context.Background(), below, "https://github.com/acme/"+n, "gh")
		if err != nil {
			t.Fatal(n, err)
		}
		if left, err := r.RemoveCopy(); left != "" || err != nil || names(t, below) != "" {
			t.Error(n, left, err)
		}
	}
}

// Without a reference, git would fetch the large file twice.
func TestCopyFetchesOnlyNew(t *testing.T) {
	h, base, _ := hub(t)
	h.Anywhere()
	big := make([]byte, 2<<20)
	rand.New(rand.NewSource(1)).Read(big)
	h.Git("checkout", "-q", "main")
	h.Write("big", string(big))
	base = h.Commit("large")
	one, two := h.Topic("one", map[string]string{"x": "1\n"}), h.Topic("two", map[string]string{"x": "2\n"})
	r := hidden(t, t.TempDir())
	size := func() (n int64) {
		ps, _ := filepath.Glob(filepath.Join(r.Dir, "objects", "pack", "*.pack"))
		for _, p := range ps {
			i, _ := os.Stat(p)
			n += i.Size()
		}
		return n
	}
	if err := r.Fetch(context.Background(), "origin", base, one); err != nil {
		t.Fatal(err)
	}
	first := size()
	if err := r.Fetch(context.Background(), "origin", base, two); err != nil {
		t.Fatal(err)
	}
	if n := size() - first; first < 2<<20 || n > 10000 {
		t.Errorf("first %d bytes, then %d", first, n)
	}
}

func TestCopyAttributes(t *testing.T) {
	h, _, _ := hub(t)
	h.Anywhere()
	h.Git("checkout", "-q", "main")
	h.Write(".gitattributes", "*.lock -diff\n")
	h.Write("a.lock", "1\n")
	base := h.Commit("locked")
	head := h.Topic("lock", map[string]string{"a.lock": "2\n"})
	r := hidden(t, t.TempDir())
	if err := r.Fetch(context.Background(), "origin", base, head); err != nil {
		t.Fatal(err)
	}
	c, err := r.Resolve(Question{Dir: r.Top, Revisions: []string{base, head}})
	if err == nil {
		err = r.Compare(c)
	}
	if err != nil || len(c.Files) != 1 || !c.Files[0].Binary {
		t.Fatalf("%+v %v", c.Files[0], err)
	}
	if err := r.History(context.Background(), head); err != nil {
		t.Fatal(err)
	}
	if err := r.Ready(context.Background(), "", head); err != nil {
		t.Fatal(err)
	}
	x, err := r.Commit(head)
	if err != nil || len(x.Files) != 1 || !x.Files[0].Binary {
		t.Errorf("%+v %v", x, err)
	}
	if l := r.Load(c.Base, c.Commit, c.Files)[0]; l.Err != nil || l.Text != nil && len(l.Text.SideLines(1)) > 0 {
		t.Errorf("its text is shown: %+v", l)
	}
}

// worked gives a copy with a worktree, and what git says in it.
func worked(t *testing.T, below string, history ...bool) (*Repo, *Tree, func(...string)) {
	h, base, head := hub(t)
	h.Anywhere()
	r := hidden(t, below)
	if err := r.Fetch(context.Background(), "origin", base, head); err != nil {
		t.Fatal(err)
	}
	if len(history) > 0 && history[0] {
		if err := r.History(context.Background(), head); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := r.AddTree(context.Background(), r.Trees(), head)
	if err != nil {
		t.Fatal(err)
	}
	return r, tree, func(args ...string) {
		t.Helper()
		h.Git(append([]string{"-C", tree.Dir}, args...)...)
	}
}

// What the user made in a worktree is never deleted, also if it leaves no
// trace there.
func TestCopyKeepsWork(t *testing.T) {
	for name, x := range map[string]struct {
		do    func(dir string, git func(...string))
		stays bool
	}{
		"nothing": {func(string, func(...string)) {}, false},
		"fetch":   {func(_ string, git func(...string)) { git("fetch", "-q") }, false},
		"file":    {func(d string, _ func(...string)) { os.WriteFile(filepath.Join(d, "new"), nil, 0o644) }, true},
		"stash": {func(d string, git func(...string)) {
			os.WriteFile(filepath.Join(d, "new"), nil, 0o644)
			git("stash", "-q", "-u")
		}, true},
		"branch": {func(_ string, git func(...string)) {
			git("checkout", "-q", "-b", "mine")
			git("commit", "-q", "--allow-empty", "-m", "mine")
			git("checkout", "-q", "--detach", "HEAD~1")
		}, true},
		"commit left again": {func(_ string, git func(...string)) {
			git("commit", "-q", "--allow-empty", "-m", "mine")
			git("checkout", "-q", "--detach", "HEAD~1")
		}, true},
		"worktree elsewhere": {func(d string, git func(...string)) {
			git("worktree", "add", "-q", "--detach", filepath.Join(t.TempDir(), "w"))
		}, true},
	} {
		run := func(t *testing.T, history bool) {
			below := t.TempDir()
			r, tree, git := worked(t, below, history)
			x.do(tree.Dir, git)
			tree.Drop()
			if left, err := r.RemoveCopy(); (left != "") != x.stays || err != nil {
				t.Error("at the end:", left, err)
			}

			below = t.TempDir()
			r, tree, git = worked(t, below, history)
			x.do(tree.Dir, git)
			SweepCopies(context.Background(), below)
			if !there(r.folder) {
				t.Fatal("the copy of a running process is gone")
			}
			r = orphan(t, r)
			SweepCopies(context.Background(), below)
			SweepCopies(context.Background(), below) // the first one may have removed the worktree
			if there(r.folder) != x.stays {
				t.Errorf("after a crash: %v, not %v", !x.stays, x.stays)
			}
		}
		t.Run(name, func(t *testing.T) { run(t, false) })
		t.Run(name+" with history", func(t *testing.T) { run(t, true) })
	}
}

// If git cannot look into a copy, it may hold work.
func TestSweepNeedsGit(t *testing.T) {
	below := t.TempDir()
	r, tree, git := worked(t, below)
	os.WriteFile(filepath.Join(tree.Dir, "new"), nil, 0o644)
	git("stash", "-q", "-u")
	tree.Drop()
	r = orphan(t, r)
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	SweepCopies(stopped, below)
	if !there(r.folder) {
		t.Fatal("deleted by a sweep that was cancelled")
	}
	path := os.Getenv("PATH")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	SweepCopies(context.Background(), below)
	if !there(r.folder) {
		t.Fatal("deleted without git")
	}
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	SweepCopies(context.Background(), below)
	if !there(r.folder) {
		t.Fatal("deleted although git failed")
	}
	t.Setenv("PATH", path)
	if out, err := r.git("stash", "list"); err != nil || len(out) == 0 {
		t.Error("the stash is gone", err)
	}
}

func TestSweepCopies(t *testing.T) {
	below := t.TempDir()
	r, tree, _ := worked(t, below)
	plain := orphan(t, r)
	_ = tree

	// It differed from the start, as with some line endings.
	r, tree, _ = worked(t, below)
	os.WriteFile(filepath.Join(tree.Dir, "odd"), nil, 0o644)
	s, _ := tree.status()
	os.WriteFile(record(tree.Dir), []byte(s), 0o600)
	odd := orphan(t, r)

	// inloop was killed during the checkout.
	r, tree, _ = worked(t, below)
	os.WriteFile(filepath.Join(tree.Dir, "half"), nil, 0o644)
	os.Remove(record(tree.Dir))
	half := orphan(t, r)

	early := orphan(t, hidden(t, below))
	os.Remove(filepath.Join(early.folder, "ready"))
	os.RemoveAll(early.Dir)
	late := orphan(t, hidden(t, below))
	os.Rename(late.folder, filepath.Join(below, going+filepath.Base(late.folder)))

	// These are not inloop's to delete.
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "file"), nil, 0o644)
	number := copyName.FindStringSubmatch(filepath.Base(plain.folder))[2]
	dead := ours + number
	link := dead + "-77"
	os.Symlink(outside, filepath.Join(below, link))
	os.Mkdir(filepath.Join(below, "notes"), 0o755)
	os.Mkdir(filepath.Join(below, dead+"-x"), 0o755)
	os.WriteFile(filepath.Join(below, dead+"-78"), nil, 0o644)
	os.Mkdir(filepath.Join(below, number+"-79"), 0o755)

	SweepCopies(context.Background(), below)
	for _, r := range []*Repo{plain, odd, half, early, late} {
		if there(r.folder) || there(filepath.Join(below, going+filepath.Base(r.folder))) {
			t.Error("left:", r.folder)
		}
	}
	for _, n := range []string{link, "notes", dead + "-x", dead + "-78", number + "-79"} {
		if !there(filepath.Join(below, n)) {
			t.Error("deleted:", n)
		}
	}
	if !there(filepath.Join(outside, "file")) {
		t.Error("followed a link")
	}
	SweepCopies(context.Background(), filepath.Join(below, "never made"))
}

// Without a home folder, there is no folder for copies either. The current one
// belongs to the user.
func TestSweepNeedsFolder(t *testing.T) {
	c := exec.Command("true")
	c.Run()
	like := ours + strconv.Itoa(c.Process.Pid) + "-1"
	t.Chdir(t.TempDir())
	for _, n := range []string{like, going + like, "2024-12"} {
		os.Mkdir(n, 0o755)
	}
	SweepCopies(context.Background(), "")
	SweepCopies(context.Background(), ".")
	for _, n := range []string{like, going + like, "2024-12"} {
		if !there(n) {
			t.Error("deleted:", n)
		}
	}
	for _, below := range []string{"", "here"} {
		if _, err := NewCopy(context.Background(), below, address, "gh"); err == nil || there("here") {
			t.Errorf("a copy was made below %q", below)
		}
	}
}

func TestSweepIgnoresStrays(t *testing.T) {
	below := t.TempDir()
	r, _, _ := worked(t, below)
	r = orphan(t, r)
	other := testrepo.New(t)
	other.Write("a", "1\n")
	other.Commit("one")
	state := func() string {
		return other.Git("for-each-ref") + other.Git("worktree", "list") + other.Git("status", "--porcelain") + other.Git("count-objects", "-v")
	}
	before := state()
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	t.Setenv("GIT_WORK_TREE", other.Dir)
	SweepCopies(context.Background(), below)
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_WORK_TREE")
	if there(r.folder) {
		t.Error("the copy is still there")
	}
	if after := state(); after != before {
		t.Errorf("another repository has changed:\n%s\n%s", before, after)
	}
}

// breaks lets git remove only one file of a worktree and then fail. What comes
// after that is a command for the shell.
func breaks(t *testing.T, tree *Tree, after string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	out, err := tree.at().git("ls-files")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(tree.Dir, strings.Fields(string(out))[0])
	bin := t.TempDir()
	mark := filepath.Join(bin, "cut")
	script := "#!/bin/sh\n[ -e '" + mark + "' ] && exit 1\ncase \"$*\" in *'worktree remove'*) rm '" + file + "'; " + after + " exit 1;; esac\nexec '" + real + "' \"$@\"\n"
	script = strings.ReplaceAll(script, "MARK", "'"+mark+"'")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// A worktree that is only half removed does not look like work of the user.
func TestCopyHalfRemoved(t *testing.T) {
	below := t.TempDir()
	r, tree, _ := worked(t, below)
	r = orphan(t, r)
	es, _ := os.ReadDir(r.Trees())
	moved := *tree
	for _, e := range es {
		if e.IsDir() {
			moved.Dir = filepath.Join(r.Trees(), e.Name(), filepath.Base(r.Top))
		}
	}
	path := os.Getenv("PATH")
	breaks(t, &moved, "touch MARK;") // as if inloop had ended
	SweepCopies(context.Background(), below)
	if !there(moved.Dir) {
		t.Fatal("it was not cut off")
	}
	t.Setenv("PATH", path)
	SweepCopies(context.Background(), below)
	if s := names(t, below); s != "" {
		t.Error("left after a crash:", s)
	}

	_, tree, _ = worked(t, below)
	r = tree.repo
	breaks(t, tree, "")
	if kept, err := tree.Drop(); kept || err != nil {
		t.Error(kept, err)
	}
	if left, err := r.RemoveCopy(); left != "" || err != nil || names(t, below) != "" {
		t.Error("left at the end:", left, err)
	}
}

// The home folder can be written in another case than on the disk.
func TestCopyInOtherCase(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "Home"), 0o755)
	below := filepath.Join(dir, "home")
	if !there(below) {
		t.Skip("this disk tells upper and lower case apart")
	}
	r, tree, _ := worked(t, below)
	if kept, err := tree.Drop(); kept || err != nil {
		t.Error(kept, err)
	}
	if left, err := r.RemoveCopy(); left != "" || err != nil {
		t.Error(left, err)
	}
	r, _, _ = worked(t, below)
	r = orphan(t, r)
	SweepCopies(context.Background(), filepath.Join(dir, "HOME"))
	if there(r.folder) {
		t.Error("left after a crash")
	}
}

func TestCopyCannotBeRemoved(t *testing.T) {
	testrepo.New(t)
	below := t.TempDir()
	r := hidden(t, below)
	os.Chmod(below, 0o500)
	defer os.Chmod(below, 0o700)
	if left, err := r.RemoveCopy(); left != r.folder || err == nil {
		t.Error(left, err)
	}
	if !there(r.Dir) {
		t.Error("it is half gone")
	}
	os.Chmod(below, 0o700)

	// The folder has its new name by the time that something in it resists.
	hard := filepath.Join(r.Dir, "hard")
	os.Mkdir(hard, 0o700)
	os.WriteFile(filepath.Join(hard, "file"), nil, 0o600)
	os.Chmod(hard, 0o500)
	left, err := r.RemoveCopy()
	defer os.Chmod(filepath.Join(left, "copy", "app", ".git", "hard"), 0o700)
	if err == nil || !there(left) || filepath.Base(left) != going+filepath.Base(r.folder) {
		t.Error(left, err)
	}
}

func bg() context.Context { return context.Background() }

// must stops a test at the first error.
func must(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// count gives the number of commits that lead to one, and of the contents that
// are missing.
func count(t *testing.T, r *Repo, id string) (commits, lacks int) {
	t.Helper()
	out, err := r.git("rev-list", "--objects", "--missing=print", id)
	must(t, err)
	lacks = strings.Count("\n"+string(out), "\n?")
	out, err = r.git("rev-list", "--count", id)
	must(t, err)
	commits, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	return commits, lacks
}

// aged makes a server whose file f has many versions, and once had the name
// old. The second result is a pull request on top.
func aged(t *testing.T) (h *testrepo.Hub, base, head string) {
	h, _, _ = hub(t)
	h.Anywhere()
	h.Git("checkout", "-q", "main")
	text := func(n int) string {
		var s string
		for i := range 40 {
			if i <= n {
				s += "new "
			}
			s += "line " + strconv.Itoa(i) + "\n"
		}
		return s
	}
	for i := range 6 {
		h.Write("old", text(i))
		h.Commit("old " + strconv.Itoa(i))
	}
	h.Git("mv", "old", "f")
	h.Commit("rename")
	for i := range 6 {
		h.Write("f", text(6+i))
		h.Commit("f " + strconv.Itoa(i))
	}
	base = h.Git("rev-parse", "HEAD")
	return h, base, h.Topic("aged", map[string]string{"f": text(20)})
}

func blames(t *testing.T, r *Repo, commit, path string) string {
	t.Helper()
	b, err := r.git("cat-file", "blob", commit+":"+path)
	must(t, err)
	os, err := r.Blame(bg(), Subject{Commit: commit, Path: path, Text: doc.Added(string(b)), Side: 1, Stored: true})
	must(t, err)
	var s []string
	for _, o := range os {
		s = append(s, o.From.ID+" "+o.Path+" "+strconv.Itoa(o.Line)+" "+strconv.FormatBool(o.From.Cut))
	}
	return strings.Join(s, "\n")
}

// A pull request comes without its history, and blame gets that later.
func TestCopyIsLight(t *testing.T) {
	h, base, head := aged(t)
	h.Mine.Git("fetch", "-q", "origin", "main", "aged")
	clone := open(t, h.Mine.Dir)
	want := blames(t, clone, head, "f")

	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.Ready(bg(), base, head))
	for _, id := range []string{base, head} {
		if n, lacks := count(t, r, id); n != 1 || lacks != 0 {
			t.Errorf("%d commits at first, %d contents missing", n, lacks)
		}
	}
	list := func(r *Repo) string {
		c, err := r.Resolve(Question{Dir: r.Top, Revisions: []string{base, head}})
		must(t, err, r.Compare(c))
		l := r.Load(c.Base, c.Commit, c.Files)[0]
		must(t, l.Err)
		return fmt.Sprintf("%+v %+v", *c.Files[0], l.Text)
	}
	if a, b := list(r), list(clone); a != b {
		t.Errorf("the comparison is\n%s\nand not\n%s", a, b)
	}

	must(t, r.History(bg(), base, head))
	n, _ := count(t, clone, head)
	if m, lacks := count(t, r, head); m != n || lacks < 10 {
		t.Errorf("%d commits, not %d, and %d contents missing", m, n, lacks)
	}
	before := h.Fetched()
	if got := blames(t, r, head, "f"); got != want {
		t.Errorf("blame says\n%s\nand not\n%s", got, want)
	}
	if n := h.Fetched() - before; n > 3 { // for the rename, and for all versions
		t.Error("blame fetched", n, "times")
	}
	before = h.Fetched()
	must(t, r.History(bg(), head))
	if got := blames(t, r, head, "f"); got != want || h.Fetched() != before {
		t.Error("blame downloads the same again")
	}
}

// To see a rename, git also reads files that are gone. A merge hides them from
// what inloop fetches at once.
func TestCopyBlameAfterMerge(t *testing.T) {
	h, _, _ := aged(t)
	h.Git("checkout", "-q", "main")
	body := func(c string) (s string) {
		for i := range 60 {
			s += c + strconv.Itoa(i) + "\n"
		}
		return s
	}
	h.Write("was", body("w"))
	h.Write("gone", body("w")+body("g")[:40])
	h.Commit("two files")
	h.Git("checkout", "-q", "-b", "side")
	h.Write("was", body("w")+"side\n")
	h.Commit("side")
	h.Git("checkout", "-q", "main")
	h.Git("rm", "-q", "gone")
	h.Git("mv", "was", "now")
	h.Commit("rename")
	h.Write("now", "first\n"+h.Git("show", "HEAD:now")+"\n")
	h.Commit("change")
	h.Git("merge", "-q", "-m", "merge", "side")
	head := h.Git("rev-parse", "HEAD")
	h.Mine.Git("fetch", "-q", "origin", "main")
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", head), r.History(bg(), head))
	if got, want := blames(t, r, head, "now"), blames(t, open(t, h.Mine.Dir), head, "now"); got != want {
		t.Errorf("%s\nand not\n%s", got, want)
	}
}

// Whatever is opened afterwards, the history stays and old contents do not come.
func TestCopyStaysWhole(t *testing.T) {
	h, base, head := aged(t)
	other := h.Topic("other", map[string]string{"b": "other\n"})
	h.Git("checkout", "-q", "aged")
	h.Write("f", "short\n")
	onTop := h.Commit("on top")
	h.Git("checkout", "-q", "main")
	next := h.Topic("next", map[string]string{"c": "next\n"})
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.Fetch(bg(), "origin", base, other))
	if n, _ := count(t, r, other); n != 1 {
		t.Error("the second one came with", n, "commits")
	}
	must(t, r.History(bg(), base, other))
	for _, x := range [][2]string{{base, head}, {base, other}, {head, onTop}, {base, next}} {
		if !r.Has(x[0], x[1]) {
			must(t, r.Fetch(bg(), "origin", x[0], x[1]))
		}
		must(t, r.Ready(bg(), x[0], x[1]))
		c, err := r.Resolve(Question{Dir: r.Top, Revisions: []string{x[0], x[1]}})
		must(t, err, r.Compare(c))
		for _, l := range r.Load(c.Base, c.Commit, c.Files) {
			must(t, l.Err)
		}
		for _, id := range []string{head, other, x[1]} {
			n, lacks := count(t, r, id)
			if want, _ := strconv.Atoi(h.Git("rev-list", "--count", id)); n != want || lacks < 9 {
				t.Errorf("%d commits, not %d, and %d contents missing", n, want, lacks)
			}
		}
	}
}

// An older commit has other files and attributes than those that are here.
func TestCopyOlderCommit(t *testing.T) {
	h, _, _ := hub(t)
	h.Anywhere()
	h.Git("checkout", "-q", "main")
	h.Write(".gitattributes", "*.lock -diff\n")
	h.Write("sub/.gitattributes", "*.gen -diff\n")
	for _, n := range []string{"a.lock", "sub/a.gen", "sub/a.txt"} {
		h.Write(n, "1\n")
	}
	h.Write("far/away", "away\n")
	h.Commit("before")
	for _, n := range []string{"a.lock", "sub/a.gen", "sub/a.txt"} {
		h.Write(n, "22\n")
	}
	old := h.Commit("old")
	h.Git("rm", "-q", "-r", "sub", "far", "a.lock")
	h.Write(".gitattributes", "\n")
	base := h.Commit("later")
	head := h.Topic("head", map[string]string{"x": "x\n"})
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.History(bg(), base, head))

	before := h.Fetched()
	if _, err := r.git("cat-file", "-p", old+":far/away"); err == nil || h.Fetched() != before {
		t.Error("git downloads without being asked", err)
	}
	must(t, r.Ready(bg(), "", old))
	c, err := r.Commit(old)
	must(t, err)
	got := ""
	for _, f := range c.Files {
		got += fmt.Sprintf("%s %v %d %d,", f.Path, f.Binary, f.Old().Size, f.New().Size)
	}
	if got != "a.lock true 2 3,sub/a.gen true 2 3,sub/a.txt false 2 3," {
		t.Error(got)
	}
	tree, err := r.AddTree(bg(), r.Trees(), old)
	must(t, err)
	if b, _ := os.ReadFile(filepath.Join(tree.Dir, "far", "away")); string(b) != "away\n" {
		t.Errorf("%q", b)
	}
	if kept, err := tree.Drop(); kept || err != nil {
		t.Error(kept, err)
	}
}

func TestCopyDownloadsOneByOne(t *testing.T) {
	h, base, head := aged(t)
	other := h.Topic("other", map[string]string{"b": "other\n"})
	for _, historyFirst := range []bool{true, false} {
		r := hidden(t, t.TempDir())
		must(t, r.Fetch(bg(), "origin", base, head))
		tasks := []func() error{
			func() error { return r.History(bg(), base, head) },
			func() error { return r.Fetch(bg(), "origin", base, other) },
		}
		if !historyFirst {
			slices.Reverse(tasks)
		}
		h.Hang("fetch")
		before := h.Fetched()
		ends := make(chan error, 2)
		go func() { ends <- tasks[0]() }()
		for end := time.Now().Add(20 * time.Second); h.Fetched() == before; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no download")
			}
		}
		go func() { ends <- tasks[1]() }()
		time.Sleep(200 * time.Millisecond)
		if n := h.Fetched() - before; n != 1 {
			t.Error(n, "downloads at once")
		}
		// One that waits can be stopped.
		ctx, stop := context.WithTimeout(bg(), 50*time.Millisecond)
		if err := r.Ready(ctx, base, head); err == nil {
			t.Error("it did not wait")
		}
		stop()
		h.Go("fetch")
		must(t, <-ends, <-ends)
		for _, id := range []string{head, other} {
			if n, _ := count(t, r, id); n < 10 {
				t.Errorf("history first %v: only %d commits", historyFirst, n)
			}
		}
	}
}

// Downloads that git starts by itself end with it, also the server's part.
func TestCopyDownloadStops(t *testing.T) {
	h, base, head := aged(t)
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.History(bg(), base, head))
	old := h.Git("rev-parse", base+"~8")
	server := h.Mine.Git("config", "remote.origin.uploadpack")
	for what, do := range map[string]func(context.Context) error{
		"commit":   func(ctx context.Context) error { return r.Ready(ctx, "", old) },
		"worktree": func(ctx context.Context) error { _, err := r.AddTree(ctx, r.Trees(), old); return err },
		"blame": func(ctx context.Context) error {
			_, err := r.Blame(ctx, Subject{Commit: head, Path: "f", Text: doc.Added("x\n"), Side: 1, Stored: true})
			return err
		},
	} {
		h.Hang("fetch")
		before := h.Fetched()
		ctx, stop := context.WithCancel(bg())
		end := make(chan error, 1)
		go func() { end <- do(ctx) }()
		for limit := time.Now().Add(20 * time.Second); h.Fetched() == before; time.Sleep(time.Millisecond) {
			if time.Now().After(limit) {
				t.Fatal(what, "downloads nothing")
			}
		}
		stop()
		if err := <-end; err == nil {
			t.Error(what, "gives no error")
		}
		left := func() bool { return exec.Command("pgrep", "-f", server).Run() == nil }
		for limit := time.Now().Add(3 * time.Second); left() && time.Now().Before(limit); {
			time.Sleep(20 * time.Millisecond)
		}
		if left() {
			t.Error(what, "leaves a process behind")
		}
		h.Go("fetch")
	}
	// The next try works.
	must(t, r.Ready(bg(), "", old))
}

// A file can differ from the commit as soon as git has written it. git then
// says the same before and after the user edits it.
func TestEditOfChangedFile(t *testing.T) {
	h, base, _ := hub(t)
	h.Anywhere()
	h.Git("checkout", "-q", "main")
	h.Write("w.txt", "one\r\ntwo\r\n")
	h.Commit("line endings")
	h.Git("checkout", "-q", "-b", "endings")
	h.Write(".gitattributes", "*.txt text\n")
	h.Git("add", ".gitattributes") // and not the other file, which git would convert
	h.Git("commit", "-q", "-m", "attributes")
	head := h.Git("rev-parse", "HEAD")
	h.Mine.Git("fetch", "-q", "origin", "endings")

	add := func(r *Repo, below string, edit bool) *Tree {
		t.Helper()
		tree, err := r.AddTree(bg(), below, head)
		must(t, err)
		// git looks into the file only if it is as new as the index, to the second.
		for range 20 {
			if strings.Contains(tree.fresh, "w.txt") {
				break
			}
			must(t, tree.remove())
			tree, err = r.AddTree(bg(), below, head)
			must(t, err)
		}
		said := h.Git("-C", tree.Dir, "status", "--porcelain")
		if !strings.Contains(said, "w.txt") {
			t.Fatalf("git does not list the file: %q", said)
		}
		if edit {
			must(t, os.WriteFile(filepath.Join(tree.Dir, "w.txt"), []byte("my work\n"), 0o644))
			if s := h.Git("-C", tree.Dir, "status", "--porcelain"); s != said {
				t.Fatalf("git says %q and not %q", s, said)
			}
		}
		return tree
	}
	for _, edit := range []bool{false, true} {
		clone := open(t, h.Mine.Dir)
		tree := add(clone, t.TempDir(), edit)
		if kept, err := tree.Drop(); kept != edit || there(tree.Dir) != edit || err != nil {
			t.Errorf("clone, edited %v: kept %v, %v", edit, kept, err)
		}

		r := hidden(t, t.TempDir())
		must(t, r.Fetch(bg(), "origin", base, head))
		tree = add(r, r.Trees(), edit)
		if kept, err := tree.Drop(); kept != edit || err != nil {
			t.Errorf("copy, edited %v: kept %v, %v", edit, kept, err)
		}
		if left, err := r.RemoveCopy(); (left != "") != edit || err != nil {
			t.Errorf("copy, edited %v: left %q, %v", edit, left, err)
		}

		below := t.TempDir()
		r = hidden(t, below)
		must(t, r.Fetch(bg(), "origin", base, head))
		add(r, r.Trees(), edit)
		r = orphan(t, r)
		SweepCopies(bg(), below)
		SweepCopies(bg(), below)
		if there(r.folder) != edit {
			t.Errorf("after a crash, edited %v: there %v", edit, there(r.folder))
		}
	}
}

// The user's setting for all repositories names a file that a copy lacks.
func TestCopyBlameIgnoresNoCommits(t *testing.T) {
	h, base, head := aged(t)
	h.Anywhere([2]string{"blame.ignoreRevsFile", ".git-blame-ignore-revs"})
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.History(bg(), base, head))
	if s := blames(t, r, head, "f"); !strings.Contains(s, " old ") {
		t.Error(s)
	}
}

// What the user puts beside inloop's own worktree, or into the copy itself, is work
// too. The record beside the worktree says nothing about it.
func TestCopyKeepsWhatIsBeside(t *testing.T) {
	write := func(p string) { must(t, os.WriteFile(p, []byte("my work\n"), 0o644)) }
	for name, x := range map[string]struct {
		do    func(r *Repo, tree *Tree, git func(...string)) (work string)
		stays bool
	}{
		"worktree beside": {func(r *Repo, tree *Tree, git func(...string)) string {
			git("worktree", "add", "-q", "--detach", "../mine")
			write(filepath.Join(filepath.Dir(tree.Dir), "mine", "work"))
			return "worktrees/*/mine/work"
		}, true},
		"worktree of the same name": {func(r *Repo, tree *Tree, git func(...string)) string {
			git("worktree", "add", "-q", "--detach", "../../mine/"+filepath.Base(r.Top))
			write(filepath.Join(r.Trees(), "mine", filepath.Base(r.Top), "work"))
			return "worktrees/mine/*/work"
		}, true},
		"file beside": {func(r *Repo, tree *Tree, _ func(...string)) string {
			write(filepath.Join(filepath.Dir(tree.Dir), "work"))
			return "worktrees/*/work"
		}, true},
		"file in worktrees": {func(r *Repo, _ *Tree, _ func(...string)) string {
			write(filepath.Join(r.Trees(), "work"))
			return "worktrees/work"
		}, true},
		"file in the copy": {func(r *Repo, _ *Tree, _ func(...string)) string {
			write(filepath.Join(r.Top, "work"))
			return "copy/*/work"
		}, true},
		"file near the copy": {func(r *Repo, _ *Tree, _ func(...string)) string {
			write(filepath.Join(filepath.Dir(r.Top), "work"))
			return "copy/work"
		}, true},
		"file at the top": {func(r *Repo, _ *Tree, _ func(...string)) string {
			write(filepath.Join(r.folder, "work"))
			return "work"
		}, true},
		"Finder": {func(r *Repo, tree *Tree, _ func(...string)) string {
			for _, d := range []string{r.folder, r.Top, filepath.Dir(r.Top), r.Trees(), filepath.Dir(tree.Dir)} {
				write(filepath.Join(d, ".DS_Store"))
			}
			return ""
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			check := func(when, folder, work string) {
				t.Helper()
				if there(folder) != x.stays {
					t.Fatalf("%s: there %v", when, !x.stays)
				}
				if found, _ := filepath.Glob(filepath.Join(folder, work)); x.stays && len(found) != 1 {
					t.Errorf("%s: the work is gone", when)
				}
			}
			r, tree, git := worked(t, t.TempDir())
			work := x.do(r, tree, git)
			if kept, err := tree.Drop(); kept || err != nil {
				t.Error(kept, err)
			}
			if left, err := r.RemoveCopy(); (left != "") != x.stays || err != nil {
				t.Error(left, err)
			}
			check("at the end", r.folder, work)

			below := t.TempDir()
			r, tree, git = worked(t, below)
			work = x.do(r, tree, git)
			r = orphan(t, r)
			mine, _ := filepath.Glob(filepath.Join(r.Trees(), "*", "mine"))
			for _, d := range mine {
				_, err := r.git("worktree", "repair", d)
				must(t, err)
			}
			SweepCopies(bg(), below)
			SweepCopies(bg(), below)
			check("after a crash", r.folder, work)
		})
	}
}

// Without the network, blame tries it once, and works if it needs nothing.
func TestCopyBlameWithoutNetwork(t *testing.T) {
	h, base, head := aged(t)
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.History(bg(), base, head))
	tried := filepath.Join(t.TempDir(), "tried")
	broken := filepath.Join(t.TempDir(), "server")
	must(t, os.WriteFile(broken, []byte("#!/bin/sh\necho x >> '"+tried+"'\necho no way there >&2\nexit 1\n"), 0o755))
	server := h.Mine.Git("config", "remote.origin.uploadpack")
	h.Git("config", "--global", "remote.origin.uploadpack", broken)
	b, err := r.git("cat-file", "blob", head+":f")
	must(t, err)
	_, err = r.Blame(bg(), Subject{Commit: head, Path: "f", Text: doc.Added(string(b)), Side: 1, Stored: true})
	if err == nil || !strings.HasPrefix(err.Error(), "the older versions of the file could not be downloaded: ") {
		t.Error(err)
	}
	if b, _ := os.ReadFile(tried); len(b) != 2 {
		t.Errorf("tried %d times", len(b)/2)
	}
	h.Git("config", "--global", "remote.origin.uploadpack", server)
	want := blames(t, r, head, "f")
	h.Git("config", "--global", "remote.origin.uploadpack", broken)
	if got := blames(t, r, head, "f"); got != want {
		t.Errorf("blame says\n%s\nand not\n%s", got, want)
	}
}

// Work can depend on the copy, although no file or reference there shows it.
func TestCopyKeepsHiddenWork(t *testing.T) {
	commit := []string{"commit", "-q", "--allow-empty", "-m", "mine"}
	for name, do := range map[string]func(dir string, git func(dir string, args ...string)){
		"moved": func(dir string, git func(string, ...string)) {
			git(dir, commit...)
			must(t, os.Rename(dir, filepath.Join(t.TempDir(), "moved")))
		},
		// Without a commit, the folder still needs the copy to work.
		"moved with edits": func(dir string, _ func(string, ...string)) {
			must(t, os.WriteFile(filepath.Join(dir, "new"), []byte("my work\n"), 0o644))
			must(t, os.Rename(dir, filepath.Join(t.TempDir(), "moved")))
		},
		"on a disk that is gone": func(dir string, git func(string, ...string)) {
			w := filepath.Join(t.TempDir(), "w")
			git(dir, "worktree", "add", "-q", "--detach", w)
			must(t, os.Rename(w, w+"-gone"))
		},
		"deleted": func(dir string, git func(string, ...string)) {
			git(dir, commit...)
			must(t, os.RemoveAll(filepath.Dir(dir)))
		},
		"elsewhere and deleted": func(dir string, git func(string, ...string)) {
			w := filepath.Join(t.TempDir(), "w")
			git(dir, "worktree", "add", "-q", "--detach", w)
			git(w, commit...)
			must(t, os.RemoveAll(w))
		},
		"elsewhere and removed": func(dir string, git func(string, ...string)) {
			w := filepath.Join(t.TempDir(), "w")
			git(dir, "worktree", "add", "-q", "--detach", w)
			git(w, commit...)
			git(dir, "worktree", "remove", w)
		},
		"collected": func(dir string, git func(string, ...string)) {
			w := filepath.Join(t.TempDir(), "w")
			git(dir, "worktree", "add", "-q", "--detach", w)
			git(w, commit...)
			git(dir, "worktree", "remove", w)
			git(dir, "gc", "-q", "--cruft", "--prune=never")
		},
		"staged": func(dir string, git func(string, ...string)) {
			must(t, os.WriteFile(filepath.Join(dir, "new"), []byte("my work\n"), 0o644))
			git(dir, "add", "new")
			git(dir, "rm", "-q", "-f", "new")
		},
	} {
		t.Run(name, func(t *testing.T) {
			git := func(dir string, args ...string) {
				t.Helper()
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
			}
			r, tree, _ := worked(t, t.TempDir())
			do(tree.Dir, git)
			tree.Drop()
			if left, err := r.RemoveCopy(); left != r.folder || err != nil || !there(r.Dir) {
				t.Errorf("at the end: left %q, %v", left, err)
			}

			below := t.TempDir()
			r, _, _ = worked(t, below)
			r = orphan(t, r)
			dirs, _ := filepath.Glob(filepath.Join(r.Trees(), "*", filepath.Base(r.Top)))
			do(dirs[0], git)
			SweepCopies(bg(), below)
			SweepCopies(bg(), below)
			if !there(r.Dir) {
				t.Error("after a crash: gone")
			}
		})
	}
}

// Nothing that inloop itself does looks like work of the user.
func TestCopyGoesAfterDownloads(t *testing.T) {
	h, base, head := aged(t)
	other := h.Topic("other", map[string]string{"b": "other\n"})
	r := hidden(t, t.TempDir())
	must(t, r.Fetch(bg(), "origin", base, head), r.Ready(bg(), base, head), r.History(bg(), base, head))
	blames(t, r, head, "f")
	old := h.Git("rev-parse", base+"~8")
	must(t, r.Ready(bg(), "", old), r.Fetch(bg(), "origin", base, other), r.Ready(bg(), base, other))
	for _, id := range []string{head, old, other} {
		tree, err := r.AddTree(bg(), r.Trees(), id)
		must(t, err)
		if kept, err := tree.Drop(); kept || err != nil {
			t.Error(kept, err)
		}
	}
	if left, err := r.RemoveCopy(); left != "" || err != nil {
		t.Error(left, err)
	}
}
