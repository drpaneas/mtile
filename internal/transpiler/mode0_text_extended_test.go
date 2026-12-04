package transpiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/luaparser"
	rt "github.com/drpaneas/mtile/runtime"
)

func TestMode0SelectedFontUTF8AndBoundedConcat(t *testing.T) {
	for _, name := range []string{"arcade", "pico8", "greek", "german", "international"} {
		f, _ := assetsync.LoadFont("", name)
		font, _ := assetsync.CompileFont(f)
		for _, text := range []string{`"Ελλάδα Grüße"`, `"DEATHS: " .. deaths`, `"TIME: " .. tostr(deaths) .. ":00"`} {
			source := "deaths=0 function _update() deaths=deaths+1 end function _draw() cls() print(" + text + ",0,0,7) end"
			for _, renderer := range []Renderer{RendererMode0, RendererAuto} {
				code, report, err := TranspileWithReport("text.lua", source, Options{Renderer: renderer, Font: font, SheetW: 8, SheetH: 8})
				if err != nil || report.Selected != RendererMode0 || !strings.Contains(code, "LoadMode0TextAtlas(") {
					t.Fatalf("%s/%s: %+v %v", name, text, report, err)
				}
			}
		}
	}
}

const packedHUDSource = `score=0
function _update() score=score+1 end
function hud()
 print("PEAK CLEARED!",50,40,175)
 print("DEATHS: ",50,56,11)
 print(flr(score),98,56,11)
 if score<10 then
  print("TIME: 0" .. flr(score),50,72,7)
 else
  print("TIME: " .. flr(score),50,72,7)
 end
end
function _draw()
 cls()
 pvariant("fire") pspr(0,0,0) pvariant()
 camera()
 hud()
end`

func TestMode0PrintSharesResidentVariantPalettesAndBatchesHUD(t *testing.T) {
	for _, renderer := range []Renderer{RendererMode0, RendererAuto} {
		opts := poseVariantOptions()
		opts.Renderer = renderer
		code, report, err := TranspileWithReport("hud.lua", packedHUDSource, opts)
		if err != nil || report.Selected != RendererMode0 || !report.Mode0Text || !report.Mode0PoseResident {
			t.Fatalf("packed HUD: %+v %v", report, err)
		}
		if !strings.Contains(code, "ConfigureMode0PackedText(") || !strings.Contains(code, "gluPrintMode0V(c,") || strings.Contains(code, "var mode0TextTilesROM") {
			t.Fatal("packed HUD did not use the shared text surface")
		}
		if report.Mode0OAMEntries > 10 {
			t.Fatalf("HUD was charged per glyph: %d", report.Mode0OAMEntries)
		}
	}
}

func TestMode0TextBatchDoesNotCrossDrawOrUnknownCamera(t *testing.T) {
	for _, source := range []string{
		`function hud() print("A",0,0,7) pspr(0,0,0) print("B",8,0,7) end function _draw() cls() camera() hud() end`,
		`function hud() print("A",0,0,7) print("B",8,0,7) end function _draw() cls() camera(x,y) hud() end`,
	} {
		opts := poseVariantOptions()
		chunk, err := luaparser.ParseString("barrier.lua", source)
		if err != nil {
			t.Fatal(err)
		}
		var ops []mode0DrawOp
		for _, stmt := range chunk.Body {
			if f, ok := stmt.(*luaparser.FunctionDeclStmt); ok && functionKey(f) == "_draw" {
				ops, _, err = mode0WalkDraw(chunk, f, newMode0SpriteIDAnalysis(chunk), opts)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if groups := mode0TextGroups(chunk, ops, 6); len(groups) != 0 {
			t.Fatal("unsafe text group crossed a drawing/camera boundary")
		}
	}
}

func TestMode0ExpandedTextAtlasStillProtectsSharedVRAM(t *testing.T) {
	source := `function _draw() cls() spr(447,0,0) ` + strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(mode0TextColorCalls(17), "function _draw()\n  cls()\n"), "end\n"), `"A"`, `"g"`) + ` end`
	_, _, err := TranspileWithReport("collision.lua", source, Options{Renderer: RendererMode0, SheetW: 8, SheetH: 448 * 8})
	if err == nil || !strings.Contains(err.Error(), "M0_RESOURCE_LIMIT") {
		t.Fatalf("atlas collided with sprite source: %v", err)
	}
	_, report, err := TranspileWithReport("collision.lua", source, Options{Renderer: RendererAuto, SheetW: 8, SheetH: 448 * 8})
	if err != nil || report.Selected != RendererMode4 || !strings.Contains(report.Diagnostic, "collision.lua:") {
		t.Fatalf("fallback: %+v %v", report, err)
	}
}

func TestMode0TextPaletteAllocationPreservesExistingSlots(t *testing.T) {
	before := make([]uint8, 16)
	before[1] = 7
	keys := []uint32{rt.Mode0TextGlyphKey('A', 11), rt.Mode0TextGlyphKey('Ω', 175)}
	after, slots, ok := mode0TextPaletteSlots(keys, before)
	if !ok || len(after) != 32 || after[1] != 7 || slots[0]/16 != slots[1]/16 {
		t.Fatalf("palette allocation: %v %v", after, slots)
	}
	for i, v := range before {
		if after[i] != v {
			t.Fatal("changed an existing pose palette slot")
		}
	}
}

func BenchmarkMode0PackedTextPlanning(b *testing.B) {
	opts := poseVariantOptions()
	for i := 0; i < b.N; i++ {
		if _, _, err := TranspileWithReport("hud.lua", packedHUDSource, opts); err != nil {
			b.Fatal(fmt.Sprint(err))
		}
	}
}
