package sim

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
)

type CellKind uint8

const (
	CellEmpty CellKind = iota
	CellRock
	CellSpawn
	CellCore
	CellTower
)

type Tower struct {
	ID         int
	Kind       TowerKind
	Level      int
	HP         int
	MaxHP      int
	Owner      string
	ColorIdx   int
	X          int
	Y          int
	BuiltWave  int
	Cooldown   int
	StunTicks  int // EMP disruption timer from Disruptor/Boss units
	TotalKills int
	TotalDmg   int

	// Purely visual telemetry for turret tracking, recoil & damage flash (never affects sim outcomes).
	AimXFP      int
	AimYFP      int
	HasAim      bool
	FiredTick   int
	LastHitTick int
}

type ConflictNote struct {
	Wave   int
	Owner  string
	Reason string
}

type Board struct {
	Seed       uint64
	Cells      [GridH][GridW]CellKind
	Towers     map[Coord]*Tower
	Gold       map[string]int
	CoreHP       int
	NextID       int
	FlowDist     [GridH][GridW]int
	SmartDist    [GridH][GridW]int // Danger-weighted flow field for smart flanking units
	ThreatMap    [GridH][GridW]int // Per-tile tower danger score
	Preview      []Coord
	FlankPreview []Coord
	Conflicts    []ConflictNote
	TotalKills   map[string]int
	TotalDmg     map[string]int
}

const InfDist = 1 << 20

type xorshift64 struct {
	state uint64
}

func newRNG(seed uint64) *xorshift64 {
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	return &xorshift64{state: seed}
}

func (x *xorshift64) next() uint64 {
	s := x.state
	s ^= s << 13
	s ^= s >> 7
	s ^= s << 17
	x.state = s
	return s
}

func (x *xorshift64) intn(n int) int {
	if n <= 0 {
		return 0
	}
	return int(x.next() % uint64(n))
}

func NewBoard(seed uint64) *Board {
	b := &Board{
		Seed:       seed,
		Towers:     make(map[Coord]*Tower),
		Gold:       make(map[string]int),
		CoreHP:     StartCoreHP,
		NextID:     1,
		TotalKills: make(map[string]int),
		TotalDmg:   make(map[string]int),
	}

	for _, c := range SpawnCoords {
		b.Cells[c.Y][c.X] = CellSpawn
	}
	for _, c := range CoreCoords {
		b.Cells[c.Y][c.X] = CellCore
	}

	// Deterministic seeded rock pillars in columns 3..GridW-4 so every room has a fun natural layout.
	rng := newRNG(seed ^ 0x517cc1b727220a95)
	placed := 0
	for attempts := 0; attempts < 80 && placed < 12; attempts++ {
		x := 3 + rng.intn(GridW-6)
		y := 1 + rng.intn(GridH-2)
		if b.Cells[y][x] != CellEmpty {
			continue
		}
		// Keep a tiny breathing room directly in front of spawn/core corridors.
		if (x <= 2 || x >= GridW-3) && (y >= 5 && y <= 8) {
			continue
		}
		b.Cells[y][x] = CellRock
		if !b.RecomputeFlow() {
			b.Cells[y][x] = CellEmpty
			continue
		}
		placed++
	}
	b.RecomputeFlow()
	return b
}

func (b *Board) Clone() *Board {
	cp := &Board{
		Seed:       b.Seed,
		Cells:      b.Cells,
		Towers:     make(map[Coord]*Tower, len(b.Towers)),
		Gold:       make(map[string]int, len(b.Gold)),
		CoreHP:       b.CoreHP,
		NextID:       b.NextID,
		FlowDist:     b.FlowDist,
		SmartDist:    b.SmartDist,
		ThreatMap:    b.ThreatMap,
		Preview:      append([]Coord(nil), b.Preview...),
		FlankPreview: append([]Coord(nil), b.FlankPreview...),
		Conflicts:    append([]ConflictNote(nil), b.Conflicts...),
		TotalKills: make(map[string]int, len(b.TotalKills)),
		TotalDmg:   make(map[string]int, len(b.TotalDmg)),
	}
	for c, t := range b.Towers {
		tc := *t
		cp.Towers[c] = &tc
	}
	for k, v := range b.Gold {
		cp.Gold[k] = v
	}
	for k, v := range b.TotalKills {
		cp.TotalKills[k] = v
	}
	for k, v := range b.TotalDmg {
		cp.TotalDmg[k] = v
	}
	return cp
}

