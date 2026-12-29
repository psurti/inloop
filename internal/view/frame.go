package view

import (
	"strings"

	"github.com/clipperhouse/displaywidth"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/page"
)

// Mark says what a colour means, for terminals that show no colour.
type Mark uint8

const (
	NoMark  Mark = iota
	Current      // the current line, a chosen entry or a pressed button
	Match        // found by a search
	Differs      // the changed part of a line
)

// Style holds the roles of colours. The frame's theme turns them into colours.
type Style struct {
	FG, BG Role
	Bold   bool
	Italic bool
	Strike bool
	Under  bool // underlined
	Mark   Mark
}

// Cell is one column. The second column of a wide character has S == "".
type Cell struct {
	S   string
	St  Style
	odd bool // stands for a character that an overlay will draw
	// Pic is a picture that covers the cell with its column PX, row PY.
	Pic    *page.Picture
	PX, PY int16
}

// Overlay is a character that is drawn over the finished screen at an exact
// column, because the terminal and the library disagree about its width.
type Overlay struct {
	X, Y, W int
	S       string
	St      Style
}

type Frame struct {
	W, H  int
	C     []Cell
	Over  []Overlay
	Seq   uint64
	Theme *Theme
	// The terminal's cursor. CurX is -1 if it is hidden.
	CurX, CurY int
}

func newFrame(w, h int, st Style) *Frame {
	f := &Frame{W: w, H: h, C: make([]Cell, w*h), CurX: -1}
	for i := range f.C {
		f.C[i] = Cell{S: " ", St: st}
	}
	return f
}

var ascii = func() (t [128]string) {
	for i := range t {
		t[i] = string(rune(i))
	}
	return
}()

func (f *Frame) fill(x, y, w int, st Style) {
	for i := max(x, 0); i < min(x+w, f.W); i++ {
		f.C[y*f.W+i] = Cell{S: " ", St: st}
	}
}

// put draws one piece and returns the next column.
func (f *Frame) put(x, y int, s string, w int, odd bool, st Style) int {
	if x < 0 || y < 0 || y >= f.H || x+w > f.W {
		return x + w
	}
	c := f.C[y*f.W+x : y*f.W+x+w]
	switch {
	case odd:
		for i := range c {
			c[i] = Cell{S: "\u00b7", St: st, odd: true} // placeholder, covered by the overlay
		}
		f.Over = append(f.Over, Overlay{x, y, w, s, st})
	case w == 1:
		c[0] = Cell{S: s, St: st}
	case len(s) == w && s[0] < 0x80:
		for i := range c {
			c[i] = Cell{S: ascii[s[i]], St: st}
		}
	default:
		c[0] = Cell{S: s, St: st}
		for i := 1; i < w; i++ {
			c[i] = Cell{S: "", St: st}
		}
	}
	return x + w
}

// settle removes characters that were partly covered by something drawn later.
func (f *Frame) settle() {
	keep := f.Over[:0]
	for _, o := range f.Over {
		c := f.C[o.Y*f.W+o.X : o.Y*f.W+o.X+o.W]
		whole := true
		for i := range c {
			whole = whole && c[i].odd
		}
		if whole {
			keep = append(keep, o)
			continue
		}
		for i := range c {
			if c[i].odd {
				c[i] = Cell{S: " ", St: c[i].St}
			}
		}
	}
	f.Over = keep
	for y := 0; y < f.H; y++ {
		r := f.C[y*f.W : (y+1)*f.W]
		for x := 0; x < f.W; {
			w := 1
			if s := r[x].S; s == "" {
				r[x].S = " " // its first half was covered
			} else if s[0] >= 0x80 && !r[x].odd {
				w = max(1, displaywidth.String(s))
				for i := 1; i < w; i++ {
					if x+i >= f.W || r[x+i].S != "" {
						r[x].S, w = " ", 1
						break
					}
				}
			}
			x += w
		}
	}
}

// text draws s and cuts it with an ellipsis at column end.
func (f *Frame) text(x, y, end int, s string, st Style) int {
	end = min(end, f.W)
	doc.Walk(s, 0, 0, func(off int, p string, w int, odd bool) bool {
		if x+w > end || x+w == end && off+len(p) < len(s) {
			if x < end {
				x = f.put(x, y, "\u2026", 1, false, st)
			}
			return false
		}
		x = f.put(x, y, p, w, odd, st)
		return true
	})
	return x
}

// Dump gives the screen as plain text, for tests.
func (f *Frame) Dump() string {
	g := make([]string, len(f.C))
	for i, c := range f.C {
		g[i] = c.S
	}
	for _, o := range f.Over {
		for i := 0; i < o.W; i++ {
			g[o.Y*f.W+o.X+i] = ""
		}
		g[o.Y*f.W+o.X] = o.S
	}
	var b strings.Builder
	for y := 0; y < f.H; y++ {
		b.WriteString(strings.TrimRight(strings.Join(g[y*f.W:(y+1)*f.W], ""), " ") + "\n")
	}
	return b.String()
}
