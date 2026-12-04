package transpiler

import (
	"fmt"
	"go/format"
	"strings"
	"testing"
)

const bankSceneLua = `function _draw()
 cls(0)
 map(0,0,0,0,0,31,21)
end`

func sceneBankOptions() Options {
	sheet := make([]byte, 16*8)
	for i := 8; i < 16; i++ {
		sheet[i] = 3
	}
	cells := make([]uint16, 256*128)
	cells[0] = 1
	return Options{Mode0SceneBank: true, Renderer: RendererMode0, PackageName: "bank0", FrameClock: "display",
		SheetW: 16, SheetH: 8, Sheet: sheet, MapW: 256, MapH: 128, Map: cells}
}

func TestSceneBankFlagStorage(t *testing.T) {
	for _, tc := range []struct {
		name, lua string
		readOnly  bool
	}{
		{"unused", "", true},
		{"reader", "function _update() if fget(1,3) then return end end", true},
		{"byte writer", "fset(1,3)", false},
		{"bit writer", `function touch()
  if fget(1) == 0 then fset(1,3,true) end
end
function _update() touch() end`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, report, err := TranspileWithReport("bank.lua", tc.lua+"\n"+bankSceneLua, sceneBankOptions())
			if err != nil {
				t.Fatal(err)
			}
			if report.SceneFlagsReadOnly != tc.readOnly || !strings.Contains(code, fmt.Sprintf("FlagsReadOnly: %t", tc.readOnly)) {
				t.Fatalf("expected read-only=%t in both scene assets and link report", tc.readOnly)
			}
		})
	}
}

func TestSceneBankEmitsIndependentAssetsAndNoWorkingRAM(t *testing.T) {
	goCode, report, err := TranspileWithReport("bank.lua", bankSceneLua, sceneBankOptions())
	if err != nil {
		t.Fatal(err)
	}
	if report.SceneSpriteCount != 2 || report.ScenePoseStageWords != 0 || !report.MapStreaming {
		t.Fatalf("incorrect scene allocations: %+v", report)
	}
	if _, err := format.Source([]byte(goCode)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package bank0", "var paletteROM = [256]uint16", "var sceneBackgroundROM = [32]uint32", "0x03030303", "var Assets = rt.Mode0SceneAssets{", "*g = Game{}"} {
		if !strings.Contains(goCode, want) {
			t.Errorf("generated bank is missing %q", want)
		}
	}
	for _, absent := range []string{"func main()", "var ctx rt.Context", "var mapRAM", "var poseOBJStageRAM", "var sheetRAM"} {
		if strings.Contains(goCode, absent) {
			t.Errorf("generated bank retains cartridge working state %q", absent)
		}
	}
}

func TestSceneBankRejectsUnprovenAssetPaths(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Options)
		code   string
	}{
		{"auto", func(o *Options) { o.Renderer = RendererAuto }, "M0_SCENE_RENDERER"},
		{"mode4", func(o *Options) { o.Renderer = RendererMode4 }, "M0_SCENE_RENDERER"},
		{"game clock", func(o *Options) { o.FrameClock = "game" }, "M0_SCENE_ASSETS"},
		{"heap", func(o *Options) { o.DisableHeapElision = true }, "M0_SCENE_ASSETS"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opts := sceneBankOptions()
			test.mutate(&opts)
			_, _, err := TranspileWithReport("bank.lua", bankSceneLua, opts)
			if err == nil || !strings.Contains(err.Error(), test.code) {
				t.Fatalf("expected %s, got %v", test.code, err)
			}
		})
	}
}

