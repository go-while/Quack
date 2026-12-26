package main

import (
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"image"
	"image/draw"
	"math"
	"unicode/utf8"
)

type ink uint32

// The high byte stores transparency, so plain RGB colors stay opaque.
func (c ink) opacity(alpha uint8) ink { return c | ink(255-alpha)<<24 }

type box struct{ x, y, w, h int }

func (b box) has(x, y int) bool { return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h }

// Keep in sync with attributes in native.go. Positions are clipped
// physical pixels. Negative texture coordinates identify special draws.
type quad struct {
	x, y, w, h uint16
	u, v       int16
	color      ink
}
type glyph struct {
	at                box
	left, dy, advance int
	sub               int // what rounding advance left out, in 64ths
}
type face struct {
	font.Face
	glyphs map[rune]glyph
}
type painter struct {
	*palette
	textRuns
	systemFonts systemFonts
	win         *window
	scale
	w, h                       int
	clip                       box
	viewport                   box
	clipInput, clipOutput      box
	clipScale                  scale
	clippedY                   bool
	rows                       []glyphRow
	ascii                      [128]glyph
	shiftX, shiftY             scrollShift
	penX, penY, nextY          int
	atlas                      int // changes when cached glyphs move
	code, ui, small, heading   face
	files, italic, dialogTitle face
	graphText, graphStrong     face // above the default interface size
	strong, caption            face
	hintMessage                face // the message in a commit tooltip
	hoverFonts                 *hoverFonts
	fileBaseline, fileLine     int
	monoName, sansName         string
	icons                      [iconCount]box
	logos                      [len(logoSize)][2]box
	welcomeDuck                *image.NRGBA
	disks                      [24]box
	lights                     map[lightProfile]box
	tabMask, selectionMask     box
	squiggleMask               box
	panelShadow, scrollCap     box
	historyBends               map[historyCurve]box
	sizedDisks                 map[int]box // by physical size
	avatarTiles                map[avatarTile]box
	avatarFace                 face
	cw, lh                     int
	list                       []quad
	matchInks                  []matchInk
	blink                      caretBlink
	inputArea                  box
	hasCaret, splitFrame       bool
}

func newFace[T int | float64](f *opentype.Font, px T) face {
	v, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	return face{v, make(map[rune]glyph)}
}

// The physical size of a font. Whole sizes land on whole pixels and half
// sizes midway between them, so that every step shows at every scale.
func (s scale) fontPixels(size float64) float64 {
	return float64(s.px(int(math.Floor(size)))+s.px(int(math.Ceil(size)))) / 2
}

// The baseline of code within its line.
func (a *app) codeBaseline(size float64) int { return (a.lh+int(math.Round(size)))/2 - 2 }

func (p *painter) lineMetrics(f *face) (line, baseline int) {
	m := f.Metrics()
	return p.logical((m.Ascent + m.Descent).Ceil()), p.logical((m.Ascent - m.Descent).Round()) / 2
}

