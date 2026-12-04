//go:build mtile_mode0 && mtile_scene_banks && !tinygo

package runtime

import "testing"

// sceneMapPoolFixture mirrors the generated scene shell: one cartridge-wide
// chunk pool installed before any scene is validated or bound, and per-scene
// images that carry only their chunk index.
func sceneMapPoolFixture(t *testing.T, width, height int, fill func(x, y int) uint16) (*Context, *Mode0SceneAssets, *AssetMemory, []uint16) {
	t.Helper()
	const spriteN = 8
	cells := make([]uint16, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			cells[y*width+x] = fill(x, y) % spriteN
		}
	}
	pool, index := poolStreamedMap(cells, width, height, 1)
	image := &AssetImage{
		SheetW: spriteN * 8, SheetH: 8, SpriteCols: spriteN, SpriteRows: 1, SpriteN: spriteN,
		MapW: width, MapH: height, MapLayers: 1, MapPlaneMask: 1,
		MapStreaming: true, SheetReadOnly: true,
		Sheet:         make([]byte, spriteN*64),
		SheetIndex:    make([]uint16, spriteN),
		Flags:         make([]byte, spriteN),
		MapChunkIndex: index,
	}
	var palette [256]uint16
	scene := &Mode0SceneAssets{Image: image, Font: DefaultFont(), Palette: &palette}
	memory := &AssetMemory{
		Map: make([]uint16, MapCacheCells), MapChunks: make([]MapChunk, MapCacheSlots),
		MapEdits: make([]MapEdit, MapEditCapacity), Sheet: make([]byte, spriteN*64),
	}
	c := new(Context)
	if c.ValidateMode0Scene(scene, memory, make([]byte, spriteN), nil) {
		t.Fatal("pooled scene validated before its chunk pool was installed")
	}
	c.BindMode0MapPool(pool)
	if !c.ValidateMode0Scene(scene, memory, make([]byte, spriteN), nil) {
		t.Fatal("pooled scene was rejected with its chunk pool installed")
	}
	return c, scene, memory, cells
}

func TestMode0SceneMapPoolSurvivesSceneBinding(t *testing.T) {
	const width, height = 70, 45
	fill := func(x, y int) uint16 { return uint16(x/MapChunkWidth + 2*(y/MapChunkHeight)) }
	c, scene, memory, cells := sceneMapPoolFixture(t, width, height, fill)
	flags, poses := make([]byte, scene.Image.SpriteN), []uint32(nil)
	c.BindMode0Scene(scene, memory, flags, poses)
	if len(c.mapChunkIndex) == 0 || len(c.mapPool) == 0 {
		t.Fatal("binding a scene dropped its pooled map storage")
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if got := c.Mget(x, y); got != cells[y*width+x] {
				t.Fatalf("mget(%d,%d) = %d, want %d", x, y, got, cells[y*width+x])
			}
		}
	}
	// A scene transition clears the sparse overlay but keeps the shared pool.
	c.Mset(33, 33, 7)
	if got := c.Mget(33, 33); got != 7 {
		t.Fatalf("edited pooled cell = %d, want 7", got)
	}
	c.BindMode0Scene(scene, memory, flags, poses)
	if c.mapEditCount != 0 {
		t.Fatalf("scene transition kept %d edits", c.mapEditCount)
	}
	if got := c.Mget(33, 33); got != cells[33*width+33] {
		t.Fatalf("rebound scene cell = %d, want the authored %d", got, cells[33*width+33])
	}
	if len(c.mapPool) == 0 {
		t.Fatal("scene transition released the cartridge-wide chunk pool")
	}
}

func TestMode0SceneOverlayResetAcrossDifferentBacking(t *testing.T) {
	c, scene, first, _ := sceneMapPoolFixture(t, 64, 32, func(x, _ int) uint16 { return uint16(x % 7) })
	flags := make([]byte, scene.Image.SpriteN)
	other := *first
	other.MapEdits = make([]MapEdit, MapEditCapacity)
	c.BindMode0Scene(scene, first, flags, nil)
	c.Mset(31, 31, 7)
	c.BindMode0Scene(scene, &other, flags, nil)
	// The current count is zero, but the previous backing still has a write.
	c.BindMode0Scene(scene, first, flags, nil)
	for _, edit := range first.MapEdits {
		if edit.Used != 0 {
			t.Fatal("restoring a different overlay retained a stale edit")
		}
	}
	c.BindMode0Scene(scene, first, flags, nil)
	if got := c.Mget(31, 31); got != 31%7 {
		t.Fatalf("clean re-entry read %d from the last cell of the first chunk", got)
	}
}
