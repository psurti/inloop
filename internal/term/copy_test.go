package term

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCopiers(t *testing.T) {
	for _, x := range []struct {
		system string
		env    map[string]string
		want   string
	}{
		{"darwin", map[string]string{"DISPLAY": ":0"}, "[[pbcopy]]"},
		{"linux", nil, "[]"},
		{"linux", map[string]string{"DISPLAY": ":0"}, "[[xclip -selection clipboard] [xsel --clipboard --input]]"},
		{"linux", map[string]string{"DISPLAY": ":0", "WAYLAND_DISPLAY": "wayland-0"}, "[[wl-copy] [xclip -selection clipboard] [xsel --clipboard --input]]"},
	} {
		if got := fmt.Sprint(copiers(x.system, func(k string) string { return x.env[k] })); got != x.want {
			t.Errorf("%s %v: %s", x.system, x.env, got)
		}
	}
	if s := askTerminal("a\u00e9\x1b"); s != "\x1b]52;c;YcOpGw==\x1b\\" {
		t.Errorf("%q", s)
	}
}

// The first command that works gets the text. No test may change the real clipboard.
func TestCopyRuns(t *testing.T) {
	bin := t.TempDir()
	out := filepath.Join(bin, "out")
	good, bad := "xsel", "xclip"
	if runtime.GOOS == "darwin" {
		good, bad = "pbcopy", ""
	}
	t.Setenv("PATH", bin)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":0")
	if bad != "" {
		os.WriteFile(filepath.Join(bin, bad), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	}
	os.WriteFile(filepath.Join(bin, good), []byte("#!/bin/sh\n/bin/cat > '"+out+"'\n"), 0o755)
	const text = "one\n\ttwo \u65e5\u672c"
	if err := Copy(text); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != text {
		t.Errorf("%q", b)
	}
}
