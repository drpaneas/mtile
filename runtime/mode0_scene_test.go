//go:build mtile_mode0 && mtile_scene_banks && !tinygo

package runtime

import (
	"github.com/drpaneas/mtile/runtime/hw"
	"testing"
)

func TestMode0SceneRequestsRespectUpdateAndFirstRequest(t *testing.T) {
	var c Context
	c.QueueMode0Scene(5)
	if next := c.TakeMode0SceneRequest(); next != -1 {
		t.Fatalf("request outside update leaked: %d", next)
	}
	c.BeginMode0SceneUpdate()
	c.QueueMode0Scene(0)
	c.QueueMode0Scene(2)
	c.EndMode0SceneUpdate()
	if next := c.TakeMode0SceneRequest(); next != 0 {
		t.Fatalf("first request did not win: %d", next)
	}
	if next := c.TakeMode0SceneRequest(); next != -1 {
		t.Fatalf("request was not consumed: %d", next)
	}
}

func TestSceneMemoryBindsOwnPoseWindowAndImmutableSheet(t *testing.T) {
	flags := [10]byte{}
	poses := [128]uint32{}
	first := Mode0SceneAssets{Image: &AssetImage{SpriteN: 10, Sheet: []byte{5}}, PoseStageBase: 440, PoseStageWords: 128}
	second := Mode0SceneAssets{Image: &AssetImage{SpriteN: 4, Sheet: []byte{9}}}
	memory := AssetMemory{Map: []uint16{19}}
	first.configureMemory(&memory, flags[:], poses[:])
	if len(memory.Flags) != 10 || len(memory.PoseOBJStage) != 128 || memory.PoseOBJStageBase != 440 || memory.Sheet[0] != 5 {
		t.Fatal("first bank lost its immutable sheet or staged pose window")
	}
	second.configureMemory(&memory, flags[:], poses[:])
	if len(memory.Flags) != 4 || len(memory.PoseOBJStage) != 0 || memory.PoseOBJStageBase != 0 || memory.Sheet[0] != 9 || memory.Map[0] != 19 {
		t.Fatal("second bank retained stale pose bindings or discarded shared map backing")
	}
}

func TestMode0SceneReadOnlyAndWritableFlags(t *testing.T) {
	c, reader, memory, _ := sceneMapPoolFixture(t, 64, 64, func(_, _ int) uint16 { return 1 })
	reader.FlagsReadOnly = true
	reader.Image.Flags[1] = 0x81
	if !c.ValidateMode0Scene(reader, memory, nil, nil) {
		t.Fatal("read-only scene required flag RAM")
	}
	flags := reader.Image.Flags
	reader.Image.Flags = flags[:len(flags)-1]
	if c.ValidateMode0Scene(reader, memory, nil, nil) {
		t.Fatal("read-only scene accepted a truncated ROM")
	}
	reader.Image.Flags = flags

	// The smaller scene needs a private copy. The working buffer is
	// deliberately too small to fit the other scene.
	writer := *reader
	image := *reader.Image
	image.SheetW, image.SpriteCols, image.SpriteN = 16, 2, 2
	image.SheetIndex, image.Flags = image.SheetIndex[:2], []byte{0, 9}
	writer.FlagsReadOnly, writer.Image = false, &image
	ram := make([]byte, 2)
	if c.ValidateMode0Scene(&writer, memory, ram[:1], nil) || !c.ValidateMode0Scene(&writer, memory, ram, nil) {
		t.Fatal("incorrect writable flag capacity")
	}
	for range 2 {
		c.BindMode0Scene(reader, memory, ram, nil)
		if &memory.Flags[0] != &flags[0] || c.FgetByte(1) != 0x81 || !c.Fget(1, 7) {
			t.Fatal("read-only scene did not borrow its ROM flags")
		}
		c.BindMode0Scene(&writer, memory, ram, nil)
		if &memory.Flags[0] != &ram[0] || c.FgetByte(1) != 9 {
			t.Fatal("writable scene did not restore its flags on entry")
		}
		c.FsetByte(1, 4)
		c.Fset(1, 0, true)
		if c.FgetByte(1) != 5 || image.Flags[1] != 9 || flags[1] != 0x81 {
			t.Fatal("writable scene modified an authored flag byte")
		}
	}
}

