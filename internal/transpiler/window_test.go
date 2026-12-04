package transpiler

import (
	"strings"
	"testing"
)

func TestWindowSelectsOnlyForcedMode0(t *testing.T) {
	source := `function _draw()
	cls()
	windowmask(31,0)
	for y=0,159 do windowspan(y,y,240) end
end`
	for _, renderer := range []Renderer{RendererMode4, RendererAuto, RendererMode0} {
		generated, err := Transpile("window.lua", source, Options{Renderer: renderer, SheetW: 8, SheetH: 8})
		if renderer == RendererMode0 {
			if err != nil || !strings.Contains(string(generated), "c.WindowSpan(") {
				t.Fatalf("forced Mode 0 did not emit the row calls: %v", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "M0_WINDOW_RENDERER") {
			t.Fatalf("%s accepted a hardware window: %v", renderer, err)
		}
	}
}

func TestWindowRejectsIncompleteMaskAndUpdateCalls(t *testing.T) {
	for source, reason := range map[string]string{
		"function _draw() cls() windowmask(31) end":                              "M0_WINDOW_ARGUMENTS",
		"function _update() windowspan(0,0,240) end\nfunction _draw() cls() end": "M0_WINDOW_DRAW",
		"windowmask(31,0)\nfunction _draw() cls() end":                           "M0_WINDOW_DRAW",
	} {
		_, err := Transpile("window.lua", source, Options{Renderer: RendererMode0, SheetW: 8, SheetH: 8})
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected %s, got %v", reason, err)
		}
	}
}

func TestHardwareCallRendererErrorNamesOffendingLine(t *testing.T) {
	for _, call := range []string{"scene('second')", "darkness(3)", "windowspan(2,4,8)", "windowmask()", "bgcopy(1,2)", "bganim('walk',0)"} {
		_, err := Transpile("hardware.lua", "function _draw()\n cls(0)\n "+call+"\nend", Options{Renderer: RendererAuto})
		if err == nil || !strings.Contains(err.Error(), "hardware.lua:3:") || !strings.Contains(err.Error(), "_RENDERER]") {
			t.Errorf("%s: expected a renderer error at the call site, got %v", call, err)
		}
	}
}
