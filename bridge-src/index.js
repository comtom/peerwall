import {
  FreenetWsApi,
  ContractKey,
  ContractContainer,
  ContractType,
  WasmContractV1,
  PutRequest,
  GetRequest,
  SubscribeRequest,
  UpdateRequest,
  UpdateData,
  UpdateDataType,
  StateUpdate,
} from "@freenetorg/freenet-stdlib";
import { ContractCodeT } from "@freenetorg/freenet-stdlib/common";
import { RelatedContractsT } from "@freenetorg/freenet-stdlib/client-request";
import { blake3 } from "@noble/hashes/blake3.js";

const encoder = new TextEncoder();
const decoder = new TextDecoder();

let api = null;
let connected = false;
let contractWasmBytes = null;
let contractCodeHash = null;

let activeRoom = null; // { roomId, key, keyStr, onUpdate, ready, pendingJson }

function detectFreenetWsUrl() {
  const params = new URLSearchParams(window.location.search);
  const explicit = params.get("freenet_ws");
  if (explicit) {
    return new URL(explicit);
  }
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  if (
    window.location.pathname.includes("/v1/contract/web/") ||
    window.location.port === "7509"
  ) {
    return new URL(`${proto}//${window.location.host}/v1/contract/command`);
  }
  return null;
}

async function ensureContractWasm() {
  if (contractWasmBytes && contractCodeHash) {
    return true;
  }
  const resp = await fetch("./peerwall_contract.wasm");
  if (!resp.ok) {
    throw new Error(`Failed to fetch peerwall_contract.wasm: ${resp.status}`);
  }
  const buf = await resp.arrayBuffer();
  contractWasmBytes = new Uint8Array(buf);
  contractCodeHash = blake3(contractWasmBytes);
  return true;
}

function computeRoomContractKey(roomId) {
  const paramsJson = JSON.stringify({ room_id: roomId });
  const paramsBytes = encoder.encode(paramsJson);
  const combined = new Uint8Array(contractCodeHash.length + paramsBytes.length);
  combined.set(contractCodeHash, 0);
  combined.set(paramsBytes, contractCodeHash.length);
  const instanceId = blake3(combined);
  const key = new ContractKey(instanceId, contractCodeHash);
  return { key, paramsBytes };
}

function bytesToStateString(arr) {
  if (!arr || arr.length === 0) return "";
  return decoder.decode(Uint8Array.from(arr));
}

function deliverStateBytes(bytes) {
  if (!activeRoom || !activeRoom.onUpdate || !bytes || bytes.length === 0) return;
  const text = bytesToStateString(bytes);
  if (text && text.trim().startsWith("{")) {
    activeRoom.onUpdate(text);
  }
}

async function tryAutoConnect() {
  const wsUrl = detectFreenetWsUrl();
  if (!wsUrl) {
    return false;
  }

  try {
    await ensureContractWasm();
  } catch (err) {
    console.warn("[PEERWALL/Freenet] Could not load contract WASM:", err);
    return false;
  }

  const params = new URLSearchParams(window.location.search);
  // IMPORTANT: Pass "" (NOT undefined) when no explicit authToken query param is present!
  // Inside Freenet's opaque-origin sandboxed iframe (sandbox without allow-same-origin),
  // passing undefined causes freenet-stdlib to read `document.cookie`, which throws SecurityError.
  // Passing "" skips document.cookie cleanly; Freenet's parent shell injects the real authToken.
  const authToken = params.get("authToken") || "";

  return new Promise((resolve) => {
    let settled = false;
    const finish = (ok) => {
      if (!settled) {
        settled = true;
        resolve(ok);
      }
    };

    const timer = setTimeout(() => {
      connected = false;
      finish(false);
    }, 3000);

    try {
      api = new FreenetWsApi(
        wsUrl,
        {
          onOpen: () => {
            clearTimeout(timer);
            connected = true;
            console.info("[PEERWALL/Freenet] Connected to Freenet node:", wsUrl.toString());
            finish(true);
          },
          onClose: (code, reason) => {
            clearTimeout(timer);
            connected = false;
            console.warn("[PEERWALL/Freenet] WebSocket closed:", code, reason);
            finish(false);
          },
          onErr: (err) => {
            console.warn("[PEERWALL/Freenet] Host error:", err?.cause || err);
          },
          onContractPut: (resp) => {
            console.info("[PEERWALL/Freenet] PUT confirmed:", resp.key.encode());
          },
          onContractGet: (resp) => {
            if (activeRoom && resp.key.encode() === activeRoom.keyStr) {
              deliverStateBytes(resp.state);
            }
          },
          onContractUpdate: (_resp) => {},
          onContractUpdateNotification: (notif) => {
            if (!activeRoom || notif.key.encode() !== activeRoom.keyStr) return;
            const upd = notif.update;
            if (!upd || !upd.updateData) return;
            if (upd.updateDataType === UpdateDataType.StateUpdate) {
              deliverStateBytes(upd.updateData.state);
            } else if (upd.updateDataType === UpdateDataType.DeltaUpdate) {
              deliverStateBytes(upd.updateData.delta);
            } else if (upd.updateDataType === UpdateDataType.StateAndDeltaUpdate) {
              deliverStateBytes(upd.updateData.state);
              deliverStateBytes(upd.updateData.delta);
            }
          },
          onContractNotFound: (_instanceId) => {},
          onSubscribeResponse: (key, subscribed) => {
            console.info("[PEERWALL/Freenet] Subscribed:", key.encode(), subscribed);
          },
          onDelegateResponse: () => {},
        },
        authToken
      );
    } catch (err) {
      clearTimeout(timer);
      console.warn("[PEERWALL/Freenet] Failed to init FreenetWsApi:", err);
      connected = false;
      finish(false);
    }
  });
}

