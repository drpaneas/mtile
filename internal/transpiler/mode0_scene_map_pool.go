package transpiler

import (
	"strings"

	runtimeapi "github.com/drpaneas/mtile/runtime"
)

// Streamed Mode 0 scene groups store their maps as one build-wide pool of
// deduplicated 32x32 chunks plus a per-scene uint16 chunk index. Scene maps
// are authored from shared rooms and repeat whole chunks heavily, so the pool
// removes that duplication from ROM without compressing anything: the runtime
// still reads plain uint16 cells, one row at a time, out of cartridge ROM.
//
// Chunks are gathered from the same compact plane-major cells the generator
// already emits, in storage-plane, chunk-row, chunk-column order. Right and
// bottom edge chunks are zero-padded, which is exactly what dense storage
// reports for out-of-range cells.
const (
	mapPoolChunkWidth  = runtimeapi.MapChunkWidth
	mapPoolChunkHeight = runtimeapi.MapChunkHeight
	mapPoolChunkCells  = runtimeapi.MapChunkCells
	// Chunk ids are uint16 in both the index and the runtime bounds check.
	mapPoolChunkLimit = 1 << 16
)

// MapChunkPool accumulates one build's unique scene-map chunks. A single pool
// is shared by every scene bank of a scene group; it is not safe for
// concurrent use, matching the sequential scene compile loop.
type MapChunkPool struct {
	chunks []uint16
	ids    map[string]uint16
}

// NewMapChunkPool returns an empty build-wide scene-map chunk pool.
func NewMapChunkPool() *MapChunkPool {
	return &MapChunkPool{ids: make(map[string]uint16)}
}

// Chunks returns the pool payload in pool-id order. It is empty when no scene
// adopted pooled storage.
func (p *MapChunkPool) Chunks() []uint16 {
	if p == nil {
		return nil
	}
	return p.chunks
}

// ChunkCount is the number of distinct chunks retained by the pool.
func (p *MapChunkPool) ChunkCount() int {
	if p == nil {
		return 0
	}
	return len(p.chunks) / mapPoolChunkCells
}

// add registers one scene's compact plane-major cells and returns its chunk
// index, or nil when the scene keeps dense storage. A scene is pooled only
// when its own contribution - the chunks it adds plus its index - is smaller
// than the dense array it replaces, so adopting pooled storage can never grow
// the cartridge, whatever the rest of the group looks like.
func (p *MapChunkPool) add(cells []uint16, width, height, planes int) []uint16 {
	if p == nil || width <= 0 || height <= 0 || planes <= 0 {
		return nil
	}
	planeCells, ok := checkedProduct(width, height)
	if !ok {
		return nil
	}
	denseCells, ok := checkedProduct(planeCells, planes)
	if !ok || len(cells) != denseCells {
		return nil
	}
	cols := (width + mapPoolChunkWidth - 1) / mapPoolChunkWidth
	rows := (height + mapPoolChunkHeight - 1) / mapPoolChunkHeight
	index := make([]uint16, 0, planes*rows*cols)
	mark, added := len(p.chunks), make([]string, 0, 64)
	chunk := make([]uint16, mapPoolChunkCells)
	for plane := 0; plane < planes; plane++ {
		for chunkY := 0; chunkY < rows; chunkY++ {
			for chunkX := 0; chunkX < cols; chunkX++ {
				gatherMapChunk(chunk, cells, plane, chunkX, chunkY, width, height)
				key := mapChunkKey(chunk)
				id, seen := p.ids[key]
				if !seen {
					if len(p.chunks)/mapPoolChunkCells >= mapPoolChunkLimit {
						p.rollback(mark, added)
						return nil
					}
					id = uint16(len(p.chunks) / mapPoolChunkCells)
					p.ids[key] = id
					p.chunks = append(p.chunks, chunk...)
					added = append(added, key)
				}
				index = append(index, id)
			}
		}
	}
	if len(added)*mapPoolChunkCells+len(index) >= denseCells {
		p.rollback(mark, added)
		return nil
	}
	return index
}

func (p *MapChunkPool) rollback(mark int, added []string) {
	p.chunks = p.chunks[:mark]
	for _, key := range added {
		delete(p.ids, key)
	}
}

// gatherMapChunk copies one 32x32 chunk out of the compact plane, padding the
// map's right and bottom edges with zero.
func gatherMapChunk(chunk, cells []uint16, plane, chunkX, chunkY, width, height int) {
	clear(chunk)
	base := plane*width*height + chunkY*mapPoolChunkHeight*width + chunkX*mapPoolChunkWidth
	n := min(mapPoolChunkWidth, width-chunkX*mapPoolChunkWidth)
	for localY := 0; localY < mapPoolChunkHeight; localY++ {
		if chunkY*mapPoolChunkHeight+localY >= height {
			break
		}
		start := base + localY*width
		copy(chunk[localY*mapPoolChunkWidth:localY*mapPoolChunkWidth+n], cells[start:start+n])
	}
}

// mapChunkKey is the exact little-endian byte image of a chunk. Identity is
// full-content equality, never a hash: Go map lookups compare the whole key.
func mapChunkKey(chunk []uint16) string {
	var b strings.Builder
	b.Grow(len(chunk) * 2)
	for _, cell := range chunk {
		b.WriteByte(byte(cell))
		b.WriteByte(byte(cell >> 8))
	}
	return b.String()
}

// planSharedMapChunks pools the generator's compact map when the build offers
// a shared pool and this bank is a streamed Mode 0 scene. Every other
// cartridge shape keeps its dense plane-major array unchanged.
func (g *generator) planSharedMapChunks() []uint16 {
	if g.opts.MapChunkPool == nil || !g.opts.Mode0SceneBank || !g.opts.MapStreaming ||
		g.opts.Renderer != RendererMode0 || len(g.mapCompact) == 0 {
		return nil
	}
	return g.opts.MapChunkPool.add(g.mapCompact, g.opts.MapW, g.opts.MapH, mapMaskCount(g.opts.MapPlaneMask))
}
