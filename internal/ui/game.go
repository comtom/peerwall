package ui

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"freenet-td/internal/sim"
	fsync "freenet-td/internal/sync"
)

const (
	// InactivityAutoReadyTimeout is how long an un-ready player can remain unresponsive
	// before being automatically marked Ready for the current wave.
	InactivityAutoReadyTimeout = 60 * time.Second
	// MaxAutoReadyBeforeKick is how many times a player is auto-readied before being
	// kicked from the room for inactivity.
	MaxAutoReadyBeforeKick = 3
	// HeartbeatInterval is how often connected clients publish a signed liveness bump.
	HeartbeatInterval = 10 * time.Second
	// DisconnectTimeout is how long a peer can go silent before teammates evict them.
	DisconnectTimeout = 30 * time.Second
)

type peerLiveness struct {
	seq      uint64
	revSum   uint64
	lastSeen time.Time
}

type ToolMode int

const (
	ToolInspect ToolMode = iota
	ToolWall
	ToolPulse
	ToolFrost
	ToolMortar
	ToolSniper
	ToolPing
)

func (m ToolMode) TowerKind() (sim.TowerKind, bool) {
	switch m {
	case ToolWall:
		return sim.TowerWall, true
	case ToolPulse:
		return sim.TowerPulse, true
	case ToolFrost:
		return sim.TowerFrost, true
	case ToolMortar:
		return sim.TowerMortar, true
	case ToolSniper:
		return sim.TowerSniper, true
	default:
		return "", false
	}
}

var quickPingTexts = []string{
	"Need Slow!",
	"Cover Here!",
	"Extend Maze!",
	"Upgrade!",
}

type Game struct {
	transport fsync.Transport
	idStore   fsync.LocalIdentityStore
	identity  sim.Identity

	// Lobby state
	inLobby     bool
	nameInput   string
	roomInput   string
	colorChoice int
	focusField  int // 0=name, 1=room
	kickedMsg   string

	// Inactivity auto-ready & kick tracking
	lastActiveAt   time.Time
	buildPhaseAt   time.Time
	idleWave       int
	lastCursorX    int
	lastCursorY    int
	autoReadyCount int

	// Synchronized CRDT Room state
	room   *sim.RoomState
	snap   *sim.WorldSnapshot
	waveCP *sim.WaveCheckpoint

	stateMu       sync.Mutex
	mu            sync.Mutex
	pendingRemote []*sim.RoomState

	// Disconnect detection (background heartbeat + peer liveness tracking)
	peerSeen     map[string]peerLiveness
	lastFrameAt  time.Time
	hbStopCh     chan struct{}
	unregUnload  func()

	// Local UI state
	tool              ToolMode
	pingPresetIdx     int
	selectedTile      *sim.Coord
	hoverTile         *sim.Coord
	hoverCanPlace     bool
	hoverPath         []sim.Coord
	hoverCacheValid   bool
	hoverCacheTile    sim.Coord
	hoverCacheTool    ToolMode
	hoverCacheBoard   *sim.Board
	sortedBuildTowers []*sim.Tower
	statusToast       string
	statusToastTTL    int
	animTick          int

	// Replay playback state
	replaying       bool
	replayRunner    *sim.WaveRunner
	replayWave      int
	replaySpeed     int // 1, 2, or 4
	replaySubTick   int
	replayAlpha     float32
	lastSeenWave    int
	showWaveSummary bool
	dismissedDefeat bool

	// Visual FX, particles & retro arcade audio
	fx  *FXManager
	sfx *SFXEngine
}

func NewGame() *Game {
	store := fsync.NewIdentityStore()
	id, defaultName := store.LoadOrCreate("")
	roomID := store.InitialRoomID()
	now := time.Now()

	g := &Game{
		transport:    fsync.NewTransport(),
		idStore:      store,
		identity:     id,
		inLobby:      true,
		nameInput:    defaultName,
		roomInput:    roomID,
		colorChoice:  0,
		focusField:   0,
		lastActiveAt: now,
		buildPhaseAt: now,
		peerSeen:     make(map[string]peerLiveness),
		tool:         ToolWall,
		replaySpeed:  2,
		replayAlpha:  1.0,
		fx:           NewFXManager(),
		sfx:          NewSFXEngine(),
	}
	g.unregUnload = fsync.RegisterUnloadHandler(func() {
		g.LeaveRoom()
	})
	return g
}

func (g *Game) Layout(outsideWidth, outsideHeight int) (int, int) {
	return ScreenW, ScreenH
}

func (g *Game) joinRoom() {
	roomID := strings.TrimSpace(g.roomInput)
	if roomID == "" {
		roomID = "peerwall-alpha"
	}
	name := strings.TrimSpace(g.nameInput)
	if name == "" {
		name = "Peer-" + strings.ToUpper(g.identity.PubKeyHex[:4])
	}
	g.roomInput = roomID
	g.nameInput = name
	g.idStore.SaveName(name)

	seed := sim.SeedFromString(roomID)
	g.room = sim.NewRoomState(roomID, seed)

	// Register ourselves immediately
	p := sim.PlayerInfo{
		PubKey:     g.identity.PubKeyHex,
		Name:       name,
		ColorIdx:   g.colorChoice,
		JoinedWave: 1,
		Seq:        1,
	}
	p.Sign(roomID, g.identity)
	g.room.Players[p.PubKey] = p

	g.snap, g.waveCP = sim.ReduceRoomStateWithCache(g.room, nil)
	g.refreshSortedBuildTowers()
	g.hoverCacheValid = false
	g.lastSeenWave = g.snap.LastCompletedWave
	g.inLobby = false
	g.kickedMsg = ""
	g.autoReadyCount = 0
	now := time.Now()
	g.lastActiveAt = now
	g.buildPhaseAt = now
	g.lastFrameAt = now
	g.peerSeen = make(map[string]peerLiveness)
	g.idleWave = g.snap.CurrentWave
	g.lastCursorX, g.lastCursorY = ebiten.CursorPosition()

	_ = g.transport.Connect(roomID, g.room, func(remote *sim.RoomState) {
		g.mu.Lock()
		g.pendingRemote = append(g.pendingRemote, remote)
		g.mu.Unlock()
	})
	g.startHeartbeatLoop()
	g.sfx.Play(SfxReady, g.animTick)
	g.toast(fmt.Sprintf("Joined '%s' via %s", roomID, g.transport.Mode()))
}

