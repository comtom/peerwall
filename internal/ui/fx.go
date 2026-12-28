package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"freenet-td/internal/sim"
)

// Pre-baked procedural textures for silky-smooth 60fps additive neon bloom, GPU-batched AA primitives, and cached map.
var (
	glowOrbImg      *ebiten.Image
	glowRingImg     *ebiten.Image
	aaDiscImg       *ebiten.Image
	aaLineImg       *ebiten.Image
	aaLineSubImg    *ebiten.Image
	aaSolidImg      *ebiten.Image
	aaSolidSubImg   *ebiten.Image
	wallBaseImgs    [5]*ebiten.Image
	arenaFloorImg   *ebiten.Image
	arenaStaticImg  *ebiten.Image
	arenaStaticSeed uint64
	arenaStaticInit bool
	fxInitOnce      bool
	sharedDrawOp    ebiten.DrawImageOptions

	unitCircle20 [21][2]float32
	unitCircle28 [29][2]float32
	unitCircle48 [49][2]float32
)

func init() {
	fillCircleLUT := func(dst [][2]float32) {
		n := len(dst) - 1
		step := 2 * math.Pi / float64(n)
		for i := 0; i <= n; i++ {
			s, c := math.Sincos(float64(i) * step)
			dst[i][0] = float32(c)
			dst[i][1] = float32(s)
		}
	}
	fillCircleLUT(unitCircle20[:])
	fillCircleLUT(unitCircle28[:])
	fillCircleLUT(unitCircle48[:])
}

