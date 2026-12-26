package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Tree is a temporary worktree: the files of one commit, in a folder of their
// own. git lists it until Drop, and no branch belongs to it.
type Tree struct {
	Dir    string
	commit string
	fresh  string // what git status said at first. Line endings can make a new worktree differ
	repo   *Repo
}

// AddTree checks out a commit in a new worktree below a folder. The name begins
// with the number of this process, so that SweepTrees knows whose it is.
func (r *Repo) AddTree(ctx context.Context, below, commit string) (*Tree, error) {
	if err := os.MkdirAll(below, 0o700); err != nil {
		return nil, err
	}
	below, err := filepath.EvalSymlinks(below) // as git and language servers write it
	if err != nil {
		return nil, err
	}
	own, err := os.MkdirTemp(below, fmt.Sprintf("%d-%.10s-", os.Getpid(), commit))
	if err != nil {
		return nil, err
	}
	t := &Tree{Dir: filepath.Join(own, filepath.Base(r.Top)), commit: commit, repo: r}
	a := append(append([]string{}, safe...), "-c", "core.hooksPath=/dev/null", "-c", "checkout.workers=0",
		"worktree", "add", "--quiet", "--detach", t.Dir, commit)
	c := exec.CommandContext(ctx, "git", a...)
	like := r.command()
	c.Dir, c.SysProcAttr = like.Dir, like.SysProcAttr
	c.Env = append(like.Env, "GIT_LFS_SKIP_SMUDGE=1")                    // large files are not code
	c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) } // git removes what it has begun
	c.WaitDelay = 2 * time.Second
	var e bytes.Buffer
	c.Stderr = &e
	if err := c.Run(); err != nil {
		r.git("worktree", "remove", "--force", t.Dir)
		os.RemoveAll(own)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if s := strings.TrimSpace(e.String()); s != "" {
			err = errors.New(fatal(errors.New(s)))
		}
		return nil, fmt.Errorf("the files cannot be checked out: %w", err)
	}
	if t.fresh, err = t.status(); err != nil {
		t.remove()
		return nil, err
	}
	return t, nil
}

func (t *Tree) at() *Repo { return &Repo{Top: t.Dir, ctx: context.Background()} }

func (t *Tree) status() (string, error) {
	b, err := t.at().git("status", "--porcelain", "--untracked-files=all")
	return string(b), err
}

func (t *Tree) remove() error {
	if _, err := t.repo.git("worktree", "remove", "--force", t.Dir); err != nil {
		return err
	}
	os.Remove(filepath.Dir(t.Dir))
	return nil
}

// Drop removes the worktree. It keeps one that holds work of the user, which
// is a changed or new file, or another commit, and says so.
func (t *Tree) Drop() (kept bool, err error) {
	if _, err := os.Stat(t.Dir); err == nil {
		now, err := t.status()
		if err != nil {
			return true, err
		}
		head, err := t.at().git("rev-parse", "HEAD")
		if err != nil || now != t.fresh || strings.TrimSpace(string(head)) != t.commit {
			return true, err
		}
	}
	err = t.remove()
	return err != nil, err
}

// SweepTrees removes the worktrees below a folder that a crash left behind.
func (r *Repo) SweepTrees(below string) {
	below, err := filepath.EvalSymlinks(below)
	if err != nil {
		return // there have never been any
	}
	out, err := r.git("worktree", "list", "--porcelain", "-z")
	if err != nil {
		return
	}
	t := &Tree{repo: r}
	for _, l := range strings.Split(string(out), "\x00") {
		if d, ok := strings.CutPrefix(l, "worktree "); ok {
			t = &Tree{Dir: d, repo: r}
		}
		id, ok := strings.CutPrefix(l, "HEAD ")
		if !ok || filepath.Dir(filepath.Dir(t.Dir)) != below {
			continue
		}
		name := filepath.Base(filepath.Dir(t.Dir)) // process, commit and a random part
		p := strings.SplitN(name, "-", 3)
		n, err := strconv.Atoi(p[0])
		if err != nil || len(p) < 3 || !strings.HasPrefix(id, p[1]) || syscall.Kill(n, 0) != syscall.ESRCH {
			continue
		}
		t.commit = id
		t.Drop()
	}
}
