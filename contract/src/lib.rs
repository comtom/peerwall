//! Freenet CRDT smart contract for `freenet-td` (Neon Bastion co-op Tower Defense).
//!
//! Wire schema, canonical Ed25519 signing payloads, CRDT tie-break rules, state summaries,
//! and delta calculation match the Go reference implementation in
//! `internal/sim/types.go` and `internal/sim/crdt.go` byte-for-byte.

use std::collections::BTreeMap;

use ed25519_dalek::{Signature, Verifier, VerifyingKey};
use serde::{Deserialize, Deserializer, Serialize};
use sha2::{Digest, Sha256};

/// Default maximum players per room (matches Go `sim.MaxPlayers`).
pub const MAX_PLAYERS: i64 = 5;

/// Fallback non-zero seed constant (matches Go `sim.SeedFromString`).
const FALLBACK_SEED: u64 = 0x9e3779b97f4a7c15;

fn deserialize_null_default<'de, D, T>(deserializer: D) -> Result<T, D::Error>
where
    T: Default + Deserialize<'de>,
    D: Deserializer<'de>,
{
    Ok(Option::<T>::deserialize(deserializer)?.unwrap_or_default())
}

/// Deterministic 64-bit room seed derived from `room_id` (matches Go `sim.SeedFromString`).
pub fn seed_from_string(s: &str) -> u64 {
    let mut hasher = Sha256::new();
    hasher.update(b"freenet-td:");
    hasher.update(s.as_bytes());
    let sum = hasher.finalize();
    let v = u64::from_be_bytes([
        sum[0], sum[1], sum[2], sum[3], sum[4], sum[5], sum[6], sum[7],
    ]);
    if v == 0 {
        FALLBACK_SEED
    } else {
        v
    }
}

/// Match Go `encoding/json.Marshal`'s HTML-safe escaping (`<`, `>`, `&`, U+2028, U+2029)
/// so canonical `SigningPayload` bytes are 100% identical to Go even when player names,
/// room IDs, or ping text contain those characters.
fn escape_go_json_html(raw: Vec<u8>) -> Vec<u8> {
    if !raw
        .iter()
        .any(|&b| b == b'<' || b == b'>' || b == b'&' || b == 0xe2)
    {
        return raw;
    }
    let mut out = Vec::with_capacity(raw.len() + 16);
    let mut i = 0;
    while i < raw.len() {
        match raw[i] {
            b'<' => {
                out.extend_from_slice(br"\u003c");
                i += 1;
            }
            b'>' => {
                out.extend_from_slice(br"\u003e");
                i += 1;
            }
            b'&' => {
                out.extend_from_slice(br"\u0026");
                i += 1;
            }
            0xe2 if i + 2 < raw.len() && raw[i + 1] == 0x80 && raw[i + 2] == 0xa8 => {
                out.extend_from_slice(br"\u2028");
                i += 3;
            }
            0xe2 if i + 2 < raw.len() && raw[i + 1] == 0x80 && raw[i + 2] == 0xa9 => {
                out.extend_from_slice(br"\u2029");
                i += 3;
            }
            b => {
                out.push(b);
                i += 1;
            }
        }
    }
    out
}

/// A single build/upgrade/sell action within a player's wave plan.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Action {
    #[serde(default)]
    pub kind: String,
    #[serde(default)]
    pub x: i64,
    #[serde(default)]
    pub y: i64,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub tower: String,
}

/// Optional tactical map ping attached to a player's wave plan.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct MapPing {
    #[serde(default)]
    pub x: i64,
    #[serde(default)]
    pub y: i64,
    #[serde(default)]
    pub text: String,
}

fn is_zero_i64(v: &i64) -> bool {
    *v == 0
}

/// Per-player identity and room metadata (LWW register keyed by `pub_key`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct PlayerInfo {
    #[serde(default)]
    pub pub_key: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub color_idx: i64,
    #[serde(default)]
    pub joined_wave: i64,
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub kicked_wave: i64,
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub left_wave: i64,
    #[serde(
        default,
        deserialize_with = "deserialize_null_default",
        skip_serializing_if = "BTreeMap::is_empty"
    )]
    pub evicted: BTreeMap<String, i64>,
    #[serde(default)]
    pub seq: u64,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub sig: String,
}

impl PlayerInfo {
    /// Canonical JSON bytes signed by Ed25519 (matches Go `PlayerInfo.SigningPayload`).
    pub fn signing_payload(&self, room_id: &str) -> Vec<u8> {
        #[derive(Serialize)]
        struct Canon<'a> {
            room_id: &'a str,
            pub_key: &'a str,
            name: &'a str,
            color_idx: i64,
            joined_wave: i64,
            #[serde(skip_serializing_if = "is_zero_i64")]
            kicked_wave: i64,
            #[serde(skip_serializing_if = "is_zero_i64")]
            left_wave: i64,
            #[serde(skip_serializing_if = "BTreeMap::is_empty")]
            evicted: &'a BTreeMap<String, i64>,
            seq: u64,
        }

        let canon = Canon {
            room_id,
            pub_key: &self.pub_key,
            name: &self.name,
            color_idx: self.color_idx,
            joined_wave: self.joined_wave,
            kicked_wave: self.kicked_wave,
            left_wave: self.left_wave,
            evicted: &self.evicted,
            seq: self.seq,
        };
        let bytes = serde_json::to_vec(&canon).unwrap_or_default();
        escape_go_json_html(bytes)
    }

    /// Verify this `PlayerInfo`'s Ed25519 signature against `room_id`.
    pub fn verify(&self, room_id: &str) -> bool {
        verify_player_info(room_id, self)
    }
}

/// Per-wave, per-player action plan and readiness flags (LWW register keyed by `(wave, pub_key)`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct PlayerWavePlan {
    #[serde(default)]
    pub pub_key: String,
    #[serde(default)]
    pub wave: i64,
    #[serde(default)]
    pub rev: u64,
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub actions: Vec<Action>,
    #[serde(default)]
    pub ready: bool,
    #[serde(default)]
    pub force_launch: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ping: Option<MapPing>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub sig: String,
}

impl PlayerWavePlan {
    /// Canonical JSON bytes signed by Ed25519 (matches Go `PlayerWavePlan.SigningPayload`).
    pub fn signing_payload(&self, room_id: &str) -> Vec<u8> {
        #[derive(Serialize)]
        struct Canon<'a> {
            room_id: &'a str,
            pub_key: &'a str,
            wave: i64,
            rev: u64,
            actions: &'a [Action],
            ready: bool,
            force_launch: bool,
            #[serde(skip_serializing_if = "Option::is_none")]
            ping: &'a Option<MapPing>,
        }

        let canon = Canon {
            room_id,
            pub_key: &self.pub_key,
            wave: self.wave,
            rev: self.rev,
            actions: &self.actions,
            ready: self.ready,
            force_launch: self.force_launch,
            ping: &self.ping,
        };
        let bytes = serde_json::to_vec(&canon).unwrap_or_default();
        escape_go_json_html(bytes)
    }

    /// Verify this `PlayerWavePlan`'s Ed25519 signature against `room_id`.
    pub fn verify(&self, room_id: &str) -> bool {
        verify_wave_plan(room_id, self)
    }
}

