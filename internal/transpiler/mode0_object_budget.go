package transpiler

import (
	"math"

	"github.com/drpaneas/mtile/internal/luaparser"
	runtimeapi "github.com/drpaneas/mtile/runtime"
)

const (
	mode0OAMEntryLimit            = 127
	mode0OBJLineCycleLimit        = 1162
	mode0TextTileLimit            = 32
	mode0PackedObjectEntryLimit   = 8
	mode0PackedObjectTileCapacity = 32
	mode0OBJCoordinatePeriod      = 256
	mode0TextLineHeight           = runtimeapi.FontCellHeight
	mode0ScreenWidth              = 240
)

// mode0ObjectBudget mirrors the linked normal-OBJ renderer. OAMEntries is the
// actual post-packing allocation, while MaxLineCycles is the worst normal-OBJ
// rendering cost on the GBA's circular 8-bit Y coordinate. DISPCNT keeps the
// H-Blank Interval Free bit clear, which leaves 308*4-6 = 1226 rendering cycles.
type mode0ObjectBudget struct {
	OAMEntries     int
	MaxLineCycles  int
	TextEntries    int
	TextTiles      int
	PackingEnabled bool
}

type mode0PackedObjectKey struct {
	source int
	cells  int
}

type mode0PackingBudgetPlanner struct {
	enabled bool
	keys    [mode0PackedObjectEntryLimit]mode0PackedObjectKey
	count   int
	tiles   int
}

func (p *mode0PackingBudgetPlanner) use(source, cells int) bool {
	if p == nil || !p.enabled || cells != 2 && cells != 4 {
		return false
	}
	for index := 0; index < p.count; index++ {
		if p.keys[index] == (mode0PackedObjectKey{source: source, cells: cells}) {
			return true
		}
	}
	tiles := cells * cells
	if p.count >= len(p.keys) || p.tiles+tiles > mode0PackedObjectTileCapacity {
		return false
	}
	p.keys[p.count] = mode0PackedObjectKey{source: source, cells: cells}
	p.count++
	p.tiles += tiles
	return true
}

func mode0ObjectBudgetForChunk(chunk *luaparser.Chunk, opts Options) mode0ObjectBudget {
	if chunk == nil {
		return mode0ObjectBudget{}
	}
	for _, stmt := range chunk.Body {
		fn, ok := stmt.(*luaparser.FunctionDeclStmt)
		if ok && functionKey(fn) == "_draw" {
			return mode0ObjectBudgetForDraw(chunk, fn, opts)
		}
	}
	return mode0ObjectBudget{}
}

func mode0ObjectBudgetForDraw(chunk *luaparser.Chunk, draw *luaparser.FunctionDeclStmt, opts Options) mode0ObjectBudget {
	if draw == nil {
		return mode0ObjectBudget{}
	}
	ops, unbounded, err := mode0WalkDraw(chunk, draw, newMode0SpriteIDAnalysis(chunk), opts)
	if err != nil {
		return mode0ObjectBudget{}
	}
	return mode0ObjectBudgetFromOps(chunk, draw, ops, unbounded, mode0TextOptions(chunk, ops, opts))
}

