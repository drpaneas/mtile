package runtime

import "github.com/drpaneas/mtile/runtime/audio"

// Screen dimensions are the native GBA display dimensions. FramebufferSize is
// one 240x160 indexed image: a Mode 4 VRAM page, or the tile canvas's RAM
// framebuffer. The selected renderer decides its storage at compile time.
const (
	ScreenWidth      = 240
	ScreenHeight     = 160
	FramebufferSize  = ScreenWidth * ScreenHeight
	defaultDrawColor = 12
)

// Context owns all mutable runtime state. It must always be passed by pointer.
// renderState is build-tag selected so each renderer links only its own
// graphics state.
type Context struct {
	sceneBankState //nolint:unused // Carries state under mtile_scene_banks.
	font           *Font
	poseVariant    int
	// tileLinkScanLayers marks logical layers whose linked objects are found
	// by scanning visible cells (see tileLinkMutated). tileLinkSite and its
	// window/stride are the next map draw's Mode 0 object allocation.
	tileLinkScanLayers                           uint8
	tileLinkSite, tileLinkWindow, tileLinkStride int
	cart                                         *AssetMemory

	renderState
	drawPal         [256]byte
	displayPal      [256]byte
	transp          [256]bool
	palette         [256]uint16
	paletteReady    bool
	paletteDirty    bool
	paletteShade    int
	transpKey0      bool
	drawPalIdentity bool

	keys             uint16
	prevKeys         uint16
	hold             [ButtonCount]uint16
	updateTick       uint32
	tickRate         int
	frameSkips       uint32
	mode0DisplayPace bool

	profileEnabled   bool
	profileFrames    uint32
	profileMisses    uint32
	lastFrameCycles  uint32
	maxFrameCycles   uint32
	lastUpdateCycles uint32
	maxUpdateCycles  uint32
	lastDrawCycles   uint32
	maxDrawCycles    uint32
	profilePhaseTick uint32
	lastPresentStart uint16
	lastPresentEnd   uint16
	mapError         MapError
	// mapROM is the bound scene's dense plane-major cells. It is empty when the
	// scene reads through the shared chunk pool instead; mapPool is cartridge
	// wide, while mapChunkIndex and its grid belong to the bound scene.
	mapROM        []uint16
	mapPool       []uint16
	mapChunkIndex []uint16
	mapChunkCols  int
	mapChunkRows  int
	mapStamp      uint32
	mapEditCount  int
	mapEditBounds [4]mapEditBounds

	blitKind       BlitKind
	lastBlitStart  uint16
	lastBlitEnd    uint16
	lastBlitCycles uint32

	drawReady bool
	camX      int
	camY      int
	clipX0    int
	clipY0    int
	clipX1    int
	clipY1    int
	cursor    drawCursor
	rng       uint32
	rngReady  bool

	heap        Heap
	heapReady   bool
	lastHeapErr HeapError
	staticTab   [staticStringSlots]StaticString
	staticHold  [staticStringSlots]string
	staticN     uint16

	nativeAudio *audio.Controller
	pcmAudio    *audio.PCMController
	saveMemory  *SaveMemory
	saveWait    uint16
	pause       pauseState
}

// drawCursor is the current draw cursor. One draw colour is shared by
// drawing functions and print(), so keeping the colour with the cursor
// prevents the implicit print form from losing state between calls.
type drawCursor struct {
	x     int
	y     int
	color byte
}

