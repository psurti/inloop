package testrepo

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Gopls puts a stand-in for Go's language server first in PATH. It knows only
// functions that start a line. It does not answer about Hang, and ends when it
// is asked about Crash. The program must call Child when it starts.
func Gopls(t testing.TB) {
	t.Helper()
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gopls"), fmt.Appendf(nil, "#!/bin/sh\nINLOOP_TEST_GOPLS=1 exec %q\n", me), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

type spot struct {
	path           string
	line, from, to int
}

func (s spot) span() any {
	return map[string]any{"start": map[string]int{"line": s.line, "character": s.from}, "end": map[string]int{"line": s.line, "character": s.to}}
}

func (s spot) uri() string { return (&url.URL{Scheme: "file", Path: s.path}).String() }

func (s spot) item() any {
	return map[string]any{"uri": s.uri(), "range": s.span(), "selectionRange": s.span()}
}

var function = regexp.MustCompile(`^func (\w+)`)

// Child does not return if this process is the stand-in.
func Child() {
	if os.Getenv("INLOOP_TEST_GOPLS") == "" {
		return
	}
	defer os.Exit(0)
	root, _ := os.Getwd()
	files := map[string][]string{}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".go") {
			b, _ := os.ReadFile(p)
			files[p] = strings.Split(string(b), "\n")
		}
		return nil
	})
	// each visits the uses of a name, or of all names, with the function around them.
	each := func(name string, fn func(at, in spot, word string, def bool)) {
		for p, ls := range files {
			in := spot{path: p}
			for i, l := range ls {
				start := -1
				if m := function.FindStringSubmatchIndex(l); m != nil {
					in, start = spot{p, i, m[2], m[3]}, m[2]
				}
				for _, w := range regexp.MustCompile(`\w+`).FindAllStringIndex(l, -1) {
					if word := l[w[0]:w[1]]; name == "" || word == name {
						fn(spot{p, i, w[0], w[1]}, in, word, w[0] == start)
					}
				}
			}
		}
	}
	r := bufio.NewReader(os.Stdin)
	for {
		n := 0
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if l == "\r\n" {
				break
			}
			fmt.Sscanf(l, "Content-Length: %d", &n)
		}
		b := make([]byte, n)
		io.ReadFull(r, b)
		type where struct {
			TextDocument struct{ URI, Text string }
			Position     struct{ Line, Character int }
			Item         *struct {
				URI            string
				SelectionRange struct{ Start struct{ Line, Character int } }
			}
		}
		var m struct {
			ID     json.RawMessage
			Method string
			Params where
		}
		json.Unmarshal(b, &m)
		if it := m.Params.Item; it != nil {
			m.Params.TextDocument.URI, m.Params.Position = it.URI, it.SelectionRange.Start
		}
		name := ""
		if u, err := url.Parse(m.Params.TextDocument.URI); err == nil && u.Path != "" {
			if s := m.Params.TextDocument.Text; s != "" {
				files[u.Path] = strings.Split(s, "\n")
			}
			at := m.Params.Position
			if ls := files[u.Path]; at.Line < len(ls) {
				for _, w := range regexp.MustCompile(`\w+`).FindAllStringIndex(ls[at.Line], -1) {
					if w[0] <= at.Character && at.Character <= w[1] {
						name = ls[at.Line][w[0]:w[1]]
					}
				}
			}
		}
		if m.ID == nil || name == "Hang" {
			continue
		}
		if name == "Crash" {
			fmt.Fprintln(os.Stderr, "panic: out of ideas")
			os.Exit(2)
		}
		res := []any{}
		var answer any
		switch m.Method {
		case "initialize":
			answer = map[string]any{"capabilities": map[string]any{"positionEncoding": "utf-8", "definitionProvider": true,
				"referencesProvider": map[string]any{}, "callHierarchyProvider": true}}
		case "textDocument/definition", "textDocument/prepareCallHierarchy":
			each(name, func(at, _ spot, _ string, def bool) {
				if def {
					res = append(res, at.item())
				}
			})
		case "textDocument/references":
			each(name, func(at, _ spot, _ string, def bool) {
				if !def {
					res = append(res, at.item())
				}
			})
		case "callHierarchy/incomingCalls":
			each(name, func(at, in spot, _ string, def bool) {
				if !def && in.to > 0 {
					res = append(res, map[string]any{"from": in.item(), "fromRanges": []any{at.span()}})
				}
			})
		case "callHierarchy/outgoingCalls":
			called := map[string]bool{}
			each("", func(at, in spot, word string, def bool) {
				if ls := files[at.path]; !def && in.to > 0 && ls[in.line][in.from:in.to] == name {
					called[word] = true
				}
			})
			each("", func(at, _ spot, word string, def bool) {
				if def && called[word] {
					res = append(res, map[string]any{"to": at.item(), "fromRanges": []any{}})
				}
			})
		}
		if answer == nil {
			answer = res
		}
		b, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": answer})
		fmt.Printf("Content-Length: %d\r\n\r\n%s", len(b), b)
	}
}