/// Replicated CRDT room state stored in the Freenet contract.
///
/// Note: `waves` uses `BTreeMap<i64, BTreeMap<String, PlayerWavePlan>>`, which `serde_json`
/// serializes with stringified integer keys (`"1"`, `"2"`, ...) matching Go's
/// `map[int]map[string]PlayerWavePlan`.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct RoomState {
    #[serde(default)]
    pub room_id: String,
    #[serde(default, skip_serializing_if = "is_zero_u64")]
    pub epoch: u64,
    #[serde(default)]
    pub seed: u64,
    #[serde(default)]
    pub max_players: i64,
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub players: BTreeMap<String, PlayerInfo>,
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub waves: BTreeMap<i64, BTreeMap<String, PlayerWavePlan>>,
}

fn is_zero_u64(v: &u64) -> bool {
    *v == 0
}

/// Compact state summary exchanged by Freenet's `summarize_state` / `get_state_delta`.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct StateSummary {
    #[serde(default, skip_serializing_if = "is_zero_u64")]
    pub epoch: u64,
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub players: BTreeMap<String, u64>,
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub waves: BTreeMap<i64, BTreeMap<String, u64>>,
}

impl RoomState {
    /// Create an empty room state (matches Go `sim.NewRoomState`).
    pub fn new(room_id: impl Into<String>, seed: u64) -> Self {
        let room_id = room_id.into();
        let seed = if seed == 0 {
            seed_from_string(&room_id)
        } else {
            seed
        };
        Self {
            room_id,
            epoch: 0,
            seed,
            max_players: MAX_PLAYERS,
            players: BTreeMap::new(),
            waves: BTreeMap::new(),
        }
    }

    /// Build a compact `StateSummary` (matches Go `RoomState.Summarize`).
    pub fn summarize(&self) -> StateSummary {
        let mut players = BTreeMap::new();
        for (pk, p) in &self.players {
            players.insert(pk.clone(), p.seq);
        }
        let mut waves = BTreeMap::new();
        for (&w, wm) in &self.waves {
            let mut sw = BTreeMap::new();
            for (pk, plan) in wm {
                sw.insert(pk.clone(), plan.rev);
            }
            waves.insert(w, sw);
        }
        StateSummary {
            epoch: self.epoch,
            players,
            waves,
        }
    }

    /// Compute the minimal `RoomState` delta needed to update a peer whose summary is `remote`
    /// (matches Go `RoomState.Delta`).
    pub fn delta(&self, remote: &StateSummary) -> RoomState {
        if self.epoch > remote.epoch {
            return self.clone();
        }
        if self.epoch < remote.epoch {
            return RoomState::new(self.room_id.clone(), self.seed);
        }
        let mut delta = RoomState::new(self.room_id.clone(), self.seed);
        delta.epoch = self.epoch;
        delta.max_players = if self.max_players <= 0 {
            MAX_PLAYERS
        } else {
            self.max_players
        };

        for (pk, p) in &self.players {
            let needs_send = match remote.players.get(pk) {
                None => true,
                Some(&r_seq) => p.seq > r_seq,
            };
            if needs_send {
                delta.players.insert(pk.clone(), p.clone());
            }
        }

        for (&w, wm) in &self.waves {
            let remote_wave = remote.waves.get(&w);
            for (pk, plan) in wm {
                let needs_send = match remote_wave.and_then(|rw| rw.get(pk)) {
                    None => true,
                    Some(&r_rev) => plan.rev > r_rev,
                };
                if needs_send {
                    delta
                        .waves
                        .entry(w)
                        .or_default()
                        .insert(pk.clone(), plan.clone());
                }
            }
        }

        delta
    }
}

/// Verify an Ed25519 signature over `msg` using hex-encoded public key and signature.
fn verify_ed25519_hex(pub_key_hex: &str, sig_hex: &str, msg: &[u8]) -> bool {
    let Ok(pub_bytes) = hex::decode(pub_key_hex) else {
        return false;
    };
    let Ok(pub_arr): Result<[u8; 32], _> = pub_bytes.try_into() else {
        return false;
    };
    let Ok(sig_bytes) = hex::decode(sig_hex) else {
        return false;
    };
    let Ok(sig_arr): Result<[u8; 64], _> = sig_bytes.try_into() else {
        return false;
    };
    let Ok(verifying_key) = VerifyingKey::from_bytes(&pub_arr) else {
        return false;
    };
    let signature = Signature::from_bytes(&sig_arr);
    verifying_key.verify(msg, &signature).is_ok()
}

/// Verify a `PlayerInfo`'s Ed25519 signature for `room_id` (matches Go `PlayerInfo.Verify`).
pub fn verify_player_info(room_id: &str, info: &PlayerInfo) -> bool {
    let payload = info.signing_payload(room_id);
    verify_ed25519_hex(&info.pub_key, &info.sig, &payload)
}

/// Verify a `PlayerWavePlan`'s Ed25519 signature for `room_id` (matches Go `PlayerWavePlan.Verify`).
pub fn verify_wave_plan(room_id: &str, plan: &PlayerWavePlan) -> bool {
    let payload = plan.signing_payload(room_id);
    verify_ed25519_hex(&plan.pub_key, &plan.sig, &payload)
}

fn sha256_bytes(data: &[u8]) -> [u8; 32] {
    let mut hasher = Sha256::new();
    hasher.update(data);
    hasher.finalize().into()
}

/// Returns true iff `a` strictly beats `b` under the Go `playerInfoBetter` total order:
/// `(seq, sha256(signing_payload))`.
///
/// Note: raw `[u8; 32]` lexicographical order is mathematically identical to lowercase hex
/// string order (`hex.EncodeToString(ha[:]) > hex.EncodeToString(hb[:])`).
fn player_info_better(a: &PlayerInfo, b: &PlayerInfo, room_id: &str) -> bool {
    if a.seq != b.seq {
        return a.seq > b.seq;
    }
    let ha = sha256_bytes(&a.signing_payload(room_id));
    let hb = sha256_bytes(&b.signing_payload(room_id));
    ha > hb
}

/// Returns true iff `a` strictly beats `b` under the Go `wavePlanBetter` total order:
/// `(rev, ready, force_launch, sha256(signing_payload))`.
fn wave_plan_better(a: &PlayerWavePlan, b: &PlayerWavePlan, room_id: &str) -> bool {
    if a.rev != b.rev {
        return a.rev > b.rev;
    }
    if a.ready != b.ready {
        return a.ready;
    }
    if a.force_launch != b.force_launch {
        return a.force_launch;
    }
    let ha = sha256_bytes(&a.signing_payload(room_id));
    let hb = sha256_bytes(&b.signing_payload(room_id));
    ha > hb
}

