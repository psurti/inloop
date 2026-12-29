package page

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"unicode"

	mermaid "github.com/zkrebbekx/go-mermaid"
	"github.com/zkrebbekx/go-mermaid/raster"
)

// Picture is a diagram as a PNG that covers whole character cells.
type Picture struct {
	PNG        []byte
	W, H       int // pixels
	Cols, Rows int
}

// Cell is the size of one character in pixels. It is zero where the terminal
// shows no pictures.
type Cell struct{ W, H int }

// Look is the theme that a picture's colours suit.
type Look uint8

const (
	Dark  Look = iota
	Light      // One Light
	White      // Reader Light
	Looks      // how many there are
)

// colours are those of inloop's theme.
type colours struct {
	mermaid.Palette
	canvas *image.Uniform
}

var oneDark = colours{mermaid.Palette{
	Background: "#282c33", NodeFill: "#2f343e", NodeStroke: "#74ade8", Text: "#dce0e5", Edge: "#878a98",
	ClusterFill: "#2c3038", ClusterStroke: "#454a56", NoteFill: "#5c5230", NoteStroke: "#dec184", NoteText: "#dce0e5",
	ActivationFill: "#454a56", ActivationStroke: "#74ade8", NumberText: "#282c33",
}, image.NewUniform(color.RGBA{0x28, 0x2c, 0x33, 0xff})}

var oneLight = colours{mermaid.Palette{
	Background: "#fafafa", NodeFill: "#ebebec", NodeStroke: "#3e5fdd", Text: "#242529", Edge: "#686a6f",
	ClusterFill: "#f3f3f4", ClusterStroke: "#cacaca", NoteFill: "#f8e7a1", NoteStroke: "#7e6813", NoteText: "#242529",
	ActivationFill: "#cacaca", ActivationStroke: "#3e5fdd", NumberText: "#fafafa",
}, image.NewUniform(color.RGBA{0xfa, 0xfa, 0xfa, 0xff})}

// readerLight has the colours of Mermaid's own default theme, as the extension does.
var readerLight = colours{mermaid.Palette{
	Background: "#ffffff", NodeFill: "#ececff", NodeStroke: "#9370db", Text: "#333333", Edge: "#333333",
	ClusterFill: "#ffffde", ClusterStroke: "#aaaa33", NoteFill: "#fff5ad", NoteStroke: "#aaaa33", NoteText: "#333333",
	ActivationFill: "#f4f4f4", ActivationStroke: "#666666", NumberText: "#ffffff",
}, image.NewUniform(color.RGBA{0xff, 0xff, 0xff, 0xff})}

const (
	lineUnits = 21      // height of a text row in the diagram's own units
	maxPixels = 8 << 20 // 32 MB in memory
	maxRows   = 1000
)

// drawPicture gives a picture, or whatever drawDiagram gives if a picture
// would be wrong. It runs in a hidden copy.
func drawPicture(src string, w int, cell Cell, look Look) *Drawing {
	in := oneDark
	switch look {
	case Light:
		in = oneLight
	case White:
		in = readerLight
	}
	p, small := tryPicture(src, w, cell, in)
	if at := sideways.FindStringSubmatchIndex(src); at != nil && (p == nil || small) {
		if t, small := tryPicture(src[:at[3]]+"TD"+src[at[1]:], w, cell, in); t != nil && !small {
			return &Drawing{Pic: t, Turned: true}
		}
	}
	if p == nil {
		return drawDiagram(src, w)
	}
	return &Drawing{Pic: p}
}

// tryPicture also tells whether the picture had to shrink so much that it is
// hard to read.
func tryPicture(src string, w int, cell Cell, in colours) (p *Picture, small bool) {
	svg, err := mermaid.Render(src, mermaid.WithCustomTheme("inloop", in.Palette))
	if err != nil || !drawable(svg) {
		return nil, false
	}
	uw, _, err := viewBox(svg)
	if err != nil {
		return nil, false
	}
	_, warned := quietly(func() string { p, err = paint(svg, w, cell, in.canvas); return "" })
	if err != nil || warned {
		return nil, false
	}
	return p, float64(w*cell.W)/uw < float64(cell.H)/lineUnits/2
}