func ensureFXTextures() {
	if fxInitOnce {
		return
	}
	fxInitOnce = true

	// 1. 64x64 radial bloom orb (smooth exponential falloff, pure white so ColorScale tints it to any neon color!)
	const sz = 64
	glowOrbImg = ebiten.NewImage(sz, sz)
	pix := make([]byte, sz*sz*4)
	half := float64(sz-1) / 2.0
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			dx := (float64(x) - half) / half
			dy := (float64(y) - half) / half
			d := math.Sqrt(dx*dx + dy*dy)
			if d > 1.0 {
				continue
			}
			// Soft core + wide exponential halo
			a := math.Pow(1.0-d, 2.4)
			if d < 0.25 {
				a = math.Min(1.0, a+0.35*(1.0-d/0.25))
			}
			av := uint8(a * 255)
			idx := (y*sz + x) * 4
			// Premultiplied white
			pix[idx+0] = av
			pix[idx+1] = av
			pix[idx+2] = av
			pix[idx+3] = av
		}
	}
	glowOrbImg.WritePixels(pix)

	// 2. 96x96 soft glowing ring texture for shockwaves & frost pulses
	const rsz = 96
	glowRingImg = ebiten.NewImage(rsz, rsz)
	rpix := make([]byte, rsz*rsz*4)
	rhalf := float64(rsz-1) / 2.0
	for y := 0; y < rsz; y++ {
		for x := 0; x < rsz; x++ {
			dx := (float64(x) - rhalf) / rhalf
			dy := (float64(y) - rhalf) / rhalf
			d := math.Sqrt(dx*dx + dy*dy)
			if d > 1.0 {
				continue
			}
			// Crisp glowing ring around d=0.82 with inner fade
			distFromRing := math.Abs(d - 0.82)
			ring := math.Exp(-distFromRing * distFromRing * 95.0)
			inner := 0.0
			if d < 0.82 {
				inner = 0.14 * math.Pow(d/0.82, 2.0)
			}
			a := math.Min(1.0, ring+inner)
			av := uint8(a * 255)
			idx := (y*rsz + x) * 4
			rpix[idx+0] = av
			rpix[idx+1] = av
			rpix[idx+2] = av
			rpix[idx+3] = av
		}
	}
	glowRingImg.WritePixels(rpix)

	// 2b. 64x64 SDF-antialiased solid white disc for zero-FBO GPU-batched circles
	const dsz = 64
	aaDiscImg = ebiten.NewImage(dsz, dsz)
	dpix := make([]byte, dsz*dsz*4)
	dhalf := float64(dsz-1) / 2.0
	for y := 0; y < dsz; y++ {
		for x := 0; x < dsz; x++ {
			dx := float64(x) - dhalf
			dy := float64(y) - dhalf
			d := math.Sqrt(dx*dx + dy*dy)
			// Smooth 1.5px SDF edge around radius 30.0
			a := 30.75 - d
			if a <= 0 {
				continue
			}
			if a > 1.5 {
				a = 1.5
			}
			av := uint8((a / 1.5) * 255)
			idx := (y*dsz + x) * 4
			dpix[idx+0] = av
			dpix[idx+1] = av
			dpix[idx+2] = av
			dpix[idx+3] = av
		}
	}
	aaDiscImg.WritePixels(dpix)

	// 2c. 4x6 vertically feathered white line strip (subimage x=1..3 avoids endpoint bleed)
	// Effective visual height = 4.0 texels, centered at y=3.0, with smooth 1-texel AA borders.
	aaLineImg = ebiten.NewImage(4, 6)
	lpix := make([]byte, 4*6*4)
	for y := 1; y <= 4; y++ {
		for x := 0; x < 4; x++ {
			idx := (y*4 + x) * 4
			lpix[idx+0] = 255
			lpix[idx+1] = 255
			lpix[idx+2] = 255
			lpix[idx+3] = 255
		}
	}
	aaLineImg.WritePixels(lpix)
	aaLineSubImg = aaLineImg.SubImage(image.Rect(1, 0, 3, 6)).(*ebiten.Image)

	// 2d. 3x3 solid white pixel (center 1x1 subimage) drawn with FilterLinear so rectangles
	// stay razor-sharp AND never break GPU batching with AA circles/lines!
	aaSolidImg = ebiten.NewImage(3, 3)
	spix := make([]byte, 3*3*4)
	for i := range spix {
		spix[i] = 255
	}
	aaSolidImg.WritePixels(spix)
	aaSolidSubImg = aaSolidImg.SubImage(image.Rect(1, 1, 2, 2)).(*ebiten.Image)

	// 2e. Pre-baked 44x44 static Wall sprites per player color (turns 14 draw calls/wall into 1!)
	for ci := 0; ci < len(wallBaseImgs); ci++ {
		img := ebiten.NewImage(TileSize, TileSize)
		c := PlayerColor(ci)
		darkFill := rgba(c.R/7+10, c.G/7+12, c.B/7+20, 248)
		midFill := rgba(c.R/3+12, c.G/3+15, c.B/3+24, 255)
		cx, cy := float32(TileSize/2), float32(TileSize/2)
		half := float32(TileSize/2 - 5)
		fillRectFast(img, cx-half+2, cy-half+3, half*2, half*2, rgba(2, 4, 10, 160))
		fillRectFast(img, cx-half, cy-half, half*2, half*2, darkFill)
		fillRectFast(img, cx-half+4, cy-half+4, half*2-8, half*2-8, midFill)
		strokeRectFast(img, cx-half, cy-half, half*2, half*2, 1.8, c)
		fillRectFast(img, cx-half+1, cy-half+0.3, half*2-2, 1.4, withAlpha(rgba(255, 255, 255, 255), 110))
		bOff := half - 3.5
		rivetCol := rgba(220, 245, 255, 210)
		drawAACircle(img, cx-bOff, cy-bOff, 1.6, rivetCol)
		drawAACircle(img, cx-bOff, cy+bOff, 1.6, rivetCol)
		drawAACircle(img, cx+bOff, cy-bOff, 1.6, rivetCol)
		drawAACircle(img, cx+bOff, cy+bOff, 1.6, rivetCol)
		drawRegularPoly(img, cx, cy, 5.2, 4, 0, c, 1.6)
		wallBaseImgs[ci] = img
	}

	// 3. Cached high-detail arena floor with subtle radial lighting, sector lines & corner crosshairs
	aw := sim.GridW * TileSize
	ah := sim.GridH * TileSize
	arenaFloorImg = ebiten.NewImage(aw, ah)
	fpix := make([]byte, aw*ah*4)
	cxF := float64(aw) * 0.5
	cyF := float64(ah) * 0.5
	maxD := math.Hypot(cxF, cyF)
	for y := 0; y < ah; y++ {
		ty := y / TileSize
		for x := 0; x < aw; x++ {
			tx := x / TileSize
			d := math.Hypot(float64(x)-cxF, float64(y)-cyF) / maxD
			// Deep refined midnight-slate radial gradient (brighter center, atmospheric edge vignette)
			vig := 1.0 - 0.42*d*d
			checker := 0.0
			if (tx+ty)%2 == 0 {
				checker = 2.8
			}
			r := uint8(math.Min(255, (11.0+checker)*vig))
			g := uint8(math.Min(255, (16.5+checker*1.1)*vig))
			b := uint8(math.Min(255, (30.0+checker*1.5)*vig))
			idx := (y*aw + x) * 4
			fpix[idx+0] = r
			fpix[idx+1] = g
			fpix[idx+2] = b
			fpix[idx+3] = 255
		}
	}
	arenaFloorImg.WritePixels(fpix)

	// Crisp hairline grid + major sector lines every 4 tiles + subtle intersection crosshairs
	for x := 0; x <= sim.GridW; x++ {
		px := float32(x * TileSize)
		col := rgba(24, 36, 62, 165)
		if x%4 == 0 {
			col = rgba(36, 54, 90, 200)
		}
		vector.StrokeLine(arenaFloorImg, px, 0, px, float32(ah), 1, col, false)
	}
	for y := 0; y <= sim.GridH; y++ {
		py := float32(y * TileSize)
		col := rgba(24, 36, 62, 165)
		if y%4 == 0 {
			col = rgba(36, 54, 90, 200)
		}
		vector.StrokeLine(arenaFloorImg, 0, py, float32(aw), py, 1, col, false)
	}
	for y := 1; y < sim.GridH; y++ {
		for x := 1; x < sim.GridW; x++ {
			px := float32(x * TileSize)
			py := float32(y * TileSize)
			crossCol := rgba(58, 84, 134, 140)
			vector.StrokeLine(arenaFloorImg, px-2.5, py, px+2.5, py, 1, crossCol, false)
			vector.StrokeLine(arenaFloorImg, px, py-2.5, px, py+2.5, 1, crossCol, false)
		}
	}
	// Subtle tactical lane guide markers along the spawn->core corridor
	for x := 2; x < sim.GridW-2; x += 4 {
		px := float32(x*TileSize + TileSize/2)
		py := float32(6*TileSize + TileSize)
		vector.StrokeCircle(arenaFloorImg, px, py, 5, 1, rgba(44, 72, 118, 90), true)
	}
}

