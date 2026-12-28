//go:build js && wasm

package sync

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"syscall/js"

	"freenet-td/internal/sim"
)

type BrowserTransport struct {
	roomID    string
	mode      string
	channel   js.Value
	evtSrc    js.Value
	pollTimer js.Value
	onRemote  func(*sim.RoomState)
	msgCb     js.Func
	storageCb js.Func
	sseCb     js.Func
	pollCb    js.Func
	fnCb      js.Func
	useFN     bool
	useRelay  bool
}

func NewTransport() Transport {
	return &BrowserTransport{}
}

func (t *BrowserTransport) Mode() string {
	if t.mode == "" {
		return "BROWSER LOCAL"
	}
	return t.mode
}

func (t *BrowserTransport) storageKey() string {
	return "freenet_td_room_" + t.roomID
}

func safeBridgeCall(method string, args ...any) js.Value {
	bridge := js.Global().Get("FreenetTD")
	if bridge.IsUndefined() || bridge.IsNull() {
		return js.Undefined()
	}
	fn := bridge.Get(method)
	if fn.IsUndefined() || fn.IsNull() {
		return js.Undefined()
	}
	return bridge.Call(method, args...)
}

func (t *BrowserTransport) Connect(roomID string, initial *sim.RoomState, onRemote func(*sim.RoomState)) error {
	t.Close()
	t.roomID = roomID
	t.onRemote = onRemote

	// Update URL hash safely (never throws in sandboxed iframe).
	safeBridgeCall("safeSetHash", "room="+roomID)

	// 1. Check if the Freenet browser bridge (web/freenet-bridge.js) is active and connected.
	bridge := js.Global().Get("FreenetTD")
	if !bridge.IsUndefined() && !bridge.IsNull() && bridge.Get("isConnected").Truthy() && bridge.Call("isConnected").Bool() {
		t.useFN = true
		t.mode = "FREENET P2P"
		t.fnCb = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) < 1 {
				return nil
			}
			t.handleIncomingJSON(args[0].String())
			return nil
		})
		initBytes, _ := json.Marshal(initial)
		bridge.Call("subscribe", roomID, string(initBytes), t.fnCb)
		return nil
	}

	// 2. Local browser sync (BroadcastChannel + localStorage + storage events), all sandbox-safe!
	t.useFN = false
	t.mode = "LOCAL MULTI-TAB"

	// Hydrate any previously persisted room state from localStorage safely.
	if existing := safeBridgeCall("safeLocalGet", t.storageKey()); existing.Type() == js.TypeString && existing.String() != "" {
		t.handleIncomingJSON(existing.String())
	}

	// Open BroadcastChannel safely for instant same-browser multi-tab updates.
	if ch := safeBridgeCall("safeOpenBC", "freenet_td_"+roomID); !ch.IsUndefined() && !ch.IsNull() {
		t.channel = ch
		t.msgCb = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) < 1 {
				return nil
			}
			data := args[0].Get("data")
			if data.Type() == js.TypeString {
				t.handleIncomingJSON(data.String())
			}
			return nil
		})
		t.channel.Set("onmessage", t.msgCb)
	}

	// Also listen to window 'storage' events (fires across tabs when localStorage changes).
	t.storageCb = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 1 {
			return nil
		}
		ev := args[0]
		if ev.Get("key").String() == t.storageKey() {
			nv := ev.Get("newValue")
			if !nv.IsNull() && !nv.IsUndefined() && nv.String() != "" {
				t.handleIncomingJSON(nv.String())
			}
		}
		return nil
	})
	js.Global().Call("addEventListener", "storage", t.storageCb)

	// 3. Auto-attach to cmd/serve's CRDT dev relay (/api/events & /api/crdt) if available!
	t.connectDevRelay(roomID, initial)

	// Gentle 1.5s poll fallback for localStorage / dev relay in case a background tab missed an event.
	t.pollCb = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		if t.useRelay {
			t.fetchRelayState()
		} else if existing := safeBridgeCall("safeLocalGet", t.storageKey()); existing.Type() == js.TypeString && existing.String() != "" {
			t.handleIncomingJSON(existing.String())
		}
		return nil
	})
	t.pollTimer = js.Global().Call("setInterval", t.pollCb, 1500)

	return t.Publish(initial)
}

func (t *BrowserTransport) connectDevRelay(roomID string, initial *sim.RoomState) {
	esCtor := js.Global().Get("EventSource")
	if esCtor.IsUndefined() {
		return
	}
	endpoint := "/api/events/" + url.PathEscape(roomID)
	es := esCtor.New(endpoint)
	t.evtSrc = es

	t.sseCb = js.FuncOf(func(_ js.Value, args []js.Value) any {
		t.useRelay = true
		t.mode = "DEV RELAY"
		if len(args) >= 1 {
			data := args[0].Get("data")
			if data.Type() == js.TypeString && data.String() != "" {
				t.handleIncomingJSON(data.String())
			}
		}
		return nil
	})
	es.Set("onmessage", t.sseCb)
}

