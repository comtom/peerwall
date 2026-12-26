package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strings"
	"sync"

	"freenet-td/internal/sim"
)

type relayHub struct {
	mu    sync.Mutex
	rooms map[string]*sim.RoomState
	subs  map[string]map[chan string]struct{}
}

func newRelayHub() *relayHub {
	return &relayHub{
		rooms: make(map[string]*sim.RoomState),
		subs:  make(map[string]map[chan string]struct{}),
	}
}

func (h *relayHub) getJSON(roomID string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.rooms[roomID]
	if !ok || st == nil {
		return "", false
	}
	b, err := json.Marshal(st)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (h *relayHub) mergeAndBroadcast(roomID string, incoming *sim.RoomState) (string, error) {
	h.mu.Lock()
	cur := h.rooms[roomID]
	merged := sim.Merge(cur, incoming)
	h.rooms[roomID] = merged
	b, err := json.Marshal(merged)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	payload := string(b)

	// Copy subscriber channels before sending
	chans := make([]chan string, 0, len(h.subs[roomID]))
	for ch := range h.subs[roomID] {
		chans = append(chans, ch)
	}
	h.mu.Unlock()

	for _, ch := range chans {
		select {
		case ch <- payload:
		default:
			// Drop if subscriber buffer is full; client polls/catches up on next update
		}
	}
	return payload, nil
}

func (h *relayHub) subscribe(roomID string) (chan string, func()) {
	ch := make(chan string, 8)
	h.mu.Lock()
	if h.subs[roomID] == nil {
		h.subs[roomID] = make(map[chan string]struct{})
	}
	h.subs[roomID][ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		delete(h.subs[roomID], ch)
		h.mu.Unlock()
	}
	return ch, unsub
}

func main() {
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	addr := ":8080"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}

	hub := newRelayHub()

	// CRDT sync endpoint: GET returns current merged RoomState, POST merges incoming RoomState
	http.HandleFunc("/api/crdt/", func(w http.ResponseWriter, r *http.Request) {
		roomID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/crdt/"))
		if roomID == "" {
			http.Error(w, "missing room id", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")

		switch r.Method {
		case http.MethodGet:
			if payload, ok := hub.getJSON(roomID); ok {
				_, _ = io.WriteString(w, payload)
				return
			}
			http.Error(w, "{}", http.StatusNotFound)
		case http.MethodPost:
			body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil {
				http.Error(w, "read error", http.StatusBadRequest)
				return
			}
			var incoming sim.RoomState
			if err := json.Unmarshal(body, &incoming); err != nil {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			if incoming.Players == nil {
				incoming.Players = make(map[string]sim.PlayerInfo)
			}
			if incoming.Waves == nil {
				incoming.Waves = make(map[int]map[string]sim.PlayerWavePlan)
			}
			payload, err := hub.mergeAndBroadcast(roomID, &incoming)
			if err != nil {
				http.Error(w, "merge error", http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, payload)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	// SSE stream for live multi-browser / Incognito / LAN CRDT pushes
	http.HandleFunc("/api/events/", func(w http.ResponseWriter, r *http.Request) {
		roomID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/events/"))
		if roomID == "" {
			http.Error(w, "missing room id", http.StatusBadRequest)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		ch, unsub := hub.subscribe(roomID)
		defer unsub()

		// Send current room snapshot immediately if it exists
		if payload, ok := hub.getJSON(roomID); ok {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		} else {
			_, _ = fmt.Fprintf(w, ": connected\n\n")
			flusher.Flush()
		}

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-ch:
				_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
				flusher.Flush()
			}
		}
	})

	fs := http.FileServer(http.Dir("web"))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fs.ServeHTTP(w, r)
	})

	fmt.Printf("PEERWALL dev static server + CRDT relay listening on http://localhost%s\n", addr)
	fmt.Println("Open 2-5 tabs, Incognito windows, or different browsers to:")
	fmt.Println("  http://localhost" + addr + "/#room=peerwall-alpha")
	log.Fatal(http.ListenAndServe(addr, nil))
}
