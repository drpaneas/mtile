package assetsync

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
)

// IsLayered reports whether the map uses the versioned four-background shape.
func (m Map) IsLayered() bool {
	return m.Version == MapSchemaVersion
}

// LayerCount returns the number of stored planes. Legacy maps expose only
// BG0; layered maps always expose all four stable logical backgrounds.
func (m Map) LayerCount() int {
	if m.IsLayered() {
		return MapLayerCount
	}
	return 1
}

// LayerCells returns one plane without allocating. A legacy map is BG0 and
// every other background is transparently empty.
func (m Map) LayerCells(layer int) []int {
	if layer < 0 || layer >= MapLayerCount {
		return nil
	}
	if !m.IsLayered() {
		if layer == 0 {
			return m.Cells
		}
		return nil
	}
	for i := range m.Layers {
		if m.Layers[i].ID == layer {
			return m.Layers[i].Cells
		}
	}
	return nil
}

// Cell reads one background cell. Invalid coordinates, invalid layer IDs,
// and absent legacy layers are transparent sprite ID 0.
func (m Map) Cell(layer, x, y int) int {
	if x < 0 || y < 0 || x >= m.Width || y >= m.Height {
		return 0
	}
	cells := m.LayerCells(layer)
	index := y*m.Width + x
	if index < 0 || index >= len(cells) {
		return 0
	}
	return cells[index]
}

// PromoteToLayers performs the reversible expand step in memory: BG0 is
// copied byte-for-byte and BG1-BG3 start transparent. It is idempotent.
func (m *Map) PromoteToLayers() error {
	if m == nil {
		return fmt.Errorf("map is required")
	}
	if m.IsLayered() {
		return nil
	}
	if m.Version != 0 {
		return fmt.Errorf("unsupported map schema version %d", m.Version)
	}
	cellN, err := checkedProduct(m.Width, m.Height)
	if err != nil {
		return fmt.Errorf("map: %w", err)
	}
	if len(m.Cells) != cellN {
		return fmt.Errorf("map has %d cells, want %d", len(m.Cells), cellN)
	}
	layers := make([]MapLayer, MapLayerCount)
	for layer := 0; layer < MapLayerCount; layer++ {
		layers[layer] = MapLayer{ID: layer, Cells: make([]int, cellN)}
	}
	copy(layers[0].Cells, m.Cells)
	m.Version = MapSchemaVersion
	m.Cells = nil
	m.Layers = layers
	return nil
}

// SetCell writes one background cell. Editing BG0 keeps a legacy map in its
// compact original shape; the first edit to BG1-BG3 promotes it to v2.
func (m *Map) SetCell(layer, x, y, id int) (bool, error) {
	if m == nil {
		return false, fmt.Errorf("map is required")
	}
	if layer < 0 || layer >= MapLayerCount {
		return false, fmt.Errorf("map layer BG%d is outside BG0..BG3", layer)
	}
	if x < 0 || y < 0 || x >= m.Width || y >= m.Height {
		return false, nil
	}
	if layer != 0 && !m.IsLayered() {
		// An absent legacy plane already reads as transparent. Do not mutate the
		// schema merely because the eraser touched it: there is no authored
		// change to mark dirty or place on the undo stack.
		if id == 0 {
			return false, nil
		}
		if err := m.PromoteToLayers(); err != nil {
			return false, err
		}
	}
	cells := m.LayerCells(layer)
	index := y*m.Width + x
	if index < 0 || index >= len(cells) {
		return false, fmt.Errorf("map layer BG%d has invalid cell storage", layer)
	}
	if cells[index] == id {
		return false, nil
	}
	cells[index] = id
	return true, nil
}

// NewLayeredMap creates the exact v2 shape used by the editor after an
// explicit multi-background authoring action.
func NewLayeredMap(width, height int) (Map, error) {
	cellN, err := checkedProduct(width, height)
	if err != nil {
		return Map{}, fmt.Errorf("map: %w", err)
	}
	if width < 0 || height < 0 {
		return Map{}, fmt.Errorf("map dimensions must be nonnegative, got %dx%d", width, height)
	}
	m := Map{Version: MapSchemaVersion, Width: width, Height: height}
	m.Layers = make([]MapLayer, MapLayerCount)
	for layer := 0; layer < MapLayerCount; layer++ {
		m.Layers[layer] = MapLayer{ID: layer, Cells: make([]int, cellN)}
	}
	return m, nil
}

