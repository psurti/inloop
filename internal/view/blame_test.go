package view

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/lsp"
	"github.com/psurti/inloop/internal/testrepo"
)

// bottom is what the bottom line says beside the key hints.
func (d *driver) bottom() string { return d.line(d.H - 1) }

// credits checks the title that the bottom line gives for lines of the new text.
// "" means no blame at all.
func (d *driver) credits(pairs ...string) {
	d.t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		d.goTo(pairs[i])
		d.settle()
		d.credited(pairs[i], pairs[i+1])
	}
}

func (d *driver) credited(what, want string) {
	d.t.Helper()
	got := d.bottom()
	if want == "" && (strings.Contains(got, "Test Person") || strings.Contains(got, notCommitted)) || !strings.Contains(got, want) {
		d.t.Errorf("%s: the bottom line is %q, not %q", what, got, want)
	}
}

// whole starts inloop with full files, so that every line is there.
func whole(t *testing.T, dir string, w, h int, words ...string) *driver {
	t.Helper()
	return start(t, dir, w, h, words...).press("f")
}

// story has the commits "first", "second" and "third", and then changes that
// are staged and not staged.
func story(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	g.Write("a.txt", numbered(30))
	g.Commit("first")
	g.Write("a.txt", numbered(30, "10=ten"))
	g.Commit("second")
	g.Write("a.txt", numbered(30, "10=ten", "12=twelve"))
	g.Commit("third")
	return g
}

func TestBlameOfChanges(t *testing.T) {
	for _, w := range []int{80, 120, 170} {
		g := story(t)
		g.Write("a.txt", numbered(30, "10=ten", "12=twelve", "14=indexed"))
		g.Git("add", "a.txt")
		g.Write("a.txt", numbered(30, "10=ten", "12=twelve", "14=indexed", "16=loose"))
		g.Write("new.txt", "brand new\n")
		d := whole(t, g.Dir, w, 60)
		d.credited("a heading", "")
		d.credits("ten", "second", "twelve", "third", "line 13", "first", "indexed", "Not committed yet", "brand new", "Not committed yet")
		d.goTo("a.txt unstaged")
		d.settle()
		d.press("n")
		if w < 100 { // the removed line comes first
			d.credited("old", "first")
			d.press("down")
		}
		d.credited("new", "Not committed yet")
		if w >= 100 {
			d.press("x").credited("other side", "first")
		}
	}
}

func TestBlameOfCommits(t *testing.T) {
	g := story(t)
	d := whole(t, g.Dir, 170, 40)
	d.credits("commit ", "", "ten", "second", "twelve", "", "line 13", "first")
	d.goTo("twelve")
	d.press("x").credited("old side", "first")
	if h := d.hints(); h != "q quit ? help b side f full n next / find r refresh" {
		t.Errorf("hints are %q", h)
	}

	d = whole(t, g.Dir, 170, 40, "HEAD^!") // here nothing else names the commit
	d.credits("twelve", "third", "ten", "second")
	d = whole(t, g.Dir, 170, 40, "HEAD~2", "HEAD")
	d.credits("ten", "second", "twelve", "third", "line 13", "first")

	g.Write("a.txt", numbered(30, "10=ten", "12=twelve", "14=loose"))
	d = whole(t, g.Dir, 170, 40, "HEAD~2")
	d.credits("ten", "second", "twelve", "third", "loose", "Not committed yet")
	d.press("x").credited("old side", "first")
}

// hints is what the right end of the bottom line shows.
func (d *driver) hints() string {
	s := d.bottom()
	return s[max(0, strings.LastIndex(s, "q ")):]
}

func TestBlameOfPullRequest(t *testing.T) {
	h := testrepo.NewHub(t)
	h.Write("a.txt", numbered(30))
	h.Commit("first")
	h.Clone()
	h.Topic("topic", map[string]string{"a.txt": numbered(30, "10=ten")})
	h.Git("checkout", "-q", "topic")
	h.Write("a.txt", numbered(30, "10=ten", "12=twelve"))
	head := h.Commit("the second one")
	h.Git("checkout", "-q", "main")
	h.List(h.Pull(1, "The first", head))
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter", "f")
	d.credits("ten", "work on topic", "twelve", "the second one", "line 13", "first")
}

