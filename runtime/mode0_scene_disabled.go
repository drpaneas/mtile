//go:build !mtile_mode0 || !mtile_scene_banks

package runtime

type sceneBankState struct{} //nolint:unused // Empty counterpart of the linked scene bank.

const mode0SceneBanks = false

func (c *Context) FadedMode0Scene() bool                { return false }
func (c *Context) preparingMode0Scene() bool            { return false } //nolint:unused // Used by the tiled renderer.
func (c *Context) beginMode0SceneCut(*Mode0SceneAssets) {}               //nolint:unused // Used by Mode 0 without scene banks.
