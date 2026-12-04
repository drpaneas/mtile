//go:build mtile_mode0 && mtile_mode0_darkness && !tinygo

package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestDarknessCommitsAfterDrawAndClearsWhenOmitted(t *testing.T) {
	c := &Context{}
	c.initMode0Darkness()
	t.Cleanup(c.initMode0Darkness)
	c.BeginRenderFrame()
	c.ScreenDarkness(32)
	if hw.GetReg16(hw.BLDCNT) != 0 {
		t.Fatal("draw changed the visible blend register before presentation")
	}
	c.presentMode0Darkness()
	if got := hw.GetReg16(hw.BLDCNT); got != mode0DarkenAllTargets {
		t.Fatalf("blend mode = %x", got)
	}
	if got := hw.GetReg16(hw.BLDY); got != 16 {
		t.Fatalf("darkness = %d, want clamped 16", got)
	}
	c.BeginRenderFrame()
	c.presentMode0Darkness()
	if hw.GetReg16(hw.BLDCNT) != 0 || hw.GetReg16(hw.BLDY) != 0 {
		t.Fatal("omitted darkness did not restore the original image")
	}
}
