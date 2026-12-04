package transpiler

import (
	"math"
	"sort"
	"unicode/utf8"

	"github.com/drpaneas/mtile/internal/luaparser"
	runtimeapi "github.com/drpaneas/mtile/runtime"
)

const (
	// mode0PrintNumberCharset is formatNumber's decimal alphabet. Minus, dot,
	// and digits cover every Tostr(number, false) layout the runtime emits.
	mode0PrintNumberCharset = "-.0123456789"
	// mode0PrintNumberOAMEntries is the conservative occurrence budget for one
	// print(number). formatNumber's widest decimal form is 11 characters
	// (-65535.9999); 12 leaves a one-glyph spare for the same 16.16 layout.
	mode0PrintNumberOAMEntries = 12
)

type mode0TextAtlas struct {
	keys  []uint32
	tiles []uint32
}

func mode0TextPhysicalTiles(keys []uint32, opts Options) int {
	count := 0
	for _, key := range keys {
		count += runtimeapi.Mode0GlyphTileCount(opts.Font, rune(key>>8))
	}
	if len(opts.PoseVariantNames) > 0 {
		count = (count + 1) / 2
	}
	return count
}

func mode0TextBaseForOps(ops []mode0DrawOp, opts Options) int {
	if mode0PackedText(ops, opts) {
		return mode0TextPackedBase(ops, opts)
	}
	keys := mode0TextAtlasKeysForOps(ops)
	if len(keys) == 0 {
		return runtimeapi.Mode0ObjectTileLimit
	}
	return runtimeapi.Mode0TextBase(mode0TextPhysicalTiles(keys, opts))
}

// Ordinary packed sprites use a fixed cache at 416..447. A larger text bank
// takes precedence; those sprites retain their exact per-cell representation.
func mode0TextOverlapsPacking(chunk *luaparser.Chunk, opts Options) bool {
	seen := map[uint32]bool{}
	mode0EachStmt(chunk, func(stmt luaparser.Stmt) {
		collectStmtExprs(stmt, func(expr luaparser.Expr) {
			call, ok := expr.(*luaparser.CallExpr)
			if !ok {
				return
			}
			name, ok := callKey(call)
			if !ok || name != "print" || len(call.Args) != 4 {
				return
			}
			kind := mode0PrintTextComposite
			if _, ok := unparenExpr(call.Args[0]).(*luaparser.StringExpr); ok {
				kind = mode0PrintTextString
			}
			internMode0PrintCall(call, kind, seen)
		})
	})
	return mode0TextPhysicalTiles(sortedMode0TextKeys(seen), opts) > runtimeapi.Mode0TextTileCount
}

type mode0PrintTextKind uint8

const (
	mode0PrintTextInvalid mode0PrintTextKind = iota
	mode0PrintTextEmpty
	mode0PrintTextString
	mode0PrintTextNumber
	mode0PrintTextComposite
)

func classifyMode0PrintText(expr luaparser.Expr, eval *mode0NumEval, env mode0NumEnv, names map[string]bool) mode0PrintTextKind {
	switch x := unparenExpr(expr).(type) {
	case *luaparser.StringExpr:
		for _, ch := range x.Value {
			if ch < 32 || ch == 127 {
				return mode0PrintTextInvalid
			}
		}
		if len(x.Value) == 0 {
			return mode0PrintTextEmpty
		}
		return mode0PrintTextString
	default:
		if x, ok := unparenExpr(expr).(*luaparser.BinaryExpr); ok && x.Op == luaparser.OpConcat {
			if classifyMode0PrintText(x.Left, eval, env, names) != mode0PrintTextInvalid && classifyMode0PrintText(x.Right, eval, env, names) != mode0PrintTextInvalid {
				return mode0PrintTextComposite
			}
		}
		if x, ok := unparenExpr(expr).(*luaparser.CallExpr); ok {
			if name, ok := callKey(x); ok && name == "tostr" && len(x.Args) == 1 && mode0PrintAlwaysNumber(x.Args[0], eval, env, names) {
				return mode0PrintTextComposite
			}
		}
		if mode0PrintAlwaysNumber(expr, eval, env, names) {
			return mode0PrintTextNumber
		}
		return mode0PrintTextInvalid
	}
}

func (g *generator) mode0HeaplessPrintNumber(expr luaparser.Expr) bool {
	if g == nil || g.opts.Renderer != RendererMode0 {
		return false
	}
	if g.exprNumber(expr) {
		return true
	}
	return mode0PrintAlwaysNumber(expr, nil, nil, mode0NumericNames(g.chunk))
}

