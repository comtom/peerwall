package ui

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

const (
	ScreenW  = 1200
	ScreenH  = 760
	TileSize = 44
	GridX    = 16
	GridY    = 66
	SideX    = 998
	SideW    = 188
)

// rgba returns a properly alpha-premultiplied color.RGBA for Ebitengine.
func rgba(r, g, b, a uint8) color.RGBA {
	if a == 0 {
		return color.RGBA{}
	}
	if a == 255 {
		return color.RGBA{R: r, G: g, B: b, A: 255}
	}
	af := uint32(a)
	return color.RGBA{
		R: uint8((uint32(r) * af) / 255),
		G: uint8((uint32(g) * af) / 255),
		B: uint8((uint32(b) * af) / 255),
		A: a,
	}
}

// withAlpha scales any premultiplied color.RGBA to a new target alpha a (0..255),
// preserving exact premultiplied alpha semantics so translucent fills never blow out!
func withAlpha(c color.RGBA, a uint8) color.RGBA {
	if a == 0 || c.A == 0 {
		return color.RGBA{}
	}
	if c.A == a {
		return c
	}
	// Recover straight RGB (clamped to 255) then premultiply by a
	r := uint32(c.R) * 255 / uint32(c.A)
	g := uint32(c.G) * 255 / uint32(c.A)
	b := uint32(c.B) * 255 / uint32(c.A)
	if r > 255 {
		r = 255
	}
	if g > 255 {
		g = 255
	}
	if b > 255 {
		b = 255
	}
	return rgba(uint8(r), uint8(g), uint8(b), a)
}

func scaleColor(c color.RGBA, factor float64) color.RGBA {
	clamp := func(v float64) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v)
	}
	return color.RGBA{
		R: clamp(float64(c.R) * factor),
		G: clamp(float64(c.G) * factor),
		B: clamp(float64(c.B) * factor),
		A: c.A,
	}
}

var (
	ColBg        = rgba(8, 12, 22, 255)
	ColPanel     = rgba(14, 20, 34, 245)
	ColPanelAlt  = rgba(20, 28, 48, 255)
	ColBorder    = rgba(46, 64, 102, 255)
	ColGridLine  = rgba(22, 32, 54, 255)
	ColRockFill  = rgba(32, 40, 62, 255)
	ColRockEdge  = rgba(92, 112, 160, 255)
	ColSpawn     = rgba(0, 224, 255, 255)
	ColCore      = rgba(255, 68, 152, 255)
	ColPathLine  = rgba(0, 232, 255, 220)
	ColBlocked   = rgba(255, 68, 96, 255)
	ColGold      = rgba(255, 208, 72, 255)
	ColGood      = rgba(68, 240, 158, 255)
	ColWarn      = rgba(255, 168, 56, 255)
	ColFrostAura = rgba(104, 232, 255, 255)
)

var PlayerPalette = []color.RGBA{
	rgba(0, 226, 255, 255),   // 0: Neon Cyan
	rgba(255, 76, 178, 255),  // 1: Hot Magenta
	rgba(92, 248, 134, 255),  // 2: Electric Lime
	rgba(255, 186, 56, 255),  // 3: Solar Amber
	rgba(182, 120, 255, 255), // 4: Cyber Violet
}

func PlayerColor(idx int) color.RGBA {
	if idx < 0 {
		idx = 0
	}
	return PlayerPalette[idx%len(PlayerPalette)]
}

type rect struct {
	X, Y, W, H float32
}

func (r rect) Contains(px, py int) bool {
	x, y := float32(px), float32(py)
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

func drawBox(dst *ebiten.Image, r rect, fill, border color.RGBA, strokeW float32) {
	vector.DrawFilledRect(dst, r.X, r.Y, r.W, r.H, fill, false)
	if strokeW > 0 {
		vector.StrokeRect(dst, r.X, r.Y, r.W, r.H, strokeW, border, false)
	}
}

func drawRegularPoly(dst *ebiten.Image, cx, cy, radius float32, sides int, rot float64, stroke color.RGBA, strokeW float32) {
	if sides < 3 {
		return
	}
	step := 2 * math.Pi / float64(sides)
	var prevX, prevY float32
	for i := 0; i <= sides; i++ {
		sinA, cosA := math.Sincos(rot + float64(i)*step)
		x := cx + float32(cosA)*radius
		y := cy + float32(sinA)*radius
		if i > 0 {
			drawAALine(dst, prevX, prevY, x, y, strokeW, stroke)
		}
		prevX, prevY = x, y
	}
}
