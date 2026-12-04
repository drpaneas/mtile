package transpiler

import rt "github.com/drpaneas/mtile/runtime"

// 4bpp pose variants share OBJ palette RAM. A packed text surface reuses their
// palette allocation and groups many characters into each 32x32 hardware OBJ.
func mode0PackedText(ops []mode0DrawOp, opts Options) bool {
	// Scene groups have no packed surface. The OAM proof accounts for
	// exclusive branches whose combined literal length can exceed 127.
	// Keep the variant case so the scene proof diagnoses incompatible ink.
	if opts.Mode0SceneBank && len(opts.PoseVariantNames) == 0 {
		return false
	}
	keys := mode0TextAtlasKeysForOps(ops)
	if len(keys) == 0 {
		return false
	}
	if len(opts.PoseVariantNames) > 0 {
		return true
	}
	entries := 0
	var colors [256]bool
	count := 0
	for _, key := range keys {
		if !colors[byte(key)] {
			colors[byte(key)] = true
			count++
		}
	}
	if count > 15 {
		return false
	}
	for _, op := range ops {
		if op.name == "spr" || op.name == "sspr" || op.name == "pspr" {
			return false
		}
		if op.name == "print" {
			n, _ := mode0PrintOAMEntries(op.call, op.printKind)
			entries += n * max(1, op.copies)
		}
	}
	return entries > mode0OAMEntryLimit
}

// Bound the visible text rectangle for every integer horizontal camera phase.
// Vertical clipping can only shrink it. Simulate the selected advance and wrap
// rule, including negative origins, instead of assuming one row per print.
func mode0PackedTextBounds(entries int, originX *int, advance int) (int, int) {
	if entries <= 0 {
		return 0, 0
	}
	// An admitted scene cannot have more than the complete 8x5 screen grid.
	if entries > 160 {
		return 40, 1280
	}
	worst, tileWorst := 0, 0
	first, last := -(entries-1)*advance-rt.FontBitmapWidth, 239
	if originX != nil {
		first, last = *originX, *originX
	}
	for origin := first; origin <= last; origin++ {
		x, y, left := origin, 0, max(0, origin)
		minX, maxX, maxY := 240, 0, 0
		for i := 0; i < entries; i++ {
			if x+advance > 240 && x > left {
				x, y = left, y+10
			}
			if x < 240 && x+rt.FontBitmapWidth > 0 {
				minX, maxX = min(minX, max(0, x)), max(maxX, min(240, x+rt.FontBitmapWidth))
				maxY = y + 10
			}
			x += advance
		}
		if maxX > minX {
			_, _, _, tiles := rt.Mode0TextSurfacePlan(maxX-minX, min(160, maxY))
			worst = max(worst, rt.Mode0TextSurfaceObjectBound(maxX-minX, min(160, maxY)))
			tileWorst = max(tileWorst, tiles)
		}
	}
	return worst, tileWorst
}

func mode0PackedTextTiles(ops []mode0DrawOp, opts Options) int {
	type branch struct{ prefix, maximum int }
	var branches []branch
	current := 0
	for _, op := range mode0CoalesceText(ops, opts) {
		switch op.name {
		case mode0BranchStart:
			branches = append(branches, branch{prefix: current})
			current = 0
		case mode0BranchNext:
			b := &branches[len(branches)-1]
			b.maximum = max(b.maximum, current)
			current = 0
		case mode0BranchEnd:
			b := branches[len(branches)-1]
			current = b.prefix + max(b.maximum, current)
			branches = branches[:len(branches)-1]
		case "textbatch":
			r := op.textRect
			_, _, _, tiles := rt.Mode0TextSurfacePlan(r[2]-r[0], r[3]-r[1])
			current += max(1, op.copies) * tiles
		case "print":
			if op.atlasOnly || op.allocationOnly {
				continue
			}
			entries, ok := mode0PrintOAMEntries(op.call, op.printKind)
			if ok {
				_, tiles := mode0PackedTextBounds(entries, op.screenX, opts.Font.CharAdvance())
				current += max(1, op.copies) * tiles
			}
		}
	}
	return current // 32x32 at 4bpp occupies eight 64-byte physical tiles.
}

func mode0TextPackedBase(ops []mode0DrawOp, opts Options) int {
	return rt.Mode0TextBase(2 * mode0PackedTextTiles(ops, opts))
}

func mode0PackedTextProfile(entries int, sx, sy *int, advance int) (profile [mode0OBJCoordinatePeriod]int, dynamic int) {
	first, last := -(entries-1)*advance-rt.FontBitmapWidth, 239
	if sx != nil {
		first, last = *sx, *sx
	}
	for origin := first; origin <= last; origin++ {
		for count := 1; count <= entries; count++ {
			x, y, left := origin, 0, max(0, origin)
			if sy != nil {
				y = *sy
			}
			x0, y0, x1, y1 := 240, 160, 0, 0
			for i := 0; i < count; i++ {
				if x+advance > 240 && x > left {
					x, y = left, y+10
				}
				if x < 240 && x+rt.FontBitmapWidth > 0 && (sy == nil || y < 160 && y+10 > 0) {
					x0, x1 = min(x0, max(0, x)), max(x1, min(240, x+rt.FontBitmapWidth))
					if sy != nil {
						y0, y1 = min(y0, max(0, y)), max(y1, min(160, y+10))
					} else {
						y0, y1 = 0, y+10
					}
				}
				x += advance
			}
			if x1 <= x0 || y1 <= y0 {
				continue
			}
			w, h, _, _ := rt.Mode0TextSurfacePlan(x1-x0, min(160, y1-y0))
			cost := ((x1 - x0 + w - 1) / w) * w
			if sy == nil {
				dynamic = max(dynamic, cost)
				continue
			}
			var phase [mode0OBJCoordinatePeriod]int
			for row := 0; row < (y1-y0+h-1)/h; row++ {
				addMode0ProfileRun(&phase, y0+row*h, h, cost)
			}
			for line, n := range phase {
				profile[line] = max(profile[line], n)
			}
		}
	}
	return
}

// Join camera state at branch boundaries; a reset in one alternative must
// never justify screen coordinates in another alternative.
func mode0TextScreenPositions(ops []mode0DrawOp, zero ...bool) []mode0DrawOp {
	type camera struct{ x, y *int }
	type branch struct {
		prefix, merged camera
		seen           bool
	}
	equal := func(a, b *int) *int {
		if a != nil && b != nil && *a == *b {
			return a
		}
		return nil
	}
	merge := func(a, b camera) camera { return camera{equal(a.x, b.x), equal(a.y, b.y)} }
	current := camera{}
	if len(zero) > 0 && zero[0] {
		v := 0
		current = camera{&v, &v}
	}
	var stack []branch
	out := append([]mode0DrawOp(nil), ops...)
	for i := range out {
		op := &out[i]
		switch op.name {
		case mode0BranchStart:
			stack = append(stack, branch{prefix: current})
		case mode0BranchNext:
			b := &stack[len(stack)-1]
			if b.seen {
				b.merged = merge(b.merged, current)
			} else {
				b.merged = current
				b.seen = true
			}
			current = b.prefix
		case mode0BranchEnd:
			b := stack[len(stack)-1]
			if b.seen {
				current = merge(b.merged, current)
			}
			stack = stack[:len(stack)-1]
		case "camera":
			current = camera{op.textX, op.textY}
		case "print":
			if current.x != nil && op.textX != nil {
				v := *op.textX - *current.x
				op.screenX = &v
			}
			if current.y != nil && op.textY != nil {
				v := *op.textY - *current.y
				op.screenY = &v
			}
		}
	}
	return out
}
