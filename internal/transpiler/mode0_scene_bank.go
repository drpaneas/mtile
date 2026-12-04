package transpiler

import (
	"encoding/binary"
	"fmt"

	"github.com/drpaneas/mtile/internal/luaparser"
)

func validateSceneCalls(chunk *luaparser.Chunk, opts Options) error {
	var err error
	inspect := func(expr luaparser.Expr) {
		call, ok := expr.(*luaparser.CallExpr)
		if !ok || err != nil {
			return
		}
		if name, _ := callKey(call); name != "scene" {
			return
		}
		if !opts.Mode0SceneBank || opts.Renderer != RendererMode0 {
			err = mode0CallError(call, "M0_SCENE_RENDERER", "scene() requires a forced Mode 0 scene project")
			return
		}
		if len(call.Args) == 1 {
			if literal, ok := unparenExpr(call.Args[0]).(*luaparser.StringExpr); ok {
				if _, present := opts.Mode0SceneIDs[literal.Value]; !present {
					err = mode0CallError(call, "M0_SCENE_UNKNOWN", fmt.Sprintf("no scene named %q", literal.Value))
				}
				return
			}
		}
		err = mode0CallError(call, "M0_SCENE_ARGUMENT", "scene() requires a literal scene name")
	}
	for _, stmt := range chunk.Body {
		if fn, ok := stmt.(*luaparser.FunctionDeclStmt); ok {
			for _, body := range fn.Body.Body {
				collectStmtExprs(body, inspect)
			}
		} else {
			collectStmtExprs(stmt, inspect)
		}
	}
	return err
}

func sceneTextPackingError(chunk *luaparser.Chunk, reason string) error {
	call := newMode0CallGraph(chunk).firstBuiltinFromFunction("_draw", "print")
	return mode0CallError(call, "M0_SCENE_TEXT_PACKED", "scene groups support only ROM glyph atlases for print(). "+reason)
}

func (g *generator) validateSceneBank() error {
	if !g.opts.Mode0SceneBank {
		return nil
	}
	if g.opts.FrameClock != "display" || !g.opts.MapStreaming || g.sheetMutable || g.heapEnabled ||
		len(g.opts.TileLinks) != 0 || (chunkCallsBuiltin(g.chunk, "spr") || chunkCallsBuiltin(g.chunk, "sspr")) || g.opts.Debug {
		return fmt.Errorf("transpiler: %s: [M0_SCENE_ASSETS] scene banks require the display clock, a streamed map and immutable sheets with heapless maps, poses and text", g.chunk.Pos())
	}
	return nil
}

func (g *generator) renderSceneBank(b *sourceBuilder) {
	g.renderAssetImage(b)
	for i, codes := range g.sceneTextRuns {
		b.line("//go:section .rodata")
		b.line(fmt.Sprintf("var sceneText%d = [%d]uint16{%s}", i, len(codes), u16Literal(codes, len(codes))))
	}
	var background []uint32
	var entries []uint16
	if limit := SceneBGCapacity(g.opts.Mode0Layers); g.opts.Mode0Layers != 0 && g.spriteN > limit {
		plan := packMode0Background(g.opts.Sheet, g.opts.SheetW/8, g.opts.SheetH/8, limit, mode0BackgroundTargets(g.chunk, g.opts))
		if plan == nil {
			g.err = fmt.Errorf("transpiler: cannot reproduce the proven Mode 0 background packing")
			return
		}
		background, entries = plan.words, plan.entries
	} else if g.opts.Mode0Layers != 0 {
		background = make([]uint32, g.spriteN*16)
		for id, slot := range g.sheetIndex {
			// Tile zero remains the blank reserved by the ordinary Mode 0 loader.
			if id == 0 || slot == 0 {
				continue
			}
			start := (int(slot) - 1) * 64
			for i := 0; i < 16; i++ {
				background[id*16+i] = binary.LittleEndian.Uint32(g.sheetCompact[start+i*4:])
			}
		}
	}
	g.sceneBGTileCount = len(background) / 16
	plan := mode0BackgroundPlan{words: background, entries: entries}
	if g.opts.SceneBackgrounds != nil {
		g.collectSceneBackground(plan, mode0BackgroundTargets(g.chunk, g.opts))
	} else {
		renderSceneBackground(b, plan)
	}
	base, tiles := g.poseOBJStageWindow()
	b.line("var Assets = rt.Mode0SceneAssets{")
	b.line("Image: &cartImage, Font: &projectFontROM, Palette: &paletteROM, Background: sceneBackgroundROM[:], BGTileEntries: sceneBGEntriesROM[:],")
	b.line(fmt.Sprintf("PoseStageBase: %d, PoseStageWords: %d, NeedsSave: %t,", base, tiles*16, g.saveEnabled()))
	// All Lua function bodies are emitted before the scene assets.
	b.line(fmt.Sprintf("FlagsReadOnly: %t,", !g.flagsMutable))
	if len(g.mode0TextKeys) != 0 {
		b.line("TextKeys: mode0TextKeysROM[:], TextTiles: mode0TextTilesROM[:],")
	}
	b.line("}")
	b.line("func InitAudio(ctx *rt.Context) {")
	g.renderAudioInit(b)
	b.line("}")
	b.line("func StartAudio() {")
	g.renderAudioStart(b)
	b.line("}")
	b.line("func PresentAudio() {")
	b.line("}")
}
