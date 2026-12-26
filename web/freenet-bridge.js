/**
 * Freenet WebSocket Bridge for PEERWALL (Go/Ebitengine WASM -> local Freenet node).
 *
 * When a local Freenet daemon is running (default: ws://127.0.0.1:7509/v1/contract/command
 * or configured via ?freenet_ws=ws://... & ?contract=<key>), this bridge handles
 * contract GET / PUT / SUBSCRIBE / UPDATE over WebSocket.
 *
 * If no local Freenet node is reachable, `isConnected()` returns false and the Go client
 * transparently falls back to Browser BroadcastChannel + localStorage so you can open
 * 3-5 tabs and test async co-op immediately!
 */
(function () {
  const params = new URLSearchParams(window.location.search);
  const wsUrl = params.get("freenet_ws") || "";
  const contractKey = params.get("contract") || "";

  let socket = null;
  let connected = false;
  let subscriberCb = null;

  async function tryAutoConnect() {
    if (!wsUrl) {
      // Only attempt live Freenet WS when explicitly provided via ?freenet_ws=...
      // (or when hosted directly inside a Freenet web container where /v1/contract/command exists).
      if (window.location.pathname.startsWith("/v1/contract/web/")) {
        const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
        return connectWS(`${proto}//${window.location.host}/v1/contract/command`);
      }
      return false;
    }
    return connectWS(wsUrl);
  }

  function connectWS(url) {
    return new Promise((resolve) => {
      try {
        const ws = new WebSocket(url);
        const timer = setTimeout(() => {
          try { ws.close(); } catch (_) {}
          resolve(false);
        }, 1200);

        ws.onopen = () => {
          clearTimeout(timer);
          socket = ws;
          connected = true;
          console.info("[FreenetTD] Connected to Freenet node:", url);
          resolve(true);
        };
        ws.onerror = () => {
          clearTimeout(timer);
          connected = false;
          resolve(false);
        };
        ws.onclose = () => {
          connected = false;
        };
        ws.onmessage = (ev) => {
          handleNodeMessage(ev.data);
        };
      } catch (e) {
        resolve(false);
      }
    });
  }

  function handleNodeMessage(raw) {
    if (!subscriberCb) return;
    try {
      const msg = typeof raw === "string" ? JSON.parse(raw) : null;
      if (!msg) return;
      // Support both raw RoomState JSON (dev relay) and Freenet HostResponse envelopes
      if (msg.room_id && msg.players) {
        subscriberCb(JSON.stringify(msg));
        return;
      }
      const stateBytes =
        msg?.ContractResponse?.GetResponse?.state ||
        msg?.ContractResponse?.UpdateNotification?.update?.state ||
        msg?.state;
      if (typeof stateBytes === "string") {
        subscriberCb(stateBytes);
      } else if (Array.isArray(stateBytes)) {
        const text = new TextDecoder().decode(new Uint8Array(stateBytes));
        subscriberCb(text);
      }
    } catch (err) {
      console.warn("[FreenetTD] Unrecognized node message:", err);
    }
  }

  function subscribe(roomId, initialJson, onUpdate) {
    subscriberCb = onUpdate;
    if (!connected || !socket) return;
    const key = contractKey || roomId;
    const payload = {
      ContractRequest: {
        Subscribe: { key },
      },
      // Also attach room metadata for lightweight dev relays
      room_id: roomId,
      state: initialJson,
    };
    socket.send(JSON.stringify(payload));
  }

  function publish(roomId, stateJson) {
    if (!connected || !socket) return;
    const key = contractKey || roomId;
    const stateBytes = Array.from(new TextEncoder().encode(stateJson));
    const payload = {
      ContractRequest: {
        Update: {
          key,
          data: { State: stateBytes },
        },
      },
      room_id: roomId,
      state: stateJson,
    };
    socket.send(JSON.stringify(payload));
  }

  window.FreenetTD = {
    tryAutoConnect,
    isConnected: () => connected,
    subscribe,
    publish,
  };
})();