func drawArenaFloor(dst *ebiten.Image, sx, sy float32) {
	ensureFXTextures()
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterNearest
	sharedDrawOp.GeoM.Translate(float64(GridX+sx), float64(GridY+sy))
	dst.DrawImage(arenaFloorImg, &sharedDrawOp)
}

// drawArenaMap draws the cached floor + static rock pillars baked once per room seed.
func drawArenaMap(dst *ebiten.Image, board *sim.Board, sx, sy float32) {
	ensureFXTextures()
	if !arenaStaticInit || arenaStaticSeed != board.Seed || arenaStaticImg == nil {
		aw := sim.GridW * TileSize
		ah := sim.GridH * TileSize
		if arenaStaticImg == nil {
			arenaStaticImg = ebiten.NewImage(aw, ah)
		} else {
			arenaStaticImg.Clear()
		}
		sharedDrawOp.GeoM.Reset()
		sharedDrawOp.ColorScale.Reset()
		sharedDrawOp.Blend = ebiten.BlendSourceOver
		sharedDrawOp.Filter = ebiten.FilterNearest
		arenaStaticImg.DrawImage(arenaFloorImg, &sharedDrawOp)
		for y := 0; y < sim.GridH; y++ {
			for x := 0; x < sim.GridW; x++ {
				if board.Cells[y][x] == sim.CellRock {
					drawRockTile(arenaStaticImg, float32(x*TileSize), float32(y*TileSize))
				}
			}
		}
		arenaStaticSeed = board.Seed
		arenaStaticInit = true
	}
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterNearest
	sharedDrawOp.GeoM.Translate(float64(GridX+sx), float64(GridY+sy))
	dst.DrawImage(arenaStaticImg, &sharedDrawOp)
}

// drawAACircle renders a smooth GPU-antialiased filled circle via batched DrawImage (zero stencil FBO switches).
func drawAACircle(dst *ebiten.Image, cx, cy, radius float32, c color.RGBA) {
	if c.A == 0 || radius <= 0.1 {
		return
	}
	ensureFXTextures()
	scale := float64(radius) / 30.0
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterLinear
	sharedDrawOp.GeoM.Translate(-31.5, -31.5)
	sharedDrawOp.GeoM.Scale(scale, scale)
	sharedDrawOp.GeoM.Translate(float64(cx), float64(cy))
	sharedDrawOp.ColorScale.ScaleWithColor(c)
	dst.DrawImage(aaDiscImg, &sharedDrawOp)
}

// drawAALine renders a smooth GPU-antialiased line segment via batched DrawImage (zero stencil FBO switches).
func drawAALine(dst *ebiten.Image, x0, y0, x1, y1, width float32, c color.RGBA) {
	if c.A == 0 || width <= 0.05 {
		return
	}
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	length := math.Hypot(dx, dy)
	if length < 0.05 {
		return
	}
	ensureFXTextures()
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterLinear
	sharedDrawOp.GeoM.Translate(-1.0, -3.0)
	sharedDrawOp.GeoM.Scale(length/2.0, float64(width)/4.0)
	sharedDrawOp.GeoM.Rotate(math.Atan2(dy, dx))
	sharedDrawOp.GeoM.Translate(float64(x0+x1)*0.5, float64(y0+y1)*0.5)
	sharedDrawOp.ColorScale.ScaleWithColor(c)
	dst.DrawImage(aaLineSubImg, &sharedDrawOp)
}

// fillRectFast draws a solid rectangle with FilterLinear & zero heap allocations
// so it batches seamlessly alongside AA circles, lines, and sprites.
func fillRectFast(dst *ebiten.Image, x, y, w, h float32, c color.RGBA) {
	if c.A == 0 || w <= 0 || h <= 0 {
		return
	}
	ensureFXTextures()
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterLinear
	sharedDrawOp.GeoM.Scale(float64(w), float64(h))
	sharedDrawOp.GeoM.Translate(float64(x), float64(y))
	sharedDrawOp.ColorScale.ScaleWithColor(c)
	dst.DrawImage(aaSolidSubImg, &sharedDrawOp)
}

// strokeRectFast draws a rectangle outline with FilterLinear & zero heap allocations.
func strokeRectFast(dst *ebiten.Image, x, y, w, h, strokeW float32, c color.RGBA) {
	if c.A == 0 || strokeW <= 0 {
		return
	}
	if strokeW >= w || strokeW >= h {
		fillRectFast(dst, x-strokeW*0.5, y-strokeW*0.5, w+strokeW, h+strokeW, c)
		return
	}
	hs := strokeW * 0.5
	fillRectFast(dst, x-hs, y-hs, w+strokeW, strokeW, c)
	fillRectFast(dst, x-hs, y+h-hs, w+strokeW, strokeW, c)
	fillRectFast(dst, x-hs, y+hs, strokeW, h-strokeW, c)
	fillRectFast(dst, x+w-hs, y+hs, strokeW, h-strokeW, c)
}

