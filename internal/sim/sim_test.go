package sim

import (
	"encoding/json"
	"reflect"
	"testing"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestCRDTProperties(t *testing.T) {
	idA := GenerateIdentity()
	idB := GenerateIdentity()
	idC := GenerateIdentity()

	roomID := "fortress-alpha"
	seed := SeedFromString(roomID)

	makeState := func(id Identity, name string, color int, rev uint64, x, y int, ready bool) *RoomState {
		r := NewRoomState(roomID, seed)
		p := PlayerInfo{PubKey: id.PubKeyHex, Name: name, ColorIdx: color, JoinedWave: 1, Seq: 1}
		p.Sign(roomID, id)
		if !p.Verify(roomID) {
			t.Fatalf("player sig failed verify")
		}
		r.Players[p.PubKey] = p

		wp := PlayerWavePlan{
			PubKey:  id.PubKeyHex,
			Wave:    1,
			Rev:     rev,
			Actions: []Action{{Kind: ActionBuild, X: x, Y: y, Tower: TowerPulse}},
			Ready:   ready,
		}
		wp.Sign(roomID, id)
		if !wp.Verify(roomID) {
			t.Fatalf("plan sig failed verify")
		}
		r.Waves[1] = map[string]PlayerWavePlan{id.PubKeyHex: wp}
		return r
	}

	sA := makeState(idA, "Alice", 0, 2, 4, 4, true)
	sB := makeState(idB, "Bob", 1, 1, 6, 6, false)
	sC := makeState(idC, "Cara", 2, 3, 8, 8, true)

	// Commutativity: Merge(A, B) == Merge(B, A)
	ab := Merge(sA, sB)
	ba := Merge(sB, sA)
	if mustJSON(t, ab) != mustJSON(t, ba) {
		t.Fatalf("Merge is not commutative:\nAB=%s\nBA=%s", mustJSON(t, ab), mustJSON(t, ba))
	}

	// Associativity: Merge(Merge(A, B), C) == Merge(A, Merge(B, C))
	ab_c := Merge(Merge(sA, sB), sC)
	a_bc := Merge(sA, Merge(sB, sC))
	if mustJSON(t, ab_c) != mustJSON(t, a_bc) {
		t.Fatalf("Merge is not associative")
	}

	// Idempotency: Merge(A, A) == A
	aa := Merge(sA, sA)
	if mustJSON(t, aa) != mustJSON(t, sA) {
		t.Fatalf("Merge is not idempotent")
	}

	// Delta synchronization: Merge(sB, sA.Delta(sB.Summarize())) == Merge(sA, sB)
	delta := sA.Delta(sB.Summarize())
	synced := Merge(sB, delta)
	if mustJSON(t, synced) != mustJSON(t, ab) {
		t.Fatalf("Delta sync mismatch:\nGOT=%s\nWANT=%s", mustJSON(t, synced), mustJSON(t, ab))
	}
}

func TestOfflineConflictAndMazeAntiBlock(t *testing.T) {
	idA := GenerateIdentity()
	idB := GenerateIdentity()
	room := NewRoomState("maze-test", 42)
	room.Players[idA.PubKeyHex] = PlayerInfo{PubKey: idA.PubKeyHex, Name: "A", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	room.Players[idB.PubKeyHex] = PlayerInfo{PubKey: idB.PubKeyHex, Name: "B", ColorIdx: 1, JoinedWave: 1, Seq: 1}

	// Both players try to build on the exact same tile (2, 6) AND try to wall off column 2 completely!
	var aActs, bActs []Action
	for y := 0; y < GridH/2; y++ {
		aActs = append(aActs, Action{Kind: ActionBuild, X: 2, Y: y, Tower: TowerWall})
	}
	for y := GridH / 2; y < GridH; y++ {
		bActs = append(bActs, Action{Kind: ActionBuild, X: 2, Y: y, Tower: TowerWall})
	}
	// Also colliding tile
	bActs = append(bActs, Action{Kind: ActionBuild, X: 2, Y: 0, Tower: TowerWall})

	room.Waves[1] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {PubKey: idA.PubKeyHex, Wave: 1, Rev: 1, Actions: aActs},
		idB.PubKeyHex: {PubKey: idB.PubKeyHex, Wave: 1, Rev: 1, Actions: bActs},
	}

	snap := ReduceRoomState(room)
	if !snap.BuildBoard.RecomputeFlow() {
		t.Fatalf("concurrent offline walls sealed the enemy path!")
	}
	if len(snap.BuildBoard.Conflicts) == 0 {
		t.Fatalf("expected at least one conflict note (sealed path / tile collision)")
	}
}

func TestForceLaunchMajorityAndDeterminism(t *testing.T) {
	room := NewRoomState("launch-test", 777)
	ids := make([]Identity, 5)
	for i := 0; i < 5; i++ {
		ids[i] = GenerateIdentity()
		room.Players[ids[i].PubKeyHex] = PlayerInfo{
			PubKey: ids[i].PubKeyHex, Name: "P", ColorIdx: i, JoinedWave: 1, Seq: 1,
		}
	}

	room.Waves[1] = map[string]PlayerWavePlan{
		ids[0].PubKeyHex: {
			PubKey: ids[0].PubKeyHex, Wave: 1, Rev: 1, Ready: true, ForceLaunch: true,
			Actions: []Action{
				{Kind: ActionBuild, X: 18, Y: 5, Tower: TowerPulse},
				{Kind: ActionBuild, X: 18, Y: 8, Tower: TowerPulse},
				{Kind: ActionBuild, X: 19, Y: 6, Tower: TowerPulse},
				{Kind: ActionBuild, X: 19, Y: 7, Tower: TowerPulse},
			},
		},
		ids[1].PubKeyHex: {
			PubKey: ids[1].PubKeyHex, Wave: 1, Rev: 1, Ready: true, ForceLaunch: true,
			Actions: []Action{
				{Kind: ActionBuild, X: 17, Y: 6, Tower: TowerFrost},
				{Kind: ActionBuild, X: 17, Y: 7, Tower: TowerFrost},
				{Kind: ActionBuild, X: 16, Y: 6, Tower: TowerPulse},
			},
		},
	}

	// 2 of 5 force launch -> NOT launched yet
	if st := room.WaveLaunchInfo(1); st.Launched {
		t.Fatalf("2/5 force launch should not launch wave")
	}

	// 3 of 5 force launch -> LAUNCHED!
	room.Waves[1][ids[2].PubKeyHex] = PlayerWavePlan{
		PubKey: ids[2].PubKeyHex, Wave: 1, Rev: 1, Ready: true, ForceLaunch: true,
		Actions: []Action{
			{Kind: ActionBuild, X: 19, Y: 5, Tower: TowerMortar},
			{Kind: ActionBuild, X: 19, Y: 8, Tower: TowerMortar},
		},
	}
	if st := room.WaveLaunchInfo(1); !st.Launched || st.LaunchReason != "force_majority" {
		t.Fatalf("expected 3/5 force_majority launch, got %+v", st)
	}

	snap1 := ReduceRoomState(room)
	snap2 := ReduceRoomState(room)
	if snap1.CurrentWave != 2 {
		t.Fatalf("expected CurrentWave=2 after Wave 1 launch, got %d", snap1.CurrentWave)
	}
	if mustJSON(t, snap1.LastOutcome) != mustJSON(t, snap2.LastOutcome) {
		t.Fatalf("simulation was not deterministic across runs")
	}
	if snap1.LastOutcome.KilledCount == 0 {
		t.Fatalf("expected towers to kill at least one enemy in Wave 1")
	}
}

func TestSmartFlankerAIAndMultiplayerScaling(t *testing.T) {
	b := NewBoard(99)
	owner := PlayerInfo{PubKey: "p1", Name: "P1", ColorIdx: 0, JoinedWave: 1}
	b.Gold[owner.PubKey] = 1000

	// Stack heavy Frost + Mortar defenses right along the central horizontal lane (y=6..7)
	for _, x := range []int{7, 9, 11, 13} {
		if b.Cells[5][x] == CellEmpty {
			b.ApplyAction(1, owner, Action{Kind: ActionBuild, X: x, Y: 5, Tower: TowerFrost})
		}
		if b.Cells[8][x] == CellEmpty {
			b.ApplyAction(1, owner, Action{Kind: ActionBuild, X: x, Y: 8, Tower: TowerMortar})
		}
	}

	// Flankers should actively detour away from the heavily fortified middle corridor!
	mainSet := map[Coord]bool{}
	for _, c := range b.Preview {
		mainSet[c] = true
	}
	diverged := 0
	for _, c := range b.FlankPreview {
		if !mainSet[c] {
			diverged++
		}
	}
	if diverged < 3 {
		t.Fatalf("expected smart flanker path to route around heavy killbox, only diverged by %d tiles", diverged)
	}

	// Verify 4-player Wave 3 is significantly harder than 1-player Wave 3 and includes EMP Disruptors
	w1p := NewWaveRunner(b, 3, 99, 1)
	w4p := NewWaveRunner(b, 3, 99, 4)
	if len(w4p.Schedule) <= len(w1p.Schedule) {
		t.Fatalf("expected 4P wave to spawn more enemies than 1P (%d vs %d)", len(w4p.Schedule), len(w1p.Schedule))
	}
	if w4p.Schedule[0].hpScale <= w1p.Schedule[0].hpScale*2 {
		t.Fatalf("expected 4P HP scale (%d) to be >2x 1P HP scale (%d)", w4p.Schedule[0].hpScale, w1p.Schedule[0].hpScale)
	}
	hasEMP := false
	for _, se := range w4p.Schedule {
		if se.kind == EnemyDisruptor {
			hasEMP = true
			break
		}
	}
	if !hasEMP {
		t.Fatalf("expected Wave 3 to include EMP Disruptor units")
	}
}

func TestEnemyDamagesTowersAndCoopRepair(t *testing.T) {
	room := NewRoomState("repair-test", 123)
	idA := GenerateIdentity()
	idB := GenerateIdentity()
	room.Players[idA.PubKeyHex] = PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	room.Players[idB.PubKeyHex] = PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 1}

	// Build frontline towers right beside the spawn lane so enemies shoot them during Wave 1,
	// backed by strong DPS so Wave 1 is cleared.
	room.Waves[1] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {
			PubKey: idA.PubKeyHex, Wave: 1, Rev: 1, Ready: true,
			Actions: []Action{
				{Kind: ActionBuild, X: 2, Y: 5, Tower: TowerWall},
				{Kind: ActionBuild, X: 4, Y: 5, Tower: TowerPulse},
				{Kind: ActionBuild, X: 6, Y: 5, Tower: TowerPulse},
				{Kind: ActionBuild, X: 8, Y: 5, Tower: TowerPulse},
			},
		},
		idB.PubKeyHex: {
			PubKey: idB.PubKeyHex, Wave: 1, Rev: 1, Ready: true,
			Actions: []Action{
				{Kind: ActionBuild, X: 3, Y: 8, Tower: TowerFrost},
				{Kind: ActionBuild, X: 5, Y: 8, Tower: TowerMortar},
			},
		},
	}

	snap1 := ReduceRoomState(room)
	if snap1.GameOver || snap1.CurrentWave != 2 {
		t.Fatalf("expected Wave 1 cleared into Wave 2, got wave=%d gameOver=%v", snap1.CurrentWave, snap1.GameOver)
	}

	// Find a surviving damaged tower!
	var damagedCoord Coord
	var damagedTower *Tower
	for c, tw := range snap1.BuildBoard.Towers {
		if tw.HP < tw.MaxHP {
			damagedCoord = c
			damagedTower = tw
			break
		}
	}
	if damagedTower == nil {
		t.Fatalf("expected at least one frontline unit to take damage from enemies during Wave 1")
	}

	expectedCost := RepairCost(damagedTower.Kind, damagedTower.Level)
	if expectedCost != TotalInvested(damagedTower.Kind, damagedTower.Level)/2 && expectedCost != 5 {
		t.Fatalf("expected repair cost to be ~50%% of unit price, got %d", expectedCost)
	}

	goldABefore := snap1.BuildBoard.Gold[idA.PubKeyHex]
	goldBBefore := snap1.BuildBoard.Gold[idB.PubKeyHex]

	// Both Alice and Bob try to repair the same damaged tower offline in Wave 2!
	room.Waves[2] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {
			PubKey: idA.PubKeyHex, Wave: 2, Rev: 1,
			Actions: []Action{{Kind: ActionRepair, X: damagedCoord.X, Y: damagedCoord.Y}},
		},
		idB.PubKeyHex: {
			PubKey: idB.PubKeyHex, Wave: 2, Rev: 1,
			Actions: []Action{{Kind: ActionRepair, X: damagedCoord.X, Y: damagedCoord.Y}},
		},
	}

	snap2 := ReduceRoomState(room)
	repaired := snap2.BuildBoard.Towers[damagedCoord]
	if repaired == nil || repaired.HP != repaired.MaxHP {
		t.Fatalf("expected tower at %v to be repaired to 100%% HP, got %+v", damagedCoord, repaired)
	}

	// Exactly ONE player should have paid the repair cost; the other gets an automatic refund!
	paidA := goldABefore - snap2.BuildBoard.Gold[idA.PubKeyHex]
	paidB := goldBBefore - snap2.BuildBoard.Gold[idB.PubKeyHex]
	if (paidA == expectedCost && paidB == 0) || (paidB == expectedCost && paidA == 0) {
		return
	}
	t.Fatalf("expected exactly one player to pay %dg repair cost (other refunded); paidA=%d paidB=%d", expectedCost, paidA, paidB)
}

