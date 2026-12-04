package emulator_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

func TestLiveSceneTextPainterOrderAndReentry(t *testing.T) {
	if os.Getenv("MTILE_LIVE_INTEGRATION") != "1" {
		t.Skip("set MTILE_LIVE_INTEGRATION=1 to build and run scene text")
	}
	group := sceneOnlyIntegrationFixture(t)
	stage := filepath.Join(group, "stage")
	m, err := assetsync.LoadMap(stage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetCell(1, 1, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := assetsync.SaveMap(stage, m); err != nil {
		t.Fatal(err)
	}
	font, err := assetsync.LoadFont(stage, "pico8")
	if err != nil {
		t.Fatal(err)
	}
	font.Name, font.Advance = "small", 4
	if err := assetsync.SaveFont(stage, font); err != nil {
		t.Fatal(err)
	}
	project, err := assetsync.LoadProject(stage)
	if err != nil {
		t.Fatal(err)
	}
	project.Font = font.Name
	if err := assetsync.SaveProject(stage, project); err != nil {
		t.Fatal(err)
	}
	want := make(map[string][]byte)
	for name, lua := range map[string]string{
		"opening": `function _update() if btnp(5) then scene("stage") end end
function _draw()
 cls(0)
 map(0,0,0,0,0,31,21)
 print("AAAA",0,0,7)
end`,
		"stage": `function _update() if btnp(4) then scene("title") end end
function _draw()
 cls(0)
 map(0,0,0,0,0,31,21)
 print("AAAA",0,0,7)
 map(1,0,0,0,0,31,21)
 print(42,8,0,8)
end`,
	} {
		dir := filepath.Join(group, name)
		if err := os.WriteFile(filepath.Join(dir, "game.lua"), []byte(lua), 0o600); err != nil {
			t.Fatal(err)
		}
		want[name] = sceneTextPixels(t, dir, name == "stage")
	}
	s, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	s.UseProjectRenderer, s.SceneProfile = true, true
	rom := filepath.Join(t.TempDir(), "scene-text.gba")
	if _, err := s.Build(group, rom); err != nil {
		t.Fatal(err)
	}
	session, err := emulator.Start(os.Getenv("MTILE_PLAYER"), rom)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	for entry, name := range []string{"opening", "stage", "opening", "stage"} {
		key := []uint16{0, emulator.KeyA, emulator.KeyB, emulator.KeyA}[entry]
		var frame emulator.Frame
		for i := 0; i < 90; i++ {
			frame, err = session.Step(key, false)
			if err != nil {
				t.Fatal(err)
			}
			if i >= 30 && bytes.Equal(frame.RGBA, want[name]) {
				break
			}
		}
		if !bytes.Equal(frame.RGBA, want[name]) {
			t.Fatalf("entry %d (%s) did not reproduce the authored font and map pixels", entry, name)
		}
		stats := frame.Telemetry.Stats
		if !frame.Telemetry.DebugValid || stats.HeapCapacity != 0 || stats.LastFrame == 0 || stats.LastFrame > 1232*228 {
			t.Fatalf("entry %d performance: %+v", entry, stats)
		}
		t.Logf("entry %d (%s): %d cycles, draw %d", entry, name, stats.LastFrame, stats.LastDraw)
	}
}

// Paint expected pixels directly from the selected bitmap and map masks.
// Both maps use a solid index-1 tile. BG1 covers x=8..15 on the top row.
func sceneTextPixels(t *testing.T, dir string, layered bool) []byte {
	t.Helper()
	project, err := assetsync.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	document, err := assetsync.LoadFont(dir, project.Font)
	if err != nil {
		t.Fatal(err)
	}
	font, err := assetsync.CompileFont(document)
	if err != nil {
		t.Fatal(err)
	}
	palette := assetsync.CanonicalPaletteROM()
	bg := sceneOnlyPaletteColor(palette[1])
	screen := bytes.Repeat(bg, 240*160)
	draw := func(text string, x, color int) {
		ink := sceneOnlyPaletteColor(palette[color])
		for _, ch := range text {
			for dx, bits := range font.Columns(ch) {
				for y := 0; y < 10; y++ {
					if bits&(1<<y) != 0 {
						copy(screen[4*(y*240+x+dx):], ink)
					}
				}
			}
			x += font.CharAdvance()
		}
	}
	draw("AAAA", 0, 7)
	if layered {
		for y := range 8 {
			copy(screen[4*(y*240+8):], bytes.Repeat(bg, 8))
		}
		draw("42", 8, 8)
	}
	return screen
}
