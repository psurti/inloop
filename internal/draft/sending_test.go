package draft

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSending(t *testing.T) {
	s, dir := store(t)
	if r, err := s.Begun(); r != nil || err != nil {
		t.Fatal(r, err)
	}
	one, two, three := &Draft{Text: "one", Time: time.Now()}, &Draft{Text: "two", Time: time.Now()}, &Draft{Text: "three", Time: time.Now()}
	for _, d := range []*Draft{one, two, three} {
		if err := s.Put(d); err != nil {
			t.Fatal(err)
		}
	}
	r := &Sending{Review: "R", Account: "me", Texts: map[string]string{one.ID: "one", two.ID: "two"}}
	if err := s.Begin(r); err != nil {
		t.Fatal(err)
	}
	if ds, err := s.List(); len(ds) != 3 || err != nil {
		t.Fatal("the record counts as a draft", ds, err)
	}
	got, err := s.Begun()
	if err != nil || got.Review != "R" || got.Account != "me" || len(got.Texts) != 2 {
		t.Fatal(got, err)
	}
	if err := s.End(got, false); err != nil {
		t.Fatal(err)
	}
	if ds, _ := s.List(); len(ds) != 3 {
		t.Fatal("drops what was not sent")
	}
	s.Begin(r)
	two.Text = "changed since"
	s.Put(two)
	if err := s.End(r, true); err != nil {
		t.Fatal(err)
	}
	if ds, _ := s.List(); len(ds) != 2 || ds[0].Text == "one" || ds[1].Text == "one" {
		t.Errorf("%+v", ds)
	}
	if r, err := s.Begun(); r != nil || err != nil {
		t.Error("the record stays", r, err)
	}

	// A damaged record must not count as none: the comments may be sent.
	for _, text := range []string{"", "{", "{}"} {
		os.WriteFile(filepath.Join(s.Dir, record), []byte(text), 0o600)
		if r, err := s.Begun(); r != nil || err == nil {
			t.Errorf("%q gives %v, %v", text, r, err)
		}
	}

	unlock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
	unlock()
	if unlock, err = Lock(dir); err != nil {
		t.Fatal(err)
	}
	unlock()
	if Any(t.TempDir()) {
		t.Error("drafts in an empty folder")
	}
}