func InBounds(x, y int) bool {
	return x >= 0 && x < GridW && y >= 0 && y < GridH
}

func (b *Board) IsWalkable(x, y int) bool {
	if !InBounds(x, y) {
		return false
	}
	c := b.Cells[y][x]
	return c == CellEmpty || c == CellSpawn || c == CellCore
}

var cardinalDirs = []Coord{
	{X: 1, Y: 0},  // Right (preferred toward core)
	{X: 0, Y: 1},  // Down
	{X: 0, Y: -1}, // Up
	{X: -1, Y: 0}, // Left
}

// RecomputeFlow runs deterministic multi-source BFS from the Core to compute
// enemy flow distances and the preview shortest path. Returns true if all spawns can reach core.
func (b *Board) RecomputeFlow() bool {
	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			b.FlowDist[y][x] = InfDist
		}
	}

	queue := make([]Coord, 0, GridW*GridH)
	for _, c := range CoreCoords {
		b.FlowDist[c.Y][c.X] = 0
		queue = append(queue, c)
	}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		nextDist := b.FlowDist[cur.Y][cur.X] + 1
		for _, d := range cardinalDirs {
			nx, ny := cur.X+d.X, cur.Y+d.Y
			if !b.IsWalkable(nx, ny) {
				continue
			}
			if b.FlowDist[ny][nx] > nextDist {
				b.FlowDist[ny][nx] = nextDist
				queue = append(queue, Coord{X: nx, Y: ny})
			}
		}
	}

	for _, sc := range SpawnCoords {
		if b.FlowDist[sc.Y][sc.X] >= InfDist {
			b.Preview = nil
			return false
		}
	}

	b.Preview = b.TracePath(SpawnCoords[0])
	b.RecomputeSmartFlow()
	return true
}

// RecomputeSmartFlow computes a deterministic danger-weighted flow field (integer Dijkstra/SPFA)
// so intelligent Flanker units (Runners & Disruptors) route around heavy killboxes when a safer
// path exists!
func (b *Board) RecomputeSmartFlow() {
	for y := 0; y < GridH; y++ {
		for x := 0; x < GridW; x++ {
			b.ThreatMap[y][x] = 0
			b.SmartDist[y][x] = InfDist
		}
	}

	// Accumulate integer threat score on every walkable tile from all combat towers.
	for _, t := range b.Towers {
		if t.Kind == TowerWall {
			continue
		}
		spec := TowerSpecs[t.Kind]
		if spec.RangeFP <= 0 {
			continue
		}
		tx := t.X*FP + FP/2
		ty := t.Y*FP + FP/2
		rangeSq := int64(spec.RangeFP) * int64(spec.RangeFP)

		weight := 4 + (t.Level-1)*3
		switch t.Kind {
		case TowerFrost:
			weight = 11 + (t.Level-1)*4 // Flankers strongly try to dodge cryo traps!
		case TowerMortar:
			weight = 9 + (t.Level-1)*4
		case TowerPulse:
			weight = 6 + (t.Level-1)*3
		case TowerSniper:
			weight = 3 + (t.Level-1)*2
		}

		radTiles := spec.RangeFP/FP + 1
		minY := t.Y - radTiles
		if minY < 0 {
			minY = 0
		}
		maxY := t.Y + radTiles
		if maxY >= GridH {
			maxY = GridH - 1
		}
		minX := t.X - radTiles
		if minX < 0 {
			minX = 0
		}
		maxX := t.X + radTiles
		if maxX >= GridW {
			maxX = GridW - 1
		}
		for y := minY; y <= maxY; y++ {
			for x := minX; x <= maxX; x++ {
				if !b.IsWalkable(x, y) {
					continue
				}
				cx := x*FP + FP/2
				cy := y*FP + FP/2
				if distSq(tx, ty, cx, cy) <= rangeSq {
					b.ThreatMap[y][x] += weight
				}
			}
		}
	}

	// Deterministic queue-based shortest path (SPFA) from Core with step cost = 10 + ThreatMap[y][x].
	queue := make([]Coord, 0, GridW*GridH*2)
	inQueue := [GridH][GridW]bool{}
	for _, c := range CoreCoords {
		b.SmartDist[c.Y][c.X] = 0
		queue = append(queue, c)
		inQueue[c.Y][c.X] = true
	}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		inQueue[cur.Y][cur.X] = false
		curCost := b.SmartDist[cur.Y][cur.X]

		for _, d := range cardinalDirs {
			nx, ny := cur.X+d.X, cur.Y+d.Y
			if !b.IsWalkable(nx, ny) {
				continue
			}
			// Base step cost = 10, plus tile danger (capped so flankers don't wander endlessly)
			threat := b.ThreatMap[ny][nx]
			if threat > 38 {
				threat = 38
			}
			cand := curCost + 10 + threat
			if cand < b.SmartDist[ny][nx] {
				b.SmartDist[ny][nx] = cand
				if !inQueue[ny][nx] {
					inQueue[ny][nx] = true
					queue = append(queue, Coord{X: nx, Y: ny})
				}
			}
		}
	}

	b.FlankPreview = b.TraceSmartPath(SpawnCoords[1])
}