func TestBlameStaysWithTheText(t *testing.T) {
	g := story(t)
	g.Git("branch", "older", "HEAD~2")
	g.Write("a.txt", numbered(30, "10=ten", "12=twelve", "14=loose"))
	d := whole(t, g.Dir, 170, 40)
	g.Write("a.txt", "x\nx\nx\n"+numbered(30))
	g.Git("symbolic-ref", "HEAD", "refs/heads/older")
	d.credits("ten", "second", "twelve", "third", "loose", "Not committed yet")
}

// The text stays the same, but its blame does not.
func TestBlameAfterRefresh(t *testing.T) {
	g := story(t)
	half := numbered(30, "10=ten", "12=twelve", "14=soon")
	g.Write("a.txt", half)
	g.Git("add", "a.txt")
	g.Write("a.txt", numbered(30, "10=ten", "12=twelve", "14=soon", "20=later"))
	for _, words := range [][]string{nil, {"HEAD~2"}} {
		d := whole(t, g.Dir, 170, 60, words...)
		d.goTo("later")
		d.press("up", "up", "up", "up", "up", "up")
		if !strings.Contains(d.here(), "soon") {
			t.Fatalf("at %q", d.here())
		}
		d.credited("before", "Not committed yet")
		g.Git("commit", "-q", "-m", "fourth")
		d.press("r")
		if d.msg != "Refreshed" {
			t.Errorf("the message is hidden: %q", d.bottom())
		}
		d.press("down", "up").credited("after", "fourth")
		d.goTo("later")
		d.settle()
		d.credited("later", "Not committed yet")
		g.Git("reset", "-q", "--soft", "HEAD~1")
	}
}

func TestBlameOfUnchangedFiles(t *testing.T) {
	g := story(t)
	g.Write("b.txt", "bee\n")
	g.Commit("fourth")
	g.Write("b.txt", "bee two\n")
	g.Write("c.txt", "loose\n")
	g.Write(".git/info/exclude", "skipped.txt\n")
	g.Write("skipped.txt", "ignored\n")
	text := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	d := whole(t, g.Dir, 170, 40)
	show := func(dir, name string) {
		s := d.siteOf(d.live(d.origin()))
		p := filepath.Join(dir, name)
		d.visit()
		d.jump(s, dir, lsp.Spot{Path: p, Line: 0}, text(p))
		d.watchLine()
		d.settle()
	}
	show(g.Dir, "a.txt")
	d.has("Unchanged file")
	d.credits("ten", "second", "twelve", "third")
	show(g.Dir, "skipped.txt")
	d.credited("an ignored file", "")
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "x"), []byte("elsewhere\n"), 0o644)
	show(other, "x")
	d.credited("a file from elsewhere", "")

	// In a worktree of the commit that is open, whatever is in the user's folder.
	d.openCommit(g.Git("rev-parse", "HEAD"))
	d.settle()
	dir, err := d.folder(d.net, d.siteOf(d.doc), func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	g.Write("a.txt", "something else\n")
	show(dir, "a.txt")
	d.credits("ten", "second", "line 13", "first")
}

func TestNoBlame(t *testing.T) {
	g := testrepo.New(t)
	g.Write("other.txt", "calm\n")
	g.Conflict("z.txt", numbered(30), numbered(30, "15=ours"), numbered(30, "15=theirs"))
	g.Write("other.txt", "calm\nstorm\n")
	for _, words := range [][]string{nil, {"HEAD~1"}} {
		d := whole(t, g.Dir, 170, 60, words...)
		d.credits("line 13", "", "calm", "base")
	}

	g = testrepo.New(t) // no commits yet
	g.Write("a.txt", "one\ntwo\n")
	g.Git("add", "a.txt")
	g.Write("a.txt", "one\nzwei\n")
	d := whole(t, g.Dir, 170, 40)
	d.goTo("zwei")
	d.settle()
	d.credited("new", "Not committed yet")
	d.press("x").credited("old", "Not committed yet")
}

