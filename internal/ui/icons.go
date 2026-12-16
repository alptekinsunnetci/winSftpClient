// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

package ui

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"

	"github.com/lxn/walk"
	"github.com/lxn/win"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/sys/windows"
)

// Glyphs of the "Segoe MDL2 Assets" icon font that ships with Windows 10+.
const (
	glyphAdd        = ''
	glyphDelete     = ''
	glyphEdit       = ''
	glyphRename     = ''
	glyphRefresh    = ''
	glyphUp         = ''
	glyphHome       = ''
	glyphUpload     = ''
	glyphDownload   = ''
	glyphSync       = ''
	glyphPlay       = ''
	glyphStop       = ''
	glyphLink       = ''
	glyphPower      = ''
	glyphNewFolder  = ''
	glyphOpenFolder = ''
	glyphPC         = ''
	glyphServer     = ''
	glyphCancel     = ''
	glyphClear      = ''
	glyphCopy       = ''
	glyphReveal     = ''
	glyphHistory    = ''
	glyphDot        = ''
	glyphLock       = ''
	glyphDocument   = ''
	glyphList       = ''
	glyphTerminal   = ''
	glyphNewWindow  = ''
)

// UI colours.
var (
	colAccent   = walk.RGB(0, 103, 192)
	colText     = walk.RGB(32, 32, 32)
	colSubtle   = walk.RGB(96, 94, 92)
	colGreen    = walk.RGB(16, 124, 16)
	colOrange   = walk.RGB(202, 80, 16)
	colRed      = walk.RGB(196, 43, 28)
	colGray     = walk.RGB(138, 136, 134)
	colWindow   = walk.RGB(243, 243, 243)
	colCard     = walk.RGB(255, 255, 255)
	colSelected = walk.RGB(204, 228, 247)
	colBorder   = walk.RGB(224, 224, 224)
)

// iconStore renders glyphs into alpha bitmaps for a given DPI and caches them.
type iconStore struct {
	font  *opentype.Font
	faces map[int]font.Face
	cache map[iconKey]*walk.Bitmap
}

type iconKey struct {
	r    rune
	size int // in 1/96"
	c    walk.Color
	dpi  int
}

func newIconStore() *iconStore {
	s := &iconStore{faces: map[int]font.Face{}, cache: map[iconKey]*walk.Bitmap{}}
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return s
	}
	data, err := os.ReadFile(filepath.Join(dir, "Fonts", "segmdl2.ttf"))
	if err != nil {
		return s
	}
	if f, err := opentype.Parse(data); err == nil {
		s.font = f
	}
	return s
}

// ok reports whether icons can be drawn (the icon font exists).
func (s *iconStore) ok() bool { return s != nil && s.font != nil }

func (s *iconStore) face(px int) font.Face {
	if f, ok := s.faces[px]; ok {
		return f
	}
	f, err := opentype.NewFace(s.font, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	s.faces[px] = f
	return f
}

// get returns glyph r, size (1/96") square, in colour c, for dpi. It returns
// nil if the icon font is missing, so callers fall back to text only.
func (s *iconStore) get(r rune, size int, c walk.Color, dpi int) *walk.Bitmap {
	if !s.ok() {
		return nil
	}
	if dpi <= 0 {
		dpi = 96
	}
	key := iconKey{r, size, c, dpi}
	if b, ok := s.cache[key]; ok {
		return b
	}
	px := int(math.Round(float64(size) * float64(dpi) / 96))
	face := s.face(px)
	if face == nil {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, px, px))
	col := color.RGBA{R: c.R(), G: c.G(), B: c.B(), A: 255}
	d := font.Drawer{Dst: img, Src: image.NewUniform(col), Face: face}
	str := string(r)
	b, _ := d.BoundString(str)
	w := (b.Max.X - b.Min.X).Round()
	h := (b.Max.Y - b.Min.Y).Round()
	// Centre the glyph on whole pixels so it stays crisp.
	d.Dot = fixed.P((px-w)/2-b.Min.X.Round(), (px-h)/2-b.Min.Y.Round())
	d.DrawString(str)
	bmp, err := walk.NewBitmapFromImageForDPI(img, dpi)
	if err != nil {
		return nil
	}
	s.cache[key] = bmp
	return bmp
}

