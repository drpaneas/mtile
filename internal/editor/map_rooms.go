package editor

import (
	"fmt"
	"slices"

	"github.com/drpaneas/mtile/internal/assetsync"
)

const MapRoomWidth = assetsync.MapRoomWidth
const MapRoomHeight = assetsync.MapRoomHeight

// oldID maps a destination screen to its former ID or zero for a new
// screen. Allocate only above the old high-water mark, even after a crop.
func resizeRoomLayout(old, dest assetsync.Map, oldID func(col, row int) int) (*assetsync.MapRoomLayout, error) {
	cols, rows := dest.RoomGrid()
	oldCols, oldRows := old.RoomGrid()
	if cols == oldCols && rows == oldRows {
		return old.Rooms, nil
	}
	if rows == 0 || cols > assetsync.MaxRoomID/rows {
		return nil, fmt.Errorf("map can hold at most %d room IDs", assetsync.MaxRoomID)
	}
	if oldCols == 0 && old.Rooms == nil {
		return nil, nil // first creation, before there are any IDs to preserve
	}
	layout := &assetsync.MapRoomLayout{Columns: cols, IDs: make([]int, cols*rows), NextID: oldCols*oldRows + 1}
	if r := old.Rooms; r != nil {
		if err := old.ValidateObjects(); err != nil {
			return nil, err
		}
		layout.NextID = max(r.NextID, slices.Max(r.IDs)+1)
		layout.ProtectedBG = slices.Clone(r.ProtectedBG)
	}
	kept := make(map[int]bool)
	for n := range layout.IDs {
		id := oldID(n%cols, n/cols)
		if id == 0 {
			if layout.NextID > assetsync.MaxRoomID {
				return nil, fmt.Errorf("no more room IDs available")
			}
			id = layout.NextID
			layout.NextID++
		} else {
			kept[id] = true
		}
		layout.IDs[n] = id
	}
	if r := old.Rooms; r != nil {
		for _, id := range r.Playable {
			if kept[id] {
				layout.Playable = append(layout.Playable, id)
			}
		}
	}
	return layout, nil
}

// AddMapRoomEdge grows the rectangular map by one room-wide column or
// room-high row. Left/top additions shift room artwork and object anchors
// together. Protected shared backgrounds stay anchored at the map origin.
func (m *Model) AddMapRoomEdge(dx, dy int) error {
	horizontal := (dx == -1 || dx == 1) && dy == 0
	vertical := (dy == -1 || dy == 1) && dx == 0
	if m == nil || (!horizontal && !vertical) {
		return fmt.Errorf("choose one map edge")
	}
	old := m.Map
	w, h := old.Width, old.Height
	if dx != 0 {
		w += MapRoomWidth
	}
	if dy != 0 {
		h += MapRoomHeight
	}
	ox, oy := 0, 0
	if dx < 0 {
		ox = MapRoomWidth
	}
	if dy < 0 {
		oy = MapRoomHeight
	}
	shifted := assetsync.Map{Width: w, Height: h, ObjectKinds: old.ObjectKinds}
	for _, object := range old.Objects {
		object.X += ox * 8
		object.Y += oy * 8
		shifted.Objects = append(shifted.Objects, object)
	}
	if err := shifted.ValidateObjects(); err != nil {
		return err
	}
	if err := m.resizeMap(w, h, func(col, row int) int {
		return old.RoomID(col-ox/MapRoomWidth, row-oy/MapRoomHeight)
	}); err != nil {
		return err
	}
	m.Map.Objects = shifted.Objects
	for bg := 0; bg < old.LayerCount(); bg++ {
		if old.RoomLayerProtected(bg) || (ox == 0 && oy == 0) {
			continue
		}
		target := m.Map.LayerCells(bg)
		clear(target)
		source := old.LayerCells(bg)
		for y := 0; y < old.Height; y++ {
			copy(target[(y+oy)*w+ox:(y+oy)*w+ox+old.Width], source[y*old.Width:(y+1)*old.Width])
		}
	}
	return nil
}

