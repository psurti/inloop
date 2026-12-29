package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

// blamed gives the title for each line of one side, or "-" if it is in no commit.
func blamed(t testing.TB, r *Repo, s Subject) string {
	t.Helper()
	os, err := r.Blame(context.Background(), s)
	if err != nil {
		return "error: " + err.Error()
	}
	var out []string
	for _, o := range os {
		switch {
		case o.From == nil:
			out = append(out, "-")
		case o.From.Cut:
			out = append(out, "cut")
		default:
			out = append(out, o.From.Title)
		}
	}
	return strings.Join(out, " ")
}

func sameBlame(t testing.TB, r *Repo, what string, s Subject, want string) {
	t.Helper()
	if got := blamed(t, r, s); got != want {
		t.Errorf("%s: %q, not %q", what, got, want)
	}
}

func fileIn(t testing.TB, r *Repo, base string, fs []*doc.File, g doc.Group, path string) (*doc.File, *doc.Text) {
	t.Helper()
	for _, f := range fs {
		if f.Path == path && f.Group == g {
			l := r.Load(base, "", []*doc.File{f})[0]
			if l.Err != nil {
				t.Fatal(l.Err)
			}
			return f, l.Text
		}
	}
	t.Fatalf("%s is not listed: %q", path, list(fs))
	return nil, nil
}

func TestBlameUncommitted(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat("a long line that stays as it is ", 9) + "\n" // git still sees the rename
	g.Write("a", "1\n2\n3\n4\n"+long)
	g.Commit("one")
	g.Write("a", "1\nzwei\n3\n4\n"+long)
	g.Commit("two")
	g.Git("mv", "a", "b")
	g.Write("b", "1\nzwei\ndrei\n4\n"+long)
	g.Write("fresh", "new\n")
	g.Git("add", "-A")
	g.Write("b", "0\n1\nzwei\ndrei\nvier\n"+long+"end")
	r := open(t, g.Dir)
	s := changes(t, r)
	check := func(when string) {
		f, x := fileIn(t, r, s.Head, s.Files, doc.Staged, "b")
		sameBlame(t, r, when+", staged, old", Subject{Commit: s.Head, Path: f.OldPath, Text: x, Side: 0, Stored: true}, "one two one one one")
		sameBlame(t, r, when+", staged, new", Subject{Commit: s.Head, Path: "b", Text: x, Side: 1}.Converted(), "one two - one one")
		f, x = fileIn(t, r, s.Head, s.Files, doc.Staged, "fresh")
		sameBlame(t, r, when+", new file", Subject{Commit: s.Head, Path: f.Path, Text: x, Side: 1}.Converted(), "-")
		f, x = fileIn(t, r, s.Head, s.Files, doc.Unstaged, "b")
		sameBlame(t, r, when+", unstaged, old", Subject{Commit: s.Head, Path: f.OldPath, Text: x, Side: 0}.Converted(), "one two - one one")
		sameBlame(t, r, when+", unstaged, new", Subject{Commit: s.Head, Path: "b", Text: x, Side: 1}.Converted(), "- one two - - one -")
	}
	check("at first")
	// HEAD moves on, and the list is still the old one.
	g.Git("branch", "older", "HEAD~1")
	g.Git("symbolic-ref", "HEAD", "refs/heads/older")
	check("on another branch")
}

func TestBlameCommitted(t *testing.T) {
	g := testrepo.New(t)
	g.Write("old name", "a\nb\nc\nd\n")
	g.Commit("one")
	g.Git("mv", "old name", "tab\tand \"quote\"")
	g.Commit("rename")
	g.Write("tab\tand \"quote\"", "a\nb\nC\nd\n")
	last := g.Commit("three")
	r := open(t, g.Dir)
	c, err := r.Commit(last)
	if err != nil {
		t.Fatal(err)
	}
	x := r.Load(c.Base, c.ID, c.Files)[0].Text
	s := Subject{Commit: c.ID, Path: c.Files[0].Path, Text: x, Side: 1, Stored: true}
	sameBlame(t, r, "new", s, "one one three one")
	got, _ := r.Blame(context.Background(), s)
	if o := got[1]; o.Path != "old name" || o.Line != 2 || o.From.Author != "Test Person" || !strings.HasPrefix(o.From.ID, o.From.Short) || time.Since(o.From.Time) > time.Hour {
		t.Errorf("%+v %+v", o, o.From)
	}
	if o := got[2]; o.Path != c.Files[0].Path || o.Line != 3 || o.From.ID != last {
		t.Errorf("%+v %+v", o, o.From)
	}
	s = Subject{Commit: c.Base, Path: c.Files[0].OldPath, Text: x, Side: 0, Stored: true}
	sameBlame(t, r, "old", s, "one one one one")
	s.Commit = g.Git("rev-parse", "HEAD~2")
	if got := blamed(t, r, s); !strings.Contains(got, "no such path") {
		t.Error(got)
	}
	s = Subject{Commit: last, Path: c.Files[0].Path, Text: doc.Plain("only one line\n"), Side: 1, Stored: true}
	if got := blamed(t, r, s); !strings.Contains(got, "another number of lines") {
		t.Error(got)
	}
}

