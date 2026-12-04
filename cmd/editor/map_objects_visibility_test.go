package main

import (
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
)

func TestMapObjectsEyeIndependentOfRoomsAndBG(t *testing.T) {
	g := newTestGame(t, 16, 16, 12, 8)
	g.mapRooms, g.mapRoomSelected = true, true
	g.mapActiveLayer = 2
	g.mapLayerVisible = [4]bool{true, false, true, true}
	before := g.mapLayerVisible
	if g.mapObjectsHidden {
		t.Fatal("objects should be visible by default")
	}
	for _, hidden := range []bool{true, false} {
		g.renderRequested = false
		g.toggleMapObjectsVisibility()
		if g.mapObjectsHidden != hidden || !g.renderRequested || g.mapObjects {
			t.Fatalf("eye should set hidden=%v and redraw without entering edit mode", hidden)
		}
		if !g.mapRooms || !g.mapRoomSelected || g.mapActiveLayer != 2 || g.mapLayerVisible != before || g.dirty {
			t.Fatal("eye changed room or BG state or marked project dirty")
		}
	}
}

func TestHidingMapObjectsCancelsEditingAndToolRevealsThem(t *testing.T) {
	g := newTestGame(t, 16, 16, 12, 8)
	obj := assetsync.MapObject{Kind: "enemy", X: 8, Y: 16}
	g.model.Map.ObjectKinds = []string{"enemy"}
	g.model.Map.Objects = []assetsync.MapObject{obj}
	g.toggleMapObjectsTool()
	g.mapObjectSelected = 0
	g.mapObjectDragging, g.mapObjectDragChanged = true, true
	g.mapObjectPreviewX = 64
	g.toggleMapObjectsVisibility()
	if !g.mapObjectsHidden || g.mapObjects || g.mapObjectSelected != -1 || g.mapObjectDragging || g.mapObjectDragChanged {
		t.Fatal("hidden object still selected, editable, or dragging")
	}
	if g.dirty || len(g.model.Map.Objects) != 1 || g.model.Map.Objects[0] != obj {
		t.Fatal("hiding during a drag modified object data")
	}
	g.toggleMapObjectsTool()
	if g.mapObjectsHidden || !g.mapObjects {
		t.Fatal("entering object edit mode should reveal the overlay")
	}
	g.toggleMapObjectsTool()
	if g.mapObjectsHidden || g.mapObjects {
		t.Fatal("leaving object edit mode should keep the overlay visible")
	}
}

func TestMapObjectsEyeFitsHeader(t *testing.T) {
	t.Cleanup(func() { setInterfaceTextSize(textComfort) })
	for size := interfaceTextSize(0); size < interfaceTextSizeCount; size++ {
		setInterfaceTextSize(size)
		for _, width := range []int{minimumScreenWidth, defaultScreenWidth} {
			layout := newMapLayout(width, minimumScreenHeight)
			info, edit, eye := mapToolbarContext(layout), mapObjectsToolButton(layout), mapObjectsEyeButton(layout)
			if info.X+info.W >= edit.X || edit.X+edit.W >= eye.X || eye.X+eye.W >= mapRoomsToolButton(layout).X {
				t.Fatalf("object controls overlap at width %d and size %d", width, size)
			}
			if smallTextWidth("OBJECTS [O]")+8 > edit.W || smallTextWidth("Show objects on map") > info.W {
				t.Fatalf("object label clipped at width %d and size %d", width, size)
			}
		}
	}
}