// ClearMapRoom keeps room identities and dimensions intact, even for
// strips. Pass layer -1 and objects=true to remove just the placements.
func (m *Model) ClearMapRoom(col, row, layer int, objects bool) error {
	if m == nil || m.Map.RoomID(col, row) == 0 {
		return fmt.Errorf("select a room inside the map")
	}
	if layer < -1 || layer >= assetsync.MapLayerCount || layer == -1 && !objects {
		return fmt.Errorf("choose a background or objects to clear")
	}
	if m.Map.RoomLayerProtected(layer) {
		return fmt.Errorf("BG%d is a protected shared background", layer)
	}
	x, y := col*MapRoomWidth, row*MapRoomHeight
	cw, ch := min(MapRoomWidth, m.Map.Width-x), min(MapRoomHeight, m.Map.Height-y)
	if layer >= 0 && layer < m.Map.LayerCount() {
		m.clearRoomLayer(layer, x, y, cw, ch)
	}
	if objects {
		m.clearMapRoomObjects(m.Map, x, y, cw, ch, false, false)
	}
	return nil
}

func (m *Model) clearRoomLayer(bg, x, y, width, height int) {
	cells := m.Map.LayerCells(bg)
	for dy := 0; dy < height; dy++ {
		start := (y+dy)*m.Map.Width + x
		clear(cells[start : start+width])
	}
}

// DeleteMapRoom removes a room from a horizontal/vertical strip and closes
// the gap. A 2D grid keeps its coordinates: clearing one room never deletes
// unrelated rooms in its row/column. The final room is cleared, not removed.
func (m *Model) DeleteMapRoom(col, row int) error {
	if m == nil || m.Map.RoomID(col, row) == 0 {
		return fmt.Errorf("select a room inside the map")
	}
	old := m.Map
	x, y := col*MapRoomWidth, row*MapRoomHeight
	cw, ch := min(MapRoomWidth, old.Width-x), min(MapRoomHeight, old.Height-y)
	horizontal := old.Height <= MapRoomHeight && old.Width > MapRoomWidth
	vertical := old.Width <= MapRoomWidth && old.Height > MapRoomHeight
	if !horizontal && !vertical {
		m.clearMapRoomObjects(old, x, y, cw, ch, horizontal, vertical)
		for bg := 0; bg < old.LayerCount(); bg++ {
			if !old.RoomLayerProtected(bg) {
				m.clearRoomLayer(bg, x, y, cw, ch)
			}
		}
		return nil
	}
	w, h := old.Width, old.Height
	if horizontal {
		w -= cw
	} else {
		h -= ch
	}
	if err := m.resizeMap(w, h, func(cx, cy int) int {
		if horizontal && cx >= col {
			cx++
		}
		if vertical && cy >= row {
			cy++
		}
		return old.RoomID(cx, cy)
	}); err != nil {
		return err
	}
	m.clearMapRoomObjects(old, x, y, cw, ch, horizontal, vertical)
	for bg := 0; bg < old.LayerCount(); bg++ {
		if old.RoomLayerProtected(bg) {
			continue
		}
		src, dst := old.LayerCells(bg), m.Map.LayerCells(bg)
		for ty := 0; ty < h; ty++ {
			for tx := 0; tx < w; tx++ {
				sx, sy := tx, ty
				if horizontal && tx >= x {
					sx += cw
				}
				if vertical && ty >= y {
					sy += ch
				}
				dst[ty*w+tx] = src[sy*old.Width+sx]
			}
		}
	}
	return nil
}

func (m *Model) clearMapRoomObjects(old assetsync.Map, x, y, width, height int, horizontal, vertical bool) {
	var objects []assetsync.MapObject
	for _, object := range old.Objects {
		tx, ty := object.X/8, object.Y/8
		if tx >= x && tx < x+width && ty >= y && ty < y+height {
			continue
		}
		if horizontal && tx >= x+width {
			object.X -= width * 8
		}
		if vertical && ty >= y+height {
			object.Y -= height * 8
		}
		objects = append(objects, object)
	}
	m.Map.Objects = objects
}
