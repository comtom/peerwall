package sim

import (
	"fmt"
	"sort"
)

type Enemy struct {
	ID          int
	Kind        EnemyKind
	PrevXFP     int
	PrevYFP     int
	XFP         int // fixed-point position (tile center = x*FP + FP/2)
	YFP         int
	HP          int
	MaxHP       int
	ShieldHP    int // Kinetic barrier absorbed before HP (Brutes & Bosses)
	SpeedFP     int
	Armor       int
	Bounty      int
	CoreDamage  int
	Flanker     bool
	SlowResist  int
	SlowPct     int
	SlowTicks   int
	EMPCooldown int
	AttackCD    int
	Enraged     bool
	Alive       bool
	Reached     bool
	SpawnTick   int
	SpawnIdx    int
	LastHitTick int
}

type Projectile struct {
	ID          int
	Kind        TowerKind
	Owner       string
	ColorIdx    int
	FromXFP     int
	FromYFP     int
	PrevXFP     int
	PrevYFP     int
	XFP         int
	YFP         int
	TargetID    int
	TargetX     int
	TargetY     int
	SpeedFP     int
	TotalDistFP int
	Damage      int
	SplashFP    int
	Pierce      bool
	TTL         int
}

type VisualEffect struct {
	Kind     string // "frost_ring", "mortar_boom", "sniper_beam", "pulse_hit", "core_hit", "emp_pulse", "emp_arc"
	XFP      int
	YFP      int
	X2FP     int
	Y2FP     int
	RadiusFP int
	ColorIdx int
	Ticks    int
	MaxTicks int
}

type SimEventKind string

const (
	EventTowerFire SimEventKind = "tower_fire"
	EventHit       SimEventKind = "hit"
	EventKill      SimEventKind = "kill"
	EventExplosion SimEventKind = "explosion"
	EventFrost        SimEventKind = "frost"
	EventEMP          SimEventKind = "emp"
	EventTowerHit     SimEventKind = "tower_hit"
	EventTowerDestroy SimEventKind = "tower_destroy"
	EventCoreHit      SimEventKind = "core_hit"
)

type SimEvent struct {
	Kind      SimEventKind
	TowerKind TowerKind
	EnemyKind EnemyKind
	XFP       int
	YFP       int
	X2FP      int
	Y2FP      int
	RadiusFP  int
	ColorIdx  int
	Amount    int
	Bounty    int
}

type PlayerWaveStat struct {
	Kills  int
	Damage int
}

type WaveOutcome struct {
	Wave         int
	PlayerCount  int
	Survived     bool
	CoreHPBefore int
	CoreHPAfter  int
	TotalEnemies int
	KilledCount  int
	LeakedCount  int
	TowersLost   int
	SharedBounty int
	DurationTick int
	PlayerStats  map[string]PlayerWaveStat
}

type spawnEntry struct {
	tick     int
	kind     EnemyKind
	spawnIdx int
	hpScale  int // percentage (100 = 1.0x)
}

type WaveRunner struct {
	Wave        int
	PlayerCount int
	Seed        uint64
	Board       *Board
	Tick        int
	Done        bool
	CoreHPStart int
	CoreHP      int

	Schedule    []spawnEntry
	NextSpawn   int
	NextEnemyID int
	NextProjID  int

	Enemies     []*Enemy
	Projectiles []*Projectile
	Effects     []VisualEffect
	StepEvents  []SimEvent

	Stats        map[string]PlayerWaveStat
	KilledCount  int
	LeakedCount  int
	TowersLost   int
	SharedBounty int
	SortedTowers []*Tower
}

// PlayerDifficultyPct returns the HP scaling percentage for active player count:
// 1P=100%, 2P=144%, 3P=188%, 4P=232%, 5P=276% (combined with extra enemies -> ~6.5x total EHP at 5P!).
func PlayerDifficultyPct(playerCount int) int {
	if playerCount < 1 {
		playerCount = 1
	}
	return 100 + (playerCount-1)*44
}

// IsBossWave reports whether a wave deploys a Dreadnought Boss (Waves 4, 7, 10, ...).
func IsBossWave(wave int) bool {
	return wave >= 4 && (wave-4)%3 == 0
}

// WaveIntel summarizes the upcoming wave's threat profile for the HUD.
func WaveIntel(wave, playerCount int) string {
	mult := float64(PlayerDifficultyPct(playerCount)) / 100.0
	tag := "Swarms + Flankers"
	switch {
	case IsBossWave(wave):
		tag = "BOSS + EMP + Escorts!"
	case wave >= 3:
		tag = "EMP + Brutes + Flankers"
	case wave == 2:
		tag = "Brutes + Flankers"
	}
	return fmt.Sprintf("THREAT %.2fx (%dP): %s", mult, maxInt(1, playerCount), tag)
}

