// Package testrepo makes throwaway git repositories for tests.
package testrepo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type Repo struct {
	T   testing.TB
	Dir string
}

// New makes an empty repository that ignores the user's own git settings.
func New(t testing.TB) *Repo {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Test Person")
		t.Setenv(v+"_EMAIL", "test@example.com")
	}
	for _, v := range []string{"GIT_EDITOR", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(v, "") // so that the old value comes back after the test
		os.Unsetenv(v)
	}
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{t, d}
	r.Git("init", "-q", "-b", "main")
	return r
}

func (r *Repo) Try(args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir = r.Dir
	b, err := c.CombinedOutput()
	return strings.TrimSpace(string(b)), err
}

func (r *Repo) Git(args ...string) string {
	r.T.Helper()
	s, err := r.Try(args...)
	if err != nil {
		r.T.Fatalf("git %v: %v\n%s", args, err, s)
	}
	return s
}

func (r *Repo) Write(name, text string) {
	r.T.Helper()
	p := filepath.Join(r.Dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.T.Fatal(err)
	}
}

func (r *Repo) Commit(msg string) string {
	r.T.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

// Commits adds many empty commits, "number 0" and so on, much faster than Commit.
func (r *Repo) Commits(n int) {
	r.T.Helper()
	var b strings.Builder
	for i := range n {
		msg := fmt.Sprint("number ", i)
		fmt.Fprintf(&b, "commit refs/heads/main\ncommitter Test Person <test@example.com> %d +0000\ndata %d\n%s\n", 1700000000+i, len(msg), msg)
	}
	c := exec.Command("git", "fast-import", "--quiet")
	c.Dir, c.Stdin = r.Dir, strings.NewReader(b.String())
	if out, err := c.CombinedOutput(); err != nil {
		r.T.Fatalf("git fast-import: %v\n%s", err, out)
	}
}

// Conflict leaves a merge stopped: the two branches change name differently.
func (r *Repo) Conflict(name, base, ours, theirs string) {
	r.T.Helper()
	r.Write(name, base)
	r.Commit("base")
	r.Git("checkout", "-q", "-b", "other")
	r.Write(name, theirs)
	r.Commit("theirs")
	r.Git("checkout", "-q", "main")
	r.Write(name, ours)
	r.Commit("ours")
	r.Try("merge", "other")
}
