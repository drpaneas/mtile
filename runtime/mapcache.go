package runtime

import "math/bits"

// Large maps remain in cartridge ROM and are read through a small, fixed
// working set. Four 32x32 chunks cover a 64x64-tile neighborhood, which is
// larger than the native 30x20 screen and leaves room for camera movement.
const (
	MapChunkWidth  = 32
	MapChunkHeight = 32
	MapChunkCells  = MapChunkWidth * MapChunkHeight
	MapCacheSlots  = 4
	MapCacheCells  = MapChunkCells * MapCacheSlots
	// Maps at or below this size remain a complete mutable EWRAM map. This
	// deliberately covers the original Mtile 128x64 map (8192 cells), so
	// its mset() behavior is not reduced by the sparse streaming edit budget.
	MapStreamingThresholdCells = 16384
	MapEditCapacity            = 1 << mapEditBits
	// MapEditProbeLimit bounds the number of slots a lookup or insertion
	// may inspect. A new edit that cannot be found or placed within this
	// budget fails closed as MapEditFull; existing edits are always stored
	// within the same budget and remain updatable.
	MapEditProbeLimit = 100
	// MapEditFillLimit caps how many distinct cells the sparse overlay may
	// hold, well below the physical MapEditCapacity slot count. The overlay
	// is open-addressed with linear probing, and every Mget/Mset - plus every
	// visible cell during map() - pays for one probe sequence. Measured
	// against sequential, common-map-width strides, and random insertion
	// order, capping the *count* of live entries at 75% of MapEditCapacity
	// keeps the observed worst probe length below MapEditProbeLimit. At the
	// natural load, sequential/strided access measured single digits and
	// uniform-random access measured below 100. The probe budget makes that
	// performance property hard: a collision pattern cannot create a longer
	// chain, but it may reduce the usable edit count below MapEditFillLimit
	// because the insertion fails closed. See the probe budget tests in
	// mapcache_test.go.
	MapEditFillLimit = MapEditCapacity * 3 / 4
)

// MapChunk identifies one cache slot. X and Y are chunk coordinates, not
// pixel or tile coordinates. Valid is separate from the coordinates so chunk
// (0,0) is represented without a sentinel value.
type MapChunk struct {
	X     uint32
	Y     uint32
	Stamp uint32
	Valid uint16
	Layer uint16
}

// MapEdit is one sparse write overlay entry. Index is the row-major map cell
// index, allowing the entry to stay eight bytes while supporting maps whose
// dimensions are independently large. Used distinguishes an edit to sprite
// ID 0 from an unused slot.
type MapEdit struct {
	Index uint32
	Value uint16
	Used  uint16
}

// Bounds are conservative for each logical plane until Init clears the edits.
// A zero right edge means no successful edit on that plane. They avoid sparse
// hash probes for chunks/rows that cannot contain any overridden cell.
type mapEditBounds struct {
	left, top, right, bottom int
}

func (c *Context) noteMapEdit(layer, x, y int) {
	b := &c.mapEditBounds[layer]
	if b.right == 0 {
		*b = mapEditBounds{x, y, x + 1, y + 1}
		return
	}
	b.left, b.top = min(b.left, x), min(b.top, y)
	b.right, b.bottom = max(b.right, x+1), max(b.bottom, y+1)
}

type MapError uint8

const (
	MapOK MapError = iota
	MapEditFull
	MapCacheInvalid
)

func (c *Context) LastMapError() MapError {
	if c == nil {
		return MapOK
	}
	return c.mapError
}

func (c *Context) ClearMapError() {
	if c != nil {
		c.mapError = MapOK
	}
}

