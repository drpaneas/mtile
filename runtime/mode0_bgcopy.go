//go:build mtile_mode0 && mtile_mode0_bgcopy

package runtime

import "github.com/drpaneas/mtile/runtime/hw"

const mode0BGCopyLimit = 16

type mode0BGCopySlot struct {
	dst, wanted, shown uint16
}

type mode0BGCopyState struct {
	mode0BGCopies [mode0BGCopyLimit]mode0BGCopySlot
	mode0BGCopyN  int
}

// BGCopy stages a copy from the immutable authored tile. It does not touch
// the source sheet, tile attributes, logical map, or object tile memory.
func (c *Context) BGCopy(dst, src int) {
	if c == nil || c.cart == nil || !c.mode0DrawActive ||
		dst <= 0 || dst >= c.cart.SpriteN || c.mode0BGTileEntry(uint16(dst)) == 0 ||
		src < 0 || src >= c.cart.SpriteN {
		return
	}
	for i := 0; i < c.mode0BGCopyN; i++ {
		slot := &c.mode0BGCopies[i]
		if int(slot.dst) == dst {
			slot.wanted = uint16(src)
			return
		}
	}
	if c.mode0BGCopyN == len(c.mode0BGCopies) {
		return // the source proof keeps generated programs below this limit
	}
	c.mode0BGCopies[c.mode0BGCopyN] = mode0BGCopySlot{uint16(dst), uint16(src), uint16(dst)}
	c.mode0BGCopyN++
}

func (c *Context) mode0BGCopyCycles() uint32 {
	var dirty uint32
	for i := 0; i < c.mode0BGCopyN; i++ {
		slot := &c.mode0BGCopies[i]
		if slot.wanted != slot.shown {
			dirty++
		}
	}
	if dirty == 0 {
		return 0
	}
	return 1000 + 320*dirty
}

func (c *Context) presentMode0BGCopies() uint32 {
	var uploaded uint32
	for i := 0; i < c.mode0BGCopyN; i++ {
		slot := &c.mode0BGCopies[i]
		if slot.wanted == slot.shown {
			continue
		}
		if slot.wanted == 0 || !c.stageMode0Tile(int(slot.wanted)) {
			clear(c.mode0TileStage[:])
		}
		hw.CopyToVRAM32DMA(c.mode0TileStage[:], hw.VRAM+uintptr(c.mode0BGTileEntry(slot.dst)&1023)*64, 16)
		slot.shown = slot.wanted
		uploaded += 64
	}
	return uploaded
}
