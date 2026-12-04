package transpiler

import (
	"fmt"
	"strings"
	"testing"

	rt "github.com/drpaneas/mtile/runtime"
)

func TestMode0ClampedCounterBudgets(t *testing.T) {
	for _, tc := range []struct {
		expr        string
		width, keys int
	}{
		{"flr(mid(0,n,9))", 1, 10},
		{"flr(mid(0,n,99))", 2, 10},
		{"flr(mid(-99,n,0))", 3, 11},
		{"flr(mid(-9,n,999))", 3, 11},
		{"flr(mid(0,n,32767))", 5, 10},
		// Fractional and nonliteral endpoints retain the ordinary proof.
		{"flr(mid(0,n,99.9))", 6, 12},
		{"flr(mid(0,n,n+1))", 6, 12},
		{"mid(0,n,99)", 12, 12},
	} {
		for _, renderer := range []Renderer{RendererAuto, RendererMode0} {
			font := *rt.Pico8Font()
			font.Advance = 4
			src := fmt.Sprintf(`n=0 function _update() n+=0.5 end
function _draw() cls(0) print(%s,20,10,7) end`, tc.expr)
			_, report, err := TranspileWithReport("hud.lua", src, Options{Renderer: renderer, Font: &font, SheetW: 8, SheetH: 8})
			if err != nil || report.Selected != RendererMode0 || report.Mode0OAMEntries != tc.width || len(report.Mode0TextKeys) != tc.keys {
				t.Fatalf("%s %v: %+v %v", tc.expr, renderer, report, err)
			}
		}
	}
}

func TestSceneFontAdvanceChangesWrapAndLineProof(t *testing.T) {
	opts := sceneBankOptions()
	f := *rt.Pico8Font()
	opts.Font = &f
	src := strings.Replace(bankSceneLua, "\nend", "\n print(\"AAAAAA\",216,12,7)\nend", 1)
	for _, tc := range []struct{ advance, cycles int }{{4, 48}, {6, 32}, {12, 16}} {
		f.Advance = tc.advance
		_, report, err := TranspileWithReport("bank.lua", src, opts)
		if err != nil || report.HeapLinked || report.Mode0OAMEntries != 6 || report.Mode0OBJLineCycles != tc.cycles {
			t.Fatalf("advance %d: %+v %v", tc.advance, report, err)
		}
	}
	before := strings.Replace(bankSceneLua, " map(", " print(\"A\",0,0,7)\n map(", 1)
	if _, _, err := TranspileWithReport("order.lua", before, opts); err == nil || !strings.Contains(err.Error(), "order.lua:3:") || !strings.Contains(err.Error(), "M0_PRINT_SHAPE") {
		t.Fatalf("expected scene depth diagnostic, got %v", err)
	}
}

func TestPackedTextMeasuresInkIndependentlyOfAdvance(t *testing.T) {
	for _, advance := range []int{1, 4, 12} {
		x0, y0, x1, y1 := mode0PackedTextRect(4, 1, 2, advance)
		if x0 != 1 || y0 != 2 || x1 != 1+3*advance+rt.FontBitmapWidth || y1 != 12 {
			t.Fatalf("advance %d: %d %d %d %d", advance, x0, y0, x1, y1)
		}
	}
}
