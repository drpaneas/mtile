package transpiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/luaparser"
	rt "github.com/drpaneas/mtile/runtime"
)

func TestAnimFrameBuiltinAndParserContract(t *testing.T) {
	if got := Builtins["animframe"]; got != (BuiltinSpec{GoName: "AnimFrameV", MinArgs: 4, MaxArgs: 6}) {
		t.Fatalf("animframe builtin: %+v", got)
	}
	if BuiltinRendererCompatibility("animframe") != RendererMode0Conditional {
		t.Fatal("animframe lacks anim's conditional renderer classification")
	}
	for _, call := range []string{`animframe("idle",1,2,0)`, `animframe("idle",1,2,1,true)`, `animframe("idle",1,2,frame,false,true)`} {
		if _, err := luaparser.ParseString("animframe.lua", "function _draw() "+call+" end"); err != nil {
			t.Fatal(err)
		}
	}
	for _, call := range []string{`animframe("idle",1,2)`, `animframe("idle",1,2,0,false,true,0)`} {
		opts := animationOptions()
		opts.Renderer = RendererMode4
		if _, err := Transpile("animframe.lua", "function _draw() cls() "+call+" end", opts); err == nil {
			t.Fatalf("accepted %s", call)
		}
	}
}

func TestAnimFrameUsesTheAnimationRendererAndSites(t *testing.T) {
	for _, renderer := range []Renderer{RendererMode4, RendererMode0, RendererAuto} {
		opts := animationOptions()
		opts.Renderer = renderer
		src, report, err := TranspileWithReport("animframe.lua", `function actor(name,x) animframe(name,x,32,1,false,false) end
function marker() animframe("idle",8,80,0) return 20 end
function _draw() cls() for i=1,2 do actor("idle",i*32) end animframe("hold",marker(),64,0,true) end`, opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"animationClipROM", `Name:"idle"`, "AnimationFrames: animationFrameROM[:]"} {
			if !strings.Contains(src, want) {
				t.Errorf("missing ROM binding %q", want)
			}
		}
		if renderer != RendererMode4 {
			if report.Selected != RendererMode0 || !report.Mode0PoseStreaming || report.Mode0OAMEntries != 4 {
				t.Fatalf("unsafe/incomplete animframe proof: %+v", report)
			}
			if !strings.Contains(src, "c.AnimFrameStaticSiteFromBaseV") || !strings.Contains(src, "c.AnimFrameIDSiteV") {
				t.Fatal("animframe did not reuse the bounded PSpr sites")
			}
		} else if !strings.Contains(src, "c.AnimFrameIDV(") {
			t.Fatal("missing software animframe call")
		}
	}
}