// git is asked once, also if it fails, and its answer is for the line that is
// current by then.
func TestBlameIsAskedOnce(t *testing.T) {
	g := story(t)
	g.Write("a.txt", numbered(30, "10=ten", "12=twelve", "14=loose"))
	bin, real := t.TempDir(), g.Git("--exec-path")+"/git"
	asked, hang, fail := filepath.Join(bin, "asked"), filepath.Join(bin, "hang"), filepath.Join(bin, "fail")
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \"$*\" in *--no-textconv*--contents*)\n echo x >>'"+asked+"'\n while [ -e '"+hang+"' ]; do sleep 0.01; done\n if [ -e '"+fail+"' ]; then echo fatal: no >&2; exit 128; fi ;;\nesac\nexec '"+real+"' \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	count := func() int { b, _ := os.ReadFile(asked); return len(b) / 2 }
	wait := func(d *driver, n int) {
		t.Helper()
		for end := time.Now().Add(patience); count() < n; time.Sleep(time.Millisecond) {
			if d.Run(); time.Now().After(end) {
				t.Fatalf("git was asked %d times, not %d", count(), n)
			}
		}
	}
	d := whole(t, g.Dir, 170, 40)

	os.WriteFile(hang, nil, 0o644)
	d.goTo("ten")
	wait(d, 1)
	d.credited("too early", "")
	h := d.hints()
	d.Key("down")
	d.Key("down")
	os.Remove(hang)
	d.settle()
	d.credited("the present line", "third")
	if d.hints() != h {
		t.Errorf("the hints changed from %q to %q", h, d.hints())
	}
	d.press("up", "up", "down").credited("next to it", "first")
	if n := count(); n != 1 {
		t.Errorf("git was asked %d times", n)
	}

	os.WriteFile(fail, nil, 0o644)
	d.press("r", "down", "up", "down")
	d.credited("after a failure", "")
	if n := count(); n != 2 {
		t.Errorf("git was asked %d times", n)
	}
	os.Remove(fail)

	// Something else is opened, or inloop ends, while git works.
	os.WriteFile(hang, nil, 0o644)
	d.Key("r")
	wait(d, 3)
	d.openCommit(g.Git("rev-parse", "HEAD"))
	d.settle() // the answer for the commit does not wait for that one
	d.credits("ten", "second")
	d.press("1", "enter")
}

func TestBlameEndsWithInloop(t *testing.T) {
	g := story(t)
	g.Write("a.txt", numbered(30, "10=ten", "14=loose"))
	bin, real := t.TempDir(), g.Git("--exec-path")+"/git"
	asked := filepath.Join(bin, "asked")
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \"$*\" in *--no-textconv*--contents*) echo x >>'"+asked+"'; sleep 60 ;; esac\nexec '"+real+"' \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	d := begin(t, g.Dir, 170, 40)
	for end := time.Now().Add(patience); ; time.Sleep(time.Millisecond) {
		if d.Run(); !d.none() && !d.overText() {
			d.Key("down")
		}
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("git was not asked")
		}
	}
	at := time.Now()
	d.Close()
	if d.online.Load() != 0 || time.Since(at) > time.Second {
		t.Errorf("%d tasks are left after %v", d.online.Load(), time.Since(at))
	}
}

func TestBlameMakesRoom(t *testing.T) {
	g := story(t)
	g.Write("a.txt", numbered(30, "10=ten", "12=changed"))
	d := whole(t, g.Dir, 170, 40)
	d.goTo("ten")
	d.settle()
	d.press("y").hasNot("Test Person") // a message is more important
	d.press("down", "up").has("Test Person")
	d.press("/").hasNot("Test Person")
	d.press("esc").has("Test Person")
	for _, w := range []int{40, 80, 99, 119, 120, 200} {
		d.Resize(w, 30)
		d.settle()
		want := "q ? b f n / r"
		if w >= 120 {
			want = "q quit ? help b side f full n next / find r refresh"
		}
		if !strings.HasSuffix(d.bottom(), " "+want) || !strings.Contains(d.bottom(), time.Now().Format("2 Jan 2006, ")) {
			t.Errorf("%d columns: %q", w, d.bottom())
		}
	}

	was := time.Local
	defer func() { time.Local = was }()
	time.Local = time.FixedZone("", -4*60*60)
	at := time.Date(2026, 10, 3, 20, 32, 0, 0, time.FixedZone("", 2*60*60))
	c := &git.Change{Short: "a1b2c3d", Author: "Priya N", Title: "Retry uploads three times", Time: at}
	for _, x := range []struct {
		w    int
		want string
	}{
		{90, "Priya N · 3 Oct 2026, 14:32 · Retry uploads three times · a1b2c3d"},
		{65, "Priya N · 3 Oct 2026, 14:32 · Retry uploads three times · a1b2c3d"},
		{64, "Priya N · 3 Oct 2026, 14:32 · Retry uploads three tim… · a1b2c3d"},
		{45, "Priya N · 3 Oct 2026, 14:32 · Retr… · a1b2c3d"},
		{40, "Priya N · 3 Oct 2026, 14:32 · a1b2c3d"},
		{36, "Priya… · 3 Oct 2026, 14:32 · a1b2c3d"},
		{30, "3 Oct 2026, 14:32 · a1b2c3d"},
		{26, "3 Oct 2026, 14:32"},
	} {
		if got := credit(c, x.w); got != x.want {
			t.Errorf("%d columns: %q, not %q", x.w, got, x.want)
		}
	}
}

