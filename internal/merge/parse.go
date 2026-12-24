// Package merge keeps the decisions about one conflicted file and works out
// the text that they give. It runs no commands and writes no files.
package merge

import "strings"

// State says how far a part of the file is decided.
type State uint8

const (
	Plain     State = iota // text outside every conflict
	Undecided              // a complete conflict section
	Damaged                // a marker line that belongs to no complete section
	Vanished               // an edit removed the markers; the user must confirm it
	Taken                  // one side or both, in the order of Take
	Original               // the text from before either side changed it
	Ordinary               // marker-like text that the user wants to keep
	Edited                 // decided, and then changed by hand
)

// Open is true while the part prevents marking the file resolved.
func (s State) Open() bool { return s == Undecided || s == Damaged || s == Vanished }

const (
	Left = iota
	Right
)

// Conflict is one section of the file. It never changes.
type Conflict struct {
	Side    [2]string
	Orig    string
	HasOrig bool
	NoOrig  string    // why the original is not offered
	Git     bool      // git recorded this conflict
	Section string    // the complete text with markers
	Labels  [2]string // from the markers
}

// Part is a stretch of the file. Text is what it adds to the result.
type Part struct {
	State State
	Text  string
	Take  []int
	C     *Conflict
}

// Known is a conflict that git finds when it merges the stored versions.
type Known struct {
	Side    [2]string
	Orig    string
	HasOrig bool
}

// Info is what git knows about a file.
type Info struct {
	Marker  int // length of a marker
	Known   []Known
	NoOrig  string    // why no conflict of this file has an original
	Side    [2]string // the stored versions
	Orig    string
	Divider int // lines of a stored version that look like a lone divider
}

// lines cuts a text after each newline.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	l := strings.SplitAfter(s, "\n")
	if l[len(l)-1] == "" {
		l = l[:len(l)-1]
	}
	return l
}

func (in *Info) is(l string, c byte) bool {
	l = strings.TrimSuffix(strings.TrimSuffix(l, "\n"), "\r")
	n := 0
	for n < len(l) && l[n] == c {
		n++
	}
	return n == in.Marker && (n == len(l) || l[n] == ' ')
}

func (in *Info) marker(l string) bool {
	return in.is(l, '<') || in.is(l, '|') || in.is(l, '=') || in.is(l, '>')
}

func (in *Info) label(l string) string {
	return strings.TrimSpace(strings.TrimRight(l, "\r\n")[in.Marker:])
}

// section finds the lines of a complete section that starts at ls[i]. base is
// -1 if it has no original text.
func (in *Info) section(ls []string, i int) (base, mid, end int, ok bool) {
	base, mid = -1, -1
	for j := i + 1; j < len(ls); j++ {
		switch {
		case in.is(ls[j], '<'):
			return
		case mid < 0 && base < 0 && in.is(ls[j], '|'):
			base = j
		case mid < 0 && in.is(ls[j], '='):
			mid = j
		case mid >= 0 && in.is(ls[j], '>'):
			return base, mid, j, true
		}
	}
	return
}

// Conflicts lists the complete sections of a text that git made.
func Conflicts(s string, marker int) (out []Known) {
	in := Info{Marker: marker}
	for _, p := range in.parse(s, true, false) {
		if p.State == Undecided {
			out = append(out, Known{p.C.Side, p.C.Orig, p.C.HasOrig})
		}
	}
	return
}

// Dividers counts the lines of an ordinary text that look like a divider, such
// as the underline of a title.
func Dividers(s string, marker int) (n int) {
	in := Info{Marker: marker}
	for _, l := range lines(s) {
		if in.is(l, '=') {
			n++
		}
	}
	return
}

// parse divides a text into parts. last is true if it ends the file. strict
// also reports lone dividers.
func (in *Info) parse(s string, last, strict bool) (out []Part) {
	ls := lines(s)
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			out = append(out, Part{Text: plain.String()})
			plain.Reset()
		}
	}
	for i := 0; i < len(ls); i++ {
		if in.is(ls[i], '<') {
			if base, mid, end, ok := in.section(ls, i); ok {
				flush()
				c := &Conflict{Section: strings.Join(ls[i:end+1], ""), Labels: [2]string{in.label(ls[i]), in.label(ls[end])}}
				stop := mid
				if base >= 0 {
					stop = base
					c.Orig, c.HasOrig = strings.Join(ls[base+1:mid], ""), true
				}
				c.Side = [2]string{strings.Join(ls[i+1:stop], ""), strings.Join(ls[mid+1:end], "")}
				if last && end == len(ls)-1 {
					in.trimEnd(c)
				}
				out = append(out, Part{State: Undecided, Text: c.Section, C: c})
				i = end
				continue
			}
		}
		if in.is(ls[i], '<') || in.is(ls[i], '>') || in.is(ls[i], '|') || strict && in.is(ls[i], '=') {
			flush()
			out = append(out, Part{State: Damaged, Text: ls[i]})
			continue
		}
		plain.WriteString(ls[i])
	}
	flush()
	return
}

// trimEnd takes away the final newline that git adds before a marker when the
// stored version has none.
func (in *Info) trimEnd(c *Conflict) {
	cut := func(s, stored string) string {
		t := strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
		if t != "" && stored != "" && !strings.HasSuffix(stored, "\n") && strings.HasSuffix(stored, t) {
			return t
		}
		return s
	}
	for i := range c.Side {
		c.Side[i] = cut(c.Side[i], in.Side[i])
	}
	if c.HasOrig {
		c.Orig = cut(c.Orig, in.Orig)
	}
}

// match compares every undecided section with git's own conflicts, and finds
// its original text.
func (in *Info) match(ps []Part) {
	end := func(s string) string { return strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r") }
	same := func(c *Conflict, k *Known) bool {
		return end(c.Side[0]) == end(k.Side[0]) && end(c.Side[1]) == end(k.Side[1])
	}
	for i := range ps {
		c := ps[i].C
		if ps[i].State != Undecided || c.Git || c.NoOrig != "" {
			continue
		}
		var origs []string
		for k := range in.Known {
			if x := &in.Known[k]; same(c, x) {
				c.Git = true
				if x.HasOrig {
					origs = append(origs, x.Orig)
				}
			}
		}
		if !c.HasOrig {
			switch {
			case in.NoOrig != "":
				c.NoOrig = in.NoOrig
			case !c.Git:
				c.NoOrig = "This conflict was changed by hand, so its original text is not known"
			case len(origs) == 0:
				c.NoOrig = "git divided this conflict, so its original text is not known"
			default:
				c.Orig, c.HasOrig = origs[0], true
				for _, o := range origs {
					if o != origs[0] {
						c.Orig, c.HasOrig = "", false
						c.NoOrig = "Several conflicts have the same two sides, so the original text is not certain"
					}
				}
			}
		}
		if c.HasOrig && strings.Contains(c.Orig, strings.Repeat("<", in.Marker)) {
			c.Orig, c.HasOrig = "", false
			c.NoOrig = "The original text itself holds a conflict"
		}
	}
}
