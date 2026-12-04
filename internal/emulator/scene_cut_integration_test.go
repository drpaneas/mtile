package emulator_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

type sceneCutCase struct {
	titleTiles, stageTiles int
	shared, smallMap       bool
	swaps                  int
	blackOnEntry           [2]int // stage, title
}

// Inspect every LCD scan, including the first one after a switch. A late
// write to the palette, glyphs, OAM or map can tear just the top few lines.
// The profile mailbox alone cannot tell us what was actually visible.
func TestLiveSceneCut(t *testing.T) {
	if os.Getenv("MTILE_LIVE_INTEGRATION") != "1" {
		t.Skip("set MTILE_LIVE_INTEGRATION=1 to run scene cuts in mGBA")
	}
	for _, test := range []sceneCutCase{
		{titleTiles: 1, stageTiles: 2},
		{titleTiles: 1, stageTiles: 2, smallMap: true},
		{titleTiles: 1, stageTiles: 320},
		{titleTiles: 1, stageTiles: 600, blackOnEntry: [2]int{1, 0}},
		{titleTiles: 1, stageTiles: 600, shared: true},
		// One BG has 960 slots. Exercise both sides of the VBlank guard.
		{titleTiles: 400, stageTiles: 600, shared: true, swaps: 40},
		{titleTiles: 800, stageTiles: 800, shared: true, swaps: 640, blackOnEntry: [2]int{1, 1}},
	} {
		name := fmt.Sprintf("%d_tiles", test.stageTiles)
		if test.smallMap {
			name += "_small_map"
		}
		if test.shared {
			name += "_shared"
		}
		if test.swaps > 0 {
			name += "_swaps"
		}
		t.Run(name, func(t *testing.T) {
			group := sceneOnlyIntegrationFixture(t)
			if test.smallMap {
				// The stage uses two screens. The title keeps its large map.
				m := &assetsync.Map{Width: 60, Height: 20, Cells: make([]int, 60*20)}
				if err := assetsync.SaveMap(filepath.Join(group, "stage"), m); err != nil {
					t.Fatal(err)
				}
			}
			title := sceneCutBank(t, filepath.Join(group, "opening"), test.titleTiles, 6, "AA", 5, "stage", test.shared)
			stage := sceneCutBank(t, filepath.Join(group, "stage"), test.stageTiles, 8, "B", 4, "title", test.shared)
			for _, profile := range []bool{false, true} {
				t.Run(fmt.Sprintf("profile_%t", profile), func(t *testing.T) {
					runSceneCuts(t, group, title, stage, test, profile)
				})
			}
		})
	}
}

