package transpiler

import (
	"go/format"
	"strings"
	"testing"

	rt "github.com/drpaneas/mtile/runtime"
)

func TestScenePrintRunsResolveSelectedGlyphs(t *testing.T) {
	opts := sceneBankOptions()
	font := *rt.Pico8Font()
	font.Advance = 4
	font.ASCII['A'-32][5] = 1 << 9
	opts.Font = &font
	src := strings.TrimSuffix(bankSceneLua, "end") + ` print("AB",12,16,7)
 print("AB",12,32,7)
 print("AB",12,48,8)
end`
	got, report, err := TranspileWithReport("bank.lua", src, opts)
	if err != nil || report.HeapLinked || report.Mode0OAMEntries != 6 || report.StaticStrings != 0 {
		t.Fatalf("scene runs changed proof: %+v %v", report, err)
	}
	if strings.Contains(got, "_gluStatic") || strings.Contains(got, "c.InternStatic(") {
		t.Fatal("atlas-only literals should not be registered or read at runtime")
	}
	if _, err := format.Source([]byte(got)); err != nil {
		t.Fatal(err)
	}
	// The two tall As occupy two 8bpp tiles apiece before the Bs.
	for _, want := range []string{"var sceneText0 = [2]uint16{0x8380,0x0388}", "var sceneText1 = [2]uint16{0x8384,0x038a}"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Count(got, "c.PrintSceneRun(sceneText0[:]") != 2 || strings.Count(got, "c.PrintSceneRun(sceneText1[:]") != 1 {
		t.Fatal("scene runs were not reused by text and color")
	}
}

func TestScenePrintElidesOnlyResolvedLiteralOperands(t *testing.T) {
	src := strings.TrimSuffix(bankSceneLua, "end") + ` print(("AB"),12,16,7)
 print("CD",12,32,7)
end
function unused()
 print("Z",12,16,7)
end
function _init()
 caption = "AB"
end`
	got, report, err := TranspileWithReport("bank.lua", src, sceneBankOptions())
	if err != nil {
		t.Fatal(err)
	}
	if report.StaticStrings != 2 || !strings.Contains(got, `c.InternStatic("AB")`) ||
		!strings.Contains(got, `c.InternStatic("Z")`) || strings.Contains(got, `c.InternStatic("CD")`) {
		t.Fatal("expected only the assignment and the unplanned helper to retain runtime strings")
	}
	if strings.Count(got, "c.PrintSceneRun(") != 2 || !strings.Contains(got, "c.PrintStaticV(") {
		t.Fatal("helper without atlas entries must fall back to ordinary static text")
	}
	if _, err := format.Source([]byte(got)); err != nil {
		t.Fatal(err)
	}
	// The unreachable print is long, but every glyph exists in the atlas.
	long := strings.Replace(src, `"Z"`, `"`+strings.Repeat("A", rt.MaxStringBytes+1)+`"`, 1)
	if _, _, err := TranspileWithReport("bank.lua", long, sceneBankOptions()); err == nil ||
		!strings.Contains(err.Error(), "runtime limit") || !strings.Contains(err.Error(), "bank.lua:") {
		t.Fatalf("missing source-positioned string length error: %v", err)
	}
	standalone := sceneBankOptions()
	standalone.Mode0SceneBank = false
	got, report, err = TranspileWithReport("game.lua", src, standalone)
	if err != nil || report.StaticStrings != 3 || !strings.Contains(got, `c.InternStatic("CD")`) {
		t.Fatalf("standalone print must keep its runtime string: %v", err)
	}
}

func TestScenePrintCounterDispatch(t *testing.T) {
	for _, tc := range []struct {
		expr string
		fast bool
	}{
		{"flr(mid(0,n,999))", true}, {"flr(mid(8,n,20))", true},
		{"flr(mid(-1,n,9))", false}, {"flr(mid(0,n,1000))", false},
		{"mid(0,n,99)", false}, {"n/8", false},
	} {
		src := "n=0 function _update() n+=0.5 end\n" + strings.TrimSuffix(bankSceneLua, "end") + " print(" + tc.expr + ",16,20,7) end"
		got, _, err := TranspileWithReport("bank.lua", src, sceneBankOptions())
		if err != nil || strings.Contains(got, "c.PrintSceneCounter(") != tc.fast {
			t.Errorf("%s: wrong dispatch or error: %v", tc.expr, err)
		}
	}
}