func TestEpochRoomRestartCRDT(t *testing.T) {
	idA := GenerateIdentity()
	oldRoom := NewRoomState("restart-room", 101)
	oldRoom.Players[idA.PubKeyHex] = PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	oldRoom.Waves[1] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {PubKey: idA.PubKeyHex, Wave: 1, Rev: 5, Ready: true},
	}

	newRoom := NewRoomState("restart-room", 202)
	newRoom.Epoch = 1
	newRoom.Players[idA.PubKeyHex] = PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}

	// Commutative: higher epoch always wins and wipes old waves
	m1 := Merge(oldRoom, newRoom)
	m2 := Merge(newRoom, oldRoom)
	if mustJSON(t, m1) != mustJSON(t, m2) {
		t.Fatalf("epoch merge not commutative")
	}
	if m1.Epoch != 1 || len(m1.Waves) != 0 || m1.Seed != 202 {
		t.Fatalf("expected restarted epoch 1 with empty waves and new seed, got epoch=%d waves=%d seed=%d", m1.Epoch, len(m1.Waves), m1.Seed)
	}

	// Delta from newRoom to lagging oldRoom carries the full new epoch
	delta := newRoom.Delta(oldRoom.Summarize())
	synced := Merge(oldRoom, delta)
	if mustJSON(t, synced) != mustJSON(t, m1) {
		t.Fatalf("epoch delta sync failed")
	}
}