// drawWallSprite draws a pre-baked 44x44 armored cyber-wall in a single batched DrawImage call.
func drawWallSprite(dst *ebiten.Image, colorIdx int, cx, cy, scale float32) {
	ensureFXTextures()
	if colorIdx < 0 {
		colorIdx = 0
	}
	img := wallBaseImgs[colorIdx%len(wallBaseImgs)]
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterLinear
	half := float64(TileSize) * 0.5
	sharedDrawOp.GeoM.Translate(-half, -half)
	if scale != 1.0 {
		sharedDrawOp.GeoM.Scale(float64(scale), float64(scale))
	}
	sharedDrawOp.GeoM.Translate(float64(cx), float64(cy))
	dst.DrawImage(img, &sharedDrawOp)
}

// drawAACircleStroke renders a smooth GPU-antialiased stroked circle using precomputed unit-circle LUTs.
func drawAACircleStroke(dst *ebiten.Image, cx, cy, radius, strokeW float32, c color.RGBA) {
	if c.A == 0 || radius <= 0.5 || strokeW <= 0.05 {
		return
	}
	var lut [][2]float32
	if radius > 40 {
		lut = unitCircle48[:]
	} else if radius > 14 {
		lut = unitCircle28[:]
	} else {
		lut = unitCircle20[:]
	}
	px := cx + lut[0][0]*radius
	py := cy + lut[0][1]*radius
	for i := 1; i < len(lut); i++ {
		nx := cx + lut[i][0]*radius
		ny := cy + lut[i][1]*radius
		drawAALine(dst, px, py, nx, ny, strokeW, c)
		px, py = nx, ny
	}
}

func drawGlowOrb(dst *ebiten.Image, cx, cy, radius float32, c color.RGBA, intensity float32) {
	ensureFXTextures()
	if intensity <= 0.01 || radius <= 1 {
		return
	}
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	scale := float64(radius*2) / 64.0
	sharedDrawOp.GeoM.Translate(-32, -32)
	sharedDrawOp.GeoM.Scale(scale, scale)
	sharedDrawOp.GeoM.Translate(float64(cx), float64(cy))
	sharedDrawOp.Blend = ebiten.BlendLighter
	sharedDrawOp.Filter = ebiten.FilterLinear
	r := float32(c.R) / 255.0 * intensity
	g := float32(c.G) / 255.0 * intensity
	b := float32(c.B) / 255.0 * intensity
	a := float32(c.A) / 255.0 * intensity
	sharedDrawOp.ColorScale.Scale(r, g, b, a)
	dst.DrawImage(glowOrbImg, &sharedDrawOp)
}

func drawGlowRing(dst *ebiten.Image, cx, cy, radius float32, c color.RGBA, intensity float32) {
	ensureFXTextures()
	if intensity <= 0.01 || radius <= 2 {
		return
	}
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	scale := float64(radius*2) / 96.0
	sharedDrawOp.GeoM.Translate(-48, -48)
	sharedDrawOp.GeoM.Scale(scale, scale)
	sharedDrawOp.GeoM.Translate(float64(cx), float64(cy))
	sharedDrawOp.Blend = ebiten.BlendLighter
	sharedDrawOp.Filter = ebiten.FilterLinear
	r := float32(c.R) / 255.0 * intensity
	g := float32(c.G) / 255.0 * intensity
	b := float32(c.B) / 255.0 * intensity
	a := float32(c.A) / 255.0 * intensity
	sharedDrawOp.ColorScale.Scale(r, g, b, a)
	dst.DrawImage(glowRingImg, &sharedDrawOp)
}

type ParticleKind uint8

const (
	PartSpark ParticleKind = iota
	PartShard
	PartFrost
	PartSmoke
	PartRing
)

type Particle struct {
	Kind      ParticleKind
	X, Y      float32
	VX, VY    float32
	Size      float32
	MaxSize   float32
	Angle     float64
	Spin      float64
	Col       color.RGBA
	Life      float32
	MaxLife   float32
	Drag      float32
	Additive  bool
}

type FloatingText struct {
	Text    string
	X, Y    float32
	VY      float32
	Col     color.RGBA
	Life    float32
	MaxLife float32
}

type AmbientMote struct {
	X, Y   float32
	VX, VY float32
	Size   float32
	Phase  float64
	Col    color.RGBA
}

type BuildPop struct {
	Age float32 // 0 -> 1 spring scale-in
}

type FXManager struct {
	rng        *rand.Rand
	particles  []Particle
	texts      []FloatingText
	motes      []AmbientMote
	buildPops  map[sim.Coord]float32
	towerAngle map[sim.Coord]float64 // smooth turret tracking angle

	ShakeMag      float32
	ShakeX        float32
	ShakeY        float32
	CoreFlash     float32
	WaveBanner    string
	WaveBannerTTL float32
}

