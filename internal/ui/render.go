package ui

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"freenet-td/internal/sim"
)

// Layout helper rects shared by input & rendering.
func lobbyNameRect() rect       { return rect{X: 430, Y: 305, W: 340, H: 36} }
func lobbyRoomRect() rect       { return rect{X: 430, Y: 375, W: 340, H: 36} }
func lobbyJoinRect() rect       { return rect{X: 430, Y: 505, W: 340, H: 46} }
func lobbyColorRect(i int) rect { return rect{X: float32(430 + i*68), Y: 440, W: 56, H: 36} }

func bottomBtnRect(i int) rect {
	return rect{X: float32(16 + i*139), Y: 692, W: 132, H: 54}
}

func sideReadyRect() rect   { return rect{X: SideX + 10, Y: 78, W: SideW - 20, H: 40} }
func sideForceRect() rect   { return rect{X: SideX + 10, Y: 124, W: SideW - 20, H: 32} }
func sideReplayRect() rect  { return rect{X: SideX + 10, Y: 162, W: SideW - 20, H: 30} }
func sideRestartRect() rect { return rect{X: SideX + 10, Y: 646, W: SideW - 20, H: 28} }
func topMuteRect() rect     { return rect{X: 1126, Y: 10, W: 64, H: 36} }
func sideUpgradeRect() rect { return rect{X: SideX + 10, Y: 334, W: SideW - 20, H: 29} }
func sideRepairRect() rect  { return rect{X: SideX + 10, Y: 368, W: SideW - 20, H: 29} }
func sideSellRect() rect    { return rect{X: SideX + 10, Y: 402, W: SideW - 20, H: 28} }
func sidePingPresetRect(i int) rect {
	return rect{X: SideX + 10, Y: float32(466 + i*29), W: SideW - 20, H: 24}
}
func summaryContinueRect() rect { return rect{X: 400, Y: 486, W: 185, H: 40} }
func summaryReplayRect() rect   { return rect{X: 605, Y: 486, W: 185, H: 40} }
func defeatRestartRect() rect   { return rect{X: 382, Y: 492, W: 210, H: 44} }
func defeatReplayRect() rect    { return rect{X: 602, Y: 492, W: 128, H: 44} }
func defeatInspectRect() rect   { return rect{X: 740, Y: 492, W: 118, H: 44} }

func (g *Game) Draw(screen *ebiten.Image) {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()

	screen.Fill(ColBg)

	if g.inLobby {
		g.drawLobby(screen)
		return
	}

	g.drawTopBar(screen)
	g.drawArena(screen)
	g.drawSidebar(screen)
	g.drawBottomBar(screen)

	if (g.replaying && g.showWaveSummary) || (g.snap.GameOver && !g.replaying && !g.dismissedDefeat) {
		g.drawWaveSummaryModal(screen)
	}
}

func (g *Game) drawLobby(screen *ebiten.Image) {
	t := float64(g.animTick)

	for x := 0; x < ScreenW; x += 48 {
		vector.StrokeLine(screen, float32(x), 0, float32(x), ScreenH, 1, rgba(16, 24, 44, 255), false)
	}
	for y := 0; y < ScreenH; y += 48 {
		vector.StrokeLine(screen, 0, float32(y), ScreenW, float32(y), 1, rgba(16, 24, 44, 255), false)
	}
	for i := 0; i < 6; i++ {
		c := PlayerPalette[i%len(PlayerPalette)]
		gy := float32(((i*3 + 2) * 48) % ScreenH)
		gx := float32(math.Mod(t*2.2+float64(i)*240, float64(ScreenW+120))) - 60
		drawGlowOrb(screen, gx, gy, 22, c, 0.3)
		vector.StrokeLine(screen, gx-26, gy, gx+8, gy, 1.8, withAlpha(c, 165), true)
	}
	g.fx.DrawAmbient(screen, g.animTick)

	drawGlowOrb(screen, 600, 178, 170, ColSpawn, 0.22)
	drawGlowOrb(screen, 600, 178, 125, PlayerColor(g.colorChoice), 0.2)

	if g.kickedMsg != "" {
		pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.12))
		banner := rect{X: 300, Y: 24, W: 600, H: 58}
		drawGlowOrb(screen, banner.X+banner.W/2, banner.Y+banner.H/2, 220, ColBlocked, 0.16+pulse*0.14)
		drawCyberBox(screen, banner, rgba(48, 10, 18, 245), ColBlocked, rgba(255, 165, 175, 245))
		title := "!! KICKED FROM ROOM !!"
		if strings.Contains(strings.ToLower(g.kickedMsg), "disconnect") {
			title = "!! DISCONNECTED !!"
		}
		titleX := int(banner.X) + (int(banner.W)-len(title)*6)/2
		ebitenutil.DebugPrintAt(screen, title, titleX, 34)
		msgX := int(banner.X) + (int(banner.W)-len(g.kickedMsg)*6)/2
		ebitenutil.DebugPrintAt(screen, g.kickedMsg, msgX, 56)
	}

	card := rect{X: 350, Y: 102, W: 500, H: 528}
	drawCyberBox(screen, card, rgba(12, 17, 30, 244), ColBorder, PlayerColor(g.colorChoice))

	// Custom PEERWALL neon logotype centerpiece
	drawPeerwallLogo(screen, 600, 168, 430)

	ebitenutil.DebugPrintAt(screen, "SERVERLESS 3-5 PLAYER ASYNC CO-OP TD ON FREENET", 458, 224)
	vector.StrokeLine(screen, 390, 246, 810, 246, 1.1, ColBorder, false)

	ebitenutil.DebugPrintAt(screen, "Drop in anytime, shape the neon maze with friends,", 450, 256)
	ebitenutil.DebugPrintAt(screen, "and survive smart flankers, EMP & bosses with zero server.", 428, 272)

	ebitenutil.DebugPrintAt(screen, "PLAYER NAME", 430, 289)
	nameBorder := ColBorder
	if g.focusField == 0 {
		nameBorder = ColSpawn
	}
	drawCyberBox(screen, lobbyNameRect(), ColPanelAlt, nameBorder, nameBorder)
	cursor := ""
	if g.focusField == 0 && (g.animTick/25)%2 == 0 {
		cursor = "_"
	}
	ebitenutil.DebugPrintAt(screen, g.nameInput+cursor, 442, 317)

	ebitenutil.DebugPrintAt(screen, "ROOM ID (share with 3-5 friends)", 430, 359)
	roomBorder := ColBorder
	if g.focusField == 1 {
		roomBorder = ColSpawn
	}
	drawCyberBox(screen, lobbyRoomRect(), ColPanelAlt, roomBorder, roomBorder)
	cursor = ""
	if g.focusField == 1 && (g.animTick/25)%2 == 0 {
		cursor = "_"
	}
	ebitenutil.DebugPrintAt(screen, g.roomInput+cursor, 442, 387)

	ebitenutil.DebugPrintAt(screen, "YOUR NEON COLOR", 430, 422)
	for i := 0; i < sim.MaxPlayers; i++ {
		r := lobbyColorRect(i)
		c := PlayerColor(i)
		border := ColBorder
		if i == g.colorChoice {
			border = rgba(255, 255, 255, 255)
			drawGlowOrb(screen, r.X+r.W/2, r.Y+r.H/2, 26, c, 0.4)
		}
		drawCyberBox(screen, r, withAlpha(c, 195), border, border)
	}

	mx, my := ebiten.CursorPosition()
	drawCyberButton(screen, lobbyJoinRect(), "         [ ENTER ]  JOIN FORTRESS", ColGood, true, lobbyJoinRect().Contains(mx, my), false)

	ebitenutil.DebugPrintAt(screen, "TIP: Open 2-5 browser tabs or windows on the same Room ID", 426, 572)
	ebitenutil.DebugPrintAt(screen, "to playtest live async co-op synchronization instantly!", 438, 590)
}

