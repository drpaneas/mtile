package transpiler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/luaparser"
)

// bgAnimOptions mirrors the documented assets/bg-animation.json schema on an
// eight-tile sheet: one looping two-frame track over two destinations.
func bgAnimOptions() Options {
	return Options{
		Renderer: RendererMode0, FrameClock: "display",
		SheetW: 64, SheetH: 8, MapW: 2, MapH: 1, Map: []uint16{1, 2},
		BGAnimClips: []assetsync.FlatBGAnimClip{{
			Name: "course_tiles", Loop: true,
			Tracks: []assetsync.FlatBGAnimTrack{{
				Destinations:  []uint16{1, 2},
				TicksPerFrame: 8,
				Frames:        [][]uint16{{1, 2}, {5, 6}},
			}},
		}},
	}
}

func TestBGAnimBuiltinContractAndRendererClass(t *testing.T) {
	if got := Builtins["bganim"]; got != (BuiltinSpec{GoName: "BGAnim", MinArgs: 2, MaxArgs: 2}) {
		t.Fatalf("bganim builtin: %+v", got)
	}
	if BuiltinRendererCompatibility("bganim") != RendererMode0Only {
		t.Fatal("bganim must share bgcopy's forced Mode 0 classification")
	}
}

func TestBGAnimLowersToStaticBGCopyRequests(t *testing.T) {
	opts := bgAnimOptions()
	source := `function _draw() cls() map() bganim("course_tiles",tick) end`
	out, report, err := TranspileWithReport("bganim.lua", source, opts)
	if err != nil || !report.Mode0BGCopy {
		t.Fatalf("forced Mode 0 rejected bganim: %v, %+v", err, report)
	}
	for _, want := range []string{
		"func gluBGAnim0(c *rt.Context, tick rt.Value) {",
		"if tick.Kind != rt.KindNumber || tick.Num < 0 || tick.Num&0xFFFF != 0 { return }",
		"scene := int(tick.Num >> 16)",
		"switch ((scene+0)/8)%2 {",
		"c.BGCopy(1,1)", "c.BGCopy(2,2)", "c.BGCopy(1,5)", "c.BGCopy(2,6)",
		"gluBGAnim0(c,",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("generated source is missing %q", want)
		}
	}
	// The clip name is an asset key, not a cartridge string, and the clip
	// tables themselves never reach the ROM.
	if report.StaticStrings != 0 || report.HeapLinked || strings.Contains(out, "course_tiles\"") {
		t.Fatalf("clip name or table entered the cartridge: statics=%d heap=%t", report.StaticStrings, report.HeapLinked)
	}
	// Exactly one tick evaluation and one staging call per Lua call.
	if strings.Count(out, "gluBGAnim0(c,") != 1 {
		t.Fatalf("tick evaluated more than once:\n%s", out)
	}
}

func TestBGAnimHoldsFinalFrameAndAppliesPhase(t *testing.T) {
	opts := bgAnimOptions()
	opts.BGAnimClips[0].Loop = false
	opts.BGAnimClips[0].Tracks = append(opts.BGAnimClips[0].Tracks, assetsync.FlatBGAnimTrack{
		Destinations: []uint16{3}, TicksPerFrame: 4, PhaseTicks: 2, Frames: [][]uint16{{3}, {7}, {0}},
	})
	out, _, err := TranspileWithReport("bganim.lua", `function _draw() cls() map() bganim("course_tiles",tick) end`, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "switch min((scene+0)/8,1) {") {
		t.Fatalf("held clip did not clamp its first track:\n%s", out)
	}
	if !strings.Contains(out, "switch min((scene+2)/4,2) {") {
		t.Fatalf("second track lost its own cadence/phase:\n%s", out)
	}
	// Track order is preserved: the first track's copies are staged first.
	first, second := strings.Index(out, "c.BGCopy(1,1)"), strings.Index(out, "c.BGCopy(3,3)")
	if first < 0 || second < 0 || first > second {
		t.Fatal("generated copies did not preserve authored track order")
	}
}