func TestBlameInMerge(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a", "1\n2\n3\n4\n5\n6\n7\n")
	g.Commit("base")
	g.Git("checkout", "-q", "-b", "other")
	g.Write("a", "1\n2\n3\n4\n5\n6\nsieben\n")
	g.Write("theirs", "x\n")
	g.Commit("theirs")
	g.Git("checkout", "-q", "main")
	g.Write("a", "eins\n2\n3\n4\n5\n6\n7\n")
	g.Commit("ours")
	g.Git("merge", "-q", "--no-commit", "other")
	r := open(t, g.Dir)
	s := changes(t, r)
	_, x := fileIn(t, r, s.Head, s.Files, doc.Staged, "a")
	sameBlame(t, r, "both", Subject{Commit: s.Head, Path: "a", Text: x, Side: 1}.Converted(), "ours base base base base base theirs")
	_, x = fileIn(t, r, s.Head, s.Files, doc.Staged, "theirs")
	sameBlame(t, r, "their file", Subject{Commit: s.Head, Path: "theirs", Text: x, Side: 1}.Converted(), "theirs")
}

// Text from a diff has been converted already, and text from the disk has not.
func TestBlameConvertedText(t *testing.T) {
	g := testrepo.New(t)
	wide := func(s string) string { return strings.Join(strings.Split(s, ""), "\x00") + "\x00" }
	g.Write(".gitattributes", "*.w working-tree-encoding=UTF-16LE\n")
	g.Write("a.w", wide("one\ntwo\n"))
	g.Commit("one")
	g.Write("a.w", wide("one\nzwei\n"))
	r := open(t, g.Dir)
	s := changes(t, r)
	_, x := fileIn(t, r, s.Head, s.Files, doc.Unstaged, "a.w")
	sameBlame(t, r, "encoding", Subject{Commit: s.Head, Path: "a.w", Text: x, Side: 1}.Converted(), "one -")

	g.Git("config", "core.autocrlf", "true")
	g.Write("b", "one\r\ntwo\r\n")
	head := g.Commit("two")
	disk := doc.Plain("one\r\nzwei\r\n")
	for _, a := range []string{"", head} {
		sameBlame(t, r, "from the disk", Subject{Commit: head, Path: "b", Text: disk, Side: 1, Attributes: a}, "two -")
	}
	g.Git("config", "core.autocrlf", "false")
	g.Write("c", "one\r\ntwo\r\nend")
	head = g.Commit("three")
	sameBlame(t, r, "line endings", Subject{Commit: head, Path: "c", Text: doc.Plain("one\r\ntwo\nend"), Side: 1}, "three - three")
}

func TestBlameInShallowClone(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a", "1\n2\n")
	root := g.Commit("one")
	sameBlame(t, open(t, g.Dir), "first commit", Subject{Commit: root, Path: "a", Text: doc.Plain("1\n2\n"), Side: 1, Stored: true}, "one one")
	g.Commit("two")
	g.Write("a", "1\nzwei\n")
	head := g.Commit("three")
	to := filepath.Join(t.TempDir(), "clone")
	g.Git("clone", "-q", "--depth=2", "file://"+g.Dir, to)
	s := Subject{Commit: head, Path: "a", Text: doc.Plain("1\nzwei\n"), Side: 1, Stored: true}
	sameBlame(t, open(t, to), "shallow", s, "cut three")
	g.Git("-C", to, "config", "blame.showRoot", "true")
	sameBlame(t, open(t, to), "with showRoot", s, "cut three")
}

