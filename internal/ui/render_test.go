package ui

import (
	"strings"
	"testing"
	"time"

	"freenet-td/internal/sim"
)

type stubTransport struct {
	published []*sim.RoomState
	closed    bool
}

func (s *stubTransport) Connect(_ string, _ *sim.RoomState, _ func(*sim.RoomState)) error { return nil }
func (s *stubTransport) Publish(st *sim.RoomState) error {
	s.published = append(s.published, st.Clone())
	return nil
}
func (s *stubTransport) Mode() string { return "TEST" }
func (s *stubTransport) Close() error {
	s.closed = true
	return nil
}

type stubIdentityStore struct {
	id   sim.Identity
	name string
}

func (s *stubIdentityStore) LoadOrCreate(defaultName string) (sim.Identity, string) {
	return s.id, defaultName
}
func (s *stubIdentityStore) SaveIdentity(id sim.Identity, name string) {
	s.id = id
	s.name = name
}
func (s *stubIdentityStore) SaveName(name string) { s.name = name }
func (s *stubIdentityStore) InitialRoomID() string { return "test-room" }

func TestCheapestUnitCost(t *testing.T) {
	got := cheapestUnitCost()
	want := sim.TowerSpecs[sim.TowerWall].BaseCost
	if got != want {
		t.Fatalf("cheapestUnitCost() = %d, want %d", got, want)
	}
}

func TestReadyButtonFlash(t *testing.T) {
	cheapest := cheapestUnitCost()

	tests := []struct {
		name       string
		gold       int
		plan       sim.PlayerWavePlan
		st         sim.WaveLaunchStatus
		replaying  bool
		gameOver   bool
		wantFlash  bool
		wantUrgent bool
	}{
		{
			name:       "enough gold and no force launch does not flash",
			gold:       cheapest,
			plan:       sim.PlayerWavePlan{},
			st:         sim.WaveLaunchStatus{ActiveCount: 3, ReadyCount: 0, ForceCount: 0},
			wantFlash:  false,
			wantUrgent: false,
		},
		{
			name:       "not enough gold for cheapest unit flashes READY",
			gold:       cheapest - 1,
			plan:       sim.PlayerWavePlan{},
			st:         sim.WaveLaunchStatus{ActiveCount: 1, ReadyCount: 0, ForceCount: 0},
			wantFlash:  true,
			wantUrgent: false,
		},
		{
			name:       "zero gold flashes READY",
			gold:       0,
			plan:       sim.PlayerWavePlan{},
			st:         sim.WaveLaunchStatus{ActiveCount: 2, ReadyCount: 0, ForceCount: 0},
			wantFlash:  true,
			wantUrgent: false,
		},
		{
			name:       "another player forces launch flashes urgently for un-ready player",
			gold:       200,
			plan:       sim.PlayerWavePlan{Ready: false, ForceLaunch: false},
			st:         sim.WaveLaunchStatus{ActiveCount: 3, ReadyCount: 1, ForceCount: 1},
			wantFlash:  true,
			wantUrgent: true,
		},
		{
			name:       "already ready player does not flash even if another forced launch or low gold",
			gold:       0,
			plan:       sim.PlayerWavePlan{Ready: true, ForceLaunch: false},
			st:         sim.WaveLaunchStatus{ActiveCount: 3, ReadyCount: 2, ForceCount: 1},
			wantFlash:  false,
			wantUrgent: false,
		},
		{
			name:       "player who forced launch themselves does not flash",
			gold:       0,
			plan:       sim.PlayerWavePlan{Ready: true, ForceLaunch: true},
			st:         sim.WaveLaunchStatus{ActiveCount: 3, ReadyCount: 1, ForceCount: 1},
			wantFlash:  false,
			wantUrgent: false,
		},
		{
			name:       "last un-ready player when all teammates ready flashes",
			gold:       100,
			plan:       sim.PlayerWavePlan{Ready: false},
			st:         sim.WaveLaunchStatus{ActiveCount: 3, ReadyCount: 2, ForceCount: 0},
			wantFlash:  true,
			wantUrgent: false,
		},
		{
			name:       "does not flash during replay or game over",
			gold:       0,
			plan:       sim.PlayerWavePlan{Ready: false},
			st:         sim.WaveLaunchStatus{ActiveCount: 2, ReadyCount: 1, ForceCount: 1},
			replaying:  true,
			wantFlash:  false,
			wantUrgent: false,
		},
		{
			name:       "does not flash on game over",
			gold:       0,
			plan:       sim.PlayerWavePlan{Ready: false},
			st:         sim.WaveLaunchStatus{ActiveCount: 2, ReadyCount: 1, ForceCount: 1},
			gameOver:   true,
			wantFlash:  false,
			wantUrgent: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotFlash, gotUrgent := readyButtonFlash(tc.gold, tc.plan, tc.st, tc.replaying, tc.gameOver)
			if gotFlash != tc.wantFlash || gotUrgent != tc.wantUrgent {
				t.Fatalf("readyButtonFlash(...) = (%v, %v), want (%v, %v)", gotFlash, gotUrgent, tc.wantFlash, tc.wantUrgent)
			}
		})
	}
}

