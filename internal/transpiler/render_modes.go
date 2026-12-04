package transpiler

// RendererCompatibility is the build-time compatibility contract for one
// public Lua builtin. It describes what the compile-time renderer selector may
// emit. Keep this table synchronized with
// docs/render-modes.md whenever an API is added or its exact semantics change.
type RendererCompatibility uint8

const (
	RendererUnknown RendererCompatibility = iota
	// RendererIndependent does not read or mutate graphics state and therefore
	// cannot influence a Mode 0 versus Mode 4 decision.
	RendererIndependent
	// RendererBoth has exact semantics that can be implemented in either backend
	// without restricting the Lua call shape.
	RendererBoth
	// RendererMode0Conditional is representable in Mode 0 only when the static
	// call/use restrictions documented in docs/render-modes.md are satisfied.
	RendererMode0Conditional
	// RendererMode4Only requires exact software-framebuffer raster or readback
	// semantics. Any reachable call forces an AUTO build to Mode 4.
	RendererMode4Only
	// RendererMode0Only depends on Mode 0 hardware resources.
	RendererMode0Only
)

// BuiltinRendererCompatibility is deliberately exhaustive. Returning
// RendererUnknown for a newly added builtin makes the coverage test fail, so a
// public API cannot silently enter AUTO mode without an explicit decision.
func BuiltinRendererCompatibility(name string) RendererCompatibility {
	switch name {
	case "BLACK", "BLUE", "PURPLE", "GREEN", "BROWN", "GREY", "YELLOW", "ORANGE",
		"PINK", "CYAN", "DARK_GREY", "DARK_GREEN", "WHITE", "MAGENTA", "RED", "DARK_BLUE":
		// Resolved to a numeric palette slot at compile time. Each drawing
		// builtin still applies its usual renderer proof to that operand.
		return RendererIndependent
	case "pset", "pget", "line", "rect", "rectfill", "circ", "circfill":
		return RendererMode4Only
	case "windowmask", "windowspan", "darkness", "bgcopy":
		return RendererMode0Only
	case "scene":
		// Only the display-clock Mode 0 shell can commit an independent
		// scene bank during VBlank or cover its transfer with black.
		return RendererMode0Only
	case "bganim":
		// A clip is lowered to the same hardware character copies as literal
		// bgcopy calls: identical VBlank staging, presentation, destination
		// budget and display-clock requirement. Mode 4 has no BG character
		// memory to rewrite, so there is no equivalent framebuffer semantics.
		return RendererMode0Only
	case "pvariant":
		// Exact independent color variants require proven resident 4bpp
		// objects and compatible hardware palette-bank allocation.
		return RendererMode0Conditional
	case "pspr", "anim", "animframe":
		// Literal pspr names lower to the identical numeric call before any
		// renderer proof. Unknown names fail in both modes; names never relax
		// the pose working-set or resource restrictions.
		// Both backends use build-derived bounds for automatic flip anchoring
		// (a pose's bounds or a whole clip's union). Mode 0 still requires the
		// documented bounded draw sites, OAM budget, and tile streaming proof.
		// animframe only replaces clock-derived frame selection with an
		// explicit index; every other semantic and proof is anim's.
		return RendererMode0Conditional
	case "cls", "spr", "sspr", "map", "clip", "pal", "palt":
		return RendererMode0Conditional
	case "print":
		// Printable UTF-8, proven decimal numbers and their bounded concats
		// use the selected font's pixels and horizontal advance. Linked
		// scene banks support heapless atlas calls only. Standalone variant
		// projects pack text into double-buffered 4bpp surfaces.
		// Real VRAM/OAM/scanline budgets and exact ordering remain mandatory.
		// Unbounded strings and control sequences fail with M0_PRINT_SHAPE.
		return RendererMode0Conditional
	case "cursor":
		// Cursor coordinates are pixels in both renderers. Implicit print lines
		// advance ten pixels in both renderers. No renderer-specific conversion.
		return RendererBoth
	case "camera", "color", "sget", "sset", "fget", "fset":
		return RendererBoth
	case "mset":
		// Linked maps size Mode 0 objects from authored cells. Writes must
		// prove an unlinked tile ID, with no expanded argument list.
		return RendererMode0Conditional
	case "mget":
		// Both the legacy BG0 arities and the layer-first arities access the
		// shared logical map exactly, independently of linked objects.
		return RendererBoth
	case "sample", "pcm_music":
		// Imported audio, including deleted-slot no-ops, never touches graphics.
		return RendererIndependent
	case "btn", "btnp", "t", "time", "stat":
		// Input and logical time use the selected update clock, not renderer
		// state. Both shells support the display clock without relaxing
		// the graphics proofs for either renderer.
		return RendererIndependent
	case "pause":
		// System Start and both speaker routes have the same behavior in each renderer.
		return RendererIndependent
	case "save_get", "save_set", "save_read", "save_write", "save_pending",
		"flr", "ceil", "abs", "sgn", "min", "max", "mid", "sin", "cos", "atan2", "sqrt", "rnd", "srand",
		"band", "bor", "bxor", "bnot", "shl", "shr", "lshr", "rotl", "rotr",
		"add", "del", "deli", "count", "all", "pairs", "foreach",
		"sub", "tostr", "tonum", "chr", "ord",
		"sfx", "music", "gba_note", "gba_stop", "printh":
		return RendererIndependent
	default:
		return RendererUnknown
	}
}