func mode0ObjectBudgetFromOps(chunk *luaparser.Chunk, draw *luaparser.FunctionDeclStmt, ops []mode0DrawOp, unbounded bool, opts Options) mode0ObjectBudget {
	packedText := mode0PackedText(ops, opts)
	if packedText {
		ops = mode0CoalesceText(ops, opts)
	}
	packing := mode0ObjectPackingEligible(chunk, opts)
	budget := mode0ObjectBudget{PackingEnabled: packing}
	planner := mode0PackingBudgetPlanner{enabled: packing}
	// Cache contents depend on earlier choices (and persist across frames).
	// In a branched scene packing is guaranteed only if every possible source
	// fits together; otherwise account for ordinary sprites' cell fallback.
	if !mode0BranchPackingGuaranteed(ops, opts) {
		planner.enabled = false
	}
	var staticCycles [mode0OBJCoordinatePeriod]int
	dynamicCycles := 0
	cols := opts.SheetW / 8
	cameraRebase := mode0DrawOpsRebaseCameraBetweenObjects(ops)
	textXDynamic := chunkCallsBuiltin(chunk, "camera")
	var branches []mode0BranchCost
	current := func() mode0ObjectEnvelope {
		envelope := mode0ObjectEnvelope{entries: budget.OAMEntries, text: budget.TextEntries}
		for line, cycles := range staticCycles {
			envelope.lines[line] = cycles + dynamicCycles
		}
		return envelope
	}
	load := func(envelope mode0ObjectEnvelope) {
		budget.OAMEntries, budget.TextEntries = envelope.entries, envelope.text
		staticCycles, dynamicCycles = envelope.lines, 0
	}

	for _, op := range ops {
		switch op.name {
		case mode0BranchStart:
			branches = append(branches, mode0BranchCost{prefix: current()})
			load(mode0ObjectEnvelope{})
			continue
		case mode0BranchNext:
			branch := &branches[len(branches)-1]
			branch.alternatives.include(current())
			load(mode0ObjectEnvelope{})
			continue
		case mode0BranchEnd:
			branch := &branches[len(branches)-1]
			branch.alternatives.include(current())
			load(branch.prefix.add(branch.alternatives))
			branches = branches[:len(branches)-1]
			continue
		}
		call := op.call
		if op.atlasOnly || op.allocationOnly {
			continue
		}
		copies := op.copies
		if copies < 1 {
			copies = 1
		}
		switch op.name {
		case "spr":
			id := mode0LiteralInt(call.Args[0])
			w, h := op.sprW, op.sprH
			if w < 1 {
				w = 1
			}
			if h < 1 {
				h = 1
			}
			packed := planner.use(id, mode0SprCallPackedCells(call))
			entries := w * h
			if packed {
				entries = 1
			}
			budget.OAMEntries += entries * copies
			yExpr := call.Args[2]
			if cameraRebase {
				yExpr = nil
			}
			for i := 0; i < copies; i++ {
				addMode0SpriteLineProfile(&staticCycles, &dynamicCycles, yExpr, w, h, packed)
			}
		case "sspr":
			w, h := op.sprW, op.sprH
			if w < 1 {
				w = mode0LiteralInt(call.Args[2]) / 8
			}
			if h < 1 {
				h = mode0LiteralInt(call.Args[3]) / 8
			}
			id := 0
			if op.lastID >= 0 && w > 0 && h > 0 {
				id = op.lastID - (h-1)*cols - w + 1
			} else {
				sx := mode0LiteralInt(call.Args[0])
				sy := mode0LiteralInt(call.Args[1])
				id = (sy/8)*cols + sx/8
			}
			packed := planner.use(id, mode0SSprCallPackedCells(call))
			entries := w * h
			if packed {
				entries = 1
			}
			budget.OAMEntries += entries * copies
			yExpr := call.Args[5]
			if cameraRebase {
				yExpr = nil
			}
			for i := 0; i < copies; i++ {
				addMode0SpriteLineProfile(&staticCycles, &dynamicCycles, yExpr, w, h, packed)
			}
		case "pspr":
			entries := op.psprParts
			if entries < 0 {
				entries = 0
			}
			budget.OAMEntries += entries * copies
			var yExpr luaparser.Expr
			if call != nil && len(call.Args) > 2 && !cameraRebase {
				yExpr = call.Args[2]
			}
			profile := mode0PoseLineProfile(op, opts)
			for i := 0; i < copies; i++ {
				mergeMode0LineProfile(&staticCycles, &dynamicCycles, yExpr, &profile)
			}
		case "textbatch":
			r := op.textRect
			w, h, _, _ := runtimeapi.Mode0TextSurfacePlan(r[2]-r[0], r[3]-r[1])
			objects := runtimeapi.Mode0TextSurfaceObjectBound(r[2]-r[0], r[3]-r[1])
			budget.OAMEntries += objects * copies
			budget.TextEntries += objects * copies
			for row := 0; row < (r[3]-r[1]+h-1)/h; row++ {
				addMode0ProfileRun(&staticCycles, r[1]+row*h, h, ((r[2]-r[0]+w-1)/w)*w*copies)
			}
		case "print":
			entries, ok := mode0PrintOAMEntries(call, op.printKind)
			if !ok {
				continue
			}
			if packedText {
				blocks, _ := mode0PackedTextBounds(entries, op.screenX, opts.Font.CharAdvance())
				budget.OAMEntries += blocks * copies
				budget.TextEntries += blocks * copies
				profile, dynamic := mode0PackedTextProfile(entries, op.screenX, op.screenY, opts.Font.CharAdvance())
				dynamicCycles += dynamic * copies
				for line, cost := range profile {
					staticCycles[line] += cost * copies
				}
				continue
			}
			budget.OAMEntries += entries * copies
			budget.TextEntries += entries * copies
			for i := 0; i < copies; i++ {
				addMode0TextLineProfile(&staticCycles, &dynamicCycles, call.Args[1], call.Args[2], entries, textXDynamic || cameraRebase, opts.Font, call.Args[0])
			}
		}
	}

	_ = unbounded
	for _, cycles := range staticCycles {
		if total := cycles + dynamicCycles; total > budget.MaxLineCycles {
			budget.MaxLineCycles = total
		}
	}
	keys := mode0TextAtlasKeysForOps(ops)
	if len(keys) == 0 {
		keys = mode0TextAtlasKeysForDraw(draw)
	}
	for _, key := range keys {
		budget.TextTiles += runtimeapi.Mode0GlyphTileCount(opts.Font, rune(key>>8))
	}
	return budget
}