func (a *app) fonts() {
	p := a.painter
	if p.systemFonts.mono == nil {
		var err error
		p.systemFonts, err = editorFonts(a.prefs.FontFile, a.prefs.InterfaceFont)
		if err != nil {
			return
		}
	}
	size := a.Font
	if a.settings != nil {
		size = a.prefs.FontSize
	}
	if p.code.Face != nil {
		p.code.Close()
		p.ui.Close()
		p.files.Close()
		p.small.Close()
		p.heading.Close()
		p.strong.Close()
		p.caption.Close()
		p.releaseHoverFonts()
		for _, f := range []*face{&p.dialogTitle, &p.avatarFace, &p.graphText, &p.graphStrong, &p.hintMessage} {
			if f.Face != nil {
				f.Close()
				*f = face{}
			}
		}
	}
	p.textRuns.close()
	mono, sans, path := p.systemFonts.mono, p.systemFonts.sans, p.systemFonts.path
	p.monoName, _ = mono.Name(nil, sfnt.NameIDFamily)
	p.sansName, _ = sans.Name(nil, sfnt.NameIDFamily)
	p.scale = p.win.pixelScale
	p.textRuns = textRuns{monoPath: path, codePx: p.scale.fontPixels(size), fontPx: int(math.Round(p.scale.fontPixels(size))), operators: make(map[string]glyph), emojis: make(map[emojiKey]box)}
	p.code = newFace(mono, p.codePx)
	p.ui = newFace(sans, p.px(14))
	p.files = newFace(sans, p.scale.fontPixels(a.prefs.InterfaceSize))
	a.tabRow.titles = nil
	a.tabRow.transition = nil
	a.tabRow.view = box{}
	p.fileLine, p.fileBaseline = p.lineMetrics(&p.files)
	// Reuse the file face and advances so pinning never moves adjacent tabs.
	p.italic = face{p.files.Face, make(map[rune]glyph)}
	// A sixth above the interface size, in the same half-pixel steps.
	p.hintMessage = newFace(sans, p.scale.fontPixels(math.Round(a.prefs.InterfaceSize*7/3)/2))
	p.small = newFace(sans, p.px(12))
	p.heading = p.systemFonts.strongFace(p.px(25))
	p.strong = p.systemFonts.strongFace(p.px(14))
	p.caption = p.systemFonts.strongFace(p.px(12))
	if n := a.graphPx(12); n > 12 {
		p.graphText = newFace(sans, p.px(n))
		p.graphStrong = p.systemFonts.strongFace(p.px(n))
	}
	advance, _ := p.code.GlyphAdvance('M')
	p.cw = max(1, p.logical(advance.Round()))
	p.lh = int(size*float64(a.prefs.LineHeight)/100) + 1
	p.resetAtlas()
}
func (p *painter) resetAtlas() {
	p.atlas++
	p.penX = 0
	p.penY = 0
	p.nextY = 0
	clear(p.code.glyphs)
	clear(p.ascii[:])
	clear(p.rows)
	clear(p.ui.glyphs)
	clear(p.files.glyphs)
	clear(p.italic.glyphs)
	if h := p.hoverFonts; h != nil {
		clear(h.body.glyphs)
		clear(h.italic.glyphs)
	}
	clear(p.small.glyphs)
	clear(p.heading.glyphs)
	clear(p.strong.glyphs)
	clear(p.caption.glyphs)
	clear(p.graphText.glyphs)
	clear(p.hintMessage.glyphs)
	clear(p.graphStrong.glyphs)
	clear(p.dialogTitle.glyphs)
	clear(p.operators)
	clear(p.emojis)
	clear(p.clusters)
	clear(p.icons[:])
	clear(p.logos[:])
	clear(p.disks[:])
	clear(p.lights)
	p.tabMask = box{}
	p.selectionMask = box{}
	p.squiggleMask = box{}
	p.panelShadow = box{}
	p.scrollCap = box{}
	clear(p.historyBends)
	clear(p.sizedDisks)
	clear(p.avatarTiles)
	clear(p.avatarFace.glyphs)
}
func (p *painter) glyph(f *face, r rune) glyph {
	if f == &p.code && uint32(r) < 128 && p.ascii[r].at.w != 0 {
		return p.ascii[r]
	}
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	dr, mask, pt, adv, ok := f.Glyph(fixed.Point26_6{}, r)
	if !ok {
		if r >= 128 {
			px := p.fontPx
			width := p.px(p.cw)
			if f != &p.code {
				px = f.Metrics().Height.Round() * 4 / 5
				width = px
			}
			if b, dy := p.fallbackMask(string(r), width, px); b != nil {
				g := glyph{at: p.cacheMask(b), dy: dy, advance: p.logical(width)}
				f.glyphs[r] = g
				return g
			}
		}
		dr, mask, pt, adv, _ = f.Glyph(fixed.Point26_6{}, '�')
	}
	g := glyph{left: dr.Min.X, dy: dr.Min.Y, advance: p.logical(adv.Round())}
	g.sub = int(math.Round(float64(adv)/float64(p.scale))) - g.advance*64
	if !dr.Empty() {
		b := image.NewAlpha(image.Rect(0, 0, dr.Dx(), dr.Dy()))
		draw.Draw(b, b.Bounds(), mask, pt, draw.Src)
		if f == &p.italic || p.hoverFonts != nil && f == &p.hoverFonts.italic {
			b = slant(b)
			g.left -= dr.Max.Y / 5
		}
		g.at = p.cacheMask(b)
	}
	f.glyphs[r] = g
	if f == &p.code && uint32(r) < 128 {
		p.ascii[r] = g
	}
	return g
}