func (t *BrowserTransport) postRelayJSON(raw string) {
	fetch := js.Global().Get("fetch")
	if fetch.IsUndefined() {
		return
	}
	opts := js.Global().Get("Object").New()
	opts.Set("method", "POST")
	opts.Set("keepalive", true)
	headers := js.Global().Get("Object").New()
	headers.Set("Content-Type", "application/json")
	opts.Set("headers", headers)
	opts.Set("body", raw)

	endpoint := "/api/crdt/" + url.PathEscape(t.roomID)
	promise := fetch.Invoke(endpoint, opts)

	var onResp, onText, onErr js.Func
	onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer onResp.Release()
		if len(args) < 1 {
			return nil
		}
		resp := args[0]
		if !resp.Get("ok").Bool() {
			return nil
		}
		t.useRelay = true
		t.mode = "DEV RELAY"
		onText = js.FuncOf(func(_ js.Value, targs []js.Value) any {
			defer onText.Release()
			if len(targs) >= 1 && targs[0].Type() == js.TypeString {
				t.handleIncomingJSON(targs[0].String())
			}
			return nil
		})
		resp.Call("text").Call("then", onText)
		return nil
	})
	onErr = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		defer onErr.Release()
		return nil
	})
	promise.Call("then", onResp).Call("catch", onErr)
}

func (t *BrowserTransport) fetchRelayState() {
	fetch := js.Global().Get("fetch")
	if fetch.IsUndefined() {
		return
	}
	endpoint := "/api/crdt/" + url.PathEscape(t.roomID)
	promise := fetch.Invoke(endpoint)

	var onResp, onText, onErr js.Func
	onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer onResp.Release()
		if len(args) < 1 || !args[0].Get("ok").Bool() {
			return nil
		}
		onText = js.FuncOf(func(_ js.Value, targs []js.Value) any {
			defer onText.Release()
			if len(targs) >= 1 && targs[0].Type() == js.TypeString {
				t.handleIncomingJSON(targs[0].String())
			}
			return nil
		})
		args[0].Call("text").Call("then", onText)
		return nil
	})
	onErr = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		defer onErr.Release()
		return nil
	})
	promise.Call("then", onResp).Call("catch", onErr)
}

func (t *BrowserTransport) handleIncomingJSON(raw string) {
	if raw == "" || t.onRemote == nil {
		return
	}
	var st sim.RoomState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return
	}
	if st.Players == nil {
		st.Players = make(map[string]sim.PlayerInfo)
	}
	if st.Waves == nil {
		st.Waves = make(map[int]map[string]sim.PlayerWavePlan)
	}
	t.onRemote(&st)
}

func (t *BrowserTransport) Publish(state *sim.RoomState) error {
	if state == nil {
		return nil
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	str := string(raw)

	if t.useFN {
		bridge := js.Global().Get("FreenetTD")
		if !bridge.IsUndefined() && !bridge.IsNull() {
			bridge.Call("publish", t.roomID, str)
		}
		return nil
	}

	// Merge with localStorage safely before saving so concurrent tabs never clobber each other!
	merged := state
	hadRemoteData := false
	if existing := safeBridgeCall("safeLocalGet", t.storageKey()); existing.Type() == js.TypeString && existing.String() != "" {
		var prev sim.RoomState
		if json.Unmarshal([]byte(existing.String()), &prev) == nil {
			if !prev.Delta(state.Summarize()).IsEmpty() {
				hadRemoteData = true
			}
			merged = sim.Merge(&prev, state)
		}
	}
	if mb, err := json.Marshal(merged); err == nil {
		str = string(mb)
		safeBridgeCall("safeLocalSet", t.storageKey(), str)
	}

	if hadRemoteData && t.onRemote != nil {
		t.onRemote(merged)
	}

	if !t.channel.IsUndefined() && !t.channel.IsNull() {
		t.channel.Call("postMessage", str)
	}

	// Also push to dev relay if served by cmd/serve!
	t.postRelayJSON(str)
	return nil
}

func (t *BrowserTransport) Close() error {
	if !t.pollTimer.IsUndefined() && !t.pollTimer.IsNull() {
		js.Global().Call("clearInterval", t.pollTimer)
		t.pollTimer = js.Undefined()
	}
	if !t.evtSrc.IsUndefined() && !t.evtSrc.IsNull() {
		t.evtSrc.Call("close")
		t.evtSrc = js.Undefined()
	}
	if !t.channel.IsUndefined() && !t.channel.IsNull() {
		t.channel.Call("close")
		t.channel = js.Undefined()
	}
	if !t.storageCb.IsUndefined() && !t.storageCb.IsNull() {
		js.Global().Call("removeEventListener", "storage", t.storageCb)
		t.storageCb.Release()
		t.storageCb = js.Func{}
	}
	if !t.msgCb.IsUndefined() && !t.msgCb.IsNull() {
		t.msgCb.Release()
		t.msgCb = js.Func{}
	}
	if !t.sseCb.IsUndefined() && !t.sseCb.IsNull() {
		t.sseCb.Release()
		t.sseCb = js.Func{}
	}
	if !t.pollCb.IsUndefined() && !t.pollCb.IsNull() {
		t.pollCb.Release()
		t.pollCb = js.Func{}
	}
	if !t.fnCb.IsUndefined() && !t.fnCb.IsNull() {
		t.fnCb.Release()
		t.fnCb = js.Func{}
	}
	return nil
}

// RegisterUnloadHandler invokes fn when the browser tab/window is closed or navigated away.
func RegisterUnloadHandler(fn func()) func() {
	if fn == nil {
		return func() {}
	}
	cb := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		fn()
		return nil
	})
	js.Global().Call("addEventListener", "pagehide", cb)
	js.Global().Call("addEventListener", "beforeunload", cb)
	return func() {
		js.Global().Call("removeEventListener", "pagehide", cb)
		js.Global().Call("removeEventListener", "beforeunload", cb)
		cb.Release()
	}
}