func NewFXManager() *FXManager {
	fx := &FXManager{
		rng:        rand.New(rand.NewSource(421337)),
		particles:  make([]Particle, 0, 512),
		texts:      make([]FloatingText, 0, 64),
		motes:      make([]AmbientMote, 38),
		buildPops:  make(map[sim.Coord]float32),
		towerAngle: make(map[sim.Coord]float64),
	}
	for i := range fx.motes {
		fx.motes[i] = AmbientMote{
			X:     float32(GridX) + fx.rng.Float32()*float32(sim.GridW*TileSize),
			Y:     float32(GridY) + fx.rng.Float32()*float32(sim.GridH*TileSize),
			VX:    (fx.rng.Float32() - 0.35) * 0.35,
			VY:    (fx.rng.Float32() - 0.5) * 0.25,
			Size:  1.2 + fx.rng.Float32()*2.0,
			Phase: fx.rng.Float64() * math.Pi * 2,
			Col:   PlayerPalette[i%len(PlayerPalette)],
		}
	}
	return fx
}

func (fx *FXManager) ClearCombat() {
	fx.particles = fx.particles[:0]
	fx.texts = fx.texts[:0]
	fx.ShakeMag = 0
	fx.CoreFlash = 0
}

func (fx *FXManager) TriggerBuildPop(c sim.Coord, col color.RGBA) {
	fx.buildPops[c] = 0.01
	cx := float32(GridX + c.X*TileSize + TileSize/2)
	cy := float32(GridY + c.Y*TileSize + TileSize/2)
	fx.spawnRing(cx, cy, TileSize*1.15, col, 22)
	fx.spawnSparks(cx, cy, 14, col, 1.4, 3.8, 18, 28)
}

func (fx *FXManager) TriggerRepairFX(c sim.Coord) {
	fx.buildPops[c] = 0.25
	cx := float32(GridX + c.X*TileSize + TileSize/2)
	cy := float32(GridY + c.Y*TileSize + TileSize/2)
	fx.spawnRing(cx, cy, TileSize*1.1, ColGood, 24)
	fx.spawnSparks(cx, cy, 16, ColGood, 1.0, 3.2, 18, 30)
	fx.spawnFloatText(cx, cy-10, "REPAIRED 100%", ColGood)
}

func (fx *FXManager) TriggerWaveBanner(wave int) {
	if sim.IsBossWave(wave) {
		fx.WaveBanner = fmt.Sprintf("!! WARNING: WAVE %d — DREADNOUGHT BOSS INCOMING !!", wave)
	} else if wave >= 3 {
		fx.WaveBanner = fmt.Sprintf("WAVE %d — FLANKERS & EMP DISRUPTORS DEPLOYING", wave)
	} else {
		fx.WaveBanner = fmt.Sprintf("WAVE %d — HOSTILES DEPLOYING", wave)
	}
	fx.WaveBannerTTL = 115
}

func (fx *FXManager) AddShake(mag float32) {
	if mag > fx.ShakeMag {
		fx.ShakeMag = mag
	} else {
		fx.ShakeMag = float32(math.Min(10.0, float64(fx.ShakeMag+mag*0.35)))
	}
}

func (fx *FXManager) addParticle(p Particle) {
	if len(fx.particles) >= 650 {
		// Recycle oldest
		fx.particles[0] = p
		return
	}
	fx.particles = append(fx.particles, p)
}

func (fx *FXManager) spawnRing(x, y, maxRad float32, col color.RGBA, life float32) {
	fx.addParticle(Particle{
		Kind:     PartRing,
		X:        x,
		Y:        y,
		Size:     maxRad * 0.18,
		MaxSize:  maxRad,
		Col:      col,
		Life:     life,
		MaxLife:  life,
		Additive: true,
	})
}

func (fx *FXManager) spawnSparks(x, y float32, count int, col color.RGBA, minSpd, maxSpd, minLife, maxLife float32) {
	for i := 0; i < count; i++ {
		ang := fx.rng.Float64() * math.Pi * 2
		spd := minSpd + fx.rng.Float32()*(maxSpd-minSpd)
		life := minLife + fx.rng.Float32()*(maxLife-minLife)
		fx.addParticle(Particle{
			Kind:     PartSpark,
			X:        x,
			Y:        y,
			VX:       float32(math.Cos(ang)) * spd,
			VY:       float32(math.Sin(ang)) * spd,
			Size:     1.8 + fx.rng.Float32()*2.2,
			Col:      col,
			Life:     life,
			MaxLife:  life,
			Drag:     0.91,
			Additive: true,
		})
	}
}

func (fx *FXManager) spawnShards(x, y float32, count int, col color.RGBA, speedScale float32) {
	for i := 0; i < count; i++ {
		ang := fx.rng.Float64() * math.Pi * 2
		spd := (1.5 + fx.rng.Float32()*3.6) * speedScale
		life := 20 + fx.rng.Float32()*22
		fx.addParticle(Particle{
			Kind:     PartShard,
			X:        x,
			Y:        y,
			VX:       float32(math.Cos(ang)) * spd,
			VY:       float32(math.Sin(ang)) * spd,
			Size:     3.2 + fx.rng.Float32()*3.5,
			Angle:    ang,
			Spin:     (fx.rng.Float64() - 0.5) * 0.35,
			Col:      col,
			Life:     life,
			MaxLife:  life,
			Drag:     0.92,
			Additive: true,
		})
	}
}

