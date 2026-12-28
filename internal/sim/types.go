package sim

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

const (
	GridW       = 22
	GridH       = 14
	FP          = 1000 // Fixed-point scale: 1 tile = 1000 units
	TickRate    = 30   // Simulation ticks per second
	MaxPlayers  = 5
	StartCoreHP = 20
	StartGold   = 252
	MaxTowerLv  = 3
)

type Coord struct {
	X int `json:"x"`
	Y int `json:"y"`
}

var (
	SpawnCoords = []Coord{{X: 0, Y: 6}, {X: 0, Y: 7}}
	CoreCoords  = []Coord{{X: GridW - 1, Y: 6}, {X: GridW - 1, Y: 7}}
)

type TowerKind string

const (
	TowerWall   TowerKind = "wall"
	TowerPulse  TowerKind = "pulse"
	TowerFrost  TowerKind = "frost"
	TowerMortar TowerKind = "mortar"
	TowerSniper TowerKind = "sniper"
)

var AllTowerKinds = []TowerKind{
	TowerWall,
	TowerPulse,
	TowerFrost,
	TowerMortar,
	TowerSniper,
}

type TowerSpec struct {
	Kind         TowerKind
	Name         string
	ShortKey     string
	Description  string
	BaseCost     int
	BaseHP       int
	HPPerLv      int
	RangeFP      int // in FP units (1000 = 1 tile)
	BaseDamage   int
	DamagePerLv  int
	Cooldown     int // ticks between shots
	SplashFP     int // splash radius in FP (0 = single target)
	SlowPct      int // 0..100
	SlowPerLv    int
	SlowTicks    int
	PierceArmor  bool
	TargetStrong bool
	MaxLevel     int
}

var TowerSpecs = map[TowerKind]TowerSpec{
	TowerWall: {
		Kind:        TowerWall,
		Name:        "Wall",
		ShortKey:    "1",
		Description: "Armored neon barrier to bend the enemy maze",
		BaseCost:    10,
		BaseHP:      190,
		HPPerLv:     0,
		MaxLevel:    1,
	},
	TowerPulse: {
		Kind:        TowerPulse,
		Name:        "Pulse",
		ShortKey:    "2",
		Description: "Rapid single-target laser bolts",
		BaseCost:    25,
		BaseHP:      115,
		HPPerLv:     45,
		RangeFP:     2850,
		BaseDamage:  14,
		DamagePerLv: 10,
		Cooldown:    11,
		MaxLevel:    MaxTowerLv,
	},
	TowerFrost: {
		Kind:        TowerFrost,
		Name:        "Frost",
		ShortKey:    "3",
		Description: "Cryo pulse slows all nearby enemies",
		BaseCost:    40,
		BaseHP:      130,
		HPPerLv:     50,
		RangeFP:     2650,
		BaseDamage:  6,
		DamagePerLv: 4,
		Cooldown:    22,
		SplashFP:    2650,
		SlowPct:     42,
		SlowPerLv:   8,
		SlowTicks:   75,
		MaxLevel:    MaxTowerLv,
	},
	TowerMortar: {
		Kind:        TowerMortar,
		Name:        "Mortar",
		ShortKey:    "4",
		Description: "Heavy splash shell punishes maze corners",
		BaseCost:    60,
		BaseHP:      135,
		HPPerLv:     55,
		RangeFP:     4200,
		BaseDamage:  30,
		DamagePerLv: 20,
		Cooldown:    46,
		SplashFP:    1550,
		MaxLevel:    MaxTowerLv,
	},
	TowerSniper: {
		Kind:         TowerSniper,
		Name:         "Sniper",
		ShortKey:     "5",
		Description:  "Long-range railgun pierces armor (targets strongest)",
		BaseCost:     55,
		BaseHP:       95,
		HPPerLv:      40,
		RangeFP:      6600,
		BaseDamage:   50,
		DamagePerLv:  34,
		Cooldown:     50,
		PierceArmor:  true,
		TargetStrong: true,
		MaxLevel:     MaxTowerLv,
	},
}

func TowerMaxHP(kind TowerKind, level int) int {
	spec, ok := TowerSpecs[kind]
	if !ok {
		return 100
	}
	if level < 1 {
		level = 1
	}
	return spec.BaseHP + (level-1)*spec.HPPerLv
}

// RepairCost returns the gold cost to restore a damaged unit to 100% HP (~50% of unit price).
func RepairCost(kind TowerKind, level int) int {
	cost := TotalInvested(kind, level) / 2
	if cost < 5 {
		cost = 5
	}
	return cost
}

func UpgradeCost(kind TowerKind, currentLevel int) int {
	spec, ok := TowerSpecs[kind]
	if !ok || currentLevel >= spec.MaxLevel {
		return 0
	}
	switch currentLevel {
	case 1:
		return spec.BaseCost
	case 2:
		return (spec.BaseCost * 3) / 2
	default:
		return 0
	}
}

func TotalInvested(kind TowerKind, level int) int {
	spec, ok := TowerSpecs[kind]
	if !ok {
		return 0
	}
	total := spec.BaseCost
	for lv := 1; lv < level; lv++ {
		total += UpgradeCost(kind, lv)
	}
	return total
}

