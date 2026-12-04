//go:build mtile_mode0 && (!mtile_mode0_text || !mtile_mode0_obj)

package runtime

type mode0TextState struct{}

func (scene *Mode0SceneAssets) validTextAtlas() bool {
	return len(scene.TextKeys) == 0 && len(scene.TextTiles) == 0
}

func (c *Context) StageMode0SceneText(scene *Mode0SceneAssets)  {}
func (c *Context) bindMode0SceneText(scene *Mode0SceneAssets)   {}
func (c *Context) uploadMode0SceneText(scene *Mode0SceneAssets) {}

func (c *Context) mode0TextObjectTileReserved(id int) bool            { return false }
func (c *Context) mode0TextObjectWindowReserved(base, count int) bool { return false }
func (c *Context) beginMode0Text()                                    {}
func (c *Context) presentMode0Text() uint32                           { return 0 }
func (c *Context) hardwarePrint(s, x, y, color Value) (int, bool) {
	return 0, false
}
func (c *Context) hardwarePrintStatic(s, x, y, color Value) (int, bool) {
	return 0, false
}

func (c *Context) prepareMode0Text() {}