func (g *Game) startHeartbeatLoop() {
	g.stopHeartbeatLoop()
	stop := make(chan struct{})
	g.hbStopCh = stop
	go func() {
		ticker := time.NewTicker(HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				g.sendHeartbeat()
			}
		}
	}()
}

func (g *Game) stopHeartbeatLoop() {
	if g.hbStopCh != nil {
		close(g.hbStopCh)
		g.hbStopCh = nil
	}
}

// sendHeartbeat bumps our signed PlayerInfo.Seq so peers know our tab is still open
// (runs on a background timer so hidden/background browser tabs stay alive).
func (g *Game) sendHeartbeat() {
	g.stateMu.Lock()
	if g.inLobby || g.room == nil || g.snap == nil {
		g.stateMu.Unlock()
		return
	}
	me, ok := g.room.Players[g.identity.PubKeyHex]
	if !ok || g.room.PlayerLeftWave(me.PubKey) > 0 {
		g.stateMu.Unlock()
		return
	}
	me.Seq++
	me.Sign(g.room.RoomID, g.identity)
	g.room.Players[me.PubKey] = me
	toSend := g.room.Clone()
	tr := g.transport
	g.stateMu.Unlock()

	if tr != nil {
		_ = tr.Publish(toSend)
	}
}

// LeaveRoom publishes a self-signed LeftWave departure (used on browser tab/window close).
func (g *Game) LeaveRoom() {
	g.stateMu.Lock()
	if g.inLobby || g.room == nil || g.snap == nil {
		g.stateMu.Unlock()
		return
	}
	me, ok := g.room.Players[g.identity.PubKeyHex]
	if !ok {
		me = sim.PlayerInfo{
			PubKey:     g.identity.PubKeyHex,
			Name:       g.nameInput,
			ColorIdx:   g.colorChoice,
			JoinedWave: g.snap.CurrentWave,
		}
	}
	me.LeftWave = g.snap.CurrentWave
	me.Seq++
	me.Sign(g.room.RoomID, g.identity)
	g.room.Players[me.PubKey] = me
	toSend := g.room.Clone()
	tr := g.transport

	g.stopHeartbeatLoop()
	// Rotate stored identity so a page reload (F5) rejoins cleanly without colliding with LeftWave.
	g.identity = sim.GenerateIdentity()
	if g.idStore != nil {
		g.idStore.SaveIdentity(g.identity, g.nameInput)
	}
	g.inLobby = true
	g.stateMu.Unlock()

	if tr != nil {
		_ = tr.Publish(toSend)
	}
}

func (g *Game) toast(msg string) {
	g.statusToast = msg
	g.statusToastTTL = 220
}

func (g *Game) Update() error {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()

	g.animTick++
	g.fx.Update(g.animTick)
	if g.statusToastTTL > 0 {
		g.statusToastTTL--
	}

	if g.inLobby {
		g.updateLobby()
		return nil
	}

	now := time.Now()
	g.drainRemoteUpdates()
	if g.inLobby {
		return nil
	}
	g.noteFrameResume(now)
	if g.animTick%30 == 0 {
		g.checkPeerDisconnects(now)
	}
	g.updateHover()
	g.handleHotkeys()
	g.handleClicks()
	g.trackInactivity(now)

	if g.replaying && g.replayRunner != nil {
		// Game runs at 60fps; sim is 30 ticks/sec.
		// speed=1 -> 1 sim step per 2 render frames (with 0.5 -> 1.0 smooth interpolation!)
		// speed=2 -> 1 sim step per 1 render frame
		// speed=4 -> 2 sim steps per 1 render frame
		g.replaySubTick++
		steps := 0
		switch g.replaySpeed {
		case 1:
			if g.replaySubTick%2 == 0 {
				steps = 1
				g.replayAlpha = 1.0
			} else {
				g.replayAlpha = 0.5
			}
		case 2:
			steps = 1
			g.replayAlpha = 1.0
		case 4:
			steps = 2
			g.replayAlpha = 1.0
		default:
			steps = 1
			g.replayAlpha = 1.0
		}
		wasDone := g.replayRunner.Done
		for i := 0; i < steps && !g.replayRunner.Done; i++ {
			g.replayRunner.Step()
			g.fx.IngestSimEvents(g.replayRunner.StepEvents)
			g.sfx.PlaySimEvents(g.replayRunner.StepEvents, g.animTick)
		}
		if !wasDone && g.replayRunner.Done {
			g.showWaveSummary = true
			if g.replayRunner.CoreHP > 0 {
				g.sfx.Play(SfxWaveClear, g.animTick)
			} else {
				g.sfx.Play(SfxGameOver, g.animTick)
			}
		}
	}

	return nil
}

