package main

import (
	"fmt"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
)

func TestObjectPaletteScrollAndSelection(t *testing.T) {
	g := newTestGame(t, 16, 16, 60, 20)
	for i := range 51 {
		g.model.Map.ObjectKinds = append(g.model.Map.ObjectKinds, fmt.Sprintf("kind%d", i))
	}
	g.toggleMapObjectsTool()
	for _, size := range [][2]int{{minimumScreenWidth, minimumScreenHeight}, {1280, 720}, {1920, 1080}} {
		l := g.mapEditingLayout(size[0], size[1])
		p := g.objectPalette(l)
		if p.rows < 5 || p.panel.X <= l.Canvas.X+l.Canvas.W || p.panel.X+p.panel.W > size[0] {
			t.Fatalf("invalid palette layout %+v", p)
		}
		for _, i := range []int{50, 1, 27, 28, 49} {
			g.mapObjectSelected = 3
			g.chooseObjectKind(l, i)
			p = g.objectPalette(l)
			card := p.card(i)
			if g.mapObjectSelected >= 0 || g.mapObjectKind != i || p.indexAt(card.X, card.Y) != i || card.Y+card.H >= p.up.Y {
				t.Fatalf("selection %d left invisible or unclickable: %+v, %+v", i, p, card)
			}
			if _, ok := g.objectToPlace(l, card.X, card.Y, -1); ok {
				t.Fatal("palette click placed an object")
			}
		}
		g.mapPaletteRow = 100
		p = g.objectPalette(l)
		last := p.card(50)
		if p.indexAt(last.X, last.Y) != 50 || p.indexAt(last.X+last.W+10, last.Y) != -1 {
			t.Fatal("partial last row has an invalid hit target")
		}
	}
	g.toggleMapObjectsVisibility()
	l := g.mapEditingLayout(minimumScreenWidth, minimumScreenHeight)
	if l.Canvas.W != l.Strip.W || g.objectPalette(l).count != 0 {
		t.Fatal("hidden objects left a dock behind")
	}
}

func TestObjectPlacementMatchesPreviewAndRoomSnap(t *testing.T) {
	g := newTestGame(t, 16, 16, 60, 20)
	m := &g.model.Map
	m.ObjectKinds = []string{"actor"}
	m.Rooms = &assetsync.MapRoomLayout{Columns: 2, IDs: []int{7, 3}, Playable: []int{3}}
	g.toggleMapObjectsTool()
	g.mapObjectFacing = 1
	g.mapCam = editor.Camera{Zoom: 1.25}
	l := g.mapEditingLayout(minimumScreenWidth, minimumScreenHeight)
	for _, tc := range []struct{ tile, x, y int }{{7, 48, 16}, {37, 296, 24}} {
		mx, my := g.mapObjectPixelScreenPosition(tc.tile*8, 24, l)
		got, ok := g.objectToPlace(l, mx+2, my+1, -1)
		want := assetsync.MapObject{Kind: "actor", Facing: 1, X: tc.x, Y: tc.y}
		if !ok || got != want {
			t.Errorf("tile %d = %v, want %v", tc.tile, got, want)
		}
		if _, ok := g.objectToPlace(l, mx+2, my+1, 0); ok {
			t.Error("placement was offered over another object")
		}
	}
	g.mapObjectDragging = true
	g.mapObjectDragStartX = 208
	g.mapObjectDragStartY = 16
	mx, my := g.mapObjectPixelScreenPosition(248, 24, l)
	g.updateObjectPosition(mx, my, l)
	if g.mapObjectPreviewX != 248 || g.mapObjectPreviewY != 24 {
		t.Fatal("drag did not follow the destination room's snap")
	}
	if _, ok := g.objectToPlace(l, mx, my, -1); ok {
		t.Fatal("new object preview shown while dragging")
	}
	if len(m.Objects) != 0 || g.dirty {
		t.Fatal("preview changed the document")
	}
}
