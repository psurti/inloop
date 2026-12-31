package git

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

// State is what is uncommitted now.
type State struct {
	Branch, Head string // Head is "" before the first commit
	Op           *Operation
	Files        []*doc.File
}

// Changes lists uncommitted files: conflicted, unstaged, untracked, staged. In
// each group, the one that was modified last comes first.
func (r *Repo) Changes() (*State, error) {
	out, err := r.git("status", "--porcelain=v2", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	s := &State{Op: r.operation()}
	var conflicts, loose []*doc.File
	unstaged := map[string]bool{}
	staged := false
	t := strings.Split(string(out), "\x00")
	for i := 0; i < len(t); i++ {
		l := t[i]
		if l == "" {
			continue
		}
		switch l[0] {
		case '#':
			if v, ok := strings.CutPrefix(l, "# branch.head "); ok {
				s.Branch = v
			}
			if v, ok := strings.CutPrefix(l, "# branch.oid "); ok && v != "(initial)" {
				s.Head = v
			}
		case '1', '2':
			n := 9
			if l[0] == '2' {
				n = 10
			}
			p := strings.SplitN(l, " ", n)
			if len(p) < n {
				continue
			}
			staged = staged || p[1][0] != '.'
			if p[1][1] != '.' {
				unstaged[p[n-1]] = true
			}
			if l[0] == '2' {
				i++ // the old path
			}
		case 'u':
			p := strings.SplitN(l, " ", 11)
			if len(p) < 11 {
				continue
			}
			f := &doc.File{Path: p[10], OldPath: p[10], Group: doc.Conflicted, Status: 'U', Conflict: p[1], Marker: 7}
			for k, name := range []string{"base", "ours", "theirs"} {
				if p[3+k] != "000000" {
					f.Versions = append(f.Versions, doc.Version{Name: name, ID: p[7+k], Mode: p[3+k]})
				}
			}
			if v, ok := r.workingVersion(f.Path); ok {
				v.Name = "working"
				f.Versions = append(f.Versions, v)
			}
			conflicts = append(conflicts, f)
		case '?':
			f := &doc.File{Path: l[2:], OldPath: l[2:], Group: doc.Untracked, Status: '?'}
			f.Versions = []doc.Version{{Name: "old"}}
			if v, ok := r.workingVersion(f.Path); ok {
				f.Versions = append(f.Versions, v)
			}
			loose = append(loose, f)
		}
	}
	r.markers(conflicts)
	var ready, edits []*doc.File
	var skip []string
	if len(conflicts) > 0 {
		skip = append(skip, "--", ".")
		for _, f := range conflicts {
			skip = append(skip, ":(exclude,literal)"+f.Path)
		}
	}
	if staged {
		cached := []string{"--cached"}
		if s.Head != "" { // the user can switch to another commit at any time
			cached = append(cached, s.Head)
		}
		var err error
		if ready, err = r.list(r.Top, doc.Staged, append(cached, skip...)...); err != nil {
			return nil, err
		}
	}
	if len(unstaged) > 0 {
		fs, err := r.list(r.Top, doc.Unstaged, skip...)
		if err != nil {
			return nil, err
		}
		for _, f := range fs {
			// git diff also names files that were touched but not changed.
			if unstaged[f.Path] || unstaged[f.OldPath] {
				edits = append(edits, f)
			}
		}
	}
	// What the user works on comes first. There can be hundreds of staged files.
	for _, fs := range [][]*doc.File{conflicts, edits, loose, ready} {
		r.newestFirst(fs)
		s.Files = append(s.Files, fs...)
	}
	return s, nil
}

// newestFirst sorts files by when they were last modified. Those that are gone
// come last. git does not record when a file was staged.
func (r *Repo) newestFirst(fs []*doc.File) {
	for _, f := range fs {
		if (f.Group == doc.Staged || f.Group == doc.Unstaged) && !f.New().Exists() {
			continue // another file may be at its path now
		}
		if i, err := os.Lstat(r.Working(f.Path)); err == nil {
			f.Edited = i.ModTime()
		}
	}
	slices.SortStableFunc(fs, func(x, y *doc.File) int { return y.Edited.Compare(x.Edited) })
}

func (r *Repo) workingVersion(path string) (doc.Version, bool) {
	i, err := os.Lstat(r.Working(path))
	if err != nil {
		return doc.Version{}, false
	}
	v := doc.Version{Name: "new", Mode: "100644", Size: i.Size()}
	switch {
	case i.Mode()&os.ModeSymlink != 0:
		v.Mode = "120000"
	case i.IsDir():
		v.Mode, v.Size = "160000", 0
	case i.Mode()&0o111 != 0:
		v.Mode = "100755"
	}
	return v, true
}

// markers reads the length of conflict markers, which attributes can change.
func (r *Repo) markers(fs []*doc.File) {
	if len(fs) == 0 {
		return
	}
	var in strings.Builder
	for _, f := range fs {
		in.WriteString(f.Path + "\x00")
	}
	out, err := r.gitIn(in.String(), "check-attr", "-z", "--stdin", "conflict-marker-size")
	if err != nil {
		return
	}
	t := strings.Split(string(out), "\x00")
	for i := range fs {
		if i*3+2 < len(t) {
			if n, err := strconv.Atoi(t[i*3+2]); err == nil && n > 0 {
				fs[i].Marker = n
			}
		}
	}
}

// Common options for every diff. They override the user's settings wherever
// those would change the form of the output or start a program.
func diffArgs(more ...string) []string {
	return append([]string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-relative",
		"--submodule=short", "--src-prefix=a/", "--dst-prefix=b/"}, more...)
}