func buildWaveSchedule(wave int, seed uint64, playerCount int) []spawnEntry {
	if playerCount < 1 {
		playerCount = 1
	}
	rng := newRNG(seed ^ uint64(wave)*0x9e3779b97f4a7c15 ^ uint64(playerCount)*0xbf58476d1ce4e5b9)

	// Steep wave escalation multiplied by player-count difficulty!
	waveHP := 100 + (wave-1)*32 + (wave-1)*(wave-1)*5
	playerHP := PlayerDifficultyPct(playerCount)
	hpScale := (waveHP * playerHP) / 100

	var entries []spawnEntry
	t := 8

	// More players = denser, faster multi-lane pincer waves!
	count := 10 + wave*4 + (playerCount-1)*3
	if count > 68 {
		count = 68
	}

	// Tighten spawn spacing as players and waves increase
	tempoScale := 100 - (playerCount-1)*9 - minInt(wave*2, 18)
	if tempoScale < 52 {
		tempoScale = 52
	}

	for i := 0; i < count; i++ {
		var kind EnemyKind
		r := rng.intn(100)
		switch {
		case wave == 1:
			if r < 45 {
				kind = EnemySwarm
			} else {
				kind = EnemyRunner // Flankers right on Wave 1!
			}
		case wave == 2:
			if r < 34 {
				kind = EnemySwarm
			} else if r < 72 {
				kind = EnemyRunner
			} else {
				kind = EnemyBrute
			}
		default:
			if r < 28 {
				kind = EnemySwarm
			} else if r < 56 {
				kind = EnemyRunner
			} else if r < 80 {
				kind = EnemyBrute
			} else {
				kind = EnemyDisruptor // EMP jammers from Wave 3+!
			}
		}

		// Guarantee at least 1 Disruptor early on Wave 3+ (and 2+ with multiple players)
		if wave >= 3 && (i == 4 || (playerCount >= 2 && i == count/2)) {
			kind = EnemyDisruptor
		}
		// Guarantee Brutes leading the pack on Wave 2+
		if wave >= 2 && i == 2 {
			kind = EnemyBrute
		}

		gap := 15
		switch kind {
		case EnemySwarm:
			gap = 8
		case EnemyRunner:
			gap = 12
		case EnemyBrute:
			gap = 20
		case EnemyDisruptor:
			gap = 22
		}
		gap = (gap * tempoScale) / 100
		if gap < 5 {
			gap = 5
		}

		// Pincer double-spawns on every 5th enemy when 2+ players are connected!
		spawnTick := t
		if playerCount >= 2 && i > 0 && i%5 == 0 {
			spawnTick = maxInt(8, t-gap+2)
		}

		entries = append(entries, spawnEntry{
			tick:     spawnTick,
			kind:     kind,
			spawnIdx: i % len(SpawnCoords),
			hpScale:  hpScale,
		})
		t += gap
	}

	// Dreadnought Bosses on Waves 4, 7, 10... (extra boss at high player counts on late waves!)
	if IsBossWave(wave) {
		bosses := 1 + (wave-4)/6
		if playerCount >= 4 && wave >= 7 {
			bosses++
		}
		for b := 0; b < bosses; b++ {
			entries = append(entries, spawnEntry{
				tick:     t + 20 + b*48,
				kind:     EnemyBoss,
				spawnIdx: b % len(SpawnCoords),
				hpScale:  hpScale,
			})
			// Escort Disruptor right behind the boss on 2P+!
			if playerCount >= 2 {
				entries = append(entries, spawnEntry{
					tick:     t + 30 + b*48,
					kind:     EnemyDisruptor,
					spawnIdx: (b + 1) % len(SpawnCoords),
					hpScale:  hpScale,
				})
			}
		}
	}

	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].tick < entries[j].tick
	})
	return entries
}

func NewWaveRunner(board *Board, wave int, seed uint64, playerCount int) *WaveRunner {
	if playerCount < 1 {
		playerCount = 1
	}
	b := board.Clone()
	b.RecomputeFlow()

	towers := make([]*Tower, 0, len(b.Towers))
	for _, t := range b.Towers {
		t.Cooldown = 0
		t.StunTicks = 0
		towers = append(towers, t)
	}
	sort.Slice(towers, func(i, j int) bool {
		if towers[i].Y != towers[j].Y {
			return towers[i].Y < towers[j].Y
		}
		return towers[i].X < towers[j].X
	})

	return &WaveRunner{
		Wave:         wave,
		PlayerCount:  playerCount,
		Seed:         seed,
		Board:        b,
		CoreHPStart:  b.CoreHP,
		CoreHP:       b.CoreHP,
		Schedule:     buildWaveSchedule(wave, seed, playerCount),
		NextEnemyID:  1,
		NextProjID:   1,
		Stats:        make(map[string]PlayerWaveStat),
		SortedTowers: towers,
	}
}

