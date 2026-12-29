// Package resolve opens conflicted files and writes their results. It is the
// only part of inloop that changes a repository: one file, and its index entry.
package resolve

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/merge"
)

// Kind says how a conflict can be resolved.
type Kind uint8

const (
	Lines Kind = iota // conflict by conflict
	Whole             // one complete version, or no file
	Shell             // inloop only explains it
)

// Option is a choice for a whole file.
type Option struct {
	Text   string
	Delete bool
	stored *doc.Version // nil: the working file as it is
}

// File is an open conflicted file.
type File struct {
	Path    string
	Kind    Kind
	Name    [2]string // the left and the right side
	Session *merge.Session
	Options [3]*Option // left, right, and the file as it is
	Facts   []string
	Fresh   string // git's own conflicts, for starting again
	NoFresh string // why starting again is not possible
	Stash   bool
	Backup  string // the last backup

	repo   *git.Repo
	store  *Store
	record string
	bytes  []byte // the working file as inloop last read or wrote it
	exists bool
	mine   bool // inloop wrote these bytes
}

var (
	// ErrGone means that git no longer records a conflict for the file.
	ErrGone = errors.New("git records no conflict for this file")
	// ErrOutside means that something changed outside inloop. Nothing was written.
	ErrOutside = errors.New("changed outside inloop")
	// ErrNotStaged means that the file was written, but git could not stage it.
	ErrNotStaged = errors.New("the file is written, but not staged")
)

// step is replaced by tests that stop inloop halfway.
var step = func(string) {}

func pointer(b []byte) bool {
	return bytes.HasPrefix(b, []byte("version https://git-lfs.github.com/spec/"))
}

func binary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 }

// Open reads a conflicted file and git's record of it.
func Open(repo *git.Repo, store *Store, path string) (*File, error) {
	record, err := repo.Record(path)
	if err != nil {
		return nil, err
	}
	c, err := repo.Unmerged(path)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, ErrGone
	}
	f := &File{Path: path, repo: repo, store: store, record: record}
	f.Name[0], f.Name[1] = repo.Sides()
	base, ours, theirs := &c.Stored[0], &c.Stored[1], &c.Stored[2]
	n := 0
	for _, v := range c.Stored {
		if v.Exists() {
			n++
		}
		if v.Mode == "120000" || v.Mode == "160000" {
			f.Kind = Shell
		}
	}
	if f.Kind == Shell || n == 1 {
		f.Kind = Shell
		f.names("", "")
		f.explain(c, n)
		return f, nil
	}
	if f.bytes, f.exists, err = f.working(); err != nil {
		return nil, err
	}
	if !ours.Exists() || !theirs.Exists() {
		f.names("", "")
		return f, f.deleted(base, ours, theirs)
	}
	var v [3][]byte
	whole := c.Whole
	for i := range c.Stored {
		if !c.Stored[i].Exists() {
			continue
		}
		raw, err := repo.Raw(c.Stored[i].ID)
		if err != nil {
			return nil, err
		}
		if pointer(raw) {
			f.Facts = []string{"This file is stored with Git LFS. Choose one complete version"}
			whole = true
		} else if binary(raw) {
			f.Facts = []string{"This is a binary file. Choose one complete version"}
			whole = true
		}
	}
	if !whole {
		for i := range c.Stored {
			if c.Stored[i].Exists() {
				if v[i], err = repo.Filtered(c.Stored[i].ID, path); err != nil {
					return nil, err
				}
			}
		}
	}
	switch {
	case whole && f.Facts == nil:
		f.Facts = []string{"git's settings say that the lines of this file must not be merged. Choose one complete version"}
	case !whole && !f.exists:
		f.Facts, whole = []string{"The working file is missing. Choose one complete version"}, true
	case !whole && (binary(f.bytes) || !utf8.Valid(f.bytes)):
		f.Facts, whole = []string{"This file is not UTF-8 text. Choose one complete version"}, true
	}
	if whole {
		f.Kind = Whole
		f.names("", "")
		for i, x := range []*doc.Version{ours, theirs} {
			f.Options[i] = &Option{Text: "Keep the complete version of " + f.Name[i], stored: x}
		}
		if f.exists && len(merge.Conflicts(string(f.bytes), c.Marker)) == 0 {
			same := false
			for _, x := range []*doc.Version{ours, theirs} {
				b, err := repo.Filtered(x.ID, path)
				same = same || err == nil && bytes.Equal(b, f.bytes)
			}
			if !same {
				f.Options[2] = &Option{Text: "Keep the file as it is now"}
			}
		}
		return f, nil
	}
	info := merge.Info{Marker: c.Marker, Side: [2]string{string(v[1]), string(v[2])}, Orig: string(v[0])}
	info.Divider = max(merge.Dividers(info.Side[0], c.Marker), merge.Dividers(info.Side[1], c.Marker))
	if !base.Exists() {
		info.NoOrig = "Both sides added this file, so there is no original text"
	}
	text := string(f.bytes)
	l, r := f.labels(text, c.Marker)
	f.Stash = r == "Stashed changes"
	f.names(l, r)
	for i, style := range []string{"", "--zdiff3", "--diff3"} {
		out, err := repo.MergeFile(v, c.Marker, style, f.Name[0], f.Name[1])
		if err != nil {
			f.NoFresh = "git could not merge the stored versions again: " + err.Error()
			break
		}
		if i == 0 {
			f.Fresh = string(out)
		}
		info.Known = append(info.Known, merge.Conflicts(string(out), c.Marker)...)
	}
	f.Session = merge.New(text, info)
	return f, nil
}