func TestSceneBankOwnsTextAtlasWithoutReplacingBackgroundTiles(t *testing.T) {
	opts := sceneBankOptions()
	opts.SheetW, opts.SheetH = 128, 256
	opts.Sheet = make([]byte, opts.SheetW*opts.SheetH)
	// A standalone atlas can occupy sheet tiles 480–511. In a scene bank
	// those logical IDs still belong to the streamed background.
	opts.Map[0] = 480
	copy(opts.Sheet[240*opts.SheetW:], []byte{3, 4, 5, 6})
	src := strings.TrimSuffix(bankSceneLua, "end") + ` print("Hi",8,8,7)
 print(42,8,18,7)
end`
	code, report, err := TranspileWithReport("bank.lua", src, opts)
	if err != nil || !report.Mode0Text || report.HeapLinked {
		t.Fatalf("heapless scene text: %+v, %v", report, err)
	}
	if _, err := format.Source([]byte(code)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"var mode0TextKeysROM", "var mode0TextTilesROM", "TextKeys: mode0TextKeysROM[:]", "TextTiles: mode0TextTilesROM[:]", "0x06050403"} {
		if !strings.Contains(code, want) {
			t.Errorf("generated scene is missing %q", want)
		}
	}
	if strings.Contains(code, "mode0TextCanvas") {
		t.Fatal("atlas-only scene allocated a packed text canvas")
	}
}

func TestSceneBankRejectsPackedTextAtPrint(t *testing.T) {
	src := strings.TrimSuffix(bankSceneLua, "end") + ` print("` + strings.Repeat("A", 128) + `",0,0,7)
end`
	opts := sceneBankOptions()
	_, _, err := TranspileWithReport("bank.lua", src, opts)
	if err == nil || !strings.Contains(err.Error(), "M0_SCENE_TEXT_PACKED") || !strings.Contains(err.Error(), "bank.lua:4:") {
		t.Fatalf("expected a positioned scene text diagnostic, got %v", err)
	}
	opts.Mode0SceneBank = false
	code, report, err := TranspileWithReport("cart.lua", src, opts)
	if err != nil || !report.Mode0Text || !strings.Contains(code, "mode0TextCanvas") {
		t.Fatalf("standalone packed text: %+v, %v", report, err)
	}
}

func TestSceneBankDoesNotPackExclusiveTextBranches(t *testing.T) {
	src := strings.TrimSuffix(bankSceneLua, "end") + ` if btn(0) then
 print("` + strings.Repeat("A", 80) + `",0,0,7)
 else
 print("` + strings.Repeat("B", 80) + `",0,0,8)
 end
end`
	opts := sceneBankOptions()
	code, report, err := TranspileWithReport("bank.lua", src, opts)
	if err != nil || !report.Mode0Text || report.Mode0OAMEntries != 80 || strings.Contains(code, "mode0TextCanvas") {
		t.Fatalf("exclusive branch atlas: %+v, %v", report, err)
	}
	opts.PoseVariantNames = []string{"tint"}
	_, _, err = TranspileWithReport("bank.lua", src, opts)
	if err == nil || !strings.Contains(err.Error(), "M0_SCENE_TEXT_PACKED") || !strings.Contains(err.Error(), "bank.lua:5:") {
		t.Fatalf("variant palette must still reject atlas text: %v", err)
	}
}

func TestSceneNamesResolveBeforeGoGeneration(t *testing.T) {
	const source = bankSceneLua + `
function _update() if btnp(5) then scene("course") end end`
	opts := sceneBankOptions()
	opts.Mode0SceneIDs = map[string]int{"course": 2}
	code, report, err := TranspileWithReport("entry.lua", source, opts)
	if err != nil || report.HeapLinked || !strings.Contains(code, "c.QueueMode0Scene(2)") {
		t.Fatalf("scene request must emit the fixed nonallocating index: %v, %+v", err, report)
	}
	for _, test := range []struct {
		call, diagnostic string
	}{
		{`scene("missing")`, "M0_SCENE_UNKNOWN"},
		{`scene(name)`, "M0_SCENE_ARGUMENT"},
		{`scene("course", "extra")`, "M0_SCENE_ARGUMENT"},
	} {
		_, _, err := TranspileWithReport("entry.lua", bankSceneLua+"\nfunction _update() "+test.call+" end", opts)
		if err == nil || !strings.Contains(err.Error(), test.diagnostic) || !strings.Contains(err.Error(), "entry.lua:5:") {
			t.Errorf("%s: expected a source-positioned %s, got %v", test.call, test.diagnostic, err)
		}
	}
	opts.Mode0SceneBank = false
	_, _, err = TranspileWithReport("entry.lua", source, opts)
	if err == nil || !strings.Contains(err.Error(), "M0_SCENE_RENDERER") {
		t.Errorf("ordinary cartridge scene request: %v", err)
	}
}