func TestPlayerKickedWaveCRDT(t *testing.T) {
	roomID := "kick-room"
	idA := GenerateIdentity()
	idB := GenerateIdentity()

	room := NewRoomState(roomID, 55)
	pA := PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	pA.Sign(roomID, idA)
	pB := PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 1}
	pB.Sign(roomID, idB)
	room.Players[pA.PubKey] = pA
	room.Players[pB.PubKey] = pB

	// Both players ready wave 1 -> advances to wave 2.
	wpA := PlayerWavePlan{PubKey: idA.PubKeyHex, Wave: 1, Rev: 1, Ready: true, Actions: []Action{{Kind: ActionBuild, X: 18, Y: 5, Tower: TowerPulse}}}
	wpA.Sign(roomID, idA)
	wpB := PlayerWavePlan{PubKey: idB.PubKeyHex, Wave: 1, Rev: 1, Ready: true, Actions: []Action{{Kind: ActionBuild, X: 18, Y: 8, Tower: TowerPulse}}}
	wpB.Sign(roomID, idB)
	room.Waves[1] = map[string]PlayerWavePlan{idA.PubKeyHex: wpA, idB.PubKeyHex: wpB}

	// Bob gets kicked for inactivity on Wave 2.
	kickedUpdate := NewRoomState(roomID, 55)
	pBKicked := pB
	pBKicked.KickedWave = 2
	pBKicked.Seq = 2
	pBKicked.Sign(roomID, idB)
	if !pBKicked.Verify(roomID) {
		t.Fatalf("kicked PlayerInfo signature failed verification")
	}
	kickedUpdate.Players[pBKicked.PubKey] = pBKicked

	merged := Merge(room, kickedUpdate)

	// Wave 1 still includes both Alice and Bob (preserves deterministic history).
	if len(merged.ActivePlayers(1)) != 2 {
		t.Fatalf("expected 2 active players in wave 1, got %d", len(merged.ActivePlayers(1)))
	}
	// Wave 2 only includes Alice now that Bob was kicked at wave 2.
	activeW2 := merged.ActivePlayers(2)
	if len(activeW2) != 1 || activeW2[0].PubKey != idA.PubKeyHex {
		t.Fatalf("expected only Alice active in wave 2, got %+v", activeW2)
	}
	// Alice alone marking Ready on wave 2 launches wave 2 without waiting on Bob.
	wpA2 := PlayerWavePlan{PubKey: idA.PubKeyHex, Wave: 2, Rev: 1, Ready: true}
	wpA2.Sign(roomID, idA)
	merged.Waves[2] = map[string]PlayerWavePlan{idA.PubKeyHex: wpA2}
	if st := merged.WaveLaunchInfo(2); !st.Launched || st.ActiveCount != 1 {
		t.Fatalf("expected wave 2 to launch with 1 active player after kick, got %+v", st)
	}
}