func (g *Game) drawTopBar(screen *ebiten.Image) {
	drawBox(screen, rect{X: 0, Y: 0, W: ScreenW, H: 58}, ColPanel, ColBorder, 1)
	vector.StrokeLine(screen, 0, 58, ScreenW, 58, 1.4, withAlpha(ColSpawn, 110), false)

	board := g.activeBoard()
	coreHP := board.CoreHP
	waveNum := g.snap.CurrentWave
	modeTag := "BUILD PHASE"
	modeCol := ColSpawn
	if g.replaying {
		waveNum = g.replayWave
		coreHP = g.replayRunner.CoreHP
		modeTag = fmt.Sprintf("REPLAY %dx", g.replaySpeed)
		modeCol = ColWarn
	} else if g.snap.GameOver {
		modeTag = "CORE BREACHED"
		modeCol = ColBlocked
	}

	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("ROOM: %s", g.room.RoomID), 16, 10)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("[%s]", g.transport.Mode()), 16, 30)

	modeR := rect{X: 204, Y: 10, W: 126, H: 36}
	drawCyberBox(screen, modeR, rgba(modeCol.R/5, modeCol.G/5, modeCol.B/5, 255), modeCol, modeCol)
	ebitenutil.DebugPrintAt(screen, modeTag, 218, 21)

	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("WAVE %d", waveNum), 346, 12)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("CORE HP: %d/%d", coreHP, sim.StartCoreHP), 346, 32)

	hpRatio := float32(coreHP) / float32(sim.StartCoreHP)
	if hpRatio < 0 {
		hpRatio = 0
	}
	drawBox(screen, rect{X: 462, Y: 33, W: 94, H: 11}, ColPanelAlt, ColBorder, 1)
	hpCol := ColGood
	if hpRatio < 0.5 {
		hpCol = ColWarn
	}
	if hpRatio < 0.25 {
		hpCol = ColBlocked
	}
	vector.DrawFilledRect(screen, 463, 34, 92*hpRatio, 9, hpCol, false)

	myGold := g.snap.BuildBoard.Gold[g.identity.PubKeyHex]
	drawCyberBox(screen, rect{X: 462, Y: 8, W: 94, H: 20}, rgba(40, 30, 10, 255), ColGold, ColGold)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("GOLD: %dg", myGold), 470, 11)

	// Player roster chips (up to 5 players, spaced neatly before mute button)
	players := g.room.ActivePlayers(g.snap.CurrentWave)
	wm := g.room.Waves[g.snap.CurrentWave]
	chipX := float32(566)
	for _, p := range players {
		c := PlayerColor(p.ColorIdx)
		plan := wm[p.PubKey]
		border := withAlpha(c, 155)
		accent := c
		if plan.Ready {
			border = ColGood
			accent = ColGood
		}
		fill := ColPanelAlt
		if p.PubKey == g.identity.PubKeyHex {
			fill = rgba(c.R/6+8, c.G/6+8, c.B/6+12, 255)
		}
		drawCyberBox(screen, rect{X: chipX, Y: 8, W: 108, H: 42}, fill, border, accent)
		drawGlowOrb(screen, chipX+11, 20, 8, c, 0.45)
		vector.DrawFilledCircle(screen, chipX+11, 20, 4.0, c, true)
		shortName := p.Name
		if len(shortName) > 8 {
			shortName = shortName[:8]
		}
		badge := ".."
		if plan.ForceLaunch {
			badge = "!!"
		} else if plan.Ready {
			badge = "OK"
		}
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%s %s", shortName, badge), int(chipX)+19, 12)
		kills := g.snap.BuildBoard.TotalKills[p.PubKey]
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%dg|%dK", g.snap.BuildBoard.Gold[p.PubKey], kills), int(chipX)+7, 30)
		chipX += 111
	}

	// Mute toggle button [M]
	mx, my := ebiten.CursorPosition()
	muteR := topMuteRect()
	muteLabel := "SFX:ON"
	muteCol := ColSpawn
	if g.sfx.Muted {
		muteLabel = "MUTED"
		muteCol = ColBlocked
	}
	drawCyberButton(screen, muteR, muteLabel, muteCol, !g.sfx.Muted, muteR.Contains(mx, my), false)
}

func (g *Game) activeBoard() *sim.Board {
	if g.replaying && g.replayRunner != nil {
		return g.replayRunner.Board
	}
	return g.snap.BuildBoard
}