func (f *File) labels(text string, marker int) (string, string) {
	for _, p := range merge.New(text, merge.Info{Marker: marker}).Parts() {
		if p.C != nil {
			return p.C.Labels[0], p.C.Labels[1]
		}
	}
	return "", ""
}

// names fills in what git's record does not say.
func (f *File) names(left, right string) {
	for i, l := range []string{left, right} {
		if f.Name[i] == "" {
			f.Name[i] = l
		}
		if f.Name[i] == "" {
			f.Name[i] = []string{"left version", "right version"}[i]
		}
	}
}

func (f *File) deleted(base, ours, theirs *doc.Version) error {
	f.Kind = Whole
	left, gone := ours, 1
	if !ours.Exists() {
		left, gone = theirs, 0
	}
	if !base.Exists() {
		f.Kind = Shell
		f.Facts = []string{"git records only one version of this file. Resolve it in the shell"}
		return nil
	}
	word, fact := "edited file", "changed it"
	if left.ID == base.ID {
		word, fact = "file", "kept it"
	}
	x := &Option{Text: "Keep the " + word + " (" + f.Name[1-gone] + ")"}
	if !f.exists {
		x.stored = left
	}
	f.Options[1-gone] = x
	f.Options[gone] = &Option{Text: "Delete the file (" + f.Name[gone] + ")", Delete: true}
	f.Facts = []string{f.Name[gone] + " deleted this file, and " + f.Name[1-gone] + " " + fact}
	return nil
}

func (f *File) explain(c *git.Conflict, n int) {
	kind := ""
	for i, v := range c.Stored {
		who := []string{"original", f.Name[0], f.Name[1]}[i]
		switch v.Mode {
		case "120000":
			kind = "This is a symbolic link"
			if b, err := f.repo.Raw(v.ID); err == nil {
				f.Facts = append(f.Facts, "Target in "+who+": "+string(b))
			}
		case "160000":
			kind = "This is a submodule"
			f.Facts = append(f.Facts, "Commit in "+who+": "+v.ID)
		}
	}
	if kind == "" && n == 1 {
		kind = "git records only one version of this path, for example because the two sides renamed a file differently, or one has a folder with this name"
	}
	f.Facts = append([]string{kind + ". inloop cannot resolve it", "Resolve it in the shell. git status shows the paths"}, f.Facts...)
}

// working reads the file that is about to be replaced.
func (f *File) working() ([]byte, bool, error) {
	p := f.repo.Working(f.Path)
	if d, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil && d != filepath.Dir(p) {
		return nil, false, errors.New("the folder of this file is a symbolic link")
	}
	i, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !i.Mode().IsRegular() {
		return nil, false, errors.New("the working file is not an ordinary file, so inloop does not write it")
	}
	b, err := os.ReadFile(p)
	return b, true, err
}

func (f *File) same() error {
	b, ok, err := f.working()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrOutside, err)
	}
	if ok != f.exists || !bytes.Equal(b, f.bytes) {
		return fmt.Errorf("%w: another program changed the file", ErrOutside)
	}
	return nil
}

// Check tells whether the file, git's record or the operation changed since inloop
// read them.
func (f *File) Check() error {
	r, err := f.repo.Record(f.Path)
	if err != nil {
		return err
	}
	if r != f.record {
		if c, err := f.repo.Unmerged(f.Path); err == nil && c == nil {
			return fmt.Errorf("%w: the conflict has ended", ErrOutside)
		}
		return fmt.Errorf("%w: git's record of the conflict changed", ErrOutside)
	}
	return f.same()
}

// write puts b in the working file. The checks come first and last.
func (f *File) write(b []byte, mode string) error {
	if err := f.Check(); err != nil {
		return err
	}
	step("checked")
	p := f.repo.Working(f.Path)
	perm := fs.FileMode(0o644)
	if i, err := os.Stat(p); err == nil {
		perm = i.Mode().Perm()
	}
	switch mode {
	case "100755":
		perm |= perm >> 2 & 0o111
	case "100644":
		perm &^= 0o111
	}
	if f.exists && bytes.Equal(b, f.bytes) && mode == "" {
		return nil
	}
	if f.exists && !f.mine {
		var err error
		if f.Backup, err = f.store.backup(f.Path, f.bytes); err != nil {
			return fmt.Errorf("the file was not changed, because its backup could not be saved: %w", err)
		}
	}
	step("backed up")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// git's own folder keeps an interrupted write out of the working folder.
	err := replace(f.repo.Dir, p, b, perm, f.same)
	var link *os.LinkError
	if errors.As(err, &link) { // it is on another disk
		err = replace(filepath.Dir(p), p, b, perm, f.same)
	}
	if err != nil {
		return err
	}
	f.bytes, f.exists, f.mine = b, true, true
	step("renamed")
	return nil
}

