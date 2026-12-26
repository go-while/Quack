package main

import (
	"image"
	"math"
)

type symbol int

const projectDuckSize = 88

const (
	iconSearch symbol = iota
	iconQuickOpen
	iconRight
	iconDown
	iconUp
	iconFile
	iconDot
	iconClose
	iconTabClose
	iconSmallClose
	iconPin
	iconCloseRight
	iconCloseOthers
	iconMinimize
	iconMaximize
	iconRestore
	iconGear
	iconBack
	iconCheck
	iconPlus
	iconMinus
	iconDeletion
	iconBranch
	iconGitDiff
	iconPencil
	iconNewFile
	iconNewFolder
	iconRename
	iconDuplicate
	iconCut
	iconClipboard
	iconTrash
	iconSave
	iconSaveAll
	iconInfo
	iconWarning
	iconClock
	iconDuckShadow // the shadows follow the order of logoKind
	iconMacShadow
	iconProjectShadow
	iconWelcomeShadow
	iconStartShadow
	iconFolder
	iconFolderOpen
	iconScrollUp
	iconScrollDown
	iconRegular
	iconVim
	iconEmacs
	iconWrap
	iconCollapseAll
	iconExternal
	iconMatchCase
	iconWholeWord
	iconRegexp
	iconArrowUp
	iconArrowDown
	iconDownload
	iconMerge
	iconUseBoth
	iconUndo
	iconReset
	iconCheckout
	iconCompare
	iconCherry
	iconRebase
	iconTag
	iconCommit
	iconStash
	iconRemote
	iconUpload
	iconChecked
	iconUnchecked
	iconKey
	iconPalette
	iconEditor
	iconMouse
	iconWrench
	iconExtension
	iconIdea
	iconIdeaSquint
	iconCount
)

func (p *painter) icon(id symbol, x, y int, c ink) {
	p.iconAt(id, p.drawX(x), p.drawY(y), c)
}

func (p *painter) iconAt(id symbol, x, y int, c ink) {
	b := p.icons[id]
	if b.w == 0 {
		b = p.cacheMask(p.iconMask(id))
		p.icons[id] = b
	}
	p.emit(x-b.w/2, y-b.h/2, b.w, b.h, b.x, b.y, c)
}

func (s scale) scrollArrowSize() int { return int(math.Round(3.5 * float64(s))) }