func (fx *FXManager) spawnFloatText(x, y float32, text string, col color.RGBA) {
	if len(fx.texts) >= 48 {
		fx.texts = fx.texts[1:]
	}
	fx.texts = append(fx.texts, FloatingText{
		Text:    text,
		X:       x + (fx.rng.Float32()-0.5)*14,
		Y:       y - 8,
		VY:      -0.65 - fx.rng.Float32()*0.35,
		Col:     col,
		Life:    38,
		MaxLife: 38,
	})
}

func fpToScreen(fp, origin int) float32 {
	return float32(origin) + float32(fp)/float32(sim.FP)*TileSize
}

func (fx *FXManager) IngestSimEvents(events []sim.SimEvent) {
	for _, ev := range events {
		x := fpToScreen(ev.XFP, GridX)
		y := fpToScreen(ev.YFP, GridY)
		c := PlayerColor(ev.ColorIdx)

		switch ev.Kind {
		case sim.EventTowerFire:
			x2 := fpToScreen(ev.X2FP, GridX)
			y2 := fpToScreen(ev.Y2FP, GridY)
			ang := math.Atan2(float64(y2-y), float64(x2-x))
			mx := x + float32(math.Cos(ang))*13
			my := y + float32(math.Sin(ang))*13
			switch ev.TowerKind {
			case sim.TowerPulse:
				fx.spawnSparks(mx, my, 4, c, 0.8, 2.2, 8, 13)
			case sim.TowerMortar:
				fx.spawnSparks(mx, my, 9, ColWarn, 1.0, 2.8, 12, 20)
				fx.AddShake(1.6)
			case sim.TowerSniper:
				fx.spawnSparks(mx, my, 10, color.RGBA{255, 255, 255, 255}, 1.5, 4.0, 10, 18)
				// Ionized trail particles along beam
				for i := 1; i <= 7; i++ {
					t := float32(i) / 8.0
					fx.spawnSparks(x+(x2-x)*t, y+(y2-y)*t, 1, c, 0.2, 0.9, 10, 18)
				}
				fx.AddShake(2.2)
			}

		case sim.EventFrost:
			rad := float32(ev.RadiusFP) / float32(sim.FP) * TileSize
			fx.spawnRing(x, y, rad, ColFrostAura, 22)
			for i := 0; i < 14; i++ {
				ang := fx.rng.Float64() * math.Pi * 2
				r := (0.25 + fx.rng.Float32()*0.75) * rad
				fx.addParticle(Particle{
					Kind:     PartFrost,
					X:        x + float32(math.Cos(ang))*r,
					Y:        y + float32(math.Sin(ang))*r,
					VX:       float32(math.Cos(ang)) * 0.5,
					VY:       float32(math.Sin(ang))*0.5 - 0.3,
					Size:     3.0 + fx.rng.Float32()*2.5,
					Angle:    ang,
					Spin:     0.12,
					Col:      ColFrostAura,
					Life:     24,
					MaxLife:  24,
					Drag:     0.95,
					Additive: true,
				})
			}

		case sim.EventExplosion:
			rad := float32(ev.RadiusFP) / float32(sim.FP) * TileSize
			fx.spawnRing(x, y, rad*1.1, ColWarn, 20)
			fx.spawnSparks(x, y, 22, ColWarn, 1.5, 5.2, 14, 28)
			fx.spawnShards(x, y, 10, c, 1.1)
			fx.AddShake(4.2)

		case sim.EventHit:
			fx.spawnSparks(x, y, 3, c, 0.9, 2.6, 8, 14)
			if ev.Amount >= 24 {
				fx.spawnFloatText(x, y-4, fmt.Sprintf("-%d", ev.Amount), color.RGBA{255, 235, 190, 255})
			}

		case sim.EventKill:
			ec := enemyPrimaryColor(ev.EnemyKind)
			switch ev.EnemyKind {
			case sim.EnemyBoss:
				fx.spawnRing(x, y, TileSize*2.6, ColCore, 34)
				fx.spawnRing(x, y, TileSize*1.7, ColGold, 26)
				fx.spawnShards(x, y, 34, ColCore, 1.7)
				fx.spawnSparks(x, y, 42, ColGold, 1.5, 6.5, 22, 44)
				fx.AddShake(7.5)
				fx.spawnFloatText(x, y-12, fmt.Sprintf("BOSS DOWN! +%dg", ev.Bounty), ColGold)
			case sim.EnemyBrute:
				fx.spawnRing(x, y, TileSize*1.2, ec, 20)
				fx.spawnShards(x, y, 14, ec, 1.2)
				fx.spawnSparks(x, y, 14, ColGold, 1.0, 3.8, 14, 24)
				fx.AddShake(2.0)
				fx.spawnFloatText(x, y-8, fmt.Sprintf("+%dg", ev.Bounty), ColGold)
			default:
				fx.spawnShards(x, y, 8, ec, 0.9)
				fx.spawnSparks(x, y, 7, c, 0.8, 3.0, 10, 18)
				fx.spawnFloatText(x, y-6, fmt.Sprintf("+%dg", ev.Bounty), ColGold)
			}

		case sim.EventEMP:
			rad := float32(ev.RadiusFP) / float32(sim.FP) * TileSize
			empCol := rgba(196, 98, 255, 255)
			fx.spawnRing(x, y, rad, empCol, 22)
			fx.spawnSparks(x, y, 16, empCol, 1.2, 4.0, 12, 22)
			fx.AddShake(2.4)
			fx.spawnFloatText(x, y-10, "EMP JAM!", empCol)

		case sim.EventTowerHit:
			fx.spawnSparks(x, y, 5, ColWarn, 0.9, 2.8, 8, 16)

		case sim.EventTowerDestroy:
			fx.spawnRing(x, y, TileSize*1.8, ColBlocked, 28)
			fx.spawnRing(x, y, TileSize*1.1, c, 20)
			fx.spawnShards(x, y, 18, c, 1.35)
			fx.spawnSparks(x, y, 22, ColWarn, 1.4, 4.8, 16, 30)
			fx.AddShake(4.8)
			fx.spawnFloatText(x, y-10, "UNIT LOST!", ColBlocked)

		case sim.EventCoreHit:
			fx.spawnRing(x, y, TileSize*2.2, ColBlocked, 28)
			fx.spawnShards(x, y, 22, ColBlocked, 1.4)
			fx.AddShake(6.5)
			fx.CoreFlash = 1.0
			fx.spawnFloatText(x-16, y-12, fmt.Sprintf("-%d HP!", ev.Amount), ColBlocked)
		}
	}
}

