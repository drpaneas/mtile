package transpiler

import (
	"encoding/binary"

	"github.com/drpaneas/mtile/internal/luaparser"
)

// A hardware tile can represent its horizontal and vertical mirrors. The
// logical sheet remains intact for Lua IDs, flags and mget/mset; only the
// display screen entries use this packing.
type mode0BackgroundPlan struct {
	entries []uint16
	words   []uint32
}

// Keep the tile index separate from the flip bits until it has a physical
// slot. A scene group's combined artwork can exceed the 10-bit index range.
type mode0TileRef struct {
	index int
	flips uint16
}

type mode0TilePacker struct {
	lookup map[[64]byte]mode0TileRef
	slots  int
}

func newMode0TilePacker() mode0TilePacker {
	return mode0TilePacker{lookup: map[[64]byte]mode0TileRef{{}: {}}, slots: 1}
}

func (p *mode0TilePacker) add(pixels [64]byte, private bool) mode0TileRef {
	if !private {
		if previous, ok := p.lookup[pixels]; ok {
			return previous
		}
	}
	slot := p.slots
	p.slots++
	if !private {
		for _, mask := range []struct{ x, y, bits int }{{0, 0, 0}, {7, 0, 1024}, {0, 7, 2048}, {7, 7, 3072}} {
			var mirrored [64]byte
			for y := range 8 {
				for x := range 8 {
					mirrored[y*8+x] = pixels[(y^mask.y)*8+(x^mask.x)]
				}
			}
			if _, exists := p.lookup[mirrored]; !exists {
				p.lookup[mirrored] = mode0TileRef{slot, uint16(mask.bits)}
			}
		}
	}
	return mode0TileRef{index: slot}
}

func tileWords(pixels [64]byte) (words [16]uint32) {
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(pixels[i*4:])
	}
	return
}

func packMode0Background(sheet []byte, cols, rows, capacity int, mutable map[int]struct{}) *mode0BackgroundPlan {
	if cols <= 0 || rows <= 0 || capacity <= 0 || cols*rows > len(sheet)/64 {
		return nil
	}
	packer := newMode0TilePacker()
	entries := make([]uint16, cols*rows)
	words := make([]uint32, 16)
	for id := 1; id < len(entries); id++ {
		var pixels [64]byte
		x, y := id%cols*8, id/cols*8
		for row := range 8 {
			at := (y+row)*cols*8 + x
			copy(pixels[row*8:row*8+8], sheet[at:at+8])
		}
		_, private := mutable[id]
		ref := packer.add(pixels, private)
		if packer.slots > capacity {
			return nil
		}
		if ref.index == len(words)/16 {
			tile := tileWords(pixels)
			words = append(words, tile[:]...)
		}
		entries[id] = uint16(ref.index) | ref.flips
	}
	return &mode0BackgroundPlan{entries: entries, words: words}
}

// mode0BackgroundTargets is the merged set of characters a frame may
// rewrite: literal bgcopy destinations and every destination of a reachable
// bganim clip. Packing must keep each of them a unique hardware character.
func mode0BackgroundTargets(chunk *luaparser.Chunk, opts Options) map[int]struct{} {
	// Renderer selection has already validated these calls during a build.
	targets, _ := checkedMode0BackgroundTargets(chunk, opts)
	return targets
}

func checkedMode0BackgroundTargets(chunk *luaparser.Chunk, opts Options) (map[int]struct{}, error) {
	targets := make(map[int]struct{})
	var err error
	n := (opts.SheetW / 8) * (opts.SheetH / 8)
	visit := func(expr luaparser.Expr) {
		call, ok := expr.(*luaparser.CallExpr)
		if !ok || err != nil {
			return
		}
		name, _ := callKey(call)
		switch name {
		case "bganim":
			err = validateMode0BGAnimCall(call, opts, n, targets)
		case "bgcopy":
			err = validateMode0BGCopyCall(call, n, targets)
		}
	}
	for _, stmt := range chunk.Body {
		if fn, ok := stmt.(*luaparser.FunctionDeclStmt); ok {
			for _, child := range fn.Body.Body {
				collectStmtExprs(child, visit)
			}
		} else {
			collectStmtExprs(stmt, visit)
		}
	}
	return targets, err
}
