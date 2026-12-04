//go:build mtile_mode0 && mtile_scene_banks && mtile_mode0_obj && mtile_mode0_text && !tinygo

package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestMode0SceneRunMatchesStaticPrint(t *testing.T) {
	hw.ResetForTest()
	var generic, runs Context
	// Rebind the same contexts to a larger atlas, the default spacing,
	// then the first atlas again. Both shapes occur in two colors.
	for _, advance := range []int{4, 12, 0, 4} {
		font := *DefaultFont()
		font.ASCII['A'-32] = [6]uint16{1, 0, 0, 0, 0, 1}
		font.Extra = []FontGlyph{{Codepoint: 'Ω', Columns: [6]uint16{1, 1 << 9}}}
		font.Advance = advance
		glyphs := []mode0TextTestGlyph{{'A', 7}, {'A', 13}, {'Ω', 7}, {'Ω', 13}}
		if advance == 12 {
			for i := 1; i <= 32; i++ {
				glyphs = append(glyphs, mode0TextTestGlyph{'Z', byte(i)})
			}
		}
		for _, c := range []*Context{&generic, &runs} {
			if !c.SetFont(&font) {
				t.Fatal("invalid test font")
			}
			loadMode0TextTestAtlas(t, c, glyphs...)
		}
		// Encode scene-local physical addresses independently of the
		// runtime's glyph layout. Keys sort by codepoint, then color.
		codes := make(map[uint32]uint16)
		tile := generic.mode0TextBase
		for _, key := range generic.mode0TextKeys {
			size := Mode0GlyphTileCount(&font, rune(key>>8))
			codes[key] = uint16(tile * 2)
			if size == 2 {
				codes[key] |= 0x8000
			}
			tile += size
		}
		for _, tc := range []struct {
			name       string
			x, y       Value
			camX, camY int
			maps       int
		}{
			{"visible", IntVal(64), IntVal(32), 0, 0, 0},
			{"camera and depth", IntVal(64), IntVal(32), 5, 3, 1},
			{"top and left", IntVal(-8), IntVal(-9), 0, 0, 0},
			{"wrap", IntVal(229), IntVal(8), 0, 0, mode0LayerCount},
			{"right and bottom", IntVal(238), IntVal(155), 0, 0, 0},
			{"offscreen", IntVal(512), IntVal(256), 0, 0, 0},
			{"implicit x", NilVal(), IntVal(32), 2, 1, 0},
			{"implicit y", IntVal(0), NilVal(), 0, 0, 0},
		} {
			for _, c := range []*Context{&generic, &runs} {
				c.BeginRenderFrame()
				c.Camera(tc.camX, tc.camY)
				c.Cursor(231, 14, 2)
				c.mode0MapCalls = tc.maps
			}
			check := func(text string, x, y Value, color byte) {
				t.Helper()
				var tiles []uint16
				for _, ch := range text {
					tiles = append(tiles, codes[Mode0TextGlyphKey(ch, color)])
				}
				want := generic.PrintStaticV(generic.InternStatic(text), x, y, IntVal(int(color)))
				got := runs.PrintSceneRun(tiles, x, y, color)
				if got != want || runs.cursor != generic.cursor {
					t.Fatalf("%s, advance %d, %q: return %d/%d, cursor %+v/%+v",
						tc.name, advance, text, got, want, runs.cursor, generic.cursor)
				}
				if runs.mode0ObjectCount != generic.mode0ObjectCount ||
					runs.mode0OAMDirty != generic.mode0OAMDirty || runs.mode0OAM != generic.mode0OAM {
					t.Fatalf("%s, advance %d, %q, color %d: queued OAM differs", tc.name, advance, text, color)
				}
			}
			check("AΩAA", tc.x, tc.y, 7)
			check("AΩAA", tc.x, tc.y, 13)
			check("", NilVal(), NilVal(), 7)
			check("Ω", NilVal(), NilVal(), 7)
			// Exercise the last slots and the return value at capacity.
			generic.mode0ObjectCount = mode0ObjectLimit - 3
			runs.mode0ObjectCount = mode0ObjectLimit - 3
			check("AΩAA", IntVal(16), IntVal(16), 13)
		}
	}
}
