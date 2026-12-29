// Package draft keeps comments that the user has written and not sent. They are
// files outside of the repository. It runs no commands and sends nothing.
package draft

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Around is how many lines a block keeps before and after its own.
const Around = 3

// Draft is a new comment on lines or on a file, or a reply.
type Draft struct {
	ID           string `json:"-"` // "" until it is stored
	Pull         string // the address of the pull request
	Commit, Base string // the versions that its lines are from
	Path         string
	OnFile       bool    `json:",omitempty"` // it is about the whole file
	Thread       string  `json:",omitempty"` // what it replies to
	To           string  `json:",omitempty"` // and who wrote that
	Blocks       []Block `json:",omitempty"` // two if it goes from the old to the new text
	Text         string
	Time         time.Time
}

// Block is some lines of one side, with those around them.
type Block struct {
	Side                 int // 0 for the old text, 1 for the new
	Line                 int // the first one, counted from 1
	Lines, Before, After []string
}

// Cut takes a block from all lines of a side. from and to count from 1.
func Cut(side int, text []string, from, to int) Block {
	return Block{side, from, slices.Clone(text[from-1 : to]),
		slices.Clone(text[max(0, from-1-Around) : from-1]), slices.Clone(text[to:min(len(text), to+Around)])}
}

// First and Last give the ends of what the comment is about, as line and side.
// Lines are 0 for a file or a reply.
func (d *Draft) First() (line, side int) {
	if len(d.Blocks) == 0 {
		return 0, 1
	}
	return d.Blocks[0].Line, d.Blocks[0].Side
}

func (d *Draft) Last() (line, side int) {
	if len(d.Blocks) == 0 {
		return 0, 1
	}
	b := d.Blocks[len(d.Blocks)-1]
	return b.Line + len(b.Lines) - 1, b.Side
}

// Find gives the line where the block stands in another version of its side, or
// 0 if that is not certain. The same lines can stand in several places, or
// remain elsewhere after these were removed. So the lines before or after must
// be the same too, and only one place may be the best.
func (b *Block) Find(text []string) int {
	best, at := 0, 0
	for i := 0; i+len(b.Lines) <= len(text); i++ {
		if !slices.Equal(text[i:i+len(b.Lines)], b.Lines) {
			continue
		}
		o := Cut(b.Side, text, i+1, i+len(b.Lines))
		n := 0
		if slices.Equal(o.Before, b.Before) {
			n++
		}
		if slices.Equal(o.After, b.After) {
			n++
		}
		switch {
		case n > best:
			best, at = n, i+1
		case n == best:
			at = 0
		}
	}
	return at
}

// Store holds the drafts of one pull request.
type Store struct{ Dir string }

const folder = "comments"

// New gives the store for an address such as https://github.com/a/b/pull/1,
// below inloop's own folder.
func New(support, address string) (*Store, error) {
	if support == "" {
		return nil, errors.New("there is no folder for them")
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return nil, errors.New("the pull request has no usable address")
	}
	parts := []string{support, folder, u.Host}
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "\x00/") {
			return nil, errors.New("the pull request has no usable address")
		}
		parts = append(parts, s)
	}
	return &Store{filepath.Join(parts...)}, nil
}

// List gives the drafts, oldest first. The error is about those that cannot be
// read. The others are there all the same.
func (s *Store) List() (ds []*Draft, err error) {
	es, e := os.ReadDir(s.Dir)
	if e != nil && !errors.Is(e, fs.ErrNotExist) {
		return nil, e
	}
	for _, e := range es {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || strings.HasPrefix(id, ".") {
			continue
		}
		p := filepath.Join(s.Dir, e.Name())
		b, bad := os.ReadFile(p)
		if errors.Is(bad, fs.ErrNotExist) { // dropped meanwhile by another inloop
			continue
		}
		d := &Draft{}
		if bad == nil {
			bad = json.Unmarshal(b, d)
		}
		if bad == nil && (d.Text == "" || slices.ContainsFunc(d.Blocks, func(b Block) bool {
			return b.Line < 1 || len(b.Lines) == 0 || b.Side != 0 && b.Side != 1
		})) {
			bad = errors.New("it is incomplete")
		}
		if bad != nil {
			err = fmt.Errorf("%s: %w", p, bad)
			continue
		}
		d.ID = id
		ds = append(ds, d)
	}
	slices.SortStableFunc(ds, func(x, y *Draft) int { return x.Time.Compare(y.Time) })
	return ds, err
}

// Put stores a draft, completely or not at all. A new one gets its ID.
func (s *Store) Put(d *Draft) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	id := d.ID
	if id == "" {
		id = rand.Text()
	}
	if err = s.write(id+".json", b); err == nil {
		d.ID = id
	}
	return err
}

func (s *Store) write(name string, b []byte) (err error) {
	if err = os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(s.Dir, ".inloop-*") // only the user can read it
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(t.Name())
		}
	}()
	_, err = t.Write(b)
	if err == nil {
		err = t.Sync()
	}
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(t.Name(), filepath.Join(s.Dir, name))
}

// Drop forgets a draft.
func (s *Store) Drop(id string) error {
	if err := os.Remove(filepath.Join(s.Dir, id+".json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	s.tidy()
	return nil
}

// tidy removes the folder if nothing is left in it.
func (s *Store) tidy() { os.Remove(s.Dir) }

// Numbers gives the pull requests of a project that have drafts, or text that
// was not taken in. The project is named as in github.com/owner/name.
func Numbers(support, project string) (ns []int) {
	s, err := New(support, "https://"+project+"/pull")
	if err != nil {
		return nil
	}
	es, _ := os.ReadDir(s.Dir)
	for _, e := range es {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		one := &Store{filepath.Join(s.Dir, e.Name())}
		if fs, _ := filepath.Glob(filepath.Join(globbed(one.Dir), "*.json")); len(fs) > 0 || len(one.Left()) > 0 {
			ns = append(ns, n)
		}
	}
	slices.Sort(ns)
	return ns
}

func globbed(p string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(p)
}

// Any is true if there are drafts for some pull request. It can be true for
// folders without any.
func Any(support string) bool {
	es, _ := os.ReadDir(filepath.Join(support, folder))
	return support != "" && slices.ContainsFunc(es, fs.DirEntry.IsDir)
}
