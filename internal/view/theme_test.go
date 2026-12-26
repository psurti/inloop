package view

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"zm/internal/colour"
	"zm/internal/git"
	"zm/internal/page"
	"zm/internal/testrepo"
)

// These are the colours from before zm had a second theme.
func TestOneDarkIsUnchanged(t *testing.T) {
	for r, want := range [roles]shade{
		bgMain:      {0x282c33, 236},
		bgPanel:     {0x2f343e, 237},
		bgCur:       {0x383c43, 239},
		bgCurPanel:  {0x363c46, 239},
		bgSel:       {0x454a56, 241},
		bgAdd:       {0x323d36, 22},
		bgAddCur:    {0x424d46, 65},
		bgAddHi:     {0x446246, 28},
		bgDel:       {0x433238, 52},
		bgDelCur:    {0x534248, 95},
		bgDelHi:     {0x703c42, 88},
		bgOurs:      {0x2f3d38, 23},
		bgOursCur:   {0x3f4d48, 66},
		bgTheirs:    {0x2c3a4d, 17},
		bgTheirsCur: {0x3c4a5d, 60},
		bgMarker:    {0x3b414d, 240},
		bgBlank:     {0x2c3038, 235},
		bgMatch:     {0x5c5230, 58},
		bgMatchCur:  {0x9a7b2c, 136},
		bgPick:      {0x3e4f73, 25},
		fgText:      {0xdce0e5, 254},
		fgMuted:     {0x878a98, 245},
		fgAdd:       {0xa1c181, 144},
		fgDel:       {0xd07277, 168},
		fgWarn:      {0xdec184, 180},
		fgAccent:    {0x74ade8, 110},
		fgPlain:     {0xacb2be, 249},
		fgComment:   {0x5d636f, 243},
		fgString:    {0xa1c181, 144},
		fgKeyword:   {0xb477cf, 140},
		fgFunc:      {0x73ade9, 74},
		fgType:      {0x6eb4bf, 73},
		fgNumber:    {0xbf956a, 137},
		fgProp:      {0xd07277, 168},
		fgPunct:     {0xb2b9c6, 250},
	} {
		if got := OneDark.set[r]; got != want {
			t.Errorf("role %d: %06x %d, not %06x %d", r, got.rgb, got.low, want.rgb, want.low)
		}
	}
}

func TestThemesAreComplete(t *testing.T) {
	for _, th := range []*Theme{OneDark, OneLight} {
		for r, s := range th.set {
			if s.rgb == 0 || s.low < 16 { // a terminal's user can change the first 16
				t.Errorf("%s has no colour for role %d", th.Name, r)
			}
		}
	}
}

func TestThemesIn256Colours(t *testing.T) {
	groups := [][]Role{{bgMain, bgAdd, bgDel, bgAddHi, bgDelHi, bgMatch, bgMatchCur}, {bgCur, bgAddCur, bgDelCur}, {bgPanel, bgSel}, {bgOurs, bgTheirs, bgMarker},
		{bgAdd, bgAddCur, bgAddHi}, {bgDel, bgDelCur, bgDelHi}, {bgOurs, bgOursCur}, {bgTheirs, bgTheirsCur}, {bgMain, bgCur, bgPick}}
	for _, th := range []*Theme{OneDark, OneLight} {
		for _, g := range groups {
			seen := map[uint8]bool{}
			for _, r := range g {
				if n := th.Low(r); seen[n] {
					t.Errorf("%s: role %d has the same colour as another", th.Name, r)
				} else {
					seen[n] = true
				}
			}
		}
	}
}