// Init copies image into ram when assetLensExact passes. It always clears
// c.cart first so a failed re-init cannot leave a stale pointer.
func (c *Context) Init(image *AssetImage, ram *AssetMemory) bool {
	c.resetAssetBindings()
	c.resetRendererState()
	c.mapPool = nil
	if !assetLensExact(image, ram) || !c.mapPoolIndexValid(image) {
		return false
	}
	ram.SheetW, ram.SheetH = image.SheetW, image.SheetH
	ram.SpriteCols, ram.SpriteRows = image.SpriteCols, image.SpriteRows
	ram.MapW, ram.MapH = image.MapW, image.MapH
	ram.MapLayers = normalizedMapLayers(image.MapLayers)
	ram.MapPlaneMask = uint8(normalizedMapPlaneMask(image.MapPlaneMask, ram.MapLayers, len(image.Map), image.MapW*image.MapH))
	ram.SpriteN = image.SpriteN
	ram.MapStreaming = image.MapStreaming
	ram.SheetReadOnly = sheetStorageReadOnly || image.SheetReadOnly || ram.SheetReadOnly || len(ram.Sheet) == 0
	if sheetStorageReadOnly || ram.SheetReadOnly {
		// Copy only authored non-empty 8x8 cells and their logical-ID index.
		// The draw hot path stays in EWRAM; empty declared capacity consumes
		// two index bytes rather than 64 pixel bytes per cell.
		copy(ram.Sheet, image.Sheet)
		copy(ram.SheetIndex, image.SheetIndex)
	} else {
		copy(ram.Sheet, image.Sheet)
	}
	copy(ram.Flags, image.Flags)
	if mapStorageStreaming || !mapStorageFixed && image.MapStreaming {
		for i := range ram.Map {
			ram.Map[i] = 0
		}
		for i := range ram.MapChunks {
			ram.MapChunks[i] = MapChunk{}
		}
		for i := range ram.MapEdits {
			ram.MapEdits[i] = MapEdit{}
		}
		c.mapROM = image.Map
		c.mapPool = image.MapPool
		c.bindMapChunkIndex(image)
	} else {
		copy(ram.Map, image.Map)
	}
	c.borrowAssetMetadata(image, ram)
	return true
}

func (c *Context) resetAssetBindings() {
	c.poseVariant = 0
	c.tileLinkScanLayers = 0
	c.cart = nil
	// The chunk pool is cartridge-wide ROM installed before any binding, so
	// only the dense cells and the scene's own chunk index are released here.
	c.mapROM = nil
	c.mapChunkIndex = nil
	c.mapChunkCols, c.mapChunkRows = 0, 0
	c.mapStamp = 0
	c.mapEditCount = 0
	c.mapEditBounds = [4]mapEditBounds{}
	c.PalShade(0)
}

func (c *Context) borrowAssetMetadata(image *AssetImage, ram *AssetMemory) {
	c.mapError = MapOK
	// Poses are read-only cart metadata: no per-cart mutation path exists for
	// them, so ram borrows the image's backing arrays instead of copying
	// pixel/array data into EWRAM.
	ram.AnimationClips, ram.AnimationFrames = image.AnimationClips, image.AnimationFrames
	ram.PoseIndex = image.PoseIndex
	ram.PoseParts = image.PoseParts
	ram.PoseOBJIndex = image.PoseOBJIndex
	ram.PoseOBJParts = image.PoseOBJParts
	ram.PoseOBJTiles = image.PoseOBJTiles
	ram.PoseOBJResident, ram.PoseOBJResidentBase = image.PoseOBJResident, image.PoseOBJResidentBase
	ram.PoseOBJPalettes, ram.PoseVariantBaseCount, ram.PoseVariantNames = image.PoseOBJPalettes, image.PoseVariantBaseCount, image.PoseVariantNames
	ram.ObjSheetW, ram.ObjSheetH = image.ObjSheetW, image.ObjSheetH
	ram.ObjSpriteCols, ram.ObjSpriteRows = image.ObjSpriteCols, image.ObjSpriteRows
	ram.ObjSpriteN = image.ObjSpriteN
	ram.ObjSheet = image.ObjSheet
	ram.ObjSheetIndex = image.ObjSheetIndex
	c.cart = ram
}

// CartReady reports whether Init most recently succeeded. It is useful for a
// generated startup path that wants to fail closed without exposing the asset
// backing pointer.
func (c *Context) CartReady() bool {
	return c != nil && c.cart != nil
}

// CollectIfNeeded is implemented in heap.go. It runs the Cheney collector
// when the bump cursor has passed 75% of the active semispace.
