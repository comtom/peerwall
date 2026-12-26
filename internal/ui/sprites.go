package ui

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"freenet-td/internal/sim"
)

func enemyPrimaryColor(kind sim.EnemyKind) color.RGBA {
	switch kind {
	case sim.EnemySwarm:
		return rgba(255, 232, 78, 255)
	case sim.EnemyRunner:
		return rgba(255, 86, 118, 255)
	case sim.EnemyBrute:
		return rgba(255, 136, 48, 255)
	case sim.EnemyDisruptor:
		return rgba(196, 98, 255, 255)
	case sim.EnemyBoss:
		return rgba(255, 52, 162, 255)
	default:
		return rgba(255, 100, 120, 255)
	}
}

func lerpF(a, b, t float32) float32 {
	return a + (b-a)*t
}

func drawCyberBox(dst *ebiten.Image, r rect, fill, border color.RGBA, accent color.RGBA) {
	if fill.A > 0 {
		vector.DrawFilledRect(dst, r.X, r.Y, r.W, r.H, fill, false)
	}
	// Delicate glass sheen along top edge
	vector.DrawFilledRect(dst, r.X+1, r.Y+1, r.W-2, 2, withAlpha(accent, 34), false)
	vector.StrokeRect(dst, r.X, r.Y, r.W, r.H, 1.1, border, false)

	// Precision sci-fi corner brackets
	bl := float32(7)
	if r.W < 28 || r.H < 28 {
		bl = 4
	}
	bc := withAlpha(accent, 220)
	vector.StrokeLine(dst, r.X, r.Y, r.X+bl, r.Y, 1.8, bc, false)
	vector.StrokeLine(dst, r.X, r.Y, r.X, r.Y+bl, 1.8, bc, false)
	vector.StrokeLine(dst, r.X+r.W-bl, r.Y, r.X+r.W, r.Y, 1.8, bc, false)
	vector.StrokeLine(dst, r.X+r.W, r.Y, r.X+r.W, r.Y+bl, 1.8, bc, false)
	vector.StrokeLine(dst, r.X, r.Y+r.H, r.X+bl, r.Y+r.H, 1.8, bc, false)
	vector.StrokeLine(dst, r.X, r.Y+r.H-bl, r.X, r.Y+r.H, 1.8, bc, false)
	vector.StrokeLine(dst, r.X+r.W-bl, r.Y+r.H, r.X+r.W, r.Y+r.H, 1.8, bc, false)
	vector.StrokeLine(dst, r.X+r.W, r.Y+r.H-bl, r.X+r.W, r.Y+r.H, 1.8, bc, false)
}

func drawCyberButton(dst *ebiten.Image, r rect, label string, accent color.RGBA, active, hovered, disabled bool) {
	fill := ColPanelAlt
	border := withAlpha(ColBorder, 210)
	bracket := withAlpha(accent, 115)
	if disabled {
		fill = rgba(14, 18, 30, 210)
		border = rgba(32, 40, 58, 175)
		bracket = rgba(46, 56, 78, 110)
	} else if active {
		fill = rgba(accent.R/5+10, accent.G/5+12, accent.B/5+18, 255)
		border = withAlpha(accent, 230)
		bracket = rgba(245, 252, 255, 240)
	} else if hovered {
		fill = rgba(accent.R/8+18, accent.G/8+24, accent.B/8+38, 255)
		border = withAlpha(accent, 200)
		bracket = accent
	}
	drawCyberBox(dst, r, fill, border, bracket)
	if active && !disabled {
		drawGlowOrb(dst, r.X+r.W/2, r.Y+r.H/2, r.W*0.32, accent, 0.16)
	}
	tx := int(r.X) + 8
	ty := int(r.Y + (r.H-14)/2)
	ebitenutil.DebugPrintAt(dst, label, tx, ty)
}

// drawRangeIndicator draws a whisper-transparent holographic range ring so everything underneath
// (towers, rocks, enemies, path lines) stays 100% crisp and legible.
func drawRangeIndicator(dst *ebiten.Image, cx, cy, rad float32, col color.RGBA, animTick int) {
	if rad <= 4 {
		return
	}
	// Ultra-subtle ~6% opacity fill (properly premultiplied!)
	vector.DrawFilledCircle(dst, cx, cy, rad, withAlpha(col, 15), true)
	// Faint inner concentric reference ring
	vector.StrokeCircle(dst, cx, cy, rad*0.62, 1.0, withAlpha(col, 28), true)
	// Crisp rotating dashed perimeter ring
	drawSegmentedRing(dst, cx, cy, rad, 36, float64(animTick)*0.008, withAlpha(col, 130), 1.4)
	// Subtle thin outer halo
	vector.StrokeCircle(dst, cx, cy, rad, 1.0, withAlpha(col, 38), true)
	// 4 precision cardinal reticle ticks
	for i := 0; i < 4; i++ {
		ang := float64(i) * math.Pi / 2
		ca, sa := float32(math.Cos(ang)), float32(math.Sin(ang))
		vector.StrokeLine(dst, cx+ca*(rad-5), cy+sa*(rad-5), cx+ca*(rad+3), cy+sa*(rad+3), 1.6, withAlpha(col, 175), true)
	}
}