// MapObjectsFilename keeps scene-authored objects separate from imported tiles.
const MapObjectsFilename = "map-objects.json"

// LoadMapObjects reads a scene's optional authored spawn records.
func LoadMapObjects(projectDir string) (MapObjectsFile, error) {
	var data MapObjectsFile
	err := readJSON(filepath.Join(projectDir, MapObjectsFilename), &data)
	if errors.Is(err, fs.ErrNotExist) {
		return data, nil
	}
	if err == nil {
		err = data.validate()
	}
	if err != nil {
		return MapObjectsFile{}, fmt.Errorf("read %s: %w", MapObjectsFilename, err)
	}
	return data, nil
}

func (m Map) validateObjectBounds() error {
	if r := m.Rooms; r != nil {
		cols, rows := m.RoomGrid()
		if cols == 0 || r.Columns != cols || len(r.IDs)/cols != rows {
			return fmt.Errorf("room layout does not match the map's %d x %d screens", cols, rows)
		}
	}
	for i, object := range m.Objects {
		if object.X/8 >= m.Width || object.Y/8 >= m.Height {
			return fmt.Errorf("map object %d: pixel position (%d,%d) is outside the map", i+1, object.X, object.Y)
		}
	}
	return nil
}

func (m Map) objectData() MapObjectsFile {
	return MapObjectsFile{Rooms: m.Rooms, ObjectKinds: m.ObjectKinds, ObjectPreviews: m.ObjectPreviews, Objects: m.Objects}
}

// ValidateObjects checks available kinds and world-pixel coordinates.
func (m Map) ValidateObjects() error {
	if err := m.objectData().validate(); err != nil {
		return err
	}
	return m.validateObjectBounds()
}

func (m MapObjectsFile) validate() error {
	if m.Rooms != nil {
		if err := m.Rooms.validate(); err != nil {
			return err
		}
	}
	if len(m.Objects) > 32767 || len(m.ObjectKinds) > 32767 {
		return fmt.Errorf("map object or kind count exceeds the Lua number range")
	}
	kinds := make(map[string]bool, len(m.ObjectKinds))
	for _, kind := range m.ObjectKinds {
		if !validMapObjectKind(kind) {
			return fmt.Errorf("invalid map object kind %q", kind)
		}
		if kinds[kind] {
			return fmt.Errorf("duplicate map object kind %q", kind)
		}
		kinds[kind] = true
	}
	// A renamed or missing pose should not prevent loading the scene.
	// The editor can always fall back to the spawn marker.
	for kind, preview := range m.ObjectPreviews {
		if !kinds[kind] {
			return fmt.Errorf("map object preview: kind %q is not enabled", kind)
		}
		if preview.OffsetX < -32768 || preview.OffsetX > 32767 || preview.OffsetY < -32768 || preview.OffsetY > 32767 {
			return fmt.Errorf("map object preview %q: pixel offsets must be -32768..32767", kind)
		}
	}
	for i, object := range m.Objects {
		if !kinds[object.Kind] {
			return fmt.Errorf("map object %d: kind %q is not enabled", i+1, object.Kind)
		}
		if object.X < 0 || object.Y < 0 || object.X > 32767 || object.Y > 32767 {
			return fmt.Errorf("map object %d: world-pixel coordinates must be 0..32767", i+1)
		}
		if r := m.Rooms; r != nil && (object.X/(MapRoomWidth*8) >= r.Columns || object.Y/(MapRoomHeight*8) >= len(r.IDs)/r.Columns) {
			return fmt.Errorf("map object %d: pixel position (%d,%d) is outside the room layout", i+1, object.X, object.Y)
		}
		if object.Facing < -1 || object.Facing > 1 {
			return fmt.Errorf("map object %d: facing must be -1, 0, or 1", i+1)
		}
		if object.Warmup < 0 || object.Warmup > 255 {
			return fmt.Errorf("map object %d: warmup must be 0..255", i+1)
		}
	}
	return nil
}

func validMapObjectKind(kind string) bool {
	if kind == "" {
		return false
	}
	for _, c := range kind {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return false
	}
	return true
}
