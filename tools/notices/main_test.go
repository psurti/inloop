package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotices(t *testing.T) {
	mods, err := linked("github.com/psurti/inloop")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := write(&b, mods); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"\nGo: LICENSE\n",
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
	if err := write(&strings.Builder{}, []module{m}); err == nil || !strings.Contains(err.Error(), "example.com/bare v1.0.0 has no license") {
		t.Fatalf("a module without a license gave %v", err)
	}
}