func drawRockTile(dst *ebiten.Image, px, py float32) {
	cx := px + TileSize/2
	cy := py + TileSize/2
	// Soft drop shadow
	vector.DrawFilledRect(dst, px+5, py+6, TileSize-7, TileSize-7, rgba(2, 4, 10, 145), false)
	// Recessed dark obsidian base
	vector.DrawFilledRect(dst, px+3, py+3, TileSize-6, TileSize-6, rgba(22, 28, 46, 255), false)
	// Elevated faceted crystal center
	vector.DrawFilledRect(dst, px+7, py+6, TileSize-14, TileSize-14, rgba(36, 46, 74, 255), false)
	// Top-left bevel highlight & bottom-right deep shadow
	vector.StrokeLine(dst, px+3, py+3, px+TileSize-3, py+3, 1.4, rgba(102, 128, 182, 220), false)
	vector.StrokeLine(dst, px+3, py+3, px+3, py+TileSize-3, 1.4, rgba(84, 108, 158, 210), false)
	vector.StrokeLine(dst, px+3, py+TileSize-3, px+TileSize-3, py+TileSize-3, 1.4, rgba(16, 20, 34, 240), false)
	vector.StrokeLine(dst, px+TileSize-3, py+3, px+TileSize-3, py+TileSize-3, 1.4, rgba(16, 20, 34, 240), false)
	// Facet ridges
	vector.StrokeLine(dst, px+4, py+4, cx-3, cy-4, 1.2, rgba(124, 154, 212, 200), true)
	vector.StrokeLine(dst, px+TileSize-4, py+4, cx+4, cy-3, 1.1, rgba(92, 116, 170, 180), true)
	vector.StrokeLine(dst, cx-3, cy-4, cx+4, cy+5, 1.2, rgba(132, 162, 222, 190), true)
	vector.StrokeLine(dst, px+4, py+TileSize-4, cx-3, cy+5, 1.0, rgba(50, 64, 98, 180), true)
	vector.DrawFilledCircle(dst, cx-3, cy-4, 1.8, rgba(186, 222, 255, 200), true)
}

func drawSpawnPortal(dst *ebiten.Image, px, py float32, animTick int) {
	cx := px + TileSize/2
	cy := py + TileSize/2
	t := float64(animTick)
	pulse := float32(0.5 + 0.5*math.Sin(t*0.09))

	drawGlowOrb(dst, cx, cy, TileSize*0.82, ColSpawn, 0.28+pulse*0.16)
	vector.DrawFilledRect(dst, px+2, py+2, TileSize-4, TileSize-4, rgba(6, 30, 48, 200), false)
	vector.StrokeRect(dst, px+2, py+2, TileSize-4, TileSize-4, 1.2, withAlpha(ColSpawn, 110), false)

	drawRegularPoly(dst, cx, cy, 15+pulse*2.2, 6, t*0.038, withAlpha(ColSpawn, 215), 1.8)
	drawRegularPoly(dst, cx, cy, 10-pulse*1.4, 4, -t*0.068, rgba(190, 250, 255, 220), 1.4)
	vector.DrawFilledCircle(dst, cx, cy, 3.8+pulse*1.4, rgba(230, 255, 255, 240), true)

	for i := 0; i < 2; i++ {
		off := float32(math.Mod(t*0.38+float64(i)*10, 18)) - 9
		alpha := uint8(200 * (1.0 - math.Abs(float64(off))/10.0))
		col := withAlpha(ColSpawn, alpha)
		vector.StrokeLine(dst, cx+off-3, cy-5, cx+off+2, cy, 1.6, col, true)
		vector.StrokeLine(dst, cx+off+2, cy, cx+off-3, cy+5, 1.6, col, true)
	}
}

func drawFortressCore(dst *ebiten.Image, px, py float32, animTick int, hp, maxHP int) {
	cx := px + TileSize/2
	cy := py + TileSize/2
	t := float64(animTick)

	// Destroyed Core wreckage state (unmistakable visual ruin!)
	if hp <= 0 {
		flicker := float32(0.45 + 0.45*math.Sin(t*0.26))
		drawGlowOrb(dst, cx, cy, TileSize*0.85, ColBlocked, 0.25+flicker*0.28)
		vector.DrawFilledRect(dst, px+2, py+2, TileSize-4, TileSize-4, rgba(32, 8, 14, 235), false)
		vector.StrokeRect(dst, px+2, py+2, TileSize-4, TileSize-4, 1.8, withAlpha(ColBlocked, 210), false)
		// Shattered red X + jagged crack lines
		vector.StrokeLine(dst, px+7, py+7, px+TileSize-7, py+TileSize-7, 2.8, ColBlocked, true)
		vector.StrokeLine(dst, px+TileSize-7, py+7, px+7, py+TileSize-7, 2.8, ColBlocked, true)
		drawRegularPoly(dst, cx, cy, 13, 6, 0.25, withAlpha(ColBlocked, 140), 1.4)
		vector.DrawFilledCircle(dst, cx, cy, 3.5+flicker*2, rgba(255, 160, 120, 220), true)
		return
	}

	hpFrac := float32(hp) / float32(maxHP)
	if hpFrac < 0 {
		hpFrac = 0
	}

	coreCol := ColCore
	pulseSpeed := 0.08
	if hpFrac < 0.5 {
		coreCol = ColWarn
		pulseSpeed = 0.14
	}
	if hpFrac <= 0.25 {
		coreCol = ColBlocked
		pulseSpeed = 0.22
	}
	pulse := float32(0.5 + 0.5*math.Sin(t*pulseSpeed))

	drawGlowOrb(dst, cx, cy, TileSize*0.9, coreCol, 0.32+pulse*0.2)
	vector.DrawFilledRect(dst, px+2, py+2, TileSize-4, TileSize-4, rgba(40, 10, 30, 210), false)
	vector.StrokeRect(dst, px+2, py+2, TileSize-4, TileSize-4, 1.2, withAlpha(coreCol, 120), false)

	drawRegularPoly(dst, cx, cy, 15.5+pulse*1.8, 6, t*0.025, coreCol, 2.0)
	drawRegularPoly(dst, cx, cy, 10.5, 3, -t*0.05, rgba(255, 205, 232, 225), 1.6)
	drawRegularPoly(dst, cx, cy, 10.5, 3, -t*0.05+math.Pi, rgba(255, 205, 232, 225), 1.6)
	vector.DrawFilledCircle(dst, cx, cy, 4.2+pulse*1.2, rgba(255, 255, 255, 240), true)

	// Segmented HP arc around nexus
	segs := 16
	litSegs := int(math.Ceil(float64(segs) * float64(hpFrac)))
	for i := 0; i < segs; i++ {
		a1 := -math.Pi/2 + float64(i)*2*math.Pi/float64(segs)
		a2 := a1 + (2*math.Pi/float64(segs))*0.72
		r := float32(19.2)
		col := rgba(55, 28, 46, 175)
		if i < litSegs {
			col = coreCol
		}
		vector.StrokeLine(dst,
			cx+float32(math.Cos(a1))*r, cy+float32(math.Sin(a1))*r,
			cx+float32(math.Cos(a2))*r, cy+float32(math.Sin(a2))*r,
			2.1, col, true)
	}
}

