package main

import (
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"freenet-td/internal/ui"
)

func main() {
	ebiten.SetWindowSize(ui.ScreenW, ui.ScreenH)
	ebiten.SetWindowTitle("PEERWALL — Async Co-op TD on Freenet")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetScreenClearedEveryFrame(false) // Draw() fills the full screen every frame

	game := ui.NewGame()
	defer game.LeaveRoom()
	if err := ebiten.RunGame(game); err != nil {
		log.Fatal(err)
	}
}
