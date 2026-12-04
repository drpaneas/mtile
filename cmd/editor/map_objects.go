package main

import (
	"fmt"
	"math"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const mapObjectSnapPixels = 16

func (g *Game) hasMapObjectKinds() bool {
	return g != nil && g.model != nil && len(g.model.Map.ObjectKinds) > 0
}

func (g *Game) selectedMapObjectKind() string {
	if !g.hasMapObjectKinds() {
		return ""
	}
	if g.mapObjectKind < 0 || g.mapObjectKind >= len(g.model.Map.ObjectKinds) {
		g.mapObjectKind = 0
	}
	return g.model.Map.ObjectKinds[g.mapObjectKind]
}

func snapMapObjectPixel(pixel int) int {
	if pixel < 0 {
		return 0
	}
	return pixel / mapObjectSnapPixels * mapObjectSnapPixels
}

func (g *Game) objectSnap(tileX, tileY int) int {
	m := &g.model.Map
	if m.RoomPlayable(m.RoomID(tileX/assetsync.MapRoomWidth, tileY/assetsync.MapRoomHeight)) {
		return 8
	}
	return mapObjectSnapPixels
}

// Placement and the translucent preview must use the same anchor and facing.
func (g *Game) objectToPlace(l mapLayout, mx, my, hit int) (assetsync.MapObject, bool) {
	if hit >= 0 || !g.mapObjects || g.mapObjectDragging || g.mapObjectsHidden || !g.hasMapObjectKinds() {
		return assetsync.MapObject{}, false
	}
	tx, ty, ok := g.mapTargetTile(l, mx, my)
	if !ok {
		return assetsync.MapObject{}, false
	}
	x, y := tx*8, ty*8
	if g.objectSnap(tx, ty) == mapObjectSnapPixels {
		x, y = snapMapObjectPixel(x), snapMapObjectPixel(y)
	}
	return assetsync.MapObject{Kind: g.selectedMapObjectKind(), X: x, Y: y, Facing: g.mapObjectFacing}, true
}

func (g *Game) objectLocation(o assetsync.MapObject) string {
	id := g.model.Map.RoomID(o.X/(assetsync.MapRoomWidth*8), o.Y/(assetsync.MapRoomHeight*8))
	return fmt.Sprintf("Room %d · (%d, %d) px · %s · %s", id, o.X, o.Y, o.Kind, mapObjectFacingLabel(o.Facing))
}

func nextMapObjectFacing(facing int) int {
	switch facing {
	case 0:
		return -1
	case -1:
		return 1
	default:
		return 0
	}
}

func mapObjectFacingLabel(facing int) string {
	switch facing {
	case -1:
		return "LEFT"
	case 1:
		return "RIGHT"
	default:
		return "DEFAULT"
	}
}

func (g *Game) cancelMapObjectDrag() {
	g.mapObjectDragging = false
	g.mapObjectDragChanged = false
	g.requestRender()
}

func (g *Game) removeMapObject(index int) bool {
	if index < 0 || index >= len(g.model.Map.Objects) {
		return false
	}
	g.cancelMapObjectDrag()
	g.model.Map.Objects = append(g.model.Map.Objects[:index], g.model.Map.Objects[index+1:]...)
	if g.mapObjectSelected == index || g.mapObjectSelected >= len(g.model.Map.Objects) {
		g.mapObjectSelected = -1
	} else if g.mapObjectSelected > index {
		g.mapObjectSelected--
	}
	g.undo.forcePush(g.snapshot())
	g.statusMsg = "Object removed · Cmd/Ctrl+Z to undo"
	g.requestRender()
	return true
}

func (g *Game) mapObjectScreenPosition(object assetsync.MapObject, layout mapLayout) (int, int) {
	return g.mapObjectPixelScreenPosition(object.X, object.Y, layout)
}

func (g *Game) mapObjectPixelScreenPosition(xPixel, yPixel int, layout mapLayout) (int, int) {
	x := float64(layout.Canvas.X) + (float64(xPixel)/8-g.mapCam.X)*g.mapCam.TileSize()
	y := float64(layout.Canvas.Y) + (float64(yPixel)/8-g.mapCam.Y)*g.mapCam.TileSizeY()
	return int(math.Floor(x)), int(math.Floor(y))
}

func (g *Game) mapObjectWorldPixelAt(mx, my int, layout mapLayout) (float64, float64) {
	zoomX, zoomY := g.mapCam.TileSize(), g.mapCam.TileSizeY()
	if zoomX <= 0 || zoomY <= 0 {
		return 0, 0
	}
	return g.mapCam.X*8 + float64(mx-layout.Canvas.X)*8/zoomX,
		g.mapCam.Y*8 + float64(my-layout.Canvas.Y)*8/zoomY
}

// Move by whole snap steps from the authored anchor. Imported objects can
// start between grid lines. Simply selecting one must never move it.
func mapObjectDragAxis(pointer float64, offset, start, tiles int) int {
	return dragObjectAxis(pointer, offset, start, tiles, mapObjectSnapPixels)
}

func dragObjectAxis(pointer float64, offset, start, tiles, snap int) int {
	delta := int(math.Round((pointer + float64(offset-start)) / float64(snap)))
	first := start % snap
	last := first + (tiles*8-1-first)/snap*snap
	return max(first, min(start+delta*snap, last))
}

func (g *Game) updateObjectPosition(mx, my int, layout mapLayout) {
	w, h := g.mapBounds()
	x, y := g.mapObjectWorldPixelAt(mx, my, layout)
	tx := max(0, min(w-1, (int(x)+g.mapObjectDragOffsetX)/8))
	ty := max(0, min(h-1, (int(y)+g.mapObjectDragOffsetY)/8))
	snap := g.objectSnap(tx, ty)
	g.mapObjectPreviewX = dragObjectAxis(x, g.mapObjectDragOffsetX, g.mapObjectDragStartX, w, snap)
	g.mapObjectPreviewY = dragObjectAxis(y, g.mapObjectDragOffsetY, g.mapObjectDragStartY, h, snap)
	g.mapObjectDragChanged = g.mapObjectPreviewX != g.mapObjectDragStartX || g.mapObjectPreviewY != g.mapObjectDragStartY
}

func (g *Game) handleMapObjects(layout mapLayout) {
	if !g.hasMapObjectKinds() || g.mapObjectsHidden {
		g.mapObjects = false
		return
	}
	if !g.mapObjectDragging && inpututil.IsKeyJustPressed(ebiten.KeyBracketLeft) {
		g.chooseObjectKind(layout, (g.mapObjectKind+len(g.model.Map.ObjectKinds)-1)%len(g.model.Map.ObjectKinds))
	}
	if !g.mapObjectDragging && inpututil.IsKeyJustPressed(ebiten.KeyBracketRight) {
		g.chooseObjectKind(layout, (g.mapObjectKind+1)%len(g.model.Map.ObjectKinds))
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyF) {
		if !g.mapObjectDragging {
			g.mapObjectFacing = nextMapObjectFacing(g.mapObjectFacing)
			if g.mapObjectSelected >= 0 && g.mapObjectSelected < len(g.model.Map.Objects) {
				g.model.Map.Objects[g.mapObjectSelected].Facing = g.mapObjectFacing
				g.undo.forcePush(g.snapshot())
				g.statusMsg = "Object facing: " + mapObjectFacingLabel(g.mapObjectFacing) + " · Cmd/Ctrl+Z to undo"
			} else {
				g.statusMsg = "New object facing: " + mapObjectFacingLabel(g.mapObjectFacing)
			}
			g.requestRender()
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) && g.mapObjectDragging {
		g.cancelMapObjectDrag()
		g.statusMsg = "Object move canceled"
		return
	}
	if (inpututil.IsKeyJustPressed(ebiten.KeyDelete) || inpututil.IsKeyJustPressed(ebiten.KeyBackspace)) && g.mapObjectSelected >= 0 && g.mapObjectSelected < len(g.model.Map.Objects) {
		g.removeMapObject(g.mapObjectSelected)
		return
	}
	mx, my := editorCursorPosition()
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
		g.cancelMapObjectDrag()
		if index := g.mapObjectAt(mx, my, layout); index >= 0 {
			g.removeMapObject(index)
		}
		return
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		if !rectContains(layout.Canvas, mx, my) {
			return // A background visibility change keeps the object selected.
		}
		if index := g.mapObjectAt(mx, my, layout); index >= 0 {
			for k, kind := range g.model.Map.ObjectKinds {
				if kind == g.model.Map.Objects[index].Kind {
					g.chooseObjectKind(layout, k)
					break
				}
			}
			g.mapObjectSelected = index
			g.mapObjectFacing = g.model.Map.Objects[index].Facing
			g.mapObjectDragging = true
			g.mapObjectDragChanged = false
			g.mapObjectDragStartX = g.model.Map.Objects[index].X
			g.mapObjectDragStartY = g.model.Map.Objects[index].Y
			pointerX, pointerY := g.mapObjectWorldPixelAt(mx, my, layout)
			g.mapObjectDragOffsetX = g.mapObjectDragStartX - int(math.Round(pointerX))
			g.mapObjectDragOffsetY = g.mapObjectDragStartY - int(math.Round(pointerY))
			g.mapObjectPreviewX = g.mapObjectDragStartX
			g.mapObjectPreviewY = g.mapObjectDragStartY
			return
		}
		object, ok := g.objectToPlace(layout, mx, my, -1)
		if !ok {
			g.mapObjectSelected = -1
			return
		}
		g.model.Map.Objects = append(g.model.Map.Objects, object)
		g.mapObjectSelected = len(g.model.Map.Objects) - 1
		g.undo.forcePush(g.snapshot())
		g.statusMsg = fmt.Sprintf("Added %s at %d,%d · Cmd/Ctrl+Z to undo", object.Kind, object.X, object.Y)
		g.requestRender()
		return
	}
	if g.mapObjectDragging && ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) && g.mapObjectSelected >= 0 && g.mapObjectSelected < len(g.model.Map.Objects) {
		if _, _, ok := g.mapTargetTile(layout, mx, my); ok {
			g.updateObjectPosition(mx, my, layout)
			g.requestRender()
		}
	}
	if g.mapObjectDragging && !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		g.mapObjectDragging = false
		_, _, valid := g.mapTargetTile(layout, mx, my)
		if valid && g.mapObjectSelected >= 0 && g.mapObjectSelected < len(g.model.Map.Objects) {
			g.updateObjectPosition(mx, my, layout)
		}
		if !valid || g.mapObjectSelected < 0 || g.mapObjectSelected >= len(g.model.Map.Objects) {
			g.statusMsg = "Object move canceled: release inside the map"
			g.requestRender()
		} else if g.mapObjectDragChanged {
			object := &g.model.Map.Objects[g.mapObjectSelected]
			object.X, object.Y = g.mapObjectPreviewX, g.mapObjectPreviewY
			g.undo.forcePush(g.snapshot()) // One undo snapshot for the whole drag.
			g.statusMsg = "Object moved · Cmd/Ctrl+Z to undo"
		}
		g.mapObjectDragChanged = false
	}
}

func (g *Game) drawMapObjectStatus(screen *ebiten.Image, layout mapLayout) {
	if !g.mapObjects {
		return
	}
	kind := g.selectedMapObjectKind()
	mx, my := editorCursorPosition()
	text := fmt.Sprintf("%s · %s (F)", kind, mapObjectFacingLabel(g.mapObjectFacing))
	if tx, ty, ok := g.mapTargetTile(layout, mx, my); ok {
		text += fmt.Sprintf(" · %dpx SNAP", g.objectSnap(tx, ty))
	} else if i := g.objectPalette(layout).indexAt(mx, my); i >= 0 {
		text = g.model.Map.ObjectKinds[i]
	}
	r := mapToolbarContext(layout)
	drawSmallText(screen, truncateTextToWidth(text, r.W, uiSmallFace), r.X, r.Y, colorMap)
}