func drawFlowingPath(dst *ebiten.Image, path []sim.Coord, col color.RGBA, animTick int, sx, sy float32) {
	if len(path) < 2 {
		return
	}
	// Delicate layered neon road spine (now properly premultiplied — super clean!)
	for i := 0; i < len(path)-1; i++ {
		x1 := float32(GridX+path[i].X*TileSize+TileSize/2) + sx
		y1 := float32(GridY+path[i].Y*TileSize+TileSize/2) + sy
		x2 := float32(GridX+path[i+1].X*TileSize+TileSize/2) + sx
		y2 := float32(GridY+path[i+1].Y*TileSize+TileSize/2) + sy
		vector.StrokeLine(dst, x1, y1, x2, y2, 10, withAlpha(col, 22), true)
		vector.StrokeLine(dst, x1, y1, x2, y2, 4, withAlpha(col, 48), true)
		vector.StrokeLine(dst, x1, y1, x2, y2, 1.4, withAlpha(col, 165), true)
	}

	// Marching neon chevrons every 2.5 tiles along the path
	stepCount := len(path) - 1
	phase := math.Mod(float64(animTick)*0.052, 2.5)
	for f := phase; f < float64(stepCount); f += 2.5 {
		idx := int(f)
		if idx >= stepCount {
			break
		}
		frac := float32(f - float64(idx))
		x1 := float32(GridX+path[idx].X*TileSize+TileSize/2) + sx
		y1 := float32(GridY+path[idx].Y*TileSize+TileSize/2) + sy
		x2 := float32(GridX+path[idx+1].X*TileSize+TileSize/2) + sx
		y2 := float32(GridY+path[idx+1].Y*TileSize+TileSize/2) + sy

		cx := lerpF(x1, x2, frac)
		cy := lerpF(y1, y2, frac)
		ang := math.Atan2(float64(y2-y1), float64(x2-x1))

		drawGlowOrb(dst, cx, cy, 8, col, 0.35)
		tipX := cx + float32(math.Cos(ang))*4.5
		tipY := cy + float32(math.Sin(ang))*4.5
		w1X := cx + float32(math.Cos(ang+2.4))*5.0
		w1Y := cy + float32(math.Sin(ang+2.4))*5.0
		w2X := cx + float32(math.Cos(ang-2.4))*5.0
		w2Y := cy + float32(math.Sin(ang-2.4))*5.0
		vector.StrokeLine(dst, w1X, w1Y, tipX, tipY, 1.8, rgba(235, 255, 255, 215), true)
		vector.StrokeLine(dst, w2X, w2Y, tipX, tipY, 1.8, rgba(235, 255, 255, 215), true)
	}
}

// drawTowerIcon renders a crisp miniature or ghost preview of any tower kind
// (used both for build toolbar icons and translucent grid hover ghosts!).
func drawTowerIcon(dst *ebiten.Image, kind sim.TowerKind, cx, cy, scale float32, col color.RGBA, alpha uint8, animTick int) {
	c := withAlpha(col, alpha)
	fill := withAlpha(rgba(col.R/5+10, col.G/5+12, col.B/5+18, 255), uint8(float32(alpha)*0.85))

	switch kind {
	case sim.TowerWall:
		half := 13 * scale
		vector.DrawFilledRect(dst, cx-half, cy-half, half*2, half*2, fill, false)
		vector.StrokeRect(dst, cx-half, cy-half, half*2, half*2, 1.8, c, false)
		drawRegularPoly(dst, cx, cy, 5*scale, 4, 0, c, 1.5)
	case sim.TowerPulse:
		r := 13 * scale
		vector.DrawFilledCircle(dst, cx, cy, r, fill, true)
		drawRegularPoly(dst, cx, cy, r, 8, math.Pi/8, c, 1.6)
		vector.StrokeLine(dst, cx, cy-3*scale, cx+13*scale, cy-3*scale, 2.2, c, true)
		vector.StrokeLine(dst, cx, cy+3*scale, cx+13*scale, cy+3*scale, 2.2, c, true)
		vector.DrawFilledCircle(dst, cx, cy, 4.5*scale, c, true)
	case sim.TowerFrost:
		rot := float64(animTick) * 0.03
		drawRegularPoly(dst, cx, cy, 13*scale, 6, rot*0.5, c, 1.7)
		drawRegularPoly(dst, cx, cy, 7.5*scale, 6, -rot, withAlpha(ColFrostAura, alpha), 1.4)
		vector.DrawFilledCircle(dst, cx, cy, 3*scale, withAlpha(rgba(230, 255, 255, 255), alpha), true)
	case sim.TowerMortar:
		r := 13.5 * scale
		vector.DrawFilledCircle(dst, cx, cy, r, fill, true)
		drawRegularPoly(dst, cx, cy, r, 8, math.Pi/8, c, 1.7)
		vector.StrokeLine(dst, cx-2*scale, cy, cx+12*scale, cy-5*scale, 4.2*scale, c, true)
		vector.DrawFilledCircle(dst, cx, cy, 5*scale, withAlpha(ColWarn, alpha), true)
	case sim.TowerSniper:
		drawRegularPoly(dst, cx, cy, 13*scale, 4, 0, c, 1.7)
		vector.StrokeLine(dst, cx-3*scale, cy-2.2*scale, cx+16*scale, cy-2.2*scale, 1.8, c, true)
		vector.StrokeLine(dst, cx-3*scale, cy+2.2*scale, cx+16*scale, cy+2.2*scale, 1.8, c, true)
		vector.DrawFilledCircle(dst, cx, cy, 3.5*scale, withAlpha(rgba(255, 255, 255, 255), alpha), true)
	}
}