func listArgs() []string { return diffArgs("--raw", "--numstat", "-z", "-M", "--no-abbrev") }

// list reads names, kinds, line counts and sizes in one git command.
func (r *Repo) list(dir string, g doc.Group, args ...string) ([]*doc.File, error) {
	out, err := r.gitAt(dir, "", append(listArgs(), args...)...)
	if err != nil {
		return nil, err
	}
	var fs []*doc.File
	by := map[string]*doc.File{}
	t := strings.Split(string(out), "\x00")
	for i := 0; i < len(t); i++ {
		if strings.HasPrefix(t[i], ":") {
			m := strings.Fields(t[i][1:])
			if len(m) < 5 || i+1 >= len(t) {
				return nil, errors.New("git diff: unexpected output")
			}
			i++
			f := &doc.File{Path: t[i], OldPath: t[i], Group: g, Status: m[4][0], Order: len(fs)}
			if (f.Status == 'R' || f.Status == 'C') && i+1 < len(t) {
				i++
				f.Path = t[i]
			}
			id := func(s string) string {
				if strings.Trim(s, "0") == "" {
					return ""
				}
				return s
			}
			f.Versions = []doc.Version{{Name: "old", ID: id(m[2]), Mode: mode(m[0])}, {Name: "new", ID: id(m[3]), Mode: mode(m[1])}}
			fs = append(fs, f)
			by[f.Path] = f
			continue
		}
		m := strings.SplitN(t[i], "\t", 3)
		if len(m) < 3 {
			continue
		}
		if m[2] == "" && i+2 < len(t) {
			m[2] = t[i+2]
			i += 2
		}
		if f := by[m[2]]; f != nil {
			f.Binary, f.Counted = m[0] == "-", true
			f.Added, _ = strconv.Atoi(m[0])
			f.Removed, _ = strconv.Atoi(m[1])
		}
	}
	r.sizes(fs)
	return fs, nil
}

func mode(s string) string {
	if s == "000000" {
		return ""
	}
	return s
}

func (r *Repo) sizes(fs []*doc.File) {
	var ids strings.Builder
	var at []*doc.Version
	for _, f := range fs {
		for k := range f.Versions {
			v := &f.Versions[k]
			switch {
			case !v.Exists() || v.Mode == "160000":
			case v.ID != "":
				ids.WriteString(v.ID + "\n")
				at = append(at, v)
			default:
				if w, ok := r.workingVersion(f.Path); ok {
					v.Size = w.Size
				}
			}
		}
	}
	if len(at) == 0 {
		return
	}
	out, _ := r.gitIn(ids.String(), "cat-file", "--batch-check=%(objectsize)")
	s := bufio.NewScanner(bytes.NewReader(out))
	for i := 0; s.Scan() && i < len(at); i++ {
		at[i].Size, _ = strconv.ParseInt(s.Text(), 10, 64)
	}
}

// Commit is one commit with its changed files.
type Commit struct {
	ID, Short, Base    string
	Author, Email      string
	Date, Age, Message string
	Parents            []string
	ParentShort        string
	ParentMissing      bool // the clone is shallow and stops here
	Files              []*doc.File
}

func emptyTree(id string) string {
	if len(id) == 64 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

// Commit reads a commit and compares it with its first parent.
func (r *Repo) Commit(id string) (*Commit, error) {
	out, err := r.git("log", "-1", "--encoding=UTF-8", "--date=format-local:%a %e %b %Y, %H:%M",
		"--format=%H%x00%h%x00%P%x00%p%x00%an%x00%ae%x00%ad%x00%ar%x00%B", id, "--")
	if err != nil {
		return nil, err
	}
	p := strings.SplitN(string(out), "\x00", 9)
	if len(p) < 9 {
		return nil, errors.New("git log: unexpected output")
	}
	c := &Commit{ID: p[0], Short: p[1], Parents: strings.Fields(p[2]), Author: p[4], Email: p[5],
		Date: strings.Join(strings.Fields(p[6]), " "), Age: p[7], Message: strings.TrimSpace(p[8]), Base: emptyTree(p[0])}
	if len(c.Parents) > 0 {
		c.Base = c.Parents[0]
		c.ParentShort = strings.Fields(p[3])[0]
	} else {
		raw, err := r.git("cat-file", "commit", c.ID)
		head, _, _ := strings.Cut(string(raw), "\n\n")
		if err == nil && strings.Contains(head, "\nparent ") {
			c.ParentMissing = true
			return c, nil
		}
	}
	c.Files, err = r.at(c.ID).list(r.Top, doc.InCommit, c.Base, c.ID, "--")
	return c, err
}

// Entry is one row of the history.
type Entry struct{ ID, Short, Title, Author, Age string }

// Log lists commits that can be reached from one commit, newest first.
func (r *Repo) Log(from string, skip, n int) ([]Entry, error) {
	out, err := r.git("log", "-z", "--encoding=UTF-8", "--skip="+strconv.Itoa(skip), "-"+strconv.Itoa(n),
		"--format=%H%x1f%h%x1f%s%x1f%an%x1f%ar", from, "--")
	if err != nil {
		return nil, err
	}
	var es []Entry
	for _, l := range strings.Split(string(out), "\x00") {
		// The title comes from outside and may hold the separator itself.
		p := strings.Split(l, "\x1f")
		if k := len(p); k >= 5 {
			es = append(es, Entry{p[0], p[1], strings.Join(p[2:k-2], "\x1f"), p[k-2], p[k-1]})
		}
	}
	return es, nil
}
