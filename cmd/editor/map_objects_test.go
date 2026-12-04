package main

import (
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
)

func TestMapObjectSnapAndHitSelection(t *testing.T) {
	for input, want := range map[int]int{-8: 0, 0: 0, 15: 0, 16: 16, 31: 16, 32: 32} {
		if got := snapMapObjectPixel(input); got != want {
			t.Errorf("snapMapObjectPixel(%d) = %d, want %d", input, got, want)
		}
	}
	g := &Game{model: &editor.Model{Map: assetsync.Map{Objects: []assetsync.MapObject{{Kind: "enemy", X: 32, Y: 48}, {Kind: "enemy", X: 80, Y: 48}}}}, mapCam: editor.NewCamera()}
	layout := newMapLayout(screenWidth, screenHeight)
	g.mapCam.Zoom = 4
	g.mapCam.ZoomY = 4
	x, y := g.mapObjectScreenPosition(g.model.Map.Objects[0], layout)
	if got := g.mapObjectAt(x+2, y+1, layout); got != 0 {
		t.Fatalf("mapObjectAt near first placement = %d, want 0", got)
	}
	x2, y2 := g.mapObjectScreenPosition(g.model.Map.Objects[1], layout)
	if got := g.mapObjectAt(x2, y2, layout); got != 1 {
		t.Fatalf("mapObjectAt near second placement = %d, want 1", got)
	}
}

func TestMapObjectSnapshotRestoresPlacementsAndKinds(t *testing.T) {
	g := newTestGame(t, 16, 16, 12, 8)
	g.model.Map.ObjectKinds = []string{"goomba", "coin"}
	g.model.Map.Objects = []assetsync.MapObject{{Kind: "goomba", X: 32, Y: 16, Facing: -1, Warmup: 2}}
	before := g.snapshot().clone()
	g.model.Map.Objects[0].X = 64
	g.model.Map.Objects = append(g.model.Map.Objects, assetsync.MapObject{Kind: "coin", X: 80, Y: 32})
	g.restore(before)
	if len(g.model.Map.ObjectKinds) != 2 || g.model.Map.ObjectKinds[1] != "coin" {
		t.Fatalf("restored object kinds = %#v", g.model.Map.ObjectKinds)
	}
	if len(g.model.Map.Objects) != 1 || g.model.Map.Objects[0] != (assetsync.MapObject{Kind: "goomba", X: 32, Y: 16, Facing: -1, Warmup: 2}) {
		t.Fatalf("restored objects = %#v", g.model.Map.Objects)
	}
}

func TestMapObjectDragPreviewSnapsAndClampsWithoutChangingModel(t *testing.T) {
	if x, y := mapObjectDragAxis(19.5, -3, 0, 12), mapObjectDragAxis(33, -1, 0, 8); x != 16 || y != 32 {
		t.Fatalf("drag target = (%d,%d), want (16,32)", x, y)
	}
	if x, y := mapObjectDragAxis(1000, 0, 0, 12), mapObjectDragAxis(1000, 0, 0, 8); x != 80 || y != 48 {
		t.Fatalf("clamped drag target = (%d,%d), want (80,48)", x, y)
	}
	g := newTestGame(t, 16, 16, 12, 8)
	g.model.Map.Objects = []assetsync.MapObject{{Kind: "goomba", X: 32, Y: 16}}
	g.mapObjectSelected = 0
	g.mapObjectDragging = true
	g.mapObjectDragStartX, g.mapObjectDragStartY = 32, 16
	g.mapObjectPreviewX, g.mapObjectPreviewY = 64, 32
	g.cancelMapObjectDrag()
	if got := g.model.Map.Objects[0]; got.X != 32 || got.Y != 16 {
		t.Fatalf("cancel mutated committed object: %#v", got)
	}
}

func TestRemovingObjectDuringPreviewCancelsDragBeforeSliceChange(t *testing.T) {
	g := newTestGame(t, 16, 16, 12, 8)
	g.model.Map.Objects = []assetsync.MapObject{{Kind: "goomba", X: 32, Y: 16}, {Kind: "coin", X: 64, Y: 16}}
	g.mapObjectSelected = 0
	g.mapObjectDragging = true
	g.mapObjectDragStartX, g.mapObjectDragStartY = 32, 16
	g.mapObjectPreviewX, g.mapObjectPreviewY = 48, 32
	if !g.removeMapObject(1) {
		t.Fatal("removeMapObject rejected valid index")
	}
	if g.mapObjectDragging || g.mapObjectSelected != 0 || len(g.model.Map.Objects) != 1 || g.model.Map.Objects[0] != (assetsync.MapObject{Kind: "goomba", X: 32, Y: 16}) {
		t.Fatalf("unexpected state after removal: dragging=%t selected=%d objects=%#v", g.mapObjectDragging, g.mapObjectSelected, g.model.Map.Objects)
	}
}