func runSceneCuts(t *testing.T, group string, title, stage []byte, test sceneCutCase, profile bool) {
	s, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	s.UseProjectRenderer, s.SceneProfile = true, profile
	result, err := s.Build(group, filepath.Join(t.TempDir(), "cut.gba"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ROM %d, EWRAM %d, IWRAM %d bytes", result.ROMSize, result.EWRAMUsed, result.IWRAMUsed)
	if result.SceneBGUsage.Shared != test.shared || result.SceneBGUsage.Swaps != test.swaps {
		t.Fatalf("expected shared=%t with %d swap slots, got %+v", test.shared, test.swaps, result.SceneBGUsage)
	}
	session, err := emulator.Start(os.Getenv("MTILE_PLAYER"), result.ROMPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	step := func(key uint16) emulator.Frame {
		t.Helper()
		f, err := session.Step(key, false)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	var f emulator.Frame
	for range 60 {
		f = step(0)
	}
	black := bytes.Repeat([]byte{0, 0, 0, 255}, 240*160)
	for entry := range 4 {
		key, from, to := emulator.KeyA, title, stage
		delay := test.blackOnEntry[entry%2]
		if entry%2 == 1 {
			key, from, to = emulator.KeyB, stage, title
		}
		before := f.Telemetry.Stats
		// Step samples the key while the outgoing image scans.
		// The following scan is either the complete new image
		// or a single black scan for the oversized upload.
		want := [][]byte{from}
		if delay > 0 {
			want = append(want, black)
		}
		want = append(want, to, to)
		for scan, image := range want {
			f = step(key)
			key = 0
			if !bytes.Equal(f.RGBA, image) {
				t.Fatalf("entry %d scan %d mismatch (old=%v black=%v new=%v)", entry, scan,
					bytes.Equal(f.RGBA, from), bytes.Equal(f.RGBA, black), bytes.Equal(f.RGBA, to))
			}
			if profile {
				stats := f.Telemetry.Stats
				if !f.Telemetry.DebugValid || stats.HeapCapacity != 0 {
					t.Fatalf("entry %d scan %d missing heapless telemetry", entry, scan)
				}
				if scan == delay+1 {
					t.Logf("entry %d: %d cycles (update %d draw %d present %d), %d black scans", entry, stats.LastFrame, stats.LastUpdate, stats.LastDraw, stats.LastBlit, delay)
					// Each load uses less than a refresh of CPU work.
					// A wait to reveal a large upload must affect MissedFrames
					// without inflating CPU work.
					if stats.LastUpdate == 0 || stats.LastDraw == 0 || stats.LastFrame <= before.LastFrame || stats.LastFrame >= 1232*228 {
						t.Fatalf("invalid switch timing: %+v", stats)
					}
					if stats.LastBlit == 0 || (delay == 0 && stats.LastBlit >= 1232*68) {
						t.Fatalf("invalid transfer timing: %+v", stats)
					}
				}
			}
		}
		if profile {
			stats := f.Telemetry.Stats
			if stats.Frames-before.Frames != uint32(len(want)-delay) || stats.MissedFrames-before.MissedFrames != uint32(delay) {
				t.Fatalf("entry %d: %d scans including %d black, profiler counted %d updates and %d misses",
					entry, len(want), delay, stats.Frames-before.Frames, stats.MissedFrames-before.MissedFrames)
			}
		}
	}
}

// Encode each tile number in ten pixels so the large bank remains large
// after BG deduplication. Derive the reference from tile and glyph pixels.
func sceneCutBank(t *testing.T, dir string, n, color int, label string, button int, target string, shared bool) []byte {
	t.Helper()
	sheet := &assetsync.Spritesheet{Width: 256, Height: (n/32 + 1) * 8}
	for id := 1; id <= n; id++ {
		mark := color + 1
		if shared && id == 1 {
			// The same tile pixels can have different display palettes.
			mark = 7
		}
		s := assetsync.SpriteRecord{ID: id, X: id % 32 * 8, Y: id / 32 * 8, Width: 8, Height: 8, Pixels: make([][]int, 8)}
		for y := range 8 {
			s.Pixels[y] = make([]int, 8)
			for x := range 8 {
				s.Pixels[y][x] = 1
				if (id>>(8*y+x))&1 != 0 {
					s.Pixels[y][x] = mark
				}
			}
		}
		if shared {
			// Prevent mirrored numbers from collapsing the intended bank size.
			s.Pixels[6][1] = 5
		}
		sheet.Sprites = append(sheet.Sprites, s)
	}
	if err := assetsync.SaveSpritesheet(dir, sheet); err != nil {
		t.Fatal(err)
	}
	m, err := assetsync.LoadMap(dir)
	if err != nil {
		t.Fatal(err)
	}
	palette := assetsync.CanonicalPaletteROM()
	palette[1] = palette[color]
	want := make([]byte, 240*160*4)
	for y := range 20 {
		for x := range 30 {
			i := (30*y + x) % n
			m.Cells[y*m.Width+x] = i + 1
			for dy, row := range sheet.Sprites[i].Pixels {
				for dx, v := range row {
					copy(want[4*((8*y+dy)*240+8*x+dx):], sceneOnlyPaletteColor(palette[v]))
				}
			}
		}
	}
	// Keep additional tiles in the bank even though this draw shows only
	// the first 30x20 cells.
	for i := 600; i < n; i++ {
		m.Cells[20*m.Width+i-600] = i + 1
	}
	if err := assetsync.SaveMap(dir, m); err != nil {
		t.Fatal(err)
	}
	p, err := assetsync.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := assetsync.LoadFont(dir, p.Font)
	if err != nil {
		t.Fatal(err)
	}
	font, err := assetsync.CompileFont(doc)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range label {
		for x, bits := range font.Columns(r) {
			for y := range 10 {
				if bits&(1<<y) != 0 {
					copy(want[4*(y*240+i*font.CharAdvance()+x):], sceneOnlyPaletteColor(palette[11]))
				}
			}
		}
	}
	lua := fmt.Sprintf(`function _init() pal(1,%d) end
function _update() if btnp(%d) then scene(%q) end end
function _draw()
  cls(0)
  map(0,0,0,0,0,30,20)
  print(%q,0,0,11)
end`, color, button, target, label)
	if err := os.WriteFile(filepath.Join(dir, "game.lua"), []byte(lua), 0o600); err != nil {
		t.Fatal(err)
	}
	return want
}
