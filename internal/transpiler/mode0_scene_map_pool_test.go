package transpiler

import "testing"

// poolFixture builds compact plane-major cells. Fixtures keep whole chunks
// uniform so a chunk's identity is simply its first cell.
func poolFixture(width, height, planes int, cell func(plane, x, y int) uint16) []uint16 {
	cells := make([]uint16, width*height*planes)
	for plane := 0; plane < planes; plane++ {
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				cells[plane*width*height+y*width+x] = cell(plane, x, y)
			}
		}
	}
	return cells
}

func poolChunk(t *testing.T, pool *MapChunkPool, id uint16) []uint16 {
	t.Helper()
	chunks := pool.Chunks()
	start := int(id) * mapPoolChunkCells
	if start+mapPoolChunkCells > len(chunks) {
		t.Fatalf("chunk %d is outside a %d-cell pool", id, len(chunks))
	}
	return chunks[start : start+mapPoolChunkCells]
}

func TestMapChunkPoolDeduplicatesIdenticalChunks(t *testing.T) {
	// Four chunk columns of one 32x32 chunk each; columns 0 and 2 are equal.
	const width, height = 128, 32
	cells := poolFixture(width, height, 1, func(_, x, _ int) uint16 {
		return uint16(x/32%2 + 1)
	})
	pool := NewMapChunkPool()
	index := pool.add(cells, width, height, 1)
	if len(index) != 4 {
		t.Fatalf("chunk index = %v, want four entries", index)
	}
	if index[0] != index[2] || index[1] != index[3] || index[0] == index[1] {
		t.Fatalf("chunk index = %v, want alternating deduplicated ids", index)
	}
	if pool.ChunkCount() != 2 {
		t.Fatalf("pool holds %d chunks, want 2 unique", pool.ChunkCount())
	}
	for i, want := range []uint16{1, 2} {
		for offset, got := range poolChunk(t, pool, uint16(i)) {
			if got != want {
				t.Fatalf("pool chunk %d cell %d = %d, want %d", i, offset, got, want)
			}
		}
	}
}

func TestMapChunkPoolSharesChunksBetweenScenes(t *testing.T) {
	const width, height = 128, 64
	cells := poolFixture(width, height, 1, func(_, x, _ int) uint16 {
		return uint16(x/32%2 + 1)
	})
	pool := NewMapChunkPool()
	first := pool.add(cells, width, height, 1)
	second := pool.add(cells, width, height, 1)
	if len(first) != 8 || len(second) != 8 {
		t.Fatalf("indices %v / %v, want eight entries each", first, second)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("second scene index %v does not reuse the first %v", second, first)
		}
	}
	if pool.ChunkCount() != 2 {
		t.Fatalf("pool holds %d chunks, want the first scene's 2 reused", pool.ChunkCount())
	}
}

func TestMapChunkPoolKeepsPlaneOrderAndRowMajorChunks(t *testing.T) {
	// 4x3 chunks per plane, two planes. Each plane repeats its four chunk
	// columns down every chunk row, so the pool keeps eight distinct chunks.
	const width, height, planes = 128, 96, 2
	cells := poolFixture(width, height, planes, func(plane, x, _ int) uint16 {
		return uint16(1 + plane*4 + x/32)
	})
	pool := NewMapChunkPool()
	index := pool.add(cells, width, height, planes)
	if len(index) != planes*3*4 {
		t.Fatalf("chunk index has %d entries, want %d", len(index), planes*3*4)
	}
	if pool.ChunkCount() != 8 {
		t.Fatalf("pool holds %d chunks, want 8 distinct", pool.ChunkCount())
	}
	// Entry order is storage plane, then chunk row, then chunk column.
	for entry, id := range index {
		plane, column := entry/12, entry%4
		want := uint16(1 + plane*4 + column)
		if got := poolChunk(t, pool, id)[0]; got != want {
			t.Fatalf("index entry %d names chunk value %d, want %d", entry, got, want)
		}
	}
}

