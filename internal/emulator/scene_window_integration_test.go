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

// The backdrop is visible through a diagonal strip. Only the region outside
// WIN0 allows color effects, so full darkness must preserve the strip.
func TestLiveSceneWindowDarkness(t *testing.T) {
	if os.Getenv("MTILE_LIVE_INTEGRATION") != "1" {
		t.Skip("set MTILE_LIVE_INTEGRATION=1 to check WIN0 and darkness in mGBA")
	}
	group := sceneOnlyIntegrationFixture(t)
	lua := `function _draw()
 cls(7)
 map(0,0,0,0,0,31,21)
 windowmask(0,32)
 for y=0,159 do windowspan(y,y,y+80) end
 if btn(5) then windowmask() end
 darkness(16)
end`
	if err := os.WriteFile(filepath.Join(group, "stage", "game.lua"), []byte(lua), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	s.UseProjectRenderer, s.ScenePreview = true, "stage"
	result, err := s.Build(group, filepath.Join(t.TempDir(), "win0.gba"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := emulator.Start(os.Getenv("MTILE_PLAYER"), result.ROMPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	strip := bytes.Repeat([]byte{0, 0, 0, 255}, 240*160)
	black := bytes.Clone(strip)
	row := bytes.Repeat(sceneOnlyPaletteColor(assetsync.CanonicalPaletteROM()[7]), 80)
	for y := range 160 {
		copy(strip[4*(240*y+y):], row)
	}
	step := func(key uint16) emulator.Frame {
		t.Helper()
		f, err := session.Step(key, false)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	var frame emulator.Frame
	for range 60 {
		frame = step(0)
	}
	before := frame.Telemetry.Stats
	peak := uint32(0)
	for i := range 120 {
		var key uint16
		if i%2 == 0 {
			key = emulator.KeyA
		}
		frame = step(key)
		// Input is sampled while the image from the preceding update scans.
		want := strip
		if i%2 == 1 {
			want = black
		}
		if !bytes.Equal(want, frame.RGBA) {
			t.Fatalf("scan %d did not match the expected window", i)
		}
		peak = max(peak, frame.Telemetry.Stats.LastFrame)
	}
	after := frame.Telemetry.Stats
	if !frame.Telemetry.DebugValid || peak == 0 || peak >= 280896 || after.Frames-before.Frames != 120 || after.MissedFrames != before.MissedFrames {
		t.Fatalf("window cadence: before %+v, after %+v, peak %d", before, after, peak)
	}
	t.Logf("120 exact scans, peak %d cycles, EWRAM %d, IWRAM %d", peak, result.EWRAMUsed, result.IWRAMUsed)
}
