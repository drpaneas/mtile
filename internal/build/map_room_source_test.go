package build

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/transpiler"
)

func TestRoomSourcePreviewIsolation(t *testing.T) {
	dir := t.TempDir()
	const entry, header = "game.lua", "require(\"mtile_map_objects\")\n"
	overlay := map[string]string{entry: header}
	legacy, err := ResolveProjectSources(dir, entry, overlay)
	if err != nil || strings.Contains(legacy.Source, "mtile_room_at") || strings.Contains(legacy.Source, "mtile_preview_room") {
		t.Fatalf("unconfigured scene should retain its old module: %v", err)
	}
	if _, err := resolveRoomSources(dir, entry, overlay, 40); err == nil {
		t.Fatal("preview accepted missing layout")
	}
	const companion = `{"rooms":{"columns":2,"ids":[8,40],"playable":[40]},"objectKinds":[],"objects":[]}`
	path := filepath.Join(dir, assetsync.MapObjectsFilename)
	if err := os.WriteFile(path, []byte(companion), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := ResolveProjectSources(dir, entry, overlay)
	if err != nil {
		t.Fatal(err)
	}
	temp, err := resolveRoomSources(dir, entry, overlay, 40)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ResolveProjectSources(dir, entry, overlay)
	if err != nil || second.Source != first.Source || first.Source == temp.Source {
		t.Fatalf("room preview leaked into normal build: %v", err)
	}
	if !strings.Contains(first.Source, "function mtile_room_object_index(index)\nreturn 0\n") {
		t.Fatal("empty grid should resolve no placements")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != companion || overlay[entry] != header {
		t.Fatal("preview changed source inputs")
	}
	for _, id := range []int{8, 9} {
		if _, err := resolveRoomSources(dir, entry, overlay, id); err == nil {
			t.Errorf("accepted disabled or missing room %d", id)
		}
	}
	overlay[entry] = "function _update() end"
	if _, err := resolveRoomSources(dir, entry, overlay, 40); err == nil {
		t.Fatal("preview accepted scene without the generated module")
	}
}

// Exercise actual generated Mode 0 code across a screen edge, including
// nonconsecutive room IDs and placements interleaved in the original list.
func TestRoomSourceGroupingInMode0(t *testing.T) {
	dir := t.TempDir()
	file := assetsync.MapObjectsFile{
		Rooms:       &assetsync.MapRoomLayout{Columns: 2, IDs: []int{7, 40, 2, 91}, Playable: []int{40}},
		ObjectKinds: []string{"token"},
		Objects: []assetsync.MapObject{
			{Kind: "token", X: 245},
			{Kind: "token", X: 32},
			{Kind: "token", X: 239, Y: 159, Facing: 1, Warmup: 5},
			{Kind: "token", X: 12},
			{Kind: "token", X: 240, Y: 160},
		},
	}
	opts := transpiler.Options{
		Renderer: transpiler.RendererMode0, SheetW: 16, SheetH: 8, Sheet: make([]byte, 16*8),
		MapW: 60, MapH: 40, Map: make([]uint16, 60*40),
	}
	opts.Sheet[8], opts.Map[0] = 1, 1
	for _, tc := range []struct {
		x, preview, end int
		order           []int
	}{
		{239, 0, 3, []int{2, 3, 4, 1, 5}},
		{240, 40, 2, []int{2, 4, 1, 3, 5}},
	} {
		file.Objects[2].X = tc.x
		b, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, assetsync.MapObjectsFilename), b, 0600); err != nil {
			t.Fatal(err)
		}
		var game strings.Builder
		fmt.Fprintf(&game, `require("mtile_map_objects")
function _draw() cls(0) map() end
function probe()
  if mtile_preview_room ~= %d then return 1 end
  local kind, x, y, facing, warmup = mtile_map_object_at(3)
  if kind ~= 1 or x ~= %d or y ~= 159 or facing ~= 1 or warmup ~= 5 then return 2 end
  if mtile_room_object_index(0) ~= 0 or mtile_room_object_index(1.5) ~= 0 or mtile_room_object_index(6) ~= 0 then return 3 end
`, tc.preview, tc.x)
		for i, span := range []struct{ id, x, y, first, last int }{
			{7, 0, 0, 1, tc.end}, {40, 30, 0, tc.end + 1, 4}, {2, 0, 20, 1, 0}, {91, 30, 20, 5, 5}, {39, -1, -1, 1, 0},
		} {
			fmt.Fprintf(&game, `  local col,row,first,last = mtile_room_at(%d)
  if col ~= %d or row ~= %d or first ~= %d or last ~= %d then return %d end
`, span.id, span.x, span.y, span.first, span.last, 10+i)
		}
		for i, index := range tc.order {
			fmt.Fprintf(&game, "  if mtile_room_object_index(%d) ~= %d then return %d end\n", i+1, index, 20+i)
		}
		game.WriteString("  return 0\nend\n")
		bundle, err := resolveRoomSources(dir, "game.lua", map[string]string{"game.lua": game.String()}, tc.preview)
		if err != nil {
			t.Fatal(err)
		}
		generated, report, err := transpiler.TranspileWithReport("game.lua", bundle.Source, opts)
		if err != nil || report.HeapLinked || report.Selected != transpiler.RendererMode0 {
			t.Fatalf("x=%d: Mode 0 report: %+v (%v)", tc.x, report, err)
		}
		const harness = `package main
import (
	"testing"
	rt "github.com/drpaneas/mtile/runtime"
)
func TestLookup(t *testing.T) {
	var g Game
	var c rt.Context
	g.Init(&c)
	if got := g.__glu_call_probe(&c).Int(); got != 0 { t.Fatalf("room lookup check %d failed",got) }
}
`
		impl, probe := filepath.Join(dir, "game.go"), filepath.Join(dir, "probe_test.go")
		if err := os.WriteFile(impl, []byte(generated), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(probe, []byte(harness), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "test", "-tags", runtimeBuildTags(report), impl, probe)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("x=%d: %v\n%s", tc.x, err, out)
		}
	}
}