func TestBGAnimSingleFrameTrackNeedsNoTick(t *testing.T) {
	opts := bgAnimOptions()
	opts.BGAnimClips[0].Tracks[0].Frames = [][]uint16{{4, 5}}
	out, _, err := TranspileWithReport("bganim.lua", `function _draw() cls() map() bganim("course_tiles",0) end`, opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "scene := int(") {
		t.Fatalf("a constant clip still derived a frame from the tick:\n%s", out)
	}
	if !strings.Contains(out, "c.BGCopy(1,4)") || !strings.Contains(out, "c.BGCopy(2,5)") {
		t.Fatal("constant clip lost its staged copies")
	}
}

func TestBGAnimRequiresForcedMode0AndDisplayClock(t *testing.T) {
	source := `function _draw() cls() map() bganim("course_tiles",0) end`
	for _, renderer := range []Renderer{RendererAuto, RendererMode4} {
		opts := bgAnimOptions()
		opts.Renderer = renderer
		if _, err := Transpile("bganim.lua", source, opts); err == nil || !strings.Contains(err.Error(), "M0_BGANIM_RENDERER") {
			t.Fatalf("renderer %v error: %v", renderer, err)
		}
	}
	opts := bgAnimOptions()
	opts.FrameClock = "game"
	if _, err := Transpile("bganim.lua", source, opts); err == nil || !strings.Contains(err.Error(), "M0_BGANIM_RENDERER") {
		t.Fatalf("game-clock error: %v", err)
	}
}

func TestBGAnimStaticDiagnostics(t *testing.T) {
	for _, test := range []struct{ code, want string }{
		{`function _draw() cls() map() bganim("typo",0) end`, "M0_BGANIM_UNKNOWN_CLIP"},
		{`function _draw() cls() map() bganim(name,0) end`, "M0_BGANIM_ARGUMENTS"},
		{`function _draw() cls() map() bganim("course_tiles") end`, "bganim expects 2..2 arguments"},
		{`function _draw() cls() map() bganim("course_tiles",0,0) end`, "bganim expects 2..2 arguments"},
		{`function _update() bganim("course_tiles",0) end` + "\nfunction _draw() cls() map() end", "M0_BGANIM_DRAW"},
		{"function _init() sset(0,0,1) end\nfunction _draw() cls() map() bganim(\"course_tiles\",0) end", "M0_BGCOPY_SHEET"},
		{`function _draw() cls() bganim("course_tiles",0) end`, "M0_BGCOPY_SHEET"},
	} {
		_, err := Transpile("bganim.lua", test.code, bgAnimOptions())
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: error = %v, want %s", test.code, err, test.want)
		}
		if err != nil && !strings.Contains(err.Error(), "bganim.lua:") {
			t.Errorf("%s: diagnostic is not source-positioned: %v", test.code, err)
		}
	}
}

func TestBGAnimSharesTheBGCopyDestinationBudget(t *testing.T) {
	opts := bgAnimOptions()
	opts.SheetW, opts.SheetH = 8, 160 // 20 tiles
	var body strings.Builder
	body.WriteString("function _draw() cls() map() bganim(\"course_tiles\",0)\n")
	for id := 3; id <= 16; id++ {
		fmt.Fprintf(&body, "bgcopy(%d,0)\n", id)
	}
	body.WriteString("end")
	if _, err := Transpile("bganim.lua", body.String(), opts); err != nil {
		t.Fatalf("16 merged destinations rejected: %v", err)
	}
	body.WriteString("")
	over := strings.Replace(body.String(), "end", "bgcopy(17,0)\nend", 1)
	if _, err := Transpile("bganim.lua", over, opts); err == nil || !strings.Contains(err.Error(), "M0_BGCOPY_BUDGET") {
		t.Fatalf("17 merged destinations accepted: %v", err)
	}
}

func TestBGAnimDestinationsStayUniqueCharacters(t *testing.T) {
	opts := bgAnimOptions()
	chunk, err := luaparser.ParseString("bganim.lua", `function _draw() cls() map() bganim("course_tiles",0) bgcopy(4,0) end`)
	if err != nil {
		t.Fatal(err)
	}
	targets := mode0BackgroundTargets(chunk, opts)
	for _, id := range []int{1, 2, 4} {
		if _, ok := targets[id]; !ok {
			t.Fatalf("background packing may deduplicate animated character %d", id)
		}
	}
	if len(targets) != 3 {
		t.Fatalf("unexpected mutable background set: %v", targets)
	}
}