func (g *Game) updateLobby() {
	// Text typing
	chars := ebiten.AppendInputChars(nil)
	for _, r := range chars {
		if r < 32 || r > 126 {
			continue
		}
		if g.focusField == 0 && len(g.nameInput) < 14 {
			g.nameInput += string(r)
		} else if g.focusField == 1 && len(g.roomInput) < 22 {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				g.roomInput += string(r)
			}
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) {
		if g.focusField == 0 && len(g.nameInput) > 0 {
			g.nameInput = g.nameInput[:len(g.nameInput)-1]
		} else if g.focusField == 1 && len(g.roomInput) > 0 {
			g.roomInput = g.roomInput[:len(g.roomInput)-1]
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		g.focusField = 1 - g.focusField
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) {
		g.joinRoom()
		return
	}

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		mx, my := ebiten.CursorPosition()
		if lobbyNameRect().Contains(mx, my) {
			g.focusField = 0
		} else if lobbyRoomRect().Contains(mx, my) {
			g.focusField = 1
		} else if lobbyJoinRect().Contains(mx, my) {
			g.joinRoom()
			return
		} else {
			for i := 0; i < sim.MaxPlayers; i++ {
				if lobbyColorRect(i).Contains(mx, my) {
					g.colorChoice = i
				}
			}
		}
	}
}

func (g *Game) drainRemoteUpdates() {
	g.mu.Lock()
	if len(g.pendingRemote) == 0 {
		g.mu.Unlock()
		return
	}
	batch := g.pendingRemote
	g.pendingRemote = nil
	g.mu.Unlock()

	prevRoom := g.room
	prevGone := g.room.EffectiveLeftWaves()

	changed := false
	needsReply := false
	restarted := false
	for _, rem := range batch {
		if rem.Epoch > g.room.Epoch {
			restarted = true
			changed = true
		} else if rem.Epoch == g.room.Epoch {
			// If we know anything the sender doesn't yet have, reply once so both peers converge!
			if !g.room.Delta(rem.Summarize()).IsEmpty() {
				needsReply = true
			}
			if !rem.Delta(g.room.Summarize()).IsEmpty() {
				changed = true
			}
		} else {
			// Remote peer is on an older epoch -> push our newer restarted room back to them!
			needsReply = true
		}
		g.room = sim.Merge(g.room, rem)
	}
	if !changed {
		if needsReply {
			_ = g.transport.Publish(g.room)
		}
		return
	}

	needsReduce := restarted || roomGameplayChanged(prevRoom, g.room)

	if restarted {
		g.stopReplay()
		g.lastSeenWave = 0
		g.selectedTile = nil
		g.dismissedDefeat = false
		g.autoReadyCount = 0
		now := time.Now()
		g.lastActiveAt = now
		g.buildPhaseAt = now
		g.lastFrameAt = now
		g.peerSeen = make(map[string]peerLiveness)
		g.idleWave = 1
		g.sfx.Play(SfxReady, g.animTick)
		g.toast(fmt.Sprintf("Room restarted! Fresh map (Run #%d)", g.room.Epoch+1))
	} else {
		newGone := g.room.EffectiveLeftWaves()
		if newGone[g.identity.PubKeyHex] > 0 && prevGone[g.identity.PubKeyHex] == 0 {
			g.returnToLobbyRemoved("You were disconnected from the room (connection timed out).")
			return
		}
		for pk, lw := range newGone {
			if pk == g.identity.PubKeyHex || lw == 0 || prevGone[pk] > 0 {
				continue
			}
			p := g.room.Players[pk]
			switch {
			case p.KickedWave > 0:
				g.toast(fmt.Sprintf("%s was kicked because of inactivity", p.Name))
			case p.LeftWave > 0:
				g.toast(fmt.Sprintf("%s left the room", p.Name))
			default:
				g.toast(fmt.Sprintf("%s disconnected", p.Name))
			}
			delete(g.peerSeen, pk)
		}
	}

	// Ensure our player info is in the merged room with a valid JoinedWave and non-clashing color if we just joined an ongoing/restarted game.
	me, exists := g.room.Players[g.identity.PubKeyHex]
	if !exists {
		snapTmp := sim.ReduceRoomState(g.room)
		p := sim.PlayerInfo{
			PubKey:     g.identity.PubKeyHex,
			Name:       g.nameInput,
			ColorIdx:   g.pickNonConflictingColor(g.identity.PubKeyHex, g.colorChoice),
			JoinedWave: snapTmp.CurrentWave,
			Seq:        1,
		}
		p.Sign(g.room.RoomID, g.identity)
		g.room.Players[p.PubKey] = p
		needsReply = true
		needsReduce = true
	} else if needsReduce {
		// If we joined at wave 1 locally before syncing an existing room, fix wave/color clash cleanly.
		snapTmp := sim.ReduceRoomState(g.room)
		newColor := g.pickNonConflictingColor(me.PubKey, me.ColorIdx)
		needBump := false
		if me.Seq == 1 && len(g.room.Waves) > 0 && snapTmp.LastCompletedWave >= 1 {
			if _, actedW1 := g.room.Waves[1][me.PubKey]; !actedW1 && me.JoinedWave == 1 && snapTmp.CurrentWave > 1 {
				me.JoinedWave = snapTmp.CurrentWave
				needBump = true
			}
		}
		if me.Seq == 1 && newColor != me.ColorIdx {
			// Deterministic tie-break: higher pubkey yields color if two peers picked the same one.
			for pk, other := range g.room.Players {
				if pk != me.PubKey && other.ColorIdx == me.ColorIdx && pk < me.PubKey {
					me.ColorIdx = newColor
					needBump = true
					break
				}
			}
		}
		if needBump {
			me.Seq++
			me.Sign(g.room.RoomID, g.identity)
			g.room.Players[me.PubKey] = me
			needsReply = true
		}
	}

	if needsReduce {
		g.recomputeSnapshot(true)
	}
	if needsReply {
		_ = g.transport.Publish(g.room)
	}
}