func TestMode0HiddenSceneCommitAfterFirstVBlankLine(t *testing.T) {
	hw.ResetForTest()
	c := &Context{}
	c.InitHardware()
	c.BeginMode0DisplayFrame()
	c.BeginRenderFrame()
	c.Cls(3)
	const backdrop = 0x167B
	c.PalRGB(3, backdrop)
	c.mode0ColdCycles = 1 // conservative full commit reservation
	c.PrepareRender()
	hw.SetReg16(hw.DISPCNT, 0)
	hw.SetPaletteRAM16(0, 0)
	hw.SetVCountForTest(162)
	c.PresentMode0Scene(&Mode0SceneAssets{})
	if c.frameSkips != 0 || c.paletteDirty || hw.ReadPaletteRAM16(0) != backdrop {
		t.Fatal("hidden scene was not committed at a VBlank reached after line 160")
	}
}

func TestMode0InitialPackedSceneStagesPhysicalBackground(t *testing.T) {
	if mode0LayerCount == 0 {
		t.Skip("no background VRAM in a zero-layer cartridge")
	}
	hw.ResetForTest()
	c := &Context{}
	image := AssetImage{SpriteN: mode0TileLimit + 1, SheetReadOnly: true, MapStreaming: true}
	entries := make([]uint16, image.SpriteN)
	entries[image.SpriteN-1] = 1025
	words := [32]uint32{16: 0x0b070501}
	scene := Mode0SceneAssets{Image: &image, Background: words[:], BGTileEntries: entries}
	memory := AssetMemory{}
	scene.configureMemory(&memory, make([]byte, image.SpriteN), nil)
	c.cart = &memory
	c.InitHardware()
	if got := hw.ReadVRAM32(hw.VRAM + 64); got != words[16] {
		t.Fatalf("cold packed scene left physical tile 1 at %#x", got)
	}
	if got := c.mode0BGTileEntry(uint16(image.SpriteN - 1)); got != 1025 {
		t.Fatalf("cold packed scene lost the logical tile's flip: %d", got)
	}
}

// A scene reads only the cartridge-global chunk pool, so an image that carries
// its own pool must be rejected before the shell binds it.
func TestMode0SceneValidationRejectsImageOwnedMapPool(t *testing.T) {
	const width, height, spriteN = 64, 64, 4
	image := AssetImage{
		SheetW: spriteN * 8, SheetH: 8, SpriteCols: spriteN, SpriteRows: 1, SpriteN: spriteN,
		MapW: width, MapH: height, MapLayers: 1, MapPlaneMask: 1, MapStreaming: true, SheetReadOnly: true,
		Sheet: make([]byte, spriteN*64), SheetIndex: make([]uint16, spriteN),
		Flags: make([]byte, spriteN), Map: make([]uint16, width*height),
	}
	scene := Mode0SceneAssets{Image: &image, Palette: &[256]uint16{}, Font: DefaultFont()}
	newMemory := func() *AssetMemory {
		return &AssetMemory{
			Map: make([]uint16, MapCacheCells), MapChunks: make([]MapChunk, MapCacheSlots),
			MapEdits: make([]MapEdit, MapEditCapacity),
		}
	}
	var c Context
	if !c.ValidateMode0Scene(&scene, newMemory(), make([]byte, spriteN), nil) {
		t.Fatal("scene using the cartridge-global map pool was rejected")
	}
	// The same scene with its map in an image-owned pool: every chunk names
	// the single resident chunk, so only the new rule can reject it.
	pooled := image
	pooled.Map = nil
	pooled.MapPool = make([]uint16, MapChunkCells)
	pooled.MapChunkIndex = make([]uint16, width/MapChunkWidth*height/MapChunkHeight)
	broken := scene
	broken.Image = &pooled
	if c.ValidateMode0Scene(&broken, newMemory(), make([]byte, spriteN), nil) {
		t.Fatal("scene with an image-owned map pool was accepted")
	}
}
