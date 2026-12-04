package runtime

const (
	// Mode0TextTileBase is the first tile of the minimum text reservation.
	// Larger atlases and packed surfaces grow downwards through Mode0TextBase.
	Mode0TextTileBase = 448
	// Keep authored sheet metadata stable when physical OBJ reservations move.
	Mode0TextSheetBase   = 480
	Mode0TextTileCount   = 32
	Mode0TextGlyphTiles  = 2
	Mode0TextGlyphLimit  = Mode0TextTileCount
	Mode0ObjectTileLimit = 480
	// Text borrows the unused tail of the shared OBJ bank. The original
	// 32-tile reservation remains the minimum for authored-sheet compatibility.
	Mode0TextMaxGlyphs = Mode0ObjectTileLimit
)

func Mode0TextBase(tiles int) int {
	return Mode0ObjectTileLimit - max(Mode0TextTileCount, tiles)
}

// Mode0TextSurfacePlan chooses legal hardware rectangles, balancing OAM
// entries against padded tile storage. The compiler and runtime use
// this same allocation rule for the resource proof and actual text pixels.
func Mode0TextSurfacePlan(width, height int) (w, h, objects, tiles int) {
	switch {
	case height <= 16 && width <= 8:
		w, h = 8, 16
	case height <= 16 && width <= 16:
		w, h = 16, 16
	case height <= 16:
		w, h = 32, 16
	case height <= 32 && width <= 8:
		w, h = 8, 32
	case height <= 32 && width <= 16:
		w, h = 16, 32
	case height <= 32 && width <= 32:
		w, h = 32, 32
	case width <= 32:
		w, h = 32, 64
	default:
		w, h = 64, 32
	}
	objects = (width + w - 1) / w * ((height + h - 1) / h)
	tiles = objects * w * h / 128
	return
}

// Vertical clipping can choose more, smaller 32x16 objects than a taller
// 64x32 rectangle. Budget every shorter prefix while allocating its full tiles.
func Mode0TextSurfaceObjectBound(width, height int) int {
	_, _, n, _ := Mode0TextSurfacePlan(width, height)
	if height > 16 {
		n = max(n, (width+31)/32)
	}
	return n
}

// BuildMode0TextRows is host-only derived data: each selected-font scanline
// has an opaque-nibble mask and colored pixels. ARM text drawing then composes
// one row at a time instead of testing all six columns separately.
func BuildMode0TextRows(font *Font, keys []uint32, colors []uint8) []uint32 {
	rows := make([]uint32, len(keys)*20)
	for i, key := range keys {
		columns := font.Columns(rune(key >> 8))
		color := uint32(colors[byte(key)] & 15)
		for x, bits := range columns {
			for y := 0; y < 10; y++ {
				if bits&(1<<uint(y)) != 0 {
					rows[i*20+y*2] |= 15 << uint(x*4)
					rows[i*20+y*2+1] |= color << uint(x*4)
				}
			}
		}
	}
	return rows
}

// Mode0TextGlyphKey is the stable build/runtime identity for one 8bpp OBJ
// glyph. Bounded printable text and decimal numbers use literal colors, so
// the transpiler can intern every required codepoint/color pair before link.
func Mode0TextGlyphKey(ch rune, color byte) uint32 {
	return uint32(ch)<<8 | uint32(color)
}

// BuildMode0GlyphTile rasterizes one admitted font glyph into the exact 8bpp
// 8x16 OBJ tile pair layout used by the hardware renderer. It is called by the host
// transpiler while generating ROM data; TinyGo removes it from cartridges.
func BuildMode0GlyphTile(ch rune, color byte) [128]byte {
	return BuildMode0GlyphTileWithFont(DefaultFont(), ch, color)
}

func BuildMode0GlyphTileWithFont(font *Font, ch rune, color byte) [128]byte {
	var tile [128]byte
	columns := font.Columns(rune(ch))
	for col := 0; col < glyphBitmapW; col++ {
		bits := columns[col] & 0x3ff
		for row := 0; row < glyphBitmapH; row++ {
			if bits&(1<<uint(row)) != 0 {
				tile[row*8+col] = color
			}
		}
	}
	return tile
}

// OverlayMode0TextSheet stamps interned Mode 0 print glyphs into authored sheet
// cells 480-511 and clears any unused reserved cell. Build does this so leftover
// pixels cannot survive into sget/map of those IDs; OBJ VRAM still loads from
// the ROM atlas.
func OverlayMode0TextSheet(sheet []byte, sheetW, sheetH int, keys []uint32) {
	OverlayMode0TextSheetWithFont(sheet, sheetW, sheetH, keys, DefaultFont())
}

func OverlayMode0TextSheetWithFont(sheet []byte, sheetW, sheetH int, keys []uint32, font *Font) {
	if sheetW < 8 || sheetH < 8 || len(sheet) < sheetW*sheetH {
		return
	}
	cols := sheetW / 8
	rows := sheetH / 8
	spriteN := cols * rows
	keyIndex, part := 0, 0
	for index := 0; index < Mode0TextTileCount; index++ {
		id := Mode0TextSheetBase + index
		if id >= spriteN {
			return
		}
		col, row := id%cols, id/cols
		origin := row*8*sheetW + col*8
		var tile [64]byte
		if keyIndex < len(keys) {
			key := keys[keyIndex]
			pair := BuildMode0GlyphTileWithFont(font, rune(key>>8), byte(key))
			copy(tile[:], pair[part*64:])
			part++
			if part == Mode0GlyphTileCount(font, rune(key>>8)) {
				keyIndex++
				part = 0
			}
		}
		for y := 0; y < 8; y++ {
			copy(sheet[origin+y*sheetW:origin+y*sheetW+8], tile[y*8:y*8+8])
		}
	}
}

// Mode0GlyphTileCount uses one 8x8 tile when both lower bitmap rows are blank.
// A descender (or custom pixel) in rows 8/9 requires a vertical 8x16 tile pair.
// Cell metrics remain 6x10 in either case; transparent padding has no ink.
func Mode0GlyphTileCount(font *Font, ch rune) int {
	columns := font.Columns(rune(ch))
	for _, bits := range columns {
		if bits&0x300 != 0 {
			return 2
		}
	}
	return 1
}
