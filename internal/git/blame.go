package git

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/psurti/inloop/internal/doc"
)

// Subject is one version of a file, whose lines are to be explained.
type Subject struct {
	Commit, Path string
	Before       []string // names that the file may have in the commit instead, if an uncommitted change renamed it
	Text         *doc.Text
	Side         int    // of the text
	Stored       bool   // the commit holds this very text, so git need not compare them
	Attributes   string // the commit or tree whose attributes convert the text, or "" for those of the working folder
}

// Converted marks the text as the output of a diff, which git has converted
// already. A second time could change it, so git must find no attributes.
func (s Subject) Converted() Subject {
	s.Attributes = emptyTree(s.Commit)
	return s
}

// Origin says where a line comes from.
type Origin struct {
	From *Change // nil if the line is in no commit
	Path string  // the file's name in that commit
	Line int     // the line's number there, counted from 1
}

// Change is a commit that wrote lines.
type Change struct {
	ID, Short, Author, Title string
	Time                     time.Time
	Cut                      bool // the clone's history stops here, so an older commit may have written the lines
}

// Blame finds the commit that last changed each line. It downloads nothing
// except in a hidden copy, and runs no text-conversion program. It ends when either context does.
func (r *Repo) Blame(ctx context.Context, s Subject) ([]Origin, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(r.ctx, cancel)()
	args := []string{"-c", "blame.showRoot=false", "blame", "--porcelain", "--no-textconv"}
	var in []byte
	lines := s.Text.Side(s.Side)
	if !s.Stored {
		for _, u := range lines {
			l := s.Text.Units[u].N
			if s.Side == 0 {
				l = s.Text.Units[u].O
			}
			in = append(in, s.Text.Original(l)...)
		}
		args = append(args, "--contents", "-")
	}
	// git would look for a renamed file by itself, but only as the index is now.
	if len(s.Before) > 0 && !r.holds(ctx, s.Commit, s.Path) {
		for _, p := range s.Before {
			if r.holds(ctx, s.Commit, p) {
				s.Path = p
				break
			}
		}
	}
	lazy := r.Hidden()
	var why error // the versions could not be fetched
	if lazy {
		// The user's setting names a file in the working folder, which a copy lacks.
		args = append(args, "--no-ignore-revs-file")
		done, err := r.alone(ctx)
		if err != nil {
			return nil, err
		}
		defer done()
		// If that fails, blame may still have all it needs. Trying the network
		// again could take as long as the first time.
		why = r.versions(ctx, s.Commit, s.Path)
		lazy = why == nil
	}
	out, err := r.run(ctx, lazy, in, s.Attributes, append(args, s.Commit, "--", s.Path)...)
	if err != nil {
		if r.Hidden() && ctx.Err() == nil && r.lacks(ctx, s, err.Error()) {
			s := "the older versions of the file could not be downloaded"
			if why != nil {
				s += ": " + why.Error()
			}
			return nil, errors.New(s)
		}
		if ctx.Err() == nil && r.lacks(ctx, s, err.Error()) && r.partial() {
			err = errors.New("this clone may lack older versions of the file")
		}
		return nil, err
	}
	os, by, err := origins(string(out))
	if err != nil {
		return nil, err
	}
	if len(os) != len(lines) {
		return nil, errors.New("git blame: its answer has another number of lines than the text")
	}
	if err := r.describe(ctx, by); err != nil {
		return nil, err
	}
	return os, nil
}

// describe fills in what the bottom line says about the commits.
func (r *Repo) describe(ctx context.Context, by map[string]*Change) error {
	if len(by) == 0 {
		return nil
	}
	var in []byte
	for id, c := range by {
		in = append(in, id+"\n"...)
		if !c.Cut {
			continue
		}
		raw, err := r.offline(ctx, nil, "", "cat-file", "commit", id)
		if err != nil {
			return err
		}
		head, _, _ := strings.Cut(string(raw), "\n\n")
		c.Cut = strings.Contains(head, "\nparent ")
	}
	out, err := r.offline(ctx, in, "", "log", "--no-walk", "--stdin", "--encoding=UTF-8", "-z", "--format=%H%x00%h%x00%at%x00%an%x00%s")
	if err != nil {
		return err
	}
	p := strings.Split(string(out), "\x00")
	n := 0
	for ; len(p) >= 5; p = p[5:] {
		c := by[p[0]]
		at, err := strconv.ParseInt(p[2], 10, 64)
		if c == nil || err != nil {
			return errors.New("git log: unexpected output")
		}
		c.Short, c.Time, c.Author, c.Title = p[1], time.Unix(at, 0), p[3], p[4]
		n++
	}
	if n != len(by) {
		return errors.New("git log: unexpected output")
	}
	return nil
}