func (wr *WaveRunner) RunToEnd() *WaveOutcome {
	for !wr.Done && wr.Tick < 18000 {
		wr.Step()
	}
	return wr.Outcome()
}

func (wr *WaveRunner) Outcome() *WaveOutcome {
	stats := make(map[string]PlayerWaveStat, len(wr.Stats))
	for k, v := range wr.Stats {
		stats[k] = v
	}
	return &WaveOutcome{
		Wave:         wr.Wave,
		PlayerCount:  wr.PlayerCount,
		Survived:     wr.CoreHP > 0,
		CoreHPBefore: wr.CoreHPStart,
		CoreHPAfter:  wr.CoreHP,
		TotalEnemies: len(wr.Enemies),
		KilledCount:  wr.KilledCount,
		LeakedCount:  wr.LeakedCount,
		TowersLost:   wr.TowersLost,
		SharedBounty: wr.SharedBounty,
		DurationTick: wr.Tick,
		PlayerStats:  stats,
	}
}

func (wr *WaveRunner) spawnEnemy(kind EnemyKind, xfp, yfp, hpScale, spawnIdx int) {
	spec := EnemySpecs[kind]
	hp := (spec.BaseHP * hpScale) / 100
	if hp < 1 {
		hp = 1
	}
	shield := 0
	if kind == EnemyBrute {
		shield = hp / 5
	} else if kind == EnemyBoss {
		shield = hp / 4
	}
	empCD := 0
	if spec.EMPCooldown > 0 {
		empCD = spec.EMPCooldown / 2 // Fires first EMP fairly soon after entering tower range!
	}
	atkCD := 0
	if spec.AttackCooldown > 0 {
		atkCD = spec.AttackCooldown / 3
	}
	wr.Enemies = append(wr.Enemies, &Enemy{
		ID:          wr.NextEnemyID,
		Kind:        kind,
		PrevXFP:     xfp,
		PrevYFP:     yfp,
		XFP:         xfp,
		YFP:         yfp,
		HP:          hp,
		MaxHP:       hp,
		ShieldHP:    shield,
		SpeedFP:     spec.SpeedFP,
		Armor:       spec.Armor,
		Bounty:      spec.Bounty,
		CoreDamage:  spec.CoreDamage,
		Flanker:     spec.Flanker,
		SlowResist:  spec.SlowResist,
		EMPCooldown: empCD,
		AttackCD:    atkCD,
		Alive:       true,
		SpawnTick:   wr.Tick,
		SpawnIdx:    spawnIdx,
	})
	wr.NextEnemyID++
}