// The staged copies must survive the real Mode 0 runtime, so build the
// generated cartridge with the tags the ROM build selects and drive its
// clip helper against the hardware model: the same VBlank commit, the same
// persistence, and the same tile pixels a literal bgcopy would publish.
func TestBGAnimGeneratedCartridgeStagesClipFramesOnHardware(t *testing.T) {
	out, report, err := TranspileWithReport("bganim.lua", `function _draw() cls() map() bganim("course_tiles",t()) end`, bgAnimOptions())
	if err != nil || !report.Mode0BGCopy {
		t.Fatalf("transpile: %v %+v", err, report)
	}
	dir := writeGeneratedPackage(t, out)
	if err := os.WriteFile(filepath.Join(dir, "harness_test.go"), []byte(bgAnimHarness), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-tags", "mtile_mode0,mtile_mode0_bgcopy", "-run", "TestGeneratedBGAnimStaging", "-v", "./...")
	cmd.Dir = dir
	cmd.Env = generatedGoCacheEnv()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Mode 0 clip staging: %v\n%s", err, output)
	}
}

// The fixture sheet gives character k the constant pixel value 10+k, so one
// VRAM word identifies which source a destination currently shows.
const bgAnimHarness = `package main

import (
	"testing"

	rt "github.com/drpaneas/mtile/runtime"
	"github.com/drpaneas/mtile/runtime/hw"
)

func TestGeneratedBGAnimStaging(t *testing.T) {
	hw.ResetForTest()
	const tiles = 8
	sheet := make([]byte, (tiles-1)*64)
	index := make([]uint16, tiles)
	for id := 1; id < tiles; id++ {
		index[id] = uint16(id)
		for i := 0; i < 64; i++ {
			sheet[(id-1)*64+i] = byte(10 + id)
		}
	}
	image := rt.AssetImage{
		SheetW: tiles * 8, SheetH: 8, SpriteCols: tiles, SpriteRows: 1, SpriteN: tiles,
		MapW: 2, MapH: 1, SheetReadOnly: true,
		Sheet: sheet, SheetIndex: index, Map: []uint16{1, 2}, Flags: make([]byte, tiles),
	}
	ram := rt.AssetMemory{
		SheetW: tiles * 8, SheetH: 8, SpriteCols: tiles, SpriteRows: 1, SpriteN: tiles,
		MapW: 2, MapH: 1, SheetReadOnly: true,
		Sheet: make([]byte, len(sheet)), SheetIndex: make([]uint16, tiles), Map: make([]uint16, 2), Flags: make([]byte, tiles),
	}
	var c rt.Context
	if !c.Init(&image, &ram) {
		t.Fatal("could not initialize the fixture sheet")
	}
	c.InitHardware()
	pixel := func(id int) byte { return byte(hw.ReadVRAM32(hw.VRAM + uintptr(id*64))) }
	stage := func(tick rt.Value) {
		c.BeginRenderFrame()
		c.Cls(0)
		c.Map(0, 0, 0, 0, 0, 0, 0)
		gluBGAnim0(&c, tick)
		c.PresentRender()
	}
	for _, want := range []struct {
		tick           int
		first, second  byte
	}{
		{0, 11, 12}, {7, 11, 12}, {8, 15, 16}, {15, 15, 16}, {16, 11, 12}, {24, 15, 16},
	} {
		stage(rt.IntVal(want.tick))
		if pixel(1) != want.first || pixel(2) != want.second {
			t.Fatalf("tick %d published %d/%d, want %d/%d", want.tick, pixel(1), pixel(2), want.first, want.second)
		}
	}
	// A stateless clip repeats a tick without any further upload.
	stage(rt.IntVal(24))
	if c.RendererUploadStats().LastTileBytes != 0 {
		t.Fatal("repeating a tick uploaded tile pixels again")
	}
	// Invalid ticks stage nothing and leave the published image alone.
	for _, tick := range []rt.Value{rt.NilVal(), rt.BoolVal(true), rt.IntVal(-1), rt.NumVal(rt.One + rt.One/2)} {
		stage(tick)
		if pixel(1) != 15 || pixel(2) != 16 {
			t.Fatalf("invalid tick %v changed the published characters", tick)
		}
	}
}
`
