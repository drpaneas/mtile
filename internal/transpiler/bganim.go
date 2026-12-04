package transpiler

import (
	"fmt"
	"strconv"

	"github.com/drpaneas/mtile/internal/luaparser"
)

// bganim is a compile-time expansion of the literal bgcopy branches an
// author would otherwise write by hand. A clip name is an immutable asset
// key, so it is resolved here and never reaches the cartridge; a clip's
// frame tables become static Go branches over one integer scene tick.

func bgAnimHelperName(id int) string { return "gluBGAnim" + strconv.Itoa(id) }

// staticBGAnimID resolves the literal clip name of a bganim call.
func staticBGAnimID(args []luaparser.Expr, opts Options) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	name, literal := unparenExpr(args[0]).(*luaparser.StringExpr)
	if !literal {
		return 0, false
	}
	for id, clip := range opts.BGAnimClips {
		if clip.Name == name.Value {
			return id, true
		}
	}
	return 0, false
}

// validateMode0BGAnimCall proves the static shape of one bganim call and
// merges the clip's destinations into the shared bgcopy destination budget.
// Unlike the tick, the clip name can never be dynamic: the destination set
// of every reachable frame must be known before the renderer is admitted.
func validateMode0BGAnimCall(call *luaparser.CallExpr, opts Options, sheetTiles int, targets map[int]struct{}) error {
	if len(call.Args) != 2 {
		return mode0CallError(call, "M0_BGANIM_ARGUMENTS", "expected bganim(\"clip\", tick) with a literal clip name and one tick argument")
	}
	name, literal := unparenExpr(call.Args[0]).(*luaparser.StringExpr)
	if !literal {
		return mode0CallError(call, "M0_BGANIM_ARGUMENTS", "bganim() requires a string literal clip name; dynamic names cannot prove the destination budget")
	}
	id, known := staticBGAnimID(call.Args, opts)
	if !known {
		return mode0CallError(call, "M0_BGANIM_UNKNOWN_CLIP",
			fmt.Sprintf("bganim(%q) has no registered clip in assets/bg-animation.json", name.Value))
	}
	clip := opts.BGAnimClips[id]
	for _, track := range clip.Tracks {
		if track.TicksPerFrame == 0 || len(track.Destinations) == 0 || len(track.Frames) == 0 {
			return mode0CallError(call, "M0_BGANIM_CLIP", fmt.Sprintf("clip %q has an empty or cadence-less track", clip.Name))
		}
		for _, frame := range track.Frames {
			if len(frame) != len(track.Destinations) {
				return mode0CallError(call, "M0_BGANIM_CLIP", fmt.Sprintf("clip %q has a frame without one source per destination", clip.Name))
			}
			for _, src := range frame {
				if int(src) >= sheetTiles {
					return mode0CallError(call, "M0_BGANIM_CLIP", fmt.Sprintf("clip %q uses source tile %d outside the sheet", clip.Name, src))
				}
			}
		}
		for _, dst := range track.Destinations {
			if dst == 0 || int(dst) >= sheetTiles {
				return mode0CallError(call, "M0_BGANIM_CLIP", fmt.Sprintf("clip %q uses destination tile %d outside the sheet", clip.Name, dst))
			}
			targets[int(dst)] = struct{}{}
		}
	}
	if len(targets) > maxMode0BGCopyTargets {
		return mode0CallError(call, "M0_BGCOPY_BUDGET", "bgcopy()/bganim() use more than 16 distinct destination tiles")
	}
	return nil
}

// bgAnimClipIDs returns the clips a chunk can reach, in registration order.
func bgAnimClipIDs(chunk *luaparser.Chunk, opts Options) []int {
	seen := make(map[int]bool)
	visit := func(expr luaparser.Expr) {
		call, ok := expr.(*luaparser.CallExpr)
		if !ok {
			return
		}
		if name, _ := callKey(call); name != "bganim" {
			return
		}
		if id, known := staticBGAnimID(call.Args, opts); known {
			seen[id] = true
		}
	}
	var visitStmt func(luaparser.Stmt)
	visitStmt = func(stmt luaparser.Stmt) {
		if fn, ok := stmt.(*luaparser.FunctionDeclStmt); ok {
			for _, child := range fn.Body.Body {
				visitStmt(child)
			}
			return
		}
		collectStmtExprs(stmt, visit)
	}
	for _, stmt := range chunk.Body {
		visitStmt(stmt)
	}
	var ids []int
	for id := range opts.BGAnimClips {
		if seen[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

func (g *generator) bgAnimEnabled() bool { return chunkCallsBuiltin(g.chunk, "bganim") }

// renderBGAnimHelpers emits one helper per reachable clip. The tick guard,
// the frame index and the staged copies are integer operations: no float
// arithmetic, no allocation, and no table of clip data in the cartridge.
func (g *generator) renderBGAnimHelpers(b *sourceBuilder) {
	for _, id := range bgAnimClipIDs(g.chunk, g.opts) {
		clip := g.opts.BGAnimClips[id]
		animated := false
		for _, track := range clip.Tracks {
			animated = animated || len(track.Frames) > 1
		}
		b.line(fmt.Sprintf("// %s stages background clip %s.", bgAnimHelperName(id), clip.Name))
		b.line(fmt.Sprintf("func %s(c *rt.Context, tick rt.Value) {", bgAnimHelperName(id)))
		// A fractional, negative or non-numeric tick selects no frame at all.
		b.line("if tick.Kind != rt.KindNumber || tick.Num < 0 || tick.Num&0xFFFF != 0 { return }")
		if animated {
			b.line("scene := int(tick.Num >> 16)")
		}
		for _, track := range clip.Tracks {
			frames := len(track.Frames)
			index := fmt.Sprintf("(scene+%d)/%d", track.PhaseTicks, track.TicksPerFrame)
			switch {
			case frames == 1:
				index = "0"
			case clip.Loop:
				index = "(" + index + ")%" + strconv.Itoa(frames)
			default:
				// Holding the final frame keeps one bounded branch table.
				index = "min(" + index + "," + strconv.Itoa(frames-1) + ")"
			}
			b.line("switch " + index + " {")
			for frame, row := range track.Frames {
				b.line("case " + strconv.Itoa(frame) + ":")
				for i, src := range row {
					b.line(fmt.Sprintf("c.BGCopy(%d,%d)", track.Destinations[i], src))
				}
			}
			b.line("}")
		}
		b.line("}")
	}
}