// Rasterize once at device resolution. A one-pixel coverage ramp along
// each stroke keeps diagonals and circular edges smooth at fractional DPI.
func (p *painter) iconMask(id symbol) *image.Alpha {
	dpi := p.scale
	switch id {
	case iconDuckShadow, iconMacShadow, iconProjectShadow, iconWelcomeShadow, iconStartShadow:
		return logoShadow(p.logoImage(logoKind(id - iconDuckShadow)))
	case iconRegular, iconVim, iconEmacs:
		return keyboardMask(id, 2*dpi.px(10))
	}
	size := 2 * dpi.px(10)
	if id == iconIdea || id == iconIdeaSquint {
		size = 2 * dpi.px(16)
	}
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	s := float64(dpi)
	pen := 1.45 * s
	center := float64(size / 2)
	switch id {
	case iconBranch, iconGitDiff, iconPencil, iconFile, iconWrap, iconMaximize, iconMinimize, iconRestore, iconCollapseAll, iconExternal, iconNewFile, iconNewFolder, iconFolder, iconFolderOpen, iconDuplicate, iconClipboard, iconTrash, iconSave, iconSaveAll, iconDownload, iconMerge, iconUseBoth, iconCheckout, iconCompare, iconRebase,
		iconCommit, iconStash, iconRemote, iconUpload, iconChecked, iconUnchecked, iconPalette, iconEditor, iconMouse, iconWrench:
		// Align the edges of straight strokes to whole device pixels.
		pen = math.Max(1, math.Round(1.15*s))
		center += math.Mod(pen, 2) / 2
	}
	coord := func(v float64) float64 { return center + math.Round(v*s) }
	cover := func(distance func(x, y float64) float64) {
		for i := range mask.Pix {
			x, y := float64(i%size)+0.5, float64(i/size)+0.5
			a := min(1.0, max(0.0, 0.5-distance(x, y)))
			mask.Pix[i] = max(mask.Pix[i], uint8(255*a+0.5))
		}
	}
	stroke := func(points ...float64) {
		for i := 2; i < len(points); i += 2 {
			x0, y0 := coord(points[i-2]), coord(points[i-1])
			dx, dy := coord(points[i])-x0, coord(points[i+1])-y0
			length2 := dx*dx + dy*dy
			cover(func(x, y float64) float64 {
				x, y = x-x0, y-y0
				t := min(1.0, max(0.0, (x*dx+y*dy)/length2))
				return math.Hypot(x-t*dx, y-t*dy) - pen/2
			})
		}
	}
	switch id {
	case iconIdea, iconIdeaSquint:
		// A little smiling bulb. Cut the eyes and smile out of the glass.
		cover(func(x, y float64) float64 {
			x, y = (x-center)/s, (y-center)/s+2
			bulb := math.Min(math.Hypot(x, y)-7.5, max(math.Abs(x)-4, math.Abs(y-7)-2))
			eye := math.Hypot(math.Abs(x)-3, y+.5) - 1
			if id == iconIdeaSquint {
				// Two happy little arcs while the tip is squeezed.
				eye = max(math.Abs(math.Hypot(math.Abs(x)-3, y-.3)-1.4)-.65, y)
			}
			smile := max(math.Abs(math.Hypot(x, y-.8)-2.5)-.65, 1.8-y)
			return max(bulb, -eye, -smile) * s
		})
		pen = 1.8 * s
		stroke(-3, 10, 3, 10)
		stroke(-1.5, 13, 1.5, 13)
		for i := -2; i <= 2; i++ {
			x, y := math.Sincos(float64(i) * math.Pi / 4)
			stroke(10*x, -2-10*y, 12*x, -2-12*y)
		}
	case iconMatchCase, iconWholeWord:
		// Lowercase a as a bowl and a stem, shared by Aa and the
		// bracketed ab.
		ring := func(x0, y0 float64) {
			cx, cy := center+x0*s, center+y0*s
			cover(func(x, y float64) float64 { return math.Abs(math.Hypot(x-cx, y-cy)-2.2*s) - pen/2 })
		}
		if id == iconMatchCase {
			stroke(-8, 4, -4.5, -5, -1, 4)
			stroke(-6.8, 1, -2.2, 1)
			ring(4, 1.8)
			stroke(6.5, -1, 6.5, 4)
			break
		}
		ring(-3.6, -.7)
		stroke(-1.2, -3.2, -1.2, 1.5)
		stroke(1.6, -6, 1.6, 1.5)
		ring(4, -.7)
		stroke(-7, 3, -7, 6, 7, 6, 7, 3)
	case iconRegexp:
		cover(func(x, y float64) float64 { return math.Hypot(x-center+5*s, y-center-4*s) - 1.5*s })
		stroke(2.5, -6, 2.5, 3)
		stroke(-1.4, -3.75, 6.4, .75)
		stroke(-1.4, .75, 6.4, -3.75)
	case iconSearch:
		c := coord(-1.5)
		cover(func(x, y float64) float64 {
			return math.Abs(math.Hypot(x-c, y-c)-5.25*s) - pen/2
		})
		stroke(2, 2, 6, 6)
	case iconQuickOpen:
		stroke(-6, -4, -2, 0, -6, 4)
		stroke(0, 4, 6, 4)
	case iconRight:
		stroke(-2, -4, 2, 0, -2, 4)
	case iconDown:
		stroke(-4, -2, 0, 2, 4, -2)
	case iconUp:
		stroke(-4, 2, 0, -2, 4, 2)
	case iconScrollUp, iconScrollDown:
		// Odd pixel widths put the handle center on a pixel center.
		mid := center + float64(dpi.thumbWidth()%2)/2
		half := float64(dpi.scrollArrowSize()) / 2
		cover(func(x, y float64) float64 {
			y -= center
			if id == iconScrollUp {
				y = -y
			}
			return math.Max(-half-y, math.Abs(x-mid)+y-half)
		})
	case iconDot:
		cover(func(x, y float64) float64 { return math.Hypot(x-center, y-center) - 3.5*s })
	case iconClose:
		stroke(-4.5, -4.5, 4.5, 4.5)
		stroke(-4.5, 4.5, 4.5, -4.5)
	case iconTabClose:
		stroke(-3.5, -3.5, 3.5, 3.5)
		stroke(-3.5, 3.5, 3.5, -3.5)
	case iconSmallClose:
		stroke(-2.5, -2.5, 2.5, 2.5)
		stroke(-2.5, 2.5, 2.5, -2.5)
	case iconPin:
		stroke(1, -7, 7, -1)
		stroke(2, -6, -2, -2, -6, -2, 2, 6, 2, 2, 6, -2)
		stroke(-2, 2, -7, 7)
	case iconCloseRight:
		stroke(-6, -5, -6, 5)
		stroke(-1, -3.5, 6, 3.5)
		stroke(-1, 3.5, 6, -3.5)
	case iconCloseOthers:
		stroke(0, -5, 0, 5)
		for _, x := range []float64{-5, 5} {
			stroke(x-2, -2, x+2, 2)
			stroke(x-2, 2, x+2, -2)
		}
	case iconMinimize:
		stroke(-5, 3, 5, 3)
	case iconMaximize:
		stroke(-5, -5, 5, -5, 5, 5, -5, 5, -5, -5)
	case iconRestore, iconCollapseAll:
		stroke(-6, -3, 3, -3, 3, 6, -6, 6, -6, -3)
		stroke(-3, -3, -3, -6, 6, -6, 6, 3, 3, 3)
		if id == iconCollapseAll {
			stroke(-4, 1.5, 1, 1.5)
		}
	case iconGear:
		cover(func(x, y float64) float64 {
			x, y = x-center, y-center
			r := math.Hypot(x, y)
			// A light continuous outline with six rounded teeth.
			rim := (5.7 + .75*math.Cos(6*math.Atan2(x, y))) * s
			return min(math.Abs(r-2*s), math.Abs(r-rim)) - .58*s
		})
	case iconBack:
		stroke(-6, 0, 6, 0)
		stroke(-1, -5, -6, 0, -1, 5)
	case iconUndo:
		// An arrow turning back on itself.
		stroke(-2, -6, -5, -3, -2, 0)
		stroke(-5, -3, 2, -3, 4, -2, 5, 0, 5, 2, 4, 4, 2, 5, -2, 5)
	case iconReset:
		// Most of a circle, turning back to where it began.
		cover(func(x, y float64) float64 {
			x, y = x-center, y-center
			if x < 0 && y < 0 && y > -3*s {
				return 1
			}
			return math.Abs(math.Hypot(x, y)-5.5*s) - pen/2
		})
		stroke(-5, -7, -5, -3, -1, -3)
	case iconCheckout:
		// Stepping in through a door.
		stroke(1, -6, 6, -6, 6, 6, 1, 6)
		stroke(-6, 0, 2, 0)
		stroke(-1, -3, 2, 0, -1, 3)
	case iconCompare:
		stroke(-5, -3, 5, -3)
		stroke(2, -6, 5, -3, 2, 0)
		stroke(-5, 4, 5, 4)
		stroke(-2, 1, -5, 4, -2, 7)
	case iconCherry:
		for _, point := range [][2]float64{{-3.5, 4}, {4, 3}} {
			x0, y0 := center+point[0]*s, center+point[1]*s
			cover(func(x, y float64) float64 { return math.Abs(math.Hypot(x-x0, y-y0)-2.5*s) - pen/2 })
		}
		stroke(-3, 2, -1, -3, 3, -7, 4, 0)
	case iconRebase:
		// Two commits, and others moving up on top of them.
		stroke(-4, -3, -4, 3)
		for _, y0 := range []float64{coord(-5), coord(5)} {
			cover(func(x, y float64) float64 {
				return math.Abs(math.Hypot(x-coord(-4), y-y0)-2*s) - pen/2
			})
		}
		stroke(4, 7, 4, -6)
		stroke(1, -3, 4, -6, 7, -3)
	case iconTag:
		stroke(-6, -6, 0, -6, 7, 1, 1, 7, -6, 0, -6, -6)
		cover(func(x, y float64) float64 { return math.Hypot(x-center+3*s, y-center+3*s) - 1.1*s })
	case iconCommit:
		// A single commit on its line.
		stroke(-8, 0, -4, 0)
		stroke(4, 0, 8, 0)
		cover(func(x, y float64) float64 { return math.Abs(math.Hypot(x-coord(0), y-coord(0))-3.5*s) - pen/2 })
	case iconStash:
		// A box with a lid and a handle.
		stroke(-7, -6, 7, -6, 7, -2, -7, -2, -7, -6)
		stroke(-6, -2, -6, 6, 6, 6, 6, -2)
		stroke(-2, 2, 2, 2)
	case iconRemote:
		// Two servers in a rack.
		for _, y := range []float64{-6, 1} {
			stroke(-6, y, 6, y, 6, y+5, -6, y+5, -6, y)
			stroke(-3, y+2.5, -2, y+2.5)
		}
	case iconUpload:
		// An arrow leaving a tray.
		stroke(0, 2, 0, -6)
		stroke(-3, -3, 0, -6, 3, -3)
		stroke(-5, 2, -5, 5, 5, 5, 5, 2)
	case iconChecked, iconUnchecked:
		stroke(-6, -6, 6, -6, 6, 6, -6, 6, -6, -6)
		if id == iconChecked {
			stroke(-3, 0, -1, 2, 3, -2)
		}
	case iconKey:
		cover(func(x, y float64) float64 { return math.Abs(math.Hypot(x-center+4*s, y-center)-3*s) - pen/2 })
		stroke(-1, 0, 7, 0, 7, 3)
		stroke(4, 0, 4, 3)
	case iconPalette:
		// A round palette whose edge curls into a thumb notch, with dabs
		// of paint spaced evenly around it.
		var outline [][2]float64
		arc := func(x, y, r, from, to float64) {
			for i := 0.0; i <= 24; i++ {
				sin, cos := math.Sincos((from + (to-from)*i/24) * math.Pi / 180)
				outline = append(outline, [2]float64{center + (x+r*cos)*s, center + (y+r*sin)*s})
			}
		}
		arc(0, 0, 7.25, 90, 360)
		arc(3.75, 0, 3.5, 0, 90)
		arc(2.5, 5, 1.5, -90, -180)
		arc(-.125, 6.125, 1.125, 0, 90)
		cover(func(x, y float64) float64 {
			d := math.Inf(1)
			for i := 1; i < len(outline); i++ {
				a, b := outline[i-1], outline[i]
				dx, dy := b[0]-a[0], b[1]-a[1]
				t := min(1.0, max(0.0, ((x-a[0])*dx+(y-a[1])*dy)/(dx*dx+dy*dy)))
				d = min(d, math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy))
			}
			return d - pen/2
		})
		for _, angle := range []float64{165, 222, 279, 336} {
			sin, cos := math.Sincos(angle * math.Pi / 180)
			x0, y0 := center+4*cos*s, center+4*sin*s
			cover(func(x, y float64) float64 { return math.Hypot(x-x0, y-y0) - 1.05*s })
		}
	case iconEditor:
		// Indented lines of code in a window.
		r := 2 * s
		w, h := coord(8)-center-r, coord(7)-center-r
		cover(func(x, y float64) float64 {
			dx, dy := math.Abs(x-center)-w, math.Abs(y-center)-h
			return math.Abs(math.Hypot(max(0, dx), max(0, dy))-r) - pen/2
		})
		stroke(-5, -3, 0, -3)
		stroke(-2, 0, 5, 0)
		stroke(-5, 3, -1, 3)
	case iconMouse:
		// A mouse with its wheel.
		r := coord(5) - center
		flat := coord(7) - center - r
		cover(func(x, y float64) float64 {
			return math.Abs(math.Hypot(x-center, max(0, math.Abs(y-center)-flat))-r) - pen/2
		})
		stroke(0, -4, 0, -1)
	case iconExtension:
		// A diagonal puzzle piece. Round the joins where the tabs and
		// sockets meet the sides, in units of the tab radius.
		r := 1.82 * s
		join := func(a, b float64) float64 {
			const corner = .4
			return max(corner, min(a, b)) - math.Hypot(max(0, corner-a), max(0, corner-b))
		}
		cover(func(x, y float64) float64 {
			x, y = (x-center)/r, (y-center)/r
			along, across := math.Abs(x-y)/math.Sqrt2, math.Abs(x+y)/math.Sqrt2
			body := math.Hypot(max(0, along-2), max(0, across-2)) - 1
			tab := math.Hypot(max(0, along-4), across) - 1
			socket := math.Hypot(along, min(0, across-2)) - 1
			piece := join(body, tab)
			return math.Abs(join(-piece, socket))*r - pen/2
		})
	case iconWrench:
		// An open jaw facing up and right, on a rounded handle.
		cover(func(x, y float64) float64 {
			x, y = (x-center)/s, (y-center)/s
			along, across := (x-y)/math.Sqrt2, math.Abs(x+y)/math.Sqrt2
			head := math.Hypot(along-4, across) - 4.7
			handle := math.Hypot(along-min(4, max(-6.5, along)), across) - 2
			jaw := 1.7 - math.Hypot(min(0, along-4.5), across)
			return math.Abs(max(min(head, handle), jaw))*s - pen/2
		})
	case iconArrowUp:
		stroke(0, 5, 0, -5)
		stroke(-4, -1, 0, -5, 4, -1)
	case iconArrowDown:
		stroke(0, -5, 0, 5)
		stroke(-4, 1, 0, 5, 4, 1)
	case iconDownload:
		// An arrow dropping into a tray.
		stroke(0, -6, 0, 2)
		stroke(-3, -1, 0, 2, 3, -1)
		stroke(-5, 2, -5, 5, 5, 5, 5, 2)
	case iconUseBoth:
		// Two versions dropping in together.
		for _, x := range []float64{-4, 4} {
			stroke(x, -5, x, 5)
			stroke(x-3, 2, x, 5, x+3, 2)
		}
	case iconMerge:
		// A branch joining the line beside it.
		stroke(-4, -3, -4, 3)
		stroke(-4, -3, -2, 1, 2, 2)
		for _, point := range [][2]float64{{-4, -5}, {-4, 5}, {4, 2}} {
			x0, y0 := coord(point[0]), coord(point[1])
			cover(func(x, y float64) float64 {
				return math.Abs(math.Hypot(x-x0, y-y0)-2*s) - pen/2
			})
		}
	case iconCheck:
		stroke(-5, 0, -1, 4, 5, -4)
	case iconExternal:
		// An open box with an arrow leaving its corner.
		stroke(-1, -5, -5, -5, -5, 5, 5, 5, 5, 1)
		stroke(-1, 1, 5, -5)
		stroke(1, -5, 5, -5, 5, -1)
	case iconNewFile:
		stroke(1, 7, -5, 7, -5, -7, 1, -7, 5, -3, 5, -1)
		stroke(1, -7, 1, -3, 5, -3)
		stroke(5, 1, 5, 7)
		stroke(2, 4, 8, 4)
	case iconFolder:
		stroke(-7, 5, -7, -5, -2, -5, 0, -3, 7, -3, 7, 5, -7, 5)
	case iconFolderOpen:
		stroke(-7, 5, -7, -5, -2, -5, 0, -3, 5, -3, 5, -1)
		stroke(-7, 5, -4, -1, 8, -1, 5, 5, -7, 5)
	case iconNewFolder:
		stroke(0, 5, -7, 5, -7, -5, -2, -5, 0, -3, 7, -3, 7, 0)
		stroke(5, 1, 5, 7)
		stroke(2, 4, 8, 4)
	case iconRename:
		stroke(-6, 6, -5, 2, 4, -7, 7, -4, -2, 5, -6, 6)
		stroke(2, -5, 5, -2)
		stroke(1, 6, 7, 6)
	case iconDuplicate:
		stroke(-4, 3, -6, 3, -6, -6, 3, -6, 3, -4)
		stroke(-2, -2, 6, -2, 6, 6, -2, 6, -2, -2)
	case iconCut:
		for _, sign := range []float64{-1, 1} {
			cover(func(x, y float64) float64 {
				return math.Abs(math.Hypot(x-coord(-4.5), y-coord(sign*4))-2.3*s) - pen/2
			})
			stroke(-3, sign*2.5, 6, -sign*5)
		}
	case iconClipboard:
		stroke(-2, -5, -5, -5, -5, 7, 5, 7, 5, -5, 2, -5)
		stroke(-2, -7, 2, -7, 2, -3, -2, -3, -2, -7)
		stroke(-2, 0, 2, 0)
		stroke(-2, 3, 1, 3)
	case iconTrash:
		stroke(-7, -4, 7, -4)
		stroke(-2, -4, -2, -7, 2, -7, 2, -4)
		stroke(-5, -4, -4, 6, 4, 6, 5, -4)
		stroke(-1.5, -1, -1.5, 3)
		stroke(1.5, -1, 1.5, 3)
	case iconSave:
		stroke(-6, -6, 3, -6, 6, -3, 6, 6, -6, 6, -6, -6)
		stroke(-3, -6, -3, -2, 2, -2, 2, -6)
		stroke(-3, 6, -3, 1, 3, 1, 3, 6)
	case iconSaveAll:
		stroke(-6, 4, -7, 4, -7, -7, 2, -7, 3, -6)
		stroke(-4, -4, 4, -4, 7, -1, 7, 7, -4, 7, -4, -4)
		stroke(-1, -4, -1, -1, 3, -1, 3, -4)
		stroke(-1, 7, -1, 2, 4, 2, 4, 7)
	case iconInfo:
		stroke(-1, -1, 0, -1, 0, 4)
		stroke(-2, 4, 2, 4)
		cover(func(x, y float64) float64 { return math.Hypot(x-center, y-coord(-4)) - s })
	case iconWarning:
		stroke(0, -5, 0, 1)
		cover(func(x, y float64) float64 { return math.Hypot(x-center, y-coord(4)) - s })
	case iconClock:
		cover(func(x, y float64) float64 { return math.Abs(math.Hypot(x-center, y-center)-6*s) - pen/2 })
		stroke(0, -3, 0, 0, 3, 2)
	case iconWrap:
		stroke(-7, -6, 6, -6)
		stroke(-7, -1, 4, -1)
		stroke(-7, 4, -4, 4)
		stroke(4, 4, 0, 4)
		stroke(2.5, 1.5, 0, 4, 2.5, 6.5)
		x0, y0 := coord(4), (coord(-1)+coord(4))/2
		cover(func(x, y float64) float64 {
			if x < x0 {
				return 1
			}
			return math.Abs(math.Hypot(x-x0, y-y0)-(coord(4)-y0)) - pen/2
		})
	case iconBranch:
		stroke(-4, -3, -4, 3)
		r := coord(3) - center
		flat := coord(4) - center - r
		cover(func(x, y float64) float64 {
			x, y = x-center, y-center
			if x < 0 {
				x, y = -x, -y
			}
			if x <= flat {
				return math.Abs(y) - pen/2
			}
			if y < -r {
				return math.Hypot(x-flat-r, y+r) - pen/2
			}
			return math.Abs(math.Hypot(x-flat, y+r)-r) - pen/2
		})
		for _, point := range [][2]float64{{-4, -5}, {-4, 5}, {4, -5}} {
			x0, y0 := coord(point[0]), coord(point[1])
			cover(func(x, y float64) float64 {
				return math.Abs(math.Hypot(x-x0, y-y0)-2*s) - pen/2
			})
		}
	case iconGitDiff:
		// A plus over a minus, as large as the branch beside it.
		stroke(-4, -2, 4, -2)
		stroke(0, -6, 0, 2)
		stroke(-4, 6, 4, 6)
	case iconPencil:
		stroke(-6, 6, -5, 2, 3, -6, 6, -3, -2, 5, -6, 6)
		stroke(1, -4, 4, -1)
	case iconFile:
		// A rounded page outline with room for the folded corner.
		r := 2 * s
		w, h := coord(6)-center-r, coord(7)-center-r
		cover(func(x, y float64) float64 {
			if x > coord(1) && y < coord(-2) {
				return 1
			}
			dx, dy := math.Abs(x-center)-w, math.Abs(y-center)-h
			return math.Abs(math.Hypot(max(0, dx), max(0, dy))-r) - pen/2
		})
		stroke(1, -7, 6, -2, 1, -2, 1, -7)
		stroke(-3, 1, 3, 1)
		stroke(-3, 4, 1, 4)
	case iconPlus, iconMinus:
		stroke(-5, 0, 5, 0)
		if id == iconPlus {
			stroke(0, -5, 0, 5)
		}
	case iconDeletion:
		cover(func(x, y float64) float64 {
			x, y = x-center, y-center
			return math.Max(-4*s-x, (x+2*math.Abs(y)-6*s)/math.Sqrt(5))
		})
	}
	return mask
}
