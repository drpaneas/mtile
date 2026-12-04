package main

import (
	"fmt"
	"time"

	"github.com/drpaneas/mtile/internal/editor"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

func mapRoomsToolButton(layout mapLayout) editor.Rect {
	return editor.Rect{X: layout.Header.W - 308, Y: layout.Header.Y + 20, W: 132, H: 32}
}
func mapDeleteRoomButton(layout mapLayout) editor.Rect {
	return editor.Rect{X: layout.Header.W - 168, Y: layout.Header.Y + 20, W: 152, H: 32}
}

func mapObjectsToolButton(layout mapLayout) editor.Rect {
	return editor.Rect{X: layout.Header.W - 450, Y: layout.Header.Y + 20, W: 96, H: 32}
}

func mapObjectsEyeButton(layout mapLayout) editor.Rect {
	tool := mapObjectsToolButton(layout)
	return editor.Rect{X: tool.X + tool.W + 4, Y: tool.Y, W: 32, H: tool.H}
}

func mapToolbarContext(layout mapLayout) editor.Rect {
	x, y := layout.Header.X+490, layout.Header.Y+29
	right := mapObjectsToolButton(layout).X - 12
	if right-x < 220 {
		// Use the space beside MAP LAB and above its subtitle.
		x, y = layout.Header.X+350, layout.Header.Y+17
	}
	return editor.Rect{X: x, Y: y, W: max(0, right-x), H: uiSmallTextHeight}
}

func (g *Game) leaveMapObjectsTool() {
	g.cancelMapObjectDrag()
	g.mapObjectSelected = -1
	g.mapObjects = false
}

func (g *Game) toggleMapObjectsVisibility() {
	g.mapObjectsHidden = !g.mapObjectsHidden
	if g.mapObjectsHidden {
		g.leaveMapObjectsTool()
		g.statusMsg = "Map objects hidden"
	} else {
		g.statusMsg = "Map objects visible"
	}
	g.requestRender()
}

func (g *Game) toggleMapObjectsTool() {
	if g.mapObjects {
		g.leaveMapObjectsTool()
		g.statusMsg = "Map tile editing"
		return
	}
	g.mapObjects, g.mapObjectsHidden, g.mapRooms = true, false, false
	g.mapObjectSelected = -1
	g.resetMapAreaInteraction()
	g.mapTool = mapToolPaint
	g.statusMsg = "Click to add · drag to move · right-click/Delete to remove · [ ] to change kind"
	g.requestRender()
}

func (g *Game) updateMapRoomToolbar(layout mapLayout) bool {
	mod := ebiten.IsKeyPressed(ebiten.KeyMeta) || ebiten.IsKeyPressed(ebiten.KeyControl)
	x, y := editorCursorPosition()
	left := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	if g.hasMapObjectKinds() {
		if left && rectContains(mapObjectsEyeButton(layout), x, y) {
			g.toggleMapObjectsVisibility()
			return true
		}
		if !mod && inpututil.IsKeyJustPressed(ebiten.KeyO) || left && rectContains(mapObjectsToolButton(layout), x, y) {
			g.toggleMapObjectsTool()
			return true
		}
	}
	if g.mapRooms && !mod && (inpututil.IsKeyJustPressed(ebiten.KeyM) || inpututil.IsKeyJustPressed(ebiten.KeyC)) {
		g.mapRooms = false
	}
	if g.mapObjects && (!mod && inpututil.IsKeyJustPressed(ebiten.KeyEscape) || left && (rectContains(layout.MoveArea, x, y) || rectContains(layout.CopyArea, x, y))) {
		g.leaveMapObjectsTool()
		g.statusMsg = "Map tile editing"
		return true
	}
	if g.mapRooms {
		goTo, play := mapRoomNavButtons(layout)
		if !mod && inpututil.IsKeyJustPressed(ebiten.KeyG) || left && rectContains(goTo, x, y) {
			g.mapRoomUI = mapRoomUIState{dialog: roomJump}
			g.requestRender()
			return true
		}
		if left && rectContains(play, x, y) {
			if id := g.selectedMapRoomID(); g.model.Map.RoomPlayable(id) {
				g.playMapRoom(id)
			} else {
				g.statusMsg = "Select a playable room · the scene must support room previews"
				g.requestRender()
			}
			return true
		}
	}
	if !left {
		return false
	}
	if rectContains(mapRoomsToolButton(layout), x, y) {
		fromPalette := g.mapObjects
		g.mapRooms = !g.mapRooms
		g.leaveMapObjectsTool()
		g.resetMapAreaInteraction()
		g.mapTool = mapToolPaint
		if g.mapRooms {
			w, h := g.mapBounds()
			c := mapCanvasRect()
			if fromPalette && g.mapRoomSelected {
				g.mapCam.Pan(float64(layout.Canvas.W-c.W)/(2*g.mapCam.TileSize()), 0, c, w, h)
			} else {
				g.mapCam.Fit(w, h, c)
			}
			g.statusMsg = "Click a room to select · double-click to zoom · G to go to a room"
		}
		g.requestRender()
		return true
	}
	if g.mapRooms && g.mapRoomSelected && rectContains(mapDeleteRoomButton(layout), x, y) {
		g.startRoomClear(layout)
		return true
	}
	return false
}
func (g *Game) commitMapRoomEdit(err error) {
	if err != nil {
		g.statusMsg = err.Error()
		g.requestRender()
		return
	}
	g.dirty = true
	g.resetMapAreaInteraction()
	w, h := g.mapBounds()
	g.mapRoomCol = min(g.mapRoomCol, mapScreenCount(w, editor.MapRoomWidth)-1)
	g.mapRoomRow = min(g.mapRoomRow, mapScreenCount(h, editor.MapRoomHeight)-1)
	g.mapCam.Fit(w, h, mapCanvasRect())
	g.undo.forcePush(g.snapshot())
	g.requestRender()
}

// Keep the add controls outside the map so they never intercept a room click.
func (g *Game) mapRoomEdgeButtons(layout mapLayout) [4]editor.Rect {
	var out [4]editor.Rect
	for i, r := range [2]editor.Rect{layout.MoveArea, layout.CopyArea} {
		w := (r.W - 4) / 2
		out[i*2] = editor.Rect{X: r.X, Y: r.Y, W: w, H: r.H}
		out[i*2+1] = editor.Rect{X: r.X + w + 4, Y: r.Y, W: r.W - w - 4, H: r.H}
	}
	return out
}
func (g *Game) updateMapRooms(layout mapLayout) {
	if !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	x, y := editorCursorPosition()
	for i, r := range g.mapRoomEdgeButtons(layout) {
		if rectContains(r, x, y) {
			directions := [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
			d := directions[i]
			previous := g.selectedMapRoomID()
			err := g.model.AddMapRoomEdge(d[0], d[1])
			if err == nil && previous != 0 {
				g.selectRoomID(previous, false, layout)
			} else if err == nil {
				w, h := g.mapBounds()
				g.mapRoomSelected = true
				if d[0] < 0 {
					g.mapRoomCol = 0
				}
				if d[0] > 0 {
					g.mapRoomCol = mapScreenCount(w, editor.MapRoomWidth) - 1
				}
				if d[1] < 0 {
					g.mapRoomRow = 0
				}
				if d[1] > 0 {
					g.mapRoomRow = mapScreenCount(h, editor.MapRoomHeight) - 1
				}
			}
			g.commitMapRoomEdit(err)
			if err == nil {
				g.statusMsg = "Added room space · Cmd/Ctrl+Z to undo"
			}
			return
		}
	}
	tx, ty, ok := g.mapTargetTile(layout, x, y)
	if !ok {
		return
	}
	g.clickMapRoom(tx/editor.MapRoomWidth, ty/editor.MapRoomHeight, x, y, time.Now(), layout)
}
func (g *Game) drawMapRoomToolbar(screen *ebiten.Image, layout mapLayout) {
	w, h := g.mapBounds()
	cols, rows := mapScreenCount(w, editor.MapRoomWidth), mapScreenCount(h, editor.MapRoomHeight)
	context := fmt.Sprintf("%d × %d ROOMS", cols, rows)
	if g.mapRooms && g.mapRoomSelected {
		context = g.roomLabel(g.mapRoomCol, g.mapRoomRow)
	}
	hoverEye := false
	if g.hasMapObjectKinds() {
		drawTactileButton(screen, mapObjectsToolButton(layout), "OBJECTS [O]", g.mapObjects, colorMap, true)
		eye := mapObjectsEyeButton(layout)
		drawTactileButton(screen, eye, "", false, colorMap, true)
		icon := editor.Rect{X: eye.X + 3, Y: eye.Y + 4, W: 26, H: 24}
		g.drawMapLayerVisibility(screen, icon, !g.mapObjectsHidden)
		mx, my := editorCursorPosition()
		hoverEye = rectContains(eye, mx, my)
		if hoverEye {
			context = "Hide objects on map"
			if g.mapObjectsHidden {
				context = "Show objects on map"
			}
		}
	}
	drawTactileButton(screen, mapRoomsToolButton(layout), "ROOMS", g.mapRooms, colorSelection, true)
	if g.mapRooms {
		id := g.selectedMapRoomID()
		drawRoomButton(screen, mapDeleteRoomButton(layout), "CLEAR ROOM", false, clearRoomInk, id > 0)
		goTo, play := mapRoomNavButtons(layout)
		drawTactileButton(screen, goTo, "GO TO [G]", false, colorSelection, true)
		name := "PLAY ROOM"
		if id > 0 {
			name = fmt.Sprintf("PLAY ROOM %d", id)
			if smallTextWidth(name)+8 > play.W {
				name = fmt.Sprintf("PLAY #%d", id)
			}
		}
		drawRoomButton(screen, play, name, false, colorMap, g.model.Map.RoomPlayable(id))
		tx := layout.Header.X + 230
		drawSmallText(screen, truncateTextToWidth(context, goTo.X-tx-4, uiSmallFace), tx, layout.Header.Y+43, colorDim)
		return
	}
	if g.mapObjects && !hoverEye {
		g.drawMapObjectStatus(screen, layout)
	} else {
		rect := mapToolbarContext(layout)
		drawSmallText(screen, truncateTextToWidth(context, rect.W, uiSmallFace), rect.X, rect.Y, colorDim)
	}
}

func (g *Game) drawMapRooms(screen *ebiten.Image, layout mapLayout) {
	w, h := g.mapBounds()
	cols, rows := mapScreenCount(w, editor.MapRoomWidth), mapScreenCount(h, editor.MapRoomHeight)
	minX, minY, maxX, maxY := g.mapCam.VisibleBounds(layout.Canvas, w, h)
	for row := minY / editor.MapRoomHeight; row < min(rows, (maxY+editor.MapRoomHeight-1)/editor.MapRoomHeight); row++ {
		for col := minX / editor.MapRoomWidth; col < min(cols, (maxX+editor.MapRoomWidth-1)/editor.MapRoomWidth); col++ {
			sx, sy := g.mapCam.WorldToScreen(col*editor.MapRoomWidth, row*editor.MapRoomHeight, layout.Canvas)
			ex, ey := g.mapCam.WorldToScreen(min(w, (col+1)*editor.MapRoomWidth), min(h, (row+1)*editor.MapRoomHeight), layout.Canvas)
			r, ok := intersectEditorRects(editor.Rect{X: int(sx), Y: int(sy), W: int(ex - sx), H: int(ey - sy)}, layout.Canvas)
			if !ok {
				continue
			}
			selected := g.mapRoomSelected && g.mapRoomCol == col && g.mapRoomRow == row
			if selected {
				strokeRect(screen, r, colorSelection)
			}
			name := g.roomLabel(col, row)
			if r.W < 200 || r.H < 100 {
				name = fmt.Sprintf("#%d", g.model.Map.RoomID(col, row))
			}
			label := editor.Rect{X: r.X + 3, Y: r.Y + 3, W: smallTextWidth(name) + 12, H: uiSmallTextHeight + 5}
			if r.W > label.W+6 && r.H > label.H+6 {
				fillRect(screen, label, colorPanel)
				ink := colorText
				if selected {
					ink = colorSelection
				}
				drawSmallText(screen, name, label.X+6, label.Y+2, ink)
			}
		}
	}
	labels := [4]string{"+ Left", "+ Right", "+ Up", "+ Down"}
	for i, r := range g.mapRoomEdgeButtons(layout) {
		drawTactileButton(screen, r, labels[i], false, colorMap, true)
	}
	g.drawRoomDialog(screen, layout)
}
