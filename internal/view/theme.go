package view

import (
	"slices"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/page"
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
	bgCode   // code inside a line of a page
	bgBlock  // a code block of a page
	bgStripe // the heading and every second row of a page's table
	bgNote   // boxes of a page, in themes that shade them
	bgTip
	bgKey
	bgCare
	bgWarn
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
	fgHead   // a page's headings
	fgUnder  // the line below a heading
	fgRule   // a page's other lines
	fgCode   // code inside a line of a page
	fgLink   // the text of a link on a page
	fgBullet // signs before the items of a list
	fgTip    // the titles of boxes
	fgKey
	fgCare
	fgBare // code without fences
	roles  // how many there are
)

// Theme gives every role a colour.
type Theme struct {
	Name string
	Look page.Look // of its pictures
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

// The One themes are Zed's, which are MIT-licensed. Zed's partly transparent colours
// are blended by hand, and backgrounds that it does not have are added.
var (
	OneDark = &Theme{"One Dark", page.Dark, [roles]shade{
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
		bgCode:      {0x454a56, 241},
		bgBlock:     {0x2f343e, 237},
		bgStripe:    {0x282c33, 236},
		bgNote:      {0x282c33, 236},
		bgTip:       {0x282c33, 236},
		bgKey:       {0x282c33, 236},
		bgCare:      {0x282c33, 236},
		bgWarn:      {0x282c33, 236},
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
		fgHead:      {0x74ade8, 110},
		fgUnder:     {0x74ade8, 110},
		fgRule:      {0x878a98, 245},
		fgCode:      {0xa1c181, 144},
		fgLink:      {0xdce0e5, 254},
		fgBullet:    {0x74ade8, 110},
		fgTip:       {0x74ade8, 110},
		fgKey:       {0x74ade8, 110},
		fgCare:      {0xdec184, 180},
		fgBare:      {0xacb2be, 249},
	}}
	// OneLight has darker text than Zed's, which is hard to read on some of
	// inloop's backgrounds.
	OneLight = &Theme{"One Light", page.Light, [roles]shade{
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
		bgCode:      {0xcacaca, 251},
		bgBlock:     {0xebebec, 255},
		bgStripe:    {0xfafafa, 231},
		bgNote:      {0xfafafa, 231},
		bgTip:       {0xfafafa, 231},
		bgKey:       {0xfafafa, 231},
		bgCare:      {0xfafafa, 231},
		bgWarn:      {0xfafafa, 231},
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
		fgHead:      {0x3e5fdd, 26},
		fgUnder:     {0x3e5fdd, 26},
		fgRule:      {0x686a6f, 242},
		fgCode:      {0x4b7441, 22},
		fgLink:      {0x242529, 235},
		fgBullet:    {0x3e5fdd, 26},
		fgTip:       {0x3e5fdd, 26},
		fgKey:       {0x3e5fdd, 26},
		fgCare:      {0x7e6813, 94},
		fgBare:      {0x242529, 235},
	}}
	// ReaderLight has the light colours of the browser extension Markdown Reader,
	// which is MIT-licensed: dark slate on white, one blue, and pale grey lines.
	// Its blue is the darker one that the extension uses under the pointer, and
	// the colours of code are darker, for the same reason as in OneLight.
	ReaderLight = &Theme{"Reader Light", page.White, [roles]shade{
		bgMain:      {0xffffff, 231},
		bgPanel:     {0xf6f8fa, 255},
		bgCur:       {0xe9edf4, 254},
		bgCurPanel:  {0xe1e6ee, 254},
		bgSel:       {0xd8dee6, 251},
		bgAdd:       {0xe3f5ea, 194},
		bgAddCur:    {0xd2e8da, 151},
		bgAddHi:     {0xb5e3c6, 157},
		bgDel:       {0xffe9e9, 224},
		bgDelCur:    {0xf0d8d8, 218},
		bgDelHi:     {0xffc4c4, 217},
		bgOurs:      {0xe0f2ec, 158},
		bgOursCur:   {0xcfe3dc, 152},
		bgTheirs:    {0xe6ebfa, 189},
		bgTheirsCur: {0xd5dbee, 153},
		bgMarker:    {0xe1e5ea, 253},
		bgBlank:     {0xf6f7f9, 255},
		bgMatch:     {0xfff07e, 229},
		bgMatchCur:  {0xfccb5f, 220},
		bgPick:      {0xc5d2f5, 117},
		bgCode:      {0xf3f6ff, 255},
		bgBlock:     {0xf5f7fa, 255},
		bgStripe:    {0xf6f8fa, 255},
		bgNote:      {0xeff2fb, 189},
		bgTip:       {0xeaf9f1, 194},
		bgKey:       {0xf6f0ff, 225},
		bgCare:      {0xfff0f0, 224},
		bgWarn:      {0xfef8ec, 230},
		fgText:      {0x2d3d50, 235},
		fgMuted:     {0x586069, 242},
		fgAdd:       {0x1f7345, 22},
		fgDel:       {0xb83a3a, 124},
		fgWarn:      {0x7a5c0a, 94},
		fgAccent:    {0x4c68bb, 26},
		fgPlain:     {0x2f3237, 235},
		fgComment:   {0x7b7f87, 243},
		fgString:    {0x37733a, 22},
		fgKeyword:   {0xa626a4, 90},
		fgFunc:      {0x2f62d6, 26},
		fgType:      {0x0a6a94, 24},
		fgNumber:    {0x875b00, 94},
		fgProp:      {0x875b00, 94},
		fgPunct:     {0x2f3237, 235},
		fgHead:      {0x2d3d50, 235},
		fgUnder:     {0xd0d7de, 251},
		fgRule:      {0xd0d7de, 251},
		fgCode:      {0x4c68bb, 26},
		fgLink:      {0x4c68bb, 26},
		fgBullet:    {0x2d3d50, 235},
		fgTip:       {0x1f7345, 22},
		fgKey:       {0x7a3fd6, 55},
		fgCare:      {0xb83a3a, 124},
		fgBare:      {0x586069, 242},
	}}
)

// Themes are in the order in which the key for the theme goes through them.
var Themes = []*Theme{OneDark, OneLight, ReaderLight}

var classFG = [...]Role{
	colour.Plain: fgPlain, colour.Comment: fgComment, colour.String: fgString, colour.Keyword: fgKeyword,
	colour.Func: fgFunc, colour.Type: fgType, colour.Number: fgNumber, colour.Prop: fgProp, colour.Punct: fgPunct,
}

// switchTheme changes to the next theme.
func (a *App) switchTheme() {
	if a.hooks.Mono {
		a.msg = "NO_COLOR has turned colour off"
		return
	}
	a.theme = Themes[(slices.Index(Themes, a.theme)+1)%len(Themes)]
	a.msg = "Theme: " + a.theme.Name
	if a.hooks.SaveTheme != nil {
		a.hooks.SaveTheme(a.theme)
	}
	if a.lay != nil && a.config() != a.cfg { // pictures have the theme's colours, and Reader Light its own layout
		a.change(nil, func() {})
	}
}
