<p align="center">
  <img src="web/peerwall-logo.png" alt="PEERWALL" width="760" />
</p>

<h3 align="center">Serverless 3–5 Player Async Co-op Mazing Tower Defense on Freenet</h3>

**PEERWALL** is a 2D retro-neon co-op mazing tower defense built in **Go + Ebitengine** (compiling cleanly to browser WebAssembly) backed by a **Rust CRDT smart contract** for [Freenet](https://freenet.org) — no central server required.

---

## Features
- **Open-Field Neon Mazing:** Shape the enemy path from the Spawn Portals to the Fortress Core with connected cyber-walls, live BFS path preview, and automatic anti-block protection.
- **3–5 Player Async Drop-In:** Each player gets a distinct neon color, Ed25519 identity, and shared-world persistence. Drop in anytime, build/upgrade, drop **Map Pings** (`P`), and hit **Ready** (or **Force Launch** majority to bypass an AFK teammate).
- **Smart Enemy AI & Multi-Player Scaling:**
  - **Danger-Weighted Flankers:** Runners & Disruptors actively detour around heavy Frost/Mortar killboxes (previewed as a dashed amber flank route in Build Mode).
  - **EMP Disruptors & Bosses:** Disruptors jam nearby turrets with EMP lightning; Brutes carry recharging kinetic shields; Dreadnought Bosses regenerate and deploy Swarm escorts on Rage Phase.
  - **Enemy Counter-Attacks & Co-op Repair:** Enemies fire back at nearby walls/turrets and can punch live breaches through your maze. Any teammate can click a damaged unit and press **`R`** to restore it to 100% HP for ~50% of its cost.
  - **1P–5P Difficulty Scaling:** Scales HP, enemy density, pincer spawns, and co-op economy dynamically with active player count.
- **Polished Retro-Arcade Audio & Visuals:** Procedural additive neon bloom, 60 FPS interpolated enemies & parabolic Mortar shells, particle shatter bursts, screen shake, and 23 synthesized retro-arcade sound effects (`ebiten/v2/audio`, zero external audio files).
- **Whole-Room CRDT Restart:** Epoch-based CRDT reset lets any player restart the whole room onto a fresh seeded map for all connected peers.

---

## Quick Start (Browser WASM — Dev Mode)

```powershell
# 1. Build the browser WASM bundle + copy Go's wasm_exec.js
$env:GOOS='js'; $env:GOARCH='wasm'; go build -o web/game.wasm ./cmd/game
Copy-Item (Join-Path (go env GOROOT) 'lib\wasm\wasm_exec.js') web\wasm_exec.js -Force

# 2. Start the local dev static server + CRDT relay (for multi-tab/browser testing without a Freenet node)
go run ./cmd/serve
```

Open **2–5 tabs / Incognito windows / browsers** to:
`http://localhost:8080/#room=peerwall-alpha`

## Quick Start (Native Desktop)

```powershell
go run ./cmd/game
```

## Live on Freenet (Zero Server!)

PEERWALL is published on the **Freenet P2P network** as a Web Container:

- **Freenet Web Container Key:** `HWMcVKMghgSjTizbn982i6b2QQcAV8QGa8yyJ9nUuiD1`
- **Play via your local Freenet node:** `http://127.0.0.1:7509/v1/contract/web/HWMcVKMghgSjTizbn982i6b2QQcAV8QGa8yyJ9nUuiD1/#room=peerwall-alpha`
- **Rust Room Contract Code Hash (`peerwall_contract.wasm`):** `ErvLLyY1k3FSyMbiuyPuGVUXUCXSVW7EQiwA1f6Hu62j`

Any 3–5 friends running a Freenet node can open that URL on their own `127.0.0.1:7509`, enter the same Room ID, and play completely peer-to-peer with zero central server.

## Building & Deploying Yourself on Freenet

On Freenet, `cmd/serve` is not needed at all — the `web/` bundle is hosted as a Freenet Web Container and synced peer-to-peer through the Rust CRDT contract in [`contract/`](contract/src/lib.rs) via `@freenetorg/freenet-stdlib` ([`bridge-src/index.js`](bridge-src/index.js)):

```powershell
# 1. Build the Rust CRDT contract for Freenet
cd contract
rustup target add wasm32-unknown-unknown
cargo build --release --target wasm32-unknown-unknown
Copy-Item target\wasm32-unknown-unknown\release\freenet_td_contract.wasm ..\web\peerwall_contract.wasm -Force

# 2. Bundle the Freenet WebSocket stdlib bridge
cd ..\bridge-src
npm install
.\node_modules\.bin\esbuild index.js --bundle --format=iife --minify --external:ws --outfile=..\web\freenet-bridge.js

# 3. Publish or update on Freenet
cd ..
fdev network website publish .\web\ --key peerwall
```

---

## Controls
- **`1`–`5`**: Select unit (`1` Wall, `2` Pulse, `3` Frost, `4` Mortar, `5` Sniper)
- **`Left Click`**: Build on empty tile / select existing unit
- **`Right Click` / `ESC`**: Inspect unit
- **`U`**: Upgrade selected unit (Lv 1 → 3)
- **`R`**: Repair selected damaged unit to 100% HP (~50% cost, co-op friendly!)
- **`X`**: Sell your selected unit
- **`P`**: Place Map Ping on any tile
- **`Space`**: Toggle Ready (build phase) / Cycle replay speed (`1x / 2x / 4x`)
- **`M`**: Mute / Unmute retro arcade SFX
