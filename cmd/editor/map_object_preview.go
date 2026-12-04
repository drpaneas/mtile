package main

import (
	"image"
	"math"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/hajimehoshi/ebiten/v2"
)

// Cache by pose, never by placement. Sheet, palette and pose edits clear
// the cache along with the sprite and animation previews.
type mapObjectArt struct {
	id     int
	bounds editor.Rect // relative to the pspr origin, before the kind offset
	image  *ebiten.Image
}

func (g *Game) objectArt(name string) *mapObjectArt {
	if art, ok := g.mapPoseCache[name]; ok {
		return art
	}
	if g.mapPoseCache == nil {
		g.mapPoseCache = make(map[string]*mapObjectArt)
	}
	sheet := g.model.ObjSheet
	if sheet == nil {
		sheet = &g.model.Sheet
	}
	for id, pose := range g.authoredPoses() {
		if name == "" || pose.Name != name {
			continue
		}
		x, y, w, h := editor.PosePixelBounds(*sheet, pose)
		if w <= 0 || h <= 0 {
			break
		}
		art := &mapObjectArt{id: id, bounds: editor.Rect{X: x, Y: y, W: w, H: h}}
		g.mapPoseCache[name] = art
		return art
	}
	g.mapPoseCache[name] = nil
	return nil
}

func (g *Game) objectImage(art *mapObjectArt) *ebiten.Image {
	if art.image == nil {
		preview := g.posePreview(art.id)
		img := image.NewRGBA(image.Rect(0, 0, preview.Width, preview.Height))
		for i, ink := range preview.Pixels {
			if !isEraserIndex(ink) {
				img.Set(i%preview.Width, i/preview.Width, g.swatch(ink))
			}
		}
		art.image = ebiten.NewImageFromImage(img)
	}
	return art.image
}

func (g *Game) displayMapObject(index int) assetsync.MapObject {
	o := g.model.Map.Objects[index]
	if g.mapObjectDragging && index == g.mapObjectSelected {
		o.X, o.Y = g.mapObjectPreviewX, g.mapObjectPreviewY
	}
	return o
}

func (g *Game) objectPose(o assetsync.MapObject) *mapObjectArt {
	p := g.model.Map.ObjectPreviews[o.Kind]
	name := p.Pose
	switch {
	case o.Facing == 1 && p.RightPose != "":
		name = p.RightPose
	case o.Facing == -1 && p.LeftPose != "":
		name = p.LeftPose
	case name == "":
		name = o.Kind
	}
	return g.objectArt(name)
}

// Drawing and picking share the same rectangle, including pixel offsets
// and negative pose-part origins. The authored anchor never changes.
func (g *Game) objectFootprint(o assetsync.MapObject, layout mapLayout) (*mapObjectArt, editor.Rect) {
	art := g.objectPose(o)
	if art == nil {
		x, y := g.mapObjectScreenPosition(o, layout)
		return nil, editor.Rect{X: x - 7, Y: y - 7, W: 15, H: 15}
	}
	p := g.model.Map.ObjectPreviews[o.Kind]
	x, y := o.X+p.OffsetX+art.bounds.X, o.Y+p.OffsetY+art.bounds.Y
	sx, sy := g.mapObjectPixelScreenPosition(x, y, layout)
	ex, ey := g.mapObjectPixelScreenPosition(x+art.bounds.W, y+art.bounds.H, layout)
	return art, editor.Rect{X: sx, Y: sy, W: max(1, ex-sx), H: max(1, ey-sy)}
}

func (g *Game) mapObjectAt(mx, my int, layout mapLayout) int {
	if g.mapObjectsHidden || !rectContains(layout.Canvas, mx, my) {
		return -1
	}
	// Prefer the topmost visible picture over an adjacent marker's
	// generous pick radius. Include the anchor when art is offset.
	best, distance := -1, math.MaxInt
	for i := len(g.model.Map.Objects) - 1; i >= 0; i-- {
		o := g.displayMapObject(i)
		art, r := g.objectFootprint(o, layout)
		if art != nil && rectContains(r, mx, my) {
			return i
		}
		x, y := g.mapObjectScreenPosition(o, layout)
		dx, dy := mx-x, my-y
		radius := 4
		if art == nil {
			radius = max(8, int(g.mapCam.TileSize()))
		}
		if dx >= -radius && dx <= radius && dy >= -radius && dy <= radius && dx*dx+dy*dy < distance {
			best, distance = i, dx*dx+dy*dy
		}
	}
	return best
}

