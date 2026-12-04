package main

import (
	"fmt"
	"image/color"
	"strconv"
	"time"

	"github.com/drpaneas/mtile/internal/editor"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type roomDialog uint8

const (
	roomIdle roomDialog = iota
	roomJump
	roomClear
)

type mapRoomUIState struct {
	dialog                        roomDialog
	digits                        string
	lastID, lastX, lastY          int
	lastClick                     time.Time
	before                        editor.Camera
	clearBG, clearObjects, remove bool
}

func (g *Game) selectedMapRoomID() int {
	if !g.mapRoomSelected {
		return 0
	}
	return g.model.Map.RoomID(g.mapRoomCol, g.mapRoomRow)
}

func (g *Game) roomLabel(col, row int) string {
	return fmt.Sprintf("Room %d (%d, %d)", g.model.Map.RoomID(col, row), col+1, row+1)
}

func mapRoomNavButtons(l mapLayout) (editor.Rect, editor.Rect) {
	x := mapObjectsToolButton(l).X
	y := l.Header.Y + 20
	return editor.Rect{X: x - 215, Y: y, W: 86, H: 32}, editor.Rect{X: x - 123, Y: y, W: 115, H: 32}
}

func (g *Game) selectedRoomTiles() editor.Rect {
	x, y := g.mapRoomCol*editor.MapRoomWidth, g.mapRoomRow*editor.MapRoomHeight
	m := g.model.Map
	return editor.Rect{X: x, Y: y, W: min(editor.MapRoomWidth, m.Width-x), H: min(editor.MapRoomHeight, m.Height-y)}
}

func (g *Game) focusRoom(l mapLayout) {
	r := g.selectedRoomTiles()
	// Fit the actual partial edge room too. Leave a little space for its border.
	c := l.Canvas
	c.W -= 12
	c.H -= 12
	g.mapCam.FitWithMaxZoom(r.W, r.H, c, 16)
	w, h := g.mapCam.VisibleSpan(l.Canvas)
	g.mapCam.X = float64(r.X) + (float64(r.W)-w)/2
	g.mapCam.Y = float64(r.Y) + (float64(r.H)-h)/2
	g.mapCam.Clamp(g.model.Map.Width, g.model.Map.Height, l.Canvas)
	g.theme.mapVX, g.theme.mapVY = 0, 0
	g.requestRender()
}

func (g *Game) selectRoomID(id int, zoom bool, l mapLayout) bool {
	col, row, ok := g.model.Map.RoomPosition(id)
	if !ok {
		return false
	}
	g.mapRoomCol, g.mapRoomRow, g.mapRoomSelected = col, row, true
	if zoom {
		g.focusRoom(l)
	}
	g.statusMsg = g.roomLabel(col, row) + " selected · G to go to a room"
	g.requestRender()
	return true
}

func (g *Game) clickMapRoom(col, row, x, y int, now time.Time, l mapLayout) {
	s := &g.mapRoomUI
	id := g.model.Map.RoomID(col, row)
	dx, dy := x-s.lastX, y-s.lastY
	twice := s.lastID == id && now.Sub(s.lastClick) < 450*time.Millisecond && dx*dx+dy*dy <= 36
	g.selectRoomID(id, twice, l)
	s.lastID, s.lastX, s.lastY, s.lastClick = id, x, y, now
	if twice {
		s.lastID = 0
	}
}

// A clear is always local. Strip compaction is a separate opt-in, and
// unavailable when the strip includes a protected background.
func (g *Game) canRemoveScreen() bool {
	m := g.model.Map
	cols, rows := m.RoomGrid()
	return ((cols == 1 && rows > 1) || (rows == 1 && cols > 1)) && (m.Rooms == nil || len(m.Rooms.ProtectedBG) == 0)
}

func (g *Game) startRoomClear(l mapLayout) {
	if g.selectedMapRoomID() == 0 {
		return
	}
	g.mapRoomUI = mapRoomUIState{dialog: roomClear, before: g.mapCam, clearBG: !g.model.Map.RoomLayerProtected(g.mapActiveLayer)}
	g.focusRoom(l)
}

func (g *Game) clearRoomCounts() (tiles, objects int) {
	r := g.selectedRoomTiles()
	m := g.model.Map
	for bg := 0; bg < m.LayerCount(); bg++ {
		if !g.mapRoomUI.remove && bg != g.mapActiveLayer {
			continue
		}
		cells := m.LayerCells(bg)
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				if cells[y*m.Width+x] != 0 {
					tiles++
				}
			}
		}
	}
	for _, o := range m.Objects {
		if rectContains(r, o.X/8, o.Y/8) {
			objects++
		}
	}
	return
}