func (g *Game) drawArena(screen *ebiten.Image) {
	board := g.activeBoard()
	arenaW := float32(sim.GridW * TileSize)
	arenaH := float32(sim.GridH * TileSize)
	sx, sy := g.fx.ShakeX, g.fx.ShakeY

	// Arena frame + cached high-detail radial-lit tactical floor
	drawCyberBox(screen, rect{X: GridX - 3 + sx, Y: GridY - 3 + sy, W: arenaW + 6, H: arenaH + 6}, rgba(6, 9, 17, 255), ColBorder, ColSpawn)
	drawArenaFloor(screen, sx, sy)

	// Drifting ambient cyber motes
	g.fx.DrawAmbient(screen, g.animTick)

	// Glowing BFS path preview (uses hypothetical bent path when hovering a valid build tile!)
	previewPath := board.Preview
	pathCol := ColPathLine
	if !g.replaying && g.hoverTile != nil {
		if _, isBuild := g.tool.TowerKind(); isBuild {
			if g.hoverCanPlace && len(g.hoverPath) > 0 {
				previewPath = g.hoverPath
				pathCol = ColGood
			} else if board.Cells[g.hoverTile.Y][g.hoverTile.X] == sim.CellEmpty {
				pathCol = ColBlocked
			}
		}
	}
	drawFlowingPath(screen, previewPath, pathCol, g.animTick, sx, sy)
	// Show amber dashed Flanker Route whenever smart AI spots a way around your killbox!
	if !g.replaying {
		drawFlankPath(screen, previewPath, board.FlankPreview, g.animTick, sx, sy)
	}

	// Static environment cells (rocks, portals, core)
	coreHP := board.CoreHP
	if g.replaying && g.replayRunner != nil {
		coreHP = g.replayRunner.CoreHP
	}
	for y := 0; y < sim.GridH; y++ {
		for x := 0; x < sim.GridW; x++ {
			px := float32(GridX+x*TileSize) + sx
			py := float32(GridY+y*TileSize) + sy
			switch board.Cells[y][x] {
			case sim.CellRock:
				drawRockTile(screen, px, py)
			case sim.CellSpawn:
				drawSpawnPortal(screen, px, py, g.animTick)
			case sim.CellCore:
				drawFortressCore(screen, px, py, g.animTick, coreHP, sim.StartCoreHP)
			}
		}
	}

	// Draw ultra-transparent holographic range ring UNDER towers so everything stays crystal clear!
	if g.selectedTile != nil {
		if t, ok := board.Towers[*g.selectedTile]; ok {
			spec := sim.TowerSpecs[t.Kind]
			if spec.RangeFP > 0 {
				cx := float32(GridX+t.X*TileSize+TileSize/2) + sx
				cy := float32(GridY+t.Y*TileSize+TileSize/2) + sy
				rad := float32(spec.RangeFP) / float32(sim.FP) * TileSize
				drawRangeIndicator(screen, cx, cy, rad, PlayerColor(t.ColorIdx), g.animTick)
			}
		}
	}

	// Hover range ring (also drawn UNDER existing towers so nothing is ever obscured!)
	if !g.replaying && g.hoverTile != nil {
		hx, hy := g.hoverTile.X, g.hoverTile.Y
		if kind, isBuild := g.tool.TowerKind(); isBuild && g.hoverCanPlace {
			spec := sim.TowerSpecs[kind]
			if spec.RangeFP > 0 {
				cx := float32(GridX+hx*TileSize+TileSize/2) + sx
				cy := float32(GridY+hy*TileSize+TileSize/2) + sy
				rad := float32(spec.RangeFP) / float32(sim.FP) * TileSize
				drawRangeIndicator(screen, cx, cy, rad, ColGood, g.animTick)
			}
		}
	}

	// Draw towers (sorted Y then X for crisp deterministic overlap)
	coords := make([]sim.Coord, 0, len(board.Towers))
	for c := range board.Towers {
		coords = append(coords, c)
	}
	sort.Slice(coords, func(i, j int) bool {
		if coords[i].Y != coords[j].Y {
			return coords[i].Y < coords[j].Y
		}
		return coords[i].X < coords[j].X
	})
	for _, c := range coords {
		g.drawDetailedTower(screen, board, board.Towers[c], sx, sy)
	}

	// Selection reticle around selected tower
	if g.selectedTile != nil {
		if t, ok := board.Towers[*g.selectedTile]; ok {
			px := float32(GridX+t.X*TileSize) + sx
			py := float32(GridY+t.Y*TileSize) + sy
			drawCyberBox(screen, rect{X: px + 1, Y: py + 1, W: TileSize - 2, H: TileSize - 2}, color.RGBA{}, withAlpha(PlayerColor(t.ColorIdx), 110), rgba(255, 255, 255, 235))
		}
	}

	// Hover build ghost (shows translucent silhouette of the actual tower you're placing!)
	if !g.replaying && g.hoverTile != nil {
		hx, hy := g.hoverTile.X, g.hoverTile.Y
		px := float32(GridX+hx*TileSize) + sx
		py := float32(GridY+hy*TileSize) + sy
		cx := px + TileSize/2
		cy := py + TileSize/2
		if kind, isBuild := g.tool.TowerKind(); isBuild {
			if g.hoverCanPlace {
				pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.14))
				myCol := ColGood
				if me, ok := g.room.Players[g.identity.PubKeyHex]; ok {
					myCol = PlayerColor(me.ColorIdx)
				}
				drawCyberBox(screen, rect{X: px + 2, Y: py + 2, W: TileSize - 4, H: TileSize - 4}, withAlpha(ColGood, 24), withAlpha(ColGood, 165), rgba(220, 255, 235, 210))
				drawTowerIcon(screen, kind, cx, cy, 1.0, myCol, uint8(150+pulse*55), g.animTick)
			} else if board.Cells[hy][hx] == sim.CellEmpty {
				drawGlowOrb(screen, cx, cy, 22, ColBlocked, 0.3)
				drawCyberBox(screen, rect{X: px + 2, Y: py + 2, W: TileSize - 4, H: TileSize - 4}, withAlpha(ColBlocked, 55), ColBlocked, ColBlocked)
				vector.StrokeLine(screen, px+10, py+10, px+TileSize-10, py+TileSize-10, 2.2, rgba(255, 220, 225, 235), true)
				vector.StrokeLine(screen, px+TileSize-10, py+10, px+10, py+TileSize-10, 2.2, rgba(255, 220, 225, 235), true)
				ebitenutil.DebugPrintAt(screen, "PATH BLOCKED", int(px)-14, int(py)-16)
			}
		} else if g.tool == ToolPing {
			pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.16))
			drawGlowRing(screen, cx, cy, 14+pulse*6, ColWarn, 0.6)
		}
	}

	// Draw active replay entities (enemies, projectiles, beams, explosions)
	if g.replaying && g.replayRunner != nil {
		g.drawReplayEntities(screen, sx, sy)
	}

	// Particles & floating combat text on top of arena
	g.fx.DrawParticles(screen)
	g.fx.DrawFloatingTexts(screen)

	// Teammate map pings
	if !g.replaying {
		for pk, ping := range g.snap.ActivePings {
			pInfo := g.room.Players[pk]
			c := PlayerColor(pInfo.ColorIdx)
			px := float32(GridX+ping.X*TileSize+TileSize/2) + sx
			py := float32(GridY+ping.Y*TileSize+TileSize/2) + sy
			pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.12))
			drawGlowRing(screen, px, py, 14+pulse*11, c, 0.65)
			tagW := float32(len(ping.Text)*6 + 14)
			drawCyberBox(screen, rect{X: px - tagW/2, Y: py - 32, W: tagW, H: 19}, rgba(10, 14, 26, 235), c, c)
			ebitenutil.DebugPrintAt(screen, ping.Text, int(px-tagW/2)+7, int(py)-29)
		}
	}

	// Animated wave incoming banner
	if g.fx.WaveBannerTTL > 0 && g.fx.WaveBanner != "" {
		fade := float32(1.0)
		if g.fx.WaveBannerTTL < 25 {
			fade = g.fx.WaveBannerTTL / 25.0
		}
		bw := float32(len(g.fx.WaveBanner)*6 + 44)
		bx := float32(GridX) + (arenaW-bw)/2
		by := float32(GridY) + 38
		accent := ColSpawn
		if sim.IsBossWave(g.replayWave) {
			accent = ColCore
		}
		drawCyberBox(screen, rect{X: bx, Y: by, W: bw, H: 32}, rgba(10, 14, 26, uint8(225*fade)), withAlpha(accent, uint8(245*fade)), withAlpha(accent, uint8(245*fade)))
		ebitenutil.DebugPrintAt(screen, g.fx.WaveBanner, int(bx)+22, int(by)+9)
	}

	// Persistent unmistakable crimson alert overlay on battlefield when the room has been defeated
	if g.snap.GameOver && !g.replaying {
		pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.12))
		// Subtle crimson defeat tint & pulsing alarm frame over arena
		vector.DrawFilledRect(screen, GridX, GridY, arenaW, arenaH, rgba(90, 8, 20, uint8(34+pulse*20)), false)
		vector.StrokeRect(screen, GridX, GridY, arenaW, arenaH, 4.0, withAlpha(ColBlocked, uint8(165+pulse*85)), false)

		msg := fmt.Sprintf("!!! DEFEAT: FORTRESS DESTROYED ON WAVE %d — CLICK [RESTART ROOM] TO PLAY AGAIN !!!", g.snap.CurrentWave)
		bw := float32(len(msg)*6 + 32)
		if bw > arenaW-20 {
			bw = arenaW - 20
		}
		bx := float32(GridX) + (arenaW-bw)/2
		by := float32(GridY) + 14
		drawCyberBox(screen, rect{X: bx, Y: by, W: bw, H: 36}, rgba(42, 8, 16, 240), ColBlocked, rgba(255, 190, 195, 240))
		ebitenutil.DebugPrintAt(screen, msg, int(bx)+16, int(by)+11)
	}

	// Toast banner
	if g.statusToastTTL > 0 && g.statusToast != "" {
		tw := float32(len(g.statusToast)*6 + 26)
		tx := float32(GridX) + (arenaW-tw)/2
		toastY := float32(GridY + 8)
		if g.snap.GameOver && !g.replaying {
			toastY = float32(GridY + 56)
		}
		drawCyberBox(screen, rect{X: tx, Y: toastY, W: tw, H: 24}, rgba(12, 18, 34, 235), ColSpawn, ColSpawn)
		ebitenutil.DebugPrintAt(screen, g.statusToast, int(tx)+13, int(toastY)+5)
	}
}

