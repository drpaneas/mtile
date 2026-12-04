//go:build mtile_mode0 && mtile_mode0_text && mtile_mode0_obj

package runtime

import "github.com/drpaneas/mtile/runtime/hw"

const (
	mode0TextTileBase = Mode0TextTileBase
	mode0TextLimit    = Mode0TextGlyphLimit
)

type mode0TextState struct {
	mode0TextRows                                                           []uint32
	mode0TextPending                                                        bool
	mode0TextBatchPalette                                                   uint8
	mode0TextBuffer                                                         []uint32
	mode0TextCanvas                                                         []uint32
	mode0TextGroup, mode0TextLastGroup                                      int
	mode0TextBatchStart, mode0TextBatchFirstObject, mode0TextBatchEndObject int
	mode0TextBatchRect                                                      [4]int
	mode0TextBatchCameraX, mode0TextBatchCameraY                            int
	mode0TextColorSlots                                                     []uint8
	mode0TextUsed                                                           int
	mode0TextDrawingBank, mode0TextDisplayBank                              int
	mode0TextPrepared                                                       bool
	mode0TextKeys                                                           []uint32
	mode0TextLayout                                                         [mode0TextLayoutCapacity]uint16
	mode0TextTileCount                                                      int
	mode0TextBase                                                           int
}

func (c *Context) textTileBase() int {
	if len(c.mode0TextBuffer) > 0 {
		return c.mode0TextBase
	}
	if c.mode0TextTileCount == 0 && c.mode0TextBase == 0 {
		return Mode0TextTileBase
	}
	return c.mode0TextBase
}
func (c *Context) mode0TextObjectTileReserved(id int) bool {
	return id >= c.textTileBase() && id < Mode0ObjectTileLimit
}
func (c *Context) mode0TextObjectWindowReserved(base, count int) bool {
	return count > 0 && base < Mode0ObjectTileLimit && base+count > c.textTileBase()
}
func (c *Context) beginMode0Text() {
	c.mode0TextUsed = 0
	c.mode0TextPending = false
	c.mode0TextLastGroup = 0
	c.mode0TextDrawingBank = 1 - c.mode0TextDisplayBank
	c.mode0TextPrepared = false
}
func (c *Context) presentMode0Text() uint32 {
	if c.mode0TextUsed == 0 {
		return 0
	}
	c.prepareMode0Text()
	c.mode0TextDisplayBank = c.mode0TextDrawingBank
	return uint32(c.mode0TextUsed * 4)
}

// The compiler allocates a font atlas from the available OBJ bank. The keys
// remain in ROM; larger fonts do not require a larger copied key table in RAM.
func (c *Context) LoadMode0TextAtlas(keys []uint32, tiles []uint32) bool {
	if c == nil || !validMode0TextAtlas(c.font, keys, tiles) {
		return false
	}
	c.bindMode0TextAtlas(keys, tiles)
	c.stageMode0TextTiles(tiles)
	return true
}

func validMode0TextAtlas(font *Font, keys, tiles []uint32) bool {
	if len(keys) > mode0TextLayoutCapacity || len(tiles) > Mode0ObjectTileLimit*16 {
		return false
	}
	units := 0
	for index, key := range keys {
		ch, color := rune(key>>8), byte(key)
		if ch < 32 || ch == 127 || ch > 0x10ffff || ch >= 0xd800 && ch <= 0xdfff || color == 0 || index > 0 && key <= keys[index-1] {
			return false
		}
		units += Mode0GlyphTileCount(font, ch)
	}
	return len(tiles) == units*16
}

func (scene *Mode0SceneAssets) validTextAtlas() bool {
	if !validMode0TextAtlas(scene.Font, scene.TextKeys, scene.TextTiles) {
		return false
	}
	if len(scene.TextKeys) == 0 {
		return true
	}
	base := Mode0TextBase(len(scene.TextTiles) / 16)
	image := scene.Image
	return len(image.PoseOBJPalettes) == 0 &&
		scene.PoseStageBase <= base-scene.PoseStageWords/16 &&
		image.PoseOBJResidentBase <= base-len(image.PoseOBJResident)/16
}

// StageMode0SceneText binds a validated atlas after cold OBJ VRAM setup
// or while the display layers are disabled on scene entry.
func (c *Context) StageMode0SceneText(scene *Mode0SceneAssets) {
	c.bindMode0SceneText(scene)
	if len(scene.TextTiles) > 0 {
		c.stageMode0TextTiles(scene.TextTiles)
	}
}

// Set up the destination's layout while the old scene can still own VRAM.
func (c *Context) bindMode0SceneText(scene *Mode0SceneAssets) {
	if len(scene.TextKeys) == 0 {
		// BindMode0Scene reset the previous text state. A text-free bank
		// can use every game OBJ tile even when the group links print().
		c.mode0TextBase = Mode0ObjectTileLimit
		return
	}
	c.bindMode0TextAtlas(scene.TextKeys, scene.TextTiles)
}

func (c *Context) uploadMode0SceneText(scene *Mode0SceneAssets) {
	if len(scene.TextTiles) > 0 {
		c.uploadMode0TextTiles(scene.TextTiles)
	}
}

func (c *Context) bindMode0TextAtlas(keys, tiles []uint32) {
	base := Mode0TextBase(len(tiles) / 16)
	// Every validated glyph occupies at least one tile. When the totals
	// match, the key index is the tile offset, with no tall glyphs.
	if len(tiles) == len(keys)*16 {
		for index := range keys {
			c.mode0TextLayout[index] = uint16(index)
		}
	} else {
		offset := 0
		for index, key := range keys {
			n := Mode0GlyphTileCount(c.font, rune(key>>8))
			layout := uint16(offset)
			if n == 2 {
				layout |= 0x8000
			}
			c.mode0TextLayout[index] = layout
			offset += n
		}
	}
	c.mode0TextKeys = keys
	c.mode0TextTileCount, c.mode0TextBase = len(keys), base
}

