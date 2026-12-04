package transpiler

import (
	"fmt"
	"strings"
	"testing"
)

func TestBGCopyRendererAndBounds(t *testing.T) {
	opts := Options{Renderer: RendererMode0, FrameClock: "display", SheetW: 40, SheetH: 40,
		MapW: 2, MapH: 1, Map: []uint16{1, 2}}
	source := "function paint() bgcopy(1,2) bgcopy(2,0) end\nfunction _draw() cls() paint() map() end"
	out, report, err := TranspileWithReport("bgcopy.lua", source, opts)
	if err != nil || !report.Mode0BGCopy || !strings.Contains(string(out), "c.BGCopy(") {
		t.Fatalf("forced Mode 0 did not lower bgcopy: %v, %+v", err, report)
	}
	for _, renderer := range []Renderer{RendererAuto, RendererMode4} {
		o := opts
		o.Renderer = renderer
		_, err := Transpile("bgcopy.lua", source, o)
		if err == nil || !strings.Contains(err.Error(), "M0_BGCOPY_RENDERER") {
			t.Fatalf("renderer %v error: %v", renderer, err)
		}
	}
	withoutClock := opts
	withoutClock.FrameClock = "game"
	_, err = Transpile("bgcopy.lua", source, withoutClock)
	if err == nil || !strings.Contains(err.Error(), "M0_BGCOPY_RENDERER") {
		t.Fatalf("game-clock renderer error: %v", err)
	}
	for _, test := range []struct{ code, tag string }{
		{"function _draw() cls() bgcopy(0,2) map() end", "ARGUMENTS"},
		{"function _draw() cls() bgcopy(1,25) map() end", "ARGUMENTS"},
		{"function _draw() cls() bgcopy(1,1.5) map() end", "ARGUMENTS"},
		{"function _draw() cls() bgcopy(1,x) map() end", "ARGUMENTS"},
		{"function _update() bgcopy(1,2) end\nfunction _draw() cls() map() end", "DRAW"},
		{"function _init() sset(0,0,1) end\n" + source, "SHEET"},
		{"function _draw() cls() bgcopy(1,2) end", "SHEET"},
	} {
		_, err := Transpile("bgcopy.lua", test.code, opts)
		if err == nil || !strings.Contains(err.Error(), "M0_BGCOPY_"+test.tag) {
			t.Errorf("%s: %v", test.code, err)
		}
	}
	var overflow strings.Builder
	overflow.WriteString("function _draw() cls() map()\n")
	for id := 1; id <= 17; id++ {
		fmt.Fprintf(&overflow, "bgcopy(%d,0)\n", id)
	}
	overflow.WriteString("end")
	_, err = Transpile("bgcopy.lua", overflow.String(), opts)
	if err == nil || !strings.Contains(err.Error(), "M0_BGCOPY_BUDGET") {
		t.Fatalf("17 destinations accepted: %v", err)
	}
}
