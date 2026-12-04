//go:build mtile_mode0 && mtile_scene_banks && !mtile_mode0_layers0 && !tinygo

package runtime

import (
	"testing"
	"unsafe"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestMode0SceneChunkMatchesRowProjection(t *testing.T) {
	c, scene, memory, _ := sceneMapPoolFixture(t, 66, 64, func(x, y int) uint16 {
		return uint16((x + x/32 + 5*y + y/32) % 8)
	})
	scene.BGTileEntries = []uint16{0, 9, 1024 | 9, 20, 2048 | 9, 8, 7, 6}
	scene.Image.Flags[2], scene.Image.Flags[4] = 1, 3
	c.BindMode0Scene(scene, memory, make([]byte, scene.Image.SpriteN), nil)
	for _, mask := range []byte{0, 1} {
		var screen [4096]byte
		if !c.copyMode0SceneChunk(screen[:], 0, 0, 32, 32, 30, 20, mask) {
			t.Fatal("aligned window rejected")
		}
		c.copyMode0FullMapRect(0, 0, 32, 32, mask, 0, 0, 30, 20)
		if screen != c.mode0Screen[0] {
			t.Fatalf("single chunk differs from row projection with mask %d", mask)
		}
	}
	try := func(x int) bool {
		return c.copyMode0SceneChunk(c.mode0Screen[0][:], 0, 0, x, 0, 30, 20, 0)
	}
	if try(-32) || try(31) || try(64) {
		t.Fatal("accepted a clipped or crossing window")
	}
	memory.TileLinkOf = []uint8{0, 1}
	if try(0) {
		t.Fatal("ignored a linked tile")
	}
	memory.TileLinkOf = nil
	c.Mset(0, 0, 7)
	if try(0) {
		t.Fatal("ignored a live overlay")
	}
	c.BindMode0Scene(scene, memory, memory.Flags, nil)
	c.mapPool = c.mapPool[:MapChunkCells-1]
	if try(0) || c.Mget(0, 0) != 0 || c.LastMapError() != MapCacheInvalid {
		t.Fatal("accepted a truncated chunk")
	}
}

func TestMode0SceneRebuildsReusedMapShadows(t *testing.T) {
	hw.ResetForTest()
	c, scene, memory, _ := sceneMapPoolFixture(t, 64, 64, func(_, _ int) uint16 { return 5 })
	flags := make([]byte, scene.Image.SpriteN)
	for _, full := range []bool{true, false} {
		for i := range c.mode0Screen[0] {
			c.mode0Screen[0][i] = 0xee
		}
		c.mode0MapSigSet[0], c.mode0MapReady[0], c.mode0MapDirty[0] = true, true, true
		c.BindMode0Scene(scene, memory, flags, nil)
		if c.mode0Screen[0][0] != 0xee || c.mode0MapSigSet[0] || c.mode0MapReady[0] || c.mode0MapDirty[0] {
			t.Fatal("scene bind must preserve screen storage and invalidate its cache")
		}
		if uintptr(unsafe.Pointer(&c.mode0Screen[0][0]))%4 != 0 {
			t.Fatal("map shadow lost its DMA alignment")
		}
		c.BeginRenderFrame()
		c.Cls(0)
		if !full {
			c.Clip(0, 0, 64, 64)
		}
		c.Map(0, 0, 0, 0, 1, 1, 0)
		if !c.mode0MapDirty[0] || c.mode0MapFullCache[0] != full || c.mode0Screen[0] != [4096]byte{5} {
			t.Fatalf("full=%v: the first map failed to replace the entire shadow", full)
		}
	}
	// Standalone initialization must still clear every renderer byte.
	c.Init(nil, nil)
	if c.mode0Screen[0] != [4096]byte{} {
		t.Fatal("standalone initialization retained an old map shadow")
	}
}

func TestMode0SceneDefersOnlyWhollyOffscreenColdMaps(t *testing.T) {
	hw.ResetForTest()
	c, scene, memory, _ := sceneMapPoolFixture(t, 64, 64, func(_, _ int) uint16 { return 5 })
	flags := make([]byte, scene.Image.SpriteN)
	for _, origin := range [][2]int{{240, 0}, {0, 160}, {-8, 0}, {0, -8}} {
		hw.SetReg16(hw.DISPCNT, mode0Display)
		c.BindMode0Scene(scene, memory, flags, nil)
		c.PrepareMode0Scene(scene)
		c.mode0Screen[0][0] = 0xee
		c.BeginRenderFrame()
		c.Cls(0)
		c.Map(0, 0, origin[0], origin[1], 1, 1, 0)
		if c.mode0MapCalls != 1 || c.mode0MapSeen != 0 || c.mode0MapSigSet[0] || c.mode0Screen[0][0] != 0xee {
			t.Fatalf("%v: offscreen layer lost depth or uploaded a hidden shadow", origin)
		}
		c.PresentMode0Scene(scene)
		if c.preparingMode0Scene() {
			t.Fatal("first-frame deferral survived entry")
		}
		// A single visible row must force construction of the whole map.
		c.BeginRenderFrame()
		c.Cls(0)
		c.Map(0, 0, 0, 159, 1, 1, 0)
		if c.mode0MapSeen != 1 || !c.mode0MapReady[0] || !c.mode0MapDirty[0] || c.mode0Screen[0] != [4096]byte{5} {
			t.Fatalf("return from %v exposed stale map data", origin)
		}
	}
}

func TestMode0ScenePaletteReuseRequiresCommittedMatchingColors(t *testing.T) {
	hw.ResetForTest()
	c, scene, memory, _ := sceneMapPoolFixture(t, 64, 64, func(_, _ int) uint16 { return 0 })
	flags := make([]byte, scene.Image.SpriteN)
	bind := func() { c.BindMode0Scene(scene, memory, flags, nil) }
	bind()
	c.applyMode0Palettes(false)
	bind()
	if c.paletteDirty {
		t.Fatal("identical committed palette scheduled another transfer")
	}
	for _, mutate := range []func(){
		func() { c.PalRGB(2, int(c.palette[2]^1)) },
		func() { c.Pal(2, 3, 0) },
		func() { c.Pal(2, 3, 1) },
		func() { c.PalShade(1) },
		func() { c.PaltColor(2, true) },
		func() { c.cart.PoseOBJPalettes = []byte{3} },
	} {
		mutate()
		c.applyMode0Palettes(false)
		bind()
		if !c.paletteDirty || c.palette != *scene.Palette || c.paletteShade != 0 ||
			c.displayPal[2] != 2 || c.drawPal[2] != 2 || c.transp[2] {
			t.Fatal("entry reused a modified palette")
		}
		c.applyMode0Palettes(false)
	}
	c.LoadPalette(scene.Palette)
	if c.canKeepScenePalette(scene) {
		t.Fatal("pending colors do not prove hardware contents")
	}
	c.applyMode0Palettes(false)
	scene.Image.PoseOBJPalettes = []byte{2}
	if c.canKeepScenePalette(scene) {
		t.Fatal("destination OBJ palette was ignored")
	}
}

func TestMode0SharedBankRestoresOnlyWritablePrefix(t *testing.T) {
	if !mode0SharedSceneBG {
		t.Skip("requires mtile_scene_bg_shared")
	}
	hw.ResetForTest()
	words := [48]uint32{16: 0x12345678, 32: 0x87654321}
	scene := Mode0SceneAssets{
		Image: &AssetImage{SpriteN: 3}, Background: words[:],
		BGTileEntries: []uint16{0, 1, 2}, BGRestoreTiles: 2,
	}
	var c Context
	// Pretend an animation changed slot 1. A marker in slot 2 detects
	// accidental re-upload of the immutable part of the resident bank.
	hw.SetVRAM32(hw.VRAM+64, 5)
	hw.SetVRAM32(hw.VRAM+128, 6)
	c.uploadMode0Scene(&scene)
	if hw.ReadVRAM32(hw.VRAM+64) != words[16] || hw.ReadVRAM32(hw.VRAM+128) != 6 {
		t.Fatal("entry did not limit the upload to the animation prefix")
	}
	scene.BGRestoreTiles = 4
	if validMode0SceneBackground(&scene, len(scene.Background)) {
		t.Fatal("accepted a prefix larger than the resident bank")
	}
}

func TestMode0SwapBankValidationAndReentry(t *testing.T) {
	if !mode0SharedSceneBG {
		t.Skip("requires mtile_scene_bg_shared")
	}
	hw.ResetForTest()
	c, boot, memory, _ := sceneMapPoolFixture(t, 64, 64, func(_, _ int) uint16 { return 1 })
	flags := make([]byte, boot.Image.SpriteN)
	boot.Background = make([]uint32, 3*16)
	boot.Background[16], boot.Background[32] = 11, 22
	boot.BGRestoreTiles = 2
	boot.BGTileEntries = make([]uint16, boot.Image.SpriteN)
	boot.BGTileEntries[1], boot.BGTileEntries[2] = 1, 2|1024
	other := *boot
	other.Background = make([]uint32, 2*16)
	other.Background[16] = 33
	neutral := other
	neutral.Background, neutral.BGRestoreTiles = nil, 0
	neutral.BGTileEntries = make([]uint16, boot.Image.SpriteN)
	neutral.BGTileEntries[1] = 2
	valid := func(scene *Mode0SceneAssets) bool {
		return c.ValidateMode0SwapScene(scene, boot, memory, flags, nil)
	}
	if !valid(boot) || !valid(&other) || !valid(&neutral) ||
		c.ValidateMode0Scene(&other, memory, flags, nil) {
		t.Fatal("swap entries must be validated against the full boot bank")
	}
	bad := other
	bad.Background = other.Background[:31]
	if valid(&bad) {
		t.Fatal("accepted truncated restore data")
	}
	bad = other
	bad.BGRestoreTiles, bad.Background = 4, make([]uint32, 4*16)
	if valid(&bad) {
		t.Fatal("accepted restore beyond the boot bank")
	}
	bad = neutral
	bad.BGTileEntries = make([]uint16, boot.Image.SpriteN)
	bad.BGTileEntries[1] = 3
	if valid(&bad) {
		t.Fatal("accepted entry beyond the boot bank")
	}
	c.BindMode0Scene(boot, memory, flags, nil)
	c.InitHardware()
	if hw.ReadVRAM32(hw.VRAM+64) != 11 || hw.ReadVRAM32(hw.VRAM+128) != 22 {
		t.Fatal("boot did not install its own variant and the resident suffix")
	}
	hw.SetVRAM32(hw.VRAM+128, 99) // Detect any write outside the restore range.
	for _, next := range []*Mode0SceneAssets{&other, &neutral, boot, &neutral, &other, boot} {
		want := hw.ReadVRAM32(hw.VRAM + 64)
		if next.BGRestoreTiles != 0 {
			want = next.Background[16]
			hw.SetVRAM32(hw.VRAM+64, 44) // Simulate a previous animation.
		}
		c.BindMode0Scene(next, memory, flags, nil)
		c.uploadMode0Scene(next)
		if hw.ReadVRAM32(hw.VRAM+64) != want || hw.ReadVRAM32(hw.VRAM+128) != 99 {
			t.Fatal("scene restore changed a resident slot or left stale swap pixels")
		}
	}
}
