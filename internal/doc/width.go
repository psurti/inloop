package doc

import (
	"fmt"
	"strings"

	"github.com/clipperhouse/displaywidth"
)

// AppleTerminal makes emoji widths follow macOS Terminal. The other set of
// widths is iTerm2's. Set it once, before any text is measured.
var AppleTerminal bool

// width gives a cluster's columns as the terminal check measured them, and
// says whether the library must not be trusted to place it.
func width(c string, r []rune) (int, bool) {
	if len(r) == 1 {
		return displaywidth.String(c), false
	}
	sum, plain, emoji := 0, true, false
	for i, x := range r {
		switch {
		case x == 0x200d:
			plain, emoji = false, true
			if AppleTerminal {
				sum++
			}
		case x == 0xfe0f:
			plain = false
		case x >= 0x1f3fb && x <= 0x1f3ff:
			plain, emoji = false, true
			sum += 2
		case x >= 0x1f1e6 && x <= 0x1f1ff:
			return 2, false
		default:
			w := displaywidth.Rune(x)
			if i > 0 && w > 0 {
				plain = false
			}
			sum += w
		}
	}
	if plain {
		return max(sum, 1), false
	}
	if emoji && !AppleTerminal {
		sum = 2
	}
	return max(sum, 1), true
}

const tab = 4

// Walk visits the visible pieces of s[from:]. Column counts from the line's
// start, so that tabs line up.
func Walk(s string, from, col int, fn func(off int, piece string, w int, odd bool) bool) {
	for i := from; i < len(s); {
		b := s[i]
		if b >= ' ' && b < 0x7f && (i+1 == len(s) || s[i+1] < 0x80) {
			if !fn(i, s[i:i+1], 1, false) {
				return
			}
			i++
			col++
			continue
		}
		if b == '\t' {
			w := tab - col%tab
			if !fn(i, "    "[:w], w, false) {
				return
			}
			i++
			col += w
			continue
		}
		if b < ' ' || b == 0x7f {
			c := string(rune(0x2400 + int(b)))
			if b == 0x7f {
				c = "\u2421"
			}
			if !fn(i, c, 1, false) {
				return
			}
			i++
			col++
			continue
		}
		g := displaywidth.StringGraphemes(s[i:min(len(s), i+256)])
		if !g.Next() {
			return
		}
		c := g.Value()
		r := []rune(c)
		for off, x := range c { // nothing hidden may ride along with a visible character
			if off > 0 && x != 0x200d && hidden(x) {
				c = c[:off]
				r = []rune(c)
				break
			}
		}
		n := len(c)
		w, odd := width(c, r)
		if hidden(r[0]) || w == 0 {
			c, odd = fmt.Sprintf("<%04X>", r[0]), false
			n = len(string(r[0]))
			if r[0] == 0xfffd {
				c, n = "\ufffd", 1
				if strings.HasPrefix(s[i:], "\ufffd") {
					n = 3
				}
			}
			w = len([]rune(c))
		}
		if !fn(i, c, w, odd) {
			return
		}
		i += n
		col += w
	}
}

// hidden characters change how text looks without being seen themselves.
func hidden(r rune) bool {
	switch {
	case r >= 0x80 && r < 0xa0, r == 0xad, r == 0x61c, r == 0x180e, r >= 0x200b && r <= 0x200f,
		r >= 0x2028 && r <= 0x202e, r >= 0x2060 && r <= 0x206f, r == 0xfeff, r == 0xfffd, r >= 0xe0000 && r <= 0xe007f:
		return true
	}
	return false
}

// Clean makes text safe to print outside the full-screen view.
func Clean(s string) string {
	var b strings.Builder
	Walk(s, 0, 0, func(_ int, p string, _ int, _ bool) bool {
		b.WriteString(p)
		return true
	})
	return b.String()
}