func drawSegmentedRing(dst *ebiten.Image, cx, cy, rad float32, segments int, rot float64, col color.RGBA, strokeW float32) {
	step := 2 * math.Pi / float64(segments)
	for i := 0; i < segments; i++ {
		a1 := rot + float64(i)*step
		a2 := a1 + step*0.56
		vector.StrokeLine(dst,
			cx+float32(math.Cos(a1))*rad, cy+float32(math.Sin(a1))*rad,
			cx+float32(math.Cos(a2))*rad, cy+float32(math.Sin(a2))*rad,
			strokeW, col, true)
	}
}

func (g *Game) drawReplayEntities(screen *ebiten.Image, sx, sy float32) {
	wr := g.replayRunner

	for _, fx := range wr.Effects {
		prog := 1.0 - float32(fx.Ticks)/float32(fx.MaxTicks)
		fade := 1.0 - prog
		alpha := uint8(230 * fade)
		x := fpToScreen(fx.XFP, GridX) + sx
		y := fpToScreen(fx.YFP, GridY) + sy
		switch fx.Kind {
		case "frost_ring":
			rad := float32(fx.RadiusFP) / float32(sim.FP) * TileSize * (0.2 + 0.8*prog)
			drawGlowRing(screen, x, y, rad, ColFrostAura, fade*0.75)
		case "mortar_boom":
			rad := float32(fx.RadiusFP) / float32(sim.FP) * TileSize * (0.25 + 0.75*prog)
			drawGlowOrb(screen, x, y, rad*0.85, ColWarn, fade*0.6)
			drawGlowRing(screen, x, y, rad, ColWarn, fade*0.85)
		case "sniper_beam":
			x2 := fpToScreen(fx.X2FP, GridX) + sx
			y2 := fpToScreen(fx.Y2FP, GridY) + sy
			c := PlayerColor(fx.ColorIdx)
			vector.StrokeLine(screen, x, y, x2, y2, 7.0*fade+1, withAlpha(c, alpha/3), true)
			vector.StrokeLine(screen, x, y, x2, y2, 3.0*fade+0.8, withAlpha(c, alpha), true)
			vector.StrokeLine(screen, x, y, x2, y2, 1.4, rgba(255, 255, 255, alpha), true)
			drawGlowOrb(screen, x2, y2, 16*fade+4, c, fade*0.75)
		case "pulse_hit":
			drawGlowOrb(screen, x, y, 9+prog*9, PlayerColor(fx.ColorIdx), fade*0.55)
		case "emp_pulse":
			rad := float32(fx.RadiusFP) / float32(sim.FP) * TileSize * (0.2 + 0.8*prog)
			drawGlowRing(screen, x, y, rad, rgba(196, 98, 255, 255), fade*0.8)
		case "emp_arc":
			x2 := fpToScreen(fx.X2FP, GridX) + sx
			y2 := fpToScreen(fx.Y2FP, GridY) + sy
			midX := (x+x2)/2 + float32(((g.animTick*11)%13)-6)
			midY := (y+y2)/2 + float32(((g.animTick*17)%13)-6)
			empC := rgba(206, 118, 255, alpha)
			vector.StrokeLine(screen, x, y, midX, midY, 2.4, empC, true)
			vector.StrokeLine(screen, midX, midY, x2, y2, 2.4, empC, true)
			vector.StrokeLine(screen, x, y, midX, midY, 1.1, rgba(250, 235, 255, alpha), true)
			vector.StrokeLine(screen, midX, midY, x2, y2, 1.1, rgba(250, 235, 255, alpha), true)
		case "enemy_shot":
			x2 := fpToScreen(fx.X2FP, GridX) + sx
			y2 := fpToScreen(fx.Y2FP, GridY) + sy
			// Fast hostile crimson-orange plasma bolt traveling from enemy to tower!
			bx := lerpF(x, x2, prog)
			by := lerpF(y, y2, prog)
			tailP := prog - 0.35
			if tailP < 0 {
				tailP = 0
			}
			tx := lerpF(x, x2, tailP)
			ty := lerpF(y, y2, tailP)
			vector.StrokeLine(screen, tx, ty, bx, by, 3.2, rgba(255, 76, 56, alpha), true)
			vector.StrokeLine(screen, tx, ty, bx, by, 1.3, rgba(255, 225, 160, alpha), true)
			drawGlowOrb(screen, bx, by, 9, ColBlocked, fade*0.65)
		case "tower_boom":
			rad := float32(fx.RadiusFP) / float32(sim.FP) * TileSize * (0.2 + 0.8*prog)
			drawGlowOrb(screen, x, y, rad*0.9, ColBlocked, fade*0.75)
			drawGlowRing(screen, x, y, rad, ColWarn, fade*0.9)
		case "core_hit":
			drawGlowOrb(screen, x, y, 20+prog*26, ColBlocked, fade*0.75)
			drawGlowRing(screen, x, y, 14+prog*32, ColBlocked, fade*0.9)
		}
	}

	for _, e := range wr.Enemies {
		if !e.Alive {
			continue
		}
		g.drawDetailedEnemy(screen, wr, e, g.replayAlpha, sx, sy)
	}

	for _, p := range wr.Projectiles {
		g.drawDetailedProjectile(screen, p, g.replayAlpha, sx, sy)
	}
}

