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

func TestMapObjectRenderAndHide(t *testing.T) {
	preserveDisplayState(t)
	g := newTestGame(t, 16, 16, 12, 8)
	g.mapCam = editor.Camera{Zoom: 2}
	g.mapLayerVisible = [4]bool{}
	layout := mapLayout{Canvas: editor.Rect{X: 8, Y: 8, W: 40, H: 32}}
	pixels := make([][]int, 8)
	for row := range pixels {
		pixels[row] = make([]int, 8)
	}
	pixels[0][0] = 1 // clipped off the left side
	pixels[0][3] = 1
	g.model.ObjSheet = &assetsync.Spritesheet{Width: 8, Height: 8, Sprites: []assetsync.SpriteRecord{{Width: 8, Height: 8, Pixels: pixels}}}
	g.model.Poses.Poses = []assetsync.PoseRecord{{Name: "idle", Parts: []assetsync.PosePartRecord{{Tile: 0}}}}
	g.model.Map.Objects = []assetsync.MapObject{{Kind: "actor", Y: 5}}
	g.model.Map.ObjectPreviews = map[string]assetsync.MapObjectPreview{"actor": {Pose: "idle", OffsetX: -2, OffsetY: 1}}
	ink := color.RGBAModel.Convert(g.swatch(1)).(color.RGBA)
	onRenderBenchmarkFrame(func() {
		for _, s := range []int{1, 2} {
			editorDrawScale = float64(s)
			target := ebiten.NewImage(60*s, 48*s)
			defer target.Deallocate()
			frame := image.NewRGBA(target.Bounds())
			for _, hidden := range []bool{false, true, false} {
				target.Clear()
				g.mapObjectsHidden = hidden
				g.drawMapObjects(target, layout, -1)
				target.ReadPixels(frame.Pix)
				for y := range frame.Bounds().Dy() {
					for x := range frame.Bounds().Dx() {
						want := color.RGBA{}
						if !hidden && x/s >= 10 && x/s < 12 && y/s >= 20 && y/s < 22 {
							want = ink
						}
						if got := frame.RGBAAt(x, y); got != want {
							t.Errorf("scale %d hidden %t at (%d,%d) = %v, want %v", s, hidden, x, y, got, want)
							return
						}
					}
				}
			}
		}
	})
}
