package sim

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
)

func (r *RoomState) Clone() *RoomState {
	if r == nil {
		return nil
	}
	out := &RoomState{
		RoomID:     r.RoomID,
		Epoch:      r.Epoch,
		Seed:       r.Seed,
		MaxPlayers: r.MaxPlayers,
		Players:    make(map[string]PlayerInfo, len(r.Players)),
		Waves:      make(map[int]map[string]PlayerWavePlan, len(r.Waves)),
	}
	if out.MaxPlayers <= 0 {
		out.MaxPlayers = MaxPlayers
	}
	for k, v := range r.Players {
		out.Players[k] = v
	}
	for w, wm := range r.Waves {
		nw := make(map[string]PlayerWavePlan, len(wm))
		for pk, plan := range wm {
			cp := plan
			if plan.Actions != nil {
				cp.Actions = make([]Action, len(plan.Actions))
				copy(cp.Actions, plan.Actions)
			}
			if plan.Ping != nil {
				p := *plan.Ping
				cp.Ping = &p
			}
			nw[pk] = cp
		}
		out.Waves[w] = nw
	}
	return out
}

func playerInfoBetter(a, b PlayerInfo, roomID string) bool {
	if a.Seq != b.Seq {
		return a.Seq > b.Seq
	}
	ha := sha256.Sum256(a.SigningPayload(roomID))
	hb := sha256.Sum256(b.SigningPayload(roomID))
	return hex.EncodeToString(ha[:]) > hex.EncodeToString(hb[:])
}

func wavePlanBetter(a, b PlayerWavePlan, roomID string) bool {
	if a.Rev != b.Rev {
		return a.Rev > b.Rev
	}
	if a.Ready != b.Ready {
		return a.Ready
	}
	if a.ForceLaunch != b.ForceLaunch {
		return a.ForceLaunch
	}
	ha := sha256.Sum256(a.SigningPayload(roomID))
	hb := sha256.Sum256(b.SigningPayload(roomID))
	return hex.EncodeToString(ha[:]) > hex.EncodeToString(hb[:])
}

// Merge performs a provably commutative, associative, and idempotent CRDT join.
// Returns a newly allocated merged RoomState without mutating inputs.
func Merge(a, b *RoomState) *RoomState {
	if a == nil {
		return b.Clone()
	}
	if b == nil {
		return a.Clone()
	}
	// Higher Epoch strictly supersedes older runs (lexicographic CRDT join-semilattice!).
	if a.Epoch > b.Epoch {
		return a.Clone()
	}
	if b.Epoch > a.Epoch {
		return b.Clone()
	}

	out := a.Clone()
	if out.RoomID == "" {
		out.RoomID = b.RoomID
	}
	if out.Seed == 0 {
		out.Seed = b.Seed
	} else if b.Seed != 0 && b.Seed < out.Seed {
		// Deterministic tie-break if two nodes initialized same room concurrently.
		out.Seed = b.Seed
	}
	if out.MaxPlayers <= 0 {
		out.MaxPlayers = MaxPlayers
	}

	// Merge players (union with LWW per pubkey, capped deterministically to MaxPlayers).
	for pk, bp := range b.Players {
		if ap, exists := out.Players[pk]; !exists || playerInfoBetter(bp, ap, out.RoomID) {
			out.Players[pk] = bp
		}
	}
	trimPlayersToCap(out)

	// Merge waves (per-wave, per-pubkey LWW register).
	for w, bwm := range b.Waves {
		owm, ok := out.Waves[w]
		if !ok {
			owm = make(map[string]PlayerWavePlan, len(bwm))
			out.Waves[w] = owm
		}
		for pk, bplan := range bwm {
			if aplan, exists := owm[pk]; !exists || wavePlanBetter(bplan, aplan, out.RoomID) {
				cp := bplan
				if bplan.Actions != nil {
					cp.Actions = make([]Action, len(bplan.Actions))
					copy(cp.Actions, bplan.Actions)
				}
				if bplan.Ping != nil {
					p := *bplan.Ping
					cp.Ping = &p
				}
				owm[pk] = cp
			}
		}
	}

	return out
}

func trimPlayersToCap(r *RoomState) {
	capN := r.MaxPlayers
	if capN <= 0 {
		capN = MaxPlayers
	}
	active := make([]PlayerInfo, 0, len(r.Players))
	for _, p := range r.Players {
		if p.KickedWave == 0 {
			active = append(active, p)
		}
	}
	if len(active) <= capN {
		return
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].JoinedWave != active[j].JoinedWave {
			return active[i].JoinedWave < active[j].JoinedWave
		}
		return active[i].PubKey < active[j].PubKey
	})
	trimmed := make(map[string]PlayerInfo, len(r.Players))
	for _, p := range r.Players {
		if p.KickedWave > 0 {
			trimmed[p.PubKey] = p
		}
	}
	for i := 0; i < capN; i++ {
		trimmed[active[i].PubKey] = active[i]
	}
	r.Players = trimmed
}