func (g *Game) drawDetailedTower(dst *ebiten.Image, board *sim.Board, t *sim.Tower, sx, sy float32) {
	coord := sim.Coord{X: t.X, Y: t.Y}
	scale := g.fx.BuildScale(coord)
	px := float32(GridX+t.X*TileSize) + sx
	py := float32(GridY+t.Y*TileSize) + sy
	cx := px + TileSize/2
	cy := py + TileSize/2
	c := PlayerColor(t.ColorIdx)
	darkFill := rgba(c.R/7+10, c.G/7+12, c.B/7+20, 248)
	midFill := rgba(c.R/3+12, c.G/3+15, c.B/3+24, 255)

	// Recoil (0..1 decaying over 7 ticks after firing)
	recoil := float32(0)
	if g.replaying && g.replayRunner != nil {
		if t.FiredTick > 0 && g.replayRunner.Tick-t.FiredTick < 7 {
			recoil = 1.0 - float32(g.replayRunner.Tick-t.FiredTick)/7.0
		}
	}

	// Smooth turret tracking angle
	var aimAngle float64
	if t.HasAim {
		ax := fpToScreen(t.AimXFP, GridX) + sx
		ay := fpToScreen(t.AimYFP, GridY) + sy
		aimAngle = g.fx.SmoothTurretAngle(coord, math.Atan2(float64(ay-cy), float64(ax-cx)), true)
	} else {
		idleAng := math.Sin(float64(g.animTick)*0.022+float64(t.ID)*1.3) * 0.45
		aimAngle = g.fx.SmoothTurretAngle(coord, idleAng, false)
	}

	// Subtle ambient glow under tower (higher level = richer aura)
	glowInt := float32(0.18 + float32(t.Level-1)*0.07 + recoil*0.32)
	drawGlowOrb(dst, cx, cy, TileSize*0.58*scale, c, glowInt)

	// Recessed mechanical mounting socket (makes towers feel physically seated into the deck!)
	if t.Kind != sim.TowerWall {
		pad := 18.0 * scale
		vector.DrawFilledRect(dst, cx-pad, cy-pad, pad*2, pad*2, rgba(7, 10, 18, 210), false)
		vector.StrokeRect(dst, cx-pad, cy-pad, pad*2, pad*2, 1.0, rgba(38, 52, 82, 180), false)
		// Lv3 Overclocked outer energy ring on socket
		if t.Level >= 3 {
			drawSegmentedRing(dst, cx, cy, 19.2*scale, 8, float64(g.animTick)*0.02, withAlpha(ColGold, 165), 1.4)
		}
	}

	switch t.Kind {
	case sim.TowerWall:
		// Auto-connecting cyber energy conduits to adjacent walls
		neighbors := []sim.Coord{{X: 1, Y: 0}, {X: -1, Y: 0}, {X: 0, Y: 1}, {X: 0, Y: -1}}
		for _, d := range neighbors {
			nc := sim.Coord{X: t.X + d.X, Y: t.Y + d.Y}
			if nt, ok := board.Towers[nc]; ok && nt.Kind == sim.TowerWall {
				nx := cx + float32(d.X)*TileSize*0.5
				ny := cy + float32(d.Y)*TileSize*0.5
				vector.StrokeLine(dst, cx, cy, nx, ny, 12, rgba(16, 22, 38, 240), false)
				vector.StrokeLine(dst, cx, cy, nx, ny, 3.0, withAlpha(c, 185), true)
			}
		}
		half := (TileSize/2 - 5) * scale
		// Ground drop shadow
		vector.DrawFilledRect(dst, cx-half+2, cy-half+3, half*2, half*2, rgba(2, 4, 10, 160), false)
		// Armored cyber plate + top-left metallic highlight
		vector.DrawFilledRect(dst, cx-half, cy-half, half*2, half*2, darkFill, false)
		vector.DrawFilledRect(dst, cx-half+4, cy-half+4, half*2-8, half*2-8, midFill, false)
		vector.StrokeRect(dst, cx-half, cy-half, half*2, half*2, 1.8, c, false)
		vector.StrokeLine(dst, cx-half+1, cy-half+1, cx+half-1, cy-half+1, 1.4, withAlpha(rgba(255, 255, 255, 255), 110), false)
		bOff := half - 3.5
		for _, bx := range []float32{-bOff, bOff} {
			for _, by := range []float32{-bOff, bOff} {
				vector.DrawFilledCircle(dst, cx+bx, cy+by, 1.6, rgba(220, 245, 255, 210), true)
			}
		}
		drawRegularPoly(dst, cx, cy, 5.2*scale, 4, 0, c, 1.6)

	case sim.TowerPulse:
		rBase := 14.5 * scale
		vector.DrawFilledCircle(dst, cx+1.5, cy+2.5, rBase, rgba(2, 4, 10, 165), true)
		vector.DrawFilledCircle(dst, cx, cy, rBase, darkFill, true)
		drawRegularPoly(dst, cx, cy, rBase, 8, math.Pi/8, withAlpha(c, 215), 1.7)
		if t.Level >= 2 {
			drawRegularPoly(dst, cx, cy, rBase+2.2, 4, aimAngle+math.Pi/4, withAlpha(c, 160), 1.3)
		}
		cosA := float32(math.Cos(aimAngle))
		sinA := float32(math.Sin(aimAngle))
		perpX, perpY := -sinA, cosA
		kick := recoil * 4.2
		barrelLen := (15.5 - kick) * scale
		spread := float32(3.5)
		if t.Level >= 3 {
			vector.StrokeLine(dst, cx-cosA*kick, cy-sinA*kick, cx+cosA*(barrelLen+2.5), cy+sinA*(barrelLen+2.5), 2.8, rgba(255, 255, 255, 240), true)
		}
		for _, side := range []float32{-spread, spread} {
			bx1 := cx + perpX*side - cosA*kick
			by1 := cy + perpY*side - sinA*kick
			bx2 := bx1 + cosA*barrelLen
			by2 := by1 + sinA*barrelLen
			vector.StrokeLine(dst, bx1, by1, bx2, by2, 3.0, c, true)
			vector.StrokeLine(dst, bx1, by1, bx2, by2, 1.1, rgba(240, 255, 255, 235), true)
		}
		vector.DrawFilledCircle(dst, cx, cy, 7.2*scale, midFill, true)
		vector.StrokeCircle(dst, cx, cy, 7.2*scale, 1.7, c, true)
		vector.DrawFilledCircle(dst, cx, cy, 3.0*scale, rgba(255, 255, 255, 245), true)
		if recoil > 0.55 {
			drawGlowOrb(dst, cx+cosA*16, cy+sinA*16, 11*recoil, c, 0.78)
		}

	case sim.TowerFrost:
		rot := float64(g.animTick) * 0.032
		rBase := 14.5 * scale
		vector.DrawFilledCircle(dst, cx, cy, rBase, darkFill, true)
		drawRegularPoly(dst, cx, cy, rBase, 6, rot*0.5, c, 1.9)
		drawRegularPoly(dst, cx, cy, (9.8+recoil*2.8)*scale, 6, -rot, ColFrostAura, 1.7)
		shards := 2 + t.Level
		for i := 0; i < shards; i++ {
			a := rot*1.6 + float64(i)*2*math.Pi/float64(shards)
			ox := cx + float32(math.Cos(a))*14.2*scale
			oy := cy + float32(math.Sin(a))*14.2*scale
			drawRegularPoly(dst, ox, oy, 2.6, 4, a, rgba(215, 252, 255, 235), 1.3)
		}
		drawGlowOrb(dst, cx, cy, (9+recoil*13)*scale, ColFrostAura, 0.42+recoil*0.35)
		vector.DrawFilledCircle(dst, cx, cy, 3.8*scale, rgba(235, 255, 255, 250), true)

	case sim.TowerMortar:
		rBase := 15.5 * scale
		vector.DrawFilledCircle(dst, cx+1.5, cy+2.5, rBase, rgba(2, 4, 10, 175), true)
		vector.DrawFilledCircle(dst, cx, cy, rBase, darkFill, true)
		drawRegularPoly(dst, cx, cy, rBase, 8, math.Pi/8, c, 2.0)

		spec := sim.TowerSpecs[sim.TowerMortar]
		charge := float32(1.0)
		if spec.Cooldown > 0 && t.Cooldown > 0 {
			charge = 1.0 - float32(t.Cooldown)/float32(spec.Cooldown)
		}
		cosA := float32(math.Cos(aimAngle))
		sinA := float32(math.Sin(aimAngle))
		kick := recoil * 5.0

		bx1 := cx - cosA*(3+kick)
		by1 := cy - sinA*(3+kick)
		bx2 := cx + cosA*(14-kick)*scale
		by2 := cy + sinA*(14-kick)*scale
		vector.StrokeLine(dst, bx1, by1, bx2, by2, 8.2*scale, rgba(24, 28, 42, 255), true)
		vector.StrokeLine(dst, bx1, by1, bx2, by2, 4.8*scale, c, true)
		vector.StrokeLine(dst, bx1, by1, bx2, by2, 2.0*scale, ColWarn, true)

		vector.DrawFilledCircle(dst, cx, cy, 7.2*scale, midFill, true)
		vector.StrokeCircle(dst, cx, cy, 7.2*scale, 1.7, ColWarn, true)
		drawGlowOrb(dst, cx, cy, (6+charge*6)*scale, ColWarn, 0.28+charge*0.4)
		vector.DrawFilledCircle(dst, cx, cy, (2.2+charge*2.1)*scale, rgba(255, 242, 200, 250), true)

	case sim.TowerSniper:
		rBase := 14.5 * scale
		vector.DrawFilledCircle(dst, cx+1.5, cy+2.5, rBase*0.85, rgba(2, 4, 10, 165), true)
		drawRegularPoly(dst, cx, cy, rBase, 4, 0, c, 1.9)
		drawRegularPoly(dst, cx, cy, rBase*0.64, 4, math.Pi/4, withAlpha(c, 155), 1.3)

		cosA := float32(math.Cos(aimAngle))
		sinA := float32(math.Sin(aimAngle))
		perpX, perpY := -sinA, cosA
		kick := recoil * 5.5

		// Subtle laser targeting sightline while tracking an enemy
		if g.replaying && t.HasAim {
			ax := fpToScreen(t.AimXFP, GridX) + sx
			ay := fpToScreen(t.AimYFP, GridY) + sy
			vector.StrokeLine(dst, cx+cosA*16, cy+sinA*16, ax, ay, 1.0, withAlpha(c, 52), true)
			vector.StrokeCircle(dst, ax, ay, 7, 1.0, withAlpha(c, 75), true)
		}

		railLen := (20.0 - kick) * scale
		for _, side := range []float32{-2.7, 2.7} {
			rx1 := cx + perpX*side - cosA*(4+kick)
			ry1 := cy + perpY*side - sinA*(4+kick)
			rx2 := cx + perpX*side + cosA*railLen
			ry2 := cy + perpY*side + sinA*railLen
			vector.StrokeLine(dst, rx1, ry1, rx2, ry2, 2.1, c, true)
		}
		vector.StrokeLine(dst, cx-cosA*kick, cy-sinA*kick, cx+cosA*(railLen-2), cy+sinA*(railLen-2), 1.4, rgba(255, 255, 255, 235), true)
		vector.DrawFilledCircle(dst, cx, cy, 4.2*scale, rgba(255, 255, 255, 240), true)
		if recoil > 0.4 {
			drawGlowOrb(dst, cx+cosA*18, cy+sinA*18, 15*recoil, rgba(255, 255, 255, 255), 0.85)
		}
	}

	// Upgrade level pips (2 or 3 crisp gold stars/dots)
	if t.Level > 1 {
		for i := 0; i < t.Level; i++ {
			dx := cx - float32(t.Level-1)*5.5 + float32(i)*11
			vector.DrawFilledCircle(dst, dx, py+TileSize-4.5, 3.0, rgba(8, 12, 22, 240), true)
			vector.DrawFilledCircle(dst, dx, py+TileSize-4.5, 2.1, ColGold, true)
		}
	}

	// Brief damage flash when struck mid-wave + persistent HP bar when damaged!
	if g.replaying && g.replayRunner != nil && t.LastHitTick > 0 && g.replayRunner.Tick-t.LastHitTick <= 2 {
		drawGlowOrb(dst, cx, cy, 18, ColBlocked, 0.5)
	}
	if t.MaxHP > 0 && t.HP < t.MaxHP {
		hpFrac := float32(t.HP) / float32(t.MaxHP)
		if hpFrac < 0 {
			hpFrac = 0
		}
		hpCol := ColGood
		if hpFrac < 0.6 {
			hpCol = ColWarn
		}
		if hpFrac < 0.3 {
			hpCol = ColBlocked
		}
		// Subtle structural crack lines on heavily damaged units
		if hpFrac < 0.65 {
			vector.StrokeLine(dst, cx-7, cy-6, cx+1, cy+2, 1.3, rgba(255, 120, 70, 195), true)
			vector.StrokeLine(dst, cx+1, cy+2, cx+6, cy-3, 1.2, rgba(255, 190, 120, 180), true)
		}
		bw := float32(TileSize - 10)
		bx := px + 5
		by := py + 2.5
		vector.DrawFilledRect(dst, bx-1, by-1, bw+2, 5.2, rgba(6, 9, 16, 225), false)
		vector.DrawFilledRect(dst, bx, by, bw*hpFrac, 3.2, hpCol, false)
	}

	// EMP Jammed electrical overlay when disrupted by a Disruptor/Boss!
	if t.StunTicks > 0 {
		empCol := rgba(206, 118, 255, 230)
		drawGlowOrb(dst, cx, cy, 18, empCol, 0.35)
		jitter := float32((g.animTick*7+t.ID*13)%9) - 4
		vector.StrokeLine(dst, cx-12, cy-8, cx+jitter*0.7, cy, 1.8, empCol, true)
		vector.StrokeLine(dst, cx+jitter*0.7, cy, cx+12, cy+8, 1.8, rgba(245, 220, 255, 235), true)
		vector.StrokeLine(dst, cx+10, cy-10, cx-jitter*0.6, cy+2, 1.5, empCol, true)
		vector.DrawFilledRect(dst, cx-12, py+2, 24, 12, rgba(26, 10, 44, 215), false)
		ebitenutil.DebugPrintAt(dst, "EMP", int(cx)-9, int(py)+2)
	}
}