// roomGameplayChanged reports whether anything other than pure heartbeat Seq/Sig fields changed,
// avoiding full wave re-simulation on every 10-second liveness heartbeat.
func roomGameplayChanged(prev, next *sim.RoomState) bool {
	if prev == nil || next == nil {
		return true
	}
	if prev.Epoch != next.Epoch || prev.Seed != next.Seed || len(prev.Players) != len(next.Players) || len(prev.Waves) != len(next.Waves) {
		return true
	}
	for pk, np := range next.Players {
		op, ok := prev.Players[pk]
		if !ok ||
			op.Name != np.Name ||
			op.ColorIdx != np.ColorIdx ||
			op.JoinedWave != np.JoinedWave ||
			op.KickedWave != np.KickedWave ||
			op.LeftWave != np.LeftWave ||
			len(op.Evicted) != len(np.Evicted) {
			return true
		}
		for ek, ev := range np.Evicted {
			if op.Evicted[ek] != ev {
				return true
			}
		}
	}
	for w, nwm := range next.Waves {
		owm := prev.Waves[w]
		if len(owm) != len(nwm) {
			return true
		}
		for pk, nplan := range nwm {
			oplan, ok := owm[pk]
			if !ok || oplan.Rev != nplan.Rev || oplan.Ready != nplan.Ready || oplan.ForceLaunch != nplan.ForceLaunch {
				return true
			}
		}
	}
	return false
}

func (g *Game) pickNonConflictingColor(myKey string, preferred int) int {
	leftAt := g.room.EffectiveLeftWaves()
	used := make([]bool, sim.MaxPlayers)
	for pk, p := range g.room.Players {
		if pk == myKey || leftAt[pk] > 0 {
			continue
		}
		if p.ColorIdx >= 0 && p.ColorIdx < sim.MaxPlayers {
			used[p.ColorIdx] = true
		}
	}
	if preferred >= 0 && preferred < sim.MaxPlayers && !used[preferred] {
		return preferred
	}
	for i := 0; i < sim.MaxPlayers; i++ {
		if !used[i] {
			return i
		}
	}
	return preferred % sim.MaxPlayers
}

func (g *Game) refreshSortedBuildTowers() {
	if g.snap == nil || g.snap.BuildBoard == nil {
		g.sortedBuildTowers = g.sortedBuildTowers[:0]
		return
	}
	towers := g.sortedBuildTowers[:0]
	for _, t := range g.snap.BuildBoard.Towers {
		towers = append(towers, t)
	}
	sort.Slice(towers, func(i, j int) bool {
		if towers[i].Y != towers[j].Y {
			return towers[i].Y < towers[j].Y
		}
		return towers[i].X < towers[j].X
	})
	g.sortedBuildTowers = towers
}

func (g *Game) recomputeSnapshot(autoReplay bool) {
	var prevTowers map[sim.Coord]*sim.Tower
	if g.snap != nil && g.snap.BuildBoard != nil {
		prevTowers = g.snap.BuildBoard.Towers
	}
	g.snap, g.waveCP = sim.ReduceRoomStateWithCache(g.room, g.waveCP)
	g.refreshSortedBuildTowers()
	g.hoverCacheValid = false

	// Trigger neon build/upgrade/repair bursts + SFX whenever any player (local or remote!) edits a tower
	if prevTowers != nil && g.snap.BuildBoard != nil {
		for c, t := range g.snap.BuildBoard.Towers {
			old, existed := prevTowers[c]
			if !existed || old.Kind != t.Kind {
				g.fx.TriggerBuildPop(c, PlayerColor(t.ColorIdx))
				g.sfx.Play(SfxBuild, g.animTick)
			} else if old.Level != t.Level {
				g.fx.TriggerBuildPop(c, PlayerColor(t.ColorIdx))
				g.sfx.Play(SfxUpgrade, g.animTick)
			} else if t.HP > old.HP {
				g.fx.TriggerRepairFX(c)
				g.sfx.Play(SfxRepair, g.animTick)
			}
		}
	}

	if autoReplay && g.snap.LastCompletedWave > g.lastSeenWave && g.snap.LastWaveBoardPre != nil {
		g.lastSeenWave = g.snap.LastCompletedWave
		g.startReplay(g.snap.LastCompletedWave)
	}
}

func (g *Game) startReplay(wave int) {
	if g.snap == nil || g.snap.LastWaveBoardPre == nil {
		return
	}
	players := g.snap.LastWavePlayers
	if players < 1 {
		players = 1
	}
	g.replaying = true
	g.showWaveSummary = false
	g.selectedTile = nil
	g.replayWave = wave
	g.replayRunner = sim.NewWaveRunner(g.snap.LastWaveBoardPre, wave, g.room.Seed, players)
	g.replaySubTick = 0
	g.replayAlpha = 1.0
	g.fx.ClearCombat()
	g.fx.TriggerWaveBanner(wave)
	if sim.IsBossWave(wave) {
		g.sfx.Play(SfxBossStart, g.animTick)
	} else {
		g.sfx.Play(SfxWaveStart, g.animTick)
	}
}

func (g *Game) stopReplay() {
	g.replaying = false
	g.showWaveSummary = false
	g.replayRunner = nil
	g.fx.ClearCombat()
}

