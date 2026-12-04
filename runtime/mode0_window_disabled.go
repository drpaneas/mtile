//go:build !mtile_mode0 || !mtile_mode0_scanline_window

//nolint:unused // The non-windowed Mode 0 build uses these stubs.
package runtime

const mode0WindowCommitCycles = 0

func (c *Context) initMode0Window()               {}
func (c *Context) beginMode0Window()              {}
func (c *Context) cancelMode0Window()             {}
func (c *Context) presentMode0Window() uint16     { return 0 }
func (c *Context) WindowMask(inside, outside int) {}
func (c *Context) WindowSpan(y, left, right int)  {}

func mode0WindowAllowsDarkness() bool { return true }
