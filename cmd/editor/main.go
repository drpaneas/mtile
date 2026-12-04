// Command editor is Mtile's single-window GBA IDE: sprites, maps, the
// four-channel Music Lab, and a Develop workspace that combines Lua source
// editing with an embedded Play surface backed by the private headless mGBA
// helper. The PCM Editor prepares and imports optional Direct Sound assets.
package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/hajimehoshi/ebiten/v2"
)

func main() {
	dir := flag.String("project", ".", "path to the native asset project or scene group")
	scene := flag.String("scene", "", "editable child scene when opening a scene group")
	workspace := flag.String("workspace", "", "initial workspace: map or develop")
	room := flag.Int("room", 0, "open Map Editor and zoom to this room ID")
	flag.Parse()
	if *room != 0 && *workspace != "" && *workspace != "map" {
		log.Fatal("editor: -room requires the map workspace")
	}

	var starter desktopStarter
	if len(os.Args) == 1 {
		executable, err := os.Executable()
		if err != nil {
			log.Fatal(err)
		}
		starter, err = openDesktopStarter(executable)
		if err != nil {
			log.Fatalf("editor: %v", err)
		}
		if starter.projectDir != "" {
			*dir = starter.projectDir
		}
	}
	g, err := newGameAtScene(*dir, *scene)
	if err != nil {
		log.Fatalf("editor: %v", err)
	}
	if *workspace == "map" || *room != 0 {
		// Initial navigation has no previous workspace to save.
		g.mode = modeMap
		g.prepareMapView()
		if *room != 0 {
			g.mapRooms = true
			if !g.selectRoomID(*room, true, newMapLayout(screenWidth, screenHeight)) {
				log.Fatalf("editor: room %d does not exist in the selected scene", *room)
			}
		}
	}
	if *workspace == "develop" {
		g.setMode(modeCode)
	}
	if starter.projectDir != "" {
		g.playDesktopStarter(starter)
	}
	ebiten.SetWindowSize(screenWidth, screenHeight)
	ebiten.SetWindowSizeLimits(minimumScreenWidth, minimumScreenHeight, -1, -1)
	window := &editorWindow{Game: g, project: filepath.Base(*dir)}
	ebiten.SetWindowTitle(window.windowTitle())
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	// The editor is mostly static. Keeping the offscreen buffer lets Draw
	// return without touching it on idle ticks, which makes Ebitengine skip the
	// Metal command buffer and swap entirely. Dynamic surfaces (transport,
	// recording, MIDI and the emulator) still request every frame from Update.
	ebiten.SetScreenClearedEveryFrame(false)
	runErr := ebiten.RunGame(window)
	// Shut down the scene that is actually open: a scene switch replaces the
	// window's Game, and the retired one has already been closed and saved.
	g = window.Game
	g.pcmDiscardBatch()
	g.closePlayMode()
	g.closeNativePerformance()
	// Persist before reporting a fatal error too: log.Fatalf calls os.Exit
	// immediately, so an unconditional persist-then-check is the only order
	// that does not risk losing an editing session to whatever triggered
	// RunGame's error return.
	if err := errors.Join(runErr, g.persist()); err != nil {
		log.Fatalf("editor: %v", err)
	}
}