func (g *Game) drawDetailedEnemy(dst *ebiten.Image, wr *sim.WaveRunner, e *sim.Enemy, alpha float32, sx, sy float32) {
	ix := lerpF(fpToScreen(e.PrevXFP, GridX), fpToScreen(e.XFP, GridX), alpha) + sx
	iy := lerpF(fpToScreen(e.PrevYFP, GridY), fpToScreen(e.YFP, GridY), alpha) + sy

	ang := 0.0
	dx := float64(e.XFP - e.PrevXFP)
	dy := float64(e.YFP - e.PrevYFP)
	if dx*dx+dy*dy > 1 {
		ang = math.Atan2(dy, dx)
	}

	col := enemyPrimaryColor(e.Kind)
	hitFlash := e.LastHitTick > 0 && wr.Tick-e.LastHitTick <= 2
	if hitFlash {
		col = rgba(255, 255, 255, 255)
	}

	// Grounded 2.5D shadow beneath enemy
	shadR := float32(8.5)
	glowRad := float32(13)
	if e.Kind == sim.EnemyBoss {
		shadR = 17
		glowRad = 28
	} else if e.Kind == sim.EnemyBrute {
		shadR = 12
		glowRad = 18
	} else if e.Kind == sim.EnemySwarm {
		shadR = 6
		glowRad = 10
	}
	vector.DrawFilledCircle(dst, ix+2, iy+4, shadR, rgba(0, 0, 0, 115), true)
	drawGlowOrb(dst, ix, iy, glowRad, col, 0.28)

	switch e.Kind {
	case sim.EnemySwarm:
		flap := math.Sin(float64(g.animTick)*0.55+float64(e.ID)) * 0.45
		drawRegularPoly(dst, ix, iy, 7.0, 4, ang, col, 1.9)
		w1 := ang + math.Pi*0.72 + flap
		w2 := ang - math.Pi*0.72 - flap
		vector.StrokeLine(dst, ix, iy, ix+float32(math.Cos(w1))*9.5, iy+float32(math.Sin(w1))*9.5, 1.4, withAlpha(col, 195), true)
		vector.StrokeLine(dst, ix, iy, ix+float32(math.Cos(w2))*9.5, iy+float32(math.Sin(w2))*9.5, 1.4, withAlpha(col, 195), true)
		vector.DrawFilledCircle(dst, ix, iy, 2.3, rgba(255, 255, 240, 240), true)

	case sim.EnemyRunner:
		tipX := ix + float32(math.Cos(ang))*10.5
		tipY := iy + float32(math.Sin(ang))*10.5
		lX := ix + float32(math.Cos(ang+2.35))*9.5
		lY := iy + float32(math.Sin(ang+2.35))*9.5
		rX := ix + float32(math.Cos(ang-2.35))*9.5
		rY := iy + float32(math.Sin(ang-2.35))*9.5
		tailX := ix - float32(math.Cos(ang))*4.5
		tailY := iy - float32(math.Sin(ang))*4.5
		vector.StrokeLine(dst, lX, lY, tipX, tipY, 2.2, col, true)
		vector.StrokeLine(dst, rX, rY, tipX, tipY, 2.2, col, true)
		vector.StrokeLine(dst, lX, lY, tailX, tailY, 1.5, withAlpha(col, 185), true)
		vector.StrokeLine(dst, rX, rY, tailX, tailY, 1.5, withAlpha(col, 185), true)
		drawGlowOrb(dst, tailX, tailY, 6.5, rgba(255, 160, 80, 255), 0.45)
		vector.DrawFilledCircle(dst, ix, iy, 2.8, rgba(255, 235, 240, 240), true)

	case sim.EnemyBrute:
		vector.DrawFilledCircle(dst, ix, iy, 12.0, rgba(36, 16, 10, 235), true)
		drawRegularPoly(dst, ix, iy, 13.0, 6, ang, col, 2.6)
		drawRegularPoly(dst, ix, iy, 7.2, 6, -ang+math.Pi/6, rgba(255, 212, 124, 230), 1.6)
		for s := -2; s <= 1; s++ {
			a1 := ang + float64(s)*0.28
			a2 := a1 + 0.24
			r := float32(16.0)
			vector.StrokeLine(dst,
				ix+float32(math.Cos(a1))*r, iy+float32(math.Sin(a1))*r,
				ix+float32(math.Cos(a2))*r, iy+float32(math.Sin(a2))*r,
				2.0, rgba(255, 222, 155, 215), true)
		}

	case sim.EnemyDisruptor:
		// Electric-violet EMP Disruptor: rotating tri-core + crackling outer emitter ring
		rot := float64(g.animTick) * 0.08
		vector.DrawFilledCircle(dst, ix, iy, 10.5, rgba(28, 12, 46, 235), true)
		drawRegularPoly(dst, ix, iy, 11.5, 3, rot, col, 2.2)
		drawRegularPoly(dst, ix, iy, 11.5, 3, rot+math.Pi, rgba(235, 190, 255, 215), 1.6)
		vector.DrawFilledCircle(dst, ix, iy, 3.5, rgba(255, 240, 255, 245), true)
		for i := 0; i < 3; i++ {
			ea := -rot*1.5 + float64(i)*2*math.Pi/3
			ex := ix + float32(math.Cos(ea))*14.5
			ey := iy + float32(math.Sin(ea))*14.5
			vector.DrawFilledCircle(dst, ex, ey, 2.2, col, true)
		}

	case sim.EnemyBoss:
		rot := float64(g.animTick) * 0.045
		vector.DrawFilledCircle(dst, ix, iy, 16.5, rgba(44, 10, 32, 240), true)
		drawRegularPoly(dst, ix, iy, 18.5, 8, rot, col, 3.0)
		drawRegularPoly(dst, ix, iy, 13.5, 4, -rot*1.4, ColGold, 2.0)
		drawRegularPoly(dst, ix, iy, 13.5, 4, -rot*1.4+math.Pi/4, ColGold, 2.0)
		vector.DrawFilledCircle(dst, ix, iy, 5.2, rgba(255, 255, 255, 250), true)
		for i := 0; i < 3; i++ {
			da := rot*2.2 + float64(i)*2*math.Pi/3
			ox := ix + float32(math.Cos(da))*23.5
			oy := iy + float32(math.Sin(da))*23.5
			drawGlowOrb(dst, ox, oy, 5.5, ColGold, 0.45)
			drawRegularPoly(dst, ox, oy, 3.2, 4, da, ColGold, 1.5)
		}
	}

	if e.SlowTicks > 0 {
		rad := float32(11.5)
		if e.Kind == sim.EnemyBoss {
			rad = 21.5
		}
		drawRegularPoly(dst, ix, iy, rad, 6, float64(g.animTick)*0.08, withAlpha(ColFrostAura, 200), 1.4)
	}

	// Crisp HP bar with subtle backing
	bw := float32(22)
	by := iy - 18
	if e.Kind == sim.EnemyBoss {
		bw = 42
		by = iy - 27
	} else if e.Kind == sim.EnemyBrute {
		bw = 28
		by = iy - 21
	}
	ratio := float32(e.HP) / float32(e.MaxHP)
	if ratio < 0 {
		ratio = 0
	}
	hpCol := ColGood
	if ratio < 0.5 {
		hpCol = ColWarn
	}
	if ratio < 0.25 {
		hpCol = ColBlocked
	}
	vector.DrawFilledRect(dst, ix-bw/2-1, by-1, bw+2, 5.0, rgba(6, 9, 16, 220), false)
	vector.DrawFilledRect(dst, ix-bw/2, by, bw*ratio, 3.0, hpCol, false)
	// Kinetic shield bar directly above HP bar when active (Brutes & Bosses)
	if e.ShieldHP > 0 {
		sMax := e.MaxHP / 4
		if sMax < 1 {
			sMax = 1
		}
		sRatio := float32(e.ShieldHP) / float32(sMax)
		if sRatio > 1 {
			sRatio = 1
		}
		vector.DrawFilledRect(dst, ix-bw/2, by-4.5, bw*sRatio, 2.5, rgba(110, 228, 255, 235), false)
	}
}

