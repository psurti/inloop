package view

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// These are the colours from before inloop had a second theme.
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
		bgCode:      {0x454a56, 241}, // as bgSel
		bgBlock:     {0x2f343e, 237}, // as bgPanel
		bgStripe:    {0x282c33, 236}, // as bgMain
		bgNote:      {0x282c33, 236}, // not used
		bgTip:       {0x282c33, 236}, // not used
		bgKey:       {0x282c33, 236}, // not used
		bgCare:      {0x282c33, 236}, // not used
		bgWarn:      {0x282c33, 236}, // not used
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
		fgHead:      {0x74ade8, 110}, // as fgAccent
		fgUnder:     {0x74ade8, 110}, // as fgAccent
		fgRule:      {0x878a98, 245}, // as fgMuted
		fgCode:      {0xa1c181, 144}, // as fgAdd
		fgLink:      {0xdce0e5, 254}, // as fgText
		fgBullet:    {0x74ade8, 110}, // as fgAccent
		fgTip:       {0x74ade8, 110}, // as fgAccent
		fgKey:       {0x74ade8, 110}, // as fgAccent
		fgCare:      {0xdec184, 180}, // as fgWarn
		fgBare:      {0xacb2be, 249}, // as fgPlain
	} {
		if got := OneDark.set[r]; got != want {
			t.Errorf("role %d: %06x %d, not %06x %d", r, got.rgb, got.low, want.rgb, want.low)
		}
	}
}