func TestSceneBankPrivateNumericArraysStayInGame(t *testing.T) {
	const game = `
local positions = {4, 8, 12}
function _init()
 positions[4] = 20
end
function _update()
 for i = 1, #positions do
  positions[i], positions[i+1] = positions[i+1], positions[i]
 end
end
`
	source, report, err := TranspileWithReport("bank.lua", game+bankSceneLua, sceneBankOptions())
	if err != nil || report.HeapLinked {
		t.Fatalf("private array linked heap=%t: %v", report.HeapLinked, err)
	}
	if _, err := format.Source([]byte(source)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"positions [3]rt.Number", "gluSceneNumberArrayGet(g.positions[:]", "gluSceneNumberArraySet(g.positions[:]", "*g = Game{}"} {
		if !strings.Contains(source, want) {
			t.Errorf("generated bank is missing %q", want)
		}
	}
	for _, absent := range []string{"c.NewNumberArray(", "c.NumberArrayGet(", "c.NumberArraySet(", "c.BorrowNumberArray"} {
		if strings.Contains(source, absent) {
			t.Errorf("generated bank uses Lua array heap operation %q", absent)
		}
	}

	escaped := game + `
function get_positions() return positions end
`
	if _, _, err := TranspileWithReport("bank.lua", escaped+bankSceneLua, sceneBankOptions()); err == nil || !strings.Contains(err.Error(), "M0_SCENE_ASSETS") {
		t.Fatalf("escaped array: expected scene heap rejection, got %v", err)
	}
}

func TestSceneBankGlobalBudgetExcludesLoweredStorage(t *testing.T) {
	var source strings.Builder
	source.WriteString("local positions = {4,8,12}\nlocal step = 2\n")
	for i := 0; i < GlobalLimit; i++ {
		fmt.Fprintf(&source, "flag%d = false\n", i)
	}
	source.WriteString(bankSceneLua + "\nfunction _update() positions[1] = positions[1] + step end\n")
	report, err := AnalyzeSceneGlobals("bank.lua", source.String())
	if err != nil || report.Count != GlobalLimit || report.Symbols[0].Name != "flag0" {
		t.Fatalf("scene globals = %d (%v)", report.Count, err)
	}
	if ordinary, err := AnalyzeGlobals("bank.lua", source.String()); err == nil || ordinary.Count != GlobalLimit+2 {
		t.Fatalf("ordinary globals = %d (%v)", ordinary.Count, err)
	}
	if _, _, err := TranspileWithReport("bank.lua", source.String(), sceneBankOptions()); err != nil {
		t.Fatal(err)
	}
	source.WriteString("extra = false\n")
	if report, err := AnalyzeSceneGlobals("bank.lua", source.String()); err == nil || report.Count != GlobalLimit+1 || !strings.Contains(err.Error(), "first excess global \"extra\"") {
		t.Fatalf("overflow globals = %d (%v)", report.Count, err)
	}
}

func TestSmallSceneStreamsOnlyReadOnlyMaps(t *testing.T) {
	opts := sceneBankOptions()
	opts.MapW, opts.MapH = 60, 20
	opts.Map = opts.Map[:60*20]
	code, report, err := TranspileWithReport("small.lua", bankSceneLua, opts)
	if err != nil || !report.MapStreaming || strings.Contains(code, "var mapRAM") {
		t.Fatalf("small scene must share the group cache: %+v, %v", report, err)
	}
	writer := "function _init() mset(0, 0, 1) end\n" + bankSceneLua
	if _, _, err := TranspileWithReport("small.lua", writer, opts); err == nil || !strings.Contains(err.Error(), "M0_SCENE_ASSETS") {
		t.Fatalf("compact writer must not acquire a limited edit overlay: %v", err)
	}
	opts.Mode0SceneBank = false
	if _, single, err := TranspileWithReport("single.lua", bankSceneLua, opts); err != nil || single.MapStreaming {
		t.Fatalf("standalone map should stay compact: %+v, %v", single, err)
	}
}