func (b *Board) TraceSmartPath(start Coord) []Coord {
	if !InBounds(start.X, start.Y) || b.SmartDist[start.Y][start.X] >= InfDist {
		return nil
	}
	path := make([]Coord, 0, 64)
	cur := start
	path = append(path, cur)
	for step := 0; step < GridW*GridH && b.SmartDist[cur.Y][cur.X] > 0; step++ {
		best := cur
		bestD := b.SmartDist[cur.Y][cur.X]
		for _, d := range cardinalDirs {
			nx, ny := cur.X+d.X, cur.Y+d.Y
			if InBounds(nx, ny) && b.SmartDist[ny][nx] < bestD {
				bestD = b.SmartDist[ny][nx]
				best = Coord{X: nx, Y: ny}
			}
		}
		if best == cur {
			break
		}
		cur = best
		path = append(path, cur)
	}
	return path
}

func (b *Board) TracePath(start Coord) []Coord {
	if !InBounds(start.X, start.Y) || b.FlowDist[start.Y][start.X] >= InfDist {
		return nil
	}
	path := make([]Coord, 0, b.FlowDist[start.Y][start.X]+1)
	cur := start
	path = append(path, cur)
	for step := 0; step < GridW*GridH && b.FlowDist[cur.Y][cur.X] > 0; step++ {
		best := cur
		bestD := b.FlowDist[cur.Y][cur.X]
		for _, d := range cardinalDirs {
			nx, ny := cur.X+d.X, cur.Y+d.Y
			if InBounds(nx, ny) && b.FlowDist[ny][nx] < bestD {
				bestD = b.FlowDist[ny][nx]
				best = Coord{X: nx, Y: ny}
			}
		}
		if best == cur {
			break
		}
		cur = best
		path = append(path, cur)
	}
	return path
}

// PreviewBuildPath returns (canPlace, hypotheticalPath) if a structure were placed at (x, y).
// Uses a stack-allocated BFS without cloning the board or recomputing smart-flow fields.
func (b *Board) PreviewBuildPath(x, y int) (bool, []Coord) {
	if !InBounds(x, y) || b.Cells[y][x] != CellEmpty {
		return false, b.Preview
	}

	var dist [GridH][GridW]int
	for ry := 0; ry < GridH; ry++ {
		for rx := 0; rx < GridW; rx++ {
			dist[ry][rx] = InfDist
		}
	}

	var queue [GridW * GridH]Coord
	tail := 0
	for _, c := range CoreCoords {
		dist[c.Y][c.X] = 0
		queue[tail] = c
		tail++
	}

	for head := 0; head < tail; head++ {
		cur := queue[head]
		nextDist := dist[cur.Y][cur.X] + 1
		for _, d := range cardinalDirs {
			nx, ny := cur.X+d.X, cur.Y+d.Y
			if (nx == x && ny == y) || !b.IsWalkable(nx, ny) {
				continue
			}
			if dist[ny][nx] > nextDist {
				dist[ny][nx] = nextDist
				queue[tail] = Coord{X: nx, Y: ny}
				tail++
			}
		}
	}

	for _, sc := range SpawnCoords {
		if dist[sc.Y][sc.X] >= InfDist {
			return false, nil
		}
	}

	start := SpawnCoords[0]
	path := make([]Coord, 0, dist[start.Y][start.X]+1)
	cur := start
	path = append(path, cur)
	for step := 0; step < GridW*GridH && dist[cur.Y][cur.X] > 0; step++ {
		best := cur
		bestD := dist[cur.Y][cur.X]
		for _, d := range cardinalDirs {
			nx, ny := cur.X+d.X, cur.Y+d.Y
			if InBounds(nx, ny) && dist[ny][nx] < bestD {
				bestD = dist[ny][nx]
				best = Coord{X: nx, Y: ny}
			}
		}
		if best == cur {
			break
		}
		cur = best
		path = append(path, cur)
	}
	return true, path
}