func TestDisconnectLeftWaveAndPeerEvictionCRDT(t *testing.T) {
	roomID := "dc-room"
	idA := GenerateIdentity()
	idB := GenerateIdentity()
	idC := GenerateIdentity()

	// 1. Clean LeftWave preserves Wave 1 history and removes player from Wave 2+.
	room := NewRoomState(roomID, 77)
	pA := PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	pA.Sign(roomID, idA)
	pB := PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, LeftWave: 2, Seq: 2}
	pB.Sign(roomID, idB)
	if !pB.Verify(roomID) {
		t.Fatalf("LeftWave PlayerInfo signature failed verification")
	}
	room.Players[pA.PubKey] = pA
	room.Players[pB.PubKey] = pB

	if len(room.ActivePlayers(1)) != 2 {
		t.Fatalf("expected 2 active players in wave 1, got %d", len(room.ActivePlayers(1)))
	}
	if active := room.ActivePlayers(2); len(active) != 1 || active[0].PubKey != idA.PubKeyHex {
		t.Fatalf("expected only Alice in wave 2 after Bob left, got %+v", active)
	}
	if col := room.NextAvailableColor(); col != 1 {
		t.Fatalf("expected departed player's color 1 to be available, got %d", col)
	}

	// 2. 3-player partition safety: A and C both evict B on wave 2; B alone evicts A and C.
	// Majority (A & C) must prevail so only B is evicted!
	part := NewRoomState(roomID, 88)
	pa2 := PlayerInfo{
		PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 2,
		Evicted: map[string]int{idB.PubKeyHex: 2},
	}
	pa2.Sign(roomID, idA)
	pb2 := PlayerInfo{
		PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 2,
		Evicted: map[string]int{idA.PubKeyHex: 2, idC.PubKeyHex: 2},
	}
	pb2.Sign(roomID, idB)
	pc2 := PlayerInfo{
		PubKey: idC.PubKeyHex, Name: "Cara", ColorIdx: 2, JoinedWave: 1, Seq: 2,
		Evicted: map[string]int{idB.PubKeyHex: 2},
	}
	pc2.Sign(roomID, idC)
	if !pa2.Verify(roomID) || !pb2.Verify(roomID) || !pc2.Verify(roomID) {
		t.Fatalf("Evicted PlayerInfo signature failed verification")
	}
	part.Players[pa2.PubKey] = pa2
	part.Players[pb2.PubKey] = pb2
	part.Players[pc2.PubKey] = pc2

	activeW2 := part.ActivePlayers(2)
	if len(activeW2) != 2 {
		t.Fatalf("expected 2 active players (A & C) in partition test, got %d", len(activeW2))
	}
	for _, p := range activeW2 {
		if p.PubKey == idB.PubKeyHex {
			t.Fatalf("expected partitioned player Bob to be evicted")
		}
	}

	// 3. 3-player dual crash: A alone evicts both B and C -> both B and C disappear!
	dual := NewRoomState(roomID, 89)
	paDual := PlayerInfo{
		PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 2,
		Evicted: map[string]int{idB.PubKeyHex: 2, idC.PubKeyHex: 2},
	}
	paDual.Sign(roomID, idA)
	dual.Players[paDual.PubKey] = paDual
	dual.Players[idB.PubKeyHex] = PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 1}
	dual.Players[idC.PubKeyHex] = PlayerInfo{PubKey: idC.PubKeyHex, Name: "Cara", ColorIdx: 2, JoinedWave: 1, Seq: 1}
	if active := dual.ActivePlayers(2); len(active) != 1 || active[0].PubKey != idA.PubKeyHex {
		t.Fatalf("expected only Alice after dual crash eviction, got %+v", active)
	}

	// 4. 2-player mutual eviction tie deterministically preserves lowest PubKey (never 0 players).
	tie := NewRoomState(roomID, 90)
	tie.Players[idA.PubKeyHex] = PlayerInfo{
		PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 2,
		Evicted: map[string]int{idB.PubKeyHex: 1},
	}
	tie.Players[idB.PubKeyHex] = PlayerInfo{
		PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 2,
		Evicted: map[string]int{idA.PubKeyHex: 1},
	}
	wantWinner := idA.PubKeyHex
	if idB.PubKeyHex < wantWinner {
		wantWinner = idB.PubKeyHex
	}
	if active := tie.ActivePlayers(1); len(active) != 1 || active[0].PubKey != wantWinner {
		t.Fatalf("expected mutual-eviction tie to keep lowest pubkey %s, got %+v", wantWinner, active)
	}
}