// Only account uploads outside the timed commit as cold work.
func (c *Context) stageMode0TextTiles(tiles []uint32) {
	start := hw.ReadFrameCycleCounter()
	c.uploadMode0TextTiles(tiles)
	c.mode0ColdCycles += hw.ReadFrameCycleCounter() - start
}

func (c *Context) uploadMode0TextTiles(tiles []uint32) {
	hw.CopyWordsToVRAM32DMA(tiles, hw.OBJVRAM+uintptr(c.mode0TextBase*64), len(tiles))
	c.mode0UploadStats.ColdTileBytes += uint32(len(tiles) * 4)
}

func (c *Context) renderMode0Glyph(ch rune, sx, sy int, value byte) bool {
	key := Mode0TextGlyphKey(ch, value)
	low, high := 0, c.mode0TextTileCount
	for low < high {
		mid := low + (high-low)/2
		if c.mode0TextKeys[mid] < key {
			low = mid + 1
		} else {
			high = mid
		}
	}
	if low >= c.mode0TextTileCount || c.mode0TextKeys[low] != key {
		return false
	}
	layout := c.mode0TextLayout[low]
	tileIndex := int(layout & 0x7fff)
	height := 8
	attr0 := uint16(sy&0xff) | 0x2000
	if layout&0x8000 != 0 {
		height = 16
		attr0 |= 0x8000
	}
	if !c.mode0ObjectIntersectsClip(sx, sy, 8, height) {
		return true
	}
	if c.mode0ObjectCount >= mode0ObjectLimit {
		return false
	}

	slot := mode0ObjectLimit - 1 - c.mode0ObjectCount
	// Linked scenes can use fewer maps than the group's renderer. Place
	// atlas glyphs in the same depth lane as poses at this draw site.
	attr2 := uint16((c.mode0TextBase+tileIndex)*2) | c.mode0ObjectPriorityBits()
	mode0PutOAMEntry(&c.mode0OAM, slot, attr0, uint16(sx&0x1ff), attr2)
	c.mode0ObjectCount++
	c.mode0OAMDirty = true
	return true
}

// hardwarePrint renders the compiler-proven printable UTF-8/decimal subset.
// Numbers use the same formatNumber layout as Tostr on a stack buffer.
// Bounded concatenations arrive as ordinary strings, preserving Lua expression
// semantics. The compiler proves glyphs, colors, positions and OBJ resources
// before adding mtile_mode0_text; controls and unbounded strings are excluded.
func (c *Context) hardwarePrint(s, x, y, color Value) (int, bool) {
	if c == nil || color.Kind != KindNumber {
		return 0, true
	}
	if s.Kind == KindNumber {
		var buf [16]byte
		n := formatNumber(buf[:], s.Num, false)
		return c.hardwarePrintStaticBytes(buf[:n], x, y, color)
	}
	if !isStringKind(s.Kind) {
		return 0, true
	}
	return c.hardwarePrintStaticBytes(c.stringBytes(s), x, y, color)
}

// hardwarePrintStatic is kept separate from hardwarePrint so the generated
// literal-only call graph cannot reach stringBytes' heap-backed KindString
// branch. This distinction is observable in the final GBA link: a genuinely
// heapless text cart must not retain either 56 KiB Lua semispace.
func (c *Context) hardwarePrintStatic(s, x, y, color Value) (int, bool) {
	if c == nil || s.Kind != KindStaticString || int(s.SRef) >= int(c.staticN) || color.Kind != KindNumber {
		return 0, true
	}
	return c.hardwarePrintStaticBytes(c.staticStringBytes(s), x, y, color)
}

// Keep the literal-only front end small enough for TinyGo to fold the
// always-handled branch in PrintStaticV. The measured ARM target is faster
// with this leaf split than with one large hardwarePrintStatic body.
func (c *Context) hardwarePrintStaticBytes(bytes []byte, x, y, color Value) (int, bool) {
	if len(c.mode0TextBuffer) > 0 {
		return c.hardwarePrintPackedBytes(bytes, x, y, color), true
	}
	c.ensureDrawState()
	implicitPosition := x.Kind != KindNumber || y.Kind != KindNumber
	worldX, worldY := x.Int(), y.Int()
	if implicitPosition {
		worldX, worldY = c.cursor.x, c.cursor.y
	}
	colorIndex := color.Int()
	if colorIndex < 0 || colorIndex > 255 {
		return worldX, true
	}
	c.cursor.color = byte(colorIndex)
	sx, sy := worldX-c.camX, worldY-c.camY
	left := sx
	if left < c.clipX0 {
		left = c.clipX0
	}
	advance := c.font.CharAdvance()
	rightMost := sx
	for index := 0; index < len(bytes); {
		ch, size := printSeqRune("", bytes, index)
		index += size
		if sx+advance > c.clipX1 && sx > left {
			sx = left
			sy += glyphH
		}
		if !c.renderMode0Glyph(ch, sx, sy, c.cursor.color) {
			break
		}
		sx += advance
		if sx > rightMost {
			rightMost = sx
		}
	}
	if implicitPosition {
		c.cursor.x = worldX
		c.cursor.y = sy + c.camY + glyphH
	} else {
		c.cursor.x, c.cursor.y = worldX, worldY
	}
	return rightMost + c.camX, true
}