// drawFlankPath renders the subtle secondary amber-violet route taken by smart Flankers
// whenever they find a way around a heavily fortified killbox.
func drawFlankPath(dst *ebiten.Image, mainPath, flankPath []sim.Coord, animTick int, sx, sy float32) {
	if len(flankPath) < 2 {
		return
	}
	mainSet := make(map[sim.Coord]bool, len(mainPath))
	for _, c := range mainPath {
		mainSet[c] = true
	}
	diffTiles := 0
	for _, c := range flankPath {
		if !mainSet[c] {
			diffTiles++
		}
	}
	if diffTiles < 3 {
		return
	}

	col := rgba(255, 152, 72, 255)
	for i := 0; i < len(flankPath)-1; i++ {
		if i%2 == 1 {
			continue
		}
		x1 := float32(GridX+flankPath[i].X*TileSize+TileSize/2) + sx
		y1 := float32(GridY+flankPath[i].Y*TileSize+TileSize/2) + sy
		x2 := float32(GridX+flankPath[i+1].X*TileSize+TileSize/2) + sx
		y2 := float32(GridY+flankPath[i+1].Y*TileSize+TileSize/2) + sy
		vector.StrokeLine(dst, x1, y1, x2, y2, 4.5, withAlpha(col, 24), true)
		vector.StrokeLine(dst, x1, y1, x2, y2, 1.6, withAlpha(col, 145), true)
	}
	stepCount := len(flankPath) - 1
	f := math.Mod(float64(animTick)*0.075, float64(stepCount))
	idx := int(f)
	frac := float32(f - float64(idx))
	x1 := float32(GridX+flankPath[idx].X*TileSize+TileSize/2) + sx
	y1 := float32(GridY+flankPath[idx].Y*TileSize+TileSize/2) + sy
	x2 := float32(GridX+flankPath[idx+1].X*TileSize+TileSize/2) + sx
	y2 := float32(GridY+flankPath[idx+1].Y*TileSize+TileSize/2) + sy
	cx := lerpF(x1, x2, frac)
	cy := lerpF(y1, y2, frac)
	drawGlowOrb(dst, cx, cy, 8, col, 0.45)
	vector.DrawFilledCircle(dst, cx, cy, 2.8, rgba(255, 225, 160, 235), true)
}

