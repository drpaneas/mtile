//go:build mtile_mode0 && mtile_scene_banks

package runtime

import "github.com/drpaneas/mtile/runtime/hw"

const mode0SceneBanks = true

// FadedMode0Scene requires a committed blackout, never a pending effect.
func (c *Context) FadedMode0Scene() bool {
	return mode0AllDark() && hw.GetReg16(hw.DISPCNT) == 0
}

type sceneBankState struct {
	requestedScene int
	acceptScene    bool
	sceneEntering  bool
}

func (c *Context) preparingMode0Scene() bool { return c.sceneEntering }

// QueueMode0Scene records the first request made in the current update. The
// generated shell owns the display boundary and consumes the request.
func (c *Context) QueueMode0Scene(index int) {
	if c.acceptScene && c.requestedScene == 0 && index >= 0 {
		c.requestedScene = index + 1
	}
}

func (c *Context) BeginMode0SceneUpdate() { c.acceptScene = true }

func (c *Context) EndMode0SceneUpdate() { c.acceptScene = false }

func (c *Context) TakeMode0SceneRequest() int {
	index := c.requestedScene - 1
	c.requestedScene = 0
	return index
}

// ValidateMode0Scene verifies compiler-owned data and the shared capacities
// before the generated shell changes the visible cartridge.
func (c *Context) ValidateMode0Scene(scene *Mode0SceneAssets, memory *AssetMemory, flags []byte, poses []uint32) bool {
	if scene == nil {
		return false
	}
	return c.validateMode0Scene(scene, memory, flags, poses, len(scene.Background))
}

// ValidateMode0SwapScene checks entries against the full bank installed by
// InitHardware. The other scenes carry only their own restore words in ROM.
func (c *Context) ValidateMode0SwapScene(scene, boot *Mode0SceneAssets, memory *AssetMemory, flags []byte, poses []uint32) bool {
	if !mode0SharedSceneBG || scene == nil || boot == nil || len(scene.BGTileEntries) == 0 ||
		(scene != boot && len(scene.Background) != int(scene.BGRestoreTiles)*16) {
		return false
	}
	return c.validateMode0Scene(scene, memory, flags, poses, len(boot.Background))
}

func (c *Context) validateMode0Scene(scene *Mode0SceneAssets, memory *AssetMemory, flags []byte, poses []uint32, bankWords int) bool {
	if scene.Image == nil || scene.Palette == nil ||
		scene.Image.SpriteN < 0 || (!scene.FlagsReadOnly && scene.Image.SpriteN > len(flags)) ||
		scene.PoseStageWords < 0 || scene.PoseStageWords > len(poses) ||
		scene.PoseStageWords%16 != 0 || scene.PoseStageBase < 0 ||
		scene.PoseStageBase > Mode0ObjectTileLimit-scene.PoseStageWords/16 ||
		!validMode0SceneBackground(scene, bankWords) ||
		!scene.Image.SheetReadOnly || !scene.Image.MapStreaming ||
		// A scene binds only the cartridge-global pool installed with
		// BindMode0MapPool; BindMode0Scene never adopts an image-owned pool,
		// so one validated here would later be read from the wrong storage.
		len(scene.Image.MapPool) != 0 {
		return false
	}
	previousFont := c.font
	if !c.SetFont(scene.Font) {
		return false
	}
	c.font = previousFont
	if !scene.validTextAtlas() {
		return false
	}
	scene.configureMemory(memory, flags, poses)
	return assetLensExact(scene.Image, memory) && c.mapPoolIndexValid(scene.Image)
}

func validMode0SceneBackground(scene *Mode0SceneAssets, bankWords int) bool {
	if int(scene.BGRestoreTiles)*16 > len(scene.Background) || len(scene.Background) > bankWords {
		return false
	}
	if len(scene.BGTileEntries) == 0 {
		return len(scene.Background) == 0 || scene.Image.SpriteN <= mode0TileLimit && len(scene.Background) == scene.Image.SpriteN*16
	}
	tiles := bankWords / 16
	if len(scene.BGTileEntries) != scene.Image.SpriteN || scene.BGTileEntries[0] != 0 ||
		bankWords%16 != 0 || tiles == 0 || tiles > mode0TileLimit {
		return false
	}
	for _, entry := range scene.BGTileEntries {
		if entry >= 4096 || int(entry&1023) >= tiles {
			return false
		}
	}
	return true
}