func TestThemesAreComplete(t *testing.T) {
	for _, th := range Themes {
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
	for _, th := range Themes {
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

// Pages in the first two themes look as they did before Reader Light.
func TestPagesKeepTheirColours(t *testing.T) {
	for _, th := range []*Theme{OneDark, OneLight} {
		for r, was := range map[Role]Role{bgCode: bgSel, bgBlock: bgPanel, bgStripe: bgMain, fgHead: fgAccent, fgUnder: fgAccent, fgRule: fgMuted, fgCode: fgAdd, fgLink: fgText, fgBullet: fgAccent, fgTip: fgAccent, fgKey: fgAccent, fgCare: fgWarn, fgBare: fgPlain} {
			if th.set[r] != th.set[was] {
				t.Errorf("%s: role %d is not as role %d", th.Name, r, was)
			}
		}
	}
}

func TestLightThemesAreReadable(t *testing.T) {
	for _, th := range []*Theme{OneLight, ReaderLight} {
		t.Run(th.Name, func(t *testing.T) { readable(t, th) })
	}
}

func readable(t *testing.T, th *Theme) {
	for fg := fgText; fg < roles; fg++ {
		for bg := bgMain; bg < fgText; bg++ {
			if bg == bgMatchCur && fg != fgText {
				continue // it always has normal text
			}
			if th == ReaderLight && (fg == fgUnder || fg == fgRule) {
				continue // pale lines, not text
			}
			full, low := 3.0, 3.0
			code := fg >= fgPlain && fg <= fgPunct
			switch {
			case fg == fgText:
				full, low = 7, 4.5
			case fg == fgComment:
				full, low = 2.5, 2.5
				if bg == bgMain || bg == bgAdd || bg == bgDel {
					full = 3
				}
			case bg == bgMain, !code && bg == bgPanel, code && (bg == bgAdd || bg == bgDel || bg == bgBlock), fg == fgCode && bg == bgCode && th == ReaderLight:
				full = 4.5
			}
			if c := contrast(th.RGB(fg), th.RGB(bg)); c < full {
				t.Errorf("text %d on %d has a contrast of %.2f, not %.1f", fg, bg, c, full)
			}
			if c := contrast(rgbOf(th.Low(fg)), rgbOf(th.Low(bg))); c < low {
				t.Errorf("text %d on %d has a contrast of %.2f in 256 colours, not %.1f", fg, bg, c, low)
			}
		}
	}
}

// T changes the theme everywhere, and saves it. One Dark and One Light show the
// same text in the same places. Reader Light lays out pages in its own way.
func TestSwitchingThemes(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.go", "package a\n")
	put(t, g.Dir+"/b.md", "# B\n\nText.\n")
	check := func(name string, d *driver) {
		t.Helper()
		was := d.Frame()
		same := func(th *Theme) {
			t.Helper()
			now := d.Frame()
			if now.Theme != th {
				t.Errorf("%s: the frame has the wrong theme", name)
			}
			for i, c := range now.C[:(now.H-1)*now.W] { // the last row has the message
				if c != was.C[i] {
					t.Fatalf("%s: row %d changed:\n%s", name, i/now.W, now.Dump())
				}
			}
		}
		d.press("T").has("Theme: One Light")
		same(OneLight)
		d.press("T").has("Theme: Reader Light")
		if d.Frame().Theme != ReaderLight {
			t.Errorf("%s: the frame has the wrong theme", name)
		}
		d.press("T").has("Theme: One Dark")
		same(OneDark)
		if !slices.Equal(d.themes, []*Theme{OneLight, ReaderLight, OneDark}) {
			t.Errorf("%s: saved %v", name, d.themes)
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
	d.settle()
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
	white := shown()
	if white == nil || white == light || white == dark || white.Rows != dark.Rows || white.Cols != dark.Cols {
		t.Fatalf("%v is no picture for Reader Light", white)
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
		if v.(*page.Drawing).Pic == shown() && k.(page.Want).Look != page.Dark {
			t.Error("the picture is one of another theme")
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
		t.Error("inloop still waits for a picture")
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
	d.settle()
	rows := d.total()
	for range 5 {
		d.Key("T")
		if got := len(d.lay[0].page.redo); got != n {
			t.Errorf("%d pictures to draw again, not %d", got, n)
		}
		d.settle()
		if len(d.lay[0].page.redo) > 0 || d.theme != ReaderLight && d.total() != rows {
			t.Errorf("%d pictures are left, and %d rows instead of %d", len(d.lay[0].page.redo), d.total(), rows)
		}
		drawings.Range(func(k, _ any) bool { // so that the next theme is drawn again
			if k.(page.Want).Look != d.cfg.look {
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
		t.Errorf("inloop starts with %s, and saved %v", d.Frame().Theme.Name, saved)
	}
	d.press("T").has("Theme: Reader Light")
	if d.Frame().Theme != ReaderLight || len(saved) != 1 || saved[0] != ReaderLight {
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
	row := func() int32 { // of the picture, or -1
		if _, r, fi := d.row(d.cur); r.kind == kPage {
			if l := d.lay[fi].page.lines[1].All[r.b]; l.Pic != nil {
				return l.PicY
			}
		}
		return -1
	}
	for y := range d.total() {
		drawings.Range(func(k, _ any) bool {
			if k.(page.Want).Look != d.cfg.look {
				drawings.Delete(k)
			}
			return true
		})
		d.moveTo(y)
		d.settle()
		cur, top := d.cur, d.top
		from, was := d.theme, row()
		d.Key("T")
		// Reader Light has other blank rows above the picture.
		if from != ReaderLight && d.theme != ReaderLight && (d.cur != cur || d.top != top) {
			t.Errorf("T moved row %d to %d, and the top from %d to %d", cur, d.cur, top, d.top)
		}
		if now := row(); now != was {
			t.Errorf("T moved row %d of the picture to %d", was, now)
		}
		cur, top = d.cur, d.top
		d.settle()
		if d.cur != cur || d.top != top {
			t.Errorf("the new picture moved row %d to %d, and the top from %d to %d", cur, d.cur, top, d.top)
		}
	}
}

// A page's parts have roles of their own, so that Reader Light can draw them
// like the browser extension.
func TestRolesOfAPage(t *testing.T) {
	g := testrepo.New(t)
	put(t, g.Dir+"/p.md", "# Top\n\nA `code` word, and [the guide](g.md).\n\n| Name | Size |\n|---|---|\n| one | 1 |\n| two | 2 |\n| three | 3 |\n\n```\nblock\n```\n\n> [!NOTE]\n> Mind.\n\nEnd.\n")
	d := readAt(t, g.Dir+"/p.md", 120, 40)
	d.press("end") // the current line has a background of its own
	f := d.Frame()
	at := func(s string) Style {
		t.Helper()
		for y := range f.H {
			var b strings.Builder
			var xs []int
			for x := range f.W {
				for range len(f.C[y*f.W+x].S) {
					xs = append(xs, x)
				}
				b.WriteString(f.C[y*f.W+x].S)
			}
			if i := strings.Index(b.String(), s); i >= 0 {
				return f.C[y*f.W+xs[i]].St
			}
		}
		t.Fatalf("no %q:\n%s", s, f.Dump())
		return Style{}
	}
	for s, want := range map[string][2]Role{
		"Top": {fgHead, bgMain}, "\u2550\u2550": {fgUnder, bgMain}, "code": {fgCode, bgCode}, "word": {fgText, bgMain}, "the guide": {fgLink, bgMain}, "g.md": {fgMuted, bgMain},
		"Name": {fgText, bgStripe}, "\u253c": {fgRule, bgStripe}, "one": {fgText, bgMain}, "two": {fgText, bgStripe}, "three": {fgText, bgMain},
		"block": {fgPlain, bgBlock}, "\u258c": {fgAccent, bgMain},
	} {
		if st := at(s); st.FG != want[0] || st.BG != want[1] {
			t.Errorf("%q has the roles %d on %d, not %d on %d", s, st.FG, st.BG, want[0], want[1])
		}
	}
}

// inReader opens a page in Reader Light.
func inReader(t *testing.T, w int, text string) (d *driver, row func(string) (int, int)) {
	g := testrepo.New(t)
	put(t, g.Dir+"/p.md", text)
	d = readAt(t, g.Dir+"/p.md", w, 60)
	d.press("T", "T").has("Theme: Reader Light")
	return d, func(s string) (int, int) {
		t.Helper()
		f := d.Frame()
		for y := range f.H {
			var b strings.Builder
			var xs []int
			for x := range f.W {
				for range len(f.C[y*f.W+x].S) {
					xs = append(xs, x)
				}
				b.WriteString(f.C[y*f.W+x].S)
			}
			if i := strings.Index(b.String(), s); i >= 0 {
				return xs[i], y
			}
		}
		t.Fatalf("no %q:\n%s", s, f.Dump())
		return 0, 0
	}
}

func TestReaderPutsPagesInTheMiddle(t *testing.T) {
	text := "# Top\n\n" + strings.Repeat("word ", 60) + "\n\n## Second\n\n### Third\n\nEnd.\n"
	d, find := inReader(t, 181, text)
	x, _ := find("Top")
	if want := gutterPage + (181-1-gutterPage-1-column)/2; x != want {
		t.Errorf("the page begins at %d, not %d", x, want)
	}
	for _, s := range []string{"word", "Second", "Third", "End."} {
		if at, _ := find(s); at != x {
			t.Errorf("%s begins at %d, not %d", s, at, x)
		}
	}
	if at, _ := find("\u00b3"); at != x-2 {
		t.Errorf("the sign of the third level is at %d, not %d", at, x-2)
	}
	if at, _ := find(strings.Repeat("\u2500", column)); at != x {
		t.Errorf("the line below the second level begins at %d, not %d", at, x)
	}
	d.Resize(80, 60)
	d.settle()
	if at, _ := find("Top"); at != gutterPage {
		t.Errorf("a narrow page begins at %d", at)
	}
	d.press("T").has("Theme: One Dark")
	d.Resize(181, 60)
	d.settle()
	if at, _ := find("Top"); at != gutterPage {
		t.Errorf("a page in One Dark begins at %d", at)
	}
}

func TestReaderDrawsAGrid(t *testing.T) {
	d, find := inReader(t, 181, "| A | B |\n|---|--:|\n| one | 1 |\n| two | 22 |\n\nText.\n\n| C | D |\n|---|---|\n| "+strings.Repeat("wide ", 40)+"| x |\n")
	bar := strings.Repeat("\u2500", 7)
	_, y := find("\u250c" + bar + "\u252c" + bar[3:] + "\u2510")
	for i, s := range []string{"\u2502  A    \u2502   B  \u2502", "\u251c" + bar + "\u253c" + bar[3:] + "\u2524", "\u2502  one  \u2502   1  \u2502", "\u251c", "\u2502  two  \u2502  22  \u2502", "\u2514" + bar + "\u2534" + bar[3:] + "\u2518"} {
		if row := d.Frame().Dump(); !strings.Contains(strings.Split(row, "\n")[y+1+i], s) {
			t.Errorf("row %d has no %q:\n%s", i, s, row)
		}
	}
	text, _ := find("Text.")
	wide, _ := find("\u2502  C")
	if wide != text-column/8 {
		t.Errorf("the wide table begins at %d, and the text at %d", wide, text)
	}
	for y := range d.total() { // every row can be the current one
		d.moveTo(y)
		d.Frame()
	}
	d.Resize(40, 60) // too narrow for some tables
	d.settle()
	d.Frame()
}

func TestReaderDrawsBoxes(t *testing.T) {
	d, find := inReader(t, 181, "Start.\n\n> [!TIP]\n> Sleep.\n\nMiddle, see <https://a.b/>.\n\n```go\n// note\nvar x int\n```\n\n- [x] done\n- [ ] open\n\n> Said.\n\nEnd.\n")
	d.press("end")
	f := d.Frame()
	at := func(s string, dx, dy int) Cell {
		t.Helper()
		x, y := find(s)
		return f.C[(y+dy)*f.W+x+dx]
	}
	left, _ := find("Start.")
	for name, x := range map[string]struct {
		c      Cell
		s      string
		fg, bg Role
	}{
		"title":     {at("Tip", 0, 0), "T", fgTip, bgTip},
		"text":      {at("Sleep.", 0, 0), "S", fgText, bgTip},
		"right":     {at("Sleep.", column-4, 0), " ", fgText, bgTip},
		"outside":   {at("Sleep.", column-3, 0), " ", fgText, bgMain},
		"above":     {at("Tip", 0, -1), "\u2584", bgTip, bgMain},
		"below":     {at("Sleep.", 0, 1), "\u2580", bgTip, bgMain},
		"language":  {at("// note", column-6, 0), "g", fgMuted, bgBlock},
		"code":      {at("// note", 0, 1), "v", fgKeyword, bgBlock},
		"done":      {at("[x]", 0, 0), "[", fgMuted, bgMain},
		"no bullet": {at("[x]", -3, 0), " ", fgText, bgMain},
		"quote":     {at("Said.", -4, 0), "\u258e", fgRule, bgMain},
	} {
		if x.c.S != x.s || x.c.St.BG != x.bg || x.s != " " && x.c.St.FG != x.fg {
			t.Errorf("%s: %q has the roles %d on %d:\n%s", name, x.c.S, x.c.St.FG, x.c.St.BG, f.Dump())
		}
	}
	if !at("https://a.b", 0, 0).St.Under || at("Middle", 0, 0).St.Under {
		t.Error("only links are underlined")
	}
	if !at("// note", 0, 0).St.Italic {
		t.Error("a comment is not italic")
	}
	if x, _ := find("End."); x != left {
		t.Errorf("the text moved from %d to %d", left, x)
	}
}

// Two pages use the full width. Without colour nothing depends on the theme.
func TestReaderElsewhere(t *testing.T) {
	g := testrepo.New(t)
	g.Write("p.md", "# Top\n\nOne.\n")
	g.Commit("one")
	g.Write("p.md", "# Top\n\nTwo.\n")
	d := start(t, g.Dir, 180, 30)
	d.press("b", "s").has("Two pages")
	d.press("T", "T").has("Theme: Reader Light")
	if p := d.lay[0].page; !p.two || p.left != 0 {
		t.Errorf("two pages: %v, moved by %d", p.two, p.left)
	}
	d.hooks.Mono = true
	if d.config().paper {
		t.Error("the layout changes without colour")
	}
}

// The rows and columns between texts are those of the browser extension, rounded.
func TestReaderSpacing(t *testing.T) {
	_, find := inReader(t, 181, "Opening.\n\n# One\n\nUnder one.\n\nNext.\n\n## Two\n\nUnder two.\n\n### Three\n\n- alpha\n  - gamma\n\nList end.\n\n1. number\n\n> Quoted.\n\n```\ncode a\n```\n\n```\ncode b\n```\n\n> [!NOTE]\n> Inside.\n>\n> Again.\n\n| Head |\n|---|\n| cell |\n\nLast.\n")
	left, y := find("Opening.")
	if y != 4 { // below the two bars and two blank rows
		t.Errorf("the page begins in row %d", y)
	}
	for _, x := range []struct {
		s          string
		down, over int
	}{{"One", 2, 0}, {"Under one.", 2, 0}, {"Next.", 2, 0}, {"Two", 3, 0}, {"Under two.", 3, 0}, {"Three", 2, 0}, {"alpha", 2, 4}, {"gamma", 1, 8}, {"List end.", 2, 0},
		{"number", 2, 5}, {"Quoted.", 2, 4}, {"code a", 2, 2}, {"code b", 3, 2}, {"Note", 3, 3}, {"Inside.", 1, 3}, {"Again.", 2, 3}, {"Head", 3, 3}, {"cell", 2, 3}, {"Last.", 2, 0}} {
		at, row := find(x.s)
		if row-y != x.down || at-left != x.over {
			t.Errorf("%s is %d rows down and %d columns in, not %d and %d", x.s, row-y, at-left, x.down, x.over)
		}
		y = row
	}
}

// The blank rows at the top belong to no text.
func TestReaderTopRows(t *testing.T) {
	g := testrepo.New(t)
	put(t, g.Dir+"/p.md", "One.\n\nTwo.\n")
	d := readAt(t, g.Dir+"/p.md", 120, 20)
	d.press("T", "T")
	d.press("home", "down", "down", "down", "m", "end", "y")
	if d.clip != "One.\n\nTwo.\n" {
		t.Errorf("copied %q", d.clip)
	}
	g.Write("a.md", "One.\n")
	g.Commit("one")
	g.Write("a.md", "One and more.\n")
	d = start(t, g.Dir, 120, 20)
	d.press("T", "T", "n")
	for y := range d.total() {
		d.moveTo(y)
		d.Frame()
	}
}
