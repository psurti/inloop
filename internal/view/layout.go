package view

import (
	"path/filepath"
	"runtime"
	"sort"
	"sync"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/page"
)

// file is a changed file with everything the view keeps about it.
type file struct {
	*doc.File
	text     *doc.Text
	facts    []string // rows shown under the header
	abs      string   // the full path, for a file that was opened by its path or by following a name, or that inloop diff compares
	read     bool     // it was opened by its path, without a repository
	pair     bool     // it is one of two paths that are compared
	problem  string   // why there is no text to show
	message  bool     // this is the commit's own text, not a file
	meta     int      // rows of a message that describe the commit
	tooLarge bool     // waits until the user asks for it

	described bool           // this is the description of a pull request: a message that is a page
	sects     map[int32]bool // its open sections
	unfolded  bool           // a search shows all of them

	loaded, queued, collapsed bool
	wanted                    bool // the user asked for a large file
	clash                     bool // a comparison shows its text with conflicts
	opened                    bool // expanded by a search that may be cancelled
	expand                    map[int32][2]int32
	visits                    []int32            // unchanged units that a name led to, or that were open before a refresh, in order
	before                    *file              // an earlier version with lines that the user opened, until this one has its text
	found                     map[int32][][2]int // parts of lines that a list is about
	first                     int                // the first of those lines
	shade                     map[int32][4]uint32
	colours                   [2]*[2]colour.Spans // one for each engine
	colouring                 [2]bool
	md                        markdown
}

// label names the file in a message. A full path would leave no room for the rest.
func (f *file) label() string {
	if f.read {
		return filepath.Base(f.abs)
	}
	return f.Path
}

func (f *file) hasText() bool { return f.loaded && f.text != nil && f.problem == "" }

const (
	kHead = iota // file header
	kInfo        // a fact about the file, or a notice
	kGap         // hidden unchanged lines
	kCode
	kPage // a row of a Markdown page
)

// vrow is one line, or one pair of lines, and h screen rows high.
type vrow struct {
	unit, a, b int32 // a: old line, b: new line
	h          int32
	kind       uint8
	change     bool
	one        bool // one column of text across the full width
}

type fileLayout struct {
	rows  []vrow
	ys    []int32 // start of every 64th row, for quick lookup
	h     int
	marks []int32 // screen rows that hold changes
	page  *pageRows
}

type config struct {
	split, full bool
	cols        int       // columns of code on each side
	one         int       // columns of text that is compared with nothing
	page        int       // columns of a file's rows, and so of a Markdown page
	cell        page.Cell // the size of a character, if diagrams are pictures
	look        page.Look // the colours of pictures
	paper       bool      // pages look like those of Markdown Reader
	wide        bool      // there is room for two pages
	lone        bool      // text without another side takes the full width
}

func (c config) width(r *vrow) int {
	if r.one {
		return c.one
	}
	return c.cols
}

type wrapKey struct {
	t    *doc.Text
	l    int32
	cols int
}

// wraps remembers where long lines break, for lines that are not simple.
var wraps sync.Map // wrapKey -> []turn

// turn is where a wrapped row begins: its byte, and its column in the line.
type turn struct{ off, col uint32 }

func wrap(t *doc.Text, l int32, cols int) []turn {
	k := wrapKey{t, l, cols}
	if v, ok := wraps.Load(k); ok {
		return v.([]turn)
	}
	out := []turn{{}}
	c, col := 0, 0
	doc.Walk(t.Line(l), 0, 0, func(off int, _ string, w int, _ bool) bool {
		if c+w > cols && c > 0 {
			out = append(out, turn{uint32(off), uint32(col)})
			c = 0
		}
		c += w
		col += w
		return true
	})
	wraps.Store(k, out)
	return out
}

func height(t *doc.Text, l int32, cols int) int32 {
	if l < 0 {
		return 0
	}
	x := &t.Lines[l]
	if int(x.W) <= cols {
		return 1
	}
	if x.Simple {
		return int32((int(x.W) + cols - 1) / cols)
	}
	return int32(len(wrap(t, l, cols)))
}

// subrow gives the wrapped row that holds a byte of a line.
func subrow(t *doc.Text, l int32, off, cols int) int {
	x := t.Lines[l]
	if int(x.W) <= cols {
		return 0
	}
	if x.Simple {
		return off / cols
	}
	w := wrap(t, l, cols)
	return sort.Search(len(w), func(i int) bool { return int(w[i].off) > off }) - 1
}

// rowStart gives the first byte of a wrapped row, and its column in the line.
func rowStart(t *doc.Text, l int32, in, cols int) (from, col int) {
	switch {
	case in == 0:
	case t.Lines[l].Simple:
		from = in * cols // without tabs, the column does not matter
	default:
		w := wrap(t, l, cols)[in]
		from, col = int(w.off), int(w.col)
	}
	return
}

// lone is true if all lines are on the same side, as in a new or deleted file.
func (f *file) lone() bool {
	if !f.hasText() {
		return false
	}
	var has [2]bool
	for _, u := range f.text.Units {
		has[0], has[1] = has[0] || u.O >= 0, has[1] || u.N >= 0
		if has[0] && has[1] {
			return false
		}
	}
	return has[0] || has[1]
}

const around = 3 // unchanged lines shown next to a change

