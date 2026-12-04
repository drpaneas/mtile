package main

import (
	"fmt"
	"math"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	objectPanelWidth = 204
	objectCardPitch  = 76
	objectPanelGap   = 10
	objectColumns    = 2
)

// Reserve part of the canvas for the palette so the camera can still pan
// all the way to the last column. Tile and object picking use the same canvas.
func (g *Game) mapEditingLayout(w, h int) mapLayout {
	l := newMapLayout(w, h)
	if g.mapObjects && !g.mapObjectsHidden && g.hasMapObjectKinds() &&
		l.Canvas.W >= objectPanelWidth*2 && l.Canvas.H >= objectCardPitch+70 {
		l.Canvas.W -= objectPanelWidth + objectPanelGap
	}
	return l
}

type objectPalette struct {
	panel, up, down    editor.Rect
	first, rows, count int
}

func (g *Game) objectPalette(l mapLayout) objectPalette {
	if l.Strip.W-l.Canvas.W != objectPanelWidth+objectPanelGap || !g.mapObjects || g.mapObjectsHidden || !g.hasMapObjectKinds() {
		return objectPalette{}
	}
	panel := editor.Rect{X: l.Canvas.X + l.Canvas.W + objectPanelGap, Y: l.Canvas.Y, W: objectPanelWidth, H: l.Canvas.H}
	p := objectPalette{
		panel: panel, count: len(g.model.Map.ObjectKinds), rows: (panel.H - 70) / objectCardPitch,
		up:   editor.Rect{X: panel.X + 8, Y: panel.Y + panel.H - 32, W: 52, H: 24},
		down: editor.Rect{X: panel.X + panel.W - 60, Y: panel.Y + panel.H - 32, W: 52, H: 24},
	}
	p.first = min(max(0, g.mapPaletteRow), p.lastRow())
	return p
}

func (p objectPalette) lastRow() int {
	return max(0, (p.count+objectColumns-1)/objectColumns-p.rows)
}

func (p objectPalette) card(i int) editor.Rect {
	const width = (objectPanelWidth - 16 - 6) / objectColumns
	return editor.Rect{X: p.panel.X + 8 + i%objectColumns*(width+6),
		Y: p.panel.Y + 34 + (i/objectColumns-p.first)*objectCardPitch, W: width, H: objectCardPitch - 6}
}

func (p objectPalette) indexAt(x, y int) int {
	for i := p.first * objectColumns; i < min(p.count, (p.first+p.rows)*objectColumns); i++ {
		if rectContains(p.card(i), x, y) {
			return i
		}
	}
	return -1
}

// Keep keyboard navigation and picking a placed object in sync with the
// palette, without overriding manual scrolling every frame.
func (g *Game) chooseObjectKind(l mapLayout, i int) {
	g.mapObjectSelected = -1
	g.mapObjectKind = i
	if p := g.objectPalette(l); p.rows > 0 {
		row := i / objectColumns
		g.mapPaletteRow = min(row, max(p.first, row-p.rows+1))
	}
	g.requestRender()
}

func (g *Game) handleObjectPalette(l mapLayout) bool {
	p := g.objectPalette(l)
	x, y := editorCursorPosition()
	if !rectContains(p.panel, x, y) {
		return false
	}
	if g.mapObjectDragging {
		return true
	}
	_, wheel := ebiten.Wheel()
	click := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	step := 0
	switch {
	case click && rectContains(p.up, x, y), wheel > 0:
		step = -1
	case click && rectContains(p.down, x, y), wheel < 0:
		step = 1
	case click:
		if i := p.indexAt(x, y); i >= 0 {
			g.chooseObjectKind(l, i)
		}
	}
	if step != 0 {
		g.mapPaletteRow = min(p.lastRow(), max(0, p.first+step))
		g.requestRender()
	}
	return true
}

func (g *Game) drawObjectPalette(screen *ebiten.Image, l mapLayout) {
	p := g.objectPalette(l)
	if p.count == 0 {
		return
	}
	c := p.panel
	fillRect(screen, c, colorPanel)
	strokeRect(screen, c, colorBorder)
	drawSmallText(screen, "CHOOSE OBJECT", c.X+9, c.Y+10, colorMap)
	drawSmallText(screen, "[ ]", c.X+c.W-31, c.Y+10, colorDim)
	for i := p.first * objectColumns; i < min(p.count, (p.first+p.rows)*objectColumns); i++ {
		r := p.card(i)
		kind := g.model.Map.ObjectKinds[i]
		active := i == g.mapObjectKind
		drawTactileButton(screen, r, "", active, colorMap, true)
		pic := editor.Rect{X: r.X + 4, Y: r.Y + 4, W: r.W - 8, H: 48}
		art := g.objectPose(assetsync.MapObject{Kind: kind, Facing: g.mapObjectFacing})
		if art != nil {
			img := g.objectImage(art)
			b := img.Bounds()
			scale := min(float64(pic.W)/float64(b.Dx()), float64(pic.H)/float64(b.Dy()))
			if scale >= 1 {
				scale = math.Floor(scale)
			}
			w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
			drawObjectImage(screen, img, editor.Rect{X: pic.X + (pic.W-w)/2, Y: pic.Y + (pic.H-h)/2, W: w, H: h}, 1)
		} else {
			drawObjectMarker(screen, pic.X+pic.W/2, pic.Y+pic.H/2, 1)
		}
		ink := colorText
		if active {
			ink = colorMap
		}
		label := editor.Rect{X: r.X, Y: r.Y + 52, W: r.W, H: r.H - 52}
		drawSmallTextCentered(screen, truncateTextToWidth(kind, r.W-6, uiSmallFace), label, ink)
	}
	if p.lastRow() == 0 {
		return
	}
	for _, b := range []struct {
		r       editor.Rect
		label   string
		enabled bool
	}{
		{p.up, "UP", p.first > 0}, {p.down, "DOWN", p.first < p.lastRow()},
	} {
		if b.enabled {
			drawTactileButton(screen, b.r, b.label, false, colorMap, true)
		} else {
			drawDisabledTactileButton(screen, b.r, b.label, true)
		}
	}
	label := editor.Rect{X: p.up.X + p.up.W, Y: p.up.Y, W: p.down.X - p.up.X - p.up.W, H: p.up.H}
	drawSmallTextCentered(screen, truncateTextToWidth(fmt.Sprintf("%d / %d", p.first+1, p.lastRow()+1), label.W-4, uiSmallFace), label, colorDim)
}