func mode0PrintAlwaysNumber(expr luaparser.Expr, eval *mode0NumEval, env mode0NumEnv, names map[string]bool) bool {
	if expr == nil {
		return false
	}
	if width, _ := mode0CounterWidth(expr); width > 0 {
		return true
	}
	if eval != nil {
		if _, ok := eval.nums(expr, env); ok {
			return true
		}
		if _, _, ok := eval.interval(expr, env); ok {
			return true
		}
	}
	switch x := unparenExpr(expr).(type) {
	case *luaparser.NumberExpr:
		return true
	case *luaparser.VarExpr:
		if env != nil && len(env[x.Name]) > 0 {
			return true
		}
		return names[x.Name]
	case *luaparser.UnaryExpr:
		if x.Op == luaparser.OpNot {
			return false
		}
		if x.Op == luaparser.OpLength {
			return true
		}
		return mode0PrintAlwaysNumber(x.Expr, eval, env, names)
	case *luaparser.BinaryExpr:
		if !mode0PrintArithmeticOp(x.Op) {
			return false
		}
		return mode0PrintAlwaysNumber(x.Left, eval, env, names) && mode0PrintAlwaysNumber(x.Right, eval, env, names)
	case *luaparser.CallExpr:
		name, ok := callKey(x)
		if !ok {
			return false
		}
		switch name {
		case "save_get", "save_read", "save_write":
			// Save reads/statuses are always numbers, including invalid-index
			// zero and negative error codes. Arguments need not be numeric.
			return true
		case "tostr", "chr", "sub":
			return false
		case "flr", "ceil", "abs", "sgn", "min", "max", "mid", "sin", "cos", "atan2", "sqrt", "rnd",
			"band", "bor", "bxor", "bnot", "shl", "shr", "lshr", "rotl", "rotr", "t", "time", "stat", "tonum", "mget", "ord":
			for _, arg := range x.Args {
				if !mode0PrintAlwaysNumber(arg, eval, env, names) {
					return false
				}
			}
			return true
		default:
			return false
		}
	default:
		return false
	}
}

// flr(mid(lo, value, hi)) prints a bounded integer. Both the
// monomorphic and boxed mid builtin supply numbers (the boxed fallback
// converts a nonnumber to zero). Only exact 16.16 endpoints qualify.
func mode0CounterWidth(expr luaparser.Expr) (width int, signed bool) {
	floor, ok := unparenExpr(expr).(*luaparser.CallExpr)
	if !ok || len(floor.Args) != 1 {
		return 0, false
	}
	if name, _ := callKey(floor); name != "flr" {
		return 0, false
	}
	mid, ok := unparenExpr(floor.Args[0]).(*luaparser.CallExpr)
	if !ok || len(mid.Args) != 3 {
		return 0, false
	}
	if name, _ := callKey(mid); name != "mid" {
		return 0, false
	}
	lo, lok := staticNumberLiteral(mid.Args[0])
	hi, hok := staticNumberLiteral(mid.Args[2])
	if !lok || !hok || lo < -32768 || lo > hi || hi > 32767 || math.Trunc(lo) != lo || math.Trunc(hi) != hi {
		return 0, false
	}
	for _, endpoint := range [2]int{int(lo), int(hi)} {
		chars := 1
		if endpoint < 0 {
			chars++
			endpoint = -endpoint
		}
		for endpoint >= 10 {
			chars++
			endpoint /= 10
		}
		width = max(width, chars)
	}
	return width, lo < 0
}

func mode0NumericNames(chunk *luaparser.Chunk) map[string]bool {
	assigns := mode0VarAssigns(chunk)
	numeric := map[string]bool{}
	for {
		changed := false
		for name, exprs := range assigns {
			if numeric[name] || len(exprs) == 0 {
				continue
			}
			assumed := cloneMode0PrintNames(numeric)
			assumed[name] = true
			hasSeed := false
			ok := true
			for _, expr := range exprs {
				if mode0PrintAlwaysNumber(expr, nil, nil, numeric) {
					hasSeed = true
				}
				if !mode0PrintAlwaysNumber(expr, nil, nil, assumed) {
					ok = false
					break
				}
			}
			if ok && hasSeed {
				numeric[name] = true
				changed = true
			}
		}
		if !changed {
			return numeric
		}
	}
}