func (g *Game) canConfirmRoomClear() bool {
	s := g.mapRoomUI
	if s.dialog != roomClear || g.selectedMapRoomID() == 0 {
		return false
	}
	if s.remove {
		return g.canRemoveScreen()
	}
	t, n := g.clearRoomCounts()
	return (s.clearBG && !g.model.Map.RoomLayerProtected(g.mapActiveLayer) && t > 0) || (s.clearObjects && n > 0)
}

func (g *Game) closeRoomDialog() {
	if g.mapRoomUI.dialog == roomClear {
		g.mapCam = g.mapRoomUI.before
	}
	g.mapRoomUI = mapRoomUIState{}
	g.requestRender()
}

func (g *Game) confirmRoomClear() {
	if !g.canConfirmRoomClear() {
		return
	}
	s := g.mapRoomUI
	id := g.selectedMapRoomID()
	g.closeRoomDialog()
	if s.remove {
		err := g.model.DeleteMapRoom(g.mapRoomCol, g.mapRoomRow)
		g.commitMapRoomEdit(err)
		if err == nil {
			g.mapRoomSelected = false
			g.statusMsg = fmt.Sprintf("Removed room %d · Cmd/Ctrl+Z to undo", id)
		}
		return
	}
	layer := -1
	if s.clearBG {
		layer = g.mapActiveLayer
	}
	if err := g.model.ClearMapRoom(g.mapRoomCol, g.mapRoomRow, layer, s.clearObjects); err != nil {
		g.statusMsg = err.Error()
		return
	}
	g.mapObjectSelected = -1
	g.undo.forcePush(g.snapshot())
	if err := g.refreshPreview(); err != nil {
		g.statusMsg = err.Error()
		return
	}
	g.statusMsg = fmt.Sprintf("Cleared selection in room %d · Cmd/Ctrl+Z to undo", id)
}

type roomControls struct{ bg, objects, remove, cancel, confirm editor.Rect }

func roomDialogControls(l mapLayout) roomControls {
	x, y := l.Header.X+l.Header.W-14, l.Header.Y+19
	button := func(width int) editor.Rect {
		x -= width
		r := editor.Rect{X: x, Y: y, W: width, H: 32}
		x -= 8
		return r
	}
	// Keep confirmation away from the opening button even on a double-click.
	return roomControls{cancel: button(152), confirm: button(104), remove: button(126), objects: button(145), bg: button(153)}
}

// Capture the entire dialog before scene switches, workspace keys, undo
// and map input. In particular, digits must not change the active BG.
func (g *Game) updateMapRoomDialog() bool {
	s := &g.mapRoomUI
	if g.mode != modeMap || s.dialog == roomIdle {
		return false
	}
	l := newMapLayout(screenWidth, screenHeight)
	b := roomDialogControls(l)
	x, y := editorCursorPosition()
	left := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	click := func(r editor.Rect) bool { return left && rectContains(r, x, y) }
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || click(b.cancel) {
		g.closeRoomDialog()
		return true
	}
	switch s.dialog {
	case roomJump:
		for _, c := range ebiten.AppendInputChars(nil) {
			if c >= '0' && c <= '9' && len(s.digits) < 5 {
				s.digits += string(c)
				g.requestRender()
			}
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && s.digits != "" {
			s.digits = s.digits[:len(s.digits)-1]
			g.requestRender()
		}
		if click(b.confirm) || inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter) {
			id, _ := strconv.Atoi(s.digits)
			if g.selectRoomID(id, true, l) {
				g.closeRoomDialog()
			}
		}
	case roomClear:
		if left {
			switch {
			case click(b.remove) && g.canRemoveScreen():
				s.remove = !s.remove
			case click(b.bg) && !s.remove && !g.model.Map.RoomLayerProtected(g.mapActiveLayer):
				s.clearBG = !s.clearBG
			case click(b.objects) && !s.remove:
				s.clearObjects = !s.clearObjects
			case click(b.confirm):
				g.confirmRoomClear()
			}
			g.requestRender()
		}
	}
	return true
}