// BrowserIdentityStore persists identity in window.name (NOT sessionStorage alone!),
// because browsers preserve window.name across page reloads (F5) while resetting
// window.name to "" when a user Duplicates a Tab — preventing two duplicated tabs
// from accidentally sharing the exact same Ed25519 key!
type BrowserIdentityStore struct{}

func NewIdentityStore() LocalIdentityStore {
	return &BrowserIdentityStore{}
}

type savedTabIdentity struct {
	PrivKey string `json:"priv"`
	Name    string `json:"name"`
}

func (s *BrowserIdentityStore) LoadOrCreate(defaultName string) (sim.Identity, string) {
	winName := ""
	if v := safeBridgeCall("safeGetWinName"); v.Type() == js.TypeString {
		winName = v.String()
	}
	if strings.HasPrefix(winName, "freenet_td_id:") {
		var saved savedTabIdentity
		if json.Unmarshal([]byte(strings.TrimPrefix(winName, "freenet_td_id:")), &saved) == nil {
			if id, err := sim.IdentityFromPrivHex(saved.PrivKey); err == nil {
				name := saved.Name
				if name == "" {
					name = fmt.Sprintf("Peer-%s", strings.ToUpper(id.PubKeyHex[:4]))
				}
				return id, name
			}
		}
	}

	id := sim.GenerateIdentity()
	name := defaultName
	if name == "" {
		name = fmt.Sprintf("Peer-%s", strings.ToUpper(id.PubKeyHex[:4]))
	}
	s.saveTab(id.PrivKeyHex, name)
	return id, name
}

func (s *BrowserIdentityStore) saveTab(privHex, name string) {
	if b, err := json.Marshal(savedTabIdentity{PrivKey: privHex, Name: name}); err == nil {
		safeBridgeCall("safeSetWinName", "freenet_td_id:"+string(b))
	}
}

func (s *BrowserIdentityStore) SaveIdentity(id sim.Identity, name string) {
	s.saveTab(id.PrivKeyHex, name)
}

func (s *BrowserIdentityStore) SaveName(name string) {
	winName := ""
	if v := safeBridgeCall("safeGetWinName"); v.Type() == js.TypeString {
		winName = v.String()
	}
	if strings.HasPrefix(winName, "freenet_td_id:") {
		var saved savedTabIdentity
		if json.Unmarshal([]byte(strings.TrimPrefix(winName, "freenet_td_id:")), &saved) == nil {
			s.saveTab(saved.PrivKey, name)
		}
	}
}

func (s *BrowserIdentityStore) InitialRoomID() string {
	loc := js.Global().Get("location")
	if loc.IsUndefined() {
		return "peerwall-alpha"
	}
	hash := strings.TrimPrefix(loc.Get("hash").String(), "#")
	for _, part := range strings.Split(hash, "&") {
		if strings.HasPrefix(part, "room=") {
			r := strings.TrimSpace(strings.TrimPrefix(part, "room="))
			if r != "" {
				return r
			}
		}
	}
	return "peerwall-alpha"
}