// restartRoom increments the CRDT RoomState Epoch with a brand-new seeded map,
// wiping previous waves and seamlessly resetting all connected peers into Wave 1!
func (g *Game) restartRoom() {
	if g.room == nil {
		return
	}
	nextEpoch := g.room.Epoch + 1
	newSeed := sim.SeedFromString(fmt.Sprintf("%s:epoch:%d", g.room.RoomID, nextEpoch))
	fresh := sim.NewRoomState(g.room.RoomID, newSeed)
	fresh.Epoch = nextEpoch

	myColor := g.colorChoice
	if me, ok := g.room.Players[g.identity.PubKeyHex]; ok {
		myColor = me.ColorIdx
	}
	p := sim.PlayerInfo{
		PubKey:     g.identity.PubKeyHex,
		Name:       g.nameInput,
		ColorIdx:   myColor,
		JoinedWave: 1,
		Seq:        1,
	}
	p.Sign(fresh.RoomID, g.identity)
	fresh.Players[p.PubKey] = p

	g.room = fresh
	g.lastSeenWave = 0
	g.selectedTile = nil
	g.dismissedDefeat = false
	g.autoReadyCount = 0
	now := time.Now()
	g.lastActiveAt = now
	g.buildPhaseAt = now
	g.lastFrameAt = now
	g.peerSeen = make(map[string]peerLiveness)
	g.idleWave = 1
	g.stopReplay()
	g.snap, g.waveCP = sim.ReduceRoomStateWithCache(g.room, nil)
	g.refreshSortedBuildTowers()
	g.hoverCacheValid = false
	_ = g.transport.Publish(g.room)
	g.sfx.Play(SfxReady, g.animTick)
	g.toast(fmt.Sprintf("ROOM RESTARTED! New fortress (Run #%d)", nextEpoch+1))
}

// trackInactivity records local input activity and triggers auto-ready / inactivity kick.
func (g *Game) trackInactivity(now time.Time) {
	if g.inLobby || g.room == nil || g.snap == nil {
		return
	}
	mx, my := ebiten.CursorPosition()
	if mx != g.lastCursorX || my != g.lastCursorY {
		g.lastCursorX = mx
		g.lastCursorY = my
		g.lastActiveAt = now
	}
	if len(inpututil.AppendJustPressedKeys(nil)) > 0 ||
		inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) ||
		inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) ||
		inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonMiddle) {
		g.lastActiveAt = now
	}
	// Pause inactivity clock while combat replay is actively playing (not paused on summary modal).
	if g.replaying && !g.showWaveSummary {
		g.buildPhaseAt = now
		return
	}
	if g.snap.CurrentWave != g.idleWave {
		g.idleWave = g.snap.CurrentWave
		g.buildPhaseAt = now
	}
	g.checkInactivity(now)
}

func (g *Game) inactivityElapsed(now time.Time) time.Duration {
	ref := g.lastActiveAt
	if g.buildPhaseAt.After(ref) {
		ref = g.buildPhaseAt
	}
	if ref.IsZero() || !now.After(ref) {
		return 0
	}
	return now.Sub(ref)
}

func (g *Game) checkInactivity(now time.Time) {
	if g.inLobby || g.room == nil || g.snap == nil || g.snap.GameOver {
		return
	}
	if g.replaying && !g.showWaveSummary {
		return
	}
	plan := g.currentPlan()
	if plan.Ready {
		return
	}
	if g.inactivityElapsed(now) < InactivityAutoReadyTimeout {
		return
	}

	g.autoReadyCount++
	if g.autoReadyCount >= MaxAutoReadyBeforeKick {
		g.kickSelfForInactivity()
		return
	}

	if g.replaying && g.showWaveSummary {
		g.stopReplay()
	}
	plan.Ready = true
	g.commitPlan(plan)
	g.lastActiveAt = now
	g.buildPhaseAt = now
	if g.sfx != nil {
		g.sfx.Play(SfxReady, g.animTick)
	}
	if g.autoReadyCount == MaxAutoReadyBeforeKick-1 {
		g.toast(fmt.Sprintf("Auto-READY due to inactivity (%d/%d — next kicks!)", g.autoReadyCount, MaxAutoReadyBeforeKick))
	} else {
		g.toast(fmt.Sprintf("Auto-READY due to inactivity (%d/%d)", g.autoReadyCount, MaxAutoReadyBeforeKick))
	}
}

func playerRevSum(room *sim.RoomState, pubKey string) uint64 {
	var sum uint64
	for _, wm := range room.Waves {
		if plan, ok := wm[pubKey]; ok {
			sum += plan.Rev
		}
	}
	return sum
}

// noteFrameResume resets peer liveness timers if this tab/machine was paused or asleep (>5s gap)
// so live teammates aren't falsely evicted before queued heartbeats arrive.
func (g *Game) noteFrameResume(now time.Time) {
	if !g.lastFrameAt.IsZero() && now.Sub(g.lastFrameAt) > 5*time.Second {
		for pk, seen := range g.peerSeen {
			seen.lastSeen = now
			g.peerSeen[pk] = seen
		}
	}
	g.lastFrameAt = now
}

