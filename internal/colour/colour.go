// Package colour turns source text into ranges with a class from inloop's own
// short list. Two engines do the work, and either can be replaced here.
package colour

import (
	"slices"
	"strings"
	"time"

	ts "github.com/odvcencio/gotreesitter"
	tsg "github.com/odvcencio/gotreesitter/grammars"

	tm "github.com/eugenioenko/textmate-go"
	tmg "github.com/eugenioenko/textmate-go/grammars"

	"github.com/psurti/inloop/internal/doc"
)

// The library colours the code blocks of Markdown only in a build with all of its
// grammars. The Makefile leaves some out, so inloop asks for it here.
func init() {
	ts.RegisterHighlighterInjection("markdown", ts.HighlighterInjectionSpec{
		Query: `((fenced_code_block
			(info_string (language) @injection.language)
			(block_continuation) @injection.start
			(code_fence_content) @injection.content))`,
		ResolveLanguage: func(name string) (*ts.Language, string, func([]byte) ts.TokenSource, bool) {
			name = strings.ToLower(strings.TrimSpace(name))
			l := tsg.DetectLanguageByName(name)
			if l == nil {
				l = tsg.DetectLanguage(FileFor(name))
			}
			if l == nil || l.HighlightQuery == "" {
				return nil, "", nil, false
			}
			g := l.Language()
			if g == nil {
				return nil, "", nil, false
			}
			var tokens func([]byte) ts.TokenSource
			if f := l.TokenSourceFactory; f != nil {
				tokens = func(src []byte) ts.TokenSource { return f(src, g) }
			}
			return g, l.HighlightQuery, tokens, true
		},
	})
}

type Engine uint8

const (
	TreeSitter Engine = iota
	TextMate
)

func (e Engine) String() string { return [...]string{"tree-sitter", "TextMate"}[e] }

// Classes of text.
const (
	Plain = iota
	Comment
	String
	Keyword
	Func
	Type
	Number
	Prop
	Punct
)

// Spans holds the colours of many lines in two flat slices. Each value is a
// start within the line, times 16, plus a class.
type Spans struct{ idx, data []uint32 }

func (s *Spans) Line(l int32) []uint32 {
	if int(l)+1 >= len(s.idx) {
		return nil
	}
	return s.data[s.idx[l]:s.idx[l+1]]
}

func class(c string) uint32 {
	has := func(p ...string) bool {
		return slices.ContainsFunc(p, func(x string) bool { return strings.HasPrefix(c, x) })
	}
	switch {
	case has("comment"):
		return Comment
	case has("string", "character", "escape", "regexp"):
		return String
	case has("number", "constant", "boolean", "float", "builtin"):
		return Number
	case has("keyword", "heading", "text.title", "markup.heading", "conditional", "repeat", "include", "storage"):
		return Keyword
	case has("function", "method", "entity.name.function", "support.function"):
		return Func
	case has("type", "constructor", "namespace", "module", "support.type", "entity.name.type"):
		return Type
	case has("property", "attribute", "tag", "label", "entity"):
		return Prop
	case has("punctuation", "operator"):
		return Punct
	}
	return Plain
}

// limit is how long an engine may take over one side of a file.
var limit = 2 * time.Second

// Colourer keeps an engine's state. It belongs to one background worker.
type Colourer struct {
	ts  map[string]*ts.Highlighter
	reg *tm.Registry
}

// Budget limits the time for many short pieces, such as the code blocks of a
// Markdown page.
type Budget struct{ end time.Time }

func NewBudget() Budget      { return Budget{time.Now().Add(limit)} }
func (b Budget) Spent() bool { return time.Now().After(b.end) }

// common languages by the names that Markdown files use for them.
var common = map[string]string{
	"sh": "sh", "bash": "sh", "shell": "sh", "zsh": "sh", "console": "sh", "js": "js", "javascript": "js", "jsx": "jsx",
	"ts": "ts", "typescript": "ts", "tsx": "tsx", "py": "py", "python": "py", "rb": "rb", "ruby": "rb", "go": "go",
	"golang": "go", "rust": "rs", "rs": "rs", "c": "c", "cpp": "cpp", "c++": "cpp", "cs": "cs", "csharp": "cs",
	"java": "java", "kotlin": "kt", "swift": "swift", "json": "json", "yaml": "yaml", "yml": "yaml", "toml": "toml",
	"html": "html", "css": "css", "sql": "sql", "diff": "diff", "md": "md", "markdown": "md", "xml": "xml",
}

// FileFor gives a file name that has a language's usual extension, because
// both engines choose by file name. It is empty for an unknown language.
func FileFor(lang string) string {
	lang = strings.ToLower(lang)
	if e := common[lang]; e != "" {
		return "x." + e
	}
	if lang == "" {
		return ""
	}
	if l := tsg.DetectLanguageByName(lang); l != nil && len(l.Extensions) > 0 {
		return "x." + strings.TrimPrefix(l.Extensions[0], ".")
	}
	return ""
}

type span struct{ a, b, c uint32 }

func known(e Engine, path string) bool {
	if e == TextMate {
		return tmg.ScopeForFilename(path) != ""
	}
	return tsg.DetectLanguage(path) != nil
}