func (g *Game) drawSidebar(screen *ebiten.Image) {
	drawCyberBox(screen, rect{X: SideX, Y: GridY - 3, W: SideW, H: sim.GridH*TileSize + 6}, ColPanel, ColBorder, ColSpawn)
	mx, my := ebiten.CursorPosition()

	plan := g.currentPlan()
	st := g.snap.LaunchStatus

	// Big primary action button: switches to pulsing RESTART ROOM on defeat!
	if g.snap.GameOver {
		pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.14))
		rr := sideReadyRect()
		drawGlowOrb(screen, rr.X+rr.W/2, rr.Y+rr.H/2, rr.W*0.48, ColBlocked, 0.22+pulse*0.25)
		drawCyberButton(screen, rr, "  >> RESTART ROOM <<", ColBlocked, true, rr.Contains(mx, my), false)
	} else {
		rr := sideReadyRect()
		myGold := g.snap.BuildBoard.Gold[g.identity.PubKeyHex]
		flashReady, urgentForce := readyButtonFlash(myGold, plan, st, g.replaying, g.snap.GameOver)

		idleRem := -1
		if !plan.Ready && (!g.replaying || g.showWaveSummary) {
			rem := InactivityAutoReadyTimeout - g.inactivityElapsed(time.Now())
			if rem < 0 {
				rem = 0
			}
			idleRem = int(math.Ceil(rem.Seconds()))
			if idleRem <= 15 {
				flashReady = true
			}
		}

		readyCol := ColGood
		readyLabel := fmt.Sprintf("READY  (%d/%d)", st.ReadyCount, st.ActiveCount)
		if plan.Ready {
			readyLabel = fmt.Sprintf("READY! (%d/%d)", st.ReadyCount, st.ActiveCount)
		}

		active := plan.Ready
		var flash float32
		if flashReady {
			if urgentForce {
				readyCol = ColWarn
				readyLabel = fmt.Sprintf("! READY NOW (%d/%d) !", st.ReadyCount, st.ActiveCount)
			} else if idleRem >= 0 && idleRem <= 15 {
				readyCol = ColWarn
				readyLabel = fmt.Sprintf("READY (%d/%d) [%ds]", st.ReadyCount, st.ActiveCount, idleRem)
			} else {
				readyLabel = fmt.Sprintf(" >> READY (%d/%d) <<", st.ReadyCount, st.ActiveCount)
			}
			// Brisk, unmistakable neon flash (~2 Hz at 60 fps) so players don't forget to press READY!
			flash = float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.22))
			drawGlowOrb(screen, rr.X+rr.W/2, rr.Y+rr.H/2, rr.W*0.48, readyCol, 0.16+flash*0.36)
			if flash > 0.45 {
				active = true
			}
		}

		drawCyberButton(screen, rr, readyLabel, readyCol, active, rr.Contains(mx, my), g.replaying)
		if flashReady {
			// Bright neon perimeter pulse on top of the button frame (keeping label text crisp)
			vector.StrokeRect(screen, rr.X-1, rr.Y-1, rr.W+2, rr.H+2, 2.4, withAlpha(readyCol, uint8(110+flash*145)), false)
			if flash > 0.65 {
				vector.StrokeRect(screen, rr.X, rr.Y, rr.W, rr.H, 1.2, rgba(255, 255, 255, uint8((flash-0.65)*600)), false)
			}
		}
	}

	forceLabel := fmt.Sprintf("FORCE LAUNCH (%d/%d)", st.ForceCount, st.ForceNeeded)
	drawCyberButton(screen, sideForceRect(), forceLabel, ColWarn, plan.ForceLaunch, sideForceRect().Contains(mx, my), g.replaying || g.snap.GameOver || st.ActiveCount < 2)

	replayLabel := "NO REPLAY YET"
	if g.snap.LastCompletedWave > 0 {
		replayLabel = fmt.Sprintf("REPLAY WAVE %d", g.snap.LastCompletedWave)
	}
	drawCyberButton(screen, sideReplayRect(), replayLabel, ColSpawn, g.replaying, sideReplayRect().Contains(mx, my), g.snap.LastCompletedWave == 0)

	vector.StrokeLine(screen, SideX+8, 202, SideX+SideW-8, 202, 1, ColBorder, false)

	// Selected Tower / Active Tool Inspector
	ebitenutil.DebugPrintAt(screen, "INSPECTOR", SideX+12, 210)
	board := g.activeBoard()
	if g.selectedTile != nil {
		if t, ok := board.Towers[*g.selectedTile]; ok {
			spec := sim.TowerSpecs[t.Kind]
			ownerName := "Peer"
			if pi, ok := g.room.Players[t.Owner]; ok {
				ownerName = pi.Name
			}
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%s Lv%d", spec.Name, t.Level), SideX+12, 230)
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("Owner: %s", ownerName), SideX+12, 248)
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("HP: %d/%d", t.HP, t.MaxHP), SideX+12, 266)
			if spec.BaseDamage > 0 {
				dmg := spec.BaseDamage + (t.Level-1)*spec.DamagePerLv
				ebitenutil.DebugPrintAt(screen, fmt.Sprintf("DMG:%d  RNG:%.1f", dmg, float64(spec.RangeFP)/1000.0), SideX+12, 284)
			}
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("Kills:%d Dmg:%d", t.TotalKills, t.TotalDmg), SideX+12, 302)

			isMine := t.Owner == g.identity.PubKeyHex
			upCost := sim.UpgradeCost(t.Kind, t.Level)
			upLabel := "MAX LEVEL"
			if upCost > 0 {
				upLabel = fmt.Sprintf("[U] UPGRADE %dg", upCost)
			}
			drawCyberButton(screen, sideUpgradeRect(), upLabel, ColGold, false, sideUpgradeRect().Contains(mx, my), !isMine || upCost == 0 || g.replaying || g.snap.GameOver)

			// Co-op Repair button (any teammate can repair a damaged unit for ~50% price -> 100% HP!)
			repCost := sim.RepairCost(t.Kind, t.Level)
			repLabel := "FULL HEALTH"
			canRepair := t.HP < t.MaxHP && !g.replaying && !g.snap.GameOver
			if t.HP < t.MaxHP {
				repLabel = fmt.Sprintf("[R] REPAIR %dg", repCost)
			}
			drawCyberButton(screen, sideRepairRect(), repLabel, ColGood, canRepair, sideRepairRect().Contains(mx, my), !canRepair)

			inv := sim.TotalInvested(t.Kind, t.Level)
			ref := (inv * 3) / 4
			if t.BuiltWave == g.snap.CurrentWave {
				ref = inv
			}
			drawCyberButton(screen, sideSellRect(), fmt.Sprintf("[X] SELL (+%dg)", ref), ColBlocked, false, sideSellRect().Contains(mx, my), !isMine || g.replaying || g.snap.GameOver)
		}
	} else if kind, isBuild := g.tool.TowerKind(); isBuild {
		spec := sim.TowerSpecs[kind]
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%s (%dg)", spec.Name, spec.BaseCost), SideX+12, 232)
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("HP:%d  Repair:%dg", spec.BaseHP, sim.RepairCost(kind, 1)), SideX+12, 250)
		if spec.BaseDamage > 0 {
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("DMG:%d RNG:%.1f", spec.BaseDamage, float64(spec.RangeFP)/1000.0), SideX+12, 268)
		} else {
			ebitenutil.DebugPrintAt(screen, "Shapes enemy maze", SideX+12, 268)
		}
		if spec.SlowPct > 0 {
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("Slows %d%% AoE", spec.SlowPct), SideX+12, 286)
		} else if spec.SplashFP > 0 {
			ebitenutil.DebugPrintAt(screen, "Heavy splash AoE", SideX+12, 286)
		} else if spec.PierceArmor {
			ebitenutil.DebugPrintAt(screen, "Pierces armor!", SideX+12, 286)
		}
		ebitenutil.DebugPrintAt(screen, "L-Click: Build", SideX+12, 314)
		ebitenutil.DebugPrintAt(screen, "R-Click: Inspect", SideX+12, 330)
	} else {
		ebitenutil.DebugPrintAt(screen, "Click any tower to", SideX+12, 240)
		ebitenutil.DebugPrintAt(screen, "inspect, upgrade,", SideX+12, 258)
		ebitenutil.DebugPrintAt(screen, "repair [R], or sell.", SideX+12, 276)
	}

	vector.StrokeLine(screen, SideX+8, 442, SideX+SideW-8, 442, 1, ColBorder, false)
	ebitenutil.DebugPrintAt(screen, "MAP PINGS [P]", SideX+12, 448)
	for i, txt := range quickPingTexts {
		r := sidePingPresetRect(i)
		active := g.tool == ToolPing && g.pingPresetIdx == i
		drawCyberButton(screen, r, txt, ColWarn, active, r.Contains(mx, my), g.replaying)
	}

	// Count damaged structures to remind teammates before launching next wave!
	damagedCnt := 0
	for _, t := range g.snap.BuildBoard.Towers {
		if t.HP < t.MaxHP {
			damagedCnt++
		}
	}
	vector.StrokeLine(screen, SideX+8, 590, SideX+SideW-8, 590, 1, ColBorder, false)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("MAZE LEN: %d", len(board.Preview)), SideX+12, 598)
	if g.autoReadyCount > 0 {
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("AUTO-READY: %d/%d (3=KICK)", g.autoReadyCount, MaxAutoReadyBeforeKick), SideX+12, 616)
	} else if damagedCnt > 0 {
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("DAMAGED: %d ([R] Repair)", damagedCnt), SideX+12, 616)
	} else {
		ebitenutil.DebugPrintAt(screen, "1-5:Build  R:Repair  M:SFX", SideX+12, 616)
	}
	// Always-accessible Restart Room button at bottom of sidebar (resets whole room for all peers!)
	resR := sideRestartRect()
	drawCyberButton(screen, resR, "   RESTART ROOM", ColBlocked, g.snap.GameOver, resR.Contains(mx, my), false)
}