// checkPeerDisconnects tracks peer heartbeat/plan progress and evicts peers silent for >= DisconnectTimeout.
func (g *Game) checkPeerDisconnects(now time.Time) {
	if g.inLobby || g.room == nil || g.snap == nil {
		return
	}
	if g.peerSeen == nil {
		g.peerSeen = make(map[string]peerLiveness)
	}

	active := g.room.ActivePlayers(g.snap.CurrentWave)
	var timedOut []sim.PlayerInfo
	for _, p := range active {
		if p.PubKey == g.identity.PubKeyHex {
			continue
		}
		revSum := playerRevSum(g.room, p.PubKey)
		seen, ok := g.peerSeen[p.PubKey]
		if !ok || p.Seq > seen.seq || revSum > seen.revSum {
			g.peerSeen[p.PubKey] = peerLiveness{seq: p.Seq, revSum: revSum, lastSeen: now}
			continue
		}
		if now.Sub(seen.lastSeen) >= DisconnectTimeout {
			timedOut = append(timedOut, p)
		}
	}
	if len(timedOut) == 0 {
		return
	}

	me, ok := g.room.Players[g.identity.PubKeyHex]
	if !ok {
		return
	}
	if me.Evicted == nil {
		me.Evicted = make(map[string]int, len(timedOut))
	} else {
		cp := make(map[string]int, len(me.Evicted)+len(timedOut))
		for k, v := range me.Evicted {
			cp[k] = v
		}
		me.Evicted = cp
	}
	for _, p := range timedOut {
		me.Evicted[p.PubKey] = g.snap.CurrentWave
		delete(g.peerSeen, p.PubKey)
		g.toast(fmt.Sprintf("%s disconnected", p.Name))
	}
	me.Seq++
	me.Sign(g.room.RoomID, g.identity)
	g.room.Players[me.PubKey] = me

	g.recomputeSnapshot(true)
	if g.transport != nil {
		_ = g.transport.Publish(g.room)
	}
}

func (g *Game) returnToLobbyRemoved(msg string) {
	g.stopHeartbeatLoop()
	if g.transport != nil {
		_ = g.transport.Close()
	}

	// Rotate local keypair so rejoining the same room later drops in cleanly without
	// colliding with the departed/kicked tombstone from earlier waves.
	g.identity = sim.GenerateIdentity()
	if g.idStore != nil {
		g.idStore.SaveIdentity(g.identity, g.nameInput)
	}

	g.stopReplay()
	g.selectedTile = nil
	g.hoverTile = nil
	g.waveCP = nil
	g.dismissedDefeat = false
	g.autoReadyCount = 0
	g.peerSeen = make(map[string]peerLiveness)
	g.inLobby = true
	g.kickedMsg = msg
	if g.sfx != nil {
		g.sfx.Play(SfxError, g.animTick)
	}
}

func (g *Game) kickSelfForInactivity() {
	if g.room != nil && g.snap != nil {
		me, ok := g.room.Players[g.identity.PubKeyHex]
		if !ok {
			me = sim.PlayerInfo{
				PubKey:     g.identity.PubKeyHex,
				Name:       g.nameInput,
				ColorIdx:   g.colorChoice,
				JoinedWave: g.snap.CurrentWave,
			}
		}
		me.KickedWave = g.snap.CurrentWave
		me.Seq++
		me.Sign(g.room.RoomID, g.identity)
		g.room.Players[me.PubKey] = me
		if g.transport != nil {
			_ = g.transport.Publish(g.room)
		}
	}
	g.returnToLobbyRemoved("You were kicked from the room because of inactivity.")
}

func (g *Game) currentPlan() sim.PlayerWavePlan {
	w := g.snap.CurrentWave
	if wm := g.room.Waves[w]; wm != nil {
		if plan, ok := wm[g.identity.PubKeyHex]; ok {
			return plan
		}
	}
	return sim.PlayerWavePlan{
		PubKey: g.identity.PubKeyHex,
		Wave:   w,
	}
}

func (g *Game) commitPlan(plan sim.PlayerWavePlan) {
	w := g.snap.CurrentWave
	if g.room.Waves[w] == nil {
		g.room.Waves[w] = make(map[string]sim.PlayerWavePlan)
	}
	plan.PubKey = g.identity.PubKeyHex
	plan.Wave = w
	plan.Rev++
	plan.Sign(g.room.RoomID, g.identity)
	g.room.Waves[w][g.identity.PubKeyHex] = plan

	g.recomputeSnapshot(true)
	_ = g.transport.Publish(g.room)
}

func (g *Game) updateHover() {
	mx, my := ebiten.CursorPosition()
	gx := (mx - GridX) / TileSize
	gy := (my - GridY) / TileSize
	if mx < GridX || my < GridY || !sim.InBounds(gx, gy) {
		g.hoverTile = nil
		g.hoverCanPlace = false
		g.hoverPath = nil
		g.hoverCacheValid = false
		return
	}
	c := sim.Coord{X: gx, Y: gy}
	g.hoverTile = &c

	if !g.replaying && g.snap != nil && g.snap.BuildBoard != nil {
		if _, isBuild := g.tool.TowerKind(); isBuild {
			if g.hoverCacheValid && g.hoverCacheTile == c && g.hoverCacheTool == g.tool && g.hoverCacheBoard == g.snap.BuildBoard {
				return
			}
			ok, path := g.snap.BuildBoard.PreviewBuildPath(gx, gy)
			g.hoverCanPlace = ok
			g.hoverPath = path
			g.hoverCacheValid = true
			g.hoverCacheTile = c
			g.hoverCacheTool = g.tool
			g.hoverCacheBoard = g.snap.BuildBoard
		} else {
			g.hoverCanPlace = false
			g.hoverPath = nil
			g.hoverCacheValid = false
		}
	}
}

