package doc

import (
	"strconv"
	"strings"
)

// Parse reads git's diff output, one Text for each file section. The diff must
// have been made with complete context.
func Parse(s string) (res []*Text) {
	var t *Text
	pos, start := 0, 0
	next := func() string {
		i := strings.IndexByte(s[pos:], '\n')
		if i < 0 {
			i = len(s) - pos
		}
		l := s[pos : pos+i]
		pos = min(pos+i+1, len(s))
		return l
	}
	finish := func(end int) {
		if t == nil {
			return
		}
		t.Buf = strings.Clone(s[start:end]) // keep only this file's text alive
		for i := range t.Lines {
			t.Lines[i].Off -= uint32(start)
		}
		t.finish()
		res = append(res, t)
	}
	for pos < len(s) {
		at := pos
		l := next()
		if strings.HasPrefix(l, "diff --git ") {
			finish(at)
			t, start = &Text{}, at
			continue
		}
		if t == nil || !strings.HasPrefix(l, "@@ -") {
			continue
		}
		o, n := counts(l)
		var dels, adds []int32
		flush := func() {
			for i := 0; i < max(len(dels), len(adds)); i++ {
				u := Unit{-1, -1, true}
				if i < len(dels) {
					u.O = dels[i]
				}
				if i < len(adds) {
					u.N = adds[i]
				}
				t.Units = append(t.Units, u)
			}
			dels, adds = dels[:0], adds[:0]
		}
		// The heading's counts say where the section ends, never the text.
		for (o > 0 || n > 0 || pos < len(s) && s[pos] == '\\') && pos < len(s) {
			off := pos
			l := next()
			if l == "" {
				l = " "
			}
			if l[0] == '\\' {
				if len(t.Lines) > 0 {
					t.Lines[len(t.Lines)-1].NoEOL = true
				}
				continue
			}
			id := int32(len(t.Lines))
			t.Lines = append(t.Lines, measure(l[1:], uint32(off+1)))
			switch l[0] {
			case '-':
				o--
				dels = append(dels, id)
			case '+':
				n--
				adds = append(adds, id)
			default:
				o--
				n--
				flush()
				t.Units = append(t.Units, Unit{id, id, false})
			}
		}
		flush()
	}
	finish(len(s))
	return
}

func counts(h string) (o, n int) {
	one := func(s string) int {
		if _, c, ok := strings.Cut(s, ","); ok {
			v, _ := strconv.Atoi(c)
			return v
		}
		return 1
	}
	p := strings.Fields(h)
	if len(p) < 3 {
		return 0, 0
	}
	return one(p[1]), one(p[2])
}

// Join puts two sections together. git describes a change of type, such as a
// file that became a link, as a deletion and an addition.
func Join(a, b *Text) *Text {
	t := &Text{Buf: a.Buf + b.Buf, Lines: append([]Line(nil), a.Lines...), Units: append([]Unit(nil), a.Units...)}
	for _, l := range b.Lines {
		l.Off += uint32(len(a.Buf))
		t.Lines = append(t.Lines, l)
	}
	shift := func(l int32) int32 {
		if l < 0 {
			return l
		}
		return l + int32(len(a.Lines))
	}
	for _, u := range b.Units {
		t.Units = append(t.Units, Unit{shift(u.O), shift(u.N), u.Change})
	}
	t.finish()
	t.Notes = nil // the two texts are not versions of each other
	return t
}