// Alternative paths need separate maxima for entry counts and every hardware
// scanline. A branch with fewer objects can still have a greater line cost.
type mode0ObjectEnvelope struct {
	entries, text int
	lines         [mode0OBJCoordinatePeriod]int
}

type mode0BranchCost struct {
	prefix, alternatives mode0ObjectEnvelope
}

func (e *mode0ObjectEnvelope) include(other mode0ObjectEnvelope) {
	e.entries = max(e.entries, other.entries)
	e.text = max(e.text, other.text)
	for line, cycles := range other.lines {
		e.lines[line] = max(e.lines[line], cycles)
	}
}

func (e mode0ObjectEnvelope) add(other mode0ObjectEnvelope) mode0ObjectEnvelope {
	e.entries += other.entries
	e.text += other.text
	for line, cycles := range other.lines {
		e.lines[line] += cycles
	}
	return e
}

func mode0BranchPackingGuaranteed(ops []mode0DrawOp, opts Options) bool {
	hasBranch := false
	for _, op := range ops {
		if op.name == mode0BranchStart {
			hasBranch = true
			break
		}
	}
	if !hasBranch {
		return true
	}
	planner := mode0PackingBudgetPlanner{enabled: true}
	cols := opts.SheetW / 8
	for _, op := range ops {
		if op.call == nil {
			continue
		}
		id, cells := 0, 0
		switch op.name {
		case "spr":
			id = mode0LiteralInt(op.call.Args[0])
			cells = mode0SprCallPackedCells(op.call)
		case "sspr":
			id = mode0LiteralInt(op.call.Args[1])/8*cols + mode0LiteralInt(op.call.Args[0])/8
			cells = mode0SSprCallPackedCells(op.call)
		}
		if (cells == 2 || cells == 4) && !planner.use(id, cells) {
			return false
		}
	}
	return true
}

// Take the maximum at each line over every reachable pose and facing, rather
// than incorrectly placing every 8x8 part on the pose's origin scanline.
func mode0PoseLineProfile(op mode0DrawOp, opts Options) (worst [mode0OBJCoordinatePeriod]int) {
	flips := []bool{false}
	if op.call != nil && len(op.call.Args) > 4 {
		if flag, ok := unparenExpr(op.call.Args[4]).(*luaparser.BoolExpr); ok {
			flips = []bool{flag.Value}
		} else {
			flips = []bool{false, true}
		}
	}
	for _, id := range op.psprIDs {
		if id < 0 || id >= len(opts.PoseIndex) {
			continue
		}
		pose := opts.PoseIndex[id]
		start, end := int(pose.Start), int(pose.Start)+int(pose.Count)
		if start < 0 || end < start || end > len(opts.PoseParts) {
			continue
		}
		objects, _ := runtimeapi.BuildPoseOBJPlan(opts.PoseParts[start:end])
		for _, flip := range flips {
			var profile [mode0OBJCoordinatePeriod]int
			for _, object := range objects {
				y := int(object.Y)
				if flip {
					y = -y - int(object.Height)
				}
				addMode0ProfileRun(&profile, y, int(object.Height), int(object.Width))
			}
			for line, cycles := range profile {
				worst[line] = max(worst[line], cycles)
			}
		}
	}
	return worst
}

func mode0DrawOpsRebaseCameraBetweenObjects(ops []mode0DrawOp) bool {
	seenObject := false
	cameraAfterObject := false
	for _, op := range ops {
		if op.name == "camera" && seenObject {
			cameraAfterObject = true
		}
		if op.name != "spr" && op.name != "sspr" && op.name != "pspr" && op.name != "print" {
			continue
		}
		if cameraAfterObject {
			return true
		}
		seenObject = true
	}
	return false
}

