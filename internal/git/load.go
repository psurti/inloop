package git

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

// Loaded is the result for one file: its text, or why there is none.
type Loaded struct {
	Text   *doc.Text
	Binary bool
	Err    error
}

var errChanged = errors.New("the file changed while it was being read. Press r to refresh")

// Load reads complete diffs. The files must share one group, in any order. For a commit or
// a comparison, base and commit name the two sides. Without a commit, base is
// compared with the working files. For staged files, base is the commit that
// they were listed against, or "" for the current one.
func (r *Repo) Load(base, commit string, fs []*doc.File) []Loaded {
	r = r.at(commit)
	res := make([]Loaded, len(fs))
	if len(fs) == 0 {
		return res
	}
	if r.Paired() {
		for i, f := range fs {
			res[i] = r.loadPair(f)
		}
		return res
	}
	switch fs[0].Group {
	case doc.Conflicted, doc.Untracked:
		for i, f := range fs {
			res[i] = r.working(f)
		}
		return res
	}
	// Renames are looked for only where the list named one. Otherwise git could
	// pair files here that it did not pair there.
	order := make([]int, len(fs)) // git answers in the order of its list
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return fs[x].Order - fs[y].Order })
	var plain, moved []int
	for _, i := range order {
		if f := fs[i]; f.Status == 'R' || f.Status == 'C' {
			moved = append(moved, i)
		} else {
			plain = append(plain, i)
		}
	}
	run := func(opt string, idx []int) error {
		a := diffArgs("-U1000000000", "--full-index", opt)
		switch fs[0].Group {
		case doc.InCommit:
			if a = append(a, base); commit != "" {
				a = append(a, commit)
			}
		case doc.Staged:
			if a = append(a, "--cached"); base != "" {
				a = append(a, base)
			}
		}
		a = append(a, "--")
		want := 0
		for _, i := range idx {
			f := fs[i]
			a = append(a, ":(literal)"+f.Path)
			if f.OldPath != f.Path {
				a = append(a, ":(literal)"+f.OldPath)
			}
			want++
			if f.Status == 'T' {
				want++
			}
		}
		out, err := r.git(a...)
		if err != nil {
			return err
		}
		ts := doc.Parse(string(out))
		if len(ts) != want {
			return errChanged
		}
		for _, i := range idx { // git keeps the list's order for part of it
			res[i].Text = ts[0]
			ts = ts[1:]
			if fs[i].Status == 'T' {
				res[i].Text = doc.Join(res[i].Text, ts[0])
				ts = ts[1:]
			}
		}
		return nil
	}
	each := func(opt string, idx []int) {
		if len(idx) == 0 || run(opt, idx) == nil {
			return
		}
		for _, i := range idx { // find the file that fails, and keep the others
			if err := run(opt, []int{i}); err != nil {
				res[i] = Loaded{Err: err}
			}
		}
	}
	each("--no-renames", plain)
	if len(moved) > 0 {
		each("-M", moved)
	}
	return res
}

// working reads a file that has no diff in git from the working folder.
func (r *Repo) working(f *doc.File) Loaded {
	p := r.Working(f.Path)
	i, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Loaded{Err: errors.New("there is no such file in the working folder")}
		}
		return Loaded{Err: err}
	}
	var s string
	switch {
	case i.Mode()&os.ModeSymlink != 0:
		if s, err = os.Readlink(p); err != nil {
			return Loaded{Err: err}
		}
	case i.IsDir():
		return Loaded{Err: errors.New("this is a separate git repository, or a folder")}
	case !i.Mode().IsRegular():
		return Loaded{Err: errors.New("this is not an ordinary file")}
	default:
		h, err := os.Open(p)
		if err != nil {
			return Loaded{Err: err}
		}
		defer h.Close()
		b, err := io.ReadAll(h)
		if err != nil {
			return Loaded{Err: err}
		}
		s = string(b)
	}
	if strings.IndexByte(s[:min(len(s), 8000)], 0) >= 0 {
		return Loaded{Binary: true}
	}
	if f.Group == doc.Conflicted {
		return Loaded{Text: doc.WithConflicts(s, f.Marker)}
	}
	return Loaded{Text: doc.Added(s)}
}