func (g *Game) drawBottomBar(screen *ebiten.Image) {
	drawBox(screen, rect{X: 0, Y: 686, W: ScreenW, H: 74}, ColPanel, ColBorder, 1)
	vector.StrokeLine(screen, 0, 686, ScreenW, 686, 1.4, withAlpha(ColSpawn, 110), false)
	mx, my := ebiten.CursorPosition()

	if g.replaying {
		btns := []struct {
			label  string
			active bool
			col    color.RGBA
		}{
			{"SPEED 1x", g.replaySpeed == 1, ColSpawn},
			{"SPEED 2x", g.replaySpeed == 2, ColSpawn},
			{"SPEED 4x", g.replaySpeed == 4, ColSpawn},
			{"RESTART", false, ColWarn},
			{"TO BUILD", false, ColGood},
		}
		for i, b := range btns {
			r := bottomBtnRect(i)
			drawCyberButton(screen, r, "  "+b.label, b.col, b.active, r.Contains(mx, my), false)
		}
		if g.replayRunner != nil {
			total := len(g.replayRunner.Schedule)
			done := g.replayRunner.KilledCount + g.replayRunner.LeakedCount
			rem := total - done
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("WAVE %d  |  KILLED: %d  LEAKED: %d  LEFT: %d",
				g.replayWave, g.replayRunner.KilledCount, g.replayRunner.LeakedCount, rem), 740, 700)
			// Sleek wave progress bar
			prog := float32(0)
			if total > 0 {
				prog = float32(done) / float32(total)
			}
			barR := rect{X: 740, Y: 724, W: 430, H: 12}
			drawBox(screen, barR, ColPanelAlt, ColBorder, 1)
			vector.DrawFilledRect(screen, barR.X+1, barR.Y+1, (barR.W-2)*prog, barR.H-2, ColSpawn, false)
		}
		return
	}

	items := []struct {
		mode  ToolMode
		kind  sim.TowerKind
		name  string
		sub   string
		col   color.RGBA
		icon  bool
	}{
		{ToolWall, sim.TowerWall, "[1] Wall", "10g", ColSpawn, true},
		{ToolPulse, sim.TowerPulse, "[2] Pulse", "25g", ColGood, true},
		{ToolFrost, sim.TowerFrost, "[3] Frost", "40g", ColFrostAura, true},
		{ToolMortar, sim.TowerMortar, "[4] Mortar", "60g", ColWarn, true},
		{ToolSniper, sim.TowerSniper, "[5] Sniper", "55g", ColCore, true},
		{ToolPing, "", "[P] Map Ping", "Signal", ColWarn, false},
		{ToolInspect, "", "[ESC] Inspect", "Upgr/Sell", ColBorder, false},
	}
	for i, it := range items {
		r := bottomBtnRect(i)
		drawCyberButton(screen, r, "", it.col, g.tool == it.mode, r.Contains(mx, my), g.snap.GameOver)
		if it.icon {
			drawTowerIcon(screen, it.kind, r.X+22, r.Y+r.H/2, 0.72, it.col, 230, g.animTick)
			ebitenutil.DebugPrintAt(screen, it.name, int(r.X)+42, int(r.Y)+12)
			ebitenutil.DebugPrintAt(screen, it.sub, int(r.X)+42, int(r.Y)+30)
		} else {
			ebitenutil.DebugPrintAt(screen, it.name, int(r.X)+12, int(r.Y)+12)
			ebitenutil.DebugPrintAt(screen, it.sub, int(r.X)+12, int(r.Y)+30)
		}
	}

	// Upcoming Wave Threat Intel panel on far right of bottom bar
	activeP := len(g.room.ActivePlayers(g.snap.CurrentWave))
	if activeP < 1 {
		activeP = 1
	}
	intel := sim.WaveIntel(g.snap.CurrentWave, activeP)
	intelR := rect{X: 992, Y: 692, W: 196, H: 54}
	intelCol := ColWarn
	if sim.IsBossWave(g.snap.CurrentWave) {
		intelCol = ColCore
	}
	drawCyberBox(screen, intelR, rgba(24, 16, 30, 240), withAlpha(intelCol, 190), intelCol)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("NEXT WAVE %d (%dP)", g.snap.CurrentWave, activeP), 1002, 700)
	// Compact threat tag
	shortIntel := intel
	if len(shortIntel) > 29 {
		shortIntel = shortIntel[:29]
	}
	ebitenutil.DebugPrintAt(screen, shortIntel, 1002, 720)
}

