package transpiler

import (
	"fmt"
	"slices"

	"github.com/drpaneas/mtile/internal/luaparser"
	rt "github.com/drpaneas/mtile/runtime"
)

type scenePrintPlan struct {
	text    string
	color   byte // Zero uses the ordinary print path.
	literal bool
}

// Static registration and argument sequencing must agree on whether the
// literal is entirely represented by the bank's immutable glyph atlas.
func (g *generator) planScenePrint(args []luaparser.Expr) scenePrintPlan {
	if !g.opts.Mode0SceneBank || !g.opts.Mode0Text || g.opts.DisableLiteralPrintSpecialization || len(args) != 4 {
		return scenePrintPlan{}
	}
	color, ok := staticNumberLiteral(args[3])
	if !ok || color < 1 || color > 255 || color != float64(byte(color)) {
		return scenePrintPlan{}
	}
	text := "0123456789"
	literal, isLiteral := unparenExpr(args[0]).(*luaparser.StringExpr)
	if isLiteral {
		text = literal.Value
		if len(text) > rt.MaxStringBytes {
			// Keep the source-positioned static string length diagnostic.
			return scenePrintPlan{}
		}
	} else if width, signed := mode0CounterWidth(args[0]); signed || width < 1 || width > 3 {
		return scenePrintPlan{}
	}
	if g.sceneGlyphCodes == nil {
		g.sceneGlyphCodes = make(map[uint32]uint16, len(g.mode0TextKeys))
		tile := rt.Mode0TextBase(len(g.mode0TextTiles) / 16)
		for _, key := range g.mode0TextKeys {
			count := rt.Mode0GlyphTileCount(g.opts.Font, rune(key>>8))
			g.sceneGlyphCodes[key] = uint16(tile*2) | uint16(count-1)<<15
			tile += count
		}
	}
	for _, ch := range text {
		// Unreachable helpers need not have atlas entries.
		if _, ok := g.sceneGlyphCodes[rt.Mode0TextGlyphKey(ch, byte(color))]; !ok {
			return scenePrintPlan{}
		}
	}
	return scenePrintPlan{text: text, color: byte(color), literal: isLiteral}
}

// Each run keeps the original one-OBJ-per-rune and painter-order proofs.
func (g *generator) scenePrintCall(plan scenePrintPlan, arg func(int) string) string {
	var codes []uint16
	for _, ch := range plan.text {
		codes = append(codes, g.sceneGlyphCodes[rt.Mode0TextGlyphKey(ch, plan.color)])
	}
	id := slices.IndexFunc(g.sceneTextRuns, func(other []uint16) bool { return slices.Equal(other, codes) })
	if id < 0 {
		id = len(g.sceneTextRuns)
		g.sceneTextRuns = append(g.sceneTextRuns, codes)
	}
	// The color has a sequenced temporary, but the run uses its constant.
	g.pending = append(g.pending, "_ = "+arg(3))
	if plan.literal {
		return fmt.Sprintf("c.PrintSceneRun(sceneText%d[:],%s,%s,%d)", id, arg(1), arg(2), plan.color)
	}
	return fmt.Sprintf("c.PrintSceneCounter(%s.Int(),&sceneText%d,%s,%s,%d)", arg(0), id, arg(1), arg(2), plan.color)
}
