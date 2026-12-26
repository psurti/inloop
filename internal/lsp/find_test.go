package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestColumns(t *testing.T) {
	line := "a\u00e9\U0001f600b"
	for _, x := range []struct{ off, col int }{{0, 0}, {1, 1}, {3, 2}, {7, 4}, {8, 5}} {
		c := &client{}
		if n := c.count(line, x.off); n != x.col {
			t.Errorf("byte %d is column %d", x.off, n)
		}
		if n := c.offset(line, x.col); n != x.off {
			t.Errorf("column %d is byte %d", x.col, n)
		}
		c.bytes = true
		if c.count(line, x.off) != x.off || c.offset(line, x.off) != x.off {
			t.Errorf("byte %d changed", x.off)
		}
	}
}

// A server can have read a file before it was changed.
func TestSpotsThatAreGone(t *testing.T) {
	dir := t.TempDir()
	at := func(text string, line, from, to int) (*Found, error) {
		p := filepath.Join(dir, "a.go")
		os.WriteFile(p, []byte(text), 0o644)
		g := &gather{c: &client{bytes: true}, seen: map[Spot]bool{}, found: Found{Texts: map[string]string{}}}
		g.add(address(p), span{position{line, from}, position{line, to}}, false)
		return g.done()
	}
	for _, x := range []struct {
		text string
		line int
	}{{"", 0}, {"a\n", 1}, {"a", 1}, {"a\n", -1}} {
		if f, err := at(x.text, x.line, 0, 1); err == nil {
			t.Errorf("%q line %d: %v", x.text, x.line, f.Spots)
		}
	}
	if f, err := at("ab\r\n", 0, 1, 9); err != nil || f.Spots[0].From != 1 || f.Spots[0].To != 2 {
		t.Error(f, err)
	}
	g := &gather{c: &client{}, seen: map[Spot]bool{}, found: Found{Texts: map[string]string{}}}
	g.add("jdt://x/y.class", span{}, false)
	if _, err := g.done(); err == nil {
		t.Error("a place that is no file is accepted")
	}
}