// Shear the preview glyph once on its way into the atlas. Split coverage
// between adjacent pixels for fractional offsets at small sizes.
func slant(src *image.Alpha) *image.Alpha {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	out := image.NewAlpha(image.Rect(0, 0, w+(h+4)/5, h))
	for y := 0; y < h; y++ {
		shift := h - 1 - y
		i := y*out.Stride + shift/5
		f := shift % 5
		prev := 0
		for _, alpha := range src.Pix[y*src.Stride:][:w] {
			out.Pix[i] = uint8((prev*f + int(alpha)*(5-f) + 2) / 5)
			i++
			prev = int(alpha)
		}
		out.Pix[i] = uint8((prev*f + 2) / 5)
	}
	return out
}

// The optional inverse disk supplies antialiased inside corners without
// painting over the active line or other backgrounds.
func diskMask(r int, withInverse bool) *image.Alpha {
	return diskMaskSize(2*r, withInverse)
}

func diskMaskSize(size int, withInverse bool) *image.Alpha {
	w := size
	r := float64(size) / 2
	if withInverse {
		w *= 2
	}
	img := image.NewAlpha(image.Rect(0, 0, w, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			d := math.Hypot(float64(x)+0.5-r, float64(y)+0.5-r)
			alpha := uint8(255 * min(1.0, max(0.0, r+0.5-d)))
			img.Pix[y*w+x] = alpha
			if withInverse {
				img.Pix[y*w+x+size] = 255 - alpha
			}
		}
	}
	return img
}

func (p *painter) cacheRGBA(img *image.NRGBA) box {
	p.penX = (p.penX + 3) &^ 3
	b := p.cachePixels(img.Stride, img.Rect.Dy(), img.Pix)
	b.x, b.w = 1024+b.x/4, b.w/4
	return b
}

func (p *painter) cacheMask(b *image.Alpha) box {
	return p.cachePixels(b.Rect.Dx(), b.Rect.Dy(), b.Pix)
}

func (p *painter) cachePixels(w, h int, pixels []byte) box {
	if p.penX+w > 1024 {
		p.penX = 0
		p.penY = p.nextY
	}
	if p.penY+h > 1024 {
		p.splitFrame = true
		p.flush(false)
		p.resetAtlas()
	}
	at := box{p.penX, p.penY, w, h}
	upload(at.x, at.y, w, h, pixels)
	p.penX += w + 1
	p.nextY = max(p.nextY, p.penY+h+1)
	return at
}

func (p *painter) pixelClip() box {
	if p.clipInput != p.clip || p.clipScale != p.scale {
		p.clipInput, p.clipScale, p.clipOutput = p.clip, p.scale, p.rect(p.clip)
		// Nested controls may themselves extend beyond the window.
		b := &p.clipOutput
		if b.x < 0 {
			b.w += b.x
			b.x = 0
		}
		if b.y < 0 {
			b.h += b.y
			b.y = 0
		}
	}
	return p.clipOutput
}

func (p *painter) emit(x, y, w, h, u, v int, c ink) {
	b := p.pixelClip()
	if y < b.y || y+h > b.y+b.h {
		p.clippedY = true
	}
	if x < b.x {
		if u >= 0 {
			u += b.x - x
		}
		w -= b.x - x
		x = b.x
	}
	if y < b.y {
		v += b.y - y
		h -= b.y - y
		y = b.y
	}
	w = min(w, b.x+b.w-x)
	h = min(h, b.y+b.h-y)
	if w <= 0 || h <= 0 {
		return
	}
	p.list = append(p.list, quad{uint16(x), uint16(y), uint16(w), uint16(h), int16(u), int16(v), c})
}

