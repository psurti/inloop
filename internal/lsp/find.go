package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// Kind is what to look for.
type Kind int

const (
	Definition Kind = iota
	Implementation
	References
	Callers
	Callees
)

var asks = [...]struct{ method, can, what string }{
	Definition:     {"textDocument/definition", "definitionProvider", "definitions"},
	Implementation: {"textDocument/implementation", "implementationProvider", "implementations"},
	References:     {"textDocument/references", "referencesProvider", "references"},
	Callers:        {"callHierarchy/incomingCalls", "callHierarchyProvider", "callers"},
	Callees:        {"callHierarchy/outgoingCalls", "callHierarchyProvider", "callees"},
}

// Spot is a place in a file: a line, counted from 0, and bytes of it.
type Spot struct {
	Path           string
	Line, From, To int
	Call           bool // the place of a call. The function around it has a spot of its own
}

// Found holds the spots in order, and the text of each file they are in.
type Found struct {
	Spots []Spot
	Texts map[string]string
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type span struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type location struct {
	URI   string
	Range span
	// The same in another form, which some servers use without being asked.
	TargetURI            string
	TargetSelectionRange span
}

type locations []location

// UnmarshalJSON takes one location, or a list.
func (l *locations) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '{' {
		*l = make(locations, 1)
		return json.Unmarshal(b, &(*l)[0])
	}
	return json.Unmarshal(b, (*[]location)(l))
}

type function struct {
	URI            string
	SelectionRange span
}

// Find asks about the name at a byte of a line. text is what the file holds.
func (s *Server) Find(ctx context.Context, p *Pool, root string, k Kind, path, text string, line, off int) (*Found, error) {
	c, err := p.get(s, root)
	if err != nil {
		return nil, err
	}
	for _, ch := range []chan struct{}{c.ready, c.read} {
		select {
		case <-ch:
		case <-c.dead:
			return nil, c.reason()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if v := string(c.can[asks[k].can]); v == "" || v == "false" || v == "null" {
		return nil, fmt.Errorf("%s cannot find %s", s.Name, asks[k].what)
	}
	c.show(path, text)
	at := map[string]any{
		"textDocument": map[string]any{"uri": address(path)},
		"position":     position{line, c.count(lineOf(text, line), off)},
	}
	g := &gather{c: c, seen: map[Spot]bool{}, found: Found{Texts: map[string]string{path: text}}}
	if k < Callers {
		if k == References {
			at["context"] = map[string]any{"includeDeclaration": false}
		}
		var ls locations
		if err := c.call(ctx, asks[k].method, at, &ls); err != nil {
			return nil, err
		}
		for _, l := range ls {
			if l.TargetURI != "" {
				l.URI, l.Range = l.TargetURI, l.TargetSelectionRange
			}
			g.add(l.URI, l.Range, false)
		}
		return g.done()
	}
	var items []json.RawMessage // they go back as they came
	if err := c.call(ctx, "textDocument/prepareCallHierarchy", at, &items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("this is not the name of a function")
	}
	for _, it := range items {
		var calls []struct {
			From, To   function
			FromRanges []span
		}
		if err := c.call(ctx, asks[k].method, map[string]any{"item": it}, &calls); err != nil {
			return nil, err
		}
		for _, x := range calls {
			if k == Callees {
				g.add(x.To.URI, x.To.SelectionRange, false)
				continue
			}
			g.add(x.From.URI, x.From.SelectionRange, false)
			for _, r := range x.FromRanges {
				g.add(x.From.URI, r, true)
			}
		}
	}
	return g.done()
}

// show tells the server what a file holds, if it does not know yet.
func (c *client) show(path, text string) {
	c.mu.Lock()
	old, known := c.sent[path]
	c.sent[path] = text
	c.version++
	v := c.version
	c.mu.Unlock()
	d := map[string]any{"uri": address(path), "version": v}
	switch {
	case !known:
		d["languageId"], d["text"] = c.s.files[strings.ToLower(filepath.Ext(path))], text
		c.tell("textDocument/didOpen", map[string]any{"textDocument": d})
	case old != text:
		c.tell("textDocument/didChange", map[string]any{"textDocument": d, "contentChanges": []any{map[string]any{"text": text}}})
	}
}

func lineOf(text string, n int) string {
	for ; n > 0; n-- {
		_, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return ""
		}
		text = rest
	}
	l, _, _ := strings.Cut(text, "\n")
	return l
}

func units(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// count turns a byte of a line into the server's column.
func (c *client) count(line string, off int) (n int) {
	off = min(off, len(line))
	if c.bytes {
		return off
	}
	for _, r := range line[:off] {
		n += units(r)
	}
	return n
}

// offset is the opposite of count.
func (c *client) offset(line string, col int) int {
	if c.bytes {
		return max(0, min(col, len(line)))
	}
	for i, r := range line {
		if col <= 0 {
			return i
		}
		col -= units(r)
	}
	return len(line)
}

type gather struct {
	c     *client
	seen  map[Spot]bool
	lines map[string][]string
	found Found
	bad   error
}

const tooLarge = 20 << 20

func (g *gather) text(path string) (string, error) {
	if s, ok := g.found.Texts[path]; ok {
		return s, nil
	}
	i, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !i.Mode().IsRegular() || i.Size() > tooLarge {
		return "", fmt.Errorf("%s cannot be shown", filepath.Base(path))
	}
	b, err := os.ReadFile(path)
	g.found.Texts[path] = string(b)
	return string(b), err
}

func (g *gather) add(uri string, r span, call bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		g.bad = errors.New("the place is not in a file: " + uri)
		return
	}
	s, err := g.text(u.Path)
	if err != nil {
		g.bad = err
		return
	}
	if g.lines == nil {
		g.lines = map[string][]string{}
	}
	ls := g.lines[u.Path]
	if ls == nil {
		if s != "" { // a newline ends the last line, and starts no other
			ls = strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		}
		g.lines[u.Path] = ls
	}
	if r.Start.Line < 0 || r.Start.Line >= len(ls) {
		g.bad = errors.New(filepath.Base(u.Path) + " has changed meanwhile")
		return
	}
	l := strings.TrimSuffix(ls[r.Start.Line], "\r")
	p := Spot{Path: u.Path, Line: r.Start.Line, From: g.c.offset(l, r.Start.Character), To: len(l)}
	if r.End.Line == r.Start.Line {
		p.To = g.c.offset(l, r.End.Character)
	}
	for p.From > 0 && p.From < len(l) && !utf8.RuneStart(l[p.From]) {
		p.From--
	}
	if g.seen[p] {
		return
	}
	g.seen[p] = true
	p.Call = call
	g.found.Spots = append(g.found.Spots, p)
}

func (g *gather) done() (*Found, error) {
	if len(g.found.Spots) == 0 && g.bad != nil {
		return nil, g.bad
	}
	slices.SortStableFunc(g.found.Spots, func(a, b Spot) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.From, b.From))
	})
	return &g.found, nil
}
