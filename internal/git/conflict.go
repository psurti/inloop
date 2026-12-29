package git

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

// Conflict is what git's index holds about one conflicted file. The versions
// are the original, the left and the right one.
type Conflict struct {
	Path   string
	Stored [3]doc.Version
	Marker int
	Whole  bool // git's attributes say that lines must not be merged
}

func literal(path string) string { return ":(literal)" + path }

// Unmerged reads git's record of a conflict. It is nil if there is none.
func (r *Repo) Unmerged(path string) (*Conflict, error) {
	out, err := r.git("ls-files", "-u", "-z", "--full-name", "--", literal(path))
	if err != nil {
		return nil, err
	}
	c := &Conflict{Path: path, Marker: 7}
	found := false
	for _, l := range strings.Split(string(out), "\x00") {
		head, name, ok := strings.Cut(l, "\t")
		p := strings.Fields(head)
		if !ok || name != path || len(p) != 3 {
			continue
		}
		if k, _ := strconv.Atoi(p[2]); k >= 1 && k <= 3 {
			c.Stored[k-1] = doc.Version{Name: []string{"base", "ours", "theirs"}[k-1], ID: p[1], Mode: p[0]}
			found = true
		}
	}
	if !found {
		return nil, nil
	}
	out, err = r.gitIn(path+"\x00", "check-attr", "-z", "--stdin", "conflict-marker-size", "merge")
	if err != nil {
		return nil, err
	}
	t := strings.Split(string(out), "\x00")
	for i := 0; i+2 < len(t); i += 3 {
		switch v := t[i+2]; t[i+1] {
		case "conflict-marker-size":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				c.Marker = n
			}
		case "merge":
			c.Whole = v == "unset" || v == "binary"
		}
	}
	return c, nil
}

// Raw reads a stored version as git keeps it.
func (r *Repo) Raw(id string) ([]byte, error) { return r.git("cat-file", "blob", id) }

// Filtered reads a stored version as it would be in the working folder, with
// line endings converted and content filters applied.
func (r *Repo) Filtered(id, path string) ([]byte, error) {
	return r.git("cat-file", "--filters", "--path="+path, id)
}

// MergeFile merges three texts as git does. The style is "", "--diff3" or
// "--zdiff3".
func (r *Repo) MergeFile(v [3][]byte, marker int, style string, left, right string) ([]byte, error) {
	d, err := os.MkdirTemp("", "inloop-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(d)
	p := [3]string{filepath.Join(d, "base"), filepath.Join(d, "left"), filepath.Join(d, "right")}
	for i := range p {
		if err := os.WriteFile(p[i], v[i], 0o600); err != nil {
			return nil, err
		}
	}
	args := []string{"-c", "merge.conflictStyle=merge", "merge-file", "-p", "-q", "--marker-size=" + strconv.Itoa(marker), "-L", left, "-L", "original", "-L", right}
	if style != "" {
		args = append(args, style)
	}
	c := r.command(append(args, p[1], p[0], p[2])...)
	b, err := c.Output()
	var x *exec.ExitError
	if errors.As(err, &x) && x.ExitCode() > 0 && x.ExitCode() < 128 { // the number of conflicts
		err = nil
	}
	return b, err
}

// Record is a fingerprint of the conflict and of the operation in progress. It
// changes when either is changed outside inloop.
func (r *Repo) Record(path string) (string, error) {
	out, err := r.git("ls-files", "-u", "-z", "--full-name", "--", literal(path))
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	b.Write(out)
	for _, n := range []string{"HEAD", "MERGE_HEAD", "REBASE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		c, _ := os.ReadFile(filepath.Join(r.Dir, n))
		b.WriteString(n + " " + string(c) + "\n")
	}
	if op := r.operation(); op != nil {
		b.WriteString(op.Name)
	}
	return b.String(), nil
}

// Operation gives the merge or similar that has not finished, or nil.
func (r *Repo) Operation() *Operation { return r.operation() }

var merging = regexp.MustCompile(`^Merge (?:remote-tracking )?(?:branch|tag|commit) '([^']+)'`)

// Sides names the left and the right side after the operation in progress. A
// name is "" if git has no record of it.
func (r *Repo) Sides() (left, right string) {
	read := func(n string) string {
		b, _ := os.ReadFile(filepath.Join(r.Dir, n))
		s, _, _ := strings.Cut(string(b), "\n")
		return strings.TrimSpace(s)
	}
	short := func(id string) string {
		out, err := r.git("rev-parse", "--short", id)
		if err != nil {
			return id[:min(len(id), 9)]
		}
		return strings.TrimSpace(string(out))
	}
	named := func(id, prefer string) string {
		out, _ := r.git("for-each-ref", "--points-at", id, "--format=%(refname:short)", "refs/heads", "refs/remotes", "refs/tags")
		names := strings.Fields(string(out))
		for _, n := range names {
			if n == prefer {
				return n
			}
		}
		if len(names) > 0 {
			return names[0]
		}
		return short(id)
	}
	commit := func(id string) string {
		out, err := r.git("log", "-1", "--encoding=UTF-8", "--format=%h %s", id, "--")
		if err != nil {
			return short(id)
		}
		return strings.TrimSpace(string(out))
	}
	branch := func() string {
		if b, err := r.git("symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			return strings.TrimSpace(string(b))
		}
		return short("HEAD")
	}
	op := r.operation()
	if op == nil {
		return "", ""
	}
	switch op.Name {
	case "Merge":
		prefer := ""
		if m := merging.FindStringSubmatch(read("MERGE_MSG")); m != nil {
			prefer = m[1]
		}
		if id := read("MERGE_HEAD"); id != "" {
			right = named(id, prefer)
		}
		return branch(), right
	case "Rebase":
		onto := read("rebase-merge/onto")
		if onto == "" {
			onto = read("rebase-apply/onto")
		}
		if onto != "" {
			left = named(onto, "")
		}
		if id := read("REBASE_HEAD"); id != "" {
			right = commit(id)
		}
		return
	case "Cherry-pick":
		if id := read("CHERRY_PICK_HEAD"); id != "" {
			right = commit(id)
		}
		return branch(), right
	case "Revert":
		if id := read("REVERT_HEAD"); id != "" {
			right = "before " + commit(id)
		}
		return branch(), right
	}
	return branch(), ""
}
