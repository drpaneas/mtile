//go:build mtile_mode0 || mtile_tilecanvas

package runtime

import "unsafe"

func (c *Context) mode0BGTileEntry(id uint16) uint16 {
	if entries := c.cart.Mode0BGTileEntries; len(entries) != 0 {
		if int(id) < len(entries) {
			return entries[id]
		}
		return 0
	}
	if int(id) >= c.cart.SpriteN || id >= mode0TileLimit {
		return 0
	}
	return id
}

func (c *Context) mode0CopyBGSpan(dst []byte, src []uint16, flags []byte, limit int, mask byte) {
	if entries := c.cart.Mode0BGTileEntries; len(entries) != 0 {
		mode0CopyPackedBGSpan(dst, src, flags, entries, mask)
		return
	}
	mode0CopyMapSpan(dst, src, flags, limit, mask)
}

//go:noinline
//go:section .iwram
func mode0CopyPackedBGSpan(dst []byte, src []uint16, flags []byte, entries []uint16, mask byte) {
	if len(src) == 0 || len(src) > len(dst)/2 {
		return
	}
	if littleEndianNumberWords && uintptr(unsafe.Pointer(&dst[0]))&1 == 0 {
		out := unsafe.Slice((*uint16)(unsafe.Pointer(&dst[0])), len(src))
		if mask == 0 {
			// Scene validation pins entry zero to blank. Sparse layers
			// need no second ROM read for those cells.
			for i, id := range src {
				word := uint16(0)
				if (!mode0SceneBanks || id != 0) && int(id) < len(entries) {
					word = entries[id]
				}
				out[i] = word
			}
			return
		}
		limit := min(len(entries), len(flags))
		for i, id := range src {
			word := uint16(0)
			if int(id) < limit && flags[id]&mask == mask {
				word = entries[id]
			}
			out[i] = word
		}
		return
	}
	mode0CopyPackedBGBytes(dst, src, flags, entries, mask)
}

// The GBA screen shadows are aligned. Keep the portable fallback out of IWRAM.
//
//go:noinline
func mode0CopyPackedBGBytes(dst []byte, src []uint16, flags []byte, entries []uint16, mask byte) {
	limit := len(entries)
	if mask != 0 {
		limit = min(limit, len(flags))
	}
	for i, id := range src {
		word := uint16(0)
		if int(id) < limit && (mask == 0 || flags[id]&mask == mask) {
			word = entries[id]
		}
		dst[i*2], dst[i*2+1] = byte(word), byte(word>>8)
	}
}