type EnemyKind string

const (
	EnemyRunner    EnemyKind = "runner"
	EnemySwarm     EnemyKind = "swarm"
	EnemyBrute     EnemyKind = "brute"
	EnemyDisruptor EnemyKind = "disruptor"
	EnemyBoss      EnemyKind = "boss"
)

type EnemySpec struct {
	Kind           EnemyKind
	BaseHP         int
	SpeedFP        int // FP units per tick
	Armor          int // flat damage reduction unless pierced
	Bounty         int // base gold bounty
	CoreDamage     int // HP lost if enemy reaches core
	Flanker        bool
	SlowResist     int // % reduction to Frost slow (0..100)
	EMPRangeFP     int // >0 means unit emits EMP pulses that stun nearby towers
	EMPCooldown    int
	EMPStunTick    int
	AttackDmg      int // damage dealt to nearby player towers/walls
	AttackRangeFP  int // reach in FP units
	AttackCooldown int // ticks between attacks on towers
}

var EnemySpecs = map[EnemyKind]EnemySpec{
	EnemyRunner: {
		Kind:           EnemyRunner,
		BaseHP:         72,
		SpeedFP:        76,
		Armor:          1,
		Bounty:         4,
		CoreDamage:     1,
		Flanker:        true, // Actively routes around high-DPS killboxes!
		AttackDmg:      10,
		AttackRangeFP:  1750,
		AttackCooldown: 34,
	},
	EnemySwarm: {
		Kind:           EnemySwarm,
		BaseHP:         42,
		SpeedFP:        90,
		Armor:          0,
		Bounty:         2,
		CoreDamage:     1,
		AttackDmg:      7,
		AttackRangeFP:  1350,
		AttackCooldown: 26,
	},
	EnemyBrute: {
		Kind:           EnemyBrute,
		BaseHP:         240,
		SpeedFP:        44,
		Armor:          8,
		Bounty:         9,
		CoreDamage:     2,
		SlowResist:     50, // Resists half of Frost slow!
		AttackDmg:      22,
		AttackRangeFP:  1650,
		AttackCooldown: 38,
	},
	EnemyDisruptor: {
		Kind:           EnemyDisruptor,
		BaseHP:         145,
		SpeedFP:        56,
		Armor:          4,
		Bounty:         11,
		CoreDamage:     2,
		Flanker:        true,
		SlowResist:     35,
		EMPRangeFP:     2100,
		EMPCooldown:    96,
		EMPStunTick:    48, // Jams nearest towers for 1.6s!
		AttackDmg:      14,
		AttackRangeFP:  2250,
		AttackCooldown: 36,
	},
	EnemyBoss: {
		Kind:           EnemyBoss,
		BaseHP:         1050,
		SpeedFP:        34,
		Armor:          13,
		Bounty:         28,
		CoreDamage:     6,
		SlowResist:     65,
		EMPRangeFP:     2400,
		EMPCooldown:    150,
		EMPStunTick:    42,
		AttackDmg:      36,
		AttackRangeFP:  2800,
		AttackCooldown: 30,
	},
}

type ActionKind string

const (
	ActionBuild   ActionKind = "build"
	ActionUpgrade ActionKind = "upgrade"
	ActionSell    ActionKind = "sell"
	ActionRepair  ActionKind = "repair"
)

type Action struct {
	Kind  ActionKind `json:"kind"`
	X     int        `json:"x"`
	Y     int        `json:"y"`
	Tower TowerKind  `json:"tower,omitempty"`
}

type MapPing struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Text string `json:"text"`
}

type PlayerInfo struct {
	PubKey     string         `json:"pub_key"`
	Name       string         `json:"name"`
	ColorIdx   int            `json:"color_idx"`
	JoinedWave int            `json:"joined_wave"`
	KickedWave int            `json:"kicked_wave,omitempty"`
	LeftWave   int            `json:"left_wave,omitempty"`
	Evicted    map[string]int `json:"evicted,omitempty"`
	Seq        uint64         `json:"seq"`
	Sig        string         `json:"sig,omitempty"`
}

type PlayerWavePlan struct {
	PubKey      string   `json:"pub_key"`
	Wave        int      `json:"wave"`
	Rev         uint64   `json:"rev"`
	Actions     []Action `json:"actions"`
	Ready       bool     `json:"ready"`
	ForceLaunch bool     `json:"force_launch"`
	Ping        *MapPing `json:"ping,omitempty"`
	Sig         string   `json:"sig,omitempty"`
}

// RoomState is the replicated CRDT state stored in a Freenet contract.
// All fields merge deterministically as a join-semilattice.
// Higher Epoch strictly supersedes older epochs to support clean CRDT room restarts.
type RoomState struct {
	RoomID     string                            `json:"room_id"`
	Epoch      uint64                            `json:"epoch,omitempty"`
	Seed       uint64                            `json:"seed"`
	MaxPlayers int                               `json:"max_players"`
	Players    map[string]PlayerInfo             `json:"players"`
	Waves      map[int]map[string]PlayerWavePlan `json:"waves"`
}

