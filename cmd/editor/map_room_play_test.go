package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/drpaneas/mtile/internal/emulator"
)

func TestRoomPlaySnapshotIsolatedFromAssetsCodeAndSave(t *testing.T) {
	g := newTestGame(t, 16, 16, 60, 20)
	t.Cleanup(g.closeNativePerformance)
	root := g.model.Dir
	for _, name := range []string{"game.sav", "game.gba", "assets/game.sav"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Symlinked inputs may not import data from outside the project.
	_ = os.Symlink(filepath.Join(root, "game.sav"), filepath.Join(root, "extra.lua"))
	before, err := os.ReadFile(filepath.Join(root, "assets", "map.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &g.model.Map
	m.Rooms = &assetsync.MapRoomLayout{Columns: 2, IDs: []int{6, 40}, Playable: []int{40}}
	m.ObjectKinds = []string{"marker"}
	m.Objects = []assetsync.MapObject{{Kind: "marker", X: 260, Y: 16}}
	if _, err := g.model.SetMapCell(0, 34, 3, 1); err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(g.model)
	if err != nil {
		t.Fatal(err)
	}
	const lua = "require(\"mtile_map_objects\")\nfunction _draw() cls(1) end\n"
	src := roomPlaySource{root: root, model: snapshot, overlay: map[string]string{"game.lua": lua}}
	m.Objects[0].X = 277
	dst := t.TempDir()
	if err := src.prepare(context.Background(), dst); err != nil {
		t.Fatal(err)
	}
	got, err := editor.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Map.Objects[0].X != 260 || !got.Map.RoomPlayable(40) || got.MapCell(0, 34, 3) != 1 {
		t.Fatal("preview did not use the captured unsaved map")
	}
	for _, name := range []string{"game.sav", "game.gba", "assets/game.sav", "extra.lua"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Fatalf("preview copied %s", name)
		}
	}
	check := func(path, want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("wrong content of %s: %v", path, err)
		}
	}
	check(filepath.Join(root, "game.sav"), "private")
	check(filepath.Join(root, "game.lua"), "-- test project\n")
	check(filepath.Join(root, "assets", "map.json"), string(before))
	check(filepath.Join(dst, "game.lua"), lua)
	src.overlay["../outside.lua"] = lua
	if err := src.prepare(context.Background(), t.TempDir()); err == nil {
		t.Fatal("accepted escaping source overlay")
	}
}

func TestStopRoomPlayRetiresLateLaunchAndPreservesEditor(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cam := editor.Camera{X: 50, Y: 30, Zoom: 3}
	g := &Game{mode: modeMap, mapRoomSelected: true, mapRoomCol: 7, mapRoomRow: 4, playRunID: 17, playPaused: true}
	player := &Game{runReady: make(chan playLaunch, 1), runBusy: true, runID: 1}
	g.mapRoomPlay = &roomPlay{id: 40, cancel: cancel, camera: cam, player: player}
	g.stopRoomPlay()
	if !errors.Is(ctx.Err(), context.Canceled) || g.mapRoomPlay != nil || g.mapCam != cam || !g.mapRoomSelected || g.mapRoomCol != 7 || g.mapRoomRow != 4 || !g.playPaused || g.playRunID != 17 {
		t.Fatal("stopping a room preview changed the editor state or left its build active")
	}
	late := t.TempDir()
	player.deliverPlayLaunch(playLaunch{id: 1, romDir: late})
	if _, err := os.Stat(late); !os.IsNotExist(err) {
		t.Fatal("late preview leaked its temporary ROM")
	}
}

func TestRoomPlayRequiresOptIn(t *testing.T) {
	g := newTestGame(t, 16, 16, 30, 20)
	t.Cleanup(g.closeNativePerformance)
	g.mode = modeMap
	before, _ := json.Marshal(g.model.Map)
	g.playMapRoom(1)
	after, _ := json.Marshal(g.model.Map)
	if g.mapRoomPlay != nil || !bytes.Equal(before, after) {
		t.Fatal("legacy project started an unconfigured preview")
	}
}

func TestRoomPlayBootsSelectedIDOnNativePlayer(t *testing.T) {
	if os.Getenv("MTILE_VERIFY_SCENE_EDITOR") == "" {
		t.Skip("set MTILE_VERIFY_SCENE_EDITOR to use the native toolchain and mGBA")
	}
	g := newTestGame(t, 16, 16, 60, 20)
	t.Cleanup(g.closeNativePerformance)
	t.Cleanup(g.closePlayMode)
	g.model.Map.Rooms = &assetsync.MapRoomLayout{Columns: 2, IDs: []int{1, 6}, Playable: []int{6}}
	g.mode = modeMap
	g.code.SelectAll()
	g.code.Insert("require(\"mtile_map_objects\")\nfunction _draw() cls(mtile_preview_room) end\n")
	g.playMapRoom(6)
	if g.mapRoomPlay == nil {
		t.Fatal(g.statusMsg)
	}
	var launch playLaunch
	select {
	case launch = <-g.mapRoomPlay.player.runReady:
	case <-time.After(90 * time.Second):
		t.Fatal("room preview build timed out")
	}
	defer launch.discard()
	if launch.err != nil {
		t.Fatal(launch.err)
	}
	var frame emulator.Frame
	var err error
	for range 45 {
		frame, err = launch.session.Step(0, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	word := assetsync.CanonicalPaletteROM()[6]
	for channel := range 3 {
		value := byte(word >> (5 * channel) & 31)
		if frame.RGBA[channel] != value<<3|value>>2 {
			t.Fatalf("wrong room backdrop: %v", frame.RGBA[:4])
		}
	}
}