// ApplyAction validates and applies one player action to the board deterministically.
// Returns (applied, failReason). If not applied, gold is untouched (automatic refund!).
func (b *Board) ApplyAction(wave int, owner PlayerInfo, act Action) (bool, string) {
	if !InBounds(act.X, act.Y) {
		return false, "out of bounds"
	}
	coord := Coord{X: act.X, Y: act.Y}

	switch act.Kind {
	case ActionBuild:
		spec, ok := TowerSpecs[act.Tower]
		if !ok {
			return false, "unknown tower"
		}
		if b.Cells[act.Y][act.X] != CellEmpty {
			return false, "tile occupied"
		}
		if b.Gold[owner.PubKey] < spec.BaseCost {
			return false, "not enough gold"
		}
		b.Cells[act.Y][act.X] = CellTower
		if !b.RecomputeFlow() {
			b.Cells[act.Y][act.X] = CellEmpty
			b.RecomputeFlow()
			return false, "would seal enemy path"
		}
		b.Gold[owner.PubKey] -= spec.BaseCost
		maxHP := TowerMaxHP(act.Tower, 1)
		b.Towers[coord] = &Tower{
			ID:        b.NextID,
			Kind:      act.Tower,
			Level:     1,
			HP:        maxHP,
			MaxHP:     maxHP,
			Owner:     owner.PubKey,
			ColorIdx:  owner.ColorIdx,
			X:         act.X,
			Y:         act.Y,
			BuiltWave: wave,
		}
		b.NextID++
		b.RecomputeSmartFlow()
		return true, ""

	case ActionUpgrade:
		t, ok := b.Towers[coord]
		if !ok {
			return false, "no tower here"
		}
		if t.Owner != owner.PubKey {
			return false, "not your tower"
		}
		cost := UpgradeCost(t.Kind, t.Level)
		if cost <= 0 {
			return false, "already max level"
		}
		if b.Gold[owner.PubKey] < cost {
			return false, "not enough gold"
		}
		b.Gold[owner.PubKey] -= cost
		oldMax := t.MaxHP
		t.Level++
		t.MaxHP = TowerMaxHP(t.Kind, t.Level)
		t.HP += t.MaxHP - oldMax
		if t.HP > t.MaxHP {
			t.HP = t.MaxHP
		}
		b.RecomputeSmartFlow()
		return true, ""

	case ActionRepair:
		t, ok := b.Towers[coord]
		if !ok {
			return false, "no tower here"
		}
		if t.HP >= t.MaxHP {
			return false, "already at full HP"
		}
		cost := RepairCost(t.Kind, t.Level)
		if b.Gold[owner.PubKey] < cost {
			return false, "not enough gold"
		}
		// Co-op friendly: any teammate can repair a damaged unit to 100% HP!
		b.Gold[owner.PubKey] -= cost
		t.HP = t.MaxHP
		return true, ""

	case ActionSell:
		t, ok := b.Towers[coord]
		if !ok {
			return false, "no tower here"
		}
		if t.Owner != owner.PubKey {
			return false, "not your tower"
		}
		invested := TotalInvested(t.Kind, t.Level)
		refund := (invested * 3) / 4
		if t.BuiltWave == wave {
			refund = invested // 100% refund during same build phase
		}
		b.Gold[owner.PubKey] += refund
		delete(b.Towers, coord)
		b.Cells[act.Y][act.X] = CellEmpty
		b.RecomputeFlow()
		return true, ""

	default:
		return false, "unknown action"
	}
}

// WorldSnapshot is the deterministic materialized state derived from a RoomState.
type WorldSnapshot struct {
	CurrentWave       int
	GameOver          bool
	BuildBoard        *Board         // Board for CurrentWave (including current draft placements!)
	LastWaveBoardPre  *Board         // Snapshot right before LastCompletedWave ran (for instant replay!)
	LastWavePlayers   int            // Active player count when LastCompletedWave ran (for exact replay!)
	LastCompletedWave int            // 0 if no wave has launched yet
	LastOutcome       *WaveOutcome   // Outcome of LastCompletedWave
	AllOutcomes       []*WaveOutcome // Outcomes for waves 1..LastCompletedWave
	ActivePings       map[string]MapPing
	ActivePlayers     []PlayerInfo // Cached ActivePlayers(CurrentWave) for zero-alloc rendering
	DamagedTowers     int          // Cached count of damaged towers on BuildBoard
	LaunchStatus      WaveLaunchStatus
}

