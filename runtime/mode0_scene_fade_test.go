//go:build mtile_mode0 && mtile_scene_banks && mtile_mode0_darkness && mtile_mode0_scanline_window && !mtile_mode0_layers0 && !tinygo

package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestSceneBlackoutRespectsCommittedEffectAndWindowMasks(t *testing.T) {
	hw.ResetForTest()
	c := &Context{}
	c.InitHardware()
	t.Cleanup(c.initMode0Darkness)
	t.Cleanup(c.cancelMode0Window)
	for _, tc := range []struct {
		level, inside, outside int
		hidden                 bool
	}{
		{15, -1, -1, false},
		{16, -1, -1, true},
		{15, -1, -1, false},
		{16, 63, 31, false},
		{16, 31, 63, false},
		{16, 63, 47, true},
		{0, 63, 47, false},
	} {
		previous := c.FadedMode0Scene()
		c.BeginRenderFrame()
		c.Cls(3)
		c.PalRGB(3, 0x7fff)
		c.mode0MapSeen = 1
		c.mode0MapReady[0] = true
		if tc.inside >= 0 {
			c.WindowMask(tc.inside, tc.outside)
			c.WindowSpan(0, 0, 100)
		}
		c.ScreenDarkness(tc.level)
		if c.FadedMode0Scene() != previous {
			t.Fatal("a queued effect changed the visible state")
		}
		c.PresentRender()
		if c.FadedMode0Scene() != tc.hidden {
			t.Fatalf("bad handoff decision for %+v", tc)
		}
		if tc.hidden {
			if hw.ReadPaletteRAM16(0) != 0 || hw.DMA0OwnedBy(hw.DMA0ScanlineWindow) {
				t.Fatal("blackout retained backdrop or window DMA")
			}
		} else if hw.ReadPaletteRAM16(0) != 0x7fff || hw.GetReg16(hw.DISPCNT)&0x100 == 0 {
			t.Fatal("visible frame lost backdrop or layer")
		}
	}
}