func TestBlameDownloadsNothing(t *testing.T) {
	g := testrepo.New(t)
	g.Git("config", "uploadpack.allowFilter", "true")
	g.Write("a", numbers(40))
	g.Commit("one")
	g.Write("a", numbers(40)+"more\n")
	g.Commit("two")
	g.Write("a", numbers(40)+"even more\n")
	head := g.Commit("three")
	to := filepath.Join(t.TempDir(), "clone")
	g.Git("clone", "-q", "--filter=blob:none", "file://"+g.Dir, to)
	count := func() string { return g.Git("-C", to, "count-objects", "-v") }
	before := count()
	s := Subject{Commit: head, Path: "a", Text: doc.Plain(numbers(40) + "even more\n"), Side: 1, Stored: true}
	if got := blamed(t, open(t, to), s); got != "error: this clone may lack older versions of the file" {
		t.Error(got)
	}
	if after := count(); after != before {
		t.Errorf("objects were %s, now %s", before, after)
	}
}

func numbers(n int) string {
	return strings.Repeat("a line\n", n)
}

func TestBlameSkipsWhatTheUserSkips(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a", "one\ntwo\n")
	g.Commit("one")
	g.Write("a", "  one\ntwo\n")
	head := g.Commit("indent")
	s := Subject{Commit: head, Path: "a", Text: doc.Plain("  one\ntwo\n"), Side: 1, Stored: true}
	r := open(t, g.Dir)
	sameBlame(t, r, "all", s, "indent one")
	g.Git("config", "blame.ignoreRevsFile", "skip")
	if got := blamed(t, r, s); !strings.Contains(got, "skip") {
		t.Error("a missing list is not named:", got)
	}
	g.Write("skip", head+"\n")
	g.Git("config", "blame.markIgnoredLines", "true")
	g.Git("config", "blame.markUnblamableLines", "true")
	sameBlame(t, r, "without the indentation", s, "one one")
}

func TestBlameEnds(t *testing.T) {
	g := testrepo.New(t)
	bin := t.TempDir()
	mark := filepath.Join(bin, "child")
	real := g.Git("--exec-path") + "/git"
	os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \"$*\" in *porcelain*--no-textconv*) sleep 60 & echo $! > '"+mark+"'; wait ;; *) exec '"+real+"' \"$@\" ;; esac\n"), 0o755)
	g.Write("a", "1\n")
	head := g.Commit("one")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	r := open(t, g.Dir)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for b, _ := os.ReadFile(mark); len(b) < 2; b, _ = os.ReadFile(mark) {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	begin := time.Now()
	_, err := r.Blame(ctx, Subject{Commit: head, Path: "a", Text: doc.Plain("1\n"), Side: 1, Stored: true})
	if err != context.Canceled || time.Since(begin) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(begin))
	}
	b, _ := os.ReadFile(mark)
	pid := strings.TrimSpace(string(b))
	for end := time.Now().Add(2 * time.Second); alive(pid); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a program that git started still runs")
		}
	}
}

func alive(pid string) bool { return exec.Command("kill", "-0", pid).Run() == nil }

// git finds a renamed file by itself only while the index lacks the old name.
func TestBlameRenamedInFolder(t *testing.T) {
	g := testrepo.New(t)
	long := strings.Repeat("a long line that stays as it is ", 9) + "\n"
	g.Write("a", "1\n2\n"+long)
	g.Commit("one")
	g.Git("mv", "a", "b")
	g.Write("b", "1\nzwei\n"+long)
	text := doc.Plain("1\nzwei\n" + long)
	r := open(t, g.Dir)
	s := Subject{Commit: g.Git("rev-parse", "HEAD"), Path: "b", Before: []string{"other", "a"}, Text: text, Side: 1}.Converted()
	for _, index := range [][]string{{"status"}, {"add", "-A"}, {"reset", "-q"}, {"add", "-N", "b"}} {
		g.Git(index...)
		sameBlame(t, r, strings.Join(index, " "), s, "one - one")
	}
}

func TestBlameFailsForTheRightReason(t *testing.T) {
	g := testrepo.New(t)
	g.Git("config", "uploadpack.allowFilter", "true")
	g.Write("a", "1\n")
	head := g.Commit("one")
	to := filepath.Join(t.TempDir(), "clone")
	g.Git("clone", "-q", "--filter=blob:none", "file://"+g.Dir, to)
	r := open(t, to)
	if got := blamed(t, r, Subject{Commit: head, Path: "none", Text: doc.Plain("1\n"), Side: 1}); !strings.Contains(got, "no such path") {
		t.Error("a file that is not there:", got)
	}
	g.Git("-C", to, "config", "blame.ignoreRevsFile", "missing-list")
	if got := blamed(t, r, Subject{Commit: head, Path: "a", Text: doc.Plain("1\n"), Side: 1, Stored: true}); !strings.Contains(got, "missing-list") {
		t.Error("a missing list:", got)
	}
}