func mode0VarAssigns(chunk *luaparser.Chunk) map[string][]luaparser.Expr {
	assigns := map[string][]luaparser.Expr{}
	mode0EachStmt(chunk, func(stmt luaparser.Stmt) {
		assign, ok := stmt.(*luaparser.AssignStmt)
		if !ok {
			return
		}
		for i, target := range assign.Targets {
			variable, ok := target.(*luaparser.VarExpr)
			if !ok {
				continue
			}
			var value luaparser.Expr
			if i < len(assign.Values) {
				value = assign.Values[i]
			}
			assigns[variable.Name] = append(assigns[variable.Name], value)
		}
	})
	return assigns
}

func mode0EachStmt(chunk *luaparser.Chunk, visit func(luaparser.Stmt)) {
	if chunk == nil {
		return
	}
	var walk func(*luaparser.Block)
	walk = func(block *luaparser.Block) {
		if block == nil {
			return
		}
		for _, stmt := range block.Body {
			visit(stmt)
			switch s := stmt.(type) {
			case *luaparser.FunctionDeclStmt:
				walk(s.Body)
			case *luaparser.DoStmt:
				walk(s.Body)
			case *luaparser.IfStmt:
				walk(s.Then)
				for _, branch := range s.ElseIf {
					walk(branch.Body)
				}
				walk(s.Else)
			case *luaparser.NumericForStmt:
				walk(s.Body)
			case *luaparser.GenericForStmt:
				walk(s.Body)
			case *luaparser.WhileStmt:
				walk(s.Body)
			case *luaparser.RepeatStmt:
				walk(s.Body)
			}
		}
	}
	walk(&luaparser.Block{Body: chunk.Body})
}

func cloneMode0PrintNames(names map[string]bool) map[string]bool {
	out := make(map[string]bool, len(names))
	for name, ok := range names {
		if ok {
			out[name] = true
		}
	}
	return out
}

func mode0PrintArithmeticOp(op luaparser.Operator) bool {
	switch op {
	case luaparser.OpBitOr, luaparser.OpBitXor, luaparser.OpBitAnd,
		luaparser.OpShiftL, luaparser.OpShiftR, luaparser.OpShiftRLogical,
		luaparser.OpRotateL, luaparser.OpRotateR,
		luaparser.OpAdd, luaparser.OpSubtract, luaparser.OpMultiply,
		luaparser.OpDivide, luaparser.OpIntegerDivide, luaparser.OpModulo, luaparser.OpPower:
		return true
	default:
		return false
	}
}

func mode0PrintOAMEntries(call *luaparser.CallExpr, kind mode0PrintTextKind) (int, bool) {
	if call == nil || len(call.Args) != 4 {
		return 0, false
	}
	switch kind {
	case mode0PrintTextEmpty:
		return 0, true
	case mode0PrintTextString:
		text, _ := unparenExpr(call.Args[0]).(*luaparser.StringExpr)
		if text == nil {
			return 0, false
		}
		return utf8.RuneCountInString(text.Value), true
	case mode0PrintTextNumber:
		if width, _ := mode0CounterWidth(call.Args[0]); width > 0 {
			return width, true
		}
		if call, ok := unparenExpr(call.Args[0]).(*luaparser.CallExpr); ok {
			if name, ok := callKey(call); ok && (name == "flr" || name == "ceil") {
				return 6, true
			}
		}
		return mode0PrintNumberOAMEntries, true
	case mode0PrintTextComposite:
		return mode0PrintExprEntries(call.Args[0]), true
	default:
		return 0, false
	}
}

// A concat has a finite width when each leaf is a literal or a proven number.
// Keep the original Lua evaluation and allocation behavior; this is only a
// rendering-resource proof, not a rewrite of the expression.
func mode0PrintExprEntries(expr luaparser.Expr) int {
	switch x := unparenExpr(expr).(type) {
	case *luaparser.StringExpr:
		return utf8.RuneCountInString(x.Value)
	case *luaparser.BinaryExpr:
		if x.Op == luaparser.OpConcat {
			return mode0PrintExprEntries(x.Left) + mode0PrintExprEntries(x.Right)
		}
	}
	return mode0PrintNumberOAMEntries
}

