package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

// pair is two files or two folders that are compared without a repository, as
// git difftool asks for. A side is "" if it has no file.
type pair struct {
	sides [2]string // full paths, without links
	name  string    // what a file is called, or "" for folders
}

// Paired is true if two paths are compared. There is no repository then, and so
// neither changes nor history.
func (r *Repo) Paired() bool { return r != nil && r.pair != nil }

// OpenPair prepares to compare two files or two folders. Either file can be
// /dev/null, which is what git gives for a file that was added or removed. The
// name is for the user, because git compares temporary files with names of their
// own. It can be "".
func OpenPair(ctx context.Context, old, now, name string) (*Repo, *Comparison, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, nil, ErrNoGit
	}
	p := &pair{}
	var folder [2]bool
	for i, w := range []string{old, now} {
		if w == os.DevNull {
			continue
		}
		s, err := os.Stat(w)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", w, cause(err))
		}
		if folder[i] = s.IsDir(); !folder[i] && !s.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("%s: this is neither a file nor a folder", w)
		}
		if p.sides[i], err = filepath.Abs(w); err == nil {
			p.sides[i], err = filepath.EvalSymlinks(p.sides[i])
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", w, cause(err))
		}
	}
	switch {
	case p.sides[0] == "" && p.sides[1] == "":
		return nil, nil, errors.New("there is nothing to compare")
	case folder[0] != folder[1]:
		return nil, nil, errors.New("a folder can be compared only with another folder")
	}
	c := &Comparison{From: old, To: now}
	if !folder[0] {
		if p.name = name; name == "" {
			if p.name = now; p.sides[1] == "" {
				p.name = old
			}
		}
	}
	if name != "" || os.Getenv("GIT_DIFFTOOL_DIRDIFF") != "" { // the paths are git's temporary ones
		c.From, c.To = "old", "new"
	}
	return &Repo{Top: "/", ctx: ctx, pair: p}, c, nil
}

// cause is an error without the path and the name of the system call.
func cause(err error) error {
	if p := (*fs.PathError)(nil); errors.As(err, &p) {
		return p.Err
	}
	return err
}

// entry is one file of a pair.
type entry struct {
	path   string // the file itself, or the link if that leads to no file
	mode   string
	size   int64
	target string // of such a link
}

// look finds out what is at a path. A link counts as the file that it leads to:
// git difftool puts links to the working files into its folder. It gives nil for
// what is neither a file nor a link.
func look(path string) (*entry, error) {
	i, err := os.Stat(path)
	if err != nil || i.IsDir() {
		l, lerr := os.Lstat(path)
		if lerr != nil {
			return nil, lerr
		}
		if l.Mode()&fs.ModeSymlink == 0 {
			return nil, err
		}
		t, err := os.Readlink(path)
		return &entry{path: path, mode: "120000", size: int64(len(t)), target: t}, err
	}
	if !i.Mode().IsRegular() {
		return nil, nil
	}
	if path, err = filepath.EvalSymlinks(path); err != nil { // git would compare the link itself
		return nil, err
	}
	e := &entry{path: path, mode: "100644", size: i.Size()}
	if i.Mode()&0o100 != 0 {
		e.mode = "100755"
	}
	return e, nil
}

// where gives the full path of a file on one side, or "".
func (p *pair) where(side int, name string) string {
	switch {
	case p.sides[side] == "" || name == "":
		return ""
	case p.name != "":
		return p.sides[side]
	}
	return filepath.Join(p.sides[side], filepath.FromSlash(name))
}

// NewFile is the file that holds the new text, for the editor. It is "" if there
// is none.
func (r *Repo) NewFile(f *doc.File) string {
	if !r.Paired() || !f.New().Exists() {
		return ""
	}
	path := r.pair.where(1, f.Path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// walk lists the files below a folder. It leaves out .git, which holds no files
// of the user.
func (r *Repo) walk(top string) (map[string]*entry, error) {
	out := map[string]*entry{}
	err := filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
		switch {
		case r.ctx.Err() != nil:
			return r.ctx.Err()
		case err != nil:
			return fmt.Errorf("%s: %w", path, cause(err))
		case path == top:
			return nil
		case d.Name() == ".git" && d.IsDir():
			return filepath.SkipDir
		case d.Name() == ".git" || d.IsDir():
			return nil
		}
		e, err := look(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, cause(err))
		}
		if e != nil {
			name, err := filepath.Rel(top, path)
			if err != nil {
				return err
			}
			out[filepath.ToSlash(name)] = e
		}
		return nil
	})
	return out, err
}

// alike tells whether two files have the same content.
func alike(a, b *entry) (bool, error) {
	link := a.mode == "120000"
	if a.size != b.size || link != (b.mode == "120000") {
		return false, nil
	}
	if link {
		return a.target == b.target, nil
	}
	f, err := os.Open(a.path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	g, err := os.Open(b.path)
	if err != nil {
		return false, err
	}
	defer g.Close()
	x, y := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, err := io.ReadFull(f, x)
		m, err2 := io.ReadFull(g, y)
		if !bytes.Equal(x[:n], y[:m]) {
			return false, nil
		}
		for _, e := range []error{err, err2} {
			if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
				return false, e
			}
		}
		if err != nil || err2 != nil {
			return true, nil
		}
	}
}

