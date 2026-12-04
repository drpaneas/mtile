package transpiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/luaparser"
)

func constantTestOptions(renderer Renderer, palette []uint16) Options {
	return Options{Renderer: renderer, Palette: palette, SheetW: 8, SheetH: 8,
		MapW: 1, MapH: 1, Sheet: make([]byte, 64)}
}

func TestColorConstantsGenerateSameProgramAsSlots(t *testing.T) {
	const title = "function _draw() cls(%v) print(\"Press Start to Play\", 63, 76, %v) end"
	for _, tc := range []struct {
		background, foreground     string
		backgroundID, foregroundID int
	}{
		{"BLUE", "WHITE", 21, 15},
		{"DARK_BLUE", "RED", 23, 31},
	} {
		for _, renderer := range []Renderer{RendererMode0, RendererMode4, RendererAuto} {
			t.Run(fmt.Sprintf("%s-%s/%v", tc.background, tc.foreground, renderer), func(t *testing.T) {
				opts := constantTestOptions(renderer, nil)
				named := fmt.Sprintf(title, tc.background, tc.foreground)
				numeric := fmt.Sprintf(title, tc.backgroundID, tc.foregroundID)
				generated, report, err := TranspileWithReport("title.lua", named, opts)
				if err != nil {
					t.Fatal(err)
				}
				want, literalReport, err := TranspileWithReport("title.lua", numeric, opts)
				if err != nil {
					t.Fatal(err)
				}
				if generated != want || report.Selected != literalReport.Selected {
					t.Fatalf("named colors changed generated code or renderer: %v vs %v", report.Selected, literalReport.Selected)
				}
				if renderer == RendererAuto && report.Selected != RendererMode0 {
					t.Fatalf("AUTO selected %v: %s", report.Selected, report.Diagnostic)
				}
			})
		}
	}
}

func TestColorConstantsResolveWithinStockAurora(t *testing.T) {
	aurora := assetsync.CanonicalPaletteROM()
	wantSlots := map[string]int{
		"BLACK": 0, "BLUE": 21, "PURPLE": 64, "GREEN": 45,
		"BROWN": 35, "GREY": 8, "YELLOW": 40, "ORANGE": 37,
		"PINK": 29, "CYAN": 18, "DARK_GREY": 4, "DARK_GREEN": 43,
		"WHITE": 15, "MAGENTA": 27, "RED": 31, "DARK_BLUE": 23,
	}
	for name, want := range wantSlots {
		chunk, err := luaparser.ParseString("colors.lua", "cls("+name+")")
		if err != nil {
			t.Fatal(err)
		}
		restore, err := lowerConstants(chunk, aurora[:])
		if err != nil {
			t.Fatal(err)
		}
		arg := chunk.Body[0].(*luaparser.CallStmt).Call.Args[0]
		got, literal := staticNumberLiteral(arg)
		restore()
		if !literal || got != float64(want) {
			t.Errorf("stock Aurora %s lowered to %v, want slot %d", name, arg, want)
		}
	}
}

func TestConstantBindingRendererShapes(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		selected     Renderer
	}{
		{"top-level literal", "local background <const> = 21\nfunction _draw() cls(background) end", RendererMode0},
		{"local literal shadows color", "function _draw() local BLUE <const> = 21 cls(BLUE) end", RendererMode0},
		{"local dark blue shadows color", "local DARK_BLUE <const> = 206\nfunction _draw() cls(DARK_BLUE) end", RendererMode0},
		{"runtime initializer", "function _draw() local background <const> = btn(0) and 21 or 24 cls(background) end", RendererMode4},
		{"scope shadows const", "local background <const> = 21\nfunction _draw() local background = 24 cls(background) end", RendererMode4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, report, err := TranspileWithReport("scope.lua", tc.source, constantTestOptions(RendererAuto, nil))
			if err != nil || report.Selected != tc.selected {
				t.Fatalf("AUTO selected %v, want %v: %s, %v", report.Selected, tc.selected, report.Diagnostic, err)
			}
			_, _, err = TranspileWithReport("scope.lua", tc.source, constantTestOptions(RendererMode0, nil))
			if tc.selected == RendererMode0 && err != nil {
				t.Fatal(err)
			}
			if tc.selected == RendererMode4 && (err == nil || !strings.Contains(err.Error(), "[M0_CLS_SHAPE]")) {
				t.Fatalf("forced Mode 0 diagnostic = %v", err)
			}
		})
	}
}

