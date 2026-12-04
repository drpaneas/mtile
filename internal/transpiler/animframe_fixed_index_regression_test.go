package transpiler

import (
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/luaparser"
	rt "github.com/drpaneas/mtile/runtime"
)

func parseFrameExpr(t *testing.T, source string) luaparser.Expr {
	t.Helper()
	chunk, err := luaparser.ParseString("animframe.lua", "local frame_index = "+source)
	if err != nil {
		t.Fatalf("parse %q: %v", source, err)
	}
	return chunk.Body[0].(*luaparser.LocalAssignStmt).Values[0]
}

// TestAnimFrameStaticFrameUsesTheFixedPointIndex pins the literal frame index
// to the signed 16:16 value the runtime actually reads. The source float is
// rounded and wrapped first, so 65536 reaches frame 0, 65537 reaches frame 1,
// and a float that rounds up to a whole fixed-point step is an index rather
// than a fractional value that draws nothing.
func TestAnimFrameStaticFrameUsesTheFixedPointIndex(t *testing.T) {
	oversized := func() Options {
		opts := animationOptions()
		opts.Renderer = RendererMode0
		opts.PoseParts = make([]rt.PosePart, 129)
		opts.PoseIndex[1].Count = 129 // pose 1 is frame 1 of "idle"
		return opts
	}
	// Frames that wrap or round onto the unsafe pose 1 must stay budgeted.
	for _, source := range []string{
		`function _draw() cls() animframe("idle",0,0,65537) end`,
		`function _draw() cls() animframe("idle",0,0,1.0000001) end`,
		`function _draw() cls() animframe("idle",0,0,-65535) end`, // wraps to +1<<16
	} {
		if _, _, err := TranspileWithReport("animframe.lua", source, oversized()); err == nil || !strings.Contains(err.Error(), "129 OAM") {
			t.Fatalf("%s omitted the pose its fixed-point index reaches: %v", source, err)
		}
	}
	// 65536 wraps to fixed-point zero, which is the safe frame 0.
	if _, _, err := TranspileWithReport("animframe.lua", `function _draw() cls() animframe("idle",0,0,65536) end`, oversized()); err != nil {
		t.Fatalf("a wrapped in-range frame budgeted an unreachable pose: %v", err)
	}
	// Proven out-of-range, fractional, and negative frames draw nothing.
	for _, source := range []string{
		`function _draw() cls() animframe("idle",0,0,65538) end`,
		`function _draw() cls() animframe("idle",0,0,1.5) end`,
		`function _draw() cls() animframe("idle",0,0,-1) end`,
	} {
		if _, _, err := TranspileWithReport("animframe.lua", source, oversized()); err != nil && strings.Contains(err.Error(), "129 OAM") {
			t.Fatalf("%s budgeted a pose it can never draw: %v", source, err)
		}
	}
}

// TestStaticAnimationFrameFixedConversion checks the resolver directly so the
// rounding-before-integrality order cannot regress behind the object budget.
func TestStaticAnimationFrameFixedConversion(t *testing.T) {
	for _, tc := range []struct {
		source string
		frame  int
	}{
		{"0", 0},
		{"1", 1},
		{"65536", 0},
		{"65537", 1},
		{"1.0000001", 1}, // rounds to exactly 1<<16
		{"0.5", -1},
		{"-1", -1},
		{"-65535", 1}, // wraps to +1<<16, exactly as the runtime's Number does
	} {
		expr := parseFrameExpr(t, tc.source)
		frame, literal := staticAnimationFrame(expr)
		if !literal || frame != tc.frame {
			t.Fatalf("staticAnimationFrame(%s) = (%d, %t), want (%d, true)", tc.source, frame, literal, tc.frame)
		}
	}
	// Unproven expressions stay conservative.
	if frame, literal := staticAnimationFrame(parseFrameExpr(t, "frame")); literal || frame != 0 {
		t.Fatalf("staticAnimationFrame(frame) = (%d, %t), want (0, false)", frame, literal)
	}
}