// An explicit frame index is independent of every clock, so a cartridge that
// only draws explicit frames must not link or advance the update tick.
func TestAnimFrameDoesNotEnableTheAutomaticClock(t *testing.T) {
	opts := animationOptions()
	src, _, err := TranspileWithReport("animframe-clock.lua", `function _draw() cls() animframe("idle",20,30,1) end`, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"ctx.SetTickRate(", "ctx.AdvanceTick()"} {
		if strings.Contains(src, unwanted) {
			t.Errorf("explicit frames still drive the animation clock: %s", unwanted)
		}
	}
	anim, _, err := TranspileWithReport("anim-clock.lua", `function _draw() cls() anim("idle",20,30) end`, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(anim, "ctx.AdvanceTick()") {
		t.Fatal("anim lost its automatic clock")
	}
}

func TestAnimFrameMissingLiteralClipGetsSourceDiagnostic(t *testing.T) {
	for _, renderer := range []Renderer{RendererMode4, RendererMode0, RendererAuto} {
		opts := animationOptions()
		opts.Renderer = renderer
		_, _, err := TranspileWithReport("animframe.lua", "function _draw()\n cls()\n animframe(\"typo\",0,0,0)\nend", opts)
		if err == nil || !strings.Contains(err.Error(), "[ANIM_UNKNOWN_CLIP]") ||
			!strings.Contains(err.Error(), "animframe.lua:3") || !strings.Contains(err.Error(), `animframe("typo")`) {
			t.Fatalf("missing clip diagnostic: %v", err)
		}
	}
}

// A literal clip with a literal frame reaches exactly one pose, so only that
// pose enters the Mode 0 working set; anything less static keeps anim's
// conservative whole-clip (or whole-library) budget.
func TestAnimFrameStaticFrameNarrowsTheWorkingSet(t *testing.T) {
	oversized := func() Options {
		opts := animationOptions()
		opts.PoseParts = make([]rt.PosePart, 129)
		opts.PoseIndex[1].Count = 129 // pose 1 is frame 1 of "idle"
		return opts
	}
	if _, _, err := TranspileWithReport("animframe.lua", `function _draw() cls() animframe("idle",0,0,0) end`, oversized()); err != nil {
		t.Fatalf("a proven in-range frame budgeted an unreachable pose: %v", err)
	}
	for _, source := range []string{
		`function _draw() cls() animframe("idle",0,0,1) end`,
		`function _draw() cls() animframe("idle",0,0,frame) end`,
		`function _draw() cls() animframe(name,0,0,0) end`,
	} {
		if _, _, err := TranspileWithReport("animframe.lua", source, oversized()); err == nil || !strings.Contains(err.Error(), "129 OAM") {
			t.Fatalf("%s omitted an unsafe pose: %v", source, err)
		}
	}
	// A proven out-of-range or fractional frame draws nothing at all.
	for _, source := range []string{
		`function _draw() cls() animframe("idle",0,0,2) end`,
		`function _draw() cls() animframe("idle",0,0,0.5) end`,
		`function _draw() cls() animframe("idle",0,0,-1) end`,
	} {
		opts := oversized()
		opts.Renderer = RendererMode0
		if _, _, err := TranspileWithReport("animframe.lua", source, opts); err != nil && strings.Contains(err.Error(), "129 OAM") {
			t.Fatalf("%s budgeted a pose it can never draw: %v", source, err)
		}
	}
}

func TestAnimFrameMode0RejectsUnboundedOrWrongLifecycleDraws(t *testing.T) {
	for _, source := range []string{
		`function _update() animframe("idle",0,0,0) end function _draw() cls() end`,
		`function _draw() cls() while condition do animframe("idle",0,0,0) end end`,
		`function loop() animframe("idle",0,0,0) loop() end function _draw() cls() loop() end`,
	} {
		if _, _, err := TranspileWithReport("animframe.lua", source, animationOptions()); err == nil {
			t.Fatalf("unsafe animframe draw accepted: %s", source)
		}
	}
}

func TestAnimFrameLiteralIDsAndAllocationProof(t *testing.T) {
	for _, renderer := range []Renderer{RendererMode0, RendererMode4, RendererAuto} {
		for _, tc := range []struct {
			name, source, method string
			heap                 bool
			statics              int
		}{
			{"literal", `function _draw() cls() animframe(("idle"),20,30,1) end`, "AnimFrameID", false, 0},
			{"static helper", `function actor(name) animframe(name,20,30,0) end function _draw() cls() actor("idle") end`, "AnimFrameStatic", false, 1},
			{"allocated name", `function _draw() cls() animframe("id".."le",20,30,0) end`, "AnimFrame", true, 2},
			{"allocated coordinate", `function x() local a={20} return a[1] end function _draw() cls() animframe("idle",x(),30,0) end`, "AnimFrameID", true, 0},
		} {
			t.Run(fmt.Sprint(renderer)+"/"+tc.name, func(t *testing.T) {
				opts := animationOptions()
				opts.Renderer = renderer
				src, report, err := TranspileWithReport("animframe.lua", tc.source, opts)
				if err != nil {
					t.Fatal(err)
				}
				if report.HeapLinked != tc.heap || report.StaticStrings != tc.statics {
					t.Fatalf("heap=%t statics=%d, want heap=%t statics=%d", report.HeapLinked, report.StaticStrings, tc.heap, tc.statics)
				}
				suffix := "V("
				if report.Selected == RendererMode0 {
					suffix = "SiteV("
				}
				if !strings.Contains(src, "c."+tc.method+suffix) {
					t.Fatalf("missing %s%s", tc.method, suffix)
				}
				if report.Selected == RendererMode4 {
					compileGenerated(t, src)
				}
			})
		}
	}
}

func TestAnimFramePreservesArgumentOrderAndMultiReturn(t *testing.T) {
	opts := animationOptions()
	opts.Renderer = RendererMode4
	source := `order=0
 function argument(n) order=order*10+n return n end
 function coords() argument(2) return 20,30 end
 function probe()
   animframe("idle",argument(1),argument(2),argument(3),argument(4),argument(5))
   local before=order
   order=0
   animframe("idle",coords(),0,0)
   return before+order
 end`
	src, _, err := TranspileWithReport("animframe-order.lua", source, opts)
	if err != nil {
		t.Fatal(err)
	}
	runGeneratedHarness(t, src, generatedValueHarness("g.__glu_call_probe(&c)", 12347, false), "TestGeneratedValue")
}