func TestInactivityAutoReadyAndKick(t *testing.T) {
	idMe := sim.GenerateIdentity()
	idPeer := sim.GenerateIdentity()
	roomID := "idle-test-room"

	room := sim.NewRoomState(roomID, 123)
	pMe := sim.PlayerInfo{PubKey: idMe.PubKeyHex, Name: "AFKPlayer", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	pMe.Sign(roomID, idMe)
	pPeer := sim.PlayerInfo{PubKey: idPeer.PubKeyHex, Name: "ActivePeer", ColorIdx: 1, JoinedWave: 1, Seq: 1}
	pPeer.Sign(roomID, idPeer)
	room.Players[pMe.PubKey] = pMe
	room.Players[pPeer.PubKey] = pPeer

	// Wave 1 clears into Wave 2; Peer stays un-ready on Wave 2 so Wave 2 remains in build phase
	// while we verify auto-ready #2 (dismissing Wave Summary modal) and #3 (inactivity kick).
	wpPeer1 := sim.PlayerWavePlan{
		PubKey: idPeer.PubKeyHex, Wave: 1, Rev: 1, Ready: true,
		Actions: []sim.Action{
			{Kind: sim.ActionBuild, X: 3, Y: 8, Tower: sim.TowerFrost},
			{Kind: sim.ActionBuild, X: 5, Y: 8, Tower: sim.TowerMortar},
		},
	}
	wpPeer1.Sign(roomID, idPeer)
	// AFKPlayer placed towers on Wave 1 then went AFK without clicking Ready.
	wpMe1 := sim.PlayerWavePlan{
		PubKey: idMe.PubKeyHex, Wave: 1, Rev: 1, Ready: false,
		Actions: []sim.Action{
			{Kind: sim.ActionBuild, X: 4, Y: 5, Tower: sim.TowerPulse},
			{Kind: sim.ActionBuild, X: 6, Y: 5, Tower: sim.TowerPulse},
			{Kind: sim.ActionBuild, X: 8, Y: 5, Tower: sim.TowerPulse},
		},
	}
	wpMe1.Sign(roomID, idMe)
	room.Waves[1] = map[string]sim.PlayerWavePlan{idMe.PubKeyHex: wpMe1, idPeer.PubKeyHex: wpPeer1}
	initialPeerRoom := room.Clone()

	tr := &stubTransport{}
	store := &stubIdentityStore{id: idMe, name: "AFKPlayer"}
	t0 := time.Date(2026, 12, 27, 17, 0, 0, 0, time.UTC)

	g := &Game{
		transport:    tr,
		idStore:      store,
		identity:     idMe,
		inLobby:      false,
		nameInput:    "AFKPlayer",
		roomInput:    roomID,
		room:         room,
		snap:         sim.ReduceRoomState(room),
		lastActiveAt: t0,
		buildPhaseAt: t0,
		idleWave:     1,
		fx:           NewFXManager(),
		sfx:          &SFXEngine{Muted: true},
	}

	// 1. At 59s idle -> NOT auto-readied yet.
	g.checkInactivity(t0.Add(59 * time.Second))
	if g.autoReadyCount != 0 || g.currentPlan().Ready {
		t.Fatalf("expected no auto-ready at 59s, got count=%d ready=%v", g.autoReadyCount, g.currentPlan().Ready)
	}

	// 2. At 60s idle (Wave 1) -> auto-ready #1, Wave 1 launches and advances to Wave 2!
	t1 := t0.Add(InactivityAutoReadyTimeout)
	g.checkInactivity(t1)
	if g.autoReadyCount != 1 {
		t.Fatalf("expected autoReadyCount=1 after first 60s idle, got %d", g.autoReadyCount)
	}
	if !g.room.Waves[1][idMe.PubKeyHex].Ready {
		t.Fatalf("expected Wave 1 plan to be marked Ready after auto-ready #1")
	}
	if g.snap.CurrentWave != 2 {
		t.Fatalf("expected CurrentWave=2 after Wave 1 auto-ready launch, got %d", g.snap.CurrentWave)
	}

	// Simulate Wave 1 replay finishing -> Wave Summary modal is open (replaying=true, showWaveSummary=true).
	g.replaying = true
	g.showWaveSummary = true
	g.idleWave = 2
	g.buildPhaseAt = t1

	// 3. At +60s idle on Wave 2 summary modal -> dismisses modal and auto-readies #2!
	t2 := t1.Add(InactivityAutoReadyTimeout)
	g.checkInactivity(t2)
	if g.autoReadyCount != 2 {
		t.Fatalf("expected autoReadyCount=2 after second 60s idle, got %d", g.autoReadyCount)
	}
	if g.replaying || g.showWaveSummary {
		t.Fatalf("expected Wave Summary modal to be dismissed on auto-ready #2")
	}
	if !g.room.Waves[2][idMe.PubKeyHex].Ready {
		t.Fatalf("expected Wave 2 plan to be marked Ready after auto-ready #2")
	}

	// Player un-readies (e.g., cancels Ready or enters a new un-ready phase) and goes idle a 3rd time.
	g.toggleReady()
	g.lastActiveAt = t2
	g.buildPhaseAt = t2

	// 4. At +60s idle again -> 3rd auto-ready triggers inactivity kick!
	t3 := t2.Add(InactivityAutoReadyTimeout)
	g.checkInactivity(t3)

	if !g.inLobby {
		t.Fatalf("expected kicked player to be returned to lobby")
	}
	if !strings.Contains(strings.ToLower(g.kickedMsg), "kicked") || !strings.Contains(strings.ToLower(g.kickedMsg), "inactivity") {
		t.Fatalf("expected kick message to explain inactivity kick, got %q", g.kickedMsg)
	}
	if !tr.closed {
		t.Fatalf("expected transport to be closed on kick")
	}
	if g.identity.PubKeyHex == idMe.PubKeyHex {
		t.Fatalf("expected local identity to rotate after kick for clean rejoin")
	}
	if len(tr.published) == 0 {
		t.Fatalf("expected kicked RoomState to be published")
	}
	lastPub := tr.published[len(tr.published)-1]
	kickedInfo := lastPub.Players[idMe.PubKeyHex]
	if kickedInfo.KickedWave != 2 {
		t.Fatalf("expected published KickedWave=2, got %d", kickedInfo.KickedWave)
	}
	if !kickedInfo.Verify(roomID) {
		t.Fatalf("expected published kicked PlayerInfo to have a valid Ed25519 signature")
	}

	// Verify a remote teammate receiving lastPub gets notified and sees only themselves active on Wave 2.
	peerGame := &Game{
		transport: &stubTransport{},
		idStore:   &stubIdentityStore{id: idPeer, name: "ActivePeer"},
		identity:  idPeer,
		inLobby:   false,
		nameInput: "ActivePeer",
		room:      initialPeerRoom,
		snap:      sim.ReduceRoomState(initialPeerRoom),
		fx:        NewFXManager(),
		sfx:       &SFXEngine{Muted: true},
	}
	peerGame.pendingRemote = []*sim.RoomState{lastPub}
	peerGame.drainRemoteUpdates()
	if !strings.Contains(peerGame.statusToast, "AFKPlayer") || !strings.Contains(strings.ToLower(peerGame.statusToast), "inactivity") {
		t.Fatalf("expected peer toast about inactivity kick, got %q", peerGame.statusToast)
	}
	if len(peerGame.room.ActivePlayers(2)) != 1 || peerGame.room.ActivePlayers(2)[0].PubKey != idPeer.PubKeyHex {
		t.Fatalf("expected only ActivePeer active on Wave 2 after kick, got %+v", peerGame.room.ActivePlayers(2))
	}
}

func TestDisconnectDetectionLeaveAndTimeout(t *testing.T) {
	idA := sim.GenerateIdentity()
	idB := sim.GenerateIdentity()
	roomID := "dc-ui-room"

	room := sim.NewRoomState(roomID, 321)
	pA := sim.PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	pA.Sign(roomID, idA)
	pB := sim.PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 1}
	pB.Sign(roomID, idB)
	room.Players[pA.PubKey] = pA
	room.Players[pB.PubKey] = pB

	// Alice already marked Ready on Wave 1 (waiting for Bob).
	wpA := sim.PlayerWavePlan{
		PubKey: idA.PubKeyHex, Wave: 1, Rev: 1, Ready: true,
		Actions: []sim.Action{{Kind: sim.ActionBuild, X: 18, Y: 5, Tower: sim.TowerPulse}},
	}
	wpA.Sign(roomID, idA)
	room.Waves[1] = map[string]sim.PlayerWavePlan{idA.PubKeyHex: wpA}

	trA := &stubTransport{}
	t0 := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	gameA := &Game{
		transport:   trA,
		idStore:     &stubIdentityStore{id: idA, name: "Alice"},
		identity:    idA,
		inLobby:     false,
		nameInput:   "Alice",
		roomInput:   roomID,
		room:        room.Clone(),
		snap:        sim.ReduceRoomState(room),
		peerSeen:    make(map[string]peerLiveness),
		lastFrameAt: t0,
		fx:          NewFXManager(),
		sfx:         &SFXEngine{Muted: true},
	}

	// Initial observation at t0: Bob is tracked, not timed out.
	gameA.checkPeerDisconnects(t0)
	if len(gameA.room.ActivePlayers(1)) != 2 {
		t.Fatalf("expected 2 active players at t0")
	}

	// Heartbeat from Bob at t0+20s bumps Bob.Seq -> resets timeout window!
	bobHB := room.Clone()
	pBHB := bobHB.Players[idB.PubKeyHex]
	pBHB.Seq = 2
	pBHB.Sign(roomID, idB)
	bobHB.Players[idB.PubKeyHex] = pBHB
	gameA.pendingRemote = []*sim.RoomState{bobHB}
	gameA.drainRemoteUpdates()
	gameA.checkPeerDisconnects(t0.Add(20 * time.Second))

	// At t0+49s (29s since Bob's heartbeat): still NOT timed out!
	gameA.checkPeerDisconnects(t0.Add(49 * time.Second))
	if len(gameA.room.ActivePlayers(1)) != 2 {
		t.Fatalf("expected Bob still active 29s after heartbeat")
	}

	// Simulate sleep/tab-resume (>5s frame gap): noteFrameResume grants fresh grace window.
	gameA.lastFrameAt = t0.Add(20 * time.Second)
	gameA.noteFrameResume(t0.Add(55 * time.Second))
	gameA.checkPeerDisconnects(t0.Add(55 * time.Second))
	if len(gameA.room.ActivePlayers(1)) != 2 {
		t.Fatalf("expected noteFrameResume to prevent false eviction after sleep/tab-hide")
	}

	// Now Bob stays silent for full DisconnectTimeout (30s) after t0+55s -> evicted at t0+85s!
	gameA.checkPeerDisconnects(t0.Add(55*time.Second + DisconnectTimeout))
	if len(gameA.room.ActivePlayers(1)) != 1 || gameA.room.ActivePlayers(1)[0].PubKey != idA.PubKeyHex {
		t.Fatalf("expected Bob evicted after DisconnectTimeout, got %+v", gameA.room.ActivePlayers(1))
	}
	if !strings.Contains(gameA.statusToast, "Bob") || !strings.Contains(strings.ToLower(gameA.statusToast), "disconnected") {
		t.Fatalf("expected disconnect toast for Bob, got %q", gameA.statusToast)
	}
	// Since Alice was already Ready on Wave 1, Wave 1 should now have launched!
	if gameA.snap.CurrentWave != 2 {
		t.Fatalf("expected Wave 1 to launch once silent Bob was evicted, got wave %d", gameA.snap.CurrentWave)
	}
	if len(trA.published) == 0 {
		t.Fatalf("expected eviction update to be published")
	}
	evictState := trA.published[len(trA.published)-1]
	if !evictState.Players[idA.PubKeyHex].Verify(roomID) {
		t.Fatalf("expected Alice's eviction PlayerInfo to have valid Ed25519 signature")
	}

	// If Bob later reconnects and receives evictState, Bob cleanly returns to Lobby with rotated key.
	trB := &stubTransport{}
	gameB := &Game{
		transport: trB,
		idStore:   &stubIdentityStore{id: idB, name: "Bob"},
		identity:  idB,
		inLobby:   false,
		nameInput: "Bob",
		roomInput: roomID,
		room:      bobHB.Clone(),
		snap:      sim.ReduceRoomState(bobHB),
		peerSeen:  make(map[string]peerLiveness),
		fx:        NewFXManager(),
		sfx:       &SFXEngine{Muted: true},
	}
	gameB.pendingRemote = []*sim.RoomState{evictState}
	gameB.drainRemoteUpdates()
	if !gameB.inLobby || !strings.Contains(strings.ToLower(gameB.kickedMsg), "disconnected") {
		t.Fatalf("expected evicted Bob to return to lobby with disconnect notice, inLobby=%v msg=%q", gameB.inLobby, gameB.kickedMsg)
	}
	if gameB.identity.PubKeyHex == idB.PubKeyHex {
		t.Fatalf("expected Bob's identity to rotate on disconnect return to lobby")
	}

	// Clean browser/tab close (LeaveRoom) publishes signed LeftWave and rotates identity.
	trLeave := &stubTransport{}
	idC := sim.GenerateIdentity()
	leaveRoom := sim.NewRoomState(roomID, 321)
	pC := sim.PlayerInfo{PubKey: idC.PubKeyHex, Name: "Cara", ColorIdx: 2, JoinedWave: 1, Seq: 1}
	pC.Sign(roomID, idC)
	leaveRoom.Players[pC.PubKey] = pC
	gameC := &Game{
		transport: trLeave,
		idStore:   &stubIdentityStore{id: idC, name: "Cara"},
		identity:  idC,
		inLobby:   false,
		nameInput: "Cara",
		roomInput: roomID,
		room:      leaveRoom,
		snap:      sim.ReduceRoomState(leaveRoom),
		fx:        NewFXManager(),
		sfx:       &SFXEngine{Muted: true},
	}
	gameC.sendHeartbeat()
	if gameC.room.Players[idC.PubKeyHex].Seq != 2 {
		t.Fatalf("expected sendHeartbeat to bump Seq to 2, got %d", gameC.room.Players[idC.PubKeyHex].Seq)
	}
	gameC.LeaveRoom()
	if !gameC.inLobby || gameC.identity.PubKeyHex == idC.PubKeyHex {
		t.Fatalf("expected LeaveRoom to set inLobby and rotate identity")
	}
	lastLeave := trLeave.published[len(trLeave.published)-1]
	pCLeft := lastLeave.Players[idC.PubKeyHex]
	if pCLeft.LeftWave != 1 || !pCLeft.Verify(roomID) {
		t.Fatalf("expected signed LeftWave=1 on LeaveRoom, got %+v", pCLeft)
	}

	// Pure heartbeat Seq bump must NOT trigger a full gameplay re-simulation.
	beforeHB := room.Clone()
	afterHB := room.Clone()
	p := afterHB.Players[idB.PubKeyHex]
	p.Seq++
	p.Sign(roomID, idB)
	afterHB.Players[idB.PubKeyHex] = p
	if roomGameplayChanged(beforeHB, afterHB) {
		t.Fatalf("expected pure heartbeat Seq bump to return roomGameplayChanged=false")
	}
	p.LeftWave = 1
	p.Seq++
	p.Sign(roomID, idB)
	afterHB.Players[idB.PubKeyHex] = p
	if !roomGameplayChanged(beforeHB, afterHB) {
		t.Fatalf("expected LeftWave change to return roomGameplayChanged=true")
	}
}

