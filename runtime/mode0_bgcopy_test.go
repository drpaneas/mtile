//go:build mtile_mode0 && mtile_mode0_bgcopy && !tinygo

package runtime

import (
	"bytes"
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestBGCopyCommitsOnlyCharactersAndPersists(t *testing.T) {
	if mode0LayerCount == 0 {
		t.Skip("requires a materialized background")
	}
	hw.ResetForTest()
	data := append(bytes.Repeat([]byte{11}, 64), bytes.Repeat([]byte{27}, 64)...)
	image := AssetImage{
		SheetW: 24, SheetH: 8, SpriteCols: 3, SpriteRows: 1, SpriteN: 3,
		MapW: 2, MapH: 1, SheetReadOnly: true,
		Sheet: data, SheetIndex: []uint16{0, 1, 2}, Map: []uint16{1, 1}, Flags: []byte{0, 7, 0},
	}
	ram := AssetMemory{
		SheetW: 24, SheetH: 8, SpriteCols: 3, SpriteRows: 1, SpriteN: 3,
		MapW: 2, MapH: 1, SheetReadOnly: true,
		Sheet: make([]byte, len(data)), SheetIndex: make([]uint16, 3), Map: make([]uint16, 2), Flags: make([]byte, 3),
	}
	var c Context
	if !c.Init(&image, &ram) {
		t.Fatal("could not initialize immutable sheet")
	}
	c.InitHardware()
	pixel := func(id int) byte { return byte(hw.ReadVRAM32(hw.VRAM + uintptr(id*64))) }
	begin := func() {
		c.BeginRenderFrame()
		c.Cls(0)
		c.Map(0, 0, 0, 0, 0, 0, 0)
	}
	begin()
	c.BGCopy(1, 2)
	if pixel(1) != 11 {
		t.Fatal("draw wrote to visible VRAM before presentation")
	}
	c.PresentRender()
	if pixel(1) != 27 || pixel(2) != 27 || c.RendererUploadStats().LastTileBytes != 64 ||
		c.cart.Map[0] != 1 || c.cart.Map[1] != 1 || c.cart.Flags[1] != 7 || !bytes.Equal(c.cart.Sheet, data) {
		t.Fatal("tile copy changed map/flags/source or failed to publish its pixels")
	}
	begin()
	c.BGCopy(1, 2)
	c.PresentRender()
	if pixel(1) != 27 || c.RendererUploadStats().LastTileBytes != 0 {
		t.Fatal("an identical request should retain the image without uploading")
	}
	begin()
	c.BGCopy(1, 0)
	c.PresentRender()
	if pixel(1) != 0 {
		t.Fatal("source zero did not clear the character")
	}
	begin()
	c.BGCopy(1, 1)
	c.PresentRender()
	if pixel(1) != 11 {
		t.Fatal("source equal to destination did not restore authored pixels")
	}
	c.resetRendererState()
	if c.mode0BGCopyN != 0 {
		t.Fatal("renderer rebind retained the previous scene's tile copies")
	}
}