func (wr *WaveRunner) Step() {
	if wr.Done {
		return
	}
	wr.StepEvents = wr.StepEvents[:0]
	wr.Tick++

	// 1. Spawn scheduled enemies
	for wr.NextSpawn < len(wr.Schedule) && wr.Schedule[wr.NextSpawn].tick <= wr.Tick {
		se := wr.Schedule[wr.NextSpawn]
		wr.NextSpawn++
		sc := SpawnCoords[se.spawnIdx%len(SpawnCoords)]
		wr.spawnEnemy(se.kind, sc.X*FP+FP/2, sc.Y*FP+FP/2, se.hpScale, se.spawnIdx)
	}

	// 2. Move alive enemies & trigger smart unit abilities (EMP pulses, Brute shields, Boss rage)
	enemyCount := len(wr.Enemies)
	for i := 0; i < enemyCount; i++ {
		e := wr.Enemies[i]
		if !e.Alive {
			continue
		}
		e.PrevXFP = e.XFP
		e.PrevYFP = e.YFP

		if e.SlowTicks > 0 {
			e.SlowTicks--
			if e.SlowTicks == 0 {
				e.SlowPct = 0
			}
		}

		// Compute effective speed with Frost slow & SlowResist + undamaged Runner sprint!
		spd := e.SpeedFP
		if e.Kind == EnemyRunner && e.HP == e.MaxHP {
			spd = (spd * 114) / 100 // Undamaged flankers sprint!
		}
		if e.SlowPct > 0 {
			effSlow := (e.SlowPct * (100 - e.SlowResist)) / 100
			spd = (spd * (100 - effSlow)) / 100
			if spd < 16 {
				spd = 16
			}
		}

		wr.moveEnemy(e, spd)
		if !e.Alive {
			continue
		}

		// Smart ability 1: Disruptor & Boss EMP Jamming Pulse
		spec := EnemySpecs[e.Kind]
		if spec.EMPRangeFP > 0 {
			if e.EMPCooldown > 0 {
				e.EMPCooldown--
			} else if wr.triggerEMP(e, spec) {
				e.EMPCooldown = spec.EMPCooldown
			}
		}

		// Enemy counter-attack: damage nearby player towers & walls!
		if spec.AttackDmg > 0 {
			if e.AttackCD > 0 {
				e.AttackCD--
			} else if wr.enemyAttackTower(e, spec) {
				e.AttackCD = spec.AttackCooldown
			}
		}

		// Smart ability 2: Brute periodic kinetic shield recharge (every 150 ticks if out of combat)
		if e.Kind == EnemyBrute && (wr.Tick-e.SpawnTick)%150 == 0 && e.ShieldHP < e.MaxHP/6 {
			e.ShieldHP = e.MaxHP / 6
		}

		// Smart ability 3: Boss regeneration when neglected + 50% HP Rage Escort Spawn!
		if e.Kind == EnemyBoss {
			if wr.Tick-e.LastHitTick > 24 && wr.Tick%30 == 0 && e.HP < e.MaxHP {
				regen := maxInt(6, e.MaxHP/60)
				e.HP = minInt(e.MaxHP, e.HP+regen)
			}
			if !e.Enraged && e.HP*2 <= e.MaxHP {
				e.Enraged = true
				e.SpeedFP = (e.SpeedFP * 125) / 100
				wr.triggerEMP(e, spec)
				// Deploy Swarm escorts right out of the Dreadnought!
				escorts := 2 + wr.PlayerCount/2
				hpScale := (100 + (wr.Wave-1)*24) * PlayerDifficultyPct(wr.PlayerCount) / 100
				for k := 0; k < escorts; k++ {
					wr.spawnEnemy(EnemySwarm, e.XFP, e.YFP, hpScale, e.SpawnIdx)
				}
			}
		}
	}

	// 3. Towers recover from EMP stun, acquire targets & fire
	for _, t := range wr.SortedTowers {
		if t.HP <= 0 || t.Kind == TowerWall {
			continue
		}
		if t.StunTicks > 0 {
			t.StunTicks--
			continue
		}
		if t.Cooldown > 0 {
			t.Cooldown--
			continue
		}
		wr.fireTower(t)
	}

	// 4. Advance projectiles
	wr.stepProjectiles()

	// 5. Fade visual effects
	keptFX := wr.Effects[:0]
	for _, fx := range wr.Effects {
		fx.Ticks--
		if fx.Ticks > 0 {
			keptFX = append(keptFX, fx)
		}
	}
	wr.Effects = keptFX

	// 6. Check termination
	if wr.CoreHP <= 0 {
		wr.CoreHP = 0
		wr.Done = true
		return
	}
	if wr.NextSpawn >= len(wr.Schedule) && len(wr.Projectiles) == 0 {
		anyAlive := false
		for _, e := range wr.Enemies {
			if e.Alive {
				anyAlive = true
				break
			}
		}
		if !anyAlive {
			wr.Done = true
		}
	}
}

// triggerEMP jams up to maxTargets closest combat towers within range.
func (wr *WaveRunner) triggerEMP(e *Enemy, spec EnemySpec) bool {
	maxTargets := 1
	if e.Kind == EnemyBoss || wr.PlayerCount >= 3 {
		maxTargets = 2
	}
	rangeSq := int64(spec.EMPRangeFP) * int64(spec.EMPRangeFP)

	type cand struct {
		tower *Tower
		dSq   int64
	}
	var cands []cand
	for _, t := range wr.SortedTowers {
		if t.HP <= 0 || t.Kind == TowerWall || t.StunTicks > 10 {
			continue
		}
		tx := t.X*FP + FP/2
		ty := t.Y*FP + FP/2
		d := distSq(e.XFP, e.YFP, tx, ty)
		if d <= rangeSq {
			cands = append(cands, cand{tower: t, dSq: d})
		}
	}
	if len(cands) == 0 {
		return false
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].dSq != cands[j].dSq {
			return cands[i].dSq < cands[j].dSq
		}
		return cands[i].tower.ID < cands[j].tower.ID
	})

	hit := 0
	for _, c := range cands {
		if hit >= maxTargets {
			break
		}
		t := c.tower
		t.StunTicks = spec.EMPStunTick
		tx := t.X*FP + FP/2
		ty := t.Y*FP + FP/2
		wr.Effects = append(wr.Effects, VisualEffect{
			Kind:     "emp_arc",
			XFP:      e.XFP,
			YFP:      e.YFP,
			X2FP:     tx,
			Y2FP:     ty,
			Ticks:    14,
			MaxTicks: 14,
		})
		hit++
	}

	wr.Effects = append(wr.Effects, VisualEffect{
		Kind:     "emp_pulse",
		XFP:      e.XFP,
		YFP:      e.YFP,
		RadiusFP: spec.EMPRangeFP,
		Ticks:    14,
		MaxTicks: 14,
	})
	wr.StepEvents = append(wr.StepEvents, SimEvent{
		Kind:      EventEMP,
		EnemyKind: e.Kind,
		XFP:       e.XFP,
		YFP:       e.YFP,
		RadiusFP:  spec.EMPRangeFP,
		Amount:    hit,
	})
	return true
}

