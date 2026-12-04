//go:build mtile_mode0 && mtile_mode0_darkness

package runtime

import "github.com/drpaneas/mtile/runtime/hw"

const (
	mode0DarknessCommitCycles = 64
	mode0DarkenAllTargets     = 0xff
)

type mode0Brightness struct{ level, control uint16 }

// One presenter owns the blend registers. A skipped presentation keeps
// the previously committed effect along with the rest of the old frame.
var mode0Blend struct{ next, shown mode0Brightness }

func (c *Context) initMode0Darkness() {
	mode0Blend.next, mode0Blend.shown = mode0Brightness{}, mode0Brightness{}
	hw.SetReg16(hw.BLDCNT, 0)
	hw.SetReg16(hw.BLDY, 0)
}

func (c *Context) beginMode0Darkness() {
	mode0Blend.next = mode0Brightness{}
}

func (c *Context) setMode0Brightness(level int, control uint16) {
	if c.mode0DrawActive {
		mode0Blend.next = mode0Brightness{level: uint16(max(0, min(16, level))), control: control}
	}
}

// ScreenDarkness darkens every visible target. The last brightness call in
// the draw selects the effect. A window retains its color effects bit.
func (c *Context) ScreenDarkness(level int) {
	c.setMode0Brightness(level, mode0DarkenAllTargets)
}

func (c *Context) presentMode0Darkness() {
	next := mode0Blend.next
	if next.level == 0 {
		next.control = 0
	}
	if next == mode0Blend.shown {
		return
	}
	mode0Blend.shown = next
	hw.SetReg16(hw.BLDY, next.level)
	hw.SetReg16(hw.BLDCNT, next.control)
}

func mode0AllDark() bool {
	return mode0Blend.shown.control == mode0DarkenAllTargets && mode0Blend.shown.level == 16
}