func TestGatherMapChunkPadsPartialEdgesWithZero(t *testing.T) {
	// 40x36 covers two chunk columns and two chunk rows with ragged edges.
	const width, height = 40, 36
	cells := poolFixture(width, height, 1, func(_, _, _ int) uint16 { return 9 })
	chunk := make([]uint16, mapPoolChunkCells)
	for _, edge := range []struct {
		name           string
		chunkX, chunkY int
		columns, rows  int
	}{
		{"interior", 0, 0, mapPoolChunkWidth, mapPoolChunkHeight},
		{"right", 1, 0, width - mapPoolChunkWidth, mapPoolChunkHeight},
		{"bottom", 0, 1, mapPoolChunkWidth, height - mapPoolChunkHeight},
		{"corner", 1, 1, width - mapPoolChunkWidth, height - mapPoolChunkHeight},
	} {
		// Dirty the buffer first: gathering must not leak the previous chunk.
		for i := range chunk {
			chunk[i] = 0xffff
		}
		gatherMapChunk(chunk, cells, 0, edge.chunkX, edge.chunkY, width, height)
		for y := 0; y < mapPoolChunkHeight; y++ {
			for x := 0; x < mapPoolChunkWidth; x++ {
				want := uint16(0)
				if x < edge.columns && y < edge.rows {
					want = 9
				}
				if got := chunk[y*mapPoolChunkWidth+x]; got != want {
					t.Fatalf("%s chunk cell (%d,%d) = %d, want %d", edge.name, x, y, got, want)
				}
			}
		}
	}
}

func TestMapChunkPoolRefusesScenesThatWouldGrow(t *testing.T) {
	// Every chunk is unique, so pooling would add an index without removing
	// a single cell.
	const width, height = 64, 64
	cells := poolFixture(width, height, 1, func(_, x, y int) uint16 {
		return uint16(y*width + x + 1)
	})
	pool := NewMapChunkPool()
	if index := pool.add(cells, width, height, 1); index != nil {
		t.Fatalf("unique-chunk scene was pooled with %d entries", len(index))
	}
	if pool.ChunkCount() != 0 || len(pool.Chunks()) != 0 {
		t.Fatalf("refused scene left %d chunks in the pool", pool.ChunkCount())
	}
	// A later scene that does benefit still pools, with ids starting at zero.
	shared := poolFixture(width, height, 1, func(_, _, _ int) uint16 { return 3 })
	index := pool.add(shared, width, height, 1)
	if len(index) != 4 || index[0] != 0 || pool.ChunkCount() != 1 {
		t.Fatalf("index %v with %d pooled chunks, want four entries sharing chunk 0", index, pool.ChunkCount())
	}
}

func TestMapChunkPoolIsDeterministic(t *testing.T) {
	const width, height, planes = 96, 96, 2
	cells := poolFixture(width, height, planes, func(plane, x, y int) uint16 {
		return uint16((x/32*7 + y/32*13 + plane) % 5)
	})
	first, second := NewMapChunkPool(), NewMapChunkPool()
	a, b := first.add(cells, width, height, planes), second.add(cells, width, height, planes)
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("index lengths %d and %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("index entry %d differs: %d vs %d", i, a[i], b[i])
		}
	}
	chunksA, chunksB := first.Chunks(), second.Chunks()
	if len(chunksA) != len(chunksB) {
		t.Fatalf("pool sizes %d and %d", len(chunksA), len(chunksB))
	}
	for i := range chunksA {
		if chunksA[i] != chunksB[i] {
			t.Fatalf("pool cell %d differs: %d vs %d", i, chunksA[i], chunksB[i])
		}
	}
}

func TestMapChunkPoolIgnoresNonSceneCartridges(t *testing.T) {
	cells := poolFixture(64, 64, 1, func(_, _, _ int) uint16 { return 1 })
	pool := NewMapChunkPool()
	g := &generator{opts: Options{MapW: 64, MapH: 64, MapLayers: 1, MapPlaneMask: 1,
		MapStreaming: true, Renderer: RendererMode0, MapChunkPool: pool}, mapCompact: cells}
	if index := g.planSharedMapChunks(); index != nil {
		t.Fatalf("single project emitted a %d-entry chunk index", len(index))
	}
	g.opts.Mode0SceneBank = true
	g.opts.MapStreaming = false
	if index := g.planSharedMapChunks(); index != nil {
		t.Fatalf("fixed-storage scene emitted a %d-entry chunk index", len(index))
	}
	g.opts.MapStreaming = true
	if index := g.planSharedMapChunks(); len(index) != 4 {
		t.Fatalf("streamed scene bank index = %v, want four entries", index)
	}
}
