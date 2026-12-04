package transpiler

import (
	"strings"
	"testing"
)

func TestDarknessRequiresForcedMode0Draw(t *testing.T) {
	source := "function _draw() cls() darkness(7) end"
	for _, renderer := range []Renderer{RendererAuto, RendererMode4, RendererMode0} {
		result, err := Transpile("darkness.lua", source, Options{Renderer: renderer, SheetW: 8, SheetH: 8})
		if renderer == RendererMode0 {
			if err != nil || !strings.Contains(string(result), "c.ScreenDarkness(") {
				t.Fatalf("did not lower forced Mode 0 darkness: %v", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "M0_DARKNESS_RENDERER") {
			t.Fatalf("%s accepted the Mode 0 effect: %v", renderer, err)
		}
	}
	_, err := Transpile("darkness.lua", "function _update() darkness(7) end\nfunction _draw() cls() end",
		Options{Renderer: RendererMode0, SheetW: 8, SheetH: 8})
	if err == nil || !strings.Contains(err.Error(), "M0_DARKNESS_DRAW") {
		t.Fatalf("_update accepted the hardware draw effect: %v", err)
	}
}
