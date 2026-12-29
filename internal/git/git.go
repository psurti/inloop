// Package git reads a repository through the git command. Only write.go holds
// commands that change one.
package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type Repo struct {
	Top string // the working folder
	Dir string // git's own folder for this worktree
	ctx context.Context

	folder string        // around a hidden copy, or ""
	turn   chan struct{} // holds one download at a time in a hidden copy
	pair   *pair         // two paths to compare instead of a repository, or nil
	source string        // the commit whose .gitattributes count, or "" for those of the working folder
}

var (
	ErrNoGit  = errors.New("git is required, but the git command was not found")
	ErrNoRepo = errors.New("this folder is not in a git repository")
	ErrBare   = errors.New("this git repository has no working folder")
)

// Open finds the repository that holds a folder. Commands stop when ctx does.
func Open(ctx context.Context, dir string) (*Repo, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, ErrNoGit
	}
	r := &Repo{Top: dir, ctx: ctx}
	d, err := r.git("rev-parse", "--absolute-git-dir")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, ErrNoRepo
		}
		return nil, err
	}
	r.Dir = strings.TrimSuffix(string(d), "\n")
	t, err := r.git("rev-parse", "--show-toplevel")
	if err != nil {
		return nil, ErrBare
	}
	r.Top = strings.TrimSuffix(string(t), "\n")
	return r, nil
}

// These settings stop git from taking locks, writing the index or starting
// programs that the repository names. git diff rewrites the index to record
// touched files, even without optional locks, unless autoRefreshIndex is off.
var safe = []string{
	"--no-optional-locks", "--no-pager",
	"-c", "core.fsmonitor=false", "-c", "diff.autoRefreshIndex=false",
	"-c", "log.showSignature=false", "-c", "color.ui=false", "-c", "core.quotePath=false",
}

func (r *Repo) command(args ...string) *exec.Cmd {
	c := exec.CommandContext(r.ctx, "git", append(append([]string{}, safe...), args...)...)
	c.Dir = r.Top
	apart(c)
	env := os.Environ()
	if r.Hidden() || r.Paired() {
		env = slices.DeleteFunc(env, func(s string) bool {
			name, _, _ := strings.Cut(s, "=")
			return slices.Contains(Strays, name)
		})
	}
	if r.Paired() {
		env = append(env, "GIT_ATTR_NOSYSTEM=1")
	}
	if r.Hidden() {
		env = append(env, "GIT_NO_LAZY_FETCH=1") // see online
	}
	c.Env = append(env, "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	if r.source != "" {
		c.Env = append(c.Env, "GIT_ATTR_SOURCE="+r.source)
	}
	return c
}

// at is for diffs that end with a commit. A hidden copy has no working folder
// with .gitattributes, so git reads those of the commit.
func (r *Repo) at(commit string) *Repo {
	if !r.Hidden() || commit == "" {
		return r
	}
	c := *r
	c.source = commit
	return &c
}

// apart runs git without the user's terminal. In a clone that lacks files, git
// fetches them by itself, and ssh must not ask for a password on the screen.
func apart(c *exec.Cmd) {
	c.SysProcAttr = nil // if the folder is gone, Go says so only without this
	if _, err := os.Stat(c.Dir); err == nil {
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
}

func (r *Repo) git(args ...string) ([]byte, error) { return r.gitIn("", args...) }

func (r *Repo) gitIn(in string, args ...string) ([]byte, error) { return r.gitAt(r.Top, in, args...) }

// gitAt runs git in a folder, for words that depend on where the user is.
func (r *Repo) gitAt(dir, in string, args ...string) ([]byte, error) {
	c := r.command(args...)
	if dir != "" {
		c.Dir = dir
		apart(c)
	}
	var e bytes.Buffer
	c.Stderr = &e
	if in != "" {
		c.Stdin = strings.NewReader(in)
	}
	b, err := c.Output()
	if err != nil {
		m := strings.TrimSpace(e.String())
		if m == "" {
			m = err.Error()
		}
		return nil, errors.New("git " + args[0] + ": " + m)
	}
	return b, nil
}

// Operation is a merge, rebase or similar that has not finished.
type Operation struct{ Name, Next string }

func (r *Repo) operation() *Operation {
	has := func(p string) bool { _, err := os.Stat(filepath.Join(r.Dir, p)); return err == nil }
	todo, _ := os.ReadFile(filepath.Join(r.Dir, "sequencer", "todo"))
	switch {
	case has("rebase-apply/applying"):
		return &Operation{"Applying patches", "git am --continue"}
	case has("rebase-merge"), has("rebase-apply"):
		return &Operation{"Rebase", "git rebase --continue"}
	case has("MERGE_HEAD"):
		return &Operation{"Merge", "git merge --continue"}
	case has("CHERRY_PICK_HEAD"), strings.HasPrefix(string(todo), "pick"):
		return &Operation{"Cherry-pick", "git cherry-pick --continue"}
	case has("REVERT_HEAD"), strings.HasPrefix(string(todo), "revert"):
		return &Operation{"Revert", "git revert --continue"}
	}
	return nil
}

// Editor is the command that git would start to edit a message.
func (r *Repo) Editor() string {
	b, err := r.git("var", "GIT_EDITOR")
	if s := strings.TrimSpace(string(b)); err == nil && s != "" {
		return s
	}
	return "vi"
}

// Editor is the same outside any repository. A repository's own settings could
// name any program.
func Editor(ctx context.Context) string {
	c := (&Repo{Top: "/", ctx: ctx}).command("var", "GIT_EDITOR")
	c.Env = slices.DeleteFunc(c.Env, func(s string) bool {
		return strings.HasPrefix(s, "GIT_DIR=") || strings.HasPrefix(s, "GIT_WORK_TREE=")
	})
	b, err := c.Output()
	if s := strings.TrimSpace(string(b)); err == nil && s != "" {
		return s
	}
	return "vi"
}

// Working is the full path of a file in the working folder.
func (r *Repo) Working(path string) string { return filepath.Join(r.Top, filepath.FromSlash(path)) }