// enemyAttackTower lets an enemy chip or breach the closest player tower/wall within AttackRangeFP.
func (wr *WaveRunner) enemyAttackTower(e *Enemy, spec EnemySpec) bool {
	rangeSq := int64(spec.AttackRangeFP) * int64(spec.AttackRangeFP)
	var best *Tower
	var bestDist int64

	for _, t := range wr.SortedTowers {
		if t.HP <= 0 {
			continue
		}
		tx := t.X*FP + FP/2
		ty := t.Y*FP + FP/2
		d := distSq(e.XFP, e.YFP, tx, ty)
		if d > rangeSq {
			continue
		}
		if best == nil || d < bestDist || (d == bestDist && t.ID < best.ID) {
			best = t
			bestDist = d
		}
	}
	if best == nil {
		return false
	}

	// Scale enemy attack damage gently with wave & player count (plus Boss rage bonus!)
	dmgScale := 100 + (wr.Wave-1)*10 + (wr.PlayerCount-1)*14
	if e.Enraged {
		dmgScale += 25
	}
	dmg := (spec.AttackDmg * dmgScale) / 100
	if dmg < 2 {
		dmg = 2
	}

	best.HP -= dmg
	best.LastHitTick = wr.Tick
	tx := best.X*FP + FP/2
	ty := best.Y*FP + FP/2

	wr.Effects = append(wr.Effects, VisualEffect{
		Kind:     "enemy_shot",
		XFP:      e.XFP,
		YFP:      e.YFP,
		X2FP:     tx,
		Y2FP:     ty,
		ColorIdx: best.ColorIdx,
		Ticks:    8,
		MaxTicks: 8,
	})
	wr.StepEvents = append(wr.StepEvents, SimEvent{
		Kind:      EventTowerHit,
		TowerKind: best.Kind,
		EnemyKind: e.Kind,
		XFP:       tx,
		YFP:       ty,
		ColorIdx:  best.ColorIdx,
		Amount:    dmg,
	})

	if best.HP <= 0 {
		best.HP = 0
		wr.TowersLost++
		coord := Coord{X: best.X, Y: best.Y}
		delete(wr.Board.Towers, coord)
		wr.Board.Cells[best.Y][best.X] = CellEmpty
		// Mid-wave maze breach! Recompute flow fields so enemies can pour through the hole!
		wr.Board.RecomputeFlow()

		wr.Effects = append(wr.Effects, VisualEffect{
			Kind:     "tower_boom",
			XFP:      tx,
			YFP:      ty,
			RadiusFP: 1100,
			ColorIdx: best.ColorIdx,
			Ticks:    16,
			MaxTicks: 16,
		})
		wr.StepEvents = append(wr.StepEvents, SimEvent{
			Kind:      EventTowerDestroy,
			TowerKind: best.Kind,
			EnemyKind: e.Kind,
			XFP:       tx,
			YFP:       ty,
			ColorIdx:  best.ColorIdx,
		})
	}
	return true
}

