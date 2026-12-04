package build

import (
	"fmt"
	"slices"
	"strings"

	"github.com/drpaneas/mtile/internal/assetsync"
)

// These are ordinary generated scene helpers, not renderer/runtime builtins. Original
// object indices stay valid. Only the per-room iteration order is regrouped.
func mapRoomSource(data assetsync.MapObjectsFile, preview int) (string, error) {
	layout := data.Rooms
	type span struct{ x, y, first, last int }
	byRoom := make([][]int, len(layout.IDs))
	for idx, object := range data.Objects {
		col, row := object.X/(8*assetsync.MapRoomWidth), object.Y/(8*assetsync.MapRoomHeight)
		if col >= layout.Columns || row >= len(layout.IDs)/layout.Columns {
			return "", fmt.Errorf("object %d outside room grid", idx+1)
		}
		n := row*layout.Columns + col
		byRoom[n] = append(byRoom[n], idx+1)
	}
	lookup := make(map[int]span, len(layout.IDs))
	order := make([]int, 0, len(data.Objects))
	for n, id := range layout.IDs {
		start := len(order) + 1
		order = append(order, byRoom[n]...)
		end := len(order)
		if start > end {
			start, end = 1, 0
		}
		lookup[id] = span{n % layout.Columns * assetsync.MapRoomWidth, n / layout.Columns * assetsync.MapRoomHeight, start, end}
	}
	ids := slices.Clone(layout.IDs)
	slices.Sort(ids)
	var src strings.Builder
	fmt.Fprintf(&src, "local mtile_preview_room <const> = %d\n", preview)
	src.WriteString("function mtile_room_at(index)\n")
	writeRoomTree(&src, ids, func(id int) {
		s := lookup[id]
		fmt.Fprintf(&src, "if index == %d then return %d,%d,%d,%d end\nreturn -1,-1,1,0\n", id, s.x, s.y, s.first, s.last)
	})
	src.WriteString("end\nfunction mtile_room_object_index(index)\n")
	if len(order) == 0 {
		src.WriteString("return 0\n")
	} else {
		fmt.Fprintf(&src, "if index < 1 or index > %d or index ~= flr(index) then return 0 end\n", len(order))
		// Most placements already form long contiguous runs. Emit a single
		// offset per run, with no per-placement RAM or extra object copies.
		var ends []int
		for i, from := range order {
			if i+1 == len(order) || order[i+1] != from+1 {
				ends = append(ends, i+1)
			}
		}
		writeRoomTree(&src, ends, func(end int) {
			fmt.Fprintf(&src, "return index + (%d)\n", order[end-1]-end)
		})
	}
	src.WriteString("end\n")
	return src.String(), nil
}

// Internal nodes test the largest key of the left subtree. Room IDs may
// have gaps, so room leaves also test equality before returning a match.
func writeRoomTree(src *strings.Builder, keys []int, leaf func(int)) {
	if len(keys) == 1 {
		leaf(keys[0])
		return
	}
	n := len(keys) / 2
	fmt.Fprintf(src, "if index <= %d then\n", keys[n-1])
	writeRoomTree(src, keys[:n], leaf)
	src.WriteString("else\n")
	writeRoomTree(src, keys[n:], leaf)
	src.WriteString("end\n")
}
