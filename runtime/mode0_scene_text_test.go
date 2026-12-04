//go:build mtile_mode0 && mtile_scene_banks && mtile_mode0_text && mtile_mode0_obj && !tinygo

package runtime

import (
	"encoding/binary"
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestMode0SceneAtlasLayoutForShortAndMixedGlyphs(t *testing.T) {
	hw.ResetForTest()
	font := *DefaultFont()
	for ch := 'A'; ch <= 'C'; ch++ {
		font.ASCII[ch-32] = [6]uint16{1}
	}
	c := &Context{}
	for _, tall := range []bool{false, true, false} {
		want := [3]uint16{0, 1, 2}
		font.ASCII['B'-32][0] = 1
		if tall {
			font.ASCII['B'-32][0] = 1 << 8
			want = [3]uint16{0, 0x8001, 3}
		}
		if !c.SetFont(&font) {
			t.Fatal("invalid test font")
		}
		loadMode0TextTestAtlas(t, c, mode0TextTestGlyph{'A', 7}, mode0TextTestGlyph{'B', 7}, mode0TextTestGlyph{'C', 7})
		if got := [3]uint16(c.mode0TextLayout[:3]); got != want {
			t.Fatalf("tall=%v: offsets and shapes = %v, want %v", tall, got, want)
		}
	}
}

func TestMode0SceneTextBootSwitchAndReentry(t *testing.T) {
	hw.ResetForTest()
	var c Context
	image := AssetImage{
		SheetW: 8, SheetH: 8, SpriteCols: 1, SpriteRows: 1, SpriteN: 1,
		MapW: 64, MapH: 64, MapLayers: 1, MapPlaneMask: 1, MapStreaming: true, SheetReadOnly: true,
		Sheet: make([]byte, 64), SheetIndex: []uint16{0},
		Flags: []byte{0}, Map: make([]uint16, 64*64),
	}
	memory := AssetMemory{
		Map: make([]uint16, MapCacheCells), MapChunks: make([]MapChunk, MapCacheSlots),
		MapEdits: make([]MapEdit, MapEditCapacity),
	}
	flags := make([]byte, 1)
	glyphScene := func(row, advance int) Mode0SceneAssets {
		font := *DefaultFont()
		font.ASCII['A'-32] = [6]uint16{1 << row}
		font.Advance = advance
		pixels := BuildMode0GlyphTileWithFont(&font, 'A', 7)
		words := make([]uint32, Mode0GlyphTileCount(&font, 'A')*16)
		for i := range words {
			words[i] = binary.LittleEndian.Uint32(pixels[4*i:])
		}
		return Mode0SceneAssets{Image: &image, Font: &font, Palette: &[256]uint16{},
			TextKeys: []uint32{Mode0TextGlyphKey('A', 7)}, TextTiles: words}
	}
	first, second := glyphScene(0, 4), glyphScene(9, 6)

	// A sibling without text can place a resident pose over the previous
	// scene's glyphs, even though the shared runtime links text.
	poses := image
	poses.PoseIndex, poses.PoseParts = []PoseRange{{Count: 1}}, []PosePart{{}}
	poses.PoseOBJIndex = []PoseOBJRange{{Count: 1, TileCount: 1}}
	poses.PoseOBJParts = []PoseOBJ{{Width: 8, Height: 8}}
	poses.PoseOBJResidentBase = Mode0TextTileBase
	poses.PoseOBJResident = make([]uint32, 16)
	poses.PoseOBJResident[0] = 0x09090909
	textFree := Mode0SceneAssets{Image: &poses, Font: DefaultFont(), Palette: &[256]uint16{}}

	for i, scene := range []*Mode0SceneAssets{&first, &second, &textFree, &first} {
		if !c.ValidateMode0Scene(scene, &memory, flags, nil) {
			t.Fatalf("entry %d failed validation", i)
		}
		hw.SetReg16(hw.DISPCNT, 0)
		c.BindMode0Scene(scene, &memory, flags, nil)
		if i == 0 {
			c.InitHardware()
			c.StageMode0SceneText(scene)
			c.FinalizeInitHardware()
		} else {
			c.PrepareMode0Scene(scene)
		}
		if scene == &textFree {
			c.BeginRenderFrame()
			c.Cls(0)
			c.PresentMode0Scene(scene)
			if c.mode0TextTileCount != 0 || c.mode0TextObjectTileReserved(479) ||
				hw.ReadVRAM32(hw.OBJVRAM+Mode0TextTileBase*64) != poses.PoseOBJResident[0] {
				t.Fatal("text-free scene retained a glyph reservation or failed to load its resident pose")
			}
			continue
		}
		c.BeginRenderFrame()
		c.Cls(0)
		if end := c.PrintStaticV(c.InternStatic("AA"), IntVal(0), IntVal(0), IntVal(7)); end != 2*scene.Font.Advance {
			t.Fatalf("entry %d printed width %d", i, end)
		}
		if i == 0 {
			c.PresentRender()
		} else {
			c.PresentMode0Scene(scene)
		}
		pixels := composeMode0Objects(t)
		for pos, color := range pixels {
			row := 0
			if scene == &second {
				row = 9
			}
			want := byte(0)
			if pos == row*240 || pos == row*240+scene.Font.Advance {
				want = 7
			}
			if color != want {
				t.Fatalf("entry %d pixel %d = %d, want %d", i, pos, color, want)
			}
		}
	}

	broken := first
	broken.Image = &poses
	if c.ValidateMode0Scene(&broken, &memory, flags, nil) {
		t.Fatal("scene with a pose overlapping its text atlas accepted")
	}
	broken = second
	broken.TextTiles = first.TextTiles
	if c.ValidateMode0Scene(&broken, &memory, flags, nil) {
		t.Fatal("short atlas accepted for a two-tile glyph")
	}
}