func (g *Game) drawWaveSummaryModal(screen *ebiten.Image) {
	var out *sim.WaveOutcome
	if g.replaying && g.replayRunner != nil {
		out = g.replayRunner.Outcome()
	} else if g.snap != nil && g.snap.LastOutcome != nil {
		out = g.snap.LastOutcome
	}
	if out == nil {
		return
	}

	isDefeat := !out.Survived || g.snap.GameOver
	if isDefeat {
		// Dramatic crimson defeat backdrop!
		pulse := float32(0.5 + 0.5*math.Sin(float64(g.animTick)*0.1))
		vector.DrawFilledRect(screen, 0, 0, ScreenW, ScreenH, rgba(22, 4, 10, 210), false)
		drawGlowOrb(screen, 620, 230, 240, ColBlocked, 0.25+pulse*0.14)

		card := rect{X: 356, Y: 158, W: 528, H: 400}
		drawCyberBox(screen, card, rgba(20, 10, 18, 250), ColBlocked, rgba(255, 130, 145, 255))
		// Inner crimson warning header strip
		drawBox(screen, rect{X: 372, Y: 174, W: 496, H: 44}, rgba(72, 12, 24, 240), ColBlocked, 1.5)
		ebitenutil.DebugPrintAt(screen, "===  DEFEAT : FORTRESS DESTROYED  ===", 502, 182)
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("THE CORE FELL ON WAVE %d  (WAVES CLEARED: %d)", out.Wave, out.Wave-1), 462, 200)

		// Aggregate full-run totals across all waves!
		totalKills := 0
		totalLost := 0
		for _, o := range g.snap.AllOutcomes {
			totalKills += o.KilledCount
			totalLost += o.TowersLost
		}
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("FINAL WAVE: %d  |  TOTAL KILLED: %d  |  UNITS LOST: %d  |  CORE HP: 0/%d",
			out.Wave, totalKills, totalLost, sim.StartCoreHP), 388, 234)
		vector.StrokeLine(screen, 380, 258, 860, 258, 1.2, withAlpha(ColBlocked, 160), false)

		ebitenutil.DebugPrintAt(screen, "FULL-RUN CO-OP MVP LEADERBOARD", 388, 270)

		type row struct {
			name   string
			col    color.RGBA
			kills  int
			damage int
		}
		var rows []row
		for _, p := range g.room.ActivePlayers(out.Wave) {
			rows = append(rows, row{
				name:   p.Name,
				col:    PlayerColor(p.ColorIdx),
				kills:  g.snap.BuildBoard.TotalKills[p.PubKey],
				damage: g.snap.BuildBoard.TotalDmg[p.PubKey],
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].damage != rows[j].damage {
				return rows[i].damage > rows[j].damage
			}
			return rows[i].kills > rows[j].kills
		})

		for i, r := range rows {
			ry := 298 + i*32
			drawGlowOrb(screen, 404, float32(ry+7), 10, r.col, 0.45)
			vector.DrawFilledCircle(screen, 404, float32(ry+7), 5.2, r.col, true)
			ebitenutil.DebugPrintAt(screen, fmt.Sprintf("#%d  %-14s   Total Kills: %-4d   Total Damage: %d", i+1, r.name, r.kills, r.damage), 422, ry)
		}

		mx, my := ebiten.CursorPosition()
		rr := defeatRestartRect()
		drawGlowOrb(screen, rr.X+rr.W/2, rr.Y+rr.H/2, rr.W*0.42, ColGood, 0.16+pulse*0.16)
		drawCyberButton(screen, rr, "   >> RESTART ROOM <<", ColGood, true, rr.Contains(mx, my), false)
		drawCyberButton(screen, defeatReplayRect(), "  WATCH AGAIN", ColSpawn, false, defeatReplayRect().Contains(mx, my), g.snap.LastCompletedWave == 0)
		drawCyberButton(screen, defeatInspectRect(), "  VIEW BOARD", ColBorder, false, defeatInspectRect().Contains(mx, my), false)
		return
	}

	// Wave Cleared Victory Modal
	vector.DrawFilledRect(screen, 0, 0, ScreenW, ScreenH, rgba(4, 6, 14, 180), false)
	title := fmt.Sprintf("WAVE %d CLEARED!", out.Wave)
	accent := ColGood

	drawGlowOrb(screen, 595, 220, 160, accent, 0.22)
	card := rect{X: 370, Y: 185, W: 450, H: 365}
	drawCyberBox(screen, card, ColPanel, accent, accent)

	ebitenutil.DebugPrintAt(screen, title, 515, 208)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("Core HP: %d->%d | Killed: %d/%d | Lost: %d | +%dg",
		out.CoreHPBefore, out.CoreHPAfter, out.KilledCount, out.TotalEnemies, out.TowersLost, out.SharedBounty), 392, 236)
	vector.StrokeLine(screen, 395, 260, 795, 260, 1, ColBorder, false)

	ebitenutil.DebugPrintAt(screen, "CO-OP MVP BREAKDOWN", 400, 272)

	type row struct {
		name   string
		col    color.RGBA
		kills  int
		damage int
	}
	var rows []row
	for _, p := range g.room.ActivePlayers(out.Wave) {
		st := out.PlayerStats[p.PubKey]
		rows = append(rows, row{
			name:   p.Name,
			col:    PlayerColor(p.ColorIdx),
			kills:  st.Kills,
			damage: st.Damage,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].damage != rows[j].damage {
			return rows[i].damage > rows[j].damage
		}
		return rows[i].kills > rows[j].kills
	})

	for i, r := range rows {
		ry := 300 + i*32
		drawGlowOrb(screen, 412, float32(ry+7), 10, r.col, 0.45)
		vector.DrawFilledCircle(screen, 412, float32(ry+7), 5.2, r.col, true)
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%-14s   Kills: %-3d   Damage: %d", r.name, r.kills, r.damage), 430, ry)
	}

	mx, my := ebiten.CursorPosition()
	drawCyberButton(screen, summaryContinueRect(), fmt.Sprintf("  BUILD WAVE %d ->", g.snap.CurrentWave), accent, true, summaryContinueRect().Contains(mx, my), false)
	drawCyberButton(screen, summaryReplayRect(), "    WATCH AGAIN", ColSpawn, false, summaryReplayRect().Contains(mx, my), false)
}

// cheapestUnitCost returns the lowest build cost among all tower/wall units.
func cheapestUnitCost() int {
	minCost := 0
	for _, kind := range sim.AllTowerKinds {
		cost := sim.TowerSpecs[kind].BaseCost
		if cost > 0 && (minCost == 0 || cost < minCost) {
			minCost = cost
		}
	}
	return minCost
}

// readyButtonFlash reports whether the READY button should flash for the local player,
// and whether it is an urgent Force Launch nudge from another player.
func readyButtonFlash(myGold int, plan sim.PlayerWavePlan, st sim.WaveLaunchStatus, replaying, gameOver bool) (flash bool, urgentForce bool) {
	if gameOver || replaying || plan.Ready {
		return false, false
	}
	// Another player voted Force Launch -> flash urgently for all remaining un-ready players.
	if !plan.ForceLaunch && st.ForceCount > 0 {
		return true, true
	}
	// Local player does not have enough gold to buy even the cheapest unit -> flash READY.
	if myGold < cheapestUnitCost() {
		return true, false
	}
	// All other active teammates are already Ready and waiting on the local player.
	if st.ActiveCount > 1 && st.ReadyCount == st.ActiveCount-1 {
		return true, false
	}
	return false, false
}
