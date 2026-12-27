package sync

import (
	"freenet-td/internal/sim"
)

// Transport abstracts asynchronous CRDT synchronization across peers.
// Implementations:
//   - Browser WASM: Freenet JS bridge (window.FreenetTD) when connected to a Freenet node,
//     with automatic fallback to BroadcastChannel + localStorage for instant 3-5 tab local play!
//   - Native Desktop: local shared room file + polling so multiple desktop windows sync locally.
type Transport interface {
	Connect(roomID string, initial *sim.RoomState, onRemote func(*sim.RoomState)) error
	Publish(state *sim.RoomState) error
	Mode() string
	Close() error
}

// LocalIdentityStore persists a player's Ed25519 keypair and display name per tab/session.
type LocalIdentityStore interface {
	LoadOrCreate(defaultName string) (sim.Identity, string)
	SaveIdentity(id sim.Identity, name string)
	SaveName(name string)
	InitialRoomID() string
}