func drawObjectImage(screen, img *ebiten.Image, r editor.Rect, alpha float32) {
	s, b := editorDrawScale, img.Bounds()
	var op ebiten.DrawImageOptions
	op.GeoM.Scale(float64(r.W)*s/float64(b.Dx()), float64(r.H)*s/float64(b.Dy()))
	op.GeoM.Translate(float64(r.X)*s, float64(r.Y)*s)
	op.ColorScale.ScaleAlpha(alpha)
	screen.DrawImage(img, &op)
}

func drawObjectMarker(screen *ebiten.Image, x, y int, alpha float32) {
	clr := rgba(colorMap, uint8(255*alpha))
	strokeRect(screen, editor.Rect{X: x - 7, Y: y - 7, W: 15, H: 15}, clr)
	drawLine(screen, x-4, y, x+4, y, clr)
	drawLine(screen, x, y-4, x, y+4, clr)
}

func (g *Game) drawObjectGhost(screen *ebiten.Image, l mapLayout, o assetsync.MapObject) {
	x, y := g.mapObjectScreenPosition(o, l)
	if art, r := g.objectFootprint(o, l); art != nil {
		drawObjectImage(screen, g.objectImage(art), r, 0.55)
		drawLine(screen, x-3, y, x+3, y, colorMap)
		drawLine(screen, x, y-3, x, y+3, colorMap)
	} else {
		drawObjectMarker(screen, x, y, 0.55)
	}
}

func mapCanvasImage(screen *ebiten.Image, c editor.Rect) *ebiten.Image {
	s := editorDrawScale
	return screen.SubImage(image.Rect(
		int(math.Floor(float64(c.X)*s)), int(math.Floor(float64(c.Y)*s)),
		int(math.Ceil(float64(c.X+c.W)*s)), int(math.Ceil(float64(c.Y+c.H)*s)),
	)).(*ebiten.Image)
}

func (g *Game) drawMapObjects(screen *ebiten.Image, layout mapLayout, hover int) {
	if screen == nil || g.mapObjectsHidden || len(g.model.Map.Objects) == 0 && !g.mapObjects {
		return
	}
	c := layout.Canvas
	screen = mapCanvasImage(screen, c)
	for i := range g.model.Map.Objects {
		o := g.displayMapObject(i)
		art, r := g.objectFootprint(o, layout)
		if _, ok := intersectEditorRects(r, c); !ok {
			continue
		}
		if art != nil {
			drawObjectImage(screen, g.objectImage(art), r, 1)
		} else {
			x, y := g.mapObjectScreenPosition(o, layout)
			drawObjectMarker(screen, x, y, 1)
			if g.mapCam.TileSize() >= 12 {
				drawSmallText(screen, truncateTextToWidth(o.Kind, 150, uiSmallFace), x+10, y-uiSmallTextHeight/2, colorMap)
			}
		}
	}
	if !g.mapObjects {
		return
	}
	mx, my := editorCursorPosition()
	if o, ok := g.objectToPlace(layout, mx, my, hover); ok {
		g.drawObjectGhost(screen, layout, o)
	}
	for _, i := range [2]int{hover, g.mapObjectSelected} {
		if i < 0 || i >= len(g.model.Map.Objects) {
			continue
		}
		o := g.displayMapObject(i)
		_, r := g.objectFootprint(o, layout)
		clr := colorMap
		if i == g.mapObjectSelected {
			clr = colorHighlight
		}
		strokeRect(screen, r, clr)
		x, y := g.mapObjectScreenPosition(o, layout)
		drawLine(screen, x-3, y, x+3, y, clr)
		drawLine(screen, x, y-3, x, y+3, clr)
	}
}