func (c *Context) mapStreamingGetLayer(layer, x, y int) uint16 {
	if c == nil || c.cart == nil || !c.cart.MapStreaming || layer < 0 || layer >= c.cart.MapLayers || x < 0 || y < 0 || x >= c.cart.MapW || y >= c.cart.MapH {
		return 0
	}
	storageLayer, present := mapPlaneSlot(c.cart.MapPlaneMask, layer, c.cart.MapLayers)
	if !present {
		return 0
	}
	index, ok := mapLayerCellIndex(storageLayer, x, y, c.cart.MapW, c.cart.MapH, mapMaskPopulation(c.cart.MapPlaneMask))
	if !ok {
		return 0
	}
	if value, found := c.mapEditLookup(index); found {
		if slot := c.mapLayerChunkSlot(layer, x/MapChunkWidth, y/MapChunkHeight); slot >= 0 {
			c.touchMapChunk(slot)
		}
		return value
	}
	slot := c.mapLayerChunkSlot(layer, x/MapChunkWidth, y/MapChunkHeight)
	if slot < 0 {
		slot = c.loadMapLayerChunk(layer, x/MapChunkWidth, y/MapChunkHeight)
		if slot < 0 {
			return 0
		}
	} else {
		c.touchMapChunk(slot)
	}
	localX := x % MapChunkWidth
	localY := y % MapChunkHeight
	return c.cart.Map[slot*MapChunkCells+localY*MapChunkWidth+localX]
}

// mapStreamingSet reports whether the authoritative map value changed. The
// renderer uses that signal to invalidate a materialized hardware tilemap
// without treating idempotent mset() calls as per-frame upload work.
func (c *Context) mapStreamingSet(x, y int, value uint16) bool {
	if c == nil || c.cart == nil || !c.cart.MapStreaming || x < 0 || y < 0 || x >= c.cart.MapW || y >= c.cart.MapH {
		return false
	}
	storageLayer, present := mapPlaneSlot(c.cart.MapPlaneMask, 0, c.cart.MapLayers)
	if !present {
		c.mapError = MapCacheInvalid
		return false
	}
	index, ok := mapLayerCellIndex(storageLayer, x, y, c.cart.MapW, c.cart.MapH, mapMaskPopulation(c.cart.MapPlaneMask))
	if !ok {
		c.mapError = MapCacheInvalid
		return false
	}
	slot, editSlot := c.mapEditLookupSlot(index)
	if editSlot < 0 {
		if c.mapEditCount >= MapEditFillLimit {
			// No new edit can be admitted. Avoid loading an uncached chunk just
			// to discover that the write must fail; a missing overlay entry
			// means the ROM value is authoritative.
			base, readable := c.mapBaseCell(storageLayer, x, y, index)
			if !readable {
				c.mapError = MapCacheInvalid
				return false
			}
			if base != value {
				c.mapError = MapEditFull
			}
			return false
		}
		if slot < 0 {
			slot = c.loadMapLayerChunk(0, x/MapChunkWidth, y/MapChunkHeight)
			if slot < 0 {
				return false
			}
		}
		localX := x % MapChunkWidth
		localY := y % MapChunkHeight
		cacheIndex := slot*MapChunkCells + localY*MapChunkWidth + localX
		if c.cart.Map[cacheIndex] == value {
			// A write that already matches ROM (or the current cached value)
			// needs no overlay entry and cannot consume the edit budget.
			return false
		}
		editSlot = c.mapEditInsert(index, value)
		if editSlot < 0 {
			c.mapError = MapEditFull
			return false
		}
		c.noteMapEdit(0, x, y)
	} else {
		if c.cart.MapEdits[editSlot].Value == value {
			return false
		}
		c.cart.MapEdits[editSlot].Value = value
	}
	if slot >= 0 {
		c.touchMapChunk(slot)
		localX := x % MapChunkWidth
		localY := y % MapChunkHeight
		c.cart.Map[slot*MapChunkCells+localY*MapChunkWidth+localX] = value
	}
	return true
}