// Message gives the whole message of a commit. It downloads nothing.
func (r *Repo) Message(ctx context.Context, id string) (string, error) {
	out, err := r.offline(ctx, nil, "", "log", "-1", "--encoding=UTF-8", "--format=%B", id, "--")
	return strings.TrimSpace(string(out)), err
}

// offline runs git without letting it fetch what a partial clone lacks. When
// the context ends, so do the programs that git has started.
func (r *Repo) offline(ctx context.Context, in []byte, attributes string, args ...string) ([]byte, error) {
	return r.run(ctx, false, in, attributes, args...)
}

// online lets git fetch what a hidden copy lacks. The caller must be alone.
func (r *Repo) online(ctx context.Context, attributes string, args ...string) ([]byte, error) {
	return r.run(ctx, true, nil, attributes, args...)
}

func (r *Repo) run(ctx context.Context, lazy bool, in []byte, attributes string, args ...string) ([]byte, error) {
	like := r.command(args...)
	c := exec.CommandContext(ctx, "git", like.Args[1:]...)
	c.Dir = like.Dir
	c.Env = append(like.Env, "GIT_NO_LAZY_FETCH=1")
	if lazy {
		c.Env = append(like.Env, "GIT_NO_LAZY_FETCH=0")
	}
	if attributes != "" {
		c.Env = append(c.Env, "GIT_ATTR_SOURCE="+attributes)
	}
	if apart(c); c.SysProcAttr != nil {
		c.Cancel = func() error {
			group := -c.Process.Pid
			// A program that git is just starting can miss the first signal.
			time.AfterFunc(300*time.Millisecond, func() { syscall.Kill(group, syscall.SIGKILL) })
			return syscall.Kill(group, syscall.SIGTERM)
		}
	}
	c.WaitDelay = 2 * time.Second
	var e bytes.Buffer
	c.Stdin, c.Stderr = bytes.NewReader(in), &e
	out, err := c.Output()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil && e.Len() > 0:
		return nil, errors.New(fatal(errors.New(strings.TrimSpace(e.String()))))
	}
	return out, err
}

// holds is true if a commit has a file.
func (r *Repo) holds(ctx context.Context, commit, path string) bool {
	_, err := r.offline(ctx, nil, "", "rev-parse", "--verify", "--quiet", commit+":"+path)
	return err == nil
}

// lacks is true if git blame failed because the content of a file is missing.
// git can then say that there is no such path, although there is.
func (r *Repo) lacks(ctx context.Context, s Subject, why string) bool {
	for _, m := range []string{"annot read blob", "could not fetch", "nable to read"} {
		if strings.Contains(why, m) {
			return true
		}
	}
	return strings.Contains(why, "no such path") && r.holds(ctx, s.Commit, s.Path)
}

// partial is true if the clone was made without all versions of its files.
func (r *Repo) partial() bool {
	out, err := r.git("config", "--get-regexp", `^(extensions\.partialclone|remote\..*\.(promisor|partialclonefilter))$`)
	return err == nil && len(out) > 0
}

// origins reads the porcelain form of git blame. It describes a commit only
// the first time, and names the file again only where that can differ.
func origins(out string) (os []Origin, by map[string]*Change, err error) {
	by = map[string]*Change{}
	paths := map[string]string{}
	id, line := "", 0
	for l := range strings.Lines(out) {
		l = strings.TrimSuffix(l, "\n")
		switch {
		case strings.HasPrefix(l, "\t"):
			if id == "" {
				return nil, nil, errors.New("git blame: unexpected output")
			}
			os = append(os, Origin{From: by[id], Path: paths[id], Line: line})
			id = ""
		case id == "":
			p := strings.Fields(l)
			if len(p) < 3 {
				return nil, nil, errors.New("git blame: unexpected output")
			}
			id = p[0]
			if line, err = strconv.Atoi(p[1]); err != nil {
				return nil, nil, errors.New("git blame: unexpected output")
			}
			if by[id] == nil && strings.Trim(id, "0") != "" {
				by[id] = &Change{ID: id}
			}
		case l == "boundary":
			if c := by[id]; c != nil {
				c.Cut = true // describe tells whether it is a first commit
			}
		default:
			if p, ok := strings.CutPrefix(l, "filename "); ok {
				paths[id] = unquoted(p)
			}
		}
	}
	return os, by, nil
}

// unquoted undoes the form in which git writes names with odd characters.
func unquoted(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}