func (fx *FXManager) SpawnProjectileTrail(p *sim.Projectile, px, py float32) {
	if p.Kind == sim.TowerMortar {
		if fx.rng.Intn(2) == 0 {
			fx.addParticle(Particle{
				Kind:     PartSpark,
				X:        px + (fx.rng.Float32()-0.5)*3,
				Y:        py + (fx.rng.Float32()-0.5)*3,
				VX:       (fx.rng.Float32() - 0.5) * 0.4,
				VY:       (fx.rng.Float32() - 0.5) * 0.4,
				Size:     2.8,
				Col:      ColWarn,
				Life:     12,
				MaxLife:  12,
				Drag:     0.9,
				Additive: true,
			})
		}
	} else if fx.rng.Intn(3) == 0 {
		fx.addParticle(Particle{
			Kind:     PartSpark,
			X:        px,
			Y:        py,
			Size:     1.8,
			Col:      PlayerColor(p.ColorIdx),
			Life:     7,
			MaxLife:  7,
			Drag:     0.9,
			Additive: true,
		})
	}
}

func (fx *FXManager) Update(animTick int) {
	// Screen shake decay
	if fx.ShakeMag > 0.1 {
		fx.ShakeX = (fx.rng.Float32()*2 - 1) * fx.ShakeMag
		fx.ShakeY = (fx.rng.Float32()*2 - 1) * fx.ShakeMag
		fx.ShakeMag *= 0.84
	} else {
		fx.ShakeMag = 0
		fx.ShakeX = 0
		fx.ShakeY = 0
	}

	if fx.CoreFlash > 0 {
		fx.CoreFlash -= 0.045
		if fx.CoreFlash < 0 {
			fx.CoreFlash = 0
		}
	}

	if fx.WaveBannerTTL > 0 {
		fx.WaveBannerTTL--
	}

	// Build spring pop animations
	for c, age := range fx.buildPops {
		age += 0.08
		if age >= 1.0 {
			delete(fx.buildPops, c)
		} else {
			fx.buildPops[c] = age
		}
	}

	// Ambient drifting cyber motes
	minX := float32(GridX)
	maxX := float32(GridX + sim.GridW*TileSize)
	minY := float32(GridY)
	maxY := float32(GridY + sim.GridH*TileSize)
	for i := range fx.motes {
		m := &fx.motes[i]
		m.X += m.VX
		m.Y += m.VY
		if m.X < minX {
			m.X = maxX
		} else if m.X > maxX {
			m.X = minX
		}
		if m.Y < minY {
			m.Y = maxY
		} else if m.Y > maxY {
			m.Y = minY
		}
	}

	// Particles
	kept := fx.particles[:0]
	for _, p := range fx.particles {
		p.Life--
		if p.Life <= 0 {
			continue
		}
		if p.Kind == PartRing {
			prog := 1.0 - p.Life/p.MaxLife
			eased := 1.0 - (1.0-prog)*(1.0-prog)
			p.Size = p.MaxSize * (0.15 + 0.85*eased)
		} else {
			p.X += p.VX
			p.Y += p.VY
			if p.Drag > 0 {
				p.VX *= p.Drag
				p.VY *= p.Drag
			}
			p.Angle += p.Spin
		}
		kept = append(kept, p)
	}
	fx.particles = kept

	// Floating texts
	keptT := fx.texts[:0]
	for _, t := range fx.texts {
		t.Life--
		if t.Life <= 0 {
			continue
		}
		t.Y += t.VY
		t.VY *= 0.96
		keptT = append(keptT, t)
	}
	fx.texts = keptT
}