// logged puts a git first in PATH that notes when a blame begins, as <, and
// ends, as >. It takes a moment to do as it is told and stop. If it is killed
// before that, the > is missing. A ! before a < says that the one before is
// still running.
func logged(t *testing.T, g *testrepo.Repo) (read func() string) {
	bin, real := t.TempDir(), g.Git("--exec-path")+"/git"
	log := filepath.Join(bin, "log")
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \"$*\" in *--porcelain*--no-textconv*)\n trap 'sleep 0.1; printf \">\" >>\"'"+log+"'\"; exit 1' TERM\n"+
		" if p=$(cat '"+bin+"/last' 2>/dev/null) && kill -0 $p 2>/dev/null; then printf '!' >>'"+log+"'; fi\n echo $$ >'"+bin+"/last'\n printf '<' >>'"+log+"'\n if [ -e '"+bin+"/slow' ]; then sleep 5 & wait; fi\n '"+real+"' \"$@\"; s=$?; printf '>' >>'"+log+"'; exit $s ;;\nesac\nexec '"+real+"' \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("INLOOP_TEST_SLOW", filepath.Join(bin, "slow"))
	return func() string { b, _ := os.ReadFile(log); return string(b) }
}

func waves(t *testing.T) *testrepo.Repo {
	g := testrepo.New(t)
	for _, n := range []string{"a", "b", "c", "d"} {
		g.Write(n+".txt", numbered(40))
	}
	g.Commit("first")
	for _, n := range []string{"a", "b", "c", "d"} {
		g.Write(n+".txt", numbered(40, "20=changed"))
	}
	return g
}

// A held key is no rest, however long it takes to pass a file.
func TestBlameWaitsForRest(t *testing.T) {
	g := waves(t)
	d := whole(t, g.Dir, 170, 30)
	log := logged(t, g)
	defer func(was time.Duration) { rest = was }(rest)
	rest = 250 * time.Millisecond // passing a file takes longer, and a key much less
	d.press("r")
	d.Key("home")
	at := time.Now()
	for d.cur < d.total()-3 {
		d.Key("down")
		d.Run()
		time.Sleep(12 * time.Millisecond)
	}
	if took := time.Since(at); took < 6*rest {
		t.Fatalf("this took only %v", took)
	}
	if log() != "" {
		t.Errorf("git was started on the way: %s", log())
	}
	d.settle()
	d.credited("at the end", "first")
	if log() != "<>" {
		t.Errorf("git was started like this: %s", log())
	}
}

func TestOneBlameAtATime(t *testing.T) {
	g := waves(t)
	d := whole(t, g.Dir, 170, 30)
	log := logged(t, g)
	slow := os.Getenv("INLOOP_TEST_SLOW")
	os.WriteFile(slow, nil, 0o644)
	d.Key("home")
	n := 0
	for _, k := range []string{"n", "]", "]"} {
		d.Key(k)
		d.Key("down")
		n++
		for end := time.Now().Add(patience); strings.Count(log(), "<") < n; time.Sleep(time.Millisecond) {
			if d.Run(); time.Now().After(end) {
				t.Fatalf("blame %d did not start: %s", n, log())
			}
		}
	}
	os.Remove(slow)
	d.Key("]")
	d.Key("down")
	d.settle()
	d.credited("the last file", "first")
	if s := log(); strings.ReplaceAll(s, ">", "") != "<<<<" {
		t.Errorf("they overlapped: %s", s)
	}
}