// comparePair lists the files that differ. A file with the same content under
// another name counts as renamed.
func (r *Repo) comparePair(c *Comparison) error {
	p := r.pair
	var in [2]map[string]*entry
	for i, side := range p.sides {
		var err error
		switch {
		case side == "":
		case p.name == "":
			in[i], err = r.walk(side)
		default:
			var e *entry
			if e, err = look(side); err != nil {
				err = fmt.Errorf("%s: %w", side, cause(err))
			} else if e != nil {
				in[i] = map[string]*entry{p.name: e}
				e.mode = "100644" // git's temporary files do not have the mode of the real ones
			}
		}
		if err != nil {
			return err
		}
	}
	file := func(status byte, path, before string, o, n *entry) *doc.File {
		f := &doc.File{Path: path, OldPath: before, Status: status}
		for i, e := range []*entry{o, n} {
			v := doc.Version{Name: []string{"old", "new"}[i]}
			if e != nil {
				v.Mode, v.Size = e.mode, e.size
			}
			f.Versions = append(f.Versions, v)
		}
		return f
	}
	var fs []*doc.File
	var added []string
	gone := map[int64][]string{} // by size
	for path, o := range in[0] {
		n := in[1][path]
		if n == nil {
			gone[o.size] = append(gone[o.size], path)
			continue
		}
		eq, err := alike(o, n)
		if err != nil {
			return fmt.Errorf("%s: %w", path, cause(err))
		}
		if !eq || o.mode != n.mode {
			status := byte('M')
			if (o.mode == "120000") != (n.mode == "120000") {
				status = 'T'
			}
			fs = append(fs, file(status, path, path, o, n))
		}
	}
	for path := range in[1] {
		if in[0][path] == nil {
			added = append(added, path)
		}
	}
	slices.Sort(added)
	for _, ps := range gone {
		slices.Sort(ps)
	}
	for _, path := range added {
		n := in[1][path]
		was := -1
		for i, before := range gone[n.size] {
			if n.size == 0 {
				break
			}
			eq, err := alike(in[0][before], n)
			if err != nil {
				return fmt.Errorf("%s: %w", path, cause(err))
			}
			if eq {
				was = i
				break
			}
		}
		if was < 0 {
			fs = append(fs, file('A', path, path, nil, n))
			continue
		}
		before := gone[n.size][was]
		gone[n.size] = slices.Delete(gone[n.size], was, was+1)
		fs = append(fs, file('R', path, before, in[0][before], n))
	}
	for _, ps := range gone {
		for _, path := range ps {
			fs = append(fs, file('D', path, path, in[0][path], nil))
		}
	}
	slices.SortFunc(fs, func(a, b *doc.File) int { return strings.Compare(a.Path, b.Path) })
	c.Files = fs
	return nil
}

// loadPair reads one complete diff.
func (r *Repo) loadPair(f *doc.File) Loaded {
	var at [2]string
	if f.Old().Exists() {
		at[0] = r.pair.where(0, f.OldPath)
	}
	if f.New().Exists() {
		at[1] = r.pair.where(1, f.Path)
	}
	var es [2]*entry
	for i, path := range at {
		if path == "" {
			continue
		}
		e, err := look(path)
		if err != nil {
			return Loaded{Err: cause(err)}
		}
		if e == nil {
			return Loaded{Err: errChanged}
		}
		es[i] = e
	}
	if f.Status == 'T' {
		a, b := r.diffPair(es[0], nil), r.diffPair(nil, es[1])
		switch {
		case a.Err != nil || a.Binary:
			return a
		case b.Err != nil || b.Binary:
			return b
		}
		return Loaded{Text: doc.Join(a.Text, b.Text)}
	}
	return r.diffPair(es[0], es[1])
}

func (r *Repo) diffPair(o, n *entry) Loaded {
	var b strings.Builder
	b.WriteString("diff --git a/x b/x\n")
	words := []string{os.DevNull, os.DevNull}
	link := false
	for i, e := range []*entry{o, n} {
		if e == nil {
			continue
		}
		if e.mode == "120000" {
			link = true
			continue
		}
		words[i] = e.path
		bin, err := binary(e.path)
		if err != nil {
			return Loaded{Err: cause(err)}
		}
		if bin {
			return Loaded{Binary: true}
		}
	}
	if link { // git would follow a link that leads to a folder
		part := func(e *entry, sign string) (count int, line string) {
			if e == nil {
				return 0, ""
			}
			return 1, sign + strings.ReplaceAll(e.target, "\n", "\\n") + "\n\\ No newline at end of file\n"
		}
		x, old := part(o, "-")
		y, now := part(n, "+")
		if o != nil && n != nil && o.target == n.target {
			return Loaded{Err: errChanged}
		}
		fmt.Fprintf(&b, "@@ -1,%d +1,%d @@\n%s%s", x, y, old, now)
		return Loaded{Text: doc.Parse(b.String())[0]}
	}
	// Without a repository, only the user's own settings could change the text.
	c := r.command(append([]string{"-c", "core.autocrlf=false"}, diffArgs("--no-index", "--text", "--no-renames", "-U1000000000", "--", words[0], words[1])...)...)
	var e bytes.Buffer
	c.Stderr = &e
	out, err := c.Output()
	if x := (*exec.ExitError)(nil); err != nil && !(errors.As(err, &x) && x.ExitCode() == 1) { // 1 says that they differ
		if m := strings.TrimSpace(e.String()); m != "" {
			err = errors.New(m)
		}
		return Loaded{Err: err}
	}
	ts := doc.Parse(string(out))
	switch len(ts) {
	case 0: // only the name or the permission differs
		return Loaded{Text: doc.Parse(b.String())[0]}
	case 1:
		return Loaded{Text: ts[0]}
	}
	return Loaded{Err: errChanged}
}

func binary(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	b := make([]byte, 8000)
	n, err := io.ReadFull(f, b)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, err
	}
	return bytes.IndexByte(b[:n], 0) >= 0, nil
}