func TestConstantBindingAssignments(t *testing.T) {
	for _, source := range []string{
		"local a <const> = 1\na = 2",
		"local a, b <const> = 1, 2\na, b = 3, 4",
		"local a <const> = 1\nfunction _update() a += 1 end",
		"local a <const>\nfunction a() end",
		"\nBLUE = 5",
		"\nRED = 5",
		"\nDARK_BLUE = 5",
	} {
		_, err := Transpile("bindings.lua", source, Options{})
		if err == nil || !strings.Contains(err.Error(), "bindings.lua:2:") || !strings.Contains(err.Error(), "[CONST_ASSIGN]") {
			t.Errorf("source %q diagnostic = %v", source, err)
		}
	}
	if _, err := AnalyzeGlobals("bindings.lua", "local a <const> = 1\na = 2"); err == nil || !strings.Contains(err.Error(), "[CONST_ASSIGN]") {
		t.Fatalf("source analysis diagnostic = %v", err)
	}
}

func TestColorConstantsUseExactActivePaletteAndLeaveASTReusable(t *testing.T) {
	for _, tc := range []struct {
		name string
		slot int
	}{
		{"BLUE", 21},
		{"DARK_BLUE", 23},
		{"RED", 31},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chunk, err := luaparser.ParseString("title.lua", "function _draw() cls("+tc.name+") end")
			if err != nil {
				t.Fatal(err)
			}
			palette := assetsync.CanonicalPaletteROM()
			palette[1] = palette[tc.slot]
			for _, selected := range []Renderer{RendererMode0, RendererMode4} {
				opts := constantTestOptions(selected, palette[:])
				got, err := Generate(chunk, opts)
				if err != nil {
					t.Fatal(err)
				}
				want, err := Transpile("title.lua", "function _draw() cls(1) end", opts)
				if err != nil || got != want {
					t.Fatalf("active palette lookup did not use the first matching entry: %v", err)
				}
			}
			missing := assetsync.CanonicalPaletteROM()
			missing[tc.slot] = missing[0]
			if _, err := Generate(chunk, constantTestOptions(RendererAuto, missing[:])); err == nil ||
				!strings.Contains(err.Error(), "title.lua:1:") || !strings.Contains(err.Error(), "[PALETTE_COLOR_MISSING]") {
				t.Fatalf("missing swatch diagnostic = %v", err)
			}
			call := chunk.Body[0].(*luaparser.FunctionDeclStmt).Body.Body[0].(*luaparser.CallStmt).Call
			if name, ok := call.Args[0].(*luaparser.VarExpr); !ok || name.Name != tc.name {
				t.Fatal("compilation changed the caller's AST")
			}
		})
	}
}

func TestConstantBindingsInGeneratedRuntime(t *testing.T) {
	generated, err := Transpile("bindings.lua", `
local background <const> = BLUE
local state <const> = {pixel = 0}
function shades() return 17, GREY end
function _init()
  local _, dynamic <const> = shades()
  local BLUE = 5
  BLUE = BLUE + 1
  state.pixel = dynamic + BLUE - 6
end
function _draw()
  cls(background)
  pset(0, 0, state.pixel)
  pset(2, 2, RED)
  pset(3, 3, DARK_BLUE)
  local DARK_BLUE <const> = 206
  pset(4, 4, DARK_BLUE)
end`, Options{Renderer: RendererMode4})
	if err != nil {
		t.Fatal(err)
	}
	runGeneratedHarness(t, generated, `package main
import ("testing"; rt "github.com/drpaneas/mtile/runtime")
func TestConstPixels(t *testing.T) {
 var g Game; var c rt.Context; g.Init(&c); g.Draw(&c)
 if c.Pget(1, 1) != 21 || c.PaletteEntry(21) != 0x7c00 { t.Fatal("incorrect Aurora blue backdrop") }
 if c.Pget(0, 0) != 8 { t.Fatal("const multi-result, table mutation, or local shadow changed the pixel") }
 if c.Pget(2, 2) != 31 || c.PaletteEntry(31) != 0x001f { t.Fatal("incorrect red pixel") }
 if c.Pget(3, 3) != 23 || c.PaletteEntry(23) != 0x3c00 { t.Fatal("incorrect dark blue pixel") }
 if c.Pget(4, 4) != 206 { t.Fatal("local dark blue binding did not shadow the built-in") }
}`, "TestConstPixels")
}