func (wr *WaveRunner) moveEnemy(e *Enemy, stepFP int) {
	cx := e.XFP / FP
	cy := e.YFP / FP
	if !InBounds(cx, cy) {
		e.Alive = false
		return
	}

	// Reached core!
	if wr.Board.Cells[cy][cx] == CellCore {
		e.Alive = false
		e.Reached = true
		wr.LeakedCount++
		wr.CoreHP -= e.CoreDamage
		if wr.CoreHP < 0 {
			wr.CoreHP = 0
		}
		wr.Effects = append(wr.Effects, VisualEffect{
			Kind:     "core_hit",
			XFP:      e.XFP,
			YFP:      e.YFP,
			RadiusFP: 900,
			Ticks:    14,
			MaxTicks: 14,
		})
		wr.StepEvents = append(wr.StepEvents, SimEvent{
			Kind:      EventCoreHit,
			EnemyKind: e.Kind,
			XFP:       e.XFP,
			YFP:       e.YFP,
			Amount:    e.CoreDamage,
		})
		return
	}

	// Smart Flankers follow the danger-weighted SmartDist field; Spearheads follow shortest FlowDist!
	distField := &wr.Board.FlowDist
	if e.Flanker && wr.Board.SmartDist[cy][cx] < InfDist {
		distField = &wr.Board.SmartDist
	}

	best := Coord{X: cx, Y: cy}
	bestD := distField[cy][cx]
	for _, d := range cardinalDirs {
		nx, ny := cx+d.X, cy+d.Y
		if InBounds(nx, ny) && distField[ny][nx] < bestD {
			bestD = distField[ny][nx]
			best = Coord{X: nx, Y: ny}
		}
	}

	targetX := best.X*FP + FP/2
	targetY := best.Y*FP + FP/2
	curCenterX := cx*FP + FP/2
	curCenterY := cy*FP + FP/2

	dx := targetX - e.XFP
	dy := targetY - e.YFP
	if best.X != cx && absInt(e.YFP-curCenterY) > stepFP/2 {
		dx = 0
		dy = curCenterY - e.YFP
	} else if best.Y != cy && absInt(e.XFP-curCenterX) > stepFP/2 {
		dx = curCenterX - e.XFP
		dy = 0
	}

	if absInt(dx) >= absInt(dy) {
		if dx > 0 {
			e.XFP += minInt(stepFP, dx)
		} else if dx < 0 {
			e.XFP -= minInt(stepFP, -dx)
		}
		rem := stepFP / 2
		if dy > 0 {
			e.YFP += minInt(rem, dy)
		} else if dy < 0 {
			e.YFP -= minInt(rem, -dy)
		}
	} else {
		if dy > 0 {
			e.YFP += minInt(stepFP, dy)
		} else if dy < 0 {
			e.YFP -= minInt(stepFP, -dy)
		}
		rem := stepFP / 2
		if dx > 0 {
			e.XFP += minInt(rem, dx)
		} else if dx < 0 {
			e.XFP -= minInt(rem, -dx)
		}
	}
}