func (f *file) layout(c config) *fileLayout {
	L := &fileLayout{}
	if c.full && f.hasText() {
		L.rows = make([]vrow, 0, len(f.text.Units)+8)
	}
	add := func(r vrow) {
		if len(L.rows)%64 == 0 {
			L.ys = append(L.ys, int32(L.h))
		}
		if r.change {
			L.marks = append(L.marks, int32(L.h))
		}
		L.rows = append(L.rows, r)
		L.h += int(r.h)
	}
	t := f.text
	if f.described && f.md.paged {
		f.layoutPage(c, L, add)
	} else if f.message {
		for i := range t.Units {
			l := int32(i)
			add(vrow{unit: l, a: l, b: l, h: height(t, l, c.one), kind: kCode, one: true})
		}
	}
	if f.described {
		add(vrow{unit: endRow, a: -1, b: -1, h: 1, kind: kInfo})
	}
	if f.message {
		return L
	}
	add(vrow{unit: -1, a: -1, b: -1, h: 1, kind: kHead})
	if f.collapsed {
		return L
	}
	for i := range f.facts {
		add(vrow{unit: int32(i), a: -1, b: -1, h: 1, kind: kInfo})
	}
	if !f.hasText() {
		if f.problem != "" || f.Binary && len(f.facts) > 0 {
			return L
		}
		h := max(1, f.Added+f.Removed)
		if c.split {
			h = max(1, f.Added, f.Removed)
		}
		add(vrow{unit: int32(len(f.facts)), a: -1, b: -1, h: int32(h), kind: kInfo})
		return L
	}
	if f.md.paged {
		f.layoutPage(c, L, add)
		return L
	}
	if len(t.Starts) == 0 && !(t.One && len(t.Units) > 0) {
		return L
	}
	single := c.lone && f.lone()
	code := func(from, to int32) {
		if from >= to {
			return
		}
		change := t.Units[from].Change
		if t.One {
			for i := from; i < to; i++ {
				l := t.Units[i].N
				add(vrow{unit: i, a: l, b: l, h: height(t, l, c.one), kind: kCode, change: change, one: true})
			}
			return
		}
		if single {
			for i := from; i < to; i++ {
				u := t.Units[i]
				add(vrow{unit: i, a: u.O, b: u.N, h: height(t, max(u.O, u.N), c.one), kind: kCode, change: change, one: true})
			}
			return
		}
		if !change || c.split {
			for i := from; i < to; i++ {
				u := t.Units[i]
				h := height(t, u.O, c.cols)
				if u.N != u.O {
					h = max(h, height(t, u.N, c.cols))
				}
				add(vrow{unit: i, a: u.O, b: u.N, h: h, kind: kCode, change: change})
			}
			return
		}
		for i := from; i < to; i++ {
			if u := t.Units[i]; u.O >= 0 {
				add(vrow{unit: i, a: u.O, b: -1, h: height(t, u.O, c.cols), kind: kCode, change: true})
			}
		}
		for i := from; i < to; i++ {
			if u := t.Units[i]; u.N >= 0 {
				add(vrow{unit: i, a: -1, b: u.N, h: height(t, u.N, c.cols), kind: kCode, change: true})
			}
		}
	}
	end := int32(len(t.Units))
	if len(t.Starts) == 0 { // a conflicted file without markers
		code(0, end)
		return L
	}
	gap := func(from, to int32) { // unchanged units between two changes
		x := f.expand[from]
		lo, hi := from+around+x[0], to-around-x[1]
		if from == 0 {
			lo = x[0]
		}
		if to == end {
			hi = end - x[1]
		}
		if c.full || lo+1 >= hi { // hiding one line would save nothing
			code(from, to)
			return
		}
		code(from, lo)
		add(vrow{unit: from, a: lo, b: hi, h: 1, kind: kGap})
		code(hi, to)
	}
	at, vs := int32(0), f.visits
	visit := func(before int32) {
		for ; len(vs) > 0 && vs[0] < before; vs = vs[1:] {
			if vs[0] >= at {
				gap(at, vs[0])
				code(vs[0], vs[0]+1)
				at = vs[0] + 1
			}
		}
	}
	for i := range t.Starts {
		visit(t.Starts[i])
		gap(at, t.Starts[i])
		code(t.Starts[i], t.Ends[i])
		at = t.Ends[i]
	}
	visit(end)
	gap(at, end)
	return L
}

// at finds the row that covers screen row y of the file.
func (L *fileLayout) at(y int) (i, start int) {
	b := sort.Search(len(L.ys), func(i int) bool { return int(L.ys[i]) > y }) - 1
	i, start = b*64, int(L.ys[b])
	for i+1 < len(L.rows) && start+int(L.rows[i].h) <= y {
		start += int(L.rows[i].h)
		i++
	}
	return
}

func (L *fileLayout) y(i int) int {
	y := int(L.ys[i/64])
	for k := i / 64 * 64; k < i; k++ {
		y += int(L.rows[k].h)
	}
	return y
}

// parallel runs fn for each index on every processor.
func parallel(n int, fn func(int)) {
	w := min(runtime.GOMAXPROCS(0), n)
	var wg sync.WaitGroup
	for k := 0; k < w; k++ {
		wg.Go(func() {
			for i := k; i < n; i += w {
				fn(i)
			}
		})
	}
	wg.Wait()
}