fn min_pos_wave(a: i64, b: i64) -> i64 {
    if a <= 0 {
        b
    } else if b <= 0 || a < b {
        a
    } else {
        b
    }
}

/// Deterministic earliest departure wave (>0) for each departed/kicked/peer-evicted player
/// (exact parity with Go `RoomState.EffectiveLeftWaves`).
pub fn effective_left_waves(state: &RoomState) -> BTreeMap<String, i64> {
    let mut left_at: BTreeMap<String, i64> = BTreeMap::new();
    let mut waves: Vec<i64> = Vec::new();

    for (pk, p) in &state.players {
        let sw = min_pos_wave(p.kicked_wave, p.left_wave);
        if sw > 0 {
            left_at.insert(pk.clone(), sw);
        }
        for (target, &w) in &p.evicted {
            if w > 0 && target != pk {
                waves.push(w);
            }
        }
    }
    if waves.is_empty() {
        return left_at;
    }
    waves.sort_unstable();
    waves.dedup();

    for w in waves {
        loop {
            let alive: Vec<String> = state
                .players
                .iter()
                .filter(|(pk, p)| {
                    let lw = left_at.get(*pk).copied().unwrap_or(0);
                    p.joined_wave <= w && (lw == 0 || lw > w)
                })
                .map(|(pk, _)| pk.clone())
                .collect();
            if alive.len() <= 1 {
                break;
            }

            let mut votes: BTreeMap<&str, usize> = BTreeMap::new();
            let mut max_votes: usize = 0;
            for voter_pk in &alive {
                if let Some(voter) = state.players.get(voter_pk) {
                    for (target, &cw) in &voter.evicted {
                        if cw > 0
                            && cw <= w
                            && target != voter_pk
                            && alive.binary_search(target).is_ok()
                        {
                            let c = votes.entry(target.as_str()).or_insert(0);
                            *c += 1;
                            if *c > max_votes {
                                max_votes = *c;
                            }
                        }
                    }
                }
            }
            if max_votes == 0 {
                break;
            }

            let top: Vec<String> = alive
                .iter()
                .filter(|pk| votes.get(pk.as_str()).copied().unwrap_or(0) == max_votes)
                .cloned()
                .collect();

            if top.len() == alive.len() {
                // Mutual-eviction tie: keep lowest pub_key (alive/top are sorted via BTreeMap).
                for pk in top.into_iter().skip(1) {
                    left_at.insert(pk, w);
                }
                break;
            }
            for pk in top {
                left_at.insert(pk, w);
            }
        }
    }

    left_at
}

fn trim_players_to_cap(state: &mut RoomState) {
    let cap_n = if state.max_players <= 0 {
        MAX_PLAYERS as usize
    } else {
        state.max_players as usize
    };
    let left_at = effective_left_waves(state);
    let mut active: Vec<PlayerInfo> = state
        .players
        .values()
        .filter(|p| !left_at.contains_key(&p.pub_key))
        .cloned()
        .collect();
    if active.len() <= cap_n {
        return;
    }
    active.sort_by(|a, b| {
        a.joined_wave
            .cmp(&b.joined_wave)
            .then_with(|| a.pub_key.cmp(&b.pub_key))
    });
    active.truncate(cap_n);
    let mut trimmed: BTreeMap<String, PlayerInfo> = state
        .players
        .iter()
        .filter(|(pk, _)| left_at.contains_key(*pk))
        .map(|(k, v)| (k.clone(), v.clone()))
        .collect();
    for p in active {
        trimmed.insert(p.pub_key.clone(), p);
    }
    state.players = trimmed;
}

/// Perform a provably commutative, associative, and idempotent CRDT join of two `RoomState`s.
///
/// Exact parity with Go `sim.Merge(a, b)`:
/// - `room_id`: fallback to non-empty `room_id`
/// - `seed`: deterministic lowest non-zero seed
/// - `max_players`: defaults to `MAX_PLAYERS` (5) if `<= 0`
/// - `players`: per-pubkey LWW by `(seq, sha256(signing_payload))`, trimmed to `max_players`
///   ordered by `(joined_wave, pub_key)` ascending
/// - `waves`: per-wave, per-pubkey LWW by `(rev, ready, force_launch, sha256(signing_payload))`
pub fn merge(a: &RoomState, b: &RoomState) -> RoomState {
    if a.epoch > b.epoch {
        return a.clone();
    }
    if b.epoch > a.epoch {
        return b.clone();
    }

    let room_id = if a.room_id.is_empty() {
        b.room_id.clone()
    } else {
        a.room_id.clone()
    };

    let seed = match (a.seed, b.seed) {
        (0, sb) => sb,
        (sa, 0) => sa,
        (sa, sb) => sa.min(sb),
    };

    let max_players = match (a.max_players > 0, b.max_players > 0) {
        (false, false) => MAX_PLAYERS,
        (false, true) => b.max_players,
        (true, false) => a.max_players,
        (true, true) => a.max_players.min(b.max_players),
    };

    let mut out = RoomState {
        room_id: room_id.clone(),
        epoch: a.epoch,
        seed,
        max_players,
        players: a.players.clone(),
        waves: a.waves.clone(),
    };

    for (pk, bp) in &b.players {
        match out.players.get(pk) {
            None => {
                out.players.insert(pk.clone(), bp.clone());
            }
            Some(ap) => {
                if player_info_better(bp, ap, &room_id) {
                    out.players.insert(pk.clone(), bp.clone());
                }
            }
        }
    }
    trim_players_to_cap(&mut out);

    for (&w, bwm) in &b.waves {
        let owm = out.waves.entry(w).or_default();
        for (pk, bplan) in bwm {
            match owm.get(pk) {
                None => {
                    owm.insert(pk.clone(), bplan.clone());
                }
                Some(aplan) => {
                    if wave_plan_better(bplan, aplan, &room_id) {
                        owm.insert(pk.clone(), bplan.clone());
                    }
                }
            }
        }
    }

    out
}

/// Optional room parameters stored in Freenet contract `Parameters`.
/// Accepts either empty parameters, JSON `{"room_id": "..."}`, or a raw UTF-8 room ID string.
pub fn parse_expected_room_id(params_bytes: &[u8]) -> Result<Option<String>, String> {
    if params_bytes.is_empty() {
        return Ok(None);
    }
    #[derive(Deserialize)]
    struct RoomParams {
        #[serde(default)]
        room_id: String,
    }
    if let Ok(parsed) = serde_json::from_slice::<RoomParams>(params_bytes) {
        if parsed.room_id.is_empty() {
            return Ok(None);
        }
        return Ok(Some(parsed.room_id));
    }
    let s = std::str::from_utf8(params_bytes)
        .map_err(|e| format!("invalid utf-8 room parameters: {e}"))?
        .trim();
    if s.is_empty() {
        Ok(None)
    } else {
        Ok(Some(s.to_owned()))
    }
}