func internMode0PrintCall(call *luaparser.CallExpr, kind mode0PrintTextKind, seen map[uint32]bool) {
	if call == nil || len(call.Args) != 4 || seen == nil {
		return
	}
	colorValue, literal := staticNumberLiteral(call.Args[3])
	if !literal || colorValue != math.Trunc(colorValue) || colorValue < 1 || colorValue > 255 {
		return
	}
	color := byte(colorValue)
	intern := func(ch rune) {
		if ch < 32 || ch == 127 {
			return
		}
		seen[runtimeapi.Mode0TextGlyphKey(ch, color)] = true
	}
	switch kind {
	case mode0PrintTextString:
		text, _ := unparenExpr(call.Args[0]).(*luaparser.StringExpr)
		if text == nil {
			return
		}
		for _, ch := range text.Value {
			intern(ch)
		}
	case mode0PrintTextNumber:
		alphabet := mode0PrintNumberCharset
		if width, signed := mode0CounterWidth(call.Args[0]); width > 0 {
			alphabet = "0123456789"
			if signed {
				intern('-')
			}
		}
		for _, ch := range alphabet {
			intern(ch)
		}
	case mode0PrintTextComposite:
		var walk func(luaparser.Expr)
		walk = func(expr luaparser.Expr) {
			switch x := unparenExpr(expr).(type) {
			case *luaparser.StringExpr:
				for _, ch := range x.Value {
					intern(ch)
				}
			case *luaparser.BinaryExpr:
				if x.Op == luaparser.OpConcat {
					walk(x.Left)
					walk(x.Right)
					return
				}
				for _, ch := range mode0PrintNumberCharset {
					intern(ch)
				}
			default:
				for _, ch := range mode0PrintNumberCharset {
					intern(ch)
				}
			}
		}
		walk(call.Args[0])
	}
}

func sortedMode0TextKeys(seen map[uint32]bool) []uint32 {
	keys := make([]uint32, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func atlasFromMode0TextKeys(keys []uint32, fonts ...*runtimeapi.Font) mode0TextAtlas {
	font := runtimeapi.DefaultFont()
	if len(fonts) > 0 && fonts[0] != nil {
		font = fonts[0]
	}
	atlas := mode0TextAtlas{keys: keys, tiles: make([]uint32, 0, len(keys)*32)}
	for _, key := range keys {
		tile := runtimeapi.BuildMode0GlyphTileWithFont(font, rune(key>>8), byte(key))
		for offset := 0; offset < runtimeapi.Mode0GlyphTileCount(font, rune(key>>8))*64; offset += 4 {
			atlas.tiles = append(atlas.tiles,
				uint32(tile[offset])|uint32(tile[offset+1])<<8|uint32(tile[offset+2])<<16|uint32(tile[offset+3])<<24)
		}
	}
	return atlas
}

// mode0TextAtlasKeysForDraw returns the unique glyph/color tiles reachable from
// direct _draw print statements. Renderer selection also walks helpers; generate
// uses mode0TextAtlasKeysForOps so helper print(number) intern the digit bank.
func mode0TextAtlasKeysForDraw(draw *luaparser.FunctionDeclStmt) []uint32 {
	if draw == nil {
		return nil
	}
	seen := make(map[uint32]bool)
	for _, stmt := range draw.Body.Body {
		callStmt, ok := stmt.(*luaparser.CallStmt)
		if !ok {
			continue
		}
		name, ok := callKey(callStmt.Call)
		if !ok || name != "print" || len(callStmt.Call.Args) == 0 {
			continue
		}
		internMode0PrintCall(callStmt.Call, classifyMode0PrintText(callStmt.Call.Args[0], nil, nil, nil), seen)
	}
	return sortedMode0TextKeys(seen)
}

func mode0TextAtlasKeysForOps(ops []mode0DrawOp) []uint32 {
	seen := make(map[uint32]bool)
	for _, op := range ops {
		if op.name != "print" {
			continue
		}
		internMode0PrintCall(op.call, op.printKind, seen)
	}
	return sortedMode0TextKeys(seen)
}

func buildMode0TextAtlas(draw *luaparser.FunctionDeclStmt) mode0TextAtlas {
	return atlasFromMode0TextKeys(mode0TextAtlasKeysForDraw(draw))
}

func buildMode0TextAtlasForSource(chunk *luaparser.Chunk, draw *luaparser.FunctionDeclStmt, opts Options) mode0TextAtlas {
	if chunk != nil && draw != nil {
		if ops, _, err := mode0WalkDraw(chunk, draw, newMode0SpriteIDAnalysis(chunk), opts); err == nil {
			return atlasFromMode0TextKeys(mode0TextAtlasKeysForOps(ops), opts.Font)
		}
	}
	return atlasFromMode0TextKeys(mode0TextAtlasKeysForDraw(draw), opts.Font)
}
