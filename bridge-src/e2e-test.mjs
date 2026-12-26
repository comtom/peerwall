import fs from "node:fs";
import crypto from "node:crypto";
import { createRequire } from "node:module";
import { blake3 } from "@noble/hashes/blake3.js";

const require = createRequire(import.meta.url);
const stdlib = require("./node_modules/@freenetorg/freenet-stdlib/dist/src/index.js");
const { ContractCodeT } = require("./node_modules/@freenetorg/freenet-stdlib/dist/src/common.js");
const { RelatedContractsT } = require("./node_modules/@freenetorg/freenet-stdlib/dist/src/client-request.js");

const {
  FreenetWsApi,
  ContractKey,
  ContractContainer,
  ContractType,
  WasmContractV1,
  PutRequest,
  GetRequest,
  UpdateRequest,
  UpdateData,
  UpdateDataType,
  StateUpdate,
} = stdlib;

const enc = new TextEncoder();
const dec = new TextDecoder();

function makeSignedPlayer(roomId, name, colorIdx) {
  const { publicKey, privateKey } = crypto.generateKeyPairSync("ed25519");
  const pubDer = publicKey.export({ type: "spki", format: "der" });
  const pubRaw = pubDer.subarray(pubDer.length - 32);
  const pubHex = Buffer.from(pubRaw).toString("hex");
  const payload = JSON.stringify({
    room_id: roomId,
    pub_key: pubHex,
    name,
    color_idx: colorIdx,
    joined_wave: 1,
    seq: 1,
  });
  const sig = crypto.sign(null, Buffer.from(payload), privateKey).toString("hex");
  return {
    pub_key: pubHex,
    name,
    color_idx: colorIdx,
    joined_wave: 1,
    seq: 1,
    sig,
  };
}

async function connectClient(label, onNotif) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(label + " open timeout")), 8000);
    const api = new FreenetWsApi(new URL("ws://127.0.0.1:7509/v1/contract/command"), {
      onOpen: () => {
        clearTimeout(timer);
        resolve(api);
      },
      onClose: () => {},
      onErr: (e) => console.error(`[${label}] HostError:`, e),
      onContractPut: () => {},
      onContractGet: () => {},
      onContractUpdate: () => {},
      onContractUpdateNotification: (n) => onNotif && onNotif(n),
      onContractNotFound: () => {},
      onSubscribeResponse: () => {},
      onDelegateResponse: () => {},
    });
  });
}

async function main() {
  const wasmBytes = new Uint8Array(fs.readFileSync("../web/peerwall_contract.wasm"));
  const codeHash = blake3(wasmBytes);
  const roomId = `e2e-verify-${Date.now()}`;
  const paramsBytes = enc.encode(JSON.stringify({ room_id: roomId }));
  const combined = new Uint8Array(codeHash.length + paramsBytes.length);
  combined.set(codeHash, 0);
  combined.set(paramsBytes, codeHash.length);
  const instanceId = blake3(combined);
  const key = new ContractKey(instanceId, codeHash);
  console.log("Testing live Freenet room:", roomId, "contract:", key.encode());

  let notifResolve;
  const notifPromise = new Promise((r) => (notifResolve = r));

  const c1 = await connectClient("Client1", (notif) => {
    const u = notif.update;
    const raw = u?.updateData?.state || u?.updateData?.delta || [];
    if (raw.length > 0) {
      notifResolve(dec.decode(Uint8Array.from(raw)));
    }
  });

  // Client 1 PUTs room with Alice
  const alice = makeSignedPlayer(roomId, "Alice", 0);
  const state1 = JSON.stringify({
    room_id: roomId,
    seed: 123456,
    max_players: 5,
    players: { [alice.pub_key]: alice },
    waves: {},
  });
  const code = new ContractCodeT(Array.from(wasmBytes), Array.from(codeHash));
  const container = new ContractContainer(
    ContractType.WasmContractV1,
    new WasmContractV1(code, Array.from(paramsBytes), key)
  );
  const putResp = await c1.put(
    new PutRequest(container, Array.from(enc.encode(state1)), new RelatedContractsT([]), true, false)
  );
  console.log("Client1 PUT ok:", putResp.key.encode());

  // Client 2 connects, GETs room, verifies Alice is there, and UPDATEs with Bob
  const c2 = await connectClient("Client2", null);
  const getResp = await c2.get(new GetRequest(key, false, true, false));
  const got1 = JSON.parse(dec.decode(Uint8Array.from(getResp.state)));
  console.log("Client2 GET players:", Object.values(got1.players).map((p) => p.name));
  if (!got1.players[alice.pub_key]) {
    throw new Error("Client2 GET did not contain Alice!");
  }

  const bob = makeSignedPlayer(roomId, "Bob", 1);
  const state2 = JSON.stringify({
    room_id: roomId,
    seed: 123456,
    max_players: 5,
    players: { [bob.pub_key]: bob },
    waves: {},
  });
  await c2.update(
    new UpdateRequest(key, new UpdateData(UpdateDataType.StateUpdate, new StateUpdate(Array.from(enc.encode(state2)))))
  );
  console.log("Client2 UPDATE (Bob) sent!");

  // Verify Client 1 receives real-time UpdateNotification containing Bob!
  const notifStr = await Promise.race([
    notifPromise,
    new Promise((_, rej) => setTimeout(() => rej(new Error("Notification timeout")), 8000)),
  ]);
  const merged = JSON.parse(notifStr);
  const names = Object.values(merged.players).map((p) => p.name).sort();
  console.log("Client1 received live Freenet UpdateNotification! Players:", names);

  // Also verify GET returns BOTH Alice and Bob merged by our Rust CRDT contract!
  const finalGet = await c2.get(new GetRequest(key, false, false, false));
  const finalState = JSON.parse(dec.decode(Uint8Array.from(finalGet.state)));
  const finalNames = Object.values(finalState.players).map((p) => p.name).sort();
  console.log("Final Freenet contract merged players:", finalNames);
  if (finalNames.join(",") !== "Alice,Bob") {
    throw new Error("Expected merged players Alice,Bob, got " + finalNames.join(","));
  }
  console.log("SUCCESS: Live 2-client Freenet PUT -> GET -> UPDATE -> NOTIFICATION verified!");
  process.exit(0);
}

main().catch((err) => {
  console.error("E2E FAILED:", err);
  process.exit(1);
});
