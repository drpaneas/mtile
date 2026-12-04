package transpiler

import (
	"github.com/drpaneas/mtile/internal/luaparser"
	rt "github.com/drpaneas/mtile/runtime"
)

// Consecutive positioned literals are one transparent text surface. No draw,
// camera change, branch, or user call may be moved across this boundary.
func mode0TextGroups(chunk *luaparser.Chunk, ops []mode0DrawOp, advance int) map[*luaparser.CallExpr]int {
	groups := map[*luaparser.CallExpr]int{}
	next := 0
	mode0EachStmt(chunk, func(stmt luaparser.Stmt) {
		fn, ok := stmt.(*luaparser.FunctionDeclStmt)
		if !ok {
			return
		}
		var calls []*luaparser.CallExpr
		seen, valid := false, true
		var walk func([]luaparser.Stmt)
		walk = func(stmts []luaparser.Stmt) {
			for _, stmt := range stmts {
				switch s := stmt.(type) {
				case *luaparser.CallStmt:
					name, _ := callKey(s.Call)
					if name == "print" && len(s.Call.Args) == 4 {
						_, xok := mode0StaticRuntimeInt(s.Call.Args[1])
						_, yok := mode0StaticRuntimeInt(s.Call.Args[2])
						if !xok || !yok {
							valid = false
						}
						seen = true
						calls = append(calls, s.Call)
					} else if seen || (name != "pspr" && name != "anim" && name != "animframe" && name != "cls" && name != "camera" && name != "map") {
						valid = false
					}
				case *luaparser.IfStmt:
					if !seen {
						valid = false
					}
					walk(s.Then.Body)
					if s.Else != nil {
						walk(s.Else.Body)
					}
					for _, b := range s.ElseIf {
						walk(b.Body.Body)
					}
				case *luaparser.DoStmt:
					walk(s.Body.Body)
				default:
					valid = false
				}
			}
		}
		walk(fn.Body.Body)
		if valid && len(calls) > 1 {
			next++
			for _, call := range calls {
				groups[call] = next
			}
		}
	})
	invalid := map[int]bool{}
	for _, op := range mode0TextScreenPositions(ops, !chunkCallsBuiltin(chunk, "camera")) {
		if id := groups[op.call]; id != 0 && (op.screenX == nil || op.screenY == nil) {
			invalid[id] = true
		}
	}
	type allocation struct {
		rect           [4]int
		tiles, objects int
		set            bool
	}
	costs := map[int]allocation{}
	for _, op := range mode0TextScreenPositions(ops, !chunkCallsBuiltin(chunk, "camera")) {
		id := groups[op.call]
		if id == 0 || op.screenX == nil || op.screenY == nil {
			continue
		}
		n, _ := mode0PrintOAMEntries(op.call, op.printKind)
		x0, y0, x1, y1 := mode0PackedTextRect(n, *op.screenX, *op.screenY, advance)
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		c := costs[id]
		if !c.set {
			c.rect = [4]int{x0, y0, x1, y1}
			c.set = true
		} else {
			c.rect = [4]int{min(c.rect[0], x0), min(c.rect[1], y0), max(c.rect[2], x1), max(c.rect[3], y1)}
		}
		_, _, objects, tiles := rt.Mode0TextSurfacePlan(x1-x0, y1-y0)
		c.tiles += tiles
		c.objects += objects
		costs[id] = c
	}
	for id, c := range costs {
		_, _, objects, tiles := rt.Mode0TextSurfacePlan(c.rect[2]-c.rect[0], c.rect[3]-c.rect[1])
		if tiles > 240 || tiles > c.tiles+32 || objects > c.objects || objects == c.objects && tiles > c.tiles {
			invalid[id] = true
		}
	}
	for call, id := range groups {
		if invalid[id] {
			delete(groups, call)
		}
	}
	return groups
}

func mode0TextOptions(chunk *luaparser.Chunk, ops []mode0DrawOp, opts Options) Options {
	opts.mode0TextGroups = mode0TextGroups(chunk, ops, opts.Font.CharAdvance())
	opts.mode0TextCameraZero = !chunkCallsBuiltin(chunk, "camera")
	return opts
}

func mode0PackedTextRect(entries, x, y, advance int) (x0, y0, x1, y1 int) {
	x0, y0 = 240, 160
	left := max(0, x)
	for i := 0; i < entries; i++ {
		if x+advance > 240 && x > left {
			x, y = left, y+10
		}
		if x < 240 && x+rt.FontBitmapWidth > 0 && y < 160 && y+10 > 0 {
			x0, y0 = min(x0, max(0, x)), min(y0, max(0, y))
			x1, y1 = max(x1, min(240, x+rt.FontBitmapWidth)), max(y1, min(160, y+10))
		}
		x += advance
	}
	return
}

func mode0CoalesceText(ops []mode0DrawOp, opts Options) []mode0DrawOp {
	ops = mode0TextScreenPositions(ops, opts.mode0TextCameraZero)
	var out []mode0DrawOp
	for i := 0; i < len(ops); {
		op := ops[i]
		id := opts.mode0TextGroups[op.call]
		if op.name != "print" || id == 0 {
			out = append(out, op)
			i++
			continue
		}
		rect := [4]int{240, 160, 0, 0}
		end, depth := i, 0
		for end < len(ops) {
			part := ops[end]
			if part.name == mode0BranchStart {
				depth++
				end++
				continue
			}
			if part.name == mode0BranchNext {
				if depth == 0 {
					break
				}
				end++
				continue
			}
			if part.name == mode0BranchEnd {
				if depth == 0 {
					break
				}
				depth--
				end++
				continue
			}
			if part.name != "print" || opts.mode0TextGroups[part.call] != id || part.copies != op.copies || part.screenX == nil || part.screenY == nil {
				break
			}
			n, _ := mode0PrintOAMEntries(part.call, part.printKind)
			x0, y0, x1, y1 := mode0PackedTextRect(n, *part.screenX, *part.screenY, opts.Font.CharAdvance())
			if x1 > x0 && y1 > y0 {
				rect = [4]int{min(rect[0], x0), min(rect[1], y0), max(rect[2], x1), max(rect[3], y1)}
			}
			end++
		}
		if end == i || depth != 0 {
			out = append(out, op)
			i++
			continue
		}
		if rect[2] > rect[0] && rect[3] > rect[1] {
			op.name, op.textGroup, op.textRect = "textbatch", id, rect
			out = append(out, op)
		}
		i = end
	}
	return out
}
