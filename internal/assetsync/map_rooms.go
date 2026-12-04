package assetsync

import (
	"fmt"
	"slices"
)

// A room covers one GBA screen in 8 x 8 tiles.
const (
	MapRoomWidth  = 30
	MapRoomHeight = 20
	MaxRoomID     = 32767
)

// MapRoomLayout assigns stable IDs to a row-major grid of screens. NextID
// remembers retired numbers when a grid shrinks. ProtectedBG lists shared
// backgrounds whose origins and contents must survive room operations.
type MapRoomLayout struct {
	Columns     int   `json:"columns"`
	IDs         []int `json:"ids"`
	NextID      int   `json:"nextID,omitempty"`
	ProtectedBG []int `json:"protectedBG,omitempty"`
	Playable    []int `json:"playable,omitempty"`
}

func (r *MapRoomLayout) validate() error {
	if r.Columns <= 0 || len(r.IDs) == 0 || len(r.IDs) > MaxRoomID || len(r.IDs)%r.Columns != 0 {
		return fmt.Errorf("room layout must contain a full grid of 1..%d room IDs", MaxRoomID)
	}
	seen := make(map[int]bool, len(r.IDs))
	for _, id := range r.IDs {
		if id < 1 || id > MaxRoomID || seen[id] {
			return fmt.Errorf("room ID %d must be unique and in 1..%d", id, MaxRoomID)
		}
		seen[id] = true
	}
	if r.NextID != 0 && (r.NextID <= slices.Max(r.IDs) || r.NextID > MaxRoomID+1) {
		return fmt.Errorf("next room ID %d must exceed all assigned IDs and be at most %d", r.NextID, MaxRoomID+1)
	}
	for _, id := range r.Playable {
		if !seen[id] {
			return fmt.Errorf("unknown or repeated playable room ID %d", id)
		}
		delete(seen, id)
	}
	var protected [MapLayerCount]bool
	for _, bg := range r.ProtectedBG {
		if bg < 0 || bg >= MapLayerCount || protected[bg] {
			return fmt.Errorf("unknown or repeated protected background BG%d", bg)
		}
		protected[bg] = true
	}
	return nil
}

func (m Map) RoomGrid() (cols, rows int) {
	if m.Width < 1 || m.Height < 1 {
		return 0, 0
	}
	return 1 + (m.Width-1)/MapRoomWidth, 1 + (m.Height-1)/MapRoomHeight
}

// RoomID uses zero-based coordinates and returns zero outside the map.
// Legacy maps are numbered from 1 across each row until the grid changes.
func (m Map) RoomID(col, row int) int {
	cols, rows := m.RoomGrid()
	if col < 0 || row < 0 || col >= cols || row >= rows {
		return 0
	}
	n := row*cols + col
	if m.Rooms == nil {
		return n + 1
	}
	if m.Rooms.Columns != cols || n >= len(m.Rooms.IDs) {
		return 0
	}
	return m.Rooms.IDs[n]
}

func (m Map) RoomPosition(id int) (col, row int, ok bool) {
	cols, rows := m.RoomGrid()
	if cols == 0 || id < 1 {
		return 0, 0, false
	}
	n := id - 1
	if m.Rooms != nil {
		n = slices.Index(m.Rooms.IDs, id)
		if m.Rooms.Columns != cols || n < 0 {
			return 0, 0, false
		}
	}
	if n/cols >= rows {
		return 0, 0, false
	}
	return n % cols, n / cols, true
}

func (m Map) RoomPlayable(id int) bool {
	return m.Rooms != nil && slices.Contains(m.Rooms.Playable, id)
}

func (m Map) RoomLayerProtected(bg int) bool {
	return m.Rooms != nil && slices.Contains(m.Rooms.ProtectedBG, bg)
}
