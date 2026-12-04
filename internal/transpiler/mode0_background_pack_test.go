package transpiler

import (
	"encoding/binary"
	"testing"
)

func TestMode0BackgroundPackingPreservesMirrorsAndMutableDestinations(t *testing.T) {
	const cols, rows = 8, 1
	sheet := make([]byte, cols*rows*64)
	var original [64]byte
	original[1], original[23], original[54] = 3, 17, 255
	for id, mask := range []int{0, 0, 1, 2, 3, 0, 1, 0} {
		if id == 0 || id == 7 {
			continue
		}
		for y := range 8 {
			for x := range 8 {
				sheet[y*cols*8+id*8+x] = original[(y^(mask>>1)*7)*8+(x^(mask&1)*7)]
			}
		}
	}
	mutable := map[int]struct{}{5: {}, 6: {}}
	if packMode0Background(sheet, cols, rows, 3, mutable) != nil {
		t.Fatal("blank, shared mirrors and both mutable destinations must fit")
	}
	p := packMode0Background(sheet, cols, rows, 4, mutable)
	if p == nil || len(p.words) != 4*16 || p.entries[5] != 2 || p.entries[6] != 3 || p.entries[7] != 0 {
		t.Fatalf("unexpected plan: %#v", p)
	}
	for id, entry := range p.entries {
		xorX, xorY := 0, 0
		if entry&1024 != 0 {
			xorX = 7
		}
		if entry&2048 != 0 {
			xorY = 7
		}
		var physical [64]byte
		for i := range 16 {
			binary.LittleEndian.PutUint32(physical[i*4:], p.words[int(entry&1023)*16+i])
		}
		for y := range 8 {
			for x := range 8 {
				if physical[(y^xorY)*8+(x^xorX)] != sheet[y*cols*8+id*8+x] {
					t.Fatalf("logical tile %d pixel (%d,%d) changed", id, x, y)
				}
			}
		}
	}
}

func TestOversizedSceneBackgroundKeepsItsLogicalTileCount(t *testing.T) {
	opts := sceneBankOptions()
	opts.SheetW, opts.SheetH = 256, 256
	opts.Sheet = make([]byte, 256*256)
	opts.Sheet[len(opts.Sheet)-1] = 7
	opts.Map[0] = 1023
	const source = `function _draw()
 cls(0)
 bgcopy(1023,1)
 map(0,0,0,0,0,31,21)
end`
	_, report, err := TranspileWithReport("bank.lua", source, opts)
	if err != nil || report.SceneSpriteCount != 1024 || report.SceneBGTileCount != 2 {
		t.Fatalf("oversized authored sheet should use two hardware tiles: %v %+v", err, report)
	}
}