// mapStreamingSetLayer is the layered counterpart of the deliberately
// BG0-specialized compatibility path above. Sparse edit indices use compact
// storage-plane order, while cache keys retain the logical background ID.
func (c *Context) mapStreamingSetLayer(layer, x, y int, value uint16) bool {
	if c == nil || c.cart == nil || !c.cart.MapStreaming || layer < 0 || layer >= c.cart.MapLayers ||
		x < 0 || y < 0 || x >= c.cart.MapW || y >= c.cart.MapH {
		return false
	}
	storageLayer, present := mapPlaneSlot(c.cart.MapPlaneMask, layer, c.cart.MapLayers)
	if !present {
		c.mapError = MapCacheInvalid
		return false
	}
	index, ok := mapLayerCellIndex(storageLayer, x, y, c.cart.MapW, c.cart.MapH, mapMaskPopulation(c.cart.MapPlaneMask))
	base, readable := c.mapBaseCell(storageLayer, x, y, index)
	if !ok || !readable ||
		len(c.cart.Map) != MapCacheCells || len(c.cart.MapChunks) != MapCacheSlots ||
		len(c.cart.MapEdits) != MapEditCapacity {
		c.mapError = MapCacheInvalid
		return false
	}
	slot, editSlot := c.mapEditLookupSlot(index)
	if editSlot < 0 {
		// Without an existing edit, the ROM cell is authoritative. A
		// write can enter the sparse overlay without displacing a hot
		// collision chunk. A later load applies the overlay as usual.
		if base == value {
			return false
		}
		editSlot = c.mapEditInsert(index, value)
		if editSlot < 0 {
			c.mapError = MapEditFull
			return false
		}
		c.noteMapEdit(layer, x, y)
	} else {
		if c.cart.MapEdits[editSlot].Value == value {
			return false
		}
		c.cart.MapEdits[editSlot].Value = value
	}
	if slot >= 0 {
		c.touchMapChunk(slot)
		localX := x % MapChunkWidth
		localY := y % MapChunkHeight
		c.cart.Map[slot*MapChunkCells+localY*MapChunkWidth+localX] = value
	}
	return true
}

func mapCellIndex(x, y, width int) (uint32, bool) {
	if x < 0 || y < 0 || width <= 0 || x >= width {
		return 0, false
	}
	index := uint64(y)*uint64(width) + uint64(x)
	if index > uint64(^uint32(0)) {
		return 0, false
	}
	return uint32(index), true
}

func mapLayerCellIndex(layer, x, y, width, height, layers int) (uint32, bool) {
	if layer < 0 || layer >= layers || height < 0 || y >= height {
		return 0, false
	}
	plane, ok := mapCellIndex(x, y, width)
	if !ok {
		return 0, false
	}
	planeCells := uint64(width) * uint64(height)
	index := uint64(layer)*planeCells + uint64(plane)
	if index > uint64(^uint32(0)) {
		return 0, false
	}
	return uint32(index), true
}

// mapEditLookup reads only the sparse overlay. It deliberately does not also
// resolve the map chunk containing index: chunk loading can call this up to
// 1,024 times, and coupling an edit probe to a four-slot cache scan made a
// cold streamed-map load needlessly expensive. Callers that need both use
// mapEditLookupSlot instead.
func (c *Context) mapEditLookup(index uint32) (uint16, bool) {
	if len(c.cart.MapEdits) != MapEditCapacity {
		c.mapError = MapCacheInvalid
		return 0, false
	}
	// Until the first Mset creates an overlay entry, ROM is authoritative.
	// This also keeps a scrolling game from doing 1,024 empty hash probes
	// whenever it crosses a 32x32 chunk boundary.
	if c.mapEditCount == 0 {
		return 0, false
	}
	start := mapEditHash(index)
	for probe := 0; probe < MapEditProbeLimit; probe++ {
		slot := (start + probe) & (MapEditCapacity - 1)
		edit := c.cart.MapEdits[slot]
		if edit.Used == 0 {
			return 0, false
		}
		if edit.Index == index {
			return edit.Value, true
		}
	}
	return 0, false
}

// mapEditLookupSlot returns both the cache slot containing the coordinate and
// the sparse-edit slot. The first result lets Mset update an already loaded
// chunk without loading a new one; the second is -1 when no edit exists.
func (c *Context) mapEditLookupSlot(index uint32) (int, int) {
	if len(c.cart.MapEdits) != MapEditCapacity {
		c.mapError = MapCacheInvalid
		return -1, -1
	}
	start := mapEditHash(index)
	for probe := 0; probe < MapEditProbeLimit; probe++ {
		slot := (start + probe) & (MapEditCapacity - 1)
		edit := c.cart.MapEdits[slot]
		if edit.Used == 0 {
			return c.mapChunkSlotByIndex(index), -1
		}
		if edit.Index == index {
			return c.mapChunkSlotByIndex(index), slot
		}
	}
	return c.mapChunkSlotByIndex(index), -1
}