func (c *Colourer) ranges(e Engine, path, src string) []span {
	if e == TextMate {
		return c.textMate(path, src)
	}
	return c.treeSitter(path, src)
}

func (c *Colourer) treeSitter(path, src string) (out []span) {
	l := tsg.DetectLanguage(path)
	if l == nil {
		return nil
	}
	h, ok := c.ts[l.Name]
	if !ok {
		h, _ = l.NewHighlighter(ts.WithHighlighterTimeoutMicros(uint64(limit.Microseconds())))
		if c.ts == nil {
			c.ts = map[string]*ts.Highlighter{}
		}
		c.ts[l.Name] = h
	}
	if h == nil {
		return nil
	}
	last := uint32(0)
	for _, r := range h.Highlight([]byte(src)) {
		if cl := class(r.Capture); cl != 0 && r.StartByte >= last {
			out = append(out, span{r.StartByte, r.EndByte, cl})
			last = r.EndByte
		}
	}
	return out
}

func (c *Colourer) textMate(path, src string) (out []span) {
	if c.reg == nil {
		c.reg = tm.NewRegistry(tm.RegistryOptions{LoadGrammar: tmg.Load})
	}
	sc := tmg.ScopeForFilename(path)
	if sc == "" {
		return nil
	}
	g, err := c.reg.LoadGrammar(sc)
	if err != nil || g == nil {
		return nil
	}
	var st *tm.StateStack
	end := time.Now().Add(limit)
	off := 0
	for _, l := range strings.SplitAfter(src, "\n") {
		left := time.Until(end)
		if left <= 0 {
			return nil
		}
		t := strings.TrimSuffix(l, "\n")
		r := g.TokenizeLineWithOptions(t, st, tm.TokenizeOptions{TimeLimit: left})
		st = r.RuleStack
		bo, ri := 0, 0
		pos := func(n int) int { // the engine counts characters, inloop bytes
			for ri < n && bo < len(t) {
				bo++
				for bo < len(t) && t[bo]&0xc0 == 0x80 {
					bo++
				}
				ri++
			}
			return bo
		}
		for _, k := range r.Tokens {
			a := pos(k.Start)
			b := pos(k.End)
			if cl := class(k.Category().String()); cl != 0 {
				out = append(out, span{uint32(off + a), uint32(off + b), cl})
			}
		}
		off += len(l)
	}
	return out
}

// Colour colours both complete sides of a file. Index 0 is the old side. It
// holds only lines whose colours differ from the new side. After a crash or a
// time limit the file stays plain.
func (c *Colourer) Colour(e Engine, path string, t *doc.Text) (res [2]Spans) {
	defer func() {
		if recover() != nil {
			res = [2]Spans{}
			*c = Colourer{} // its state cannot be trusted any more
		}
	}()
	if !known(e, path) {
		e = 1 - e
		if !known(e, path) {
			return
		}
	}
	for side := 1; side >= 0; side-- {
		var b strings.Builder
		var ids []int32
		b.Grow(len(t.Buf))
		changed := false
		for _, u := range t.Units {
			l := u.N
			if side == 0 {
				l = u.O
				changed = changed || l >= 0 && l != u.N
			}
			if l >= 0 {
				ids = append(ids, l)
				b.WriteString(t.Line(l))
				b.WriteByte('\n')
			}
		}
		if side == 0 && !changed { // nothing but shared lines
			break
		}
		began := time.Now()
		rs := c.ranges(e, path, b.String())
		if time.Since(began) > limit+limit/4 {
			return [2]Spans{} // an engine can pass its limit before it stops
		}
		res[side] = spread(t, ids, rs, side, &res[1])
	}
	return
}

// spread divides ranges of the whole text among its lines.
func spread(t *doc.Text, ids []int32, rs []span, side int, right *Spans) Spans {
	s := Spans{idx: make([]uint32, len(t.Lines)+1)}
	k, off := 0, uint32(0)
	prev := int32(-1)
	for _, id := range ids {
		for prev < id { // lines of the other side get no colours here
			prev++
			s.idx[prev] = uint32(len(s.data))
		}
		at, end := off, off+t.Lines[id].N
		from := len(s.data)
		for k < len(rs) && rs[k].b <= off {
			k++
		}
		for j := k; j < len(rs) && rs[j].a < end; j++ {
			a, z := max(rs[j].a, off), min(rs[j].b, end)
			if a > at && at > off {
				s.data = append(s.data, (at-off)<<4)
			}
			s.data = append(s.data, (a-off)<<4|rs[j].c)
			at = z
		}
		if at > off && at < end {
			s.data = append(s.data, (at-off)<<4)
		}
		if side == 0 { // drop what the new side already says
			if slices.Equal(s.data[from:], right.Line(id)) {
				s.data = s.data[:from]
			} else if len(s.data) == from {
				s.data = append(s.data, 0)
			}
		}
		off = end + 1
	}
	for int(prev) < len(t.Lines) {
		prev++
		s.idx[prev] = uint32(len(s.data))
	}
	s.data = slices.Clone(s.data)
	return s
}
