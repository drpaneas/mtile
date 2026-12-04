package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestPaletteHas256EntriesAndSeparateLayers(t *testing.T) {
	requireSoftwareFramebuffer(t)
	hw.ResetForTest()
	var c Context
	var colors [256]uint16
	colors[7] = 0x1234
	colors[200] = 0x5678
	c.LoadPalette(&colors)
	c.Pal(1, 200, 0)
	c.Pal(1, 7, 1)
	c.PaltColor(200, true)
	c.ApplyDisplayPalette()
	if got := c.PaletteEntry(200); got != 0x5678 {
		t.Fatalf("palette[200] = %#x, want %#x", got, uint16(0x5678))
	}
	if got := hw.ReadPaletteRAM16(1); got != 0x1234 {
		t.Fatalf("display remap palette[1] = %#x, want %#x", got, uint16(0x1234))
	}
	if !c.transp[200] || !c.transp[0] {
		// PaltColor(200,true) is independent; color 0 remains transparent by
		// default.
		t.Fatal("unexpected transparency state")
	}
}

func TestDefaultPaletteUsesFullAuroraTable(t *testing.T) {
	var c Context
	if got := c.PaletteEntry(0); got != 0 {
		t.Fatalf("aurora[0] = %#x, want 0", got)
	}
	if got := c.PaletteEntry(1); got != 0x0842 {
		t.Fatalf("aurora[1] = %#x, want %#x", got, uint16(0x0842))
	}
	if c.PaletteEntry(16) == c.PaletteEntry(0) {
		t.Fatal("aurora index 16 aliased color 0; the default table must occupy all 256 slots")
	}
	if c.PaletteEntry(255) == c.PaletteEntry(0) {
		t.Fatal("aurora index 255 aliased color 0; the default table must occupy all 256 slots")
	}
}

func TestPaletteResetRestoresDefaultTransparency(t *testing.T) {
	var c Context
	c.PaltColor(0, false)
	c.PaltColor(9, true)
	c.PalReset()
	if !c.transp[0] || c.transp[9] {
		t.Fatal("PalReset did not restore only color 0 transparency")
	}
	if c.drawPal[17] != 17 || c.displayPal[17] != 17 {
		t.Fatal("PalReset did not restore identity remaps")
	}
}

func TestPaletteShadeComposesAfterRemapAndKeepsSource(t *testing.T) {
	requireSoftwareFramebuffer(t)
	hw.ResetForTest()
	var c Context
	var colors [256]uint16
	colors[8] = 31 | 3<<5 | 20<<10
	c.LoadPalette(&colors)
	c.Pal(4, 8, 1)
	c.PaltColor(4, true)
	c.PalShade(-4)
	c.ApplyDisplayPalette()
	if got := hw.ReadPaletteRAM16(4); got != 27|16<<10 {
		t.Fatalf("shaded RGB555 color = %#x", got)
	}
	c.PalShade(-4)
	if c.paletteDirty || !c.transp[4] || c.PaletteEntry(8) != colors[8] {
		t.Fatal("same shade dirtied the palette or changed a source identity")
	}
	c.PalShade(40)
	c.ApplyDisplayPalette()
	if got := hw.ReadPaletteRAM16(4); got != 32767 {
		t.Fatalf("positive saturation = %#x", got)
	}
	c.PalShade(0)
	c.ApplyDisplayPalette()
	if got := hw.ReadPaletteRAM16(4); got != colors[8] {
		t.Fatalf("reset color = %#x, want %#x", got, colors[8])
	}
}

func TestPaletteRGBUpdatesDisplayAliasesOnlyForThatSlot(t *testing.T) {
	requireSoftwareFramebuffer(t)
	hw.ResetForTest()
	var c Context
	var colors [256]uint16
	colors[8], colors[9] = 31, 31<<5
	c.LoadPalette(&colors)
	c.Pal(4, 8, 1)
	c.PaltColor(4, true)
	c.PalRGB(8, 31<<10)
	c.PalRGB(9, 32768)
	c.ApplyDisplayPalette()
	if hw.ReadPaletteRAM16(4) != 31<<10 || hw.ReadPaletteRAM16(8) != 31<<10 ||
		hw.ReadPaletteRAM16(9) != 31<<5 || !c.transp[4] {
		t.Fatal("palette slot replacement changed a neighboring color or transparency")
	}
}

func TestPaltResetRestoresOnlyColorZero(t *testing.T) {
	t.Parallel()
	var c Context
	c.PaltColor(0, false)
	c.PaltColor(4, true)
	c.PaltReset()
	if !c.transp[0] || c.transp[4] {
		t.Fatal("PaltReset did not restore only color 0 transparency")
	}
}

func TestPalLayerResetAndRejectedLayer(t *testing.T) {
	t.Parallel()
	var c Context
	c.Pal(3, 9, 0)
	c.Pal(4, 10, 1)
	c.Pal(5, 11, 2)
	if c.drawPal[3] != 9 {
		t.Fatal("valid draw remap was rejected")
	}
	if c.drawPal[5] != 5 {
		t.Fatal("pal layer 2 was not rejected")
	}
	if c.displayPal[4] != 10 {
		t.Fatal("valid display remap was rejected")
	}
	c.PalLayerReset(2)
	if c.drawPal[3] != 9 || c.displayPal[4] != 10 {
		t.Fatal("PalLayerReset(2) mutated a valid layer")
	}
	c.PalLayerReset(0)
	if c.drawPal[3] != 3 {
		t.Fatal("PalLayerReset(0) did not restore draw identity")
	}
	if c.displayPal[4] != 10 {
		t.Fatal("PalLayerReset(0) reset the display layer")
	}
	c.PalLayerReset(1)
	if c.displayPal[4] != 4 {
		t.Fatal("PalLayerReset(1) did not restore display identity")
	}
}
