//go:build mtile_mode0 && !mtile_mode0_darkness

package runtime

const mode0DarknessCommitCycles = 0

func (c *Context) initMode0Darkness()    {}
func (c *Context) beginMode0Darkness()   {}
func (c *Context) presentMode0Darkness() {}

func mode0AllDark() bool { return false }
