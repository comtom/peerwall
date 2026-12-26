//go:build !js

package sync

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"freenet-td/internal/sim"
)

func TestTwoNativeClientsConverge(t *testing.T) {
	roomID := fmt.Sprintf("test-sync-%d", time.Now().UnixNano())
	seed := sim.SeedFromString(roomID)

	idA := sim.GenerateIdentity()
	idB := sim.GenerateIdentity()

	roomA := sim.NewRoomState(roomID, seed)
	pA := sim.PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}
	pA.Sign(roomID, idA)
	roomA.Players[pA.PubKey] = pA

	roomB := sim.NewRoomState(roomID, seed)
	pB := sim.PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 1}
	pB.Sign(roomID, idB)
	roomB.Players[pB.PubKey] = pB

	var mu sync.Mutex
	tA := NewTransport()
	tB := NewTransport()
	defer tA.Close()
	defer tB.Close()

	if err := tA.Connect(roomID, roomA, func(rem *sim.RoomState) {
		mu.Lock()
		roomA = sim.Merge(roomA, rem)
		mu.Unlock()
	}); err != nil {
		t.Fatalf("tA connect: %v", err)
	}

	if err := tB.Connect(roomID, roomB, func(rem *sim.RoomState) {
		mu.Lock()
		roomB = sim.Merge(roomB, rem)
		mu.Unlock()
	}); err != nil {
		t.Fatalf("tB connect: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		aCount := len(roomA.Players)
		bCount := len(roomB.Players)
		mu.Unlock()
		if aCount == 2 && bCount == 2 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("clients did not converge: A sees %d players, B sees %d players", len(roomA.Players), len(roomB.Players))
}
