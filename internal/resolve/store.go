package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/psurti/inloop/internal/merge"
)

// keep is how long backups and private copies stay.
const keep = 14 * 24 * time.Hour

// Store keeps drafts and backups of one working folder, outside of it.
type Store struct{ drafts, backups, edits string }

func hash(b string) string {
	h := sha256.Sum256([]byte(b))
	return hex.EncodeToString(h[:8])
}

// NewStore uses folders below dir. top is the working folder.
func NewStore(dir, top string) *Store {
	k := hash(top)
	return &Store{filepath.Join(dir, "drafts", k), filepath.Join(dir, "backups", k), filepath.Join(dir, "edits", k)}
}

// Backups is the folder that holds the backups.
func (s *Store) Backups() string { return s.backups }

// put writes a file that only the user can read, completely or not at all.
func put(path string, b []byte) error {
	d := filepath.Dir(path)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	return replace(d, path, b, 0o600, nil)
}

// replace writes a temporary file in dir and renames it. last is checked just
// before the rename.
func replace(dir, path string, b []byte, perm fs.FileMode, last func() error) (err error) {
	t, err := os.CreateTemp(dir, ".inloop-*")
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
		err = t.Chmod(perm)
	}
	if err == nil {
		err = t.Sync()
	}
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	step("written")
	if last != nil {
		if err = last(); err != nil {
			return err
		}
	}
	return os.Rename(t.Name(), path)
}

// backup saves bytes that inloop is about to replace.
func (s *Store) backup(path string, b []byte) (string, error) {
	p := filepath.Join(s.backups, time.Now().Format("2006-01-02")+" "+hash(path+"\x00"+string(b))+" "+filepath.Base(path))
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	return p, put(p, b)
}

// Copy makes a private copy for the user's editor.
func (s *Store) Copy(path, text string) (string, error) {
	if err := os.MkdirAll(s.edits, 0o700); err != nil {
		return "", err
	}
	d, err := os.MkdirTemp(s.edits, "")
	if err != nil {
		return "", err
	}
	p := filepath.Join(d, filepath.Base(path))
	return p, os.WriteFile(p, []byte(text), 0o600)
}

// Forget removes a private copy.
func (s *Store) Forget(p string) {
	if d := filepath.Dir(p); filepath.Dir(d) == s.edits {
		os.Remove(p)
		os.Remove(d)
	}
}

// Sweep deletes what is older than 14 days, for every working folder, and what
// an interrupted write left in git's own folder.
func (s *Store) Sweep(gitDir string) {
	left, _ := filepath.Glob(filepath.Join(gitDir, ".inloop-*"))
	older, _ := filepath.Glob(filepath.Join(gitDir, ".zm-*")) // from when inloop was called zm
	left = append(left, older...)
	for _, p := range left {
		if i, err := os.Lstat(p); err == nil && time.Since(i.ModTime()) > time.Hour {
			os.Remove(p)
		}
	}
	for _, d := range []string{filepath.Dir(s.backups), filepath.Dir(s.edits)} {
		var dirs []string
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				if p != d {
					dirs = append(dirs, p)
				}
				return nil
			}
			if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > keep {
				os.Remove(p)
			}
			return nil
		})
		for i := len(dirs) - 1; i >= 0; i-- {
			os.Remove(dirs[i]) // only works if it is empty
		}
	}
}

// Draft holds decisions that are not saved yet.
type Draft struct {
	Path   string
	Record string // git's record of the conflict
	File   string // fingerprint of the working file
	Time   time.Time
	Start  string
	Steps  []merge.Step
}

func (s *Store) draft(path string) string { return filepath.Join(s.drafts, hash(path)+".json") }

func (s *Store) read(path string) *Draft {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	d := &Draft{}
	if json.Unmarshal(b, d) != nil || d.Path == "" {
		return nil
	}
	return d
}

func encode(d Draft) ([]byte, error) { return json.Marshal(d) }

// Drafts lists the unsaved decisions of this working folder, newest first.
func (s *Store) Drafts() (ds []*Draft) {
	es, _ := os.ReadDir(s.drafts)
	for _, e := range es {
		if d := s.read(filepath.Join(s.drafts, e.Name())); d != nil {
			ds = append(ds, d)
		}
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i].Time.After(ds[j].Time) })
	return
}

// Drop forgets the draft of a file.
func (s *Store) Drop(path string) error {
	if err := os.Remove(s.draft(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Export writes the result of a draft that no longer fits to a file of its
// own, and forgets the draft.
func (s *Store) Export(d *Draft) (string, error) {
	x, err := merge.Replay(d.Start, merge.Info{Marker: 7}, d.Steps)
	text := d.Start
	if err == nil {
		text = x.Text()
	} else { // the last complete text is better than nothing
		for _, t := range d.Steps {
			if t.Text != "" {
				text = t.Text
			}
		}
	}
	p := filepath.Join(s.backups, time.Now().Format("2006-01-02")+" "+hash(text)+" unsaved "+filepath.Base(d.Path))
	if err := put(p, []byte(text)); err != nil {
		return "", err
	}
	return p, s.Drop(d.Path)
}
