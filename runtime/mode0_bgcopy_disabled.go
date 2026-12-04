//go:build mtile_mode0 && !mtile_mode0_bgcopy

package runtime

type mode0BGCopyState struct{}

func (c *Context) mode0BGCopyCycles() uint32    { return 0 }
func (c *Context) presentMode0BGCopies() uint32 { return 0 }
