//go:build mtile_mode0 && mtile_mode0_text && mtile_mode0_obj

package runtime

import "github.com/drpaneas/mtile/runtime/hw"

// ConfigureMode0PackedText borrows the compiler-sized staging surface. Each
// print owns transparent hardware rectangles, preserving painter order with
// other sprites while sharing the resident poses' physical palette mapping.
func (c *Context) ConfigureMode0PackedText(buffer []uint32, canvas []uint32, colors []uint8, keys []uint32, rows []uint32) bool {
	if c == nil || len(buffer) == 0 || len(buffer)%16 != 0 || len(buffer) > Mode0ObjectTileLimit*8 || len(colors) != 256 || len(canvas) != ScreenWidth*ScreenHeight/8 || len(rows) != len(keys)*20 {
		return false
	}
	c.mode0TextBuffer, c.mode0TextColorSlots, c.mode0TextCanvas = buffer, colors, canvas
	c.mode0TextBase = Mode0TextBase(2 * (len(buffer) / 16))
	c.mode0TextUsed = 0
	c.mode0TextKeys, c.mode0TextRows = keys, rows
	return true
}

func (c *Context) hardwarePrintPackedBytes(bytes []byte, x, y, color Value) int {
	c.mode0TextPrepared = false
	c.ensureDrawState()
	worldX, worldY := x.Int(), y.Int()
	implicit := x.Kind != KindNumber || y.Kind != KindNumber
	if implicit {
		worldX, worldY = c.cursor.x, c.cursor.y
	}
	index := color.Int()
	if index < 1 || index > 255 {
		return worldX
	}
	c.cursor.color = byte(index)
	sx, sy := worldX-c.camX, worldY-c.camY
	left := max(sx, c.clipX0)
	x0, y0, x1, y1 := c.clipX1, c.clipY1, c.clipX0, c.clipY0
	advance := c.font.CharAdvance()
	rightMost := sx
	for at := 0; at < len(bytes); {
		_, size := printSeqRune("", bytes, at)
		at += size
		if sx+advance > c.clipX1 && sx > left {
			sx, sy = left, sy+glyphH
		}
		if sx < c.clipX1 && sx+glyphBitmapW > c.clipX0 && sy < c.clipY1 && sy+glyphBitmapH > c.clipY0 {
			x0, y0 = min(x0, max(sx, c.clipX0)), min(y0, max(sy, c.clipY0))
			x1, y1 = max(x1, min(sx+glyphBitmapW, c.clipX1)), max(y1, min(sy+glyphBitmapH, c.clipY1))
		}
		sx += advance
		rightMost = max(rightMost, sx)
	}
	if implicit {
		c.cursor.x, c.cursor.y = worldX, sy+c.camY+glyphH
	} else {
		c.cursor.x, c.cursor.y = worldX, worldY
	}
	if x1 <= x0 || y1 <= y0 {
		return rightMost + c.camX
	}

	merging := c.mode0TextGroup != 0 && c.mode0TextGroup == c.mode0TextLastGroup && c.mode0ObjectCount == c.mode0TextBatchEndObject && c.camX == c.mode0TextBatchCameraX && c.camY == c.mode0TextBatchCameraY
	if merging {
		old := c.mode0TextBatchRect
		x0, y0, x1, y1 = min(x0, old[0]), min(y0, old[1]), max(x1, old[2]), max(y1, old[3])
		c.mode0TextUsed, c.mode0ObjectCount = c.mode0TextBatchStart, c.mode0TextBatchFirstObject
	} else {
		c.flushMode0Text()
		old := c.mode0TextBatchRect
		for row := old[1]; row < old[3]; row++ {
			start := row*(ScreenWidth/8) + old[0]/8
			end := row*(ScreenWidth/8) + (old[2]+7)/8
			clear(c.mode0TextCanvas[start:end])
		}
		c.mode0TextBatchStart, c.mode0TextBatchFirstObject = c.mode0TextUsed, c.mode0ObjectCount
	}
	slot := c.mode0TextColorSlots[index]
	if slot&15 == 0 {
		panic("Mode 0 text color missing from the proven palette")
	}
	sx, sy = worldX-c.camX, worldY-c.camY
	for at := 0; at < len(bytes); {
		ch, size := printSeqRune("", bytes, at)
		at += size
		if sx+advance > c.clipX1 && sx > left {
			sx, sy = left, sy+glyphH
		}
		c.drawMode0TextGlyph(ch, byte(index), sx, sy)

		sx += advance
	}
	w, h, objects, _ := Mode0TextSurfacePlan(x1-x0, y1-y0)
	wordsPerObject := w * h / 8
	end := c.mode0TextUsed + objects*wordsPerObject
	if end > len(c.mode0TextBuffer) || c.mode0ObjectCount+objects > mode0ObjectLimit {
		panic("Mode 0 text exceeded its proven resource budget")
	}
	c.mode0ObjectCount = c.mode0TextBatchFirstObject + objects
	c.mode0TextBatchPalette = slot >> 4
	c.mode0TextPending = true
	c.mode0OAMDirty = true
	c.mode0TextUsed = end
	c.mode0TextLastGroup = c.mode0TextGroup
	c.mode0TextBatchEndObject = c.mode0ObjectCount
	c.mode0TextBatchRect = [4]int{x0, y0, x1, y1}
	c.mode0TextBatchCameraX, c.mode0TextBatchCameraY = c.camX, c.camY
	return rightMost + c.camX
}

