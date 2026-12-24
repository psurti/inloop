package term

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zm/internal/view"
)

func TestLineArgs(t *testing.T) {
	for _, c := range []struct {
		editor, want string
		known        bool
	}{
		{"vim", "+40 /a b", true}, {"/usr/bin/nano -w", "+40 /a b", true}, {"emacsclient -nw", "+40 /a b", true},
		{"code --wait", "--goto /a b:40", true}, {"zed --wait", "/a b:40", true},
		{`"/Applications/My Editor/bin/code" -w`, "--goto /a b:40", true}, {`/Apps/My\ Editor/hx`, "/a b:40", true},
		{"strange", "/a b", false}, {"", "/a b", false},
	} {
		a, ok := lineArgs(c.editor, "/a b", 40)
		if strings.Join(a, " ") != c.want || ok != c.known {
			t.Errorf("%s: %q %v", c.editor, a, ok)
		}
	}
	if a, ok := lineArgs("strange", "/a", 0); len(a) != 1 || !ok {
		t.Error("without a line there is nothing to report")
	}
}

func TestEditRunsThroughTheShell(t *testing.T) {
	d := t.TempDir()
	out := filepath.Join(d, "out")
	ed := filepath.Join(d, "vi")
	os.WriteFile(ed, []byte("#!/bin/sh\nprintf '%s|' \"$@\" > '"+out+"'\n"), 0o755)
	if _, err := edit(&view.Edit{Command: ed + " -x", Path: "/tmp/$(touch bad) 'q'", Line: 7}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "-x|+7|/tmp/$(touch bad) 'q'|" {
		t.Errorf("the editor got %q", b)
	}
	if note, err := edit(&view.Edit{Command: "false", Path: "/x", Line: 7}); err == nil || !strings.Contains(note, "7") {
		t.Errorf("%q %v", note, err)
	}
}

func TestWaitArg(t *testing.T) {
	for in, want := range map[string]string{
		"vim": "", "nano": "", "emacsclient -t": "",
		"code": "--wait", "/usr/local/bin/zed": "--wait", `"/Applications/My Apps/subl" -n`: "--wait",
		"code --wait": "", "subl -w": "", "gvim": "--nofork", "mvim -f": "",
	} {
		if got := waitArg(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
