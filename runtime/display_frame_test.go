//go:build !mtile_mode0 && !mtile_tilecanvas

package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestDisplayFrameBudgetAndVisibleScanGuard(t *testing.T) {
	for _, test := range []struct {
		name   string
		line   uint16
		cycles uint32
		miss   bool
	}{
		{"fits", 160, 43000, false},
		{"last-vblank-cycle", 227, 83775, false},
		{"entire-vblank-consumed", 160, 83776, true},
		{"ran-into-visible-scan", 0, 43000, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			hw.ResetForTest()
			var c Context
			c.InitHardware()
			c.BeginDisplayFrame()
			c.Cls(1)
			hw.SetVCountForTest(test.line)
			hw.SetFrameCycleCounterForTest(test.cycles)
			before := hw.GetReg16(hw.DISPCNT)
			if c.BlitToHiddenPage() {
				c.PresentRender()
			}
			c.EndDisplayFrame()
			stats := c.PerformanceStats()
			if stats.Frames != 1 || stats.LastFrame != test.cycles || (stats.MissedFrames == 1) != test.miss {
				t.Fatalf("stats=%+v", stats)
			}
			if test.line < 160 && (hw.GetReg16(hw.DISPCNT) != before || stats.DiagnosticSkips != 1) {
				t.Fatalf("overrun presented during visible scan: %+v", stats)
			}
			if c.Stat(1) != cyclesToTickFraction(test.cycles) {
				t.Fatal("display clock changed established stat CPU units")
			}
		})
	}
}
