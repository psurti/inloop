package view

import (
	"fmt"
	"html"
	"os"
	"strings"
	"testing"
)

// TestPicture writes the screen as a web page, to judge colours by eye:
// INLOOP_PICTURE=out.html INLOOP_REPO=path INLOOP_KEYS="2 enter" go test -run Picture ./internal/view
func TestPicture(t *testing.T) {
	out := os.Getenv("INLOOP_PICTURE")
	if out == "" {
		t.Skip("INLOOP_PICTURE is not set")
	}
	d := start(t, os.Getenv("INLOOP_REPO"), 170, 44)
	for _, k := range strings.Fields(os.Getenv("INLOOP_KEYS")) {
		d.press(k)
	}
	f := d.Frame()
	var b strings.Builder
	fmt.Fprintf(&b, "<meta charset=utf8><body style='margin:0;background:#%06x'><pre style='margin:0;font:13px/17px Menlo'>", f.Theme.RGB(bgMain))
	for i, c := range f.C {
		w := "normal"
		if c.St.Bold {
			w = "bold"
		}
		fmt.Fprintf(&b, "<span style='color:#%06x;background:#%06x;font-weight:%s'>%s</span>", f.Theme.RGB(c.St.FG), f.Theme.RGB(c.St.BG), w, html.EscapeString(c.S))
		if i%f.W == f.W-1 {
			b.WriteByte('\n')
		}
	}
	os.WriteFile(out, []byte(b.String()), 0o644)
}
