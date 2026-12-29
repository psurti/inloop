package draft

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Sending is the record of a review that inloop has started on GitHub. It stays
// until inloop knows what became of it, also after a crash.
type Sending struct {
	Review  string            // its id
	Account string            // who sends it
	Texts   map[string]string // the drafts in it, by their ID
}

const record = "sending" // not .json, so it is no draft

// Begin notes that a review was started.
func (s *Store) Begin(r *Sending) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return s.write(record, b)
}

// Begun gives the record of a review with an unknown end, or nil.
func (s *Store) Begun() (*Sending, error) {
	p := filepath.Join(s.Dir, record)
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	r := &Sending{}
	if err == nil {
		err = json.Unmarshal(b, r)
	}
	if err == nil && r.Review == "" {
		err = errors.New(p + " is incomplete")
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

// End forgets the record. If the review was published, it also drops the drafts
// in it, but not those that have changed since.
func (s *Store) End(r *Sending, published bool) error {
	if published {
		ds, _ := s.List()
		for _, d := range ds {
			if t, ok := r.Texts[d.ID]; ok && t == d.Text {
				if err := s.Drop(d.ID); err != nil {
					return err // the record stays, so that they are not sent again
				}
			}
		}
	}
	err := os.Remove(filepath.Join(s.Dir, record))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	s.tidy()
	return err
}

// ErrBusy means that another inloop is sending.
var ErrBusy = errors.New("another inloop is sending comments")

// Lock keeps every other inloop from sending. The system ends it if inloop crashes.
func Lock(support string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Join(support, folder), 0o700); err != nil {
		return nil, err
	}
	return LockThere(support)
}

// LockThere is Lock for a folder that must not be made. The error is
// fs.ErrNotExist if there is no folder for comments.
func LockThere(support string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(support, folder, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = ErrBusy
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}
