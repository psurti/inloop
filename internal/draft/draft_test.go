package draft

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const address = "https://github.com/acme/app/pull/12"

func store(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := New(dir, address)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestStore(t *testing.T) {
	s, dir := store(t)
	if ds, err := s.List(); err != nil || ds != nil {
		t.Fatal(ds, err)
	}
	now := time.Now().Round(0)
	b := &Draft{Pull: address, Path: "b.go", Text: "second", Time: now.Add(time.Second), OnFile: true}
	a := &Draft{Pull: address, Path: "a.go", Text: "first", Time: now, Blocks: []Block{Cut(1, []string{"x", "y", "z"}, 2, 3)}}
	for _, d := range []*Draft{b, a} {
		if err := s.Put(d); err != nil || d.ID == "" {
			t.Fatal(err)
		}
	}
	other, _ := New(dir, address) // as another inloop sees it
	ds, err := other.List()
	if err != nil || len(ds) != 2 || !reflect.DeepEqual(ds[0].Blocks, a.Blocks) || ds[1].Text != "second" || ds[0].ID != a.ID {
		t.Fatalf("%+v %v", ds, err)
	}
	a.Text = "changed"
	if err := s.Put(a); err != nil {
		t.Fatal(err)
	}
	if ds, _ := s.List(); len(ds) != 2 || ds[0].Text != "changed" {
		t.Errorf("%+v", ds)
	}
	p := filepath.Join(s.Dir, a.ID+".json")
	if i, err := os.Stat(p); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	if i, err := os.Stat(s.Dir); err != nil || i.Mode().Perm() != 0o700 {
		t.Error(i, err)
	}
	if ns := Numbers(dir, "github.com/acme/app"); !slices.Equal(ns, []int{12}) || !Any(dir) {
		t.Error(ns)
	}

	// One that cannot be read is named, and does not hide the others.
	bad := filepath.Join(s.Dir, "bad.json")
	os.WriteFile(bad, []byte("{"), 0o600)
	if ds, err := s.List(); len(ds) != 2 || err == nil || !strings.Contains(err.Error(), bad) {
		t.Error(ds, err)
	}
	os.WriteFile(bad, []byte(`{"Text":"x","Blocks":[{"Side":3,"Line":1,"Lines":["a"]}]}`), 0o600)
	if ds, err := s.List(); len(ds) != 2 || err == nil {
		t.Error(ds, err)
	}
	os.Remove(bad)

	for _, id := range []string{a.ID, b.ID, "never was"} {
		if err := s.Drop(id); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) || len(Numbers(dir, "github.com/acme/app")) > 0 {
		t.Error("an empty folder stays")
	}
}

func TestAddresses(t *testing.T) {
	for _, s := range []string{"", "x", "https://github.com/../../../pull/1", "https://github.com/a%2fb/c/pull/1/../..", "https://github.com/a/b/pull/%00"} {
		if st, err := New("/support", s); err == nil {
			t.Errorf("%q gives %s", s, st.Dir)
		}
	}
	if _, err := New("", address); err == nil {
		t.Error("a store without a folder")
	}
}

func TestWriting(t *testing.T) {
	s, dir := store(t)
	any := func(*Draft) bool { return true }
	open := func(d Draft, same func(*Draft) bool) (*Writing, string) {
		t.Helper()
		w, err := s.Open(d, same)
		if err != nil || filepath.Base(w.Path) != "comment.md" {
			t.Fatal(w, err)
		}
		text, err := Written(w.Path)
		if err != nil {
			t.Fatal(err)
		}
		return w, text
	}
	d := Draft{Commit: "c", Path: "a.go", Blocks: []Block{Cut(1, []string{"x", "y"}, 2, 2)}}
	w, _ := open(d, any)
	for in, want := range map[string]string{"": "", " \n\t\n": "", "\n\n  code\r\ntext \n\n": "  code\ntext", "a\xffb": "a\uFFFDb"} {
		os.WriteFile(w.Path, []byte(in), 0o600)
		if got, err := Written(w.Path); err != nil || got != want {
			t.Errorf("%q gives %q, %v", in, got, err)
		}
	}
	os.WriteFile(w.Path, []byte("left"), 0o600)
	// While an editor has it, nobody else gets it.
	if x, text := open(d, any); x.Path == w.Path || text != "" || len(s.Left()) > 0 {
		t.Error("two editors with one file")
	} else {
		s.Forget(x)
	}
	w.Close()
	// Then it is found again, with what it was about, but not for another place.
	if x, text := open(d, func(*Draft) bool { return false }); x.Path == w.Path || text != "" {
		t.Error("the same file for another place")
	} else {
		s.Forget(x)
	}
	if ws := s.Left(); len(ws) != 1 || ws[0].Path != w.Path || !slices.Equal(Numbers(dir, "github.com/acme/app"), []int{12}) {
		t.Errorf("%+v", ws)
	}
	w, text := open(Draft{Commit: "later"}, any)
	if text != "left" || w.Draft.Commit != "c" || !reflect.DeepEqual(w.Draft.Blocks, d.Blocks) {
		t.Errorf("%q, %+v", text, w.Draft)
	}

	// What was taken in is not left, and goes after a day.
	w.Draft.ID, w.Draft.Text = "1", "left"
	if err := s.Keep(w); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if ws := s.Left(); len(ws) > 0 {
		t.Errorf("%+v", ws)
	}
	d.ID, d.Text = "1", "left"
	x, _ := open(d, any)
	if x.Path != w.Path {
		t.Error("another file, although its window can still be open")
	}
	x.Close()
	d.ID, d.Text = "2", "stored"
	x, text = open(d, any)
	if _, err := os.Stat(w.Path); text != "stored" || x.Path == w.Path || err != nil {
		t.Errorf("%q", text)
	}
	s.Forget(x)
	was := time.Now().Add(-2 * kept)
	os.Chtimes(w.Path, was, was)
	x, _ = open(d, any)
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Error("it stays for ever")
	}
	s.Forget(x)
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Error("an empty folder stays")
	}
}

func TestFind(t *testing.T) {
	was := strings.Fields("a b c d e f g")
	b := Cut(1, was, 4, 4)
	twice := Cut(1, strings.Fields("a } b } c"), 2, 2)
	edge := Cut(1, was, 1, 2)
	for _, c := range []struct {
		name string
		b    Block
		text string
		want int
	}{
		{"the same", b, "a b c d e f g", 4},
		{"lower", b, "n n a b c d e f g", 6},
		{"changed above", b, "a b X d e f g", 4},
		{"changed below", b, "a b c d X f g", 4},
		{"changed on both sides", b, "a b X d X f g", 0},
		{"the line itself", b, "a b c X e f g", 0},
		{"copied", b, "a b c d e f g a b c d e f g", 0},
		{"a poorer copy", b, "a b c d e f g a b c d", 4},
		{"one of two", twice, "n a } b } c", 3},
		{"removed, and the other stays", twice, "a b } c", 0},
		{"at the start", edge, "a b c d e", 1},
		{"no longer at the start", edge, "n a b c d e", 2},
		{"empty", b, "", 0},
	} {
		if got := c.b.Find(strings.Fields(c.text)); got != c.want {
			t.Errorf("%s: %d, not %d", c.name, got, c.want)
		}
	}
}
