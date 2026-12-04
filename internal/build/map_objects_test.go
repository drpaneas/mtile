package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/transpiler"
)

func TestResolveProjectMapObjectsFromOverlay(t *testing.T) {
	dir := t.TempDir()
	entry := "src/game.lua"
	companion := filepath.Join(dir, "map-objects.json")
	overlay := map[string]string{entry: "function _update() end\n"}
	if err := os.WriteFile(companion, []byte("broken JSON"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveProjectSources(dir, entry, overlay); err != nil {
		t.Fatalf("unreferenced companion blocked Lua resolution: %v", err)
	}
	overlay[entry] = "require(\"mtile_map_objects\")\nfunction _update() end\n"
	if _, err := ResolveProjectSources(dir, entry, overlay); err == nil {
		t.Fatal("required malformed companion was accepted")
	}
	if err := os.WriteFile(companion, []byte(`{"objectKinds":["goomba"],"objects":[{"kind":"goomba","x":224,"y":400,"facing":-1,"warmup":23}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle, err := ResolveProjectSources(dir, entry, overlay)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"mtile_map_object_count = 1", "mtile_map_object_kind_goomba = 1", "return 1,224,400,-1,23"} {
		if !strings.Contains(bundle.Source, line+"\n") {
			t.Errorf("generated module is missing %s", line)
		}
	}
	if _, err := analyzeResolvedSources(bundle); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(companion, []byte(`{"objectKinds":["goomba"],"objects":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle, err = ResolveProjectSources(dir, entry, overlay)
	if err != nil || !strings.Contains(bundle.Source, "mtile_map_object_count = 0\n") {
		t.Fatalf("configured empty module: %s (%v)", bundle.Source, err)
	}
}

func TestMapObjectPreviewsLeaveGameSourceUnchanged(t *testing.T) {
	data := assetsync.MapObjectsFile{
		ObjectKinds: []string{"hero"},
		Objects:     []assetsync.MapObject{{Kind: "hero", X: 8, Y: 10, Facing: 1}},
	}
	want := mapObjectsLua(data)
	data.ObjectPreviews = map[string]assetsync.MapObjectPreview{
		"hero": {Pose: "idle", RightPose: "stride", OffsetX: 2, OffsetY: -2},
	}
	if got := mapObjectsLua(data); got != want {
		t.Fatalf("preview changed game source: %s", got)
	}
}

func TestMapObjectLookupIsHeaplessInMode0(t *testing.T) {
	opts := transpiler.Options{
		Renderer: transpiler.RendererMode0,
		SheetW:   16, SheetH: 8, Sheet: make([]byte, 16*8), MapW: 256, MapH: 128, Map: make([]uint16, 256*128),
	}
	for i := 8; i < 16; i++ {
		opts.Sheet[i] = 3
	}
	opts.Map[0] = 1
	const game = `
function _draw()
 cls(0)
 map(0,0,0,0,0,31,21)
end
function _update()
 for i=1,mtile_map_object_count do
  local kind,x,y,facing,warmup = mtile_map_object_at(i)
  if kind == mtile_map_object_kind_goomba then
   spawn_x = x + y + facing + warmup
  end
 end
end
`
	data := assetsync.MapObjectsFile{ObjectKinds: []string{"goomba"}}
	for _, n := range []int{0, 3} {
		data.Objects = make([]assetsync.MapObject, n)
		for i := range data.Objects {
			data.Objects[i] = assetsync.MapObject{Kind: "goomba", X: i*16 + 224, Y: 400, Facing: -1, Warmup: 23}
		}
		_, report, err := transpiler.TranspileWithReport("game.lua", mapObjectsLua(data)+game, opts)
		if err != nil || report.HeapLinked {
			t.Fatalf("%d records: heap linked=%t, %v", n, report.HeapLinked, err)
		}
	}
}
