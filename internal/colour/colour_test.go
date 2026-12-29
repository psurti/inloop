package colour

import (
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
)

const source = "package main\n\n/* first\n   middle\n   last */\nvar s = `one\ntwo`\n\nfunc main() { return 42 }\n"

func at(s Spans, l int32, col uint32) uint32 {
	c := uint32(Plain)
	for _, x := range s.Line(l) {
		if x>>4 <= col {
			c = x & 15
		}
	}
	return c
}

func TestBothEngines(t *testing.T) {
	x := doc.Added(source)
	for _, e := range []Engine{TreeSitter, TextMate} {
		r := (&Colourer{}).Colour(e, "a.go", x)
		for _, c := range []struct {
			line int32
			col  uint32
			want uint32
			what string
		}{{0, 0, Keyword, "keyword"}, {3, 4, Comment, "middle of a comment"}, {6, 0, String, "second line of a string"}, {8, 0, Keyword, "func"}, {8, 21, Number, "number"}} {
			if got := at(r[1], c.line, c.col); got != c.want {
				t.Errorf("%v: %s has class %d, want %d", e, c.what, got, c.want)
			}
		}
	}
}

func TestOldSide(t *testing.T) {
	x := doc.Parse("diff --git a/a.go b/a.go\n@@ -1,4 +1,3 @@\n package a\n-/* open\n+\n var x = 1\n-*/\n")[0]
	r := (&Colourer{}).Colour(TreeSitter, "a.go", x)
	if o, n := at(r[0], 3, 0), at(r[1], 3, 0); o != Comment || n != Keyword {
		t.Errorf("the shared line has class %d in the old text and %d in the new", o, n)
	}
}

func TestStaysPlain(t *testing.T) {
	x := doc.Added(source)
	c := &Colourer{}
	if r := c.Colour(TreeSitter, "notes.unknown", x); len(r[1].data) != 0 {
		t.Error("an unknown language has colours")
	}
	defer func(l time.Duration) { limit = l }(limit)
	limit = time.Microsecond
	big := doc.Added(strings.Repeat(source, 2000))
	for _, e := range []Engine{TreeSitter, TextMate} {
		began := time.Now()
		if r := (&Colourer{}).Colour(e, "a.go", big); len(r[1].data) != 0 {
			t.Errorf("%v: colours after the time limit", e)
		}
		if d := time.Since(began); d > time.Second {
			t.Errorf("%v took %v to stop", e, d)
		}
	}
}

// Text from a repository can be damaged in any way.
func TestDamagedCode(t *testing.T) {
	for _, e := range []Engine{TreeSitter, TextMate} {
		c := &Colourer{}
		for i := 0; i < len(source); i += 3 {
			for _, name := range []string{"a.go", "a.py", "a.ts", "a.md", "a.json", "a.sh"} {
				c.Colour(e, name, doc.Added(source[i:]+"\xff\x00\u202e'\"`"))
			}
		}
	}
}

func TestLanguageOfOneEngine(t *testing.T) {
	only := map[Engine]string{}
	for _, n := range []string{"a.go", "a.zig", "a.nix", "a.vue", "a.astro", "a.typ", "a.gleam", "a.odin", "a.f90", "a.cob", "a.tcl", "a.vhd", "a.proto", "a.tf", "a.bat", "a.log", "a.coffee", "a.pug", "a.wgsl", "a.hbs", "a.mdx", "a.razor"} {
		if a, b := known(TreeSitter, n), known(TextMate, n); a != b {
			if a {
				only[TreeSitter] = n
			} else {
				only[TextMate] = n
			}
		}
	}
	if len(only) == 0 {
		t.Skip("no such language in the list")
	}
	for e, n := range only {
		a := (&Colourer{}).Colour(1-e, n, doc.Added(source))
		b := (&Colourer{}).Colour(e, n, doc.Added(source))
		if len(a[1].data) != len(b[1].data) {
			t.Errorf("%s: only %v knows it, but it was not used", n, e)
		}
	}
	t.Log(only)
}

// The library does this itself only in a build with all grammars, unlike that of make.
func TestCodeInMarkdown(t *testing.T) {
	for _, lang := range []string{"go", "golang", "Go"} {
		r := (&Colourer{}).Colour(TreeSitter, "a.md", doc.Added("# Title\n\n```"+lang+"\nfunc main() { return 42 }\n```\n"))
		if f, n := at(r[1], 3, 0), at(r[1], 3, 21); f != Keyword || n != Number {
			t.Errorf("%s: func has class %d and the number %d", lang, f, n)
		}
	}
}