// Snap each point in unscrolled content coordinates, then translate by a
// shared integer displacement. Rounding after scrolling would change the
// gaps between adjacent glyphs and baselines on fractional-DPI displays.
// The clip in emit stays in window coordinates.
func (p *painter) drawX(x int) int { return p.px(x+p.shiftX.logical) - p.shiftX.physical }
func (p *painter) drawY(y int) int { return p.px(y+p.shiftY.logical) - p.shiftY.physical }
func (p *painter) drawRect(b box) box {
	x, y := p.drawX(b.x), p.drawY(b.y)
	return box{x, y, p.drawX(b.x+b.w) - x, p.drawY(b.y+b.h) - y}
}
func (p *painter) fill(x, y, w, h int, c ink) {
	b := p.drawRect(box{x, y, w, h})
	p.emit(b.x, b.y, b.w, b.h, -1, 0, c)
}
func (p *painter) fillBox(b box, c ink) { p.fill(b.x, b.y, b.w, b.h, c) }
func (p *painter) char(f *face, r rune, x, y int, c ink) int {
	return p.charAt(f, r, x, p.drawY(y), c)
}
func (p *painter) charAt(f *face, r rune, x, baselinePx int, c ink) int {
	g := p.glyph(f, r)
	b := g.at
	if b.w != 0 {
		p.emit(p.drawX(x)+g.left, baselinePx+g.dy, b.w, b.h, b.x, b.y, c)
	}
	return g.advance
}
func (p *painter) label(f *face, x, baseline int, s string, c ink) int {
	return p.labelAt(f, x, p.drawY(baseline), s, c)
}

// Add up exact advances so rounding can't close a space or spread a word.
// The pen counts 64ths of a layout unit. Snap the baseline just once.
func (p *painter) labelAt(f *face, x, baselinePx int, s string, c ink) int {
	return p.labelFrom(f, x, 0, baselinePx, s, c)
}

// Draw part of a line that starts at x, with the pen already advanced. Parts
// that share an origin are spaced as if they were a single label.
func (p *painter) labelFrom(f *face, x, pen, baselinePx int, s string, c ink) int {
	origin := p.drawX(x)
	for len(s) > 0 && x+pen/64 < p.clip.x+p.clip.w {
		r, l := utf8.DecodeRuneInString(s)
		if n := emojiText(s); n > 0 {
			px := f.Metrics().Height.Round()
			if at := x + (pen+32)/64; !p.drawEmoji(s[:n], at, baselinePx, px, px, c) {
				p.charAt(f, r, at, baselinePx, c)
			}
			pen += p.logical(px) * 64
			s = s[n:]
		} else {
			at := origin + int(math.Round(float64(pen)*float64(p.scale)/64))
			g := p.glyph(f, r)
			if b := g.at; b.w != 0 {
				p.emit(at+g.left, baselinePx+g.dy, b.w, b.h, b.x, b.y, c)
			}
			pen += g.advance*64 + g.sub
			s = s[l:]
		}
	}
	return x + (pen+32)/64
}
func (p *painter) text(x, y int, s string, c ink) int { return p.label(&p.ui, x, y, s, c) }
func (p *painter) note(x, y int, s string, c ink) int { return p.label(&p.small, x, y, s, c) }
func (p *painter) width(f *face, s string) int        { return (p.exactWidth(f, s) + 32) / 64 }

// In 64ths, so callers fitting a line can add up its parts without drift.
func (p *painter) exactWidth(f *face, s string) int {
	n := 0
	for len(s) > 0 {
		l, w := p.labelUnit(f, s)
		n += w
		s = s[l:]
	}
	return n
}

// Draw a control as a separate batch so its text, icons and edges all
// scale together. The viewport origin is at the bottom left in OpenGL.
func (p *painter) beginZoom(x, y int, zoom float64) {
	p.splitFrame = true
	p.flush(false)
	w, h := p.win.pixelW, p.win.pixelH
	p.viewport = box{
		int(math.Round(float64(p.drawX(x)) * (1 - zoom))),
		int(math.Round(float64(h-p.drawY(y)) * (1 - zoom))),
		int(math.Round(float64(w) * zoom)),
		int(math.Round(float64(h) * zoom)),
	}
}

func (p *painter) endZoom() {
	p.flush(false)
	p.viewport = box{}
}

func (p *painter) flush(final bool) {
	mask := final && p.win.alpha && p.win.frame != nil && p.win.frame.corners.mask != 0
	if mask {
		p.windowCorners()
	}
	p.win.batch(p.list, p.blink.fade, mask, p.viewport)
	p.list = p.list[:0]
}
func (p *painter) full() { p.clip = box{0, 0, p.w, p.h} }
