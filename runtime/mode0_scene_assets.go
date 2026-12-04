package runtime

// Mode0SceneAssets contains the immutable renderer data emitted for a scene.
// One cartridge chooses the largest working slices across its scenes. A pose
// streaming span is in uint32 words, with its base in 8bpp OBJ tiles.
type Mode0SceneAssets struct {
	Image   *AssetImage
	Font    *Font
	Palette *[256]uint16
	// Background is the full bank at boot. With shared swap slots, later
	// scenes store only their replacement prefix, ordered by physical slot.
	Background []uint32
	// BGTileEntries is optional: logical ID to physical tile and H/V flip bits.
	BGTileEntries []uint16
	// TextKeys and TextTiles describe this font's sorted 8bpp OBJ atlas.
	TextKeys, TextTiles []uint32
	PoseStageBase       int
	PoseStageWords      int
	NeedsSave           bool
	// The compiler proved that this bank never writes sprite flags.
	FlagsReadOnly bool
	// Exclusive end of a shared bank's swap and animation restore range.
	BGRestoreTiles uint16
}
