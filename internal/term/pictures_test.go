package term

import (
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/view"
)

func show(f *view.Frame, p *page.Picture, x, y, from int) {
	for r := from; r < p.Rows && y+r-from < f.H; r++ {
		for c := range p.Cols {
			f.C[(y+r-from)*f.W+x+c] = view.Cell{S: " ", Pic: p, PX: int16(c), PY: int16(r)}
		}
	}
}

func frame() *view.Frame { return &view.Frame{W: 40, H: 20, C: make([]view.Cell, 800)} }

func TestUpdate(t *testing.T) {
	pic := func(side int) *page.Picture {
		return &page.Picture{PNG: []byte(strings.Repeat("x", 5000)), W: side, H: side, Cols: 10, Rows: 10}
	}
	a, b, big := pic(100), pic(100), pic(5000)
	p := pictures{on: true}
	step := func(name string, f *view.Frame, sent, places int, wiped bool) {
		t.Helper()
		s := string(p.update(f))
		if g := strings.Count(s, "a=t,"); g != sent {
			t.Errorf("%s: %d pictures sent, not %d", name, g, sent)
		}
		if g := strings.Count(s, "a=p,"); g != places {
			t.Errorf("%s: %d places, not %d", name, g, places)
		}
		if strings.Contains(s, wipe) != wiped {
			t.Errorf("%s: wiped is %v", name, !wiped)
		}
	}
	f := frame()
	show(f, a, 2, 3, 0)
	step("new", f, 1, 1, false)
	step("same", f, 0, 0, false)
	f = frame()
	show(f, a, 2, 0, 4)
	show(f, b, 2, 8, 0)
	step("scrolled", f, 1, 2, false)
	f.C[2*40+5] = view.Cell{S: "x"} // a hole
	step("covered", f, 0, 5, false)
	p.wiped = true
	step("resized", f, 2, 5, true)
	step("gone", frame(), 0, 0, false)
	if len(p.last) != 0 {
		t.Error("still shown")
	}
	f = frame()
	show(f, big, 0, 0, 0)
	step("one large", f, 1, 1, false)
	big2 := pic(5500)
	f = frame()
	show(f, big2, 0, 0, 0)
	step("too much to keep", f, 1, 1, true)
	p = pictures{}
	step("off", f, 0, 0, false)
}

func TestWhereThereArePictures(t *testing.T) {
	for _, c := range []struct {
		env  string
		want bool
	}{
		{"", true}, {"TERM_PROGRAM=Apple_Terminal", false}, {"TMUX=x", false}, {"NO_COLOR=1", false}, {"TERM=screen-256color", false},
		{"TERM_PROGRAM_VERSION=3.4.23", false}, {"TERM_PROGRAM_VERSION=", false}, {"TERM_PROGRAM_VERSION=4.0", true},
	} {
		t.Run(c.env, func(t *testing.T) {
			for k, v := range map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM_PROGRAM_VERSION": "3.7.10", "TERM": "xterm-256color", "TMUX": "", "NO_COLOR": ""} {
				t.Setenv(k, v)
			}
			if k, v, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(k, v)
			}
			if canPictures() != c.want {
				t.Errorf("not %v", c.want)
			}
		})
	}
}
