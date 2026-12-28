//go:build !js

package sync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"freenet-td/internal/sim"
)

// NativeFileTransport syncs CRDT RoomState through a local temp JSON file so you can
// launch 2-5 desktop windows with `go run ./cmd/game` and playtest async co-op locally!
type NativeFileTransport struct {
	mu       sync.Mutex
	roomID   string
	path     string
	stopCh   chan struct{}
	onRemote func(*sim.RoomState)
	lastRaw  string
}

func NewTransport() Transport {
	return &NativeFileTransport{}
}

func (t *NativeFileTransport) Mode() string {
	return "DESKTOP LOCAL"
}

func sanitizeRoom(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "peerwall-alpha"
	}
	return b.String()
}

func (t *NativeFileTransport) Connect(roomID string, initial *sim.RoomState, onRemote func(*sim.RoomState)) error {
	t.Close()
	t.mu.Lock()
	t.roomID = roomID
	t.path = filepath.Join(os.TempDir(), fmt.Sprintf("freenet-td-%s.json", sanitizeRoom(roomID)))
	t.onRemote = onRemote
	t.stopCh = make(chan struct{})
	stopCh := t.stopCh
	t.mu.Unlock()

	t.pollOnce()
	_ = t.Publish(initial)

	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				t.pollOnce()
			}
		}
	}()
	return nil
}

func (t *NativeFileTransport) pollOnce() {
	t.mu.Lock()
	path := t.path
	onRemote := t.onRemote
	lastRaw := t.lastRaw
	t.mu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return
	}
	s := string(raw)
	if s == lastRaw {
		return
	}
	var st sim.RoomState
	if err := json.Unmarshal(raw, &st); err != nil {
		return
	}
	if st.Players == nil {
		st.Players = make(map[string]sim.PlayerInfo)
	}
	if st.Waves == nil {
		st.Waves = make(map[int]map[string]sim.PlayerWavePlan)
	}
	t.mu.Lock()
	t.lastRaw = s
	t.mu.Unlock()
	if onRemote != nil {
		onRemote(&st)
	}
}

func (t *NativeFileTransport) Publish(state *sim.RoomState) error {
	if state == nil {
		return nil
	}
	t.mu.Lock()
	path := t.path
	t.mu.Unlock()
	if path == "" {
		return nil
	}

	merged := state
	hadRemote := false
	if existing, err := os.ReadFile(path); err == nil && len(existing) > 0 {
		var prev sim.RoomState
		if json.Unmarshal(existing, &prev) == nil {
			if !prev.Delta(state.Summarize()).IsEmpty() {
				hadRemote = true
			}
			merged = sim.Merge(&prev, state)
		}
	}

	raw, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Fallback overwrite on Windows if target is briefly locked
		_ = os.WriteFile(path, raw, 0644)
		_ = os.Remove(tmp)
	}
	t.mu.Lock()
	t.lastRaw = string(raw)
	onRemote := t.onRemote
	t.mu.Unlock()
	if hadRemote && onRemote != nil {
		onRemote(merged)
	}
	return nil
}

func (t *NativeFileTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopCh != nil {
		close(t.stopCh)
		t.stopCh = nil
	}
	return nil
}

// RegisterUnloadHandler is a no-op on native desktop (cmd/game calls LeaveRoom on window close).
func RegisterUnloadHandler(_ func()) func() {
	return func() {}
}

type NativeIdentityStore struct {
	name string
}

func NewIdentityStore() LocalIdentityStore {
	return &NativeIdentityStore{}
}

func (s *NativeIdentityStore) LoadOrCreate(defaultName string) (sim.Identity, string) {
	id := sim.GenerateIdentity()
	name := defaultName
	if name == "" {
		name = fmt.Sprintf("Peer-%s", strings.ToUpper(id.PubKeyHex[:4]))
	}
	s.name = name
	return id, name
}

func (s *NativeIdentityStore) SaveIdentity(_ sim.Identity, name string) {
	s.name = name
}

func (s *NativeIdentityStore) SaveName(name string) {
	s.name = name
}

func (s *NativeIdentityStore) InitialRoomID() string {
	if env := strings.TrimSpace(os.Getenv("PEERWALL_ROOM")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("FREENET_TD_ROOM")); env != "" {
		return env
	}
	return "peerwall-alpha"
}