func (g *Game) drawDetailedProjectile(dst *ebiten.Image, p *sim.Projectile, alpha float32, sx, sy float32) {
	px := lerpF(fpToScreen(p.PrevXFP, GridX), fpToScreen(p.XFP, GridX), alpha) + sx
	py := lerpF(fpToScreen(p.PrevYFP, GridY), fpToScreen(p.YFP, GridY), alpha) + sy
	c := PlayerColor(p.ColorIdx)

	if p.Kind == sim.TowerMortar {
		fx := fpToScreen(p.FromXFP, GridX) + sx
		fy := fpToScreen(p.FromYFP, GridY) + sy
		tx := fpToScreen(p.TargetX, GridX) + sx
		ty := fpToScreen(p.TargetY, GridY) + sy
		total := math.Hypot(float64(tx-fx), float64(ty-fy))
		cur := math.Hypot(float64(px-fx), float64(py-fy))
		prog := float32(0)
		if total > 1 {
			prog = float32(cur / total)
			if prog > 1 {
				prog = 1
			}
		}
		arcHeight := float32(4.0*prog*(1.0-prog)) * 34.0

		vector.DrawFilledCircle(dst, px, py+2, 4.2, rgba(0, 0, 0, 120), true)
		vector.StrokeCircle(dst, tx, ty, 5+(1-prog)*9, 1.0, withAlpha(ColWarn, 95), true)

		syShell := py - arcHeight
		drawGlowOrb(dst, px, syShell, 14, ColWarn, 0.65)
		vector.DrawFilledCircle(dst, px, syShell, 4.8, ColWarn, true)
		vector.StrokeCircle(dst, px, syShell, 6.4, 1.4, c, true)
		vector.DrawFilledCircle(dst, px, syShell, 2.2, rgba(255, 245, 210, 255), true)
		g.fx.SpawnProjectileTrail(p, px, syShell)
		return
	}

	prevX := fpToScreen(p.PrevXFP, GridX) + sx
	prevY := fpToScreen(p.PrevYFP, GridY) + sy
	drawGlowOrb(dst, px, py, 9, c, 0.55)
	vector.StrokeLine(dst, prevX, prevY, px, py, 3.2, withAlpha(c, 215), true)
	vector.StrokeLine(dst, prevX, prevY, px, py, 1.4, rgba(255, 255, 255, 245), true)
	vector.DrawFilledCircle(dst, px, py, 2.5, rgba(255, 255, 255, 255), true)
	g.fx.SpawnProjectileTrail(p, px, py)
}
