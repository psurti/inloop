package view

import "zm/internal/colour"

// One Dark, from Zed's MIT-licensed theme. Zed's partly transparent colours
// are blended by hand.
const (
	bgMain      = 0x282c33
	bgPanel     = 0x2f343e
	bgCur       = 0x383c43
	bgCurPanel  = 0x363c46
	bgSel       = 0x454a56
	bgAdd       = 0x323d36
	bgAddCur    = 0x424d46
	bgAddHi     = 0x446246
	bgDel       = 0x433238
	bgDelCur    = 0x534248
	bgDelHi     = 0x703c42
	bgOurs      = 0x2f3d38
	bgOursCur   = 0x3f4d48
	bgTheirs    = 0x2c3a4d
	bgTheirsCur = 0x3c4a5d
	bgMarker    = 0x3b414d
	bgBlank     = 0x2c3038
	bgMatch     = 0x5c5230
	bgMatchCur  = 0x9a7b2c
	bgPick      = 0x3e4f73
	fgText      = 0xdce0e5
	fgMuted     = 0x878a98
	fgAdd       = 0xa1c181
	fgDel       = 0xd07277
	fgWarn      = 0xdec184
	fgAccent    = 0x74ade8
)

var classFG = [...]uint32{
	colour.Plain: 0xacb2be, colour.Comment: 0x5d636f, colour.String: 0xa1c181, colour.Keyword: 0xb477cf,
	colour.Func: 0x73ade9, colour.Type: 0x6eb4bf, colour.Number: 0xbf956a, colour.Prop: 0xd07277, colour.Punct: 0xb2b9c6,
}

// The nearest of 256 colours would turn every dark background into the same
// grey, so backgrounds that carry meaning are chosen by hand.
var by256 = map[uint32]uint8{
	bgMain: 236, bgPanel: 237, bgCur: 239, bgCurPanel: 239, bgSel: 241, bgBlank: 235, bgMarker: 240,
	bgAdd: 22, bgAddCur: 65, bgAddHi: 28, bgDel: 52, bgDelCur: 95, bgDelHi: 88,
	bgOurs: 23, bgOursCur: 66, bgTheirs: 17, bgTheirsCur: 60, bgMatch: 58, bgMatchCur: 136, bgPick: 25,
	colourComment: 243,
}

const colourComment = 0x5d636f

// To256 gives the closest colour of the 256 that older terminals have.
func To256(c uint32) uint8 {
	if v, ok := by256[c]; ok {
		return v
	}
	r, g, b := int(c>>16), int(c>>8&255), int(c&255)
	step := func(i int) int {
		if i == 0 {
			return 0
		}
		return 55 + 40*i
	}
	near := func(v int) int {
		best := 0
		for i := 1; i < 6; i++ {
			if abs(step(i)-v) < abs(step(best)-v) {
				best = i
			}
		}
		return best
	}
	sq := func(x, y, z int) int { return (x-r)*(x-r) + (y-g)*(y-g) + (z-b)*(z-b) }
	i, j, k := near(r), near(g), near(b)
	grey := max(0, min(23, ((r+g+b)/3-3)/10))
	if v := 8 + 10*grey; sq(v, v, v) < sq(step(i), step(j), step(k)) {
		return uint8(232 + grey)
	}
	return uint8(16 + 36*i + 6*j + k)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
