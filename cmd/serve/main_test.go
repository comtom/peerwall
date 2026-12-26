package main

import (
	"encoding/json"
	"testing"

	"freenet-td/internal/sim"
)

func TestRelayHubTwoClientsConverge(t *testing.T) {
	hub := newRelayHub()
	roomID := "relay-test"
	seed := sim.SeedFromString(roomID)

	idA := sim.GenerateIdentity()
	idB := sim.GenerateIdentity()

	rA := sim.NewRoomState(roomID, seed)
	rA.Players[idA.PubKeyHex] = sim.PlayerInfo{PubKey: idA.PubKeyHex, Name: "Alice", ColorIdx: 0, JoinedWave: 1, Seq: 1}

	rB := sim.NewRoomState(roomID, seed)
	rB.Players[idB.PubKeyHex] = sim.PlayerInfo{PubKey: idB.PubKeyHex, Name: "Bob", ColorIdx: 1, JoinedWave: 1, Seq: 1}

	chA, unsubA := hub.subscribe(roomID)
	defer unsubA()

	if _, err := hub.mergeAndBroadcast(roomID, rA); err != nil {
		t.Fatalf("merge A: %v", err)
	}
	<-chA // drain A's own broadcast

	mergedJSON, err := hub.mergeAndBroadcast(roomID, rB)
	if err != nil {
		t.Fatalf("merge B: %v", err)
	}

	// Both B's response and A's SSE push should have 2 players!
	var bSees sim.RoomState
	if err := json.Unmarshal([]byte(mergedJSON), &bSees); err != nil {
		t.Fatalf("unmarshal B: %v", err)
	}
	if len(bSees.Players) != 2 {
		t.Fatalf("expected B to see 2 players, got %d", len(bSees.Players))
	}

	aMsg := <-chA
	var aSees sim.RoomState
	if err := json.Unmarshal([]byte(aMsg), &aSees); err != nil {
		t.Fatalf("unmarshal A: %v", err)
	}
	if len(aSees.Players) != 2 {
		t.Fatalf("expected A to see 2 players, got %d", len(aSees.Players))
	}
}
