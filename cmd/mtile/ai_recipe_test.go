package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

// Use the published files verbatim. Only the artwork normally drawn in the
// editor is synthetic. Each tile has a single colored pixel at its origin.
func TestAIRoomGuide(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "moths")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(runNew([]string{"-map-width", "60", "-map-height", "20", dir}, io.Discard))
	tile := func(id, ink int) assetsync.SpriteRecord {
		pixels := make([][]int, 8)
		for y := range pixels {
			pixels[y] = make([]int, 8)
		}
		pixels[0][0] = ink
		return assetsync.SpriteRecord{ID: id, X: id * 8, Width: 8, Height: 8, Pixels: pixels}
	}
	bg, err := assetsync.LoadSpritesheet(dir)
	must(err)
	bg.Sprites = []assetsync.SpriteRecord{tile(1, 6)}
	must(assetsync.SaveSpritesheet(dir, bg))
	m, err := assetsync.LoadMap(dir)
	must(err)
	for _, x := range []int{1, 32} {
		_, err := m.SetCell(0, x, 19, 1)
		must(err)
	}
	must(assetsync.SaveMap(dir, m))
	obj := &assetsync.Spritesheet{Width: 16, Height: 8, Sprites: []assetsync.SpriteRecord{tile(0, 9), tile(1, 12)}}
	must(assetsync.SaveObjSheet(dir, obj))
	must(assetsync.SavePoses(dir, &assetsync.PoseFile{Version: 1, Poses: []assetsync.PoseRecord{
		{Name: "wings_up", Parts: []assetsync.PosePartRecord{{Tile: 0}}},
		{Name: "wings_down", Parts: []assetsync.PosePartRecord{{Tile: 1}}},
	}}))
	must(assetsync.SaveAnimationWorkspace(dir, &assetsync.AnimationWorkspace{Version: 1, Clips: []assetsync.AnimationClip{
		{Name: "flutter", Frames: []int{0, 1}, FPS: 2},
	}}))
	font, err := assetsync.LoadFont(dir, "arcade")
	must(err)
	font.Name = "moth-hud"
	must(assetsync.SaveFont(dir, font))
	project, err := assetsync.LoadProject(dir)
	must(err)
	project.Font = font.Name
	must(assetsync.SaveProject(dir, project))

	guide := strings.ReplaceAll(aiRoomGuide, "\r\n", "\n")
	for name, lang := range map[string]string{"map-objects.json": "json", "game.lua": "lua"} {
		_, block, found := strings.Cut(guide, "```"+lang+"\n")
		source, _, closed := strings.Cut(block, "\n```")
		if !found || !closed {
			t.Fatalf("missing %s example", name)
		}
		must(os.WriteFile(filepath.Join(dir, name), []byte(source+"\n"), 0600))
	}
	m, err = assetsync.LoadMap(dir)
	must(err)
	if len(m.Objects) != 2 || !m.RoomPlayable(1) || !m.RoomPlayable(2) {
		t.Fatal("expected two moths and two playable rooms")
	}
	if m.ObjectPreviews["moth"].Pose != "wings_up" {
		t.Fatal("missing moth preview in Map Editor")
	}
	for _, edited := range []bool{false, true} {
		if edited {
			m.Objects[0].X += 240
			must(assetsync.SaveMap(dir, m))
			obj.Sprites[1].Pixels[0][0] = 15
			must(assetsync.SaveObjSheet(dir, obj))
			clip, err := assetsync.LoadAnimationWorkspace(dir)
			must(err)
			clip.Clips[0].Frames = []int{1, 0}
			must(assetsync.SaveAnimationWorkspace(dir, clip))
			for _, glyph := range font.Glyphs {
				if glyph.Codepoint == 'R' {
					glyph.Columns[0] ^= 1
				}
			}
			must(assetsync.SaveFont(dir, font))
		}
		report := (build.Service{UseProjectRenderer: true}).CheckProject(dir, nil)
		if !report.RendererReady {
			t.Fatalf("edited=%v: %+v", edited, report.Diagnostics)
		}
		t.Logf("edited=%v: %s (%s)", edited, report.Renderer.Selected, report.Renderer.Reason)
		t.Run(fmt.Sprintf("native_edited=%v", edited), func(t *testing.T) {
			if os.Getenv("MTILE_VERIFY_SCENE_EDITOR") != "1" {
				t.Skip("set MTILE_VERIFY_SCENE_EDITOR=1 for native pixel checks")
			}
			verifyRoomGuidePixels(t, dir, font, edited)
		})
	}
}

func verifyRoomGuidePixels(t *testing.T, dir string, font *assetsync.Font, edited bool) {
	s, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	s.UseProjectRenderer = true
	boot, down := 1, 12
	if edited {
		s.PreviewRoom = 2
		boot, down = 2, 15
	}
	rom := filepath.Join(t.TempDir(), "moths.gba")
	if _, err := s.Build(dir, rom); err != nil {
		t.Fatal(err)
	}
	helper, err := emulator.ResolveHelper()
	if err != nil {
		t.Fatal(err)
	}
	player, err := emulator.Start(helper, rom)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = player.Close() }()
	bitmap, err := assetsync.CompileFont(font)
	if err != nil {
		t.Fatal(err)
	}
	palette := assetsync.CanonicalPaletteROM()
	color := func(id int) []byte {
		rgba := []byte{0, 0, 0, 255}
		for channel := range 3 {
			v := byte(palette[id] >> (5 * channel) & 31)
			rgba[channel] = v<<3 | v>>2
		}
		return rgba
	}
	expected := func(room, wing int) []byte {
		screen := bytes.Repeat(color(0), 240*160)
		put := func(x, y, ink int) { copy(screen[4*(y*240+x):], color(ink)) }
		put(8*room, 152, 6)
		if room == boot { // The edited build previews the moved moth's new room.
			put(48, 64, wing)
		}
		if room == 2 {
			put(120, 96, wing)
		}
		for i, r := range fmt.Sprintf("ROOM %d", room) {
			for dx, bits := range bitmap.Columns(r) {
				for y := 0; bits != 0; y++ {
					if bits&1 != 0 {
						put(8+i*bitmap.CharAdvance()+dx, 8+y, 7)
					}
					bits >>= 1
				}
			}
		}
		return screen
	}
	for visit, room := range []int{boot, 3 - boot, boot} {
		key := uint16(0)
		if visit > 0 {
			key = emulator.KeyLeft
			if room == 2 {
				key = emulator.KeyRight
			}
		}
		upPixels, downPixels := expected(room, 9), expected(room, down)
		var seenUp, seenDown bool
		for range 120 {
			frame, err := player.Step(key, false)
			if err != nil {
				t.Fatal(err)
			}
			up, down := bytes.Equal(frame.RGBA, upPixels), bytes.Equal(frame.RGBA, downPixels)
			if visit == 0 && !seenUp && !seenDown && (up || down) && down != edited {
				t.Fatal("first visible frame did not follow the saved clip order")
			}
			seenUp = seenUp || up
			seenDown = seenDown || down
			if seenUp && seenDown {
				break
			}
		}
		if !seenUp || !seenDown {
			t.Fatalf("visit %d room %d: authored screen matched wings_up=%v wings_down=%v", visit, room, seenUp, seenDown)
		}
	}
}