// mapEditInsert adds a new overlay entry for an index that mapEditLookupSlot
// has already confirmed is not present. It fails closed at MapEditFillLimit
// distinct entries - leaving MapEditCapacity-MapEditFillLimit slots always
// empty - rather than at the physical MapEditCapacity. It also refuses a
// placement whose probe sequence exceeds MapEditProbeLimit, so no successful
// edit can make a later lookup exceed that budget. Updating an existing
// entry's value never goes through this path (mapStreamingSet writes
// c.cart.MapEdits[editSlot].Value directly), so it is never subject to either
// admission limit.
func (c *Context) mapEditInsert(index uint32, value uint16) int {
	if c.mapEditCount >= MapEditFillLimit {
		return -1
	}
	start := mapEditHash(index)
	for probe := 0; probe < MapEditProbeLimit; probe++ {
		slot := (start + probe) & (MapEditCapacity - 1)
		edit := &c.cart.MapEdits[slot]
		if edit.Used == 0 {
			edit.Index = index
			edit.Value = value
			edit.Used = 1
			c.mapEditCount++
			return slot
		}
	}
	return -1
}

func mapEditHash(index uint32) int {
	return int((index * 2654435761) >> (32 - mapEditBits))
}

func (c *Context) mapChunkSlotByIndex(index uint32) int {
	if c.cart.MapW <= 0 || c.cart.MapH <= 0 {
		return -1
	}
	planeCells := uint32(c.cart.MapW * c.cart.MapH)
	if planeCells == 0 {
		return -1
	}
	storageLayer, local := u32DivMod(index, planeCells)
	layer, ok := mapLogicalPlane(c.cart.MapPlaneMask, int(storageLayer), c.cart.MapLayers)
	if !ok {
		return -1
	}
	y, x := u32DivMod(local, uint32(c.cart.MapW))
	return c.mapLayerChunkSlot(layer, int(x)/MapChunkWidth, int(y)/MapChunkHeight)
}

// u32DivMod is unsigned 32-bit quot/rem. Power-of-two widths (including 128-wide
// maps, 32-wide chunks) become a shift and a mask; ARM7TDMI has no hardware
// divide, so the generic path is the IWRAM restoring loop.
func u32DivMod(n, d uint32) (q, r uint32) {
	if d&(d-1) == 0 {
		shift := bits.TrailingZeros32(d)
		return n >> shift, n & (d - 1)
	}
	return n / d, n % d
}

func (c *Context) mapChunkSlot(chunkX, chunkY int) int {
	return c.mapLayerChunkSlot(0, chunkX, chunkY)
}

func (c *Context) mapLayerChunkSlot(layer, chunkX, chunkY int) int {
	if layer < 0 || c.cart == nil || layer >= c.cart.MapLayers || chunkX < 0 || chunkY < 0 || len(c.cart.MapChunks) != MapCacheSlots {
		return -1
	}
	for slot, chunk := range c.cart.MapChunks {
		if chunk.Valid != 0 && chunk.Layer == uint16(layer) && chunk.X == uint32(chunkX) && chunk.Y == uint32(chunkY) {
			return slot
		}
	}
	return -1
}

func (c *Context) touchMapChunk(slot int) {
	if slot < 0 || slot >= len(c.cart.MapChunks) {
		return
	}
	c.cart.MapChunks[slot].Stamp = c.nextMapStamp()
}