var clearRoomInk = color.RGBA{R: 255, G: 168, B: 105, A: 255}

func (g *Game) drawRoomDialog(screen *ebiten.Image, l mapLayout) {
	s := g.mapRoomUI
	if s.dialog == roomIdle {
		return
	}
	b := roomDialogControls(l)
	fillRect(screen, l.Header, colorPanel)
	x, y := l.Header.X+22, l.Header.Y
	drawTactileButton(screen, b.cancel, "CANCEL", false, colorDim, true)
	if s.dialog == roomJump {
		drawText(screen, "Go to room", x, y+14, colorText)
		drawSmallText(screen, "Enter to zoom · Esc to cancel", x, y+39, colorDim)
		id, _ := strconv.Atoi(s.digits)
		col, row, ok := g.model.Map.RoomPosition(id)
		drawTactileButton(screen, b.bg, s.digits+"_", true, colorSelection, true)
		if s.digits != "" {
			label, ink := "No such room", clearRoomInk
			if ok {
				label, ink = g.roomLabel(col, row), colorText
			}
			drawSmallText(screen, label, b.objects.X+5, y+29, ink)
		}
		drawRoomButton(screen, b.confirm, "GO", ok, colorSelection, ok)
		return
	}
	r := g.selectedRoomTiles()
	sx, sy := g.mapCam.WorldToScreen(r.X, r.Y, l.Canvas)
	ex, ey := g.mapCam.WorldToScreen(r.X+r.W, r.Y+r.H, l.Canvas)
	if outline, ok := intersectEditorRects(editor.Rect{X: int(sx), Y: int(sy), W: int(ex) - int(sx), H: int(ey) - int(sy)}, l.Canvas); ok {
		fillRect(screen, outline, color.NRGBA{R: clearRoomInk.R, G: clearRoomInk.G, B: clearRoomInk.B, A: 35})
		strokeRect(screen, outline, clearRoomInk)
	}
	tiles, objects := g.clearRoomCounts()
	drawText(screen, "Clear "+g.roomLabel(g.mapRoomCol, g.mapRoomRow)+"?", x, y+12, colorText)
	detail := fmt.Sprintf("%d × %d tiles · Esc to cancel", r.W, r.H)
	if g.mapObjectsHidden {
		detail = "Objects hidden · count includes all"
	}
	if s.remove {
		detail = "Deletes all backgrounds and objects in this screen"
	}
	drawSmallText(screen, truncateTextToWidth(detail, b.bg.X-x-4, uiSmallFace), x, y+39, clearRoomInk)
	protected := g.model.Map.RoomLayerProtected(g.mapActiveLayer)
	bg := fmt.Sprintf("BG%d · %d tiles", g.mapActiveLayer, tiles)
	if protected {
		bg = fmt.Sprintf("BG%d protected", g.mapActiveLayer)
	}
	if s.remove {
		bg = fmt.Sprintf("All BGs · %d", tiles)
	}
	drawRoomToggle(screen, b.bg, bg, s.clearBG || s.remove, !protected)
	drawRoomToggle(screen, b.objects, fmt.Sprintf("Objects · %d", objects), s.clearObjects || s.remove, objects > 0)
	confirm := "CLEAR"
	if g.canRemoveScreen() {
		drawTactileButton(screen, b.remove, "CLOSE GAP", s.remove, clearRoomInk, true)
		if s.remove {
			confirm = "DELETE"
		}
	}
	ready := g.canConfirmRoomClear()
	drawRoomButton(screen, b.confirm, confirm, ready, clearRoomInk, ready)
}

func drawRoomButton(screen *ebiten.Image, r editor.Rect, text string, active bool, accent color.Color, enabled bool) {
	drawTactileButton(screen, r, text, active, accent, true)
	if !enabled {
		fillRect(screen, r, color.NRGBA{R: colorPanel.R, G: colorPanel.G, B: colorPanel.B, A: 132})
	}
}

func drawRoomToggle(screen *ebiten.Image, r editor.Rect, text string, active, enabled bool) {
	prefix := "[ ] "
	if active {
		prefix = "[x] "
	}
	drawRoomButton(screen, r, prefix+text, active, clearRoomInk, enabled)
}
