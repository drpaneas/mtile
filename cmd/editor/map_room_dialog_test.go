package main

import (
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
)

func TestRoomNavigationFollowsID(t *testing.T) {
	g := newTestGame(t, 16, 16, 240, 160)
	g.mapRooms = true
	l := newMapLayout(1200, 800)
	g.mapCam.Fit(240, 160, l.Canvas)
	at := time.Now()
	before := g.mapCam
	g.clickMapRoom(7, 4, 910, 420, at, l)
	if g.selectedMapRoomID() != 40 || g.mapCam != before {
		t.Fatal("single click should select room 40 without zoom")
	}
	g.clickMapRoom(7, 4, 911, 421, at.Add(time.Millisecond*120), l)
	if g.mapCam.Zoom <= before.Zoom {
		t.Fatal("double click did not zoom")
	}
	if g.selectRoomID(300, true, l) || g.selectedMapRoomID() != 40 {
		t.Fatal("unknown ID changed selection")
	}
	if err := g.model.AddMapRoomEdge(-1, 0); err != nil {
		t.Fatal(err)
	}
	if !g.selectRoomID(40, true, l) || g.roomLabel(g.mapRoomCol, g.mapRoomRow) != "Room 40 (9, 5)" {
		t.Fatal("room identity lost when inserting a column")
	}
	x0, y0, x1, y1 := g.mapCam.VisibleBounds(l.Canvas, g.model.Map.Width, g.model.Map.Height)
	if x0 > 240 || y0 > 80 || x1 < 270 || y1 < 100 {
		t.Fatal("zoom clipped selected room")
	}
}

func TestClearRoomConfirmationAndUndo(t *testing.T) {
	g := newTestGame(t, 16, 16, 60, 20)
	m, err := assetsync.NewLayeredMap(60, 20)
	if err != nil {
		t.Fatal(err)
	}
	m.ObjectKinds = []string{"actor"}
	m.Objects = []assetsync.MapObject{{Kind: "actor", X: 239}, {Kind: "actor", X: 240}}
	m.Rooms = &assetsync.MapRoomLayout{Columns: 2, IDs: []int{1, 2}, ProtectedBG: []int{1}}
	m.LayerCells(0)[0] = 1
	m.LayerCells(0)[30] = 1
	m.LayerCells(1)[0] = 1
	g.model.Map = m
	g.mapObjectsHidden = true
	g.mapRooms = true
	l := newMapLayout(1200, 800)
	g.selectRoomID(1, false, l)
	before := g.snapshot().clone()
	cam := g.mapCam
	g.startRoomClear(l)
	if g.mapRoomUI.clearObjects || !g.mapRoomUI.clearBG || g.canRemoveScreen() {
		t.Fatal("unsafe clear defaults")
	}
	if tiles, n := g.clearRoomCounts(); tiles != 1 || n != 1 {
		t.Fatalf("clear preview counted %d, %d", tiles, n)
	}
	g.closeRoomDialog()
	if g.mapCam != cam || g.model.Map.LayerCells(0)[0] != 1 {
		t.Fatal("cancel changed camera or map")
	}
	g.startRoomClear(l)
	g.confirmRoomClear()
	if g.model.Map.LayerCells(0)[0] != 0 || g.model.Map.LayerCells(0)[30] != 1 || g.model.Map.LayerCells(1)[0] != 1 || len(g.model.Map.Objects) != 2 {
		t.Fatal("default clear affected other content")
	}
	g.restore(before)
	g.mapActiveLayer = 1
	g.startRoomClear(l)
	if g.canConfirmRoomClear() {
		t.Fatal("protected background can be cleared")
	}
	g.mapRoomUI.clearObjects = true
	g.confirmRoomClear()
	m = g.model.Map
	if len(m.Objects) != 1 || m.Objects[0].X != 240 || m.LayerCells(0)[0] != 1 || m.LayerCells(1)[0] != 1 {
		t.Fatal("objects-only clear touched neighbor or tiles")
	}
}

func TestRoomControlLayout(t *testing.T) {
	for _, w := range []int{minimumScreenWidth, 1200, 1920} {
		l := newMapLayout(w, 800)
		b := roomDialogControls(l)
		if _, hit := intersectEditorRects(b.confirm, mapDeleteRoomButton(l)); hit {
			t.Error("double click could confirm clear")
		}
		nav, play := mapRoomNavButtons(l)
		if nav.X < 345 || nav.X+nav.W > play.X || play.X+play.W > mapObjectsToolButton(l).X {
			t.Fatal("room controls overlap")
		}
		for _, edge := range (&Game{}).mapRoomEdgeButtons(l) {
			if _, ok := intersectEditorRects(edge, l.Canvas); ok || edge.W < 50 {
				t.Fatalf("bad edge button %+v", edge)
			}
		}
	}
}

func TestPartialRoomBounds(t *testing.T) {
	g := newTestGame(t, 16, 16, 37, 29)
	g.selectRoomID(4, true, newMapLayout(1200, 800))
	if r := g.selectedRoomTiles(); r != (editor.Rect{X: 30, Y: 20, W: 7, H: 9}) {
		t.Fatal(r)
	}
}
