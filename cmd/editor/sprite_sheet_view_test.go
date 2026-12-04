package main

import (
	"testing"

	"github.com/drpaneas/mtile/internal/editor"
)

func TestSheetViewsKeepSquareCellsThroughResizing(t *testing.T) {
	preserveDisplayState(t)
	for _, sheet := range [][2]int{{128, 216}, {320, 64}, {32, 1200}} {
		g := newTestGame(t, sheet[0], sheet[1], 1, 1)
		for _, window := range [][2]int{{1024, 900}, {1827, 1017}} {
			g.Layout(window[0], window[1])
			assertStandardSheetScale(t, g)
			g.setSheetFitAll(true)
			canvas := g.sheetGridCanvas()
			content := g.sheetContentClip(canvas)
			size := int(g.sheetCam.TileSize())
			want := editor.Rect{X: canvas.X, Y: canvas.Y, W: g.spriteCols() * size, H: g.spriteRows() * size}
			if size <= 0 || float64(size) != g.sheetCam.TileSize() || float64(size) != g.sheetCam.TileSizeY() || content != want {
				t.Fatalf("sheet %v, window %v: camera %+v, clip %+v, want %+v", sheet, window, g.sheetCam, content, want)
			}
			if size >= 8 && size%8 != 0 {
				t.Fatalf("overview magnified source pixels by a fractional scale, cell size %d", size)
			}
			g.setSheetFitAll(false)
		}
	}
}

func TestStandardPickerScrollAndSelectionOnLaterPage(t *testing.T) {
	preserveDisplayState(t)
	g := newTestGame(t, 32, 32, 2, 2)
	g.Layout(minimumScreenWidth, minimumScreenHeight)
	if err := g.setObjEditing(true); err != nil {
		t.Fatal(err)
	}
	if err := g.addObjPage(); err != nil {
		t.Fatal(err)
	}
	assertStandardSheetScale(t, g)
	b, canvas := g.sheetTileBounds(), g.sheetGridCanvas()
	g.scrollSheet(0, -3, true)
	if g.sheetCam.X != float64(b.X+3) || g.sheetCam.Y != float64(b.Y) {
		t.Fatal("shift+wheel must scroll horizontally")
	}
	g.scrollSheet(-1000, -1000, false)
	right, bottom := b.X+b.W-1, b.Y+b.H-1
	x, y, ok := g.sheetCam.ScreenToTile(canvas.X+canvas.W-1, canvas.Y+canvas.H-1, canvas)
	if !ok || x != right || y != bottom {
		t.Fatalf("last pixel picked (%d,%d), want (%d,%d)", x, y, right, bottom)
	}
	g.setSheetFitAll(true)
	assertLiveObjectPageVisible(t, g)
	g.sheetSelectionAnchorCol, g.sheetSelectionAnchorRow = right-1, bottom
	g.selectSpritesheetDrag(right, bottom, g.spriteCols(), g.spriteRows())
	g.spriteCanvasZoomLevel = spriteCanvasZoomMax
	g.dirty = false
	g.setSheetFitAll(false)
	if g.currentSprite != bottom*g.spriteCols()+right-1 || g.gridCols != 2 || g.gridRows != 1 ||
		g.spriteCanvasZoomLevel != spriteCanvasZoomMax || g.dirty {
		t.Fatal("sheet view changed the selection, canvas zoom or project")
	}
	r := sheetCameraRect(g.sheetCam, canvas, right-1, bottom, 2, 1)
	if visible, ok := intersectEditorRects(r, canvas); !ok || visible != r || r.W != 64 || r.H != 32 {
		t.Fatalf("Standard failed to reveal the whole 2x1 selection: %+v", r)
	}
}