/// Validate a `RoomState` structurally and cryptographically:
/// - non-empty `room_id` (and matches `expected_room_id` when specified by contract parameters)
/// - player count does not exceed `max_players` (or `MAX_PLAYERS` if `<= 0`)
/// - every `PlayerInfo` has matching map key and valid Ed25519 signature over `room_id`
/// - every `PlayerWavePlan` has `wave >= 1`, matching map keys/wave, and valid Ed25519 signature
pub fn validate_room_state(
    state: &RoomState,
    expected_room_id: Option<&str>,
) -> Result<(), String> {
    if state.room_id.is_empty() {
        return Err("room_id must not be empty".to_owned());
    }
    if let Some(expected) = expected_room_id {
        if state.room_id != expected {
            return Err(format!(
                "room_id mismatch: expected {:?}, got {:?}",
                expected, state.room_id
            ));
        }
    }

    let cap_n = if state.max_players <= 0 {
        MAX_PLAYERS as usize
    } else {
        state.max_players as usize
    };
    let left_at = effective_left_waves(state);
    let active_count = state
        .players
        .keys()
        .filter(|pk| !left_at.contains_key(*pk))
        .count();
    if active_count > cap_n {
        return Err(format!(
            "active player count {} exceeds max_players {}",
            active_count, cap_n
        ));
    }

    for (pk, player) in &state.players {
        if pk != &player.pub_key {
            return Err(format!(
                "player map key {:?} does not match pub_key {:?}",
                pk, player.pub_key
            ));
        }
        if player.kicked_wave < 0 {
            return Err(format!(
                "invalid negative kicked_wave {} for player {pk}",
                player.kicked_wave
            ));
        }
        if player.left_wave < 0 {
            return Err(format!(
                "invalid negative left_wave {} for player {pk}",
                player.left_wave
            ));
        }
        for (target, &wave) in &player.evicted {
            if wave < 1 {
                return Err(format!(
                    "invalid evicted wave {} for target {target} by player {pk}",
                    wave
                ));
            }
            if target == pk {
                return Err(format!("player {pk} cannot self-evict in evicted map"));
            }
        }
        if !verify_player_info(&state.room_id, player) {
            return Err(format!("invalid Ed25519 signature for player {pk}"));
        }
    }

    for (&wave, plans) in &state.waves {
        if wave < 1 {
            return Err(format!("invalid wave number {wave}"));
        }
        for (pk, plan) in plans {
            if pk != &plan.pub_key {
                return Err(format!(
                    "wave {wave} map key {:?} does not match pub_key {:?}",
                    pk, plan.pub_key
                ));
            }
            if plan.wave != wave {
                return Err(format!(
                    "wave plan for {pk} has wave {}, expected {wave}",
                    plan.wave
                ));
            }
            if !verify_wave_plan(&state.room_id, plan) {
                return Err(format!(
                    "invalid Ed25519 signature for wave {wave} plan of {pk}"
                ));
            }
        }
    }

    Ok(())
}

/// Freenet `ContractInterface` implementation for `freenet-td`.
#[cfg(feature = "freenet-contract")]
pub mod freenet_contract {
    use freenet_stdlib::prelude::{
        contract, ContractError, ContractInterface, Parameters, RelatedContracts, State,
        StateDelta, StateSummary as FreenetStateSummary, UpdateData, UpdateModification,
        ValidateResult,
    };

    use crate::{
        merge, parse_expected_room_id, validate_room_state, RoomState,
        StateSummary as RoomSummary,
    };

    /// Freenet smart contract entrypoint for `freenet-td`.
    pub struct FreenetTdContract;

    fn decode_room_state(bytes: &[u8]) -> Result<RoomState, ContractError> {
        serde_json::from_slice(bytes).map_err(|e| ContractError::Deser(e.to_string()))
    }

    fn apply_incoming(
        current: Option<RoomState>,
        incoming_bytes: &[u8],
        expected_room_id: Option<&str>,
    ) -> Result<Option<RoomState>, ContractError> {
        if incoming_bytes.is_empty() {
            return Ok(current);
        }
        let incoming = decode_room_state(incoming_bytes)?;
        validate_room_state(&incoming, expected_room_id)
            .map_err(|reason| ContractError::InvalidUpdateWithInfo { reason })?;

        match current {
            None => Ok(Some(incoming)),
            Some(cur) => {
                if !cur.room_id.is_empty()
                    && !incoming.room_id.is_empty()
                    && cur.room_id != incoming.room_id
                {
                    return Err(ContractError::InvalidUpdateWithInfo {
                        reason: format!(
                            "incoming room_id {:?} does not match state room_id {:?}",
                            incoming.room_id, cur.room_id
                        ),
                    });
                }
                Ok(Some(merge(&cur, &incoming)))
            }
        }
    }

    #[contract]
    impl ContractInterface for FreenetTdContract {
        fn validate_state(
            parameters: Parameters<'static>,
            state: State<'static>,
            _related: RelatedContracts<'static>,
        ) -> Result<ValidateResult, ContractError> {
            let expected_room_id = parse_expected_room_id(parameters.as_ref())
                .map_err(ContractError::Deser)?;
            if state.as_ref().is_empty() {
                return Ok(ValidateResult::Invalid);
            }
            let room = decode_room_state(state.as_ref())?;
            match validate_room_state(&room, expected_room_id.as_deref()) {
                Ok(()) => Ok(ValidateResult::Valid),
                Err(_) => Ok(ValidateResult::Invalid),
            }
        }

        fn update_state(
            parameters: Parameters<'static>,
            state: State<'static>,
            data: Vec<UpdateData<'static>>,
        ) -> Result<UpdateModification<'static>, ContractError> {
            let expected_room_id = parse_expected_room_id(parameters.as_ref())
                .map_err(ContractError::Deser)?;

            let mut merged: Option<RoomState> = if state.as_ref().is_empty() {
                None
            } else {
                let current = decode_room_state(state.as_ref())?;
                validate_room_state(&current, expected_room_id.as_deref())
                    .map_err(|reason| ContractError::InvalidUpdateWithInfo { reason })?;
                Some(current)
            };

            for update in data {
                match update {
                    UpdateData::State(incoming) => {
                        merged =
                            apply_incoming(merged, incoming.as_ref(), expected_room_id.as_deref())?;
                    }
                    UpdateData::Delta(delta) => {
                        merged =
                            apply_incoming(merged, delta.as_ref(), expected_room_id.as_deref())?;
                    }
                    UpdateData::StateAndDelta {
                        state: incoming_state,
                        delta: incoming_delta,
                    } => {
                        merged = apply_incoming(
                            merged,
                            incoming_state.as_ref(),
                            expected_room_id.as_deref(),
                        )?;
                        merged = apply_incoming(
                            merged,
                            incoming_delta.as_ref(),
                            expected_room_id.as_deref(),
                        )?;
                    }
                    _ => {}
                }
            }

            let final_state = merged.ok_or(ContractError::InvalidState)?;
            validate_room_state(&final_state, expected_room_id.as_deref())
                .map_err(|reason| ContractError::InvalidUpdateWithInfo { reason })?;

            let encoded = serde_json::to_vec(&final_state)
                .map_err(|e| ContractError::Deser(e.to_string()))?;
            Ok(UpdateModification::valid(State::from(encoded)))
        }