// WaveCheckpoint caches the deterministic board state right after CompletedWave so
// build-phase edits on wave W+1 don't re-simulate waves 1..W on every click.
type WaveCheckpoint struct {
	CompletedWave    int
	HistoryDigest    [32]byte
	BoardAfter       *Board
	LastWaveBoardPre *Board
	LastWavePlayers  int
	LastOutcome      *WaveOutcome
	AllOutcomes      []*WaveOutcome
}

func waveHistoryDigest(room *RoomState, uptoWave int) [32]byte {
	h := sha256.New()
	var buf [8]byte
	writeU64 := func(v uint64) {
		binary.LittleEndian.PutUint64(buf[:], v)
		_, _ = h.Write(buf[:])
	}
	writeStr := func(s string) {
		writeU64(uint64(len(s)))
		_, _ = h.Write([]byte(s))
	}

	writeStr(room.RoomID)
	writeU64(room.Epoch)
	writeU64(room.Seed)
	writeU64(uint64(room.MaxPlayers))
	writeU64(uint64(uptoWave))

	leftAt := room.EffectiveLeftWaves()
	pks := sortedPlayerKeys(room.Players)
	for _, pk := range pks {
		p := room.Players[pk]
		if p.JoinedWave > uptoWave {
			continue
		}
		writeStr(pk)
		writeU64(uint64(p.ColorIdx))
		writeU64(uint64(p.JoinedWave))
		lw := leftAt[pk]
		if lw > uptoWave {
			lw = 0
		}
		writeU64(uint64(lw))
	}

	for w := 1; w <= uptoWave; w++ {
		writeU64(uint64(w))
		wm := room.Waves[w]
		if len(wm) == 0 {
			writeU64(0)
			continue
		}
		wpKeys := make([]string, 0, len(wm))
		for pk := range wm {
			wpKeys = append(wpKeys, pk)
		}
		sort.Strings(wpKeys)
		writeU64(uint64(len(wpKeys)))
		for _, pk := range wpKeys {
			plan := wm[pk]
			writeStr(pk)
			writeU64(plan.Rev)
			if plan.Ready {
				writeU64(1)
			} else {
				writeU64(0)
			}
			if plan.ForceLaunch {
				writeU64(1)
			} else {
				writeU64(0)
			}
			writeU64(uint64(len(plan.Actions)))
			for _, a := range plan.Actions {
				writeStr(string(a.Kind))
				writeU64(uint64(a.X))
				writeU64(uint64(a.Y))
				writeStr(string(a.Tower))
			}
		}
	}

	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// ReduceRoomState deterministically replays the CRDT RoomState from Wave 1 up to the active build wave.
func ReduceRoomState(room *RoomState) *WorldSnapshot {
	snap, _ := ReduceRoomStateWithCache(room, nil)
	return snap
}

// ReduceRoomStateWithCache produces the exact same WorldSnapshot as ReduceRoomState while
// reusing a validated post-wave checkpoint when earlier waves haven't changed.
func ReduceRoomStateWithCache(room *RoomState, cp *WaveCheckpoint) (*WorldSnapshot, *WaveCheckpoint) {
	board := NewBoard(room.Seed)
	snap := &WorldSnapshot{
		CurrentWave: 1,
		ActivePings: make(map[string]MapPing),
	}
	startWave := 1
	nextCP := cp

	if cp != nil && cp.CompletedWave > 0 && cp.BoardAfter != nil &&
		waveHistoryDigest(room, cp.CompletedWave) == cp.HistoryDigest {
		board = cp.BoardAfter.Clone()
		snap.LastWaveBoardPre = cp.LastWaveBoardPre
		snap.LastWavePlayers = cp.LastWavePlayers
		snap.LastCompletedWave = cp.CompletedWave
		snap.LastOutcome = cp.LastOutcome
		snap.AllOutcomes = append([]*WaveOutcome(nil), cp.AllOutcomes...)
		startWave = cp.CompletedWave + 1
	} else {
		nextCP = nil
	}

	// Ensure wave-1 players have starting gold.
	ensurePlayerGold := func(wave int) {
		for _, p := range room.ActivePlayers(wave) {
			if _, exists := board.Gold[p.PubKey]; !exists {
				// Catch-up gold if a friend drops in on a later wave!
				board.Gold[p.PubKey] = StartGold + (wave-1)*64
			}
		}
	}

	applyWavePlans := func(wave int) {
		wm := room.Waves[wave]
		active := room.ActivePlayers(wave)
		// Canonical deterministic order: sorted by PubKey!
		sort.Slice(active, func(i, j int) bool {
			return active[i].PubKey < active[j].PubKey
		})
		for _, p := range active {
			plan, ok := wm[p.PubKey]
			if !ok {
				continue
			}
			for _, act := range plan.Actions {
				if ok, reason := board.ApplyAction(wave, p, act); !ok {
					board.Conflicts = append(board.Conflicts, ConflictNote{
						Wave:   wave,
						Owner:  p.PubKey,
						Reason: fmt.Sprintf("W%d %s (%d,%d): %s", wave, act.Kind, act.X, act.Y, reason),
					})
				}
			}
		}
	}

	finalizeSnap := func() {
		snap.ActivePlayers = room.ActivePlayers(snap.CurrentWave)
		damaged := 0
		if snap.BuildBoard != nil {
			for _, t := range snap.BuildBoard.Towers {
				if t.HP < t.MaxHP {
					damaged++
				}
			}
		}
		snap.DamagedTowers = damaged
	}

	const maxSafeWaves = 200
	for wave := startWave; wave <= maxSafeWaves; wave++ {
		ensurePlayerGold(wave)
		applyWavePlans(wave)

		launch := room.WaveLaunchInfo(wave)
		if !launch.Launched {
			snap.CurrentWave = wave
			snap.BuildBoard = board
			snap.LaunchStatus = launch
			// Collect active pings from current wave
			if wm := room.Waves[wave]; wm != nil {
				for pk, plan := range wm {
					if plan.Ping != nil && plan.Ping.Text != "" {
						snap.ActivePings[pk] = *plan.Ping
					}
				}
			}
			finalizeSnap()
			return snap, nextCP
		}

		// Save pre-wave snapshot for replay, then run deterministic wave simulation!
		activeCount := len(room.ActivePlayers(wave))
		if activeCount < 1 {
			activeCount = 1
		}
		preBoard := board.Clone()
		runner := NewWaveRunner(board, wave, room.Seed, activeCount)
		outcome := runner.RunToEnd()

		snap.LastWaveBoardPre = preBoard
		snap.LastWavePlayers = activeCount
		snap.LastCompletedWave = wave
		snap.LastOutcome = outcome
		snap.AllOutcomes = append(snap.AllOutcomes, outcome)

		// Apply outcome to persistent board (including surviving tower HP & destroyed towers!)
		board.CoreHP = outcome.CoreHPAfter
		for pk, st := range outcome.PlayerStats {
			board.TotalKills[pk] += st.Kills
			board.TotalDmg[pk] += st.Damage
		}
		anyDestroyed := false
		for coord, t := range board.Towers {
			if rt, ok := runner.Board.Towers[coord]; ok && rt.HP > 0 {
				t.HP = rt.HP
				t.TotalKills = rt.TotalKills
				t.TotalDmg = rt.TotalDmg
			} else {
				delete(board.Towers, coord)
				board.Cells[coord.Y][coord.X] = CellEmpty
				anyDestroyed = true
			}
		}
		if anyDestroyed {
			board.RecomputeFlow()
		}

		if !outcome.Survived {
			snap.CurrentWave = wave
			snap.GameOver = true
			snap.BuildBoard = board
			snap.LaunchStatus = launch
			finalizeSnap()
			return snap, nextCP
		}

		// Balanced co-op wave income (+15% credits boost so repairs & upgrades feel snappy)
		scaledBounty := (outcome.SharedBounty * 115) / (100 + (activeCount-1)*36)
		waveIncome := 60 + wave*12 + scaledBounty
		for _, p := range room.ActivePlayers(wave) {
			board.Gold[p.PubKey] += waveIncome
		}

		nextCP = &WaveCheckpoint{
			CompletedWave:    wave,
			HistoryDigest:    waveHistoryDigest(room, wave),
			BoardAfter:       board.Clone(),
			LastWaveBoardPre: preBoard,
			LastWavePlayers:  activeCount,
			LastOutcome:      outcome,
			AllOutcomes:      append([]*WaveOutcome(nil), snap.AllOutcomes...),
		}
	}

	snap.BuildBoard = board
	finalizeSnap()
	return snap, nextCP
}