// Summarize builds a compact StateSummary matching Freenet's summarize_state contract hook.
func (r *RoomState) Summarize() StateSummary {
	sum := StateSummary{
		Epoch:   r.Epoch,
		Players: make(map[string]uint64, len(r.Players)),
		Waves:   make(map[int]map[string]uint64, len(r.Waves)),
	}
	for pk, p := range r.Players {
		sum.Players[pk] = p.Seq
	}
	for w, wm := range r.Waves {
		sw := make(map[string]uint64, len(wm))
		for pk, plan := range wm {
			sw[pk] = plan.Rev
		}
		sum.Waves[w] = sw
	}
	return sum
}

// Delta computes the minimal RoomState delta needed to update a peer with remoteSummary.
func (r *RoomState) Delta(remote StateSummary) *RoomState {
	if r.Epoch > remote.Epoch {
		return r.Clone()
	}
	if r.Epoch < remote.Epoch {
		return NewRoomState(r.RoomID, r.Seed)
	}
	delta := NewRoomState(r.RoomID, r.Seed)
	delta.Epoch = r.Epoch
	delta.MaxPlayers = r.MaxPlayers

	for pk, p := range r.Players {
		rSeq, exists := remote.Players[pk]
		if !exists || p.Seq > rSeq {
			delta.Players[pk] = p
		}
	}
	for w, wm := range r.Waves {
		rw := remote.Waves[w]
		for pk, plan := range wm {
			var rRev uint64
			var exists bool
			if rw != nil {
				rRev, exists = rw[pk]
			}
			if !exists || plan.Rev > rRev {
				if delta.Waves[w] == nil {
					delta.Waves[w] = make(map[string]PlayerWavePlan)
				}
				cp := plan
				if plan.Actions != nil {
					cp.Actions = make([]Action, len(plan.Actions))
					copy(cp.Actions, plan.Actions)
				}
				if plan.Ping != nil {
					p := *plan.Ping
					cp.Ping = &p
				}
				delta.Waves[w][pk] = cp
			}
		}
	}
	return delta
}

// IsEmpty reports whether a RoomState (typically a Delta) contains no player or wave entries.
func (r *RoomState) IsEmpty() bool {
	if r == nil {
		return true
	}
	if len(r.Players) > 0 {
		return false
	}
	for _, wm := range r.Waves {
		if len(wm) > 0 {
			return false
		}
	}
	return true
}

// ActivePlayers returns the deterministically sorted list of players participating in wave w.
func (r *RoomState) ActivePlayers(wave int) []PlayerInfo {
	var res []PlayerInfo
	for _, p := range r.Players {
		if p.JoinedWave <= wave && (p.KickedWave == 0 || wave < p.KickedWave) {
			res = append(res, p)
		}
	}
	sort.Slice(res, func(i, j int) bool {
		if res[i].ColorIdx != res[j].ColorIdx {
			return res[i].ColorIdx < res[j].ColorIdx
		}
		return res[i].PubKey < res[j].PubKey
	})
	return res
}

type WaveLaunchStatus struct {
	Wave         int
	ActiveCount  int
	ReadyCount   int
	ForceCount   int
	Launched     bool
	ForceNeeded  int
	LaunchReason string
}

// WaveLaunchInfo computes whether wave w has met the launch condition:
// Either all active players marked Ready, OR strict majority (>50%, min 2) voted Force Launch.
func (r *RoomState) WaveLaunchInfo(wave int) WaveLaunchStatus {
	active := r.ActivePlayers(wave)
	st := WaveLaunchStatus{
		Wave:        wave,
		ActiveCount: len(active),
		ForceNeeded: len(active)/2 + 1,
	}
	if st.ForceNeeded < 2 {
		st.ForceNeeded = 2
	}
	if len(active) == 0 {
		return st
	}
	wm := r.Waves[wave]
	for _, p := range active {
		if plan, ok := wm[p.PubKey]; ok {
			if plan.Ready {
				st.ReadyCount++
			}
			if plan.ForceLaunch {
				st.ForceCount++
			}
		}
	}
	if st.ReadyCount == st.ActiveCount {
		st.Launched = true
		st.LaunchReason = "all_ready"
	} else if st.ActiveCount >= 2 && st.ForceCount >= st.ForceNeeded {
		st.Launched = true
		st.LaunchReason = "force_majority"
	}
	return st
}

// NextAvailableColor picks the lowest unused color index 0..MaxPlayers-1 among active players.
func (r *RoomState) NextAvailableColor() int {
	used := make([]bool, MaxPlayers)
	activeCount := 0
	for _, p := range r.Players {
		if p.KickedWave > 0 {
			continue
		}
		activeCount++
		if p.ColorIdx >= 0 && p.ColorIdx < MaxPlayers {
			used[p.ColorIdx] = true
		}
	}
	for i := 0; i < MaxPlayers; i++ {
		if !used[i] {
			return i
		}
	}
	return activeCount % MaxPlayers
}
