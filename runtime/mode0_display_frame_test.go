//go:build mtile_mode0 && !tinygo

package runtime

import (
	"github.com/drpaneas/mtile/runtime/hw"
	"reflect"
	"testing"
)

func TestMode0DisplayClockCountsFullPhysicalDeadlineOnce(t *testing.T) {
	for _, elapsed := range []uint32{cyclesPerFrame - 1, cyclesPerFrame, 2 * cyclesPerFrame} {
		hw.ResetForTest()
		c := &Context{}
		c.BeginMode0DisplayFrame()
		hw.SetFrameCycleCounterForTest(20000)
		c.PrepareMode0DisplayPresent()
		c.accountPostPaceWork(3000, elapsed)
		if c.profileMisses != 0 {
			t.Fatal("post-pace work double-counted display deadline")
		}
		hw.SetFrameCycleCounterForTest(elapsed)
		c.EndMode0DisplayFrame()
		want := uint32(0)
		if elapsed >= cyclesPerFrame {
			want = 1
		}
		if c.profileFrames != 1 || c.profileMisses != want || c.lastFrameCycles != 23000 || c.maxFrameCycles != 23000 || c.mode0DisplayPace {
			t.Fatalf("elapsed=%d: %+v", elapsed, c.PerformanceStats())
		}
		if c.Stat(1) != cyclesToTickFraction(23000) {
			t.Fatal("stat includes deliberate wait or changed units")
		}
	}
}

func TestMode0DisplayClockRetainsIndependentCommitReservation(t *testing.T) {
	// This shell must not weaken the renderer's physical transfer bound.
	c := &Context{}
	c.BeginMode0DisplayFrame()
	if c.mode0RequiredCommitCycles() != mode0CommitReserve {
		t.Fatal("cold commit lost full reservation")
	}
	if presentWindowFits(161, mode0CommitReserve) || !presentWindowFits(160, mode0CommitReserve) {
		t.Fatal("late cold commit admitted")
	}
}

func TestMode0DisplayLateFullReservationRetainsHardwareAndPendingState(t *testing.T) {
	hw.ResetForTest()
	c := &Context{}
	c.InitHardware()
	c.BeginMode0DisplayFrame()
	c.BeginRenderFrame()
	c.Cls(3)
	c.paletteReady = true
	c.paletteDirty = true
	c.mode0ColdCycles = 1
	c.PrepareRender()
	// Host waits are inert, modeling a fresh-window wakeup delayed to line161.
	// Full reservation requires line160; refusal must precede all writes.
	hw.SetReg16(hw.DISPCNT, mode0Display)
	hw.SetVCountForTest(161)
	readHardware := func() []uint16 {
		out := make([]uint16, 0, (hw.VRAMBytes+hw.OAMBytes)/2+256)
		for _, region := range []struct {
			base   uintptr
			length int
		}{{hw.VRAM, hw.VRAMBytes}, {hw.OAM, hw.OAMBytes}} {
			for i := 0; i < region.length; i += 2 {
				out = append(out, hw.GetReg16(region.base+uintptr(i)))
			}
		}
		for i := 0; i < 256; i++ {
			out = append(out, hw.ReadPaletteRAM16(i))
		}
		return out
	}
	before := readHardware()
	c.PresentRender()
	after := readHardware()
	if !reflect.DeepEqual(before, after) || hw.GetReg16(hw.DISPCNT) != mode0Display {
		t.Fatal("late commit changed complete hardware image")
	}
	if c.frameSkips != 1 || !c.paletteDirty {
		t.Fatal("refusal lost pending palette or diagnostic")
	}
}
