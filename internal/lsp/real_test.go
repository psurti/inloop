package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The servers that are installed answer as inloop expects. The others are skipped.
func TestRealServers(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	for _, x := range []struct {
		main  string
		files map[string]string
	}{
		{"a.go", map[string]string{
			"go.mod": "module example.com/x\n\ngo 1.21\n",
			"a.go":   "package x\n\n/* \U0001F600 */ func Load() int { return deep() }\n\nfunc deep() int { return 1 }\n",
			"b.go":   "package x\n\nfunc Use() int { return /* \U0001F600 */ Load() }\n",
		}},
		{"a.ts", map[string]string{
			"tsconfig.json": "{}",
			"a.ts":          "/* \U0001F600 */ export function Load() { return deep(); }\n\nfunction deep() { return 1; }\n",
			"b.ts":          "import { Load } from './a';\n\nexport function Use() { return /* \U0001F600 */ Load(); }\n",
		}},
		{"a.py", map[string]string{
			"a.py": "def Load(): return deep()\n\ndef deep(): return 1\n",
			"b.py": "from a import Load\n\ndef Use(): return '\U0001F600', Load()\n",
		}},
	} {
		t.Run(x.main, func(t *testing.T) {
			s, err := For(x.main)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.find(); err != nil {
				t.Skip(err)
			}
			dir, _ := filepath.EvalSymlinks(t.TempDir())
			dir = filepath.Join(dir, "with space") // as in some folders of macOS
			os.Mkdir(dir, 0o755)
			for n, text := range x.files {
				os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			var p Pool
			defer p.Close()
			text := x.files[x.main]
			ask := func(k Kind, word string) string {
				t.Helper()
				i := strings.Index(text, word)
				line := strings.Count(text[:i], "\n")
				f, err := s.Find(ctx, &p, dir, k, filepath.Join(dir, x.main), text, line, i-strings.LastIndex(text[:i], "\n")-1)
				if err != nil {
					return err.Error()
				}
				var out []string
				for _, at := range f.Spots {
					l := lineOf(f.Texts[at.Path], at.Line)
					w := strings.TrimSuffix(filepath.Base(at.Path), filepath.Ext(at.Path)) + ":" + l[at.From:at.To]
					if at.Call {
						w += "()"
					}
					out = append(out, w)
				}
				return strings.Join(out, " ")
			}
			for _, q := range []struct {
				k          Kind
				word, want string
			}{
				{Definition, "deep()", "a:deep"},
				{Callers, "Load", "b:Use b:Load()"},
				{Callees, "Load", "a:deep"},
			} {
				if got := ask(q.k, q.word); !strings.Contains(got, q.want) {
					t.Errorf("%s of %s: %q", asks[q.k].what, q.word, got)
				}
			}
			if got := ask(References, "Load"); !strings.HasSuffix(got, "b:Load") {
				t.Errorf("references: %q", got)
			}
		})
	}
}
