package runtime

// Streamed scene maps may share one build-wide pool of deduplicated 32x32
// chunks instead of each scene keeping a dense plane-major cell array. The
// pool holds the cells of every distinct chunk exactly once, in ROM, and each
// scene keeps one uint16 chunk index per (storage plane, chunk row, chunk
// column). Chunks on the right or bottom map edge are padded with zero, which
// is exactly what the dense storage reports for out-of-range cells.
//
// Nothing here decompresses or caches: a pooled read is one index load plus
// the same row slice the dense path would have taken, so the existing map
// chunk cache, sparse edit overlay and R/W semantics are unchanged.

// BindMode0MapPool installs the cartridge-wide chunk pool. The pool is shared
// by every scene bank, so it is installed once before the first scene binding
// and deliberately survives scene transitions; only the per-scene chunk index
// is rebound by Init/BindMode0Scene.
func (c *Context) BindMode0MapPool(pool []uint16) {
	if c != nil {
		c.mapPool = pool
	}
}

// bindMapChunkIndex installs one scene's chunk index. An image without an
// index keeps the dense streamed representation.
func (c *Context) bindMapChunkIndex(image *AssetImage) {
	c.mapChunkIndex = image.MapChunkIndex
	c.mapChunkCols, c.mapChunkRows = mapChunkGrid(image.MapW, image.MapH)
}

func mapChunkGrid(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	return (width + MapChunkWidth - 1) / MapChunkWidth, (height + MapChunkHeight - 1) / MapChunkHeight
}

// mapPoolChunkBase resolves the pool offset of the chunk holding (x, y) on a
// dense storage plane. The returned offset always names MapChunkCells valid
// cells, so callers may index it without a second bounds check.
func (c *Context) mapPoolChunkBase(storageLayer, x, y int) (int, bool) {
	if storageLayer < 0 || x < 0 || y < 0 {
		return 0, false
	}
	chunkX, chunkY := x/MapChunkWidth, y/MapChunkHeight
	if chunkX >= c.mapChunkCols || chunkY >= c.mapChunkRows {
		return 0, false
	}
	entry := (storageLayer*c.mapChunkRows+chunkY)*c.mapChunkCols + chunkX
	if entry < 0 || entry >= len(c.mapChunkIndex) {
		return 0, false
	}
	base := int(c.mapChunkIndex[entry]) * MapChunkCells
	if base < 0 || base+MapChunkCells > len(c.mapPool) {
		return 0, false
	}
	return base, true
}

// mapPoolRow returns n pooled cells starting at (x, y). The run must stay
// inside one chunk column, which every caller guarantees by clamping to the
// 32-cell boundary. A nil result means the pooled storage is unusable.
func (c *Context) mapPoolRow(storageLayer, x, y, n int) []uint16 {
	if n <= 0 || x&(MapChunkWidth-1)+n > MapChunkWidth {
		return nil
	}
	base, ok := c.mapPoolChunkBase(storageLayer, x, y)
	if !ok {
		return nil
	}
	start := base + (y&(MapChunkHeight-1))*MapChunkWidth + x&(MapChunkWidth-1)
	return c.mapPool[start : start+n]
}

// mapBaseCell reads the authored cell behind the sparse edit overlay. index is
// the dense cell index used by the overlay and by non-pooled storage.
func (c *Context) mapBaseCell(storageLayer, x, y int, index uint32) (uint16, bool) {
	if len(c.mapChunkIndex) != 0 {
		base, ok := c.mapPoolChunkBase(storageLayer, x, y)
		if !ok {
			return 0, false
		}
		return c.mapPool[base+(y&(MapChunkHeight-1))*MapChunkWidth+x&(MapChunkWidth-1)], true
	}
	if uint64(index) >= uint64(len(c.mapROM)) {
		return 0, false
	}
	return c.mapROM[index], true
}

// mapStorageReadable reports that the bound scene has map cells to read from,
// either dense or pooled.
func (c *Context) mapStorageReadable() bool {
	return len(c.mapROM) != 0 || len(c.mapChunkIndex) != 0
}

// mapPoolIndexValid checks the image's chunk index against the installed pool.
// assetLensExact proves the index shape; this proves every entry names a whole
// resident chunk. Both run once per cartridge or scene, never per frame.
func (c *Context) mapPoolIndexValid(image *AssetImage) bool {
	if len(image.MapChunkIndex) == 0 {
		return true
	}
	pool := c.mapPool
	if len(image.MapPool) != 0 {
		pool = image.MapPool
	}
	if len(pool) == 0 || len(pool)%MapChunkCells != 0 {
		return false
	}
	chunks := len(pool) / MapChunkCells
	for _, entry := range image.MapChunkIndex {
		if int(entry) >= chunks {
			return false
		}
	}
	return true
}

// mapChunkIndexShapeValid proves a pooled image's structural contract without
// needing the pool itself: pooled storage replaces the dense array entirely,
// is streamed, names its planes explicitly, and covers the whole map exactly
// once.
func mapChunkIndexShapeValid(image *AssetImage, planeMask uint8) bool {
	if len(image.MapChunkIndex) == 0 {
		return len(image.MapPool) == 0
	}
	if len(image.Map) != 0 || !image.MapStreaming || planeMask == 0 {
		return false
	}
	cols, rows := mapChunkGrid(image.MapW, image.MapH)
	entries, ok := mulFitInt(cols*rows, mapMaskPopulation(planeMask))
	return ok && entries != 0 && len(image.MapChunkIndex) == entries
}