func (g *Game) handleHotkeys() {
	if inpututil.IsKeyJustPressed(ebiten.Key1) {
		g.tool = ToolWall
	} else if inpututil.IsKeyJustPressed(ebiten.Key2) {
		g.tool = ToolPulse
	} else if inpututil.IsKeyJustPressed(ebiten.Key3) {
		g.tool = ToolFrost
	} else if inpututil.IsKeyJustPressed(ebiten.Key4) {
		g.tool = ToolMortar
	} else if inpututil.IsKeyJustPressed(ebiten.Key5) {
		g.tool = ToolSniper
	} else if inpututil.IsKeyJustPressed(ebiten.KeyP) {
		g.tool = ToolPing
	} else if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		g.tool = ToolInspect
		g.selectedTile = nil
	} else if inpututil.IsKeyJustPressed(ebiten.KeyU) && !g.replaying {
		g.tryUpgradeSelected()
	} else if inpututil.IsKeyJustPressed(ebiten.KeyR) && !g.replaying {
		g.tryRepairSelected()
	} else if inpututil.IsKeyJustPressed(ebiten.KeyX) && !g.replaying {
		g.trySellSelected()
	} else if inpututil.IsKeyJustPressed(ebiten.KeyM) {
		g.sfx.Muted = !g.sfx.Muted
		if g.sfx.Muted {
			g.toast("Audio muted [M]")
		} else {
			g.sfx.Play(SfxPing, g.animTick)
			g.toast("Retro Arcade SFX enabled [M]")
		}
	} else if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		if g.replaying {
			if g.showWaveSummary {
				g.stopReplay()
			} else {
				g.cycleReplaySpeed()
			}
		} else if !g.snap.GameOver {
			g.toggleReady()
		}
	}
}

func (g *Game) cycleReplaySpeed() {
	switch g.replaySpeed {
	case 1:
		g.replaySpeed = 2
	case 2:
		g.replaySpeed = 4
	default:
		g.replaySpeed = 1
	}
}

func (g *Game) handleClicks() {
	mx, my := ebiten.CursorPosition()

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
		g.tool = ToolInspect
		if g.hoverTile != nil {
			c := *g.hoverTile
			g.selectedTile = &c
		}
		return
	}

	if !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return
	}

	// Top bar mute button (works in both build & replay modes!)
	if topMuteRect().Contains(mx, my) {
		g.sfx.Muted = !g.sfx.Muted
		if g.sfx.Muted {
			g.toast("Audio muted [M]")
		} else {
			g.sfx.Play(SfxPing, g.animTick)
			g.toast("Retro Arcade SFX enabled [M]")
		}
		return
	}

	// Wave summary / Defeat modal clicks
	showDefeat := g.snap.GameOver && !g.replaying && !g.dismissedDefeat
	if (g.replaying && g.showWaveSummary) || showDefeat {
		if g.snap.GameOver || (g.replayRunner != nil && g.replayRunner.CoreHP <= 0) {
			if defeatRestartRect().Contains(mx, my) {
				g.restartRoom()
				return
			}
			if defeatReplayRect().Contains(mx, my) && g.snap.LastCompletedWave > 0 {
				g.dismissedDefeat = false
				g.startReplay(g.snap.LastCompletedWave)
				return
			}
			if defeatInspectRect().Contains(mx, my) {
				g.stopReplay()
				g.dismissedDefeat = true
				return
			}
			return
		}
		if summaryContinueRect().Contains(mx, my) {
			g.stopReplay()
			return
		}
		if summaryReplayRect().Contains(mx, my) {
			g.startReplay(g.replayWave)
			return
		}
		return
	}

	// Bottom toolbar buttons
	if g.replaying {
		if bottomBtnRect(0).Contains(mx, my) {
			g.replaySpeed = 1
			return
		}
		if bottomBtnRect(1).Contains(mx, my) {
			g.replaySpeed = 2
			return
		}
		if bottomBtnRect(2).Contains(mx, my) {
			g.replaySpeed = 4
			return
		}
		if bottomBtnRect(3).Contains(mx, my) {
			g.startReplay(g.replayWave)
			return
		}
		if bottomBtnRect(4).Contains(mx, my) {
			g.stopReplay()
			return
		}
		return
	}

	// Build toolbar buttons
	tools := []ToolMode{ToolWall, ToolPulse, ToolFrost, ToolMortar, ToolSniper, ToolPing, ToolInspect}
	for i, tm := range tools {
		if bottomBtnRect(i).Contains(mx, my) {
			g.tool = tm
			return
		}
	}

	// Right sidebar buttons
	if sideReadyRect().Contains(mx, my) {
		if g.snap.GameOver {
			g.restartRoom()
		} else {
			g.toggleReady()
		}
		return
	}
	if sideRestartRect().Contains(mx, my) {
		g.restartRoom()
		return
	}
	if sideForceRect().Contains(mx, my) && !g.snap.GameOver {
		g.toggleForceLaunch()
		return
	}
	if sideReplayRect().Contains(mx, my) && g.snap.LastCompletedWave > 0 {
		g.startReplay(g.snap.LastCompletedWave)
		return
	}
	if sideUpgradeRect().Contains(mx, my) && !g.snap.GameOver {
		g.tryUpgradeSelected()
		return
	}
	if sideRepairRect().Contains(mx, my) && !g.snap.GameOver {
		g.tryRepairSelected()
		return
	}
	if sideSellRect().Contains(mx, my) && !g.snap.GameOver {
		g.trySellSelected()
		return
	}
	for i := range quickPingTexts {
		if sidePingPresetRect(i).Contains(mx, my) {
			g.pingPresetIdx = i
			g.tool = ToolPing
			return
		}
	}

	// Grid click
	if g.hoverTile != nil && !g.snap.GameOver {
		g.handleGridClick(*g.hoverTile)
	}
}

