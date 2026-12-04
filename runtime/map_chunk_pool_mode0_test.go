//go:build mtile_mode0

package runtime

import "testing"

// The incremental Mode 0 map cache copies cells straight out of cartridge ROM
// into the screen shadow. Pooled scenes must produce byte-identical shadows,
// including across chunk seams, map edges, screen-block bias and live edits.
func TestStreamingMapPoolMode0RowCopiesMatchDense(t *testing.T) {
	if mode0LayerCount == 0 {
		t.Skip("requires a materialized background")
	}
	fixture := newPoolFixture(t, 70, 45, 2, 0x03, func(plane, x, y int) uint16 {
		return uint16(plane + x/MapChunkWidth + 2*(y/MapChunkHeight) + (x+y)%3)
	})
	cases := []struct {
		name           string
		bg, cx, cy     int
		x0, y0, x1, y1 int
		biasX, biasY   int
		mask           byte
	}{
		{name: "aligned window", bg: 0, x1: 40, y1: 25},
		{name: "chunk seam", bg: 0, cx: 20, cy: 10, x1: 40, y1: 20},
		{name: "map edge", bg: 0, cx: 40, cy: 30, x1: 40, y1: 20},
		{name: "negative origin", bg: 0, cx: -5, cy: -3, x1: 40, y1: 20},
		{name: "screen block bias", bg: 1, cx: 7, cy: 9, x1: 48, y1: 24, biasX: 21, biasY: 13},
		{name: "flag masked strip", bg: 1, cx: 33, cy: 1, x0: 2, y0: 1, x1: 38, y1: 18, mask: 1},
	}
	apply := func(c *Context, item int) {
		for slot := range c.mode0Screen {
			for i := range c.mode0Screen[slot] {
				c.mode0Screen[slot][i] = 0
			}
		}
		c.mode0MapTileX[0], c.mode0MapTileY[0] = cases[item].biasX, cases[item].biasY
		c.copyMode0FullMapRect(0, cases[item].bg, cases[item].cx, cases[item].cy, cases[item].mask,
			cases[item].x0, cases[item].y0, cases[item].x1, cases[item].y1)
	}
	check := func(stage string) {
		t.Helper()
		for item, test := range cases {
			apply(fixture.dense, item)
			apply(fixture.pooled, item)
			if fixture.dense.mode0Screen[0] != fixture.pooled.mode0Screen[0] {
				t.Fatalf("%s: pooled screen shadow differs from dense for %q", stage, test.name)
			}
			if fixture.pooled.LastMapError() != fixture.dense.LastMapError() {
				t.Fatalf("%s: %q reported map error %d, want %d", stage, test.name,
					fixture.pooled.LastMapError(), fixture.dense.LastMapError())
			}
		}
	}
	check("ROM only")
	for _, edit := range []struct{ layer, x, y, id int }{
		{0, 0, 0, 5}, {0, 31, 12, 3}, {0, 32, 12, 2}, {0, 69, 44, 1}, {1, 40, 31, 4},
	} {
		fixture.dense.MsetLayer(edit.layer, edit.x, edit.y, edit.id)
		fixture.pooled.MsetLayer(edit.layer, edit.x, edit.y, edit.id)
	}
	check("with edits")
}
