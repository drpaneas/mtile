//go:build mtile_mode0 && mtile_scene_banks && mtile_mode0_obj && mtile_mode0_text

package runtime

// PrintSceneRun consumes the selected scene's resolved OBJ attribute codes.
// Bits 0..9 select an 8bpp tile pair, bit 15 selects the 8x16 shape.
// Position, camera, print cursor and priority still belong to this draw.
//
//go:inline
func (c *Context) PrintSceneRun(tiles []uint16, x, y Value, color byte) int {
	implicit := x.Kind != KindNumber || y.Kind != KindNumber
	return c.renderSceneRun(tiles, x.Num.Int(), y.Num.Int(), implicit, color)
}

// Pass just the scalar position to fast RAM. If every glyph origin is
// visible and the line fits, the hardware handles overhang at the screen edge.
// The clipped or wrapped case can stay in ROM.
//
//go:noinline
//go:section .iwram
func (c *Context) renderSceneRun(tiles []uint16, xpos, ypos int, implicit bool, color byte) int {
	c.ensureDrawState()
	if !implicit {
		c.cursor.x, c.cursor.y = xpos, ypos
	}
	c.cursor.color = color
	sx, sy := c.cursor.x-c.camX, c.cursor.y-c.camY

	advance := c.font.CharAdvance()
	priority := c.mode0ObjectPriorityBits()
	end := sx + len(tiles)*advance
	if sx >= c.clipX0 && end <= c.clipX1 && sy >= c.clipY0 && sy < c.clipY1 && c.mode0ObjectCount+len(tiles) <= mode0ObjectLimit {
		for i, code := range tiles {
			mode0PutOAMEntry(&c.mode0OAM, mode0ObjectLimit-1-c.mode0ObjectCount-i, uint16(sy)|0x2000|code&0x8000, uint16(sx), priority|code&1023)
			sx += advance
		}
		c.mode0ObjectCount += len(tiles)
		c.mode0OAMDirty = c.mode0OAMDirty || len(tiles) > 0
		if implicit {
			c.cursor.y += glyphH
		}
		return end + c.camX
	}
	return c.printSceneRunClipped(tiles, sx, sy, implicit, advance, priority)
}

//go:noinline
func (c *Context) printSceneRunClipped(tiles []uint16, sx, sy int, implicit bool, advance int, priority uint16) int {
	left := max(sx, c.clipX0)
	right := sx
	for _, code := range tiles {
		if sx+advance > c.clipX1 && sx > left {
			sx = left
			sy += glyphH
		}
		height := 8 + int(code>>15)*8
		if c.mode0ObjectIntersectsClip(sx, sy, 8, height) {
			if c.mode0ObjectCount >= mode0ObjectLimit {
				break
			}
			attr0 := uint16(sy&255) | 0x2000 | code&0x8000
			mode0PutOAMEntry(&c.mode0OAM, mode0ObjectLimit-1-c.mode0ObjectCount, attr0, uint16(sx&511), priority|code&1023)
			c.mode0ObjectCount++
			c.mode0OAMDirty = true
		}
		sx += advance
		right = max(right, sx)
	}
	if implicit {
		c.cursor.y = sy + c.camY + glyphH
	}
	return right + c.camX
}