func addMode0TextLineProfile(staticCycles *[mode0OBJCoordinatePeriod]int, dynamicCycles *int,
	xExpr, yExpr luaparser.Expr, entries int, dynamicX bool, font *runtimeapi.Font, textExpr luaparser.Expr,
) {
	if entries <= 0 {
		return
	}
	x, xStatic := mode0StaticRuntimeInt(xExpr)
	if dynamicX || !xStatic {
		// An unknown horizontal phase can make every glyph occupy one scanline.
		*dynamicCycles += entries * 8
		return
	}
	text, _ := unparenExpr(textExpr).(*luaparser.StringExpr)
	var chars []rune
	if text != nil {
		chars = []rune(text.Value)
	}
	numberHeight := 16
	if text == nil {
		for i := range mode0PrintNumberCharset {
			numberHeight = max(numberHeight, 8*runtimeapi.Mode0GlyphTileCount(font, rune(mode0PrintNumberCharset[i])))
		}
	}
	var profile [mode0OBJCoordinatePeriod]int
	sx, sy := x, 0
	left := sx
	if left < 0 {
		left = 0
	}
	advance := font.CharAdvance()
	for index := 0; index < entries; index++ {
		if sx+advance > mode0ScreenWidth && sx > left {
			sx = left
			sy += mode0TextLineHeight
		}
		height := numberHeight
		if text != nil && index < len(chars) {
			height = 8 * runtimeapi.Mode0GlyphTileCount(font, chars[index])
		}
		addMode0ProfileRun(&profile, sy, height, 8)
		sx += advance
	}
	mergeMode0LineProfile(staticCycles, dynamicCycles, yExpr, &profile)
}

func mode0LiteralInt(expr luaparser.Expr) int {
	value, _ := staticNumberLiteral(expr)
	return int(value)
}

func mode0SprCallCells(call *luaparser.CallExpr) (int, int) {
	w, h := 1, 1
	if call == nil {
		return w, h
	}
	if len(call.Args) > 3 {
		if n := mode0LiteralInt(call.Args[3]); n >= 1 {
			w = n
		}
	}
	if len(call.Args) > 4 {
		if n := mode0LiteralInt(call.Args[4]); n >= 1 {
			h = n
		}
	}
	return w, h
}

func addMode0SpriteLineProfile(staticCycles *[mode0OBJCoordinatePeriod]int, dynamicCycles *int,
	yExpr luaparser.Expr, w, h int, packed bool,
) {
	if packed {
		addMode0LineRun(staticCycles, dynamicCycles, yExpr, 0, h*8, w*8)
		return
	}
	var profile [mode0OBJCoordinatePeriod]int
	for row := 0; row < h; row++ {
		addMode0ProfileRun(&profile, row*8, 8, w*8)
	}
	mergeMode0LineProfile(staticCycles, dynamicCycles, yExpr, &profile)
}

func addMode0LineRun(staticCycles *[mode0OBJCoordinatePeriod]int, dynamicCycles *int,
	yExpr luaparser.Expr, offset, height, cycles int,
) {
	var profile [mode0OBJCoordinatePeriod]int
	addMode0ProfileRun(&profile, offset, height, cycles)
	mergeMode0LineProfile(staticCycles, dynamicCycles, yExpr, &profile)
}

func addMode0ProfileRun(profile *[mode0OBJCoordinatePeriod]int, offset, height, cycles int) {
	if profile == nil || height <= 0 || cycles <= 0 {
		return
	}
	for line := 0; line < height; line++ {
		profile[(offset+line)&(mode0OBJCoordinatePeriod-1)] += cycles
	}
}

func mergeMode0LineProfile(staticCycles *[mode0OBJCoordinatePeriod]int, dynamicCycles *int,
	yExpr luaparser.Expr, profile *[mode0OBJCoordinatePeriod]int,
) {
	if y, ok := mode0StaticY(yExpr); ok {
		for line, cycles := range profile {
			staticCycles[(line+y)&(mode0OBJCoordinatePeriod-1)] += cycles
		}
		return
	}
	peak := 0
	for _, cycles := range profile {
		if cycles > peak {
			peak = cycles
		}
	}
	*dynamicCycles += peak
}

func mode0StaticY(expr luaparser.Expr) (int, bool) {
	value, literal := mode0StaticRuntimeInt(expr)
	if !literal {
		return 0, false
	}
	value %= mode0OBJCoordinatePeriod
	if value < 0 {
		value += mode0OBJCoordinatePeriod
	}
	return value, true
}

// mode0StaticRuntimeInt mirrors literal lowering to the runtime's signed
// 16:16 Number before Int() performs its arithmetic shift. Flooring the source
// float first is wrong near fixed-point quantization boundaries.
func mode0StaticRuntimeInt(expr luaparser.Expr) (int, bool) {
	value, literal := staticNumberLiteral(expr)
	if !literal || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	fixed := fixedNumberLiteral(value)
	return int(fixed >> 16), true
}
