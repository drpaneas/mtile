//go:build !mtile_mode0 && !mtile_tilecanvas

package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/audio"
	"github.com/drpaneas/mtile/runtime/hw"
)

func TestDisplayFrameCommitWindowReservesWholePaletteBeforeMutation(t *testing.T) {
	for _, test := range []struct {
		name                string
		line                uint16
		dirty, native, fits bool
	}{
		{"clean-late-fits", 225, false, false, true},
		{"clean-last-line-refused", 227, false, false, false},
		{"dirty-last-fitting-line", 217, true, false, true},
		{"dirty-one-line-too-late", 218, true, false, false},
		{"dirty-old-guard-admitted-torn-frame", 225, true, false, false},
		{"dirty-native-IRQ-fits", 203, true, true, true},
		{"dirty-native-IRQ-too-late", 204, true, true, false},
		{"visible-scan", 159, false, false, false},
		{"invalid-line", 228, false, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			hw.ResetForTest()
			var c Context
			c.InitHardware()
			c.Cls(1)
			if test.dirty {
				c.Pal(1, 2, 1)
			}
			if test.native {
				c.nativeAudio = &audio.Controller{}
			}
			page, palette := hw.GetReg16(hw.DISPCNT), hw.ReadPaletteRAM16(1)
			dirty := c.paletteDirty
			hw.SetVCountForTest(test.line)
			fit := c.CanPresentDisplayFrame()
			if fit != test.fits {
				t.Fatalf("fit=%t want %t, reserve %d", fit, test.fits, c.mode4RequiredDisplayCommitCycles())
			}
			if hw.GetReg16(hw.DISPCNT) != page || hw.ReadPaletteRAM16(1) != palette || c.paletteDirty != dirty {
				t.Fatal("window decision mutated presentation state")
			}
			if fit {
				c.PresentRender()
				if hw.GetReg16(hw.DISPCNT) == page {
					t.Fatal("accepted dirty page was not presented")
				}
			} else if c.FrameSkips() != 1 {
				t.Fatal("refused commit was not reported")
			}
		})
	}
}

func TestDisplayFrameCommitBudgetCoversOneBoundedNativeAudioIRQ(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		var c Context
		c.paletteReady, c.paletteDirty = true, dirty
		base := c.mode4RequiredDisplayCommitCycles()
		if base > audio.NativeServicePeriodCycles-audio.NativeServiceCycleBudget {
			t.Fatal("one-IRQ assumption does not cover the base commit")
		}
		c.nativeAudio = &audio.Controller{}
		if got := c.mode4RequiredDisplayCommitCycles(); got != base+audio.NativeServiceCycleBudget {
			t.Fatalf("native reserve=%d want %d", got, base+audio.NativeServiceCycleBudget)
		}
	}
	var cold Context
	hw.ResetForTest()
	hw.SetVCountForTest(160)
	if cold.CanPresentDisplayFrame() || cold.FrameSkips() != 1 {
		t.Fatal("unproven cold hardware commit was admitted")
	}
}