func TestBlameOfRenamedFiles(t *testing.T) {
	for _, stage := range []string{"-N", "-A"} {
		g := testrepo.New(t)
		g.Write("a.txt", numbered(30))
		g.Commit("first")
		os.Rename(filepath.Join(g.Dir, "a.txt"), filepath.Join(g.Dir, "b.txt"))
		g.Write("b.txt", numbered(30, "10=ten"))
		g.Git("add", stage, "b.txt")
		for _, words := range [][]string{nil, {"HEAD"}} {
			d := whole(t, g.Dir, 170, 60, words...)
			if f := d.doc.files[0]; f.Status != 'R' { // git add b.txt alone: a new file and a deleted one
				if stage == "-N" || words != nil {
					t.Errorf("%s %v: b.txt is listed as %c", stage, words, f.Status)
				}
				continue
			}
			d.credits("line 13", "first", "ten", "Not committed yet")
		}
		g.Git("add", "-A")
		g.Write("b.txt", numbered(30, "10=ten", "20=twenty"))
		d := whole(t, g.Dir, 170, 100)
		g.Git("reset", "-q") // inloop still shows what was staged
		d.credits("line 13", "first", "ten", "Not committed yet")
		d.goTo("twenty")
		d.settle()
		d.credited("unstaged", "Not committed yet")
		d.press("down").credited("unstaged", "first")
	}
}

func TestBlameOfConvertedFiles(t *testing.T) {
	g := testrepo.New(t)
	wide := func(s string) string { return strings.Join(strings.Split(s, ""), "\x00") + "\x00" }
	g.Write(".gitattributes", "*.w working-tree-encoding=UTF-16LE\n")
	g.Write("a.w", wide("one\ntwo\n"))
	g.Commit("first")
	g.Write("a.w", wide("one\nzwei.\n")) // of even length, or git would not convert it again
	d := start(t, g.Dir, 170, 40)
	d.credits("1   one", "first", "zwei", "Not committed yet")

	// A file of a worktree is read as its own commit's attributes say.
	g = testrepo.New(t)
	g.Write(".gitattributes", "*.txt text eol=crlf\n")
	g.Write("a.txt", "one\r\ntwo\r\n")
	id := g.Commit("first")
	g.Write(".gitattributes", "")
	g.Commit("second")
	d = start(t, g.Dir, 170, 40)
	d.openCommit(id)
	d.settle()
	s := d.siteOf(d.doc)
	dir, err := d.folder(d.net, s, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "a.txt")
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "\r\n") {
		t.Fatalf("%q", b)
	}
	d.visit()
	d.enterDoc(&document{title: "Unchanged file", still: true, site: s, home: d.doc, files: []*file{codeFile(dir, p, doc.Plain(string(b)))}})
	d.press("down").credited("a file of a worktree", "first")
}

// After a refresh, answers are read again also where the text stays the same.
func TestBlameOfUnchangedFilesAfterRefresh(t *testing.T) {
	for _, list := range []bool{false, true} {
		g := story(t)
		g.Write("b.txt", "x\n")
		text := numbered(30, "10=ten", "12=twelve", "14=loose")
		g.Write("a.txt", text)
		d := start(t, g.Dir, 170, 40)
		p := filepath.Join(g.Dir, "a.txt")
		f := codeFile(g.Dir, p, doc.Plain(text))
		if list {
			f = codeFile(g.Dir, p, doc.Marked(text, []int{13}))
		}
		d.visit()
		d.enterDoc(&document{title: "Unchanged file", still: true, list: list, site: d.siteOf(d.doc), home: d.doc, files: []*file{f}})
		d.credits("loose", "Not committed yet")
		g.Git("commit", "-q", "-m", "fourth", "a.txt")
		d.press("r")
		d.credits("loose", "fourth")
	}
}

func TestBlameInShallowClone(t *testing.T) {
	g := story(t)
	to := filepath.Join(t.TempDir(), "clone")
	g.Git("clone", "-q", "--depth=2", "file://"+g.Dir, to)
	os.WriteFile(filepath.Join(to, "a.txt"), []byte(numbered(30, "10=ten", "12=twelve", "14=loose")), 0o644)
	d := whole(t, to, 170, 40)
	d.credits("twelve", "third", "line 13", "", "ten", "")
}

func TestNoBlameBelowTheHeader(t *testing.T) {
	d := whole(t, waves(t).Dir, 170, 20)
	for range 4 {
		d.Mouse(100, 8, "down")
	}
	d.settle()
	if !d.covered() {
		t.Fatal("the current line is not below the header")
	}
	d.credited("hidden", "")
	if d.press("B"); d.panel != nil || !strings.Contains(d.msg, "Move to a line of text first") {
		t.Errorf("the panel opened, or %q", d.msg)
	}
	d.press("down").credited("visible", "first")
}