func (fx *FXManager) BuildScale(c sim.Coord) float32 {
	age, ok := fx.buildPops[c]
	if !ok {
		return 1.0
	}
	// Elastic overshoot pop-in (0.3 -> 1.18 -> 1.0)
	if age < 0.6 {
		t := age / 0.6
		return 0.35 + 0.83*t
	}
	t := (age - 0.6) / 0.4
	return 1.18 - 0.18*t
}

func (fx *FXManager) SmoothTurretAngle(c sim.Coord, targetAngle float64, hasTarget bool) float64 {
	cur, exists := fx.towerAngle[c]
	if !exists {
		if hasTarget {
			fx.towerAngle[c] = targetAngle
			return targetAngle
		}
		fx.towerAngle[c] = 0
		return 0
	}
	if !hasTarget {
		return cur
	}
	diff := targetAngle - cur
	for diff > math.Pi {
		diff -= 2 * math.Pi
	}
	for diff < -math.Pi {
		diff += 2 * math.Pi
	}
	cur += diff * 0.28
	fx.towerAngle[c] = cur
	return cur
}

func (fx *FXManager) DrawAmbient(screen *ebiten.Image, animTick int) {
	for _, m := range fx.motes {
		pulse := float32(0.35 + 0.35*math.Sin(float64(animTick)*0.04+m.Phase))
		drawAACircle(screen, m.X+fx.ShakeX, m.Y+fx.ShakeY, m.Size, withAlpha(m.Col, uint8(pulse*110)))
	}
}

func (fx *FXManager) DrawParticles(screen *ebiten.Image) {
	if len(fx.particles) == 0 {
		return
	}
	sx, sy := fx.ShakeX, fx.ShakeY

	// Pass 1: all additive BlendLighter glows & rings in a single uninterrupted GPU batch.
	for i := range fx.particles {
		p := &fx.particles[i]
		alphaFrac := p.Life / p.MaxLife
		if alphaFrac <= 0 {
			continue
		}
		px, py := p.X+sx, p.Y+sy
		switch p.Kind {
		case PartRing:
			drawGlowRing(screen, px, py, p.Size, p.Col, alphaFrac*0.95)
		case PartSpark:
			drawGlowOrb(screen, px, py, p.Size*2.4, p.Col, alphaFrac*0.65)
		case PartShard:
			rad := p.Size * (0.4 + 0.6*alphaFrac)
			drawGlowOrb(screen, px, py, rad*1.6, p.Col, alphaFrac*0.45)
		}
	}

	// Pass 2: all BlendSourceOver bright cores, shards & frost crystals in a single batch.
	for i := range fx.particles {
		p := &fx.particles[i]
		alphaFrac := p.Life / p.MaxLife
		if alphaFrac <= 0 {
			continue
		}
		px, py := p.X+sx, p.Y+sy
		switch p.Kind {
		case PartSpark:
			drawAACircle(screen, px, py, p.Size*alphaFrac, withAlpha(color.RGBA{255, 255, 255, 255}, uint8(alphaFrac*240)))
		case PartShard:
			rad := p.Size * (0.4 + 0.6*alphaFrac)
			col := withAlpha(p.Col, uint8(alphaFrac*240))
			cosA, sinA := float32(math.Cos(p.Angle))*rad, float32(math.Sin(p.Angle))*rad
			drawAALine(screen, px+cosA, py+sinA, px-cosA*0.8, py-sinA*0.8, 2.2, col)
		case PartFrost:
			rad := p.Size * alphaFrac
			drawRegularPoly(screen, px, py, rad, 6, p.Angle, withAlpha(p.Col, uint8(alphaFrac*220)), 1.4)
		}
	}
}

func (fx *FXManager) DrawFloatingTexts(screen *ebiten.Image) {
	sx, sy := fx.ShakeX, fx.ShakeY
	for _, t := range fx.texts {
		alphaFrac := t.Life / t.MaxLife
		tx := int(t.X+sx) - len(t.Text)*3
		ty := int(t.Y + sy)
		bgA := uint8(alphaFrac * 185)
		fillRectFast(screen, float32(tx-3), float32(ty-1), float32(len(t.Text)*6+6), 14, rgba(8, 12, 22, bgA))
		strokeRectFast(screen, float32(tx-3), float32(ty-1), float32(len(t.Text)*6+6), 14, 1, withAlpha(t.Col, uint8(alphaFrac*130)))
		ebitenutil.DebugPrintAt(screen, t.Text, tx, ty)
	}

	// Crimson edge vignette pulse when Core is breached
	if fx.CoreFlash > 0.02 {
		a := uint8(fx.CoreFlash * 120)
		arenaW := float32(sim.GridW * TileSize)
		arenaH := float32(sim.GridH * TileSize)
		strokeRectFast(screen, GridX, GridY, arenaW, arenaH, 8, rgba(255, 42, 78, a))
	}
}