func TestPreviewBuildPathMatchesFullRecompute(t *testing.T) {
	b := NewBoard(42)
	owner := PlayerInfo{PubKey: "p1", Name: "P1", ColorIdx: 0, JoinedWave: 1}
	b.Gold[owner.PubKey] = 1000
	// Build a partial wall column leaving only (2, 7) open.
	for y := 0; y < GridH; y++ {
		if y == 7 {
			continue
		}
		b.ApplyAction(1, owner, Action{Kind: ActionBuild, X: 2, Y: y, Tower: TowerWall})
	}

	// Blocking (2, 7) must fail.
	if ok, path := b.PreviewBuildPath(2, 7); ok || path != nil {
		t.Fatalf("expected sealing last gap (2,7) to fail, got ok=%v pathLen=%d", ok, len(path))
	}

	// Valid tile (5, 6): fast PreviewBuildPath must match cloned RecomputeFlow byte-for-byte.
	ok, gotPath := b.PreviewBuildPath(5, 6)
	clone := b.Clone()
	clone.Cells[6][5] = CellTower
	wantOK := clone.RecomputeFlow()
	if ok != wantOK || mustJSON(t, gotPath) != mustJSON(t, clone.Preview) {
		t.Fatalf("PreviewBuildPath mismatch: got (%v, %v), want (%v, %v)", ok, gotPath, wantOK, clone.Preview)
	}
}

