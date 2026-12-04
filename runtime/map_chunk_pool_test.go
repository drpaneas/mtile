package runtime

import "testing"

// poolStreamedMap is an independent reimplementation of the compiler's chunk
// pooling: it gathers 32x32 chunks in storage-plane, chunk-row, chunk-column
// order, pads map edges with zero and keeps one copy of each distinct chunk.
func poolStreamedMap(cells []uint16, width, height, planes int) (pool, index []uint16) {
	cols, rows := (width+MapChunkWidth-1)/MapChunkWidth, (height+MapChunkHeight-1)/MapChunkHeight
	ids := make(map[string]uint16)
	for plane := 0; plane < planes; plane++ {
		for chunkY := 0; chunkY < rows; chunkY++ {
			for chunkX := 0; chunkX < cols; chunkX++ {
				chunk := make([]uint16, MapChunkCells)
				for localY := 0; localY < MapChunkHeight; localY++ {
					y := chunkY*MapChunkHeight + localY
					if y >= height {
						break
					}
					for localX := 0; localX < MapChunkWidth; localX++ {
						x := chunkX*MapChunkWidth + localX
						if x >= width {
							break
						}
						chunk[localY*MapChunkWidth+localX] = cells[plane*width*height+y*width+x]
					}
				}
				key := make([]byte, 0, MapChunkCells*2)
				for _, cell := range chunk {
					key = append(key, byte(cell), byte(cell>>8))
				}
				id, seen := ids[string(key)]
				if !seen {
					id = uint16(len(pool) / MapChunkCells)
					ids[string(key)] = id
					pool = append(pool, chunk...)
				}
				index = append(index, id)
			}
		}
	}
	return pool, index
}

type poolFixture struct {
	dense, pooled *Context
	image         *AssetImage
	width, height int
	layers        int
	mask          uint8
}

// newPoolFixture builds one streamed map twice: once as the dense plane-major
// array and once through the shared chunk pool. Both contexts see identical
// authored cells, so every observable difference is a storage bug.
func newPoolFixture(t *testing.T, width, height, layers int, mask uint8, fill func(plane, x, y int) uint16) poolFixture {
	t.Helper()
	const spriteN = 8
	planes := mapMaskPopulation(mask)
	cells := make([]uint16, width*height*planes)
	for plane := 0; plane < planes; plane++ {
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				cells[plane*width*height+y*width+x] = fill(plane, x, y) % spriteN
			}
		}
	}
	sheet := make([]byte, spriteN*8*8)
	for i := range sheet {
		sheet[i] = byte(i%7 + 1)
	}
	flags := make([]byte, spriteN)
	newMemory := func() *AssetMemory {
		return &AssetMemory{
			SheetW: spriteN * 8, SheetH: 8, SpriteCols: spriteN, SpriteRows: 1, SpriteN: spriteN,
			MapW: width, MapH: height, MapLayers: layers, MapPlaneMask: mask, MapStreaming: true,
			Sheet: make([]byte, len(sheet)), Map: make([]uint16, MapCacheCells), Flags: make([]byte, spriteN),
			MapChunks: make([]MapChunk, MapCacheSlots), MapEdits: make([]MapEdit, MapEditCapacity),
		}
	}
	base := AssetImage{
		SheetW: spriteN * 8, SheetH: 8, SpriteCols: spriteN, SpriteRows: 1, SpriteN: spriteN,
		MapW: width, MapH: height, MapLayers: layers, MapPlaneMask: mask, MapStreaming: true,
		Sheet: sheet, Flags: flags,
	}
	denseImage := base
	denseImage.Map = cells
	pool, index := poolStreamedMap(cells, width, height, planes)
	pooledImage := base
	pooledImage.MapPool, pooledImage.MapChunkIndex = pool, index

	fixture := poolFixture{dense: new(Context), pooled: new(Context), image: &denseImage,
		width: width, height: height, layers: layers, mask: mask}
	if !fixture.dense.Init(&denseImage, newMemory()) {
		t.Fatal("dense streamed fixture was rejected")
	}
	if !fixture.pooled.Init(&pooledImage, newMemory()) {
		t.Fatal("pooled streamed fixture was rejected")
	}
	if len(fixture.pooled.mapROM) != 0 {
		t.Fatalf("pooled scene retained %d dense cells", len(fixture.pooled.mapROM))
	}
	return fixture
}