async function subscribe(roomId, initialJson, onUpdate) {
  if (!connected || !api) return;
  await ensureContractWasm();

  const { key, paramsBytes } = computeRoomContractKey(roomId);
  const keyStr = key.encode();
  activeRoom = {
    roomId,
    key,
    keyStr,
    paramsBytes,
    onUpdate,
    ready: false,
    pendingJson: null,
  };
  console.info(`[PEERWALL/Freenet] Joining room '${roomId}' -> contract ${keyStr}`);

  // 1. Try GET + SUBSCRIBE for an existing room contract first (with fast 5s timeout so new rooms create quickly!)
  try {
    const getResp = await Promise.race([
      api.get(new GetRequest(key, false, true, false)),
      new Promise((_, rej) => setTimeout(() => rej(new Error("GET timeout")), 5000)),
    ]);
    if (getResp && getResp.state && getResp.state.length > 0) {
      deliverStateBytes(getResp.state);
    }
    activeRoom.ready = true;
    // Merge our player info into the existing room contract
    await sendUpdate(key, initialJson);
    if (activeRoom.pendingJson) {
      const pj = activeRoom.pendingJson;
      activeRoom.pendingJson = null;
      await sendUpdate(key, pj);
    }
    return;
  } catch (err) {
    console.info("[PEERWALL/Freenet] Room not found yet, creating via PUT...", err?.message || err);
  }

  // 2. Room doesn't exist yet -> PUT contract + initial signed RoomState & subscribe!
  try {
    const code = new ContractCodeT(
      Array.from(contractWasmBytes),
      Array.from(contractCodeHash)
    );
    const wasmContract = new WasmContractV1(code, Array.from(paramsBytes), key);
    const container = new ContractContainer(ContractType.WasmContractV1, wasmContract);
    const stateBytes = Array.from(encoder.encode(initialJson));

    await api.put(
      new PutRequest(container, stateBytes, new RelatedContractsT([]), true, false)
    );
    // Ensure active subscription is registered
    try {
      await api.subscribe(new SubscribeRequest(key, []));
    } catch (_) {}

    if (activeRoom && activeRoom.keyStr === keyStr) {
      activeRoom.ready = true;
      if (activeRoom.pendingJson) {
        const pj = activeRoom.pendingJson;
        activeRoom.pendingJson = null;
        await sendUpdate(key, pj);
      }
    }
  } catch (err) {
    console.error("[PEERWALL/Freenet] Failed to PUT room contract:", err);
  }
}

async function sendUpdate(key, stateJson) {
  if (!connected || !api || !stateJson) return;
  const bytes = Array.from(encoder.encode(stateJson));
  const data = new UpdateData(UpdateDataType.StateUpdate, new StateUpdate(bytes));
  try {
    await api.update(new UpdateRequest(key, data));
  } catch (err) {
    console.warn("[PEERWALL/Freenet] Update failed:", err?.message || err);
  }
}

function publish(roomId, stateJson) {
  if (!connected || !api || !activeRoom || activeRoom.roomId !== roomId) return;
  if (!activeRoom.ready) {
    activeRoom.pendingJson = stateJson;
    return;
  }
  sendUpdate(activeRoom.key, stateJson);
}

// Safe sandbox-proof helpers so Go WASM never hits an uncaught SecurityError
// inside an opaque-origin iframe (where localStorage / BroadcastChannel throw).
function safeLocalGet(k) {
  try { return window.localStorage ? window.localStorage.getItem(k) || "" : ""; } catch (_) { return ""; }
}
function safeLocalSet(k, v) {
  try { if (window.localStorage) window.localStorage.setItem(k, v); } catch (_) {}
}
function safeSetHash(h) {
  try { if (window.location) window.location.hash = h; } catch (_) {}
}
function safeOpenBC(name) {
  try { return typeof BroadcastChannel !== "undefined" ? new BroadcastChannel(name) : null; } catch (_) { return null; }
}
function safeGetWinName() {
  try { return window.name || ""; } catch (_) { return ""; }
}
function safeSetWinName(v) {
  try { window.name = v; } catch (_) {}
}

window.FreenetTD = {
  tryAutoConnect,
  isConnected: () => connected,
  subscribe: (roomId, initialJson, onUpdate) => {
    // Fire async cleanly so Go's syscall/js never sees a rejected synchronous throw
    subscribe(roomId, initialJson, onUpdate).catch((err) => {
      console.error("[PEERWALL/Freenet] subscribe error:", err);
    });
  },
  publish,
  getRoomContractKey: () => (activeRoom ? activeRoom.keyStr : ""),
  safeLocalGet,
  safeLocalSet,
  safeSetHash,
  safeOpenBC,
  safeGetWinName,
  safeSetWinName,
};