func (wr *WaveRunner) fireTower(t *Tower) {
	spec := TowerSpecs[t.Kind]
	tx := t.X*FP + FP/2
	ty := t.Y*FP + FP/2
	rangeSq := int64(spec.RangeFP) * int64(spec.RangeFP)
	dmg := spec.BaseDamage + (t.Level-1)*spec.DamagePerLv

	// Frost hits all enemies inside its aura immediately
	if t.Kind == TowerFrost {
		slowPct := spec.SlowPct + (t.Level-1)*spec.SlowPerLv
		hitAny := false
		for _, e := range wr.Enemies {
			if !e.Alive {
				continue
			}
			if distSq(tx, ty, e.XFP, e.YFP) <= rangeSq {
				hitAny = true
				if slowPct > e.SlowPct {
					e.SlowPct = slowPct
				}
				if spec.SlowTicks > e.SlowTicks {
					e.SlowTicks = spec.SlowTicks
				}
				wr.applyDamage(t, e, dmg, false)
			}
		}
		if hitAny {
			t.Cooldown = spec.Cooldown
			t.FiredTick = wr.Tick
			wr.Effects = append(wr.Effects, VisualEffect{
				Kind:     "frost_ring",
				XFP:      tx,
				YFP:      ty,
				RadiusFP: spec.RangeFP,
				ColorIdx: t.ColorIdx,
				Ticks:    14,
				MaxTicks: 14,
			})
			wr.StepEvents = append(wr.StepEvents, SimEvent{
				Kind:      EventFrost,
				TowerKind: TowerFrost,
				XFP:       tx,
				YFP:       ty,
				RadiusFP:  spec.RangeFP,
				ColorIdx:  t.ColorIdx,
			})
		}
		return
	}

	// Pick best target in range
	var target *Enemy
	for _, e := range wr.Enemies {
		if !e.Alive {
			continue
		}
		if distSq(tx, ty, e.XFP, e.YFP) > rangeSq {
			continue
		}
		if target == nil {
			target = e
			continue
		}
		if spec.TargetStrong {
			// Snipers smartly prioritize Bosses & EMP Disruptors first, then highest HP!
			ep := sniperPriority(e)
			tp := sniperPriority(target)
			if ep > tp || (ep == tp && (e.HP > target.HP || (e.HP == target.HP && e.ID < target.ID))) {
				target = e
			}
		} else {
			ed := wr.enemyFlowDist(e)
			td := wr.enemyFlowDist(target)
			if ed < td || (ed == td && e.ID < target.ID) {
				target = e
			}
		}
	}
	if target == nil {
		return
	}

	t.Cooldown = spec.Cooldown
	t.AimXFP = target.XFP
	t.AimYFP = target.YFP
	t.HasAim = true
	t.FiredTick = wr.Tick

	wr.StepEvents = append(wr.StepEvents, SimEvent{
		Kind:      EventTowerFire,
		TowerKind: t.Kind,
		XFP:       tx,
		YFP:       ty,
		X2FP:      target.XFP,
		Y2FP:      target.YFP,
		ColorIdx:  t.ColorIdx,
	})

	// Sniper fires an instant hitscan railgun beam
	if t.Kind == TowerSniper {
		wr.applyDamage(t, target, dmg, spec.PierceArmor)
		wr.Effects = append(wr.Effects, VisualEffect{
			Kind:     "sniper_beam",
			XFP:      tx,
			YFP:      ty,
			X2FP:     target.XFP,
			Y2FP:     target.YFP,
			ColorIdx: t.ColorIdx,
			Ticks:    11,
			MaxTicks: 11,
		})
		return
	}

	// Pulse & Mortar spawn projectiles
	speed := 360
	if t.Kind == TowerMortar {
		speed = 190
	}
	totalDist := int(isqrt64(distSq(tx, ty, target.XFP, target.YFP)))
	if totalDist < 1 {
		totalDist = 1
	}
	wr.Projectiles = append(wr.Projectiles, &Projectile{
		ID:          wr.NextProjID,
		Kind:        t.Kind,
		Owner:       t.Owner,
		ColorIdx:    t.ColorIdx,
		FromXFP:     tx,
		FromYFP:     ty,
		PrevXFP:     tx,
		PrevYFP:     ty,
		XFP:         tx,
		YFP:         ty,
		TargetID:    target.ID,
		TargetX:     target.XFP,
		TargetY:     target.YFP,
		SpeedFP:     speed,
		TotalDistFP: totalDist,
		Damage:      dmg,
		SplashFP:    spec.SplashFP,
		Pierce:      spec.PierceArmor,
		TTL:         90,
	})
	wr.NextProjID++
}

func sniperPriority(e *Enemy) int {
	switch e.Kind {
	case EnemyBoss:
		return 3
	case EnemyDisruptor:
		return 2
	case EnemyBrute:
		return 1
	default:
		return 0
	}
}

func (wr *WaveRunner) stepProjectiles() {
	kept := wr.Projectiles[:0]
	for _, p := range wr.Projectiles {
		p.PrevXFP = p.XFP
		p.PrevYFP = p.YFP
		p.TTL--
		if p.TTL <= 0 {
			continue
		}
		var tgt *Enemy
		if p.Kind == TowerPulse {
			tgt = wr.findEnemy(p.TargetID)
			if tgt != nil && tgt.Alive {
				p.TargetX = tgt.XFP
				p.TargetY = tgt.YFP
			}
		}

		dx := p.TargetX - p.XFP
		dy := p.TargetY - p.YFP
		dSq := int64(dx)*int64(dx) + int64(dy)*int64(dy)
		stepSq := int64(p.SpeedFP) * int64(p.SpeedFP)
		if dSq <= stepSq {
			p.XFP = p.TargetX
			p.YFP = p.TargetY
			wr.detonateProjectile(p, tgt)
			continue
		}

		dist := isqrt64(dSq)
		if dist == 0 {
			dist = 1
		}
		p.XFP += int((int64(dx) * int64(p.SpeedFP)) / dist)
		p.YFP += int((int64(dy) * int64(p.SpeedFP)) / dist)
		kept = append(kept, p)
	}
	wr.Projectiles = kept
}