// StateSummary is the compact summary exchanged by Freenet's summarize_state/get_state_delta.
type StateSummary struct {
	Epoch   uint64                    `json:"epoch,omitempty"`
	Players map[string]uint64         `json:"players"`
	Waves   map[int]map[string]uint64 `json:"waves"`
}

func NewRoomState(roomID string, seed uint64) *RoomState {
	if seed == 0 {
		seed = SeedFromString(roomID)
	}
	return &RoomState{
		RoomID:     roomID,
		Seed:       seed,
		MaxPlayers: MaxPlayers,
		Players:    make(map[string]PlayerInfo),
		Waves:      make(map[int]map[string]PlayerWavePlan),
	}
}

func SeedFromString(s string) uint64 {
	sum := sha256.Sum256([]byte("freenet-td:" + s))
	var v uint64
	for i := 0; i < 8; i++ {
		v = (v << 8) | uint64(sum[i])
	}
	if v == 0 {
		return 0x9e3779b97f4a7c15
	}
	return v
}

// Identity holds a player's local Ed25519 keypair.
type Identity struct {
	PubKeyHex  string
	PrivKeyHex string
	PubKey     ed25519.PublicKey
	PrivKey    ed25519.PrivateKey
}

func GenerateIdentity() Identity {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(fmt.Sprintf("ed25519 keygen failed: %v", err))
	}
	return Identity{
		PubKeyHex:  hex.EncodeToString(pub),
		PrivKeyHex: hex.EncodeToString(priv),
		PubKey:     pub,
		PrivKey:    priv,
	}
}

func IdentityFromPrivHex(privHex string) (Identity, error) {
	raw, err := hex.DecodeString(privHex)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return Identity{}, fmt.Errorf("invalid ed25519 private key")
	}
	priv := ed25519.PrivateKey(raw)
	pub := priv.Public().(ed25519.PublicKey)
	return Identity{
		PubKeyHex:  hex.EncodeToString(pub),
		PrivKeyHex: privHex,
		PubKey:     pub,
		PrivKey:    priv,
	}, nil
}

func (p PlayerInfo) SigningPayload(roomID string) []byte {
	canon := struct {
		RoomID     string         `json:"room_id"`
		PubKey     string         `json:"pub_key"`
		Name       string         `json:"name"`
		ColorIdx   int            `json:"color_idx"`
		JoinedWave int            `json:"joined_wave"`
		KickedWave int            `json:"kicked_wave,omitempty"`
		LeftWave   int            `json:"left_wave,omitempty"`
		Evicted    map[string]int `json:"evicted,omitempty"`
		Seq        uint64         `json:"seq"`
	}{
		RoomID:     roomID,
		PubKey:     p.PubKey,
		Name:       p.Name,
		ColorIdx:   p.ColorIdx,
		JoinedWave: p.JoinedWave,
		KickedWave: p.KickedWave,
		LeftWave:   p.LeftWave,
		Evicted:    p.Evicted,
		Seq:        p.Seq,
	}
	b, _ := json.Marshal(canon)
	return b
}

func (p *PlayerInfo) Sign(roomID string, id Identity) {
	p.PubKey = id.PubKeyHex
	sig := ed25519.Sign(id.PrivKey, p.SigningPayload(roomID))
	p.Sig = hex.EncodeToString(sig)
}

func (p PlayerInfo) Verify(roomID string) bool {
	pub, err := hex.DecodeString(p.PubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := hex.DecodeString(p.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(ed25519.PublicKey(pub), p.SigningPayload(roomID), sig)
}

func (wp PlayerWavePlan) SigningPayload(roomID string) []byte {
	actions := wp.Actions
	if actions == nil {
		actions = []Action{}
	}
	canon := struct {
		RoomID      string   `json:"room_id"`
		PubKey      string   `json:"pub_key"`
		Wave        int      `json:"wave"`
		Rev         uint64   `json:"rev"`
		Actions     []Action `json:"actions"`
		Ready       bool     `json:"ready"`
		ForceLaunch bool     `json:"force_launch"`
		Ping        *MapPing `json:"ping,omitempty"`
	}{
		RoomID:      roomID,
		PubKey:      wp.PubKey,
		Wave:        wp.Wave,
		Rev:         wp.Rev,
		Actions:     actions,
		Ready:       wp.Ready,
		ForceLaunch: wp.ForceLaunch,
		Ping:        wp.Ping,
	}
	b, _ := json.Marshal(canon)
	return b
}

func (wp *PlayerWavePlan) Sign(roomID string, id Identity) {
	wp.PubKey = id.PubKeyHex
	sig := ed25519.Sign(id.PrivKey, wp.SigningPayload(roomID))
	wp.Sig = hex.EncodeToString(sig)
}

func (wp PlayerWavePlan) Verify(roomID string) bool {
	pub, err := hex.DecodeString(wp.PubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := hex.DecodeString(wp.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(ed25519.PublicKey(pub), wp.SigningPayload(roomID), sig)
}

func sortedPlayerKeys(m map[string]PlayerInfo) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