// systemDPI is the DPI windows are created with before they know their monitor.
func systemDPI() int {
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("GetDpiForSystem")
	if proc.Find() == nil {
		if r, _, _ := proc.Call(); r != 0 {
			return int(r)
		}
	}
	return 96
}

// newToolAction builds a toolbar action with an icon. An empty text gives an
// icon-only button whose tooltip is tip.
func newToolAction(icons *iconStore, dpi int, glyph rune, col walk.Color, text, tip string, fn func()) *walk.Action {
	a := walk.NewAction()
	if img := icons.get(glyph, 16, col, dpi); img != nil {
		a.SetImage(img)
	} else if text == "" {
		text = tip // no icon font: fall back to a text button
	}
	a.SetText(text)
	if tip != "" {
		a.SetToolTip(tip)
	}
	if fn != nil {
		a.Triggered().Attach(fn)
	}
	return a
}

// addActions fills a toolbar; a nil entry adds a separator.
func addActions(tb *walk.ToolBar, actions ...*walk.Action) {
	// A toolbar without these styles moves itself to the top of its parent
	// whenever buttons are added; the layout places it instead.
	h := tb.Handle()
	st := uint32(win.GetWindowLong(h, win.GWL_STYLE))
	if want := st | win.CCS_NOPARENTALIGN | win.CCS_NORESIZE; want != st {
		win.SetWindowLong(h, win.GWL_STYLE, int32(want))
	}
	for _, a := range actions {
		if a == nil {
			a = walk.NewSeparatorAction()
		}
		tb.Actions().Add(a)
	}
	tb.RequestLayout()
}

// flatten removes the classic 1px border of a list or edit control, for
// controls sitting on a white card.
func flatten(w walk.Widget) {
	h := w.Handle()
	st := uint32(win.GetWindowLong(h, win.GWL_STYLE))
	win.SetWindowLong(h, win.GWL_STYLE, int32(st&^win.WS_BORDER))
	ex := uint32(win.GetWindowLong(h, win.GWL_EXSTYLE))
	win.SetWindowLong(h, win.GWL_EXSTYLE, int32(ex&^win.WS_EX_CLIENTEDGE))
	win.SetWindowPos(h, 0, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_NOACTIVATE|win.SWP_FRAMECHANGED)
}

type dotKey struct {
	c   walk.Color
	dpi int
}

var dotCache = map[dotKey]*walk.Bitmap{}

// dot returns a small filled circle centred in a 16×16 (1/96") image, used
// as a status light in tabs and tables. It needs no icon font.
func (s *iconStore) dot(c walk.Color, dpi int) *walk.Bitmap {
	if dpi <= 0 {
		dpi = 96
	}
	key := dotKey{c, dpi}
	if b, ok := dotCache[key]; ok {
		return b
	}
	px := 16 * dpi / 96
	r := 4.5 * float64(dpi) / 96
	cx := float64(px) / 2
	img := image.NewRGBA(image.Rect(0, 0, px, px))
	const ss = 4 // supersampling for smooth edges
	for y := 0; y < px; y++ {
		for x := 0; x < px; x++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					dx := float64(x) + (float64(sx)+0.5)/ss - cx
					dy := float64(y) + (float64(sy)+0.5)/ss - cx
					if dx*dx+dy*dy <= r*r {
						hits++
					}
				}
			}
			if hits == 0 {
				continue
			}
			a := uint32(hits * 255 / (ss * ss))
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(uint32(c.R()) * a / 255),
				G: uint8(uint32(c.G()) * a / 255),
				B: uint8(uint32(c.B()) * a / 255),
				A: uint8(a),
			})
		}
	}
	bmp, err := walk.NewBitmapFromImageForDPI(img, dpi)
	if err != nil {
		return nil
	}
	dotCache[key] = bmp
	return bmp
}
