package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/emulator"
)

// The child project's path ("course"), its manifest name ("world1") and its
// room ID (6) are different. None of them names the group's entry scene.
func TestRoomPlayInSceneGroup(t *testing.T) {
	if os.Getenv("MTILE_VERIFY_SCENE_EDITOR") == "" {
		t.Skip("set MTILE_VERIFY_SCENE_EDITOR to use the native toolchain and mGBA")
	}
	t.Run("256x128", func(t *testing.T) { testGroupRoomPreview(t, false) })
	t.Run("60x20", func(t *testing.T) { testGroupRoomPreview(t, true) })
}

func testGroupRoomPreview(t *testing.T, compact bool) {
	root := testEditableSceneGroup(t)
	shared := writeGroupShared(t, root)
	child := filepath.Join(root, "course")
	if compact {
		m := &assetsync.Map{Width: 60, Height: 20, Cells: make([]int, 60*20)}
		if err := assetsync.SaveMap(child, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{root, child} {
		if err := os.WriteFile(filepath.Join(dir, "game.sav"), []byte("campaign"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	original := make(map[string][]byte)
	for _, name := range []string{"scenes.json", "game.sav", "opening/game.lua", "shared/player.lua",
		"course/game.lua", "course/game.sav", "course/assets/map.json", "course/assets/spritesheet.json"} {
		original[name] = mustReadFile(t, filepath.Join(root, name))
	}

	g, err := newGameAtScene(root, "world1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	t.Cleanup(g.closePlayMode)
	cols, rows := g.model.Map.RoomGrid()
	ids := []int{1, 6}
	if !compact {
		ids = make([]int, cols*rows)
		for i := range ids {
			ids[i] = i + 1
		}
		ids[1], ids[5] = ids[5], ids[1]
	}
	g.model.Map.Rooms = &assetsync.MapRoomLayout{Columns: cols, IDs: ids, Playable: []int{6}}
	if err := g.model.SetSpritePixel(2, 0, 0, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := g.model.SetMapCell(0, 31, 1, 2); err != nil {
		t.Fatal(err)
	}
	g.code.SelectAll()
	g.code.Insert(`require("mtile_map_objects")
require("shared.player")
function _init()
  local id = 1
  if mtile_preview_room == steer_core() then id = mtile_preview_room end
  mx, my = mtile_room_at(id)
end
function _update()
  if btnp(5) then scene("title") end
end
function _draw()
  cls(6)
  map(0, mx, my, -mx*8, -my*8, 30, 20)
end
`)
	if err := g.openCodeDocument(filepath.Join(shared, "player.lua")); err != nil {
		t.Fatal(err)
	}
	g.code.SelectAll()
	g.code.Insert("function steer_core() return 6 end\n")
	g.mode, g.mapRooms = modeMap, true
	g.selectRoomID(6, true, newMapLayout(screenWidth, screenHeight))
	camera := g.mapCam
	g.playMapRoom(6)
	if g.mapRoomPlay == nil {
		t.Fatal(g.statusMsg)
	}
	var launch playLaunch
	select {
	case launch = <-g.mapRoomPlay.player.runReady:
	case <-time.After(90 * time.Second):
		t.Fatal("timed out building group room preview")
	}
	defer launch.discard()
	if launch.err != nil {
		t.Fatal(launch.err)
	}
	targets := launch.result.ScenePreviewTargets
	if launch.result.SceneBanks != 1 || !slices.Equal(targets, []string{"world1", "title"}) {
		t.Fatalf("unexpected preview banks %d or targets %v", launch.result.SceneBanks, targets)
	}

	step := func(keys uint16, reset bool, count int) emulator.Frame {
		t.Helper()
		var f emulator.Frame
		for i := range count {
			f, err = launch.session.Step(keys, reset && i == 0)
			if err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	boot := step(0, false, 45)
	checkPixel := func(x, y, color int) {
		t.Helper()
		word := assetsync.CanonicalPaletteROM()[color]
		for ch := range 3 {
			c := byte(word >> (ch * 5) & 31)
			if boot.RGBA[4*(y*emulator.Width+x)+ch] != c<<3|c>>2 {
				t.Fatalf("preview missing color %d at (%d, %d)", color, x, y)
			}
		}
	}
	checkPixel(0, 0, 6) // child Lua overlay
	checkPixel(8, 8, 3) // edited artwork at the second room's local coordinates
	pixels := bytes.Clone(boot.RGBA)
	exit := step(emulator.KeyA, false, 10)
	if name, ok := decodeScenePreviewExit(exit.Telemetry, targets); !ok || name != "title" {
		t.Fatalf("scene exit = %q, valid=%t", name, ok)
	}
	reset := step(0, true, 45)
	if name, ok := decodeScenePreviewExit(reset.Telemetry, targets); !ok || name != "" || !bytes.Equal(reset.RGBA, pixels) {
		t.Fatal("reset did not restore the selected room")
	}
	g.stopRoomPlay()
	if g.mode != modeMap || g.selectedMapRoomID() != 6 || g.mapCam != camera || !g.code.Dirty() {
		t.Fatal("returning to the map lost the room or unsaved source")
	}
	for name, data := range original {
		if !bytes.Equal(mustReadFile(t, filepath.Join(root, name)), data) {
			t.Errorf("room preview changed %s", name)
		}
	}
	if _, err := os.Stat(filepath.Join(child, assetsync.MapObjectsFilename)); !os.IsNotExist(err) {
		t.Fatal("preview saved the room layout")
	}
}
