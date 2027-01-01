package term

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
	"github.com/psurti/inloop/internal/view"
)

// noTty remembers what is written.
type noTty struct {
	tcell.Tty
	got []byte
}

func (t *noTty) Write(b []byte) (int, error) {
	t.got = append(t.got, b...)
	return len(b), nil
}

type noScreen struct{ tcell.Screen }

func (noScreen) Put(int, int, string, tcell.Style) (string, int) { return "", 0 }
func (noScreen) ShowCursor(int, int)                             {}
func (noScreen) Show()                                           {}

// The same style looks different after the theme has changed.
func TestStylesFollowTheTheme(t *testing.T) {
	var v view.Style // the main background
	for mode, want := range map[colours][2]string{
		full:  {"\x1b[0;38;2;40;44;51;48;2;40;44;51m", "\x1b[0;38;2;250;250;250;48;2;250;250;250m"},
		by256: {"\x1b[0;38;5;236;48;5;236m", "\x1b[0;38;5;231;48;5;231m"},
	} {
		s := &screen{Screen: noScreen{}, tty: &tty{Tty: &noTty{}}, mode: mode, styles: map[view.Style]tcell.Style{}}
		var got [2]tcell.Style
		for i, th := range []*view.Theme{view.OneDark, view.OneLight} {
			s.draw(&view.Frame{Theme: th, CurX: -1})
			got[i] = s.style(v)
			if p := s.sgr(v); p != want[i] {
				t.Errorf("%s: %q, not %q", th.Name, p, want[i])
			}
		}
		if got[0] == got[1] {
			t.Error("both themes have the same style")
		}
	}
}

func TestUnderlined(t *testing.T) {
	s := &screen{mode: full, theme: view.ReaderLight, styles: map[view.Style]tcell.Style{}}
	if p := s.sgr(view.Style{Under: true}); !strings.HasPrefix(p, "\x1b[0;4;38") {
		t.Errorf("%q", p)
	}
}

// The cells below a picture are written again, so it must be placed again.
func TestThemePlacesPicturesAgain(t *testing.T) {
	out := &noTty{}
	s := &screen{Screen: noScreen{}, tty: &tty{Tty: out}, styles: map[view.Style]tcell.Style{}, pics: pictures{on: true}}
	pic := &page.Picture{PNG: []byte("x"), W: 10, H: 20, Cols: 1, Rows: 1}
	for i, x := range []struct {
		theme  *view.Theme
		placed bool
	}{{view.OneDark, true}, {view.OneDark, false}, {view.OneLight, true}, {view.OneLight, false}} {
		out.got = nil
		s.draw(&view.Frame{W: 1, H: 1, C: []view.Cell{{S: " ", Pic: pic}}, Theme: x.theme, CurX: -1})
		if bytes.Contains(out.got, []byte("a=p")) != x.placed {
			t.Errorf("drawing %d in %s wrote %q", i, x.theme.Name, out.got)
		}
	}
}

func TestDetect(t *testing.T) {
	for _, x := range []struct {
		no, colorterm, session, term string
		want                         colours
	}{
		{"", "", "", "xterm-256color", by256},
		{"", "truecolor", "", "xterm-256color", full},
		{"", "24bit", "", "xterm-256color", full},
		{"", "", "a-b", "xterm-256color", full}, // Windows Terminal
		{"", "", "a-b", "tmux-256color", by256},
		{"", "", "a-b", "screen-256color", by256},
		{"", "truecolor", "a-b", "tmux-256color", full},
		{"1", "truecolor", "a-b", "xterm-256color", none},
	} {
		t.Setenv("NO_COLOR", x.no)
		t.Setenv("COLORTERM", x.colorterm)
		t.Setenv("WT_SESSION", x.session)
		t.Setenv("TERM", x.term)
		if got := detect(); got != x.want {
			t.Errorf("%+v: %v", x, got)
		}
	}
}

// Pasted text goes into the filter, and never acts as commands.
func TestPaste(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a q.txt", "x\n")
	r, err := git.Open(t.Context(), g.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a := view.New(r, colour.TreeSitter, view.Hooks{})
	a.Resize(170, 20)
	a.Start()
	for end := time.Now().Add(10 * time.Second); !strings.Contains(shown(a), "a q.txt"); time.Sleep(5 * time.Millisecond) {
		if a.Run(); time.Now().After(end) {
			t.Fatalf("no list of files:\n%s", shown(a))
		}
	}
	h := &handler{a: a}
	key := func(k tcell.Key, s string) { h.handle(tcell.NewEventKey(k, s, tcell.ModNone)) }
	paste := func() {
		h.handle(tcell.NewEventPaste(true))
		key(tcell.KeyRune, "a")
		key(tcell.KeyEnter, "")
		key(tcell.KeyRune, "q")
		key(tcell.KeyTab, "")
		h.handle(tcell.NewEventPaste(false))
	}
	if paste(); a.Quit || a.Typing() {
		t.Fatal("pasted text acts as commands")
	}
	key(tcell.KeyRune, "F")
	if paste(); a.Quit || !a.Typing() || !strings.Contains(shown(a), "Filter: a q \u2588  1 file") {
		t.Errorf("after pasting into the filter:\n%s", shown(a))
	}
	if key(tcell.KeyEnter, ""); a.Typing() {
		t.Error("Enter after pasting does not open the match")
	}
}

func shown(a *view.App) string {
	f := a.Frame()
	var b strings.Builder
	for i, c := range f.C {
		if b.WriteString(c.S); i%f.W == f.W-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
