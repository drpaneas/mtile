//go:build mtile_mode0 && mtile_mode0_scanline_window

package runtime

import "github.com/drpaneas/mtile/runtime/hw"

const (
	mode0WindowCommitCycles = 384
	mode0Window0DisplayBit  = 1 << 13
)

// The generated cartridge has one renderer. Draw writes only the back table
// while HBlank DMA reads the front table prepared by the last successful commit.
var mode0Window struct {
	rows            [2][hw.ScreenHeight + 1]uint16
	front           uint8
	requested       bool
	inside, outside uint16
}

func (c *Context) initMode0Window() { hw.InitScanlineWindow() }

func (c *Context) beginMode0Window() { mode0Window.requested = false }

func (c *Context) cancelMode0Window() { hw.StopScanlineWindow() }

// WindowMask resets the window for the current draw. Bits 0 through 3 select
// materialized BGs, bit 4 selects OBJ, and bit 5 selects color effects.
func (c *Context) WindowMask(inside, outside int) {
	if !c.mode0DrawActive {
		return
	}
	mode0Window.requested = inside >= 0 && inside <= 63 && outside >= 0 && outside <= 63
	if mode0Window.requested {
		mode0Window.inside, mode0Window.outside = uint16(inside), uint16(outside)
		clear(mode0Window.rows[mode0Window.front^1][:])
	}
}

// WindowSpan describes the actual screen row with GBA half-open endpoints.
// Leaving a row untouched makes it empty. Equal endpoints are also empty.
func (c *Context) WindowSpan(y, left, right int) {
	if !c.mode0DrawActive || !mode0Window.requested || uint(y) >= hw.ScreenHeight || uint(left) > 255 || uint(right) > 255 {
		return
	}
	mode0Window.rows[mode0Window.front^1][y] = uint16(left<<8 | right)
}

func (c *Context) presentMode0Window() uint16 {
	if !mode0Window.requested {
		c.cancelMode0Window()
		return 0
	}
	back := mode0Window.front ^ 1
	if !hw.PresentScanlineWindow(&mode0Window.rows[back], mode0Window.inside, mode0Window.outside) {
		return 0
	}
	mode0Window.front = back
	return mode0Window0DisplayBit
}

func mode0WindowAllowsDarkness() bool {
	return !mode0Window.requested || mode0Window.inside&mode0Window.outside&32 != 0
}
