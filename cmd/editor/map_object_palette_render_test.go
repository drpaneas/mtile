//go:build mtile_editor_bench

package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/hajimehoshi/ebiten/v2"
)

// A single non-transparent pixel exposes wrong offsets, scaling, opacity
// or artwork when the same pose appears on the map and in a palette card.
func TestObjectPaletteAndGhostRender(t *testing.T) {
	preserveDisplayState(t)
	g := newTestGame(t, 16, 16, 30, 20)
	g.model.Map.ObjectKinds = []string{"actor", "unknown"}
	g.model.Map.ObjectPreviews = map[string]assetsync.MapObjectPreview{"actor": {RightPose: "turn", OffsetX: 2, OffsetY: -2}}
	pixels := make([][]int, 8)
	for i := range pixels {
		pixels[i] = make([]int, 8)
	}
	pixels[2][5] = 1
	g.model.ObjSheet = &assetsync.Spritesheet{Width: 8, Height: 8, Sprites: []assetsync.SpriteRecord{{Width: 8, Height: 8, Pixels: pixels}}}
	g.model.Poses.Poses = []assetsync.PoseRecord{{Name: "turn", Parts: []assetsync.PosePartRecord{{Tile: 0}}}}
	g.toggleMapObjectsTool()
	g.mapCam = editor.Camera{Zoom: 2}
	g.mapObjectFacing = 1
	l := g.mapEditingLayout(minimumScreenWidth, minimumScreenHeight)
	mx, my := g.mapObjectPixelScreenPosition(23, 23, l)
	o, ok := g.objectToPlace(l, mx, my, -1)
	if !ok || o.X != 16 || o.Y != 16 {
		t.Fatal("incorrect preview anchor")
	}
	ink := color.RGBAModel.Convert(g.swatch(1)).(color.RGBA)
	onRenderBenchmarkFrame(func() {
		for _, s := range []int{1, 2} {
			editorDrawScale = float64(s)
			target := ebiten.NewImage(minimumScreenWidth*s, minimumScreenHeight*s)
			defer target.Deallocate()
			g.drawObjectPalette(target, l)
			g.drawObjectGhost(target, l, o)
			frame := image.NewRGBA(target.Bounds())
			target.ReadPixels(frame.Pix)
			c := g.objectPalette(l).card(0)
			x, y := c.X+(c.W-48)/2+5*6, c.Y+4+2*6
			if got := frame.RGBAAt(x*s, y*s); got != ink {
				t.Errorf("%dx thumbnail = %v, want %v", s, got, ink)
			}
			x, y = g.mapObjectPixelScreenPosition(16+2+5, 16-2+2, l)
			if a := frame.RGBAAt(x*s, y*s).A; a < 139 || a > 141 || frame.RGBAAt((x-1)*s, y*s).A != 0 {
				t.Errorf("%dx incorrect ghost offset or opacity (%d/255)", s, a)
			}
		}
	})
}