func BenchmarkPreviewBuildPath(b *testing.B) {
	board := NewBoard(42)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		board.PreviewBuildPath(5, 6)
	}
}

func TestReduceRoomStateWithCacheParity(t *testing.T) {
	room := NewRoomState("cache-parity", 77)
	idA := GenerateIdentity()
	room.Players[idA.PubKeyHex] = PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	room.Waves[1] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {
			PubKey: idA.PubKeyHex, Wave: 1, Rev: 1, Ready: true,
			Actions: []Action{
				{Kind: ActionBuild, X: 18, Y: 5, Tower: TowerPulse},
				{Kind: ActionBuild, X: 18, Y: 8, Tower: TowerPulse},
				{Kind: ActionBuild, X: 17, Y: 6, Tower: TowerFrost},
				{Kind: ActionBuild, X: 19, Y: 6, Tower: TowerPulse},
			},
		},
	}

	snap1, cp := ReduceRoomStateWithCache(room, nil)
	if snap1.CurrentWave != 2 || cp == nil || cp.CompletedWave != 1 {
		t.Fatalf("expected wave 2 with checkpoint at wave 1, got wave=%d cp=%+v", snap1.CurrentWave, cp)
	}

	// Build-phase edits on wave 2 should reuse checkpoint at wave 1 and match uncached byte-for-byte.
	room.Waves[2] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {
			PubKey: idA.PubKeyHex, Wave: 2, Rev: 1,
			Actions: []Action{{Kind: ActionBuild, X: 16, Y: 5, Tower: TowerWall}},
		},
	}
	cached2, cp2 := ReduceRoomStateWithCache(room, cp)
	uncached2 := ReduceRoomState(room)
	if !reflect.DeepEqual(cached2, uncached2) {
		t.Fatalf("cached wave 2 snapshot diverged from uncached ReduceRoomState")
	}
	if cp2 != cp {
		t.Fatalf("expected wave 2 build edit to reuse wave 1 checkpoint")
	}

	// Historical mutation on wave 1 must invalidate checkpoint and still match uncached.
	w1 := room.Waves[1][idA.PubKeyHex]
	w1.Rev++
	w1.Actions = append(w1.Actions, Action{Kind: ActionBuild, X: 16, Y: 8, Tower: TowerWall})
	room.Waves[1][idA.PubKeyHex] = w1
	cachedInvalid, _ := ReduceRoomStateWithCache(room, cp2)
	uncachedInvalid := ReduceRoomState(room)
	if !reflect.DeepEqual(cachedInvalid, uncachedInvalid) {
		t.Fatalf("invalidated cache snapshot diverged from uncached ReduceRoomState")
	}
}