func (scene *Mode0SceneAssets) configureMemory(memory *AssetMemory, flags []byte, poses []uint32) {
	image := scene.Image
	memory.SheetW, memory.SheetH = image.SheetW, image.SheetH
	memory.SpriteCols, memory.SpriteRows, memory.SpriteN = image.SpriteCols, image.SpriteRows, image.SpriteN
	memory.MapW, memory.MapH, memory.MapLayers, memory.MapPlaneMask = image.MapW, image.MapH, image.MapLayers, image.MapPlaneMask
	memory.MapStreaming, memory.SheetReadOnly = true, true
	memory.Sheet, memory.SheetIndex = image.Sheet, image.SheetIndex
	memory.Mode0BGTileEntries = scene.BGTileEntries
	memory.Mode0BGCharacters = nil
	if len(scene.BGTileEntries) != 0 {
		memory.Mode0BGCharacters = scene.Background
	}
	if scene.FlagsReadOnly {
		memory.Flags = image.Flags
	} else {
		memory.Flags = flags[:image.SpriteN]
	}
	memory.PoseOBJStage, memory.PoseOBJStageBase = poses[:scene.PoseStageWords], scene.PoseStageBase
}

// BindMode0Scene installs a previously validated scene and resets its drawing
// and map state. Input, time, profiler, audio and save state belong to the cart.
func (c *Context) BindMode0Scene(scene *Mode0SceneAssets, memory *AssetMemory, flags []byte, poses []uint32) {
	keepPalette := c.canKeepScenePalette(scene)
	// Take the count before resetAssetBindings. A reused, untouched overlay
	// is already empty. New backing or any prior edits need a full reset.
	emptyOverlay := c.cart == memory && memory.MapStreaming && c.mapEditCount == 0
	scene.configureMemory(memory, flags, poses)
	c.resetAssetBindings()
	c.mode0RendererMetadata = mode0RendererMetadata{}
	// Chunk validity owns the backing pixels. Clearing the chunk records is
	// enough, so leave the inactive cache cells and immutable sheet untouched.
	clear(memory.MapChunks)
	if !emptyOverlay {
		clear(memory.MapEdits)
	}
	if !scene.FlagsReadOnly {
		copy(memory.Flags, scene.Image.Flags)
	}
	c.mapROM = scene.Image.Map
	c.bindMapChunkIndex(scene.Image)
	c.borrowAssetMetadata(scene.Image, memory)
	c.font = scene.Font
	if !keepPalette {
		c.PalReset()
		c.LoadPalette(scene.Palette)
	}
	c.drawReady = false
	c.CameraReset()
	c.ClipReset()
	c.pause.enabled = false
}

// Test the committed colors and both remaps before replacing the old cart.
// A pending write, shade or custom OBJ palette requires a fresh upload.
// The presenter always sets the backdrop separately, even after a blackout.
func (c *Context) canKeepScenePalette(scene *Mode0SceneAssets) bool {
	if !c.paletteReady || c.paletteDirty || c.paletteShade != 0 ||
		!c.drawPalIdentity || !c.transpKey0 || c.cart == nil ||
		len(c.cart.PoseOBJPalettes) != 0 || len(scene.Image.PoseOBJPalettes) != 0 ||
		scene.Palette == nil {
		return false
	}
	// TinyGo expands whole-array equality into hundreds of comparisons.
	for i := range c.palette {
		if c.palette[i] != scene.Palette[i] || c.displayPal[i] != byte(i) {
			return false
		}
	}
	return true
}

// PrepareMode0Scene gives the first draw its glyph and pose plans without
// disturbing the previous scan. A committed blackout already released VRAM,
// so that path can use the visible interval for the bank uploads as well.
func (c *Context) PrepareMode0Scene(scene *Mode0SceneAssets) {
	c.sceneEntering = true
	c.bindMode0SceneText(scene)
	c.bindMode0SceneObjects()
	if c.FadedMode0Scene() {
		c.uploadMode0Scene(scene)
	}
}

func (c *Context) uploadMode0Scene(scene *Mode0SceneAssets) {
	if mode0SharedSceneBG {
		// Slot zero stays blank. Restore swaps and animation targets before
		// the incoming draw's BG copies. The immutable suffix stays in VRAM.
		if n := int(scene.BGRestoreTiles); n > 1 {
			hw.CopyWordsToVRAM32DMA(scene.Background[16:], hw.VRAM+64, (n-1)*16)
		}
	} else if n := len(scene.Background); n != 0 {
		hw.CopyWordsToVRAM32DMA(scene.Background, hw.VRAM, n)
	}
	c.uploadMode0SceneText(scene)
	c.uploadMode0SceneObjects()
}

// PresentMode0Scene uses the same first-frame commit for cuts and fades.
func (c *Context) PresentMode0Scene(scene *Mode0SceneAssets) {
	c.sceneEntering = false
	c.presentMode0Frame(scene)
}

// A cut hides the old layers only at VBlank. If the entire commit fits,
// scanout never sees the black backdrop. Otherwise it covers every write,
// including DMAs that cross the end of VBlank.
func (c *Context) beginMode0SceneCut(scene *Mode0SceneAssets) {
	c.cancelMode0Window()
	hw.SetPaletteRAM16(0, 0)
	hw.SetReg16(hw.DISPCNT, 0)
	c.uploadMode0Scene(scene)
}
