package view

import (
	"zm/internal/colour"
	"zm/internal/page"
)

// Role is the purpose of a colour. A theme says what it looks like.
type Role uint8

const (
	bgMain Role = iota
	bgPanel
	bgCur
	bgCurPanel
	bgSel
	bgAdd
	bgAddCur
	bgAddHi
	bgDel
	bgDelCur
	bgDelHi
	bgOurs
	bgOursCur
	bgTheirs
	bgTheirsCur
	bgMarker
	bgBlank
	bgMatch
	bgMatchCur
	bgPick
	fgText
	fgMuted
	fgAdd
	fgDel
	fgWarn
	fgAccent
	fgPlain
	fgComment
	fgString
	fgKeyword
	fgFunc
	fgType
	fgNumber
	fgProp
	fgPunct
	roles // how many there are
)

// Theme gives every role a colour.
type Theme struct {
	Name string
	set  [roles]shade
}

// shade is a colour as 0xRRGGBB, and as one of the 256 that older terminals
// have. The nearest of those would turn backgrounds that carry meaning into the
// same grey or white, so they are chosen by hand.
type shade struct {
	rgb uint32
	low uint8
}

// RGB gives the colour as 0xRRGGBB.
func (t *Theme) RGB(r Role) uint32 { return t.set[r].rgb }

// Low gives the colour for terminals with 256 colours.
func (t *Theme) Low(r Role) uint8 { return t.set[r].low }

// The themes are Zed's, which are MIT-licensed. Zed's partly transparent colours
// are blended by hand, and backgrounds that it does not have are added.
var (
	OneDark = &Theme{"One Dark", [roles]shade{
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
	}}
	// OneLight has darker text than Zed's, which is hard to read on some of
	// zm's backgrounds.
	OneLight = &Theme{"One Light", [roles]shade{
		bgMain:      {0xfafafa, 231},
		bgPanel:     {0xebebec, 255},
		bgCur:       {0xefeff0, 254},
		bgCurPanel:  {0xdfdfe0, 254},
		bgSel:       {0xcacaca, 251},
		bgAdd:       {0xdfeadb, 194},
		bgAddCur:    {0xcfdacb, 151},
		bgAddHi:     {0xb2deab, 157},
		bgDel:       {0xfbdfd9, 224},
		bgDelCur:    {0xebcfc9, 218},
		bgDelHi:     {0xf9bdb3, 217},
		bgOurs:      {0xdcefe8, 158},
		bgOursCur:   {0xccdfd8, 152},
		bgTheirs:    {0xe2e2fa, 189},
		bgTheirsCur: {0xd2d2ea, 153},
		bgMarker:    {0xdcdcdd, 253},
		bgBlank:     {0xf3f3f4, 255},
		bgMatch:     {0xf8e7a1, 229},
		bgMatchCur:  {0xe5c250, 220},
		bgPick:      {0xc0cbf8, 117},
		fgText:      {0x242529, 235},
		fgMuted:     {0x686a6f, 242},
		fgAdd:       {0x4b7441, 22},
		fgDel:       {0xbb402f, 124},
		fgWarn:      {0x7e6813, 94},
		fgAccent:    {0x3e5fdd, 26},
		fgPlain:     {0x242529, 235},
		fgComment:   {0x7b7c82, 243},
		fgString:    {0x47703d, 22},
		fgKeyword:   {0x98449f, 90},
		fgFunc:      {0x365add, 26},
		fgType:      {0x2e6b97, 24},
		fgNumber:    {0x8e5a1e, 94},
		fgProp:      {0xb43e2d, 124},
		fgPunct:     {0x242529, 235},
	}}
)

var classFG = [...]Role{
	colour.Plain: fgPlain, colour.Comment: fgComment, colour.String: fgString, colour.Keyword: fgKeyword,
	colour.Func: fgFunc, colour.Type: fgType, colour.Number: fgNumber, colour.Prop: fgProp, colour.Punct: fgPunct,
}

// switchTheme changes from one theme to the other.
func (a *App) switchTheme() {
	if a.hooks.Mono {
		a.msg = "NO_COLOR has turned colour off"
		return
	}
	if a.theme == OneDark {
		a.theme = OneLight
	} else {
		a.theme = OneDark
	}
	a.msg = "Theme: " + a.theme.Name
	if a.hooks.SaveTheme != nil {
		a.hooks.SaveTheme(a.theme)
	}
	if a.lay != nil && a.cell != (page.Cell{}) { // pictures have the theme's colours
		a.change(nil, func() {})
	}
}