        fn summarize_state(
            _parameters: Parameters<'static>,
            state: State<'static>,
        ) -> Result<FreenetStateSummary<'static>, ContractError> {
            if state.as_ref().is_empty() {
                let empty = serde_json::to_vec(&RoomSummary::default())
                    .map_err(|e| ContractError::Deser(e.to_string()))?;
                return Ok(FreenetStateSummary::from(empty));
            }
            let room = decode_room_state(state.as_ref())?;
            let summary = room.summarize();
            let encoded =
                serde_json::to_vec(&summary).map_err(|e| ContractError::Deser(e.to_string()))?;
            Ok(FreenetStateSummary::from(encoded))
        }

        fn get_state_delta(
            _parameters: Parameters<'static>,
            state: State<'static>,
            summary: FreenetStateSummary<'static>,
        ) -> Result<StateDelta<'static>, ContractError> {
            if state.as_ref().is_empty() {
                return Ok(StateDelta::from(Vec::new()));
            }
            let room = decode_room_state(state.as_ref())?;
            let remote_summary: RoomSummary = if summary.as_ref().is_empty() {
                RoomSummary::default()
            } else {
                serde_json::from_slice(summary.as_ref())
                    .map_err(|e| ContractError::Deser(e.to_string()))?
            };

            let delta = room.delta(&remote_summary);
            if delta.epoch <= remote_summary.epoch
                && delta.players.is_empty()
                && delta.waves.is_empty()
            {
                // Freenet contract requirement: return a 0-byte delta when the peer is already converged.
                return Ok(StateDelta::from(Vec::new()));
            }
            let encoded =
                serde_json::to_vec(&delta).map_err(|e| ContractError::Deser(e.to_string()))?;
            Ok(StateDelta::from(encoded))
        }
    }
}

#[cfg(feature = "freenet-contract")]
pub use freenet_contract::FreenetTdContract;

#[cfg(test)]
mod tests {
    use super::*;
    use ed25519_dalek::{Signer, SigningKey};

    struct TestIdentity {
        signing_key: SigningKey,
        pub_key_hex: String,
    }

    impl TestIdentity {
        fn from_seed(seed_byte: u8) -> Self {
            let signing_key = SigningKey::from_bytes(&[seed_byte; 32]);
            let pub_key_hex = hex::encode(signing_key.verifying_key().to_bytes());
            Self {
                signing_key,
                pub_key_hex,
            }
        }

        fn sign_player(&self, room_id: &str, mut info: PlayerInfo) -> PlayerInfo {
            info.pub_key = self.pub_key_hex.clone();
            let payload = info.signing_payload(room_id);
            let sig = self.signing_key.sign(&payload);
            info.sig = hex::encode(sig.to_bytes());
            info
        }

        fn sign_plan(&self, room_id: &str, mut plan: PlayerWavePlan) -> PlayerWavePlan {
            plan.pub_key = self.pub_key_hex.clone();
            let payload = plan.signing_payload(room_id);
            let sig = self.signing_key.sign(&payload);
            plan.sig = hex::encode(sig.to_bytes());
            plan
        }
    }

