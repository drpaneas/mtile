package emulator_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

// TestLiveSelectedScenePreviewStopsAtExternalTransition exercises a scene-only
// editor build against a real cartridge and mGBA helper. The first manifest
// scene is deliberately invalid; only the selected scene and group-shared Lua
// needed by it can be compiled. Its A-button request leaves the selected bank,
// which must be reported and latched without allowing more gameplay ticks.
func TestLiveSelectedScenePreviewStopsAtExternalTransition(t *testing.T) {
	if os.Getenv("MTILE_LIVE_INTEGRATION") != "1" {
		t.Skip("set MTILE_LIVE_INTEGRATION=1 to build and run a scene-only preview")
	}
	helper := os.Getenv("MTILE_PLAYER")
	if helper == "" {
		t.Fatal("MTILE_PLAYER must point to the native helper")
	}
	group := sceneOnlyIntegrationFixture(t)
	service, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	service.UseProjectRenderer = true
	service.ScenePreview = "stage"
	rom := filepath.Join(t.TempDir(), "scene-only.gba")
	result, err := service.Build(group, rom)
	if err != nil {
		t.Fatal(err)
	}
	if result.SceneBanks != 1 || !result.DisplayFrameClock {
		t.Fatalf("scene-only result = %d banks, display clock %v", result.SceneBanks, result.DisplayFrameClock)
	}
	if len(result.ScenePreviewTargets) < 2 || result.ScenePreviewTargets[0] != "stage" || result.ScenePreviewTargets[1] != "title" {
		t.Fatalf("scene-only target table = %v, want selected stage followed by external title", result.ScenePreviewTargets)
	}
	// Building the unfiltered group must fail on the unrelated first scene. This
	// guards the fixture against accidentally becoming compilable as a whole.
	full, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	full.UseProjectRenderer = true
	if _, err := full.Build(group, filepath.Join(t.TempDir(), "full-group.gba")); err == nil {
		t.Fatal("the intentionally invalid unrelated scene unexpectedly compiled")
	}

	session, err := emulator.Start(helper, rom)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	var last emulator.Frame
	seenCPU := false
	for i := 0; i < 90; i++ {
		last, err = session.Step(0, false)
		if err != nil {
			t.Fatal(err)
		}
		if !last.Telemetry.Valid {
			t.Fatalf("frame %d has invalid hardware telemetry", i)
		}
		if last.Telemetry.DebugValid && last.Telemetry.Stats.LastFrame > 0 {
			seenCPU = true
			break
		}
	}
	if !seenCPU || !last.Telemetry.DebugValid {
		t.Fatal("selected bank did not publish nonzero CPU telemetry")
	}
	if last.Telemetry.Stats.Frames == 0 {
		t.Fatal("selected bank did not advance gameplay before the external request")
	}
	if want := sceneOnlyPaletteColor(assetsync.CanonicalPaletteROM()[6]); !sceneOnlyHasPixel(last.RGBA, want) {
		t.Fatal("selected scene did not render the group-shared marker")
	}

	var exitID int32
	for i := 0; i < 90 && exitID == 0; i++ {
		last, err = session.Step(emulator.KeyA, false)
		if err != nil {
			t.Fatal(err)
		}
		exitID = sceneOnlyWatch(last.Telemetry, build.ScenePreviewExitWatch)
	}
	if exitID != 1<<16 {
		t.Fatalf("external scene transition ID = %d, want fixed-point target 1 (title): telemetry=%+v", exitID, last.Telemetry)
	}
	finalPixels := bytes.Clone(last.RGBA)
	finalStats := last.Telemetry.Stats
	for i := 0; i < 4; i++ {
		last, err = session.Step(0, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := sceneOnlyWatch(last.Telemetry, build.ScenePreviewExitWatch); got != exitID {
			t.Fatalf("exit ID was not latched: got %d, want %d", got, exitID)
		}
		if !bytes.Equal(last.RGBA, finalPixels) {
			t.Fatal("gameplay rendered after the external scene transition")
		}
		if last.Telemetry.DebugValid && last.Telemetry.Stats.Frames != finalStats.Frames {
			t.Fatalf("gameplay advanced after transition: frames %d -> %d", finalStats.Frames, last.Telemetry.Stats.Frames)
		}
	}
	reset, err := session.Step(0, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := sceneOnlyWatch(reset.Telemetry, build.ScenePreviewExitWatch); got != 0 {
		t.Fatalf("reset retained external exit ID %d", got)
	}
}

func sceneOnlyPaletteColor(word uint16) []byte {
	pixel := []byte{0, 0, 0, 255}
	for channel := range 3 {
		value := byte(word >> (5 * channel) & 31)
		pixel[channel] = value<<3 | value>>2
	}
	return pixel
}

func sceneOnlyHasPixel(rgba, pixel []byte) bool {
	for offset := 0; offset+4 <= len(rgba); offset += 4 {
		if bytes.Equal(rgba[offset:offset+4], pixel) {
			return true
		}
	}
	return false
}

func sceneOnlyWatch(telemetry emulator.Telemetry, name string) int32 {
	for _, watch := range telemetry.Watches {
		if watch.Name == name {
			return watch.Raw
		}
	}
	return 0
}

func sceneOnlyIntegrationFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"opening", "stage"} {
		dir := filepath.Join(root, name)
		if err := build.CreateProject(dir, build.NewProjectOptions{SheetWidth: 16, SheetHeight: 16, MapWidth: 160, MapHeight: 120}); err != nil {
			t.Fatal(err)
		}
		project, err := assetsync.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		project.Renderer, project.FrameClock = "mode0", "display"
		if err := assetsync.SaveProject(dir, project); err != nil {
			t.Fatal(err)
		}
		m, err := assetsync.LoadMap(dir)
		if err != nil {
			t.Fatal(err)
		}
		for i := range m.Cells {
			m.Cells[i] = 1
		}
		if err := assetsync.SaveMap(dir, m); err != nil {
			t.Fatal(err)
		}
		pixels := make([][]int, 8)
		for y := range pixels {
			pixels[y] = make([]int, 8)
			for x := range pixels[y] {
				pixels[y][x] = 1
			}
		}
		if err := assetsync.SaveSpritesheet(dir, &assetsync.Spritesheet{Width: 16, Height: 16, Sprites: []assetsync.SpriteRecord{{ID: 1, X: 8, Y: 0, Width: 8, Height: 8, Pixels: pixels}}}); err != nil {
			t.Fatal(err)
		}
	}
	shared := filepath.Join(root, "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "marker.lua"), []byte("function shared_marker() pal(1, 6) end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "opening", "game.lua"), []byte("function _draw(\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage := `require("shared.marker")
ticks = 0
function _init()
  shared_marker()
end
function _update()
  ticks = ticks + 1
  if btnp(5) then scene("title") end
end
function _draw()
  cls(0)
  map(0, 0, 0, 0, 0, 31, 21)
end
`
	if err := os.WriteFile(filepath.Join(root, "stage", "game.lua"), []byte(stage), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(map[string]any{
		"editorScene": "stage",
		"scenes":      []map[string]string{{"name": "title", "path": "opening"}, {"name": "stage", "path": "stage"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scenes.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}