// Save writes the result and leaves the conflict recorded.
func (f *File) Save() error {
	if err := f.write([]byte(f.Session.Text()), ""); err != nil {
		return err
	}
	f.Session.Saved()
	return f.store.Drop(f.Path)
}

// Resolve writes the result, or the chosen option, and stages it.
func (f *File) Resolve(choice int) error {
	var o *Option
	switch f.Kind {
	case Lines:
		if n := f.Session.Open(); n > 0 {
			return fmt.Errorf("%d undecided", n)
		}
		if err := f.write([]byte(f.Session.Text()), ""); err != nil {
			return err
		}
	case Whole:
		if choice < 0 || choice >= len(f.Options) || f.Options[choice] == nil {
			return errors.New("choose a version first")
		}
		o = f.Options[choice]
		if o.Delete || o.stored == nil {
			if err := f.Check(); err != nil {
				return err
			}
			break
		}
		b, err := f.repo.Filtered(o.stored.ID, f.Path)
		if err != nil {
			return err
		}
		if err := f.write(b, o.stored.Mode); err != nil {
			return err
		}
	default:
		return errors.New("inloop cannot resolve this conflict")
	}
	if o != nil && o.Delete {
		if f.exists && !f.mine {
			var err error
			if f.Backup, err = f.store.backup(f.Path, f.bytes); err != nil {
				return fmt.Errorf("the file was not deleted, because its backup could not be saved: %w", err)
			}
		}
		if err := f.repo.Remove(f.Path); err != nil {
			return err
		}
		return f.repo.CheckStaged(f.Path, false)
	}
	if err := f.repo.Stage(f.Path); err != nil {
		return fmt.Errorf("%w: %v", ErrNotStaged, err)
	}
	step("staged")
	if err := f.repo.CheckStaged(f.Path, true); err != nil {
		return err
	}
	if err := f.same(); err != nil {
		return err
	}
	if f.Session != nil {
		f.Session.Saved()
	}
	return f.store.Drop(f.Path)
}

// SaveCopy writes the result to a file of its own, for when inloop must not write
// the working file.
func (f *File) SaveCopy() (string, error) {
	p := filepath.Join(f.store.backups, time.Now().Format("2006-01-02")+" "+hash(f.Session.Text())+" result "+filepath.Base(f.Path))
	return p, put(p, []byte(f.Session.Text()))
}

// Restart goes back to git's own conflicts, as a step that can be undone.
func (f *File) Restart() error {
	if f.NoFresh != "" {
		return errors.New(f.NoFresh)
	}
	if f.exists {
		var err error
		if f.Backup, err = f.store.backup(f.Path, f.bytes); err != nil {
			return err
		}
	}
	return f.Session.Do(merge.Step{Kind: merge.Restart, Text: f.Fresh}, true)
}

// Keep saves the unsaved decisions outside the repository, or forgets the
// draft if there are none.
func (f *File) Keep() error {
	if f.Session == nil {
		return nil
	}
	if !f.Session.Unsaved() {
		return f.store.Drop(f.Path)
	}
	d := Draft{Path: f.Path, Record: f.record, File: hash(string(f.bytes)), Time: time.Now()}
	d.Start, d.Steps = f.Session.Steps()
	b, err := encode(d)
	if err != nil {
		return err
	}
	return put(f.store.draft(f.Path), b)
}

// Draft gives unsaved decisions about this file, and whether they still fit.
func (f *File) Draft() (d *Draft, fits bool) {
	d = f.store.read(f.store.draft(f.Path))
	return d, d != nil && f.Session != nil && d.Record == f.record && d.File == hash(string(f.bytes))
}

// Restore repeats the steps of a draft.
func (f *File) Restore(d *Draft) error {
	s, err := f.Session.Again(d.Start, d.Steps)
	if err == nil {
		f.Session = s
	}
	return err
}

// Edited reads the private copy that the user's editor changed.
func (f *File) Edited(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) || binary(b) {
		return "", errors.New("the edited text is not UTF-8")
	}
	return string(b), nil
}

// Next says what remains after the last conflict.
func Next(repo *git.Repo, stash bool) string {
	if op := repo.Operation(); op != nil {
		return "No conflicts remain. The " + strings.ToLower(op.Name) + " is not finished. In the shell: " + op.Next
	}
	if stash {
		return "No conflicts remain. git kept the stash. When you no longer need it: git stash drop"
	}
	return "No conflicts remain"
}