func (wr *WaveRunner) detonateProjectile(p *Projectile, directTarget *Enemy) {
	ownerTower := wr.findTowerAt(p.FromXFP/FP, p.FromYFP/FP)

	if p.SplashFP > 0 {
		radSq := int64(p.SplashFP) * int64(p.SplashFP)
		for _, e := range wr.Enemies {
			if !e.Alive {
				continue
			}
			if distSq(p.XFP, p.YFP, e.XFP, e.YFP) <= radSq {
				wr.applyDamageOwner(ownerTower, p.Owner, e, p.Damage, p.Pierce)
			}
		}
		wr.Effects = append(wr.Effects, VisualEffect{
			Kind:     "mortar_boom",
			XFP:      p.XFP,
			YFP:      p.YFP,
			RadiusFP: p.SplashFP,
			ColorIdx: p.ColorIdx,
			Ticks:    14,
			MaxTicks: 14,
		})
		wr.StepEvents = append(wr.StepEvents, SimEvent{
			Kind:      EventExplosion,
			TowerKind: TowerMortar,
			XFP:       p.XFP,
			YFP:       p.YFP,
			RadiusFP:  p.SplashFP,
			ColorIdx:  p.ColorIdx,
		})
		return
	}

	if directTarget == nil || !directTarget.Alive {
		directTarget = wr.findEnemy(p.TargetID)
	}
	if directTarget != nil && directTarget.Alive {
		wr.applyDamageOwner(ownerTower, p.Owner, directTarget, p.Damage, p.Pierce)
		wr.Effects = append(wr.Effects, VisualEffect{
			Kind:     "pulse_hit",
			XFP:      p.XFP,
			YFP:      p.YFP,
			RadiusFP: 260,
			ColorIdx: p.ColorIdx,
			Ticks:    5,
			MaxTicks: 5,
		})
	}
}

func (wr *WaveRunner) applyDamage(t *Tower, e *Enemy, rawDmg int, pierce bool) {
	wr.applyDamageOwner(t, t.Owner, e, rawDmg, pierce)
}

func (wr *WaveRunner) applyDamageOwner(t *Tower, owner string, e *Enemy, rawDmg int, pierce bool) {
	if !e.Alive {
		return
	}
	dmg := rawDmg
	if !pierce && e.Armor > 0 {
		dmg -= e.Armor
		if dmg < 2 {
			dmg = 2
		}
	}

	totalApplied := dmg
	// Kinetic shield absorbs non-piercing hits first (Sniper pierces shields at 50% efficiency!)
	if e.ShieldHP > 0 {
		shieldDmg := dmg
		if pierce {
			shieldDmg = dmg / 2
		}
		if shieldDmg >= e.ShieldHP {
			rem := dmg - e.ShieldHP
			e.ShieldHP = 0
			dmg = maxInt(0, rem)
		} else {
			e.ShieldHP -= shieldDmg
			dmg = 0
		}
	}

	if dmg > e.HP {
		dmg = e.HP
	}
	e.HP -= dmg
	e.LastHitTick = wr.Tick

	colorIdx := 0
	if t != nil {
		colorIdx = t.ColorIdx
	}
	wr.StepEvents = append(wr.StepEvents, SimEvent{
		Kind:      EventHit,
		EnemyKind: e.Kind,
		XFP:       e.XFP,
		YFP:       e.YFP,
		ColorIdx:  colorIdx,
		Amount:    totalApplied,
	})

	st := wr.Stats[owner]
	st.Damage += totalApplied
	if t != nil {
		t.TotalDmg += totalApplied
	}

	if e.HP <= 0 {
		e.Alive = false
		wr.KilledCount++
		wr.SharedBounty += e.Bounty
		st.Kills++
		if t != nil {
			t.TotalKills++
		}
		wr.StepEvents = append(wr.StepEvents, SimEvent{
			Kind:      EventKill,
			EnemyKind: e.Kind,
			XFP:       e.XFP,
			YFP:       e.YFP,
			ColorIdx:  colorIdx,
			Bounty:    e.Bounty,
		})
	}
	wr.Stats[owner] = st
}

func (wr *WaveRunner) enemyFlowDist(e *Enemy) int {
	cx, cy := e.XFP/FP, e.YFP/FP
	if !InBounds(cx, cy) {
		return InfDist
	}
	return wr.Board.FlowDist[cy][cx]
}

func (wr *WaveRunner) findEnemy(id int) *Enemy {
	if id >= 1 && id <= len(wr.Enemies) && wr.Enemies[id-1].ID == id {
		return wr.Enemies[id-1]
	}
	for _, e := range wr.Enemies {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (wr *WaveRunner) findTowerAt(x, y int) *Tower {
	return wr.Board.Towers[Coord{X: x, Y: y}]
}

func distSq(x1, y1, x2, y2 int) int64 {
	dx := int64(x1 - x2)
	dy := int64(y1 - y2)
	return dx*dx + dy*dy
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func isqrt64(n int64) int64 {
	if n <= 0 {
		return 0
	}
	x := n
	y := (x + 1) >> 1
	for y < x {
		x = y
		y = (x + n/x) >> 1
	}
	return x
}
