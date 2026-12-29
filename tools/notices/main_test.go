package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNotices(t *testing.T) {
	mods, err := linked("github.com/psurti/inloop")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := write(&b, mods, []string{"jq", "nim"}, []string{"hcl (MPL-2.0): https://example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"\nGo: LICENSE\n",
		"\n  hcl (MPL-2.0): https://example.com\n",
		"does not contain these: jq, nim.\n",
		"/tcell/v3 ",
		": raster/fonts/OFL.txt\n",       // beside an embedded font
		": grammars/NOTICE\n",            // in the folder of a package
		": THIRD_PARTY_NOTICES\n",        // for the grammars of Tree-sitter
		"SIL OPEN FONT LICENSE",          // the text itself
		"Copyright 2009 The Go Authors.", // the text itself
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the notices lack %q", want)
		}
	}
	if strings.Contains(b.String(), "webfiles/") {
		t.Error("the notices have a license of files that are not linked")
	}
}

func TestNoLicense(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"NOTICE", "license.go", "licenses.json"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := module{name: "example.com/bare v1.0.0", dir: dir}
	if err := m.add(dir, nil); err != nil {
		t.Fatal(err)
	}
	if err := write(&strings.Builder{}, []module{m}, nil, nil); err == nil || !strings.Contains(err.Error(), "example.com/bare v1.0.0 has no license") {
		t.Fatalf("a module without a license gave %v", err)
	}
}

func TestGrammars(t *testing.T) {
	mods, err := linked("github.com/psurti/inloop")
	if err != nil {
		t.Fatal(err)
	}
	without, err := grammars(mods)
	if !strings.Contains(os.Getenv("GOFLAGS"), "grammar_subset") { // not run by make
		if err == nil || !strings.Contains(err.Error(), "jq (GPL-3.0)") {
			t.Fatalf("all grammars are compiled in, and it says %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"caddy", "disassembly", "jq", "nim"}; !slices.Equal(without, want) {
		t.Errorf("without %v, want %v", without, want)
	}
	i := slices.IndexFunc(mods, func(m module) bool { return slices.Contains(m.embedded, "grammar_blobs/go.bin") })
	if i < 0 {
		t.Fatal("the grammar of Go is missing")
	}
	mods[i].embedded = append(mods[i].embedded, "grammar_blobs/nim.bin")
	if _, err := grammars(mods); err == nil || !strings.Contains(err.Error(), "nim (MPL-2.0)") {
		t.Errorf("with the grammar of Nim it says %v", err)
	}
}

func TestTextMate(t *testing.T) {
	mods, err := linked("github.com/psurti/inloop")
	if err != nil {
		t.Fatal(err)
	}
	sources, err := textMate(mods)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"hcl", "terraform"} {
		if !slices.ContainsFunc(sources, func(s string) bool {
			return strings.HasPrefix(s, name+" (MPL-2.0): https://github.com/hashicorp/syntax/blob/")
		}) {
			t.Errorf("no source of %s in %q", name, sources)
		}
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "grammars"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ list, want string }{
		{"| `a` | `source.a` | GPL-3.0 | [a](https://example.com/a) (`1`) |\n", "a must not be in inloop"},
		{"| `a` | `source.a` | MPL-2.0 | unknown |\n", "a must not be in inloop"},
		{"| `b` | `source.b` | MIT | [b](https://example.com/b) (`1`) |\n", "does not list the license of data/a.json.gz"},
	} {
		if err := os.WriteFile(filepath.Join(dir, "grammars", "MANIFEST.md"), []byte(c.list), 0o644); err != nil {
			t.Fatal(err)
		}
		m := module{name: "github.com/eugenioenko/textmate-go v1.0.0", dir: dir, embedded: []string{"data/a.json.gz"}}
		if _, err := textMate([]module{m}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q gave %v", c.list, err)
		}
	}
}
