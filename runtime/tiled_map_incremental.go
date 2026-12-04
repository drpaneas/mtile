//go:build mtile_mode0 || mtile_tilecanvas

package runtime

import "unsafe"

// Shift a finite window through the existing 64x32 circular screen shadow.
// World cells in the overlap keep their physical entries. Outgoing strips
// become zero, maintaining the full cache's transparent finite margins, then
// incoming strips are copied. No screen/chunk buffer is added or retained.
//
//go:noinline
//go:section .iwram
func (c *Context) shiftMode0FullMap(slot, bg, cx, cy, w, h int, mask byte, dx, dy int) {
	x0, x1 := max(0, dx), min(w, w+dx)
	y0, y1 := max(0, dy), min(h, h+dy)
	c.clearMode0FullMapRect(slot, 0, 0, w, y0)
	c.clearMode0FullMapRect(slot, 0, y1, w, h)
	c.clearMode0FullMapRect(slot, 0, y0, x0, y1)
	c.clearMode0FullMapRect(slot, x1, y0, w, y1)
	c.mode0MapTileX[slot] = (c.mode0MapTileX[slot] + dx) & 63
	c.mode0MapTileY[slot] = (c.mode0MapTileY[slot] + dy) & 31
	x0, x1 = max(0, -dx), min(w, w-dx)
	y0, y1 = max(0, -dy), min(h, h-dy)
	c.copyMode0FullMapRect(slot, bg, cx, cy, mask, 0, 0, w, y0)
	c.copyMode0FullMapRect(slot, bg, cx, cy, mask, 0, y1, w, h)
	c.copyMode0FullMapRect(slot, bg, cx, cy, mask, 0, y0, x0, y1)
	c.copyMode0FullMapRect(slot, bg, cx, cy, mask, x1, y0, w, y1)
	c.mode0MapCellX[slot], c.mode0MapCellY[slot] = cx, cy
	c.mode0MapDirty[slot] = true
}

//go:noinline
//go:section .iwram
func (c *Context) clearMode0FullMapRect(slot, x0, y0, x1, y1 int) {
	if x0 >= x1 || y0 >= y1 {
		return
	}
	screen := c.mode0Screen[slot][:]
	biasX, biasY := c.mode0MapTileX[slot], c.mode0MapTileY[slot]
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; {
			n := min(x1-x, 32-((x+biasX)&31))
			entry := mode0ScreenEntry(x+biasX, y+biasY) * 2
			dst := screen[entry : entry+n*2]
			if littleEndianNumberWords && uintptr(unsafe.Pointer(&dst[0]))&1 == 0 {
				words := unsafe.Slice((*uint16)(unsafe.Pointer(&dst[0])), n)
				for i := range words {
					words[i] = 0
				}
			} else {
				for i := range dst {
					dst[i] = 0
				}
			}
			x += n
		}
	}
}

//go:noinline
//go:section .iwram
func (c *Context) copyMode0FullMapRect(slot, bg, cx, cy int, mask byte, x0, y0, x1, y1 int) {
	x0, y0 = max(x0, -cx), max(y0, -cy)
	x1, y1 = min(x1, c.cart.MapW-cx), min(y1, c.cart.MapH-cy)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	storage, present := mapPlaneSlot(c.cart.MapPlaneMask, bg, c.cart.MapLayers)
	if !present {
		return
	}
	streaming := mapStorageStreaming || !mapStorageFixed && c.cart.MapStreaming
	mapW, mapH := c.cart.MapW, c.cart.MapH
	source := c.cart.Map
	bounds := mapEditBounds{}
	pooled := false
	if streaming {
		if !c.mapStorageReadable() || len(c.cart.Map) != MapCacheCells ||
			len(c.cart.MapChunks) != MapCacheSlots || len(c.cart.MapEdits) != MapEditCapacity {
			c.mapError = MapCacheInvalid
			return
		}
		source = c.mapROM
		bounds = c.mapEditBounds[bg]
		pooled = len(c.mapChunkIndex) != 0
	}
	// Pooled scenes keep no dense array; plane still names the sparse edit
	// overlay's dense index base, which is independent of cell storage.
	plane := storage * mapW * mapH
	if plane < 0 || !pooled && plane+mapW*mapH > len(source) {
		c.mapError = MapCacheInvalid
		return
	}
	limit := min(c.cart.SpriteN, mode0TileLimit)
	linked := len(c.cart.TileLinkOf) != 0
	screen := c.mode0Screen[slot][:]
	biasX, biasY := c.mode0MapTileX[slot], c.mode0MapTileY[slot]
	for my := y0; my < y1; my++ {
		y := cy + my
		row := plane + y*mapW
		for mx := x0; mx < x1; {
			x := cx + mx
			n := min(x1-mx, 32-((mx+biasX)&31))
			var cells []uint16
			if pooled {
				// Keep each run inside one pool chunk column; the copy itself
				// is still a direct ROM row slice.
				n = min(n, MapChunkWidth-x&(MapChunkWidth-1))
				if cells = c.mapPoolRow(storage, x, y, n); cells == nil {
					c.mapError = MapCacheInvalid
					return
				}
			} else {
				cells = source[row+x : row+x+n]
			}
			entry := mode0ScreenEntry(mx+biasX, my+biasY) * 2
			dst := screen[entry : entry+n*2]
			c.mode0CopyBGSpan(dst, cells, c.cart.Flags, limit, mask)
			if linked {
				c.hideMode0LinkedSpan(dst, cells)
			}
			// Camera strips read only the spans they reveal. Avoid loading and
			// evicting a whole 32×32 collision chunk to draw a 1-cell edge.
			if streaming && y >= bounds.top && y < bounds.bottom {
				for sx := max(x, bounds.left); sx < min(x+n, bounds.right); sx++ {
					if id, ok := c.mapEditLookup(uint32(row + sx)); ok {
						at := (sx - x) * 2
						one := [1]uint16{id}
						if linked && c.tileLinkOf(id) != 0 {
							one[0] = 0
						}
						c.mode0CopyBGSpan(dst[at:at+2], one[:], c.cart.Flags, limit, mask)
					}
				}
			}
			mx += n
		}
	}
}