// letters are the characters that the pictures' font, Arimo, has. Those that
// must be joined to a neighbour, or run from right to left, are left out,
// because the package draws one character after another.
var letters = &unicode.RangeTable{R16: []unicode.Range16{
	{0x09, 0x0a, 1}, {0x0d, 0x0d, 1}, {0x20, 0x7e, 1}, {0xa0, 0x2ff, 1}, {0x370, 0x377, 1}, {0x37a, 0x37f, 1}, {0x384, 0x38a, 1},
	{0x38c, 0x38c, 1}, {0x38e, 0x3a1, 1}, {0x3a3, 0x482, 1}, {0x48a, 0x52f, 1}, {0x1e00, 0x1f15, 1},
	{0x2010, 0x2027, 1}, {0x202f, 0x205f, 1}, {0x2070, 0x2071, 1}, {0x2074, 0x208e, 1}, {0x20a0, 0x20be, 1}, {0x2100, 0x214f, 1},
	{0x2153, 0x2154, 1}, {0x215b, 0x215e, 1}, {0x2190, 0x2195, 1}, {0x2202, 0x2202, 1}, {0x2206, 0x2206, 1},
	{0x220f, 0x220f, 1}, {0x2211, 0x2212, 1}, {0x2215, 0x2215, 1}, {0x2219, 0x221a, 1}, {0x221e, 0x221f, 1},
	{0x2229, 0x2229, 1}, {0x222b, 0x222b, 1}, {0x2248, 0x2248, 1}, {0x2260, 0x2261, 1}, {0x2264, 0x2265, 1},
	{0x25a0, 0x25a1, 1}, {0x25aa, 0x25ac, 1}, {0x25b2, 0x25b2, 1}, {0x25ba, 0x25ba, 1}, {0x25bc, 0x25bc, 1},
	{0x25c4, 0x25c4, 1}, {0x25ca, 0x25cb, 1}, {0x25cf, 0x25cf, 1}, {0x25e6, 0x25e6, 1}, {0xfb01, 0xfb02, 1},
}, LatinOffset: 3}

// drawable is false if the picture would show an empty box for a letter.
func drawable(svg []byte) bool {
	for _, m := range labels.FindAllSubmatch(svg, -1) {
		for _, r := range html.UnescapeString(tags.ReplaceAllString(string(m[1]), "")) {
			if !unicode.Is(letters, r) {
				return false
			}
		}
	}
	return true
}

func viewBox(svg []byte) (w, h float64, err error) {
	i := bytes.Index(svg, []byte("viewBox=\""))
	if i < 0 {
		return 0, 0, errors.New("no size")
	}
	var x, y float64
	_, err = fmt.Sscanf(string(svg[i+9:min(len(svg), i+120)]), "%f %f %f %f", &x, &y, &w, &h)
	if err == nil && !(w > 0 && h > 0) {
		err = errors.New("no size")
	}
	return
}

// paint makes a picture that is at most w columns wide. Its text is about as
// high as the terminal's, unless the picture must shrink to fit.
func paint(svg []byte, w int, cell Cell, canvas image.Image) (*Picture, error) {
	uw, uh, err := viewBox(svg)
	if err != nil {
		return nil, err
	}
	cw, ch := float64(cell.W), float64(cell.H)
	unit := min(ch/lineUnits, float64(w)*cw/uw) // terminal pixels for one unit
	cols, rows := math.Ceil(uw*unit/cw), math.Ceil(uh*unit/ch)
	sharp := 1.0
	if cell.H < 30 { // the terminal may count points, of which a Retina screen has two pixels
		sharp = 2
	}
	if !(rows <= maxRows && cols*cw*sharp*rows*ch*sharp <= maxPixels) {
		return nil, errors.New("too large")
	}
	b, err := raster.RasterizeSVG(svg, unit*sharp)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	// The PNG covers whole cells, so that a cut between two rows is exact.
	p := &Picture{Cols: min(w, int(cols)), Rows: int(rows)}
	p.W, p.H = p.Cols*cell.W*int(sharp), p.Rows*cell.H*int(sharp)
	out := image.NewRGBA(image.Rect(0, 0, p.W, p.H))
	draw.Draw(out, out.Bounds(), canvas, image.Point{}, draw.Src)
	draw.Draw(out, img.Bounds(), img, image.Point{}, draw.Over)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, out); err != nil {
		return nil, err
	}
	p.PNG = buf.Bytes()
	return p, nil
}

// These tell a hidden copy the size of a cell, and the look of the theme.
const (
	cellVar = "INLOOP_CELL"
	lookVar = "INLOOP_LOOK"
)

func (c Cell) env() string { return fmt.Sprintf("%s=%dx%d", cellVar, c.W, c.H) }

func cellFromEnv() (c Cell) {
	fmt.Sscanf(os.Getenv(cellVar), "%dx%d", &c.W, &c.H)
	return
}