    fn make_signed_state(
        id: &TestIdentity,
        room_id: &str,
        seed: u64,
        name: &str,
        color_idx: i64,
        rev: u64,
        x: i64,
        y: i64,
        ready: bool,
        force_launch: bool,
    ) -> RoomState {
        let mut r = RoomState::new(room_id, seed);
        let p = id.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id.pub_key_hex.clone(),
                name: name.to_owned(),
                color_idx,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: BTreeMap::new(),
                seq: 1,
                sig: String::new(),
            },
        );
        assert!(p.verify(room_id));
        r.players.insert(p.pub_key.clone(), p);

        let wp = id.sign_plan(
            room_id,
            PlayerWavePlan {
                pub_key: id.pub_key_hex.clone(),
                wave: 1,
                rev,
                actions: vec![Action {
                    kind: "build".to_owned(),
                    x,
                    y,
                    tower: "pulse".to_owned(),
                }],
                ready,
                force_launch,
                ping: None,
                sig: String::new(),
            },
        );
        assert!(wp.verify(room_id));
        r.waves
            .entry(1)
            .or_default()
            .insert(id.pub_key_hex.clone(), wp);
        r
    }

    #[test]
    fn test_crdt_commutativity_associativity_idempotency() {
        let id_a = TestIdentity::from_seed(1);
        let id_b = TestIdentity::from_seed(2);
        let id_c = TestIdentity::from_seed(3);

        let room_id = "fortress-alpha";
        let seed = seed_from_string(room_id);

        let s_a = make_signed_state(&id_a, room_id, seed, "Alice", 0, 2, 4, 4, true, false);
        let s_b = make_signed_state(&id_b, room_id, seed, "Bob", 1, 1, 6, 6, false, false);
        let s_c = make_signed_state(&id_c, room_id, seed, "Cara", 2, 3, 8, 8, true, true);

        // Commutativity: merge(A, B) == merge(B, A)
        let ab = merge(&s_a, &s_b);
        let ba = merge(&s_b, &s_a);
        assert_eq!(ab, ba);
        assert_eq!(
            serde_json::to_string(&ab).unwrap(),
            serde_json::to_string(&ba).unwrap()
        );

        // Associativity: merge(merge(A, B), C) == merge(A, merge(B, C))
        let ab_c = merge(&merge(&s_a, &s_b), &s_c);
        let a_bc = merge(&s_a, &merge(&s_b, &s_c));
        assert_eq!(ab_c, a_bc);
        assert_eq!(
            serde_json::to_string(&ab_c).unwrap(),
            serde_json::to_string(&a_bc).unwrap()
        );

        // Idempotency: merge(A, A) == A
        let aa = merge(&s_a, &s_a);
        assert_eq!(aa, s_a);
    }

    #[test]
    fn test_tie_breaks_for_concurrent_same_seq_and_rev() {
        let id_a = TestIdentity::from_seed(10);
        let room_id = "tie-room";

        // Two concurrent RoomStates for the SAME player with same seq, same rev, different seeds.
        let mut s1 = make_signed_state(&id_a, room_id, 999, "Alpha", 0, 5, 3, 4, false, false);
        let mut s2 = make_signed_state(&id_a, room_id, 123, "Beta", 0, 5, 3, 4, true, false);

        // Also test same-rev, same-ready, different force_launch in wave 2.
        let wp1 = id_a.sign_plan(
            room_id,
            PlayerWavePlan {
                pub_key: id_a.pub_key_hex.clone(),
                wave: 2,
                rev: 7,
                actions: vec![],
                ready: true,
                force_launch: false,
                ping: None,
                sig: String::new(),
            },
        );
        let wp2 = id_a.sign_plan(
            room_id,
            PlayerWavePlan {
                pub_key: id_a.pub_key_hex.clone(),
                wave: 2,
                rev: 7,
                actions: vec![],
                ready: true,
                force_launch: true,
                ping: None,
                sig: String::new(),
            },
        );
        s1.waves
            .entry(2)
            .or_default()
            .insert(id_a.pub_key_hex.clone(), wp1);
        s2.waves
            .entry(2)
            .or_default()
            .insert(id_a.pub_key_hex.clone(), wp2);

        // Wave 3: same rev, ready, force_launch -> breaks by sha256(signing_payload).
        let wp3a = id_a.sign_plan(
            room_id,
            PlayerWavePlan {
                pub_key: id_a.pub_key_hex.clone(),
                wave: 3,
                rev: 1,
                actions: vec![Action {
                    kind: "build".to_owned(),
                    x: 1,
                    y: 2,
                    tower: "wall".to_owned(),
                }],
                ready: false,
                force_launch: false,
                ping: None,
                sig: String::new(),
            },
        );
        let wp3b = id_a.sign_plan(
            room_id,
            PlayerWavePlan {
                pub_key: id_a.pub_key_hex.clone(),
                wave: 3,
                rev: 1,
                actions: vec![Action {
                    kind: "build".to_owned(),
                    x: 9,
                    y: 9,
                    tower: "sniper".to_owned(),
                }],
                ready: false,
                force_launch: false,
                ping: None,
                sig: String::new(),
            },
        );
        s1.waves
            .entry(3)
            .or_default()
            .insert(id_a.pub_key_hex.clone(), wp3a);
        s2.waves
            .entry(3)
            .or_default()
            .insert(id_a.pub_key_hex.clone(), wp3b);

        let m12 = merge(&s1, &s2);
        let m21 = merge(&s2, &s1);
        assert_eq!(m12, m21, "tie-break merge must be strictly commutative");

        // Lowest non-zero seed wins
        assert_eq!(m12.seed, 123);
        // Wave 1: Ready=true beats Ready=false at equal Rev
        assert!(m12.waves[&1][&id_a.pub_key_hex].ready);
        // Wave 2: ForceLaunch=true beats ForceLaunch=false at equal Rev & Ready
        assert!(m12.waves[&2][&id_a.pub_key_hex].force_launch);
    }

    #[test]
    fn test_room_id_fallback_seed_and_max_players_cap() {
        let room_id = "cap-room";
        let mut s_empty = RoomState::default();
        s_empty.seed = 0;

        let mut s_full = RoomState::new(room_id, 42);
        s_full.max_players = 3;

        // Add 5 players with mixed joined_wave values.
        let mut ids = Vec::new();
        for i in 0..5u8 {
            let id = TestIdentity::from_seed(50 + i);
            let joined_wave = if i < 2 { 2 } else { 1 };
            let p = id.sign_player(
                room_id,
                PlayerInfo {
                    pub_key: id.pub_key_hex.clone(),
                    name: format!("P{i}"),
                    color_idx: i as i64,
                    joined_wave,
                    kicked_wave: 0,
                    left_wave: 0,
                    evicted: BTreeMap::new(),
                    seq: 1,
                    sig: String::new(),
                },
            );
            s_full.players.insert(p.pub_key.clone(), p);
            ids.push((joined_wave, id.pub_key_hex.clone()));
        }

        let merged = merge(&s_empty, &s_full);
        assert_eq!(merged.room_id, room_id);
        assert_eq!(merged.seed, 42);
        assert_eq!(merged.max_players, 3);
        assert_eq!(merged.players.len(), 3);

        // Expected survivors: sorted by (joined_wave, pub_key), first 3 (all three joined_wave == 1).
        ids.sort();
        for (_, pk) in &ids[..3] {
            assert!(merged.players.contains_key(pk));
        }
        for (_, pk) in &ids[3..] {
            assert!(!merged.players.contains_key(pk));
        }
    }

    #[test]
    fn test_delta_sync_round_trip() {
        let id_a = TestIdentity::from_seed(11);
        let id_b = TestIdentity::from_seed(12);
        let room_id = "delta-room";
        let seed = seed_from_string(room_id);

        let s_a = make_signed_state(&id_a, room_id, seed, "Alice", 0, 2, 4, 4, true, false);
        let s_b = make_signed_state(&id_b, room_id, seed, "Bob", 1, 1, 6, 6, false, false);

        let ab = merge(&s_a, &s_b);

        // Sync A -> B using summary & delta
        let delta_a_for_b = s_a.delta(&s_b.summarize());
        assert!(delta_a_for_b.players.contains_key(&id_a.pub_key_hex));
        assert!(!delta_a_for_b.players.contains_key(&id_b.pub_key_hex));
        let synced_b = merge(&s_b, &delta_a_for_b);
        assert_eq!(synced_b, ab);

        // Once converged, delta should contain no players or waves.
        let empty_delta = ab.delta(&synced_b.summarize());
        assert!(empty_delta.players.is_empty());
        assert!(empty_delta.waves.is_empty());
    }

    #[test]
    fn test_ed25519_signature_validation_and_tamper_rejection() {
        let id = TestIdentity::from_seed(77);
        let room_id = "sig-room";

        let p = id.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id.pub_key_hex.clone(),
                name: "Alice <A&B>".to_owned(),
                color_idx: 2,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: BTreeMap::new(),
                seq: 3,
                sig: String::new(),
            },
        );
        assert!(verify_player_info(room_id, &p));
        assert!(!verify_player_info("other-room", &p));

        let mut tampered_p = p.clone();
        tampered_p.name = "Mallory".to_owned();
        assert!(!verify_player_info(room_id, &tampered_p));

        let mut bad_sig_p = p.clone();
        bad_sig_p.sig = "not-hex".to_owned();
        assert!(!verify_player_info(room_id, &bad_sig_p));

        let wp = id.sign_plan(
            room_id,
            PlayerWavePlan {
                pub_key: id.pub_key_hex.clone(),
                wave: 2,
                rev: 4,
                actions: vec![
                    Action {
                        kind: "build".to_owned(),
                        x: 5,
                        y: 6,
                        tower: "mortar".to_owned(),
                    },
                    Action {
                        kind: "sell".to_owned(),
                        x: 5,
                        y: 6,
                        tower: String::new(), // omitted in JSON!
                    },
                ],
                ready: true,
                force_launch: false,
                ping: Some(MapPing {
                    x: 10,
                    y: 7,
                    text: "Hold <here> & frost!".to_owned(),
                }),
                sig: String::new(),
            },
        );
        assert!(verify_wave_plan(room_id, &wp));
        assert!(!verify_wave_plan("other-room", &wp));

        let mut tampered_wp = wp.clone();
        tampered_wp.force_launch = true;
        assert!(!verify_wave_plan(room_id, &tampered_wp));

        // Verify exact Go JSON canonical field order & HTML escaping in signing payloads
        let p_payload = String::from_utf8(p.signing_payload(room_id)).unwrap();
        assert_eq!(
            p_payload,
            format!(
                r#"{{"room_id":"sig-room","pub_key":"{}","name":"Alice \u003cA\u0026B\u003e","color_idx":2,"joined_wave":1,"seq":3}}"#,
                id.pub_key_hex
            )
        );

        let wp_payload = String::from_utf8(wp.signing_payload(room_id)).unwrap();
        assert_eq!(
            wp_payload,
            format!(
                r#"{{"room_id":"sig-room","pub_key":"{}","wave":2,"rev":4,"actions":[{{"kind":"build","x":5,"y":6,"tower":"mortar"}},{{"kind":"sell","x":5,"y":6}}],"ready":true,"force_launch":false,"ping":{{"x":10,"y":7,"text":"Hold \u003chere\u003e \u0026 frost!"}}}}"#,
                id.pub_key_hex
            )
        );
    }

    #[test]
    fn test_go_wire_json_compatibility_string_wave_keys_and_nulls() {
        // Simulate JSON emitted by Go where waves has stringified int keys and actions/players can be null.
        let go_json = r#"{
            "room_id": "neon-bastion",
            "seed": 12345,
            "max_players": 5,
            "players": null,
            "waves": {
                "1": {
                    "deadbeef": {
                        "pub_key": "deadbeef",
                        "wave": 1,
                        "rev": 2,
                        "actions": null,
                        "ready": true,
                        "force_launch": false
                    }
                }
            }
        }"#;

        let parsed: RoomState = serde_json::from_str(go_json).unwrap();
        assert_eq!(parsed.room_id, "neon-bastion");
        assert!(parsed.players.is_empty());
        assert_eq!(parsed.waves[&1]["deadbeef"].rev, 2);
        assert!(parsed.waves[&1]["deadbeef"].actions.is_empty());

        // Re-serialize and ensure wave key is stringified `"1"` and empty `sig`/`ping` are omitted.
        let reencoded = serde_json::to_string(&parsed).unwrap();
        assert!(reencoded.contains(r#""waves":{"1":{"deadbeef":"#));
        assert!(!reencoded.contains(r#""sig""#));
        assert!(!reencoded.contains(r#""ping""#));
    }

    #[test]
    fn test_go_signed_golden_vector() {
        // Real JSON & Ed25519 signatures produced by Go `crypto/ed25519` + `encoding/json.Marshal`
        // matching `internal/sim/types.go` (including HTML escaping of `<`, `>`, `&` and omitempty).
        let go_signed_json = r#"{"room_id":"fortress-alpha","seed":5085183240412519982,"max_players":5,"players":{"197f6b23e16c8532c6abc838facd5ea789be0c76b2920334039bfa8b3d368d61":{"pub_key":"197f6b23e16c8532c6abc838facd5ea789be0c76b2920334039bfa8b3d368d61","name":"Alice \u003cA\u0026B\u003e","color_idx":0,"joined_wave":1,"seq":3,"sig":"2f41173250ba4240b558e454312150d05b5f0c108044efd300d0134789a5f63e44dd3714eae297e93bb51575a876af75dfcdfb1742adfef6ca04c836e2a4a30d"}},"waves":{"1":{"197f6b23e16c8532c6abc838facd5ea789be0c76b2920334039bfa8b3d368d61":{"pub_key":"197f6b23e16c8532c6abc838facd5ea789be0c76b2920334039bfa8b3d368d61","wave":1,"rev":4,"actions":[{"kind":"build","x":4,"y":6,"tower":"pulse"},{"kind":"sell","x":4,"y":6}],"ready":true,"force_launch":false,"ping":{"x":8,"y":6,"text":"Defend \u003ctop\u003e \u0026 mid!"},"sig":"b399ec99950af5d33eda249f9d66ac78f3d5939a19ed8d0395147ff9979577be288313e8645a76293bc266a08776ec751c581d2a098009506c88145831f63d05"}}}}"#;

        let state: RoomState = serde_json::from_str(go_signed_json).unwrap();
        assert_eq!(state.seed, seed_from_string("fortress-alpha"));
        assert_eq!(
            validate_room_state(&state, Some("fortress-alpha")),
            Ok(())
        );
    }

    #[cfg(feature = "freenet-contract")]
    #[test]
    fn test_freenet_contract_interface_end_to_end() {
        use freenet_stdlib::prelude::{
            ContractInterface, Parameters, RelatedContracts, State, StateDelta, UpdateData,
            ValidateResult,
        };

        let id_a = TestIdentity::from_seed(21);
        let id_b = TestIdentity::from_seed(22);
        let room_id = "freenet-arena";
        let seed = seed_from_string(room_id);
        let params = Parameters::from(format!(r#"{{"room_id":"{room_id}"}}"#).into_bytes());

        let s_a = make_signed_state(&id_a, room_id, seed, "Alice", 0, 1, 3, 5, true, false);
        let s_b = make_signed_state(&id_b, room_id, seed, "Bob", 1, 2, 7, 8, false, false);

        let bytes_a = serde_json::to_vec(&s_a).unwrap();
        let bytes_b = serde_json::to_vec(&s_b).unwrap();

        // 1. validate_state accepts valid signed state
        let res = FreenetTdContract::validate_state(
            params.clone(),
            State::from(bytes_a.clone()),
            RelatedContracts::default(),
        )
        .unwrap();
        assert_eq!(res, ValidateResult::Valid);

        // 2. validate_state rejects wrong room_id parameter
        let wrong_params = Parameters::from(b"other-room".to_vec());
        let res = FreenetTdContract::validate_state(
            wrong_params,
            State::from(bytes_a.clone()),
            RelatedContracts::default(),
        )
        .unwrap();
        assert_eq!(res, ValidateResult::Invalid);

        // 3. validate_state rejects tampered signature
        let mut tampered = s_a.clone();
        tampered.players.get_mut(&id_a.pub_key_hex).unwrap().name = "Eve".to_owned();
        let res = FreenetTdContract::validate_state(
            params.clone(),
            State::from(serde_json::to_vec(&tampered).unwrap()),
            RelatedContracts::default(),
        )
        .unwrap();
        assert_eq!(res, ValidateResult::Invalid);

        // 4. summarize_state + get_state_delta + update_state round-trip
        let summary_b =
            FreenetTdContract::summarize_state(params.clone(), State::from(bytes_b.clone()))
                .unwrap();
        let delta_a_to_b = FreenetTdContract::get_state_delta(
            params.clone(),
            State::from(bytes_a.clone()),
            summary_b,
        )
        .unwrap();
        assert!(!delta_a_to_b.as_ref().is_empty());

        let mod_b = FreenetTdContract::update_state(
            params.clone(),
            State::from(bytes_b.clone()),
            vec![UpdateData::Delta(delta_a_to_b)],
        )
        .unwrap();
        let merged_state_bytes = mod_b.unwrap_valid();
        let merged_room: RoomState = serde_json::from_slice(merged_state_bytes.as_ref()).unwrap();
        assert_eq!(merged_room, merge(&s_a, &s_b));

        // 5. Converged peer receives an empty 0-byte delta!
        let summary_merged = FreenetTdContract::summarize_state(
            params.clone(),
            merged_state_bytes.clone(),
        )
        .unwrap();
        let converged_delta = FreenetTdContract::get_state_delta(
            params.clone(),
            merged_state_bytes.clone(),
            summary_merged,
        )
        .unwrap();
        assert!(
            converged_delta.as_ref().is_empty(),
            "converged peer must receive empty 0-byte delta"
        );

        // 6. Applying an empty 0-byte delta is a clean no-op
        let mod_noop = FreenetTdContract::update_state(
            params.clone(),
            merged_state_bytes.clone(),
            vec![UpdateData::Delta(StateDelta::from(Vec::new()))],
        )
        .unwrap();
        assert_eq!(
            mod_noop.unwrap_valid().as_ref(),
            merged_state_bytes.as_ref()
        );

        // 7. update_state rejects unsigned/tampered delta
        let bad_update = FreenetTdContract::update_state(
            params,
            merged_state_bytes,
            vec![UpdateData::Delta(StateDelta::from(
                serde_json::to_vec(&tampered).unwrap(),
            ))],
        );
        assert!(bad_update.is_err());
    }

    #[test]
    fn test_kicked_wave_validation_and_active_cap() {
        let room_id = "kick-contract-room";
        let seed = seed_from_string(room_id);
        let id_a = TestIdentity::from_seed(31);
        let id_b = TestIdentity::from_seed(32);
        let id_c = TestIdentity::from_seed(33);

        let mut state = RoomState::new(room_id, seed);
        state.max_players = 2;

        // Player A kicked on wave 2; Players B and C are active (2 active <= max_players 2).
        let p_a = id_a.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_a.pub_key_hex.clone(),
                name: "Alice".to_owned(),
                color_idx: 0,
                joined_wave: 1,
                kicked_wave: 2,
                left_wave: 0,
                evicted: BTreeMap::new(),
                seq: 2,
                sig: String::new(),
            },
        );
        let p_b = id_b.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_b.pub_key_hex.clone(),
                name: "Bob".to_owned(),
                color_idx: 1,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: BTreeMap::new(),
                seq: 1,
                sig: String::new(),
            },
        );
        let p_c = id_c.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_c.pub_key_hex.clone(),
                name: "Cara".to_owned(),
                color_idx: 0,
                joined_wave: 2,
                kicked_wave: 0,
                left_wave: 0,
                evicted: BTreeMap::new(),
                seq: 1,
                sig: String::new(),
            },
        );
        state.players.insert(p_a.pub_key.clone(), p_a.clone());
        state.players.insert(p_b.pub_key.clone(), p_b);
        state.players.insert(p_c.pub_key.clone(), p_c);

        assert_eq!(validate_room_state(&state, Some(room_id)), Ok(()));
        assert!(
            String::from_utf8(p_a.signing_payload(room_id))
                .unwrap()
                .contains(r#""kicked_wave":2"#)
        );

        // Negative kicked_wave must be rejected.
        let mut bad_state = state.clone();
        let p_bad = id_a.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_a.pub_key_hex.clone(),
                name: "Alice".to_owned(),
                color_idx: 0,
                joined_wave: 1,
                kicked_wave: -1,
                left_wave: 0,
                evicted: BTreeMap::new(),
                seq: 3,
                sig: String::new(),
            },
        );
        bad_state.players.insert(p_bad.pub_key.clone(), p_bad);
        assert!(validate_room_state(&bad_state, Some(room_id)).is_err());
    }

    #[test]
    fn test_disconnect_left_wave_and_peer_eviction_validation() {
        let room_id = "dc-contract-room";
        let seed = seed_from_string(room_id);
        let id_a = TestIdentity::from_seed(41);
        let id_b = TestIdentity::from_seed(42);
        let id_c = TestIdentity::from_seed(43);

        // 3-player partition: A and C both evict B on wave 2; B evicts A and C on wave 2.
        // Majority (A & C) wins: only B is evicted!
        let mut state = RoomState::new(room_id, seed);
        state.max_players = 2;

        let mut ev_a = BTreeMap::new();
        ev_a.insert(id_b.pub_key_hex.clone(), 2);
        let p_a = id_a.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_a.pub_key_hex.clone(),
                name: "Alice".to_owned(),
                color_idx: 0,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: ev_a,
                seq: 2,
                sig: String::new(),
            },
        );

        let mut ev_b = BTreeMap::new();
        ev_b.insert(id_a.pub_key_hex.clone(), 2);
        ev_b.insert(id_c.pub_key_hex.clone(), 2);
        let p_b = id_b.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_b.pub_key_hex.clone(),
                name: "Bob".to_owned(),
                color_idx: 1,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: ev_b,
                seq: 2,
                sig: String::new(),
            },
        );

        let mut ev_c = BTreeMap::new();
        ev_c.insert(id_b.pub_key_hex.clone(), 2);
        let p_c = id_c.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_c.pub_key_hex.clone(),
                name: "Cara".to_owned(),
                color_idx: 2,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: ev_c,
                seq: 2,
                sig: String::new(),
            },
        );

        state.players.insert(p_a.pub_key.clone(), p_a.clone());
        state.players.insert(p_b.pub_key.clone(), p_b);
        state.players.insert(p_c.pub_key.clone(), p_c);

        let left = effective_left_waves(&state);
        assert_eq!(left.get(&id_b.pub_key_hex), Some(&2));
        assert!(!left.contains_key(&id_a.pub_key_hex));
        assert!(!left.contains_key(&id_c.pub_key_hex));
        // Only 2 active (A, C) <= max_players 2 -> valid!
        assert_eq!(validate_room_state(&state, Some(room_id)), Ok(()));
        assert!(
            String::from_utf8(p_a.signing_payload(room_id))
                .unwrap()
                .contains(r#""evicted":{"#)
        );

        // Self-eviction in evicted map must be rejected.
        let mut self_ev = BTreeMap::new();
        self_ev.insert(id_a.pub_key_hex.clone(), 1);
        let p_self = id_a.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_a.pub_key_hex.clone(),
                name: "Alice".to_owned(),
                color_idx: 0,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 0,
                evicted: self_ev,
                seq: 3,
                sig: String::new(),
            },
        );
        let mut bad = state.clone();
        bad.players.insert(p_self.pub_key.clone(), p_self);
        assert!(validate_room_state(&bad, Some(room_id)).is_err());

        // Clean LeftWave frees slot and validates.
        let mut left_state = RoomState::new(room_id, seed);
        let p_left = id_a.sign_player(
            room_id,
            PlayerInfo {
                pub_key: id_a.pub_key_hex.clone(),
                name: "Alice".to_owned(),
                color_idx: 0,
                joined_wave: 1,
                kicked_wave: 0,
                left_wave: 1,
                evicted: BTreeMap::new(),
                seq: 2,
                sig: String::new(),
            },
        );
        assert!(
            String::from_utf8(p_left.signing_payload(room_id))
                .unwrap()
                .contains(r#""left_wave":1"#)
        );
        left_state.players.insert(p_left.pub_key.clone(), p_left);
        assert_eq!(validate_room_state(&left_state, Some(room_id)), Ok(()));
    }
}