func (g *Game) handleGridClick(c sim.Coord) {
	board := g.snap.BuildBoard

	// Map Ping tool
	if g.tool == ToolPing {
		plan := g.currentPlan()
		plan.Ping = &sim.MapPing{X: c.X, Y: c.Y, Text: quickPingTexts[g.pingPresetIdx]}
		g.commitPlan(plan)
		g.sfx.Play(SfxPing, g.animTick)
		g.toast("Ping placed: " + plan.Ping.Text)
		return
	}

	// Clicking an existing tower selects it (in any mode)
	if _, hasTower := board.Towers[c]; hasTower {
		cp := c
		g.selectedTile = &cp
		return
	}

	// Build a tower on empty cell
	if kind, isBuild := g.tool.TowerKind(); isBuild {
		spec := sim.TowerSpecs[kind]
		myGold := board.Gold[g.identity.PubKeyHex]
		if board.Cells[c.Y][c.X] != sim.CellEmpty {
			g.sfx.Play(SfxError, g.animTick)
			g.toast("Tile is occupied")
			return
		}
		if myGold < spec.BaseCost {
			g.sfx.Play(SfxError, g.animTick)
			g.toast(fmt.Sprintf("Need %dg (you have %dg)", spec.BaseCost, myGold))
			return
		}
		if ok, _ := board.PreviewBuildPath(c.X, c.Y); !ok {
			g.sfx.Play(SfxError, g.animTick)
			g.toast("Cannot seal the last path to Core!")
			return
		}
		plan := g.currentPlan()
		plan.Actions = append(plan.Actions, sim.Action{
			Kind:  sim.ActionBuild,
			X:     c.X,
			Y:     c.Y,
			Tower: kind,
		})
		plan.Ready = false
		g.commitPlan(plan)
		cp := c
		g.selectedTile = &cp
		return
	}

	g.selectedTile = nil
}

func (g *Game) tryUpgradeSelected() {
	if g.selectedTile == nil || g.snap == nil || g.snap.GameOver {
		return
	}
	c := *g.selectedTile
	t, ok := g.snap.BuildBoard.Towers[c]
	if !ok {
		return
	}
	if t.Owner != g.identity.PubKeyHex {
		g.sfx.Play(SfxError, g.animTick)
		g.toast("Only the tower's owner can upgrade it")
		return
	}
	cost := sim.UpgradeCost(t.Kind, t.Level)
	if cost <= 0 {
		g.sfx.Play(SfxError, g.animTick)
		g.toast("Already at max level!")
		return
	}
	myGold := g.snap.BuildBoard.Gold[g.identity.PubKeyHex]
	if myGold < cost {
		g.sfx.Play(SfxError, g.animTick)
		g.toast(fmt.Sprintf("Upgrade needs %dg (you have %dg)", cost, myGold))
		return
	}
	plan := g.currentPlan()
	plan.Actions = append(plan.Actions, sim.Action{Kind: sim.ActionUpgrade, X: c.X, Y: c.Y})
	plan.Ready = false
	g.commitPlan(plan)
	g.toast(fmt.Sprintf("Upgraded %s to Lv%d!", sim.TowerSpecs[t.Kind].Name, t.Level+1))
}

func (g *Game) tryRepairSelected() {
	if g.selectedTile == nil || g.snap == nil || g.snap.GameOver {
		return
	}
	c := *g.selectedTile
	t, ok := g.snap.BuildBoard.Towers[c]
	if !ok {
		return
	}
	if t.HP >= t.MaxHP {
		g.sfx.Play(SfxError, g.animTick)
		g.toast("Unit is already at 100% HP")
		return
	}
	cost := sim.RepairCost(t.Kind, t.Level)
	myGold := g.snap.BuildBoard.Gold[g.identity.PubKeyHex]
	if myGold < cost {
		g.sfx.Play(SfxError, g.animTick)
		g.toast(fmt.Sprintf("Repair needs %dg (you have %dg)", cost, myGold))
		return
	}
	plan := g.currentPlan()
	plan.Actions = append(plan.Actions, sim.Action{Kind: sim.ActionRepair, X: c.X, Y: c.Y})
	plan.Ready = false
	g.commitPlan(plan)
	g.toast(fmt.Sprintf("Repaired %s to 100%% HP (-%dg)", sim.TowerSpecs[t.Kind].Name, cost))
}

func (g *Game) trySellSelected() {
	if g.selectedTile == nil || g.snap == nil || g.snap.GameOver {
		return
	}
	c := *g.selectedTile
	t, ok := g.snap.BuildBoard.Towers[c]
	if !ok {
		return
	}
	if t.Owner != g.identity.PubKeyHex {
		g.sfx.Play(SfxError, g.animTick)
		g.toast("Only the tower's owner can sell it")
		return
	}
	plan := g.currentPlan()
	plan.Actions = append(plan.Actions, sim.Action{Kind: sim.ActionSell, X: c.X, Y: c.Y})
	plan.Ready = false
	g.commitPlan(plan)
	g.selectedTile = nil
	g.sfx.Play(SfxSell, g.animTick)
	g.toast("Sold tower & refunded gold")
}

func (g *Game) toggleReady() {
	plan := g.currentPlan()
	plan.Ready = !plan.Ready
	if !plan.Ready {
		plan.ForceLaunch = false
	}
	g.commitPlan(plan)
	if plan.Ready {
		g.sfx.Play(SfxReady, g.animTick)
		g.toast("Marked READY for Wave launch!")
	} else {
		g.toast("Un-marked Ready")
	}
}

func (g *Game) toggleForceLaunch() {
	plan := g.currentPlan()
	plan.ForceLaunch = !plan.ForceLaunch
	if plan.ForceLaunch {
		plan.Ready = true
	}
	g.commitPlan(plan)
	if plan.ForceLaunch {
		g.sfx.Play(SfxReady, g.animTick)
		g.toast("Voted FORCE LAUNCH (bypass AFK peers)")
	} else {
		g.toast("Removed Force Launch vote")
	}
}
