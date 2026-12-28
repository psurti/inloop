package page

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"golang.org/x/image/font/sfnt"
)

var normal = Cell{18, 34}

func TestLettersAreInTheFont(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/zkrebbekx/go-mermaid").Output()
	if err != nil {
		t.Skip("go is not there to find the font")
	}
	for _, n := range []string{"Regular", "Bold"} {
		b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "raster", "fonts", "Arimo-"+n+".ttf"))
		if err != nil {
			t.Fatal(err)
		}
		f, err := sfnt.Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		var buf sfnt.Buffer
		for r := rune(' '); r <= unicode.MaxRune; r++ {
			if g, _ := f.GlyphIndex(&buf, r); g == 0 && unicode.Is(letters, r) {
				t.Errorf("%s has no %U", n, r)
			}
		}
	}
}

func TestPictures(t *testing.T) {
	flow := func(label string) string { return "flowchart LR\n  A[" + label + "] --> B[Two]\n" }
	long := "flowchart LR\n"
	for i := range 40 {
		long += fmt.Sprintf("  a%d[Station number %d] --> a%d[Station number %d]\n", i, i, i+1, i+1)
	}
	huge := "sequenceDiagram\n" + strings.Repeat("  A->>B: Hi\n", 900)
	for _, c := range []struct {
		name, src string
		w         int
		cell      Cell
		picture   bool
	}{
		{"plain", flow("One"), 100, normal, true},
		{"points", flow("One"), 100, Cell{8, 17}, true},
		{"European letters", flow("Größe, Ελλάδα, Привет → €"), 100, normal, true},
		{"Japanese", flow("日本語"), 100, normal, false},
		{"emoji", flow("ok 👍"), 100, normal, false},
		{"check mark", flow("done ✓"), 100, normal, false},
		{"double arrow", flow("a ⇒ b"), 100, normal, false},
		{"Arabic", flow("مرحبا"), 100, normal, false},
		{"joined accent", flow("e\u0301"), 100, normal, false},
		{"wide", long, 100, normal, true},
		{"huge", huge, 100, normal, false},
		{"mistake", "flowchart LR\n  A[One --> B\n", 100, normal, false},
		{"unknown", "wibble\n", 100, normal, false},
	} {
		began := time.Now()
		g := drawPicture(c.src, c.w, c.cell, Dark)
		t.Logf("%s: %v", c.name, time.Since(began))
		if (g.Pic != nil) != c.picture {
			t.Errorf("%s: picture is %v, %q", c.name, g.Pic != nil, g.Reason)
			continue
		}
		if g.Turned != (c.name == "wide") {
			t.Errorf("%s: turned is %v", c.name, g.Turned)
		}
		p := g.Pic
		if p == nil {
			if text := drawDiagram(c.src, c.w); text.Reason != g.Reason || len(text.Lines) != len(g.Lines) {
				t.Errorf("%s: differs from the text drawing: %q, %q", c.name, g.Reason, text.Reason)
			}
			continue
		}
		img, err := png.Decode(bytes.NewReader(p.PNG))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != p.W || b.Dy() != p.H || p.W%p.Cols != 0 || p.H%p.Rows != 0 || p.Cols > c.w {
			t.Errorf("%s: %v %d %d %d %d", c.name, b, p.W, p.H, p.Cols, p.Rows)
		}
	}
}

func TestHiddenCopyDrawsPictures(t *testing.T) {
	h := NewHelper(context.Background())
	w := Want{Src: "flowchart LR\n  A[One] --> B[Two]\n", W: 100, Cell: normal}
	if g := h.Draw(w); g.Pic == nil {
		t.Errorf("%+v", g)
	}
	w.Cell = Cell{}
	if g := h.Draw(w); g.Pic != nil || len(g.Lines) == 0 {
		t.Errorf("%+v", g)
	}
}

func TestSizeLimitComesFirst(t *testing.T) {
	began := time.Now()
	for _, box := range []string{"0 0 inf inf", "0 0 nan 1", "0 0 -1 5", "0 0 1 1e12"} {
		if _, err := paint([]byte(`<svg viewBox="`+box+`"></svg>`), 100, normal, oneDark.canvas); err == nil {
			t.Errorf("%s was painted", box)
		}
	}
	if d := time.Since(began); d > time.Second {
		t.Error(d)
	}
}

// A theme changes the colours of a picture, but not its size.
func TestLightPictures(t *testing.T) {
	h := NewHelper(context.Background())
	w := Want{Src: "flowchart LR\n  A[One] --> B[Two]\n", W: 100, Cell: normal}
	dark := h.Draw(w)
	w.Look = Light
	light := h.Draw(w)
	w.Look = White
	white := h.Draw(w)
	if dark.Pic == nil || light.Pic == nil || dark.Pic.Cols != light.Pic.Cols || dark.Pic.Rows != light.Pic.Rows {
		t.Fatalf("%+v %+v", dark, light)
	}
	if white.Pic == nil || white.Pic.Cols != dark.Pic.Cols || white.Pic.Rows != dark.Pic.Rows {
		t.Fatalf("%+v %+v", dark, white)
	}
	for _, x := range []struct {
		p    *Picture
		want uint32
	}{{dark.Pic, 0x282c33}, {light.Pic, 0xfafafa}, {white.Pic, 0xffffff}} {
		img, err := png.Decode(bytes.NewReader(x.p.PNG))
		if err != nil {
			t.Fatal(err)
		}
		if r, g, b, _ := img.At(0, 0).RGBA(); r>>8<<16|g>>8<<8|b>>8 != x.want {
			t.Errorf("the corner is %02x%02x%02x, not %06x", r>>8, g>>8, b>>8, x.want)
		}
	}
}