func (c *Context) loadMapLayerChunk(layer, chunkX, chunkY int) int {
	if !c.mapStorageReadable() || len(c.cart.Map) != MapCacheCells ||
		len(c.cart.MapChunks) != MapCacheSlots || len(c.cart.MapEdits) != MapEditCapacity ||
		layer < 0 || layer >= c.cart.MapLayers {
		c.mapError = MapCacheInvalid
		return -1
	}
	storageLayer, present := mapPlaneSlot(c.cart.MapPlaneMask, layer, c.cart.MapLayers)
	if !present {
		return -1
	}
	slot := -1
	for i, chunk := range c.cart.MapChunks {
		if chunk.Valid == 0 {
			slot = i
			break
		}
	}
	if slot < 0 {
		slot = 0
		for i := 1; i < MapCacheSlots; i++ {
			if c.cart.MapChunks[i].Stamp < c.cart.MapChunks[slot].Stamp {
				slot = i
			}
		}
	}
	stamp := c.nextMapStamp()
	meta := &c.cart.MapChunks[slot]
	meta.X, meta.Y, meta.Stamp, meta.Valid, meta.Layer = uint32(chunkX), uint32(chunkY), stamp, 1, uint16(layer)
	// A scrolling game loads a chunk whenever it crosses a 32-cell boundary,
	// so this runs inside an ordinary frame. Each in-map chunk row is one
	// contiguous ROM run: copy it whole, then apply sparse edits, instead of
	// recomputing the cell index for each of the 1,024 cells.
	mapW, mapH := c.cart.MapW, c.cart.MapH
	layers := mapMaskPopulation(c.cart.MapPlaneMask)
	// A pooled scene stores exactly this geometry, so each in-map row is one
	// contiguous run of a single pool chunk and stays a direct row copy.
	pooled := len(c.mapChunkIndex) != 0
	x0 := chunkX * MapChunkWidth
	width := min(MapChunkWidth, mapW-x0)
	bounds := c.mapEditBounds[layer]
	editLeft, editRight := max(0, bounds.left-x0), min(width, bounds.right-x0)
	chunk := c.cart.Map[slot*MapChunkCells : (slot+1)*MapChunkCells]
	// A complete, unedited scene chunk already has the cache's row stride.
	// Resolve it once, including on the first collision read after a switch.
	if mode0SceneBanks && pooled && bounds.right == 0 &&
		width == MapChunkWidth && chunkY < mapH/MapChunkHeight {
		if base, ok := c.mapPoolChunkBase(storageLayer, x0, chunkY*MapChunkHeight); ok {
			copy(chunk, c.mapPool[base:base+MapChunkCells])
			return slot
		}
	}
	for localY := 0; localY < MapChunkHeight; localY++ {
		row := chunk[localY*MapChunkWidth : (localY+1)*MapChunkWidth]
		mapY := chunkY*MapChunkHeight + localY
		first, firstOK := mapLayerCellIndex(storageLayer, x0, mapY, mapW, mapH, layers)
		_, lastOK := mapLayerCellIndex(storageLayer, x0+width-1, mapY, mapW, mapH, layers)
		filled := 0
		switch {
		case mapY >= mapH || width <= 0:
		case firstOK && lastOK:
			if pooled {
				// A nil pool row means the pool metadata disagrees with the
				// geometry; copying it would silently publish zero cells.
				poolRow := c.mapPoolRow(storageLayer, x0, mapY, width)
				if poolRow == nil {
					c.mapError = MapCacheInvalid
					meta.Valid = 0
					return -1
				}
				filled = copy(row[:width], poolRow)
			} else {
				filled = copy(row[:width], c.mapROM[first:int(first)+width])
			}
			if mapY >= bounds.top && mapY < bounds.bottom {
				for localX := editLeft; localX < editRight; localX++ {
					if edited, found := c.mapEditLookup(first + uint32(localX)); found {
						row[localX] = edited
					}
				}
			}
		default:
			// Out-of-range coordinates keep the exact per-cell rules.
			filled = MapChunkWidth
			for localX := range MapChunkWidth {
				mapX := x0 + localX
				value := uint16(0)
				if mapX >= 0 && mapY >= 0 && mapX < mapW && mapY < mapH {
					index, _ := mapLayerCellIndex(storageLayer, mapX, mapY, mapW, mapH, layers)
					value, _ = c.mapBaseCell(storageLayer, mapX, mapY, index)
					if localX >= editLeft && localX < editRight && mapY >= bounds.top && mapY < bounds.bottom {
						if edited, found := c.mapEditLookup(index); found {
							value = edited
						}
					}
				}
				row[localX] = value
			}
		}
		clear(row[filled:])
	}
	return slot
}

func (c *Context) nextMapStamp() uint32 {
	c.mapStamp++
	if c.mapStamp == 0 {
		// Avoid an LRU inversion after 2^32 chunk loads. Keep the cache
		// contents, but rebase all stamps before handing out stamp 1.
		for i := range c.cart.MapChunks {
			c.cart.MapChunks[i].Stamp = 0
		}
		c.mapStamp = 1
	}
	return c.mapStamp
}