func BenchmarkReduceRoomStateBuildEdit(b *testing.B) {
	room := NewRoomState("bench-reduce", 77)
	idA := GenerateIdentity()
	room.Players[idA.PubKeyHex] = PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	room.Waves[1] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {
			PubKey: idA.PubKeyHex, Wave: 1, Rev: 1, Ready: true,
			Actions: []Action{
				{Kind: ActionBuild, X: 18, Y: 5, Tower: TowerPulse},
				{Kind: ActionBuild, X: 18, Y: 8, Tower: TowerPulse},
				{Kind: ActionBuild, X: 17, Y: 6, Tower: TowerFrost},
				{Kind: ActionBuild, X: 19, Y: 6, Tower: TowerPulse},
			},
		},
	}
	room.Waves[2] = map[string]PlayerWavePlan{
		idA.PubKeyHex: {
			PubKey: idA.PubKeyHex, Wave: 2, Rev: 1,
			Actions: []Action{{Kind: ActionBuild, X: 15, Y: 5, Tower: TowerWall}},
		},
	}

	snapCheck, cp := ReduceRoomStateWithCache(room, nil)
	if snapCheck.GameOver || snapCheck.CurrentWave != 2 {
		b.Fatalf("expected wave 2 build phase, got wave=%d gameOver=%v", snapCheck.CurrentWave, snapCheck.GameOver)
	}

	b.Run("Uncached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			ReduceRoomState(room)
		}
	})
	b.Run("Cached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			ReduceRoomStateWithCache(room, cp)
		}
	})
}