func (f poolFixture) assertReadParity(t *testing.T, stage string) {
	t.Helper()
	for layer := 0; layer < f.layers; layer++ {
		for y := -1; y <= f.height; y++ {
			for x := -1; x <= f.width; x++ {
				want, got := f.dense.MgetLayer(layer, x, y), f.pooled.MgetLayer(layer, x, y)
				if want != got {
					t.Fatalf("%s: BG%d mget(%d,%d) = %d pooled, want %d", stage, layer, x, y, got, want)
				}
			}
		}
	}
	if f.dense.LastMapError() != f.pooled.LastMapError() {
		t.Fatalf("%s: map error %d pooled, want %d", stage, f.pooled.LastMapError(), f.dense.LastMapError())
	}
}

func TestStreamingMapPoolReadsMatchDenseStorage(t *testing.T) {
	// 70x45 is not a chunk multiple, so right and bottom chunks are padded.
	fixture := newPoolFixture(t, 70, 45, 1, 1, func(_, x, y int) uint16 {
		return uint16(x/MapChunkWidth + y/MapChunkHeight)
	})
	fixture.assertReadParity(t, "ROM only")
}

func TestStreamingMapPoolReadsMatchDenseAcrossPlanes(t *testing.T) {
	// Sparse plane mask: logical BG1 and BG3 are the only stored planes.
	fixture := newPoolFixture(t, 96, 70, 4, 0x0a, func(plane, x, y int) uint16 {
		return uint16(plane*3 + x/MapChunkWidth + 2*(y/MapChunkHeight))
	})
	fixture.assertReadParity(t, "sparse planes")
}

func TestStreamingMapPoolChunkLoadsMatchPerCellReference(t *testing.T) {
	fixture := newPoolFixture(t, 70, 45, 3, 0x07, func(plane, x, y int) uint16 {
		return uint16(plane + x/MapChunkWidth + y/MapChunkHeight)
	})
	for layer := 0; layer < fixture.layers; layer++ {
		for chunkY := 0; chunkY <= fixture.height/MapChunkHeight+1; chunkY++ {
			for chunkX := 0; chunkX <= fixture.width/MapChunkWidth+1; chunkX++ {
				want := referenceChunkLoad(fixture.dense, layer, chunkX, chunkY)
				slot := fixture.pooled.loadMapLayerChunk(layer, chunkX, chunkY)
				if slot < 0 {
					t.Fatalf("BG%d chunk (%d,%d) did not load from the pool", layer, chunkX, chunkY)
				}
				got := fixture.pooled.cart.Map[slot*MapChunkCells : (slot+1)*MapChunkCells]
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("BG%d chunk (%d,%d) cell (%d,%d) = %d, want %d",
							layer, chunkX, chunkY, i%MapChunkWidth, i/MapChunkWidth, got[i], want[i])
					}
				}
			}
		}
	}
}

func TestStreamingMapPoolWritesMatchDenseStorage(t *testing.T) {
	fixture := newPoolFixture(t, 70, 45, 3, 0x07, func(plane, x, y int) uint16 {
		return uint16(plane + x/MapChunkWidth + y/MapChunkHeight)
	})
	edits := []struct{ layer, x, y, id int }{
		{0, 0, 0, 5}, {0, 31, 0, 3}, {0, 32, 0, 2}, {0, 69, 44, 1},
		{1, 33, 31, 4}, {2, 64, 32, 1}, {2, 0, 44, 3},
		// Writing the authored value back must not consume an overlay slot.
		{0, 5, 5, int(fixture.dense.Mget(5, 5))},
		// Writes outside the map and outside the sprite range are ignored.
		{0, -1, 0, 1}, {0, 70, 44, 1}, {1, 0, 45, 1}, {0, 1, 1, 999},
	}
	for _, edit := range edits {
		fixture.dense.MsetLayer(edit.layer, edit.x, edit.y, edit.id)
		fixture.pooled.MsetLayer(edit.layer, edit.x, edit.y, edit.id)
	}
	if fixture.dense.mapEditCount != fixture.pooled.mapEditCount {
		t.Fatalf("pooled overlay holds %d edits, want %d", fixture.pooled.mapEditCount, fixture.dense.mapEditCount)
	}
	if fixture.dense.mapEditBounds != fixture.pooled.mapEditBounds {
		t.Fatalf("pooled edit bounds %v, want %v", fixture.pooled.mapEditBounds, fixture.dense.mapEditBounds)
	}
	fixture.assertReadParity(t, "with edits")
	// Reverting an edited cell to its authored value keeps both stores equal.
	fixture.dense.MsetLayer(0, 0, 0, int(mapAuthoredCell(fixture.image, 0, 0, 0, fixture.mask, fixture.width, fixture.height)))
	fixture.pooled.MsetLayer(0, 0, 0, int(mapAuthoredCell(fixture.image, 0, 0, 0, fixture.mask, fixture.width, fixture.height)))
	fixture.assertReadParity(t, "after reverting an edit")
}

