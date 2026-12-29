package draft

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Writing is a file for the user's editor. Each editor gets its own. A record
// beside it says what the text is about, so that it is found again if inloop did
// not take it in.
type Writing struct {
	Path  string
	Draft Draft // with the text that inloop knows already
	lock  *os.File
}

const (
	writing = "writing"
	about   = "about.json"
)

// kept is how long a file stays that has nothing new in it. Its window can
// still be open.
const kept = 24 * time.Hour

type aboutWriting struct {
	ID    string // of the draft, which does not store it itself
	Draft Draft
}

// Open gives a file with the text of a draft. If text for the same place was
// not taken in, it gives that, with what it was about.
func (s *Store) Open(d Draft, same func(*Draft) bool) (*Writing, error) {
	var found *Writing
	for _, w := range s.writings() {
		text, err := Written(w.Path)
		unread := err == nil && text != "" && text != w.Draft.Text
		again := err == nil && text == w.Draft.Text && w.Draft.ID == d.ID && w.Draft.Text == d.Text
		switch {
		case found == nil && (unread || again) && same(&w.Draft):
			if again {
				w.Draft = d
			}
			found = w
			continue
		case !unread && old(w.Path):
			s.Forget(w)
		}
		w.Close()
	}
	if found != nil {
		return found, nil
	}
	dir := filepath.Join(s.Dir, writing, rand.Text())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	w := &Writing{Path: filepath.Join(dir, "comment.md"), Draft: d}
	text := d.Text
	if text != "" {
		text += "\n"
	}
	err := os.WriteFile(w.Path, []byte(text), 0o600)
	if err == nil && !w.hold() {
		err = errors.New("its file cannot be locked")
	}
	if err == nil {
		err = s.Keep(w)
	}
	if err != nil {
		s.Forget(w)
		return nil, err
	}
	return w, nil
}

// writings gives the files that no inloop waits for. The caller closes them.
func (s *Store) writings() (ws []*Writing) {
	es, _ := os.ReadDir(filepath.Join(s.Dir, writing))
	for _, e := range es {
		w := &Writing{Path: filepath.Join(s.Dir, writing, e.Name(), "comment.md")}
		if !w.hold() {
			continue
		}
		var a aboutWriting
		b, err := os.ReadFile(filepath.Join(filepath.Dir(w.Path), about))
		if err != nil || json.Unmarshal(b, &a) != nil {
			w.Close()
			continue
		}
		w.Draft = a.Draft
		w.Draft.ID = a.ID
		ws = append(ws, w)
	}
	return ws
}

// Left gives what the user wrote and inloop did not take in.
func (s *Store) Left() (ws []*Writing) {
	for _, w := range s.writings() {
		if text, err := Written(w.Path); err == nil && text != "" && text != w.Draft.Text {
			ws = append(ws, w)
		}
		w.Close()
	}
	return ws
}

// Keep notes what inloop has taken in from a file that stays.
func (s *Store) Keep(w *Writing) error {
	b, err := json.Marshal(aboutWriting{w.Draft.ID, w.Draft})
	if err != nil {
		return err
	}
	return s.write(filepath.Join(writing, filepath.Base(filepath.Dir(w.Path)), about), b)
}

// Forget removes a file that Open gave.
func (s *Store) Forget(w *Writing) {
	os.RemoveAll(filepath.Dir(w.Path)) // editors leave copies beside it
	os.Remove(filepath.Join(s.Dir, writing))
	s.tidy()
	w.Close()
}

// Unchanged is true if a draft is stored as it was read. Another inloop can have
// changed its text or its lines, dropped it or sent it since.
func (s *Store) Unchanged(d *Draft) (bool, error) {
	ds, err := s.List()
	for _, o := range ds {
		if o.ID == d.ID {
			return o.Same(d), nil
		}
	}
	return false, err
}

// Same is true for the same version of a draft. Each one has its own time.
func (d *Draft) Same(o *Draft) bool {
	return d.ID == o.ID && d.Text == o.Text && d.Time.Equal(o.Time)
}

// hold keeps every other inloop from giving the file to an editor.
func (w *Writing) hold() bool {
	f, err := os.OpenFile(filepath.Join(filepath.Dir(w.Path), "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return false
	}
	w.lock = f
	return true
}

// Close lets others have the file.
func (w *Writing) Close() {
	if w.lock != nil {
		w.lock.Close()
		w.lock = nil
	}
}

func old(path string) bool {
	i, err := os.Stat(path)
	return err == nil && time.Since(i.ModTime()) > kept
}

// Written reads what the user wrote, without empty lines at its ends.
func Written(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(strings.ReplaceAll(strings.ToValidUTF8(string(b), "\uFFFD"), "\r\n", "\n"), " \t\r\n")
	for { // the indentation of the first line has a meaning
		first, rest, more := strings.Cut(s, "\n")
		if !more || strings.TrimSpace(first) != "" {
			return s, nil
		}
		s = rest
	}
}