func TestObjectFootprintUsesPoseAndFacingAtPixelPrecision(t *testing.T) {
	g := newTestGame(t, 16, 16, 30, 20)
	g.mapCam = editor.Camera{Zoom: 3, ZoomY: 2}
	g.model.Poses.Poses = []assetsync.PoseRecord{
		{Name: "hero", Parts: []assetsync.PosePartRecord{{Tile: 0}}},
		{Name: "turn", Parts: []assetsync.PosePartRecord{{Tile: 1, X: -1, Y: 3}, {Tile: 2, X: 7, Y: 3}}},
	}
	m := &g.model.Map
	m.ObjectKinds = []string{"hero"}
	o := assetsync.MapObject{Kind: "hero", X: 23, Y: 17, Facing: 1}
	m.Objects = []assetsync.MapObject{o}
	layout := mapLayout{Canvas: editor.Rect{X: 10, Y: 10, W: 300, H: 200}}
	if art, r := g.objectFootprint(o, layout); art == nil || art.id != 0 || r.X != 79 || r.Y != 44 {
		t.Fatalf("same-name pose = %v, %+v", art, r)
	}
	m.ObjectPreviews = map[string]assetsync.MapObjectPreview{"hero": {Pose: "hero", RightPose: "turn", LeftPose: "missing", OffsetX: 2, OffsetY: -2}}
	art, r := g.objectFootprint(o, layout)
	if art == nil || art.id != 1 || r != (editor.Rect{X: 82, Y: 46, W: 48, H: 16}) {
		t.Fatalf("offset multipart pose = %v, %+v", art, r)
	}
	x, y := r.X+r.W-1, r.Y+r.H-1
	if g.mapObjectAt(x, y, layout) != 0 {
		t.Fatal("far side of sprite cannot be picked")
	}
	g.mapObjectsHidden = true
	if g.mapObjectAt(x, y, layout) != -1 {
		t.Fatal("invisible sprite intercepted a click")
	}
	o.Facing = -1
	if art, r := g.objectFootprint(o, layout); art != nil || r.X+7 != 79 || r.Y+7 != 44 {
		t.Fatal("missing art should use the original spawn marker")
	}
	g.model.Poses.Poses[1].Name = "missing"
	g.invalidateAnimationPreview()
	if art, _ := g.objectFootprint(o, layout); art == nil || art.id != 1 {
		t.Fatal("pose edit left stale marker")
	}
	if got := mapObjectFacingLabel(0); got != "DEFAULT" {
		t.Errorf("scene-controlled facing = %q", got)
	}
}

func TestMapObjectDragPreservesImportedAnchor(t *testing.T) {
	for _, start := range []int{8, 17, 24} {
		if got := mapObjectDragAxis(float64(start)+12.4, -12, start, 30); got != start {
			t.Errorf("click moved anchor %d to %d", start, got)
		}
		if got := mapObjectDragAxis(float64(start)+28.4, -12, start, 30); got != start+16 {
			t.Errorf("drag lost anchor alignment: %d to %d", start, got)
		}
	}
}

func TestObjectPreviewDragAndUndo(t *testing.T) {
	g := newTestGame(t, 16, 16, 30, 20)
	g.model.Map.ObjectKinds = []string{"hero"}
	g.model.Map.Objects = []assetsync.MapObject{{Kind: "hero", X: 24, Y: 32}}
	g.model.Map.ObjectPreviews = map[string]assetsync.MapObjectPreview{"hero": {Pose: "idle"}}
	before := g.snapshot().clone()
	g.mapObjectSelected = 0
	g.mapObjectDragging = true
	g.mapObjectPreviewX, g.mapObjectPreviewY = 56, 48
	if o := g.displayMapObject(0); o.X != 56 || o.Y != 48 || g.model.Map.Objects[0].X != 24 {
		t.Fatal("drag should affect only the displayed position")
	}
	delete(g.model.Map.ObjectPreviews, "hero")
	g.restore(before)
	if g.mapObjectDragging || g.displayMapObject(0).X != 24 || g.model.Map.ObjectPreviews["hero"].Pose != "idle" {
		t.Fatal("undo must cancel preview and restore pose metadata")
	}
}