//go:noinline
//go:section .iwram
func (c *Context) drawMode0TextGlyph(ch rune, color byte, sx, sy int) {
	if sx+6 <= 0 || sx >= 240 || sy+10 <= 0 || sy >= 160 {
		return
	}

	key := Mode0TextGlyphKey(ch, color)
	lo, hi := 0, len(c.mode0TextKeys)
	for lo < hi {
		mid := (lo + hi) / 2
		if c.mode0TextKeys[mid] < key {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo >= len(c.mode0TextKeys) || c.mode0TextKeys[lo] != key {
		panic("Mode 0 text glyph missing from the proven font")
	}
	for row := max(0, -sy); row < min(10, 160-sy); row++ {
		mask, pixel := c.mode0TextRows[lo*20+row*2], c.mode0TextRows[lo*20+row*2+1]
		if mask == 0 {
			continue
		}
		px := sx
		if px < 0 {
			shift := uint(-px * 4)
			mask >>= shift
			pixel >>= shift
			px = 0
		}
		if px+6 > 240 {
			keep := (uint32(1) << uint((240-px)*4)) - 1
			mask &= keep
			pixel &= keep
		}
		destination := (sy+row)*240 + px
		at, shift := destination/8, uint(destination&7)*4
		c.mode0TextCanvas[at] = c.mode0TextCanvas[at]&^(mask<<shift) | pixel<<shift
		if shift != 0 && mask>>(32-shift) != 0 {
			c.mode0TextCanvas[at+1] = c.mode0TextCanvas[at+1]&^(mask>>(32-shift)) | pixel>>(32-shift)
		}
	}

}

func (c *Context) flushMode0Text() {
	if !c.mode0TextPending {
		return
	}
	r := c.mode0TextBatchRect
	x0, y0, x1, y1 := r[0], r[1], r[2], r[3]
	w, h, objects, _ := Mode0TextSurfacePlan(x1-x0, y1-y0)
	wordsPerObject := w * h / 8
	start, end := c.mode0TextBatchStart, c.mode0TextUsed
	pixels := c.mode0TextBuffer[start:end]
	packMode0TextSurface(pixels, c.mode0TextCanvas, x0, y0, x1, y1, w, h)
	columns := (x1 - x0 + w - 1) / w
	shape, size, _ := mode0PoseShape(w, h)
	for object := 0; object < objects; object++ {
		ox, oy := x0+(object%columns)*w, y0+(object/columns)*h
		tile := c.mode0TextRenderBase()*2 + (start+object*wordsPerObject)/8
		attr2 := uint16(tile) | uint16(c.mode0TextBatchPalette)<<12
		mode0PutOAMEntry(&c.mode0OAM, mode0ObjectLimit-1-c.mode0TextBatchFirstObject-object, uint16(oy&255)|shape<<14, uint16(ox&511)|size<<14, attr2)
	}

	c.mode0TextPending = false
	c.mode0OAMDirty = true
}

//go:noinline
//go:section .iwram
func packMode0TextSurface(pixels, canvas []uint32, x0, y0, x1, y1, w, h int) {
	wordsPerObject := w * h / 8
	objects := len(pixels) / wordsPerObject
	columns := (x1 - x0 + w - 1) / w
	// Pack a complete eight-pixel row at once. Per-pixel division by the
	// runtime rectangle dimensions is prohibitively expensive on ARM7TDMI.
	for object := 0; object < objects; object++ {
		ox, oy := x0+(object%columns)*w, y0+(object/columns)*h
		destination := object * wordsPerObject
		for ty := 0; ty < h; ty += 8 {
			for tx := 0; tx < w; tx += 8 {
				for row := 0; row < 8; row++ {
					px, py := ox+tx, oy+ty+row
					var word uint32
					if px < x1 && py < y1 {
						source := py*ScreenWidth + px
						shift := uint(source&7) * 4
						word = canvas[source/8] >> shift
						if shift != 0 && source/8+1 < len(canvas) {
							word |= canvas[source/8+1] << (32 - shift)
						}
						if remaining := x1 - px; remaining < 8 {
							word &= (uint32(1) << uint(remaining*4)) - 1
						}
					}
					pixels[destination] = word
					destination++
				}
			}
		}
	}

}

func (c *Context) BeginMode0TextGroup(group int) int {
	old := c.mode0TextGroup
	c.mode0TextGroup = group
	return old
}
func (c *Context) EndMode0TextGroup(old int) { c.mode0TextGroup = old }

func (c *Context) mode0TextRenderBase() int {
	return c.mode0TextBase + c.mode0TextDrawingBank*(len(c.mode0TextBuffer)/16)
}
func (c *Context) prepareMode0Text() {
	if c.mode0TextUsed == 0 || c.mode0TextPrepared {
		return
	}
	c.flushMode0Text()
	hw.CopyWordsToVRAM32DMA(c.mode0TextBuffer[:c.mode0TextUsed], hw.OBJVRAM+uintptr(c.mode0TextRenderBase()*64), c.mode0TextUsed)
	c.mode0TextPrepared = true
}