// contrast is the ratio that the web's accessibility rules define, from 1 to 21.
func contrast(a, b uint32) float64 {
	l := func(c uint32) float64 {
		part := func(v uint32) float64 {
			x := float64(v&255) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*part(c>>16) + 0.7152*part(c>>8) + 0.0722*part(c) + 0.05
	}
	return max(l(a), l(b)) / min(l(a), l(b))
}

// rgbOf gives one of the 256 colours, from the 17th on.
func rgbOf(n uint8) uint32 {
	if n >= 232 {
		return (8 + 10*uint32(n-232)) * 0x010101
	}
	step := func(i uint8) uint32 {
		if i == 0 {
			return 0
		}
		return 55 + 40*uint32(i)
	}
	n -= 16
	return step(n/36)<<16 | step(n/6%6)<<8 | step(n%6)
}

func TestOneLightIsReadable(t *testing.T) {
	for fg := fgText; fg < roles; fg++ {
		for bg := bgMain; bg < fgText; bg++ {
			if bg == bgMatchCur && fg != fgText {
				continue // it always has normal text
			}
			full, low := 3.0, 3.0
			switch {
			case fg == fgText:
				full, low = 7, 4.5
			case fg == fgComment:
				full, low = 2.5, 2.5
				if bg == bgMain || bg == bgAdd || bg == bgDel {
					full = 3
				}
			case bg == bgMain, fg < fgPlain && bg == bgPanel, fg >= fgPlain && (bg == bgAdd || bg == bgDel):
				full = 4.5
			}
			if c := contrast(OneLight.RGB(fg), OneLight.RGB(bg)); c < full {
				t.Errorf("text %d on %d has a contrast of %.2f, not %.1f", fg, bg, c, full)
			}
			if c := contrast(rgbOf(OneLight.Low(fg)), rgbOf(OneLight.Low(bg))); c < low {
				t.Errorf("text %d on %d has a contrast of %.2f in 256 colours, not %.1f", fg, bg, c, low)
			}
		}
	}
}

// T changes the theme everywhere, saves it, and moves nothing.
func TestSwitchingThemes(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.go", "package a\n")
	put(t, g.Dir+"/b.md", "# B\n\nText.\n")
	check := func(name string, d *driver) {
		t.Helper()
		was := d.Frame()
		d.press("T").has("Theme: One Light")
		d.press("T").has("Theme: One Dark")
		d.press("T").has("Theme: One Light")
		if len(d.themes) != 3 || d.themes[0] != OneLight || d.themes[1] != OneDark || d.themes[2] != OneLight {
			t.Errorf("%s: saved %v", name, d.themes)
		}
		now := d.Frame()
		if was.Theme != OneDark || now.Theme != OneLight {
			t.Errorf("%s: the frame has the wrong theme", name)
		}
		for i, c := range now.C[:(now.H-1)*now.W] { // the last row has the message
			if c != was.C[i] {
				t.Fatalf("%s: row %d changed:\n%s", name, i/now.W, now.Dump())
			}
		}
	}
	check("diff", start(t, g.Dir, 120, 30))
	d := start(t, g.Dir, 120, 30)
	d.press("tab")
	check("sidebar", d)
	check("path", readAt(t, g.Dir+"/b.md", 120, 30))
	d = start(t, conflict(t).Dir, 120, 30)
	d.press("R")
	if d.mg == nil {
		t.Fatal("the conflict screen is closed")
	}
	check("conflict", d)

	d = start(t, g.Dir, 120, 30)
	d.press("/", "T")
	if d.theme != OneDark || d.query != "T" {
		t.Errorf("a search got %q", d.query)
	}
	d.press("ctrl+g")
	d.hooks.Mono = true
	d.press("T").has("NO_COLOR has turned colour off")
	if d.theme != OneDark || d.themes != nil {
		t.Error("the theme changed without colour")
	}
}

// pictured opens a page with a diagram, where diagrams are pictures.
func pictured(t *testing.T, source string) (d *driver, shown func() *page.Picture) {
	g := testrepo.New(t)
	g.Write("d.md", "# D\n\n```mermaid\n"+source+"```\n\nEnd.\n")
	d = start(t, g.Dir, 120, 60)
	d.SetCell(page.Cell{W: 18, H: 34})
	d.press("v")
	return d, func() *page.Picture {
		for _, c := range d.Frame().C {
			if c.Pic != nil {
				return c.Pic
			}
		}
		return nil
	}
}

func TestPicturesFollowTheTheme(t *testing.T) {
	d, shown := pictured(t, "sequenceDiagram\n  Alice->>Bob: Hello there\n")
	dark, text := shown(), d.screen()
	if dark == nil {
		t.Fatalf("no picture:\n%s", text)
	}
	d.Key("T")
	if shown() != dark || d.Ready() {
		t.Error("the old picture must stay while the new one is drawn")
	}
	d.settle()
	light := shown()
	if light == nil || light == dark || light.Rows != dark.Rows || light.Cols != dark.Cols {
		t.Fatalf("%v is no light picture", light)
	}
	d.press("T")
	if shown() != dark {
		t.Error("the dark picture is not used again")
	}
	drawings.Clear()
	d.change([]int{0}, func() {}) // now it is drawn for the first time
	d.Key("T")
	d.Key("T")
	d.Key("T")
	d.settle()
	if p := shown(); p == nil || p == light || len(d.lay[0].page.redo) > 0 {
		t.Error("the picture is not one of the last theme")
	}
	drawings.Range(func(k, v any) bool {
		if v.(*page.Drawing).Pic == shown() && !k.(page.Want).Light {
			t.Error("the picture is the dark one")
		}
		return true
	})
}

func TestPictureThatCannotBeRedrawn(t *testing.T) {
	d, shown := pictured(t, "sequenceDiagram\n  Alice->>Bob: Hello there\n")
	dark := shown()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	d.helper = page.NewHelper(gone)
	d.press("T")
	if dark == nil || shown() != dark {
		t.Error("the old picture is gone")
	}
	if !d.Ready() {
		t.Error("zm still waits for a picture")
	}
}

// A diagram that cannot be a picture is text, which has no colours of its own.
func TestTextDiagramIsNotRedrawn(t *testing.T) {
	d, shown := pictured(t, "flowchart LR\n  A[\u65e5\u672c] --> B[ok]\n")
	if shown() != nil {
		t.Fatal("it is a picture")
	}
	d.has("\u65e5\u672c")
	rows := d.total()
	d.Key("T")
	if len(d.drawing) > 0 || d.total() != rows || !d.Ready() {
		t.Errorf("%d drawings, %d rows instead of %d", len(d.drawing), d.total(), rows)
	}
	d.hasNot("flowchart LR")
}

// A long page is laid out by several goroutines, which all find pictures to
// draw again. The race detector watches them.
func TestThemeOnALongPage(t *testing.T) {
	g := testrepo.New(t)
	var b strings.Builder
	const n = 8
	for i := range n {
		fmt.Fprintf(&b, "```mermaid\nsequenceDiagram\n  A->>B: %d\n```\n\n%s", i, strings.Repeat("Words.\n\n", 400))
	}
	g.Write("d.md", b.String())
	d := start(t, g.Dir, 120, 30)
	d.SetCell(page.Cell{W: 18, H: 34})
	d.press("v")
	rows := d.total()
	for range 5 {
		d.Key("T")
		if got := len(d.lay[0].page.redo); got != n {
			t.Errorf("%d pictures to draw again, not %d", got, n)
		}
		d.settle()
		if len(d.lay[0].page.redo) > 0 || d.total() != rows {
			t.Errorf("%d pictures are left, and %d rows instead of %d", len(d.lay[0].page.redo), d.total(), rows)
		}
		drawings.Range(func(k, _ any) bool { // so that the next theme is drawn again
			if k.(page.Want).Light != d.cfg.light {
				drawings.Delete(k)
			}
			return true
		})
	}
}

func TestStartingWithTheSavedTheme(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.go", "package a\n")
	r, err := git.Open(context.Background(), g.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var saved []*Theme
	d := &driver{t: t}
	d.App = New(r, colour.TreeSitter, Hooks{Theme: OneLight, SaveTheme: func(th *Theme) { saved = append(saved, th) }, Helper: page.NewHelper(context.Background()), Support: support(t)})
	t.Cleanup(func() { d.Close(); close(d.paint) })
	d.Resize(120, 30)
	d.Start()
	d.settle()
	if d.Frame().Theme != OneLight || saved != nil {
		t.Errorf("zm starts with %s, and saved %v", d.Frame().Theme.Name, saved)
	}
	d.press("T").has("Theme: One Dark")
	if d.Frame().Theme != OneDark || len(saved) != 1 || saved[0] != OneDark {
		t.Errorf("T gives %s, and saved %v", d.Frame().Theme.Name, saved)
	}
}

// Several rows of this picture stand for the same place in its short source.
func TestThemeKeepsTheRowInAPicture(t *testing.T) {
	d, shown := pictured(t, "pie\n\"a\":1\n")
	if shown() == nil {
		t.Fatal("no picture")
	}
	d.Resize(120, 14) // so that the page can scroll
	d.settle()
	for y := range d.total() {
		drawings.Range(func(k, _ any) bool {
			if k.(page.Want).Light != d.cfg.light {
				drawings.Delete(k)
			}
			return true
		})
		d.moveTo(y)
		d.settle()
		cur, top := d.cur, d.top
		d.Key("T")
		if d.cur != cur || d.top != top {
			t.Errorf("T moved row %d to %d, and the top from %d to %d", cur, d.cur, top, d.top)
		}
		cur, top = d.cur, d.top
		d.settle()
		if d.cur != cur || d.top != top {
			t.Errorf("the new picture moved row %d to %d, and the top from %d to %d", cur, d.cur, top, d.top)
		}
	}
}