// mapAuthoredCell reads the dense image directly, independently of any
// runtime storage decision.
func mapAuthoredCell(image *AssetImage, layer, x, y int, mask uint8, width, height int) uint16 {
	storage, ok := mapPlaneSlot(mask, layer, image.MapLayers)
	if !ok {
		return 0
	}
	return image.Map[storage*width*height+y*width+x]
}

func TestStreamingMapPoolMsetFailsClosedWithAFullOverlay(t *testing.T) {
	fixture := newPoolFixture(t, 70, 45, 1, 1, func(_, x, y int) uint16 {
		return uint16(x/MapChunkWidth + y/MapChunkHeight)
	})
	for _, c := range []*Context{fixture.dense, fixture.pooled} {
		c.mapEditCount = MapEditFillLimit
		c.ClearMapError()
	}
	// A write that differs from the authored cell cannot be admitted; one that
	// matches it is not an edit at all. Both answers must come from the pool.
	authored := mapAuthoredCell(fixture.image, 0, 40, 40, fixture.mask, fixture.width, fixture.height)
	fixture.dense.Mset(40, 40, int(authored)+1)
	fixture.pooled.Mset(40, 40, int(authored)+1)
	if fixture.dense.LastMapError() != MapEditFull || fixture.pooled.LastMapError() != MapEditFull {
		t.Fatalf("full-overlay write reported %d pooled, want %d", fixture.pooled.LastMapError(), fixture.dense.LastMapError())
	}
	for _, c := range []*Context{fixture.dense, fixture.pooled} {
		c.ClearMapError()
		c.Mset(40, 40, int(authored))
	}
	if fixture.dense.LastMapError() != MapOK || fixture.pooled.LastMapError() != MapOK {
		t.Fatalf("idempotent write reported %d pooled, want %d", fixture.pooled.LastMapError(), fixture.dense.LastMapError())
	}
}

func TestStreamingMapPoolRejectsInvalidImages(t *testing.T) {
	const width, height, spriteN = 64, 64, 4
	cells := make([]uint16, width*height)
	for i := range cells {
		cells[i] = uint16(i / MapChunkCells % 2)
	}
	pool, index := poolStreamedMap(cells, width, height, 1)
	newMemory := func() *AssetMemory {
		return &AssetMemory{
			SheetW: spriteN * 8, SheetH: 8, SpriteCols: spriteN, SpriteRows: 1, SpriteN: spriteN,
			MapW: width, MapH: height, MapLayers: 1, MapPlaneMask: 1, MapStreaming: true,
			Sheet: make([]byte, spriteN*64), Map: make([]uint16, MapCacheCells), Flags: make([]byte, spriteN),
			MapChunks: make([]MapChunk, MapCacheSlots), MapEdits: make([]MapEdit, MapEditCapacity),
		}
	}
	valid := AssetImage{
		SheetW: spriteN * 8, SheetH: 8, SpriteCols: spriteN, SpriteRows: 1, SpriteN: spriteN,
		MapW: width, MapH: height, MapLayers: 1, MapPlaneMask: 1, MapStreaming: true,
		Sheet: make([]byte, spriteN*64), Flags: make([]byte, spriteN),
		MapPool: pool, MapChunkIndex: index,
	}
	var c Context
	if !c.Init(&valid, newMemory()) {
		t.Fatal("valid pooled image was rejected")
	}
	for name, mutate := range map[string]func(image *AssetImage){
		"chunk id past the pool": func(image *AssetImage) {
			broken := append([]uint16(nil), index...)
			broken[2] = uint16(len(pool) / MapChunkCells)
			image.MapChunkIndex = broken
		},
		"dense array retained": func(image *AssetImage) { image.Map = cells },
		"short chunk index":    func(image *AssetImage) { image.MapChunkIndex = index[:len(index)-1] },
		"ragged pool":          func(image *AssetImage) { image.MapPool = pool[:len(pool)-1] },
		"missing pool":         func(image *AssetImage) { image.MapPool = nil },
		"implicit plane mask":  func(image *AssetImage) { image.MapPlaneMask = 0 },
		"fixed storage":        func(image *AssetImage) { image.MapStreaming = false },
	} {
		image := valid
		mutate(&image)
		var broken Context
		if broken.Init(&image, newMemory()) {
			t.Fatalf("pooled image with %s was accepted", name)
		}
	}
}
