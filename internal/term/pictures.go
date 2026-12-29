package term

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/view"
)

// Pictures use the Kitty graphics commands, which iTerm2 understands. The
// terminal keeps each picture that it was sent, so scrolling only sends new
// places. A picture lies over the text, and tcell does not know about it.

// rect is a part of a picture that can be seen: W by H cells from PX, PY of
// the picture, at X, Y of the screen.
type rect struct {
	pic          *page.Picture
	px, py, w, h int
	x, y         int
}

// rects finds the parts of pictures that nothing covers in a finished frame.
func rects(f *view.Frame) (out []rect) {
	var open []int // rectangles that reached the row above
	for y := 0; y < f.H; y++ {
		var next []int
		for x := 0; x < f.W; {
			c := &f.C[y*f.W+x]
			if c.Pic == nil {
				x++
				continue
			}
			w := 1
			for x+w < f.W {
				d := &f.C[y*f.W+x+w]
				if d.Pic != c.Pic || d.PY != c.PY || int(d.PX) != int(c.PX)+w {
					break
				}
				w++
			}
			i := slices.IndexFunc(open, func(i int) bool {
				r := &out[i]
				return r.pic == c.Pic && r.x == x && r.w == w && r.px == int(c.PX) && r.py+r.h == int(c.PY)
			})
			if i >= 0 {
				out[open[i]].h++
				next = append(next, open[i])
			} else {
				out = append(out, rect{c.Pic, int(c.PX), int(c.PY), w, 1, x, y})
				next = append(next, len(out)-1)
			}
			x += w
		}
		open = next
	}
	return
}

const (
	wipe   = "\x1b_Ga=d,d=A,q=2\x1b\\" // forget all pictures
	unshow = "\x1b_Ga=d,d=a,q=2\x1b\\" // show none, but keep them
	// maxSent is how many pixels the terminal may hold. Kitty's own limit is
	// 320 MB, which is 80 million.
	maxSent = 48 << 20
	chunk   = 4096 // the longest piece of data in one command
)

type pictures struct {
	on     bool
	last   []rect
	sent   map[*page.Picture]int // the number of each picture that the terminal holds
	number int
	pixels int
	wiped  bool // the next update must wipe first
	again  bool // the next update must place them again
}

// wipe removes everything at once, before the terminal is given back.
func (s *screen) wipe() {
	if len(s.pics.sent) > 0 {
		s.tty.Tty.Write([]byte(wipe))
	}
	s.pics.last, s.pics.sent, s.pics.pixels = nil, nil, 0
}

// update gives the commands that turn the last frame's pictures into these.
func (p *pictures) update(f *view.Frame) []byte {
	if !p.on {
		return nil
	}
	now := rects(f)
	var b bytes.Buffer
	more := 0
	for i, r := range now {
		if _, ok := p.sent[r.pic]; !ok && !slices.ContainsFunc(now[:i], func(q rect) bool { return q.pic == r.pic }) {
			more += r.pic.W * r.pic.H
		}
	}
	if len(p.sent) > 0 && (p.wiped || more > 0 && p.pixels+more > maxSent) {
		b.WriteString(wipe)
		p.last, p.sent, p.pixels = nil, nil, 0
	}
	same := slices.Equal(now, p.last) && !(p.again && len(now) > 0)
	p.wiped, p.again = false, false
	if same {
		return b.Bytes()
	}
	if p.sent == nil {
		p.sent = map[*page.Picture]int{}
	}
	b.WriteString("\x1b7" + unshow)
	for i, r := range now {
		n := p.sent[r.pic]
		if n == 0 {
			p.number++
			n = p.number
			p.sent[r.pic] = n
			p.pixels += r.pic.W * r.pic.H
			send(&b, n, r.pic.PNG)
		}
		cw, ch := r.pic.W/r.pic.Cols, r.pic.H/r.pic.Rows
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b_Ga=p,q=2,i=%d,p=%d,x=%d,y=%d,w=%d,h=%d,c=%d,r=%d,C=1\x1b\\",
			r.y+1, r.x+1, n, i+1, r.px*cw, r.py*ch, r.w*cw, r.h*ch, r.w, r.h)
	}
	b.WriteString("\x1b8")
	p.last = now
	return b.Bytes()
}

func send(b *bytes.Buffer, n int, png []byte) {
	data := base64.StdEncoding.EncodeToString(png)
	head := fmt.Sprintf("a=t,f=100,t=d,q=2,i=%d,", n)
	for data != "" {
		k, more := min(chunk, len(data)), 0
		if k < len(data) {
			more = 1
		}
		fmt.Fprintf(b, "\x1b_G%sm=%d;%s\x1b\\", head, more, data[:k])
		data, head = data[k:], "q=2,"
	}
}

// cell is the size of a character in pixels, or zero if there can be no
// pictures.
func (s *screen) cell() (c page.Cell) {
	if !s.pics.on {
		return
	}
	if ws, err := s.tty.Tty.WindowSize(); err == nil {
		c.W, c.H = ws.CellDimensions()
	}
	return
}

// canPictures is true in an iTerm2 that knows the commands, with colour, and
// with nothing between it and inloop.
func canPictures() bool {
	var major, minor int
	fmt.Sscanf(os.Getenv("TERM_PROGRAM_VERSION"), "%d.%d", &major, &minor)
	t := os.Getenv("TERM")
	return os.Getenv("TERM_PROGRAM") == "iTerm.app" && (major > 3 || major == 3 && minor >= 7) &&
		os.Getenv("TMUX") == "" && !strings.HasPrefix(t, "screen") && !strings.HasPrefix(t, "tmux") &&
		os.Getenv("NO_COLOR") == ""
}
