package transpiler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/drpaneas/mtile/internal/luaparser"
)

// Literal clip names are immutable asset keys, so resolve them once at build
// time instead of interning and searching the same string on every draw.
func staticAnimationID(args []luaparser.Expr, opts Options) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	name, literal := unparenExpr(args[0]).(*luaparser.StringExpr)
	if !literal {
		return 0, false
	}
	for id, clip := range opts.AnimationClips {
		if clip.Name == name.Value {
			return id, true
		}
	}
	return 0, false
}

// isAnimationBuiltin reports the clip-drawing builtins. Both resolve a clip
// name identically and share one renderer path; only frame selection differs.
func isAnimationBuiltin(name string) bool { return name == "anim" || name == "animframe" }

// animationGoName is the runtime method family for a clip builtin.
func animationGoName(name string) string {
	if name == "animframe" {
		return "AnimFrame"
	}
	return "Anim"
}

func (g *generator) animationMethod(name string, args []luaparser.Expr) (method, id string) {
	base := animationGoName(name)
	if index, literal := staticAnimationID(args, g.opts); literal {
		return base + "ID", strconv.Itoa(index)
	}
	// A whole-program no-allocation proof means a dynamic name can only be a
	// static string (or a non-string no-op). Avoid retaining the Lua heap just
	// because the generic decoder also knows how to read allocated strings.
	if !g.heapEnabled {
		return base + "Static", ""
	}
	return base, ""
}

func validateAnimationCall(call *luaparser.CallExpr, opts Options) error {
	if len(call.Args) == 0 {
		return nil
	}
	name, literal := unparenExpr(call.Args[0]).(*luaparser.StringExpr)
	if !literal {
		return nil
	}
	for _, clip := range opts.AnimationClips {
		if clip.Name == name.Value {
			return nil
		}
	}
	builtin, _ := callKey(call)
	return fmt.Errorf("transpiler: %s: [ANIM_UNKNOWN_CLIP] %s(%q) has no registered clip in assets/animation.json", call.Pos(), builtin, name.Value)
}

// staticAnimationFrame resolves a literal zero-based frame index. The literal
// is converted to signed 16:16 first, so the index matches the wrapped and
// rounded value the runtime sees rather than the source float: 65536 reaches
// frame 0 and 65537 reaches frame 1. A converted value that is fractional or
// negative returns -1: like the runtime, such a call draws nothing, so it is
// not an error and reaches no pose.
func staticAnimationFrame(expr luaparser.Expr) (frame int, literal bool) {
	number, ok := staticNumberLiteral(expr)
	if !ok {
		return 0, false
	}
	fixed := fixedNumberLiteral(number)
	if fixed < 0 || fixed&(1<<16-1) != 0 {
		return -1, true
	}
	return int(fixed >> 16), true
}

func validateMode0AnimCall(call *luaparser.CallExpr, opts Options) (ids []int, unique, parts int, err error) {
	builtin, _ := callKey(call)
	minArgs := 3
	if builtin == "animframe" {
		minArgs = 4
	}
	if len(call.Args) < minArgs || len(call.Args) > 6 {
		return nil, 0, 0, mode0CallError(call, reasonMode0PsprShape,
			fmt.Sprintf("Mode 0 %s() requires %d to 6 explicit arguments", builtin, minArgs))
	}
	if err := validateAnimationCall(call, opts); err != nil {
		return nil, 0, 0, err
	}
	name, literal := unparenExpr(call.Args[0]).(*luaparser.StringExpr)
	// A literal clip with a literal frame reaches exactly one pose, so the
	// working set is that pose instead of the whole clip.
	frame, fixedFrame := -1, false
	if builtin == "animframe" {
		frame, fixedFrame = staticAnimationFrame(call.Args[3])
	}
	seen := make(map[int]bool)
	for _, clip := range opts.AnimationClips {
		if literal && clip.Name != name.Value {
			continue
		}
		end := uint64(clip.Start) + uint64(clip.Count)
		if end > uint64(len(opts.AnimationFrames)) {
			return nil, 0, 0, fmt.Errorf("transpiler: invalid animation frame table for %q", clip.Name)
		}
		frames := opts.AnimationFrames[uint64(clip.Start):end]
		if literal && fixedFrame {
			if frame < 0 || frame >= len(frames) {
				frames = nil // A proven out-of-range frame draws nothing.
			} else {
				frames = frames[frame : frame+1]
			}
		}
		for _, id := range frames {
			if seen[int(id)] {
				continue
			}
			seen[int(id)] = true
			u, p, ok := mode0PoseUniqueAndParts(opts, int(id))
			if !ok {
				continue
			}
			ids = append(ids, int(id))
			unique = max(unique, u)
			parts = max(parts, p)
		}
	}
	ids = expandedPoseIDs(opts, ids)
	for _, id := range ids {
		u, p, ok := mode0PoseUniqueAndParts(opts, id)
		if ok {
			unique = max(unique, u)
			parts = max(parts, p)
		}
	}
	return ids, unique, parts, nil
}

func (g *generator) renderAnimationTables(b *sourceBuilder) {
	var clips strings.Builder
	for _, clip := range g.opts.AnimationClips {
		fmt.Fprintf(&clips, "{Name:%q,Start:%d,Count:%d,FPS:%d,Loop:%t,FlipOffsetX:%d,FlipOffsetY:%d},", clip.Name, clip.Start, clip.Count, clip.FPS, clip.Loop, clip.FlipOffsetX, clip.FlipOffsetY)
	}
	b.line("//go:section .rodata")
	b.line(fmt.Sprintf("var animationClipROM = [%d]rt.AnimationClip{%s}", len(g.opts.AnimationClips), clips.String()))
	b.line("//go:section .rodata")
	b.line(fmt.Sprintf("var animationFrameROM = [%d]uint16{%s}", len(g.opts.AnimationFrames), u16Literal(g.opts.AnimationFrames, len(g.opts.AnimationFrames))))
}
