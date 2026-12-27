package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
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
	fresh  string // the state at first. Line endings can make a new worktree differ
	repo   *Repo
}

// AddTree checks out a commit in a new worktree below a folder. The name begins
// with the number of this process, so that SweepTrees knows whose it is.
func (r *Repo) AddTree(ctx context.Context, below, commit string) (*Tree, error) {
	if r.Hidden() {
		if err := r.files(ctx, commit); err != nil {
			return nil, err
		}
	}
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
	if r.Hidden() {
		// Only a worktree with a record can hold work of the user.
		if err = ctx.Err(); err == nil {
			err = os.WriteFile(record(t.Dir), []byte(t.fresh), 0o600)
		}
		if err != nil {
			t.remove()
			return nil, err
		}
	}
	return t, nil
}

func (t *Tree) at() *Repo { return &Repo{Top: t.Dir, folder: t.repo.folder, ctx: context.Background()} }

// status is what git says, which is "" for the commit as it is. A file that is
// listed already stays listed the same way when the user edits it, so its
// contents belong to the answer.
func (t *Tree) status() (string, error) {
	b, err := t.at().git("status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	s := string(b)
	entries := strings.Split(strings.TrimSuffix(s, "\x00"), "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		sum, err := contents(filepath.Join(t.Dir, e[3:]))
		if err != nil {
			return "", err
		}
		s += sum + "\n"
		if strings.ContainsAny(e[:2], "RC") {
			i++ // the old name
		}
	}
	return s, nil
}

// contents tells two states of a file apart.
func contents(path string) (string, error) {
	i, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR):
		return "gone", nil
	case err != nil:
		return "", err
	case i.Mode()&os.ModeSymlink != 0:
		to, err := os.Readlink(path)
		return fmt.Sprintf("link %q", to), err
	case !i.Mode().IsRegular():
		return i.Mode().String(), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%v %x", i.Mode(), h.Sum(nil)), nil
}

func (t *Tree) remove() error {
	if t.repo.Hidden() {
		// The record goes first. If the rest is cut off, the missing files would
		// otherwise look like work of the user.
		if err := os.Remove(record(t.Dir)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if _, err := t.repo.git("worktree", "remove", "--force", t.Dir); err != nil {
		if t.repo.Hidden() {
			return nil // RemoveCopy deletes what is left
		}
		return err
	}
	os.Remove(filepath.Dir(t.Dir))
	return nil
}

// Drop removes the worktree. It keeps one that holds work of the user, which
// is a changed or new file, or another commit, and says so. In a hidden copy it
// also keeps the record of one whose folder is gone.
func (t *Tree) Drop() (kept bool, err error) {
	_, err = os.Stat(t.Dir)
	if err != nil && t.repo.Hidden() {
		return true, nil // moved or deleted, but its commits may be here
	}
	if err == nil {
		now, err := t.status()
		if err != nil {
			return true, err
		}
		head, err := t.at().git("rev-parse", "HEAD")
		if err != nil || now != t.fresh || strings.TrimSpace(string(head)) != t.commit {
			return true, err
		}
		if t.repo.Hidden() {
			// A commit that the user has left again would go with the copy. In a
			// clone, git keeps it.
			been, err := t.at().git("log", "--walk-reflogs", "--format=%H", "HEAD")
			if err != nil {
				return true, err
			}
			for _, id := range strings.Fields(string(been)) {
				if id != t.commit {
					return true, nil
				}
			}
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
		if !ok || !same(filepath.Dir(filepath.Dir(t.Dir)), below) {
			continue
		}
		name := filepath.Base(filepath.Dir(t.Dir)) // process, commit and a random part
		p := strings.SplitN(name, "-", 3)
		n, err := strconv.Atoi(p[0])
		if err != nil || len(p) < 3 || !strings.HasPrefix(id, p[1]) || syscall.Kill(n, 0) != syscall.ESRCH {
			continue
		}
		t.commit = id
		if r.Hidden() {
			if !r.made(t.Dir) { // the record is not about this one
				continue
			}
			b, err := os.ReadFile(record(t.Dir))
			if os.IsNotExist(err) { // its checkout never ended
				t.remove()
				continue
			} else if err != nil {
				continue
			}
			t.fresh = string(b)
		}
		t.Drop()
	}
}
