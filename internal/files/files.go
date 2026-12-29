// Package files reads files and folders by their path, without git.
package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/psurti/inloop/internal/doc"
)

// Target is what the user named. Its folder is the real one, without links.
type Target struct {
	Path string
	Dir  bool // a folder, and not a file
	At   doc.Spot
}

var errMissing = errors.New("no such file or folder")

// Find checks that a path can be read, and gives its full form. That names what
// the system opens for the path: ".." after a link leads out of the link's
// target, so the text of the path alone cannot tell.
//
// The path can end with a place, as in "a.go:12:5". A file that really has such
// a name comes first.
func Find(path string) (Target, error) {
	t, err := find(path)
	end := len(path)
	for range 2 { // without the last number, and then without both
		if !errors.Is(err, errMissing) {
			break
		}
		if end = strings.LastIndexByte(path[:end], ':'); end <= 0 {
			break
		}
		at, bad := doc.ParseSpot(path[end+1:])
		if bad == doc.ErrNoSpot {
			continue
		}
		if t, err = find(path[:end]); err != nil {
			continue
		}
		if bad == nil && t.Dir {
			bad = errors.New("a folder has no lines")
		}
		if bad != nil {
			return Target{}, fmt.Errorf("%s: %w", path, bad)
		}
		t.At = at
	}
	return t, err
}

func find(path string) (Target, error) {
	if path == "" {
		return Target{}, errors.New("the path is empty")
	}
	fail := func(err error) (Target, error) { return Target{}, fmt.Errorf("%s: %w", path, reason(err)) }
	h, i, err := open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Target{}, fmt.Errorf("%s: %w. To compare revisions, use inloop show", path, errMissing)
	}
	if err != nil {
		return fail(err)
	}
	h.Close()
	full := path
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err == nil {
			wd, err = filepath.EvalSymlinks(wd)
		}
		if err != nil {
			return fail(err)
		}
		full = wd + "/" + path // not Join, which would shorten "link/.."
	}
	if i.IsDir() {
		full, err = filepath.EvalSymlinks(full)
		if err != nil {
			return fail(err)
		}
		return Target{Path: full, Dir: true}, nil
	}
	at := strings.LastIndexByte(full, '/')
	dir, err := filepath.EvalSymlinks(full[:at+1])
	if err != nil {
		return fail(err)
	}
	return Target{Path: filepath.Join(dir, full[at+1:])}, nil
}

// errBlocked explains macOS's protection of folders such as Downloads. macOS asks
// the user only once for each terminal.
var errBlocked = errors.New("macOS does not let this terminal read it. Allow it in System Settings > Privacy & Security > Files & Folders")

var errOther = errors.New("this is neither a file nor a folder")

// reason is an error without the path and the name of the system call.
func reason(err error) error {
	if runtime.GOOS == "darwin" && errors.Is(err, syscall.EPERM) { // ordinary permissions give EACCES
		return errBlocked
	}
	if p := (*fs.PathError)(nil); errors.As(err, &p) {
		return p.Err
	}
	return err
}

// open opens a file or a folder, and nothing else: a pipe could wait for ever.
func open(path string) (*os.File, os.FileInfo, error) {
	i, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !i.Mode().IsRegular() && !i.IsDir() {
		return nil, nil, errOther
	}
	// It could have become a pipe since. Without a writer, this does not wait.
	h, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	return h, i, err
}

// Describe says how large a file is.
func Describe(path string) (*doc.File, error) {
	i, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, reason(err)
	case i.IsDir():
		return nil, errors.New("this is a folder now")
	case !i.Mode().IsRegular():
		return nil, errOther
	}
	return &doc.File{Path: path, OldPath: path, Versions: []doc.Version{{Name: "new", Mode: "100644", Size: i.Size()}}}, nil
}

// Read gives the text of a file, or nil if it is binary.
func Read(path string) (*doc.Text, error) {
	h, i, err := open(path)
	if err != nil {
		return nil, reason(err)
	}
	defer h.Close()
	if i.IsDir() {
		return nil, errors.New("this is a folder now")
	}
	b, err := io.ReadAll(h)
	if err != nil {
		return nil, reason(err)
	}
	if slices.Contains(b[:min(len(b), 8000)], 0) {
		return nil, nil
	}
	return doc.Plain(string(b)), nil
}

// Listing is what a folder holds, in order. A link counts as what it leads to.
type Listing struct {
	Names, Dirs []string
	Broken      map[string]bool // names of links that lead nowhere
}

// List reads a folder. Hidden names are left out, except for those to keep.
func List(dir string, keep ...string) (l Listing, err error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return l, reason(err)
	}
	l.Broken = map[string]bool{}
	for _, e := range es {
		n := e.Name()
		if n[0] == '.' && !slices.Contains(keep, n) {
			continue
		}
		folder := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 {
			i, err := os.Stat(filepath.Join(dir, n))
			if folder = err == nil && i.IsDir(); err != nil {
				l.Broken[n] = true
			}
		}
		if folder {
			l.Dirs = append(l.Dirs, n)
		} else {
			l.Names = append(l.Names, n)
		}
	}
	for _, ns := range [][]string{l.Names, l.Dirs} {
		slices.SortStableFunc(ns, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	}
	return l, nil
}

// Spelling gives a name as its folder writes it. macOS also finds a file by
// its name in other capitals, or with accents stored in another way.
func Spelling(dir, name string) string {
	es, err := os.ReadDir(dir)
	if name == "" || err != nil || slices.ContainsFunc(es, func(e fs.DirEntry) bool { return e.Name() == name }) {
		return name
	}
	want, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return name
	}
	for _, e := range es {
		if i, err := e.Info(); err == nil && os.SameFile(i, want) {
			return e.Name()
		}
	}
	return name
}

// Readme finds the file that describes a folder, or "".
func Readme(names []string) string {
	for _, want := range []string{"readme.md", "readme.markdown", "readme", "readme.txt"} {
		for _, n := range names {
			if strings.ToLower(n) == want {
				return n
			}
		}
	}
	return ""
}