func TestStartReplayUnselectsUnit(t *testing.T) {
	roomID := "unselect-wave-start"
	id := sim.GenerateIdentity()
	room := sim.NewRoomState(roomID, 42)
	p := sim.PlayerInfo{PubKey: id.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	p.Sign(roomID, id)
	room.Players[p.PubKey] = p

	g := &Game{
		transport: &stubTransport{},
		idStore:   &stubIdentityStore{id: id, name: "Alice"},
		identity:  id,
		inLobby:   false,
		nameInput: "Alice",
		roomInput: roomID,
		room:      room,
		snap:      sim.ReduceRoomState(room),
		fx:        NewFXManager(),
		sfx:       &SFXEngine{Muted: true},
	}

	// Build a turret (which selects it), then mark Ready so Wave 1 launches & replay starts.
	g.tool = ToolPulse
	g.handleGridClick(sim.Coord{X: 18, Y: 5})
	if g.selectedTile == nil {
		t.Fatalf("expected built unit to be selected during build phase")
	}

	g.toggleReady()
	if !g.replaying {
		t.Fatalf("expected Wave 1 replay to start after marking Ready")
	}
	if g.selectedTile != nil {
		t.Fatalf("expected selectedTile to be cleared when wave starts, got %+v", g.selectedTile)
	}
}

