package editor

import (
	"slices"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
)

func TestMapRoomEdgesPreserveAllLayers(t *testing.T) {
	for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		m, err := Open(editorFixture(t))
		if err != nil {
			t.Fatal(err)
		}
		m.Map, err = assetsync.NewLayeredMap(60, 20)
		if err != nil {
			t.Fatal(err)
		}
		for bg := 0; bg < 4; bg++ {
			m.Map.LayerCells(bg)[3*60+4] = bg + 1
		}
		if err = m.AddMapRoomEdge(d[0], d[1]); err != nil {
			t.Fatal(err)
		}
		x, y := 4, 3
		if d[0] < 0 {
			x += 30
		}
		if d[1] < 0 {
			y += 20
		}
		for bg := 0; bg < 4; bg++ {
			if got := m.Map.LayerCells(bg)[y*m.Map.Width+x]; got != bg+1 {
				t.Fatalf("direction %v layer %d: %d", d, bg, got)
			}
		}
	}
}
func TestMapRoomDeletion(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		m, err := Open(editorFixture(t))
		if err != nil {
			t.Fatal(err)
		}
		w, h := 90, 20
		if vertical {
			w, h = 30, 60
		}
		m.Map, err = assetsync.NewLayeredMap(w, h)
		if err != nil {
			t.Fatal(err)
		}
		for bg := 0; bg < 4; bg++ {
			for i := range m.Map.LayerCells(bg) {
				x, y := i%w, i/w
				room := x / 30
				if vertical {
					room = y / 20
				}
				m.Map.LayerCells(bg)[i] = room + 1
			}
		}
		col, row := 1, 0
		if vertical {
			col, row = 0, 1
		}
		if err = m.DeleteMapRoom(col, row); err != nil {
			t.Fatal(err)
		}
		for bg := 0; bg < 4; bg++ {
			for i, v := range m.Map.LayerCells(bg) {
				room := (i % m.Map.Width) / 30
				if vertical {
					room = (i / m.Map.Width) / 20
				}
				want := 1
				if room == 1 {
					want = 3
				}
				if v != want {
					t.Fatalf("compaction: got %d want %d", v, want)
				}
			}
		}
	}
}
func TestMapRoomClearPreservesNeighbors(t *testing.T) {
	m, err := Open(editorFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	m.Map, err = assetsync.NewLayeredMap(60, 40)
	if err != nil {
		t.Fatal(err)
	}
	for bg := 0; bg < 4; bg++ {
		for i := range m.Map.LayerCells(bg) {
			m.Map.LayerCells(bg)[i] = 1
		}
	}
	if err = m.DeleteMapRoom(1, 0); err != nil {
		t.Fatal(err)
	}
	for bg := 0; bg < 4; bg++ {
		for i, v := range m.Map.LayerCells(bg) {
			want := 1
			if i%60 >= 30 && i/60 < 20 {
				want = 0
			}
			if v != want {
				t.Fatal("neighbor changed")
			}
		}
	}
	if err = m.DeleteMapRoom(2, 0); err == nil {
		t.Fatal("outside room accepted")
	}
}

func TestMapRoomEditsMoveAndCropSpawnObjects(t *testing.T) {
	m, err := Open(editorFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	m.Map, err = assetsync.NewLayeredMap(60, 20)
	if err != nil {
		t.Fatal(err)
	}
	m.Map.ObjectKinds = []string{"goomba"}
	preview := assetsync.MapObjectPreview{Pose: "idle", OffsetY: -2}
	m.Map.ObjectPreviews = map[string]assetsync.MapObjectPreview{"goomba": preview}
	delete(cloneMap(m.Map).ObjectPreviews, "goomba")
	first := assetsync.MapObject{Kind: "goomba", X: 17, Y: 35, Facing: -1, Warmup: 23}
	second := assetsync.MapObject{Kind: "goomba", X: 271, Y: 42}
	m.Map.Objects = []assetsync.MapObject{first, second}
	if err := m.AddMapRoomEdge(-1, 0); err != nil {
		t.Fatal(err)
	}
	shiftedFirst, shiftedSecond := first, second
	shiftedFirst.X += MapRoomWidth * 8
	shiftedSecond.X += MapRoomWidth * 8
	if !slices.Equal(m.Map.Objects, []assetsync.MapObject{shiftedFirst, shiftedSecond}) {
		t.Fatalf("left-edge add: %+v", m.Map.Objects)
	}
	if err := m.DeleteMapRoom(1, 0); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Map.Objects, []assetsync.MapObject{second}) {
		t.Fatalf("middle room delete: %+v", m.Map.Objects)
	}
	if err := m.ResizeMap(30, 20); err != nil {
		t.Fatal(err)
	}
	if len(m.Map.Objects) != 0 || !slices.Equal(m.Map.ObjectKinds, []string{"goomba"}) {
		t.Fatalf("resize: kinds %v, objects %+v", m.Map.ObjectKinds, m.Map.Objects)
	}
	if got := m.Map.ObjectPreviews["goomba"]; got != preview {
		t.Fatalf("lost preview after room edits: %+v", got)
	}
}

func TestMapRoomExpansionKeepsIDsAndSharedArt(t *testing.T) {
	m, err := Open(editorFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	m.Map, err = assetsync.NewLayeredMap(60, 40)
	if err != nil {
		t.Fatal(err)
	}
	m.Map.Rooms = &assetsync.MapRoomLayout{Columns: 2, IDs: []int{1, 2, 40, 4}, NextID: 55, ProtectedBG: []int{2}, Playable: []int{1, 40}}
	m.Map.ObjectKinds = []string{"enemy"}
	m.Map.Objects = []assetsync.MapObject{{Kind: "enemy", Y: 20 * 8}}
	m.Map.LayerCells(0)[20*60] = 1
	m.Map.LayerCells(2)[2] = 1
	for _, d := range [][2]int{{-1, 0}, {0, -1}, {1, 0}, {0, 1}} {
		if err := m.AddMapRoomEdge(d[0], d[1]); err != nil {
			t.Fatal(err)
		}
	}
	if m.Map.RoomID(1, 2) != 40 || m.Map.RoomID(0, 1) != 55 || m.Map.Rooms.NextID != 67 || !m.Map.RoomPlayable(40) || m.Map.RoomPlayable(55) {
		t.Fatalf("IDs after expansion = %+v", m.Map.Rooms)
	}
	o := m.Map.Objects[0]
	if o.X != 240 || o.Y != 320 || m.Map.Cell(0, 30, 40) != 1 || m.Map.Cell(2, 2, 0) != 1 || m.Map.Cell(2, 32, 20) != 0 {
		t.Fatal("object and terrain must move together; shared layer must stay anchored")
	}
	clone := cloneMap(m.Map)
	clone.Rooms.IDs[9], clone.Rooms.Playable[1], clone.Rooms.ProtectedBG[0] = 0, 0, 3
	if m.Map.RoomID(1, 2) != 40 || !m.Map.RoomPlayable(40) || !m.Map.RoomLayerProtected(2) {
		t.Fatal("shallow copy of layout")
	}
	if err := m.ResizeMap(90, 40); err != nil {
		t.Fatal(err)
	}
	if m.Map.RoomPlayable(40) || len(m.Map.Objects) != 0 || m.Map.Rooms.NextID != 67 {
		t.Fatal("retired room not removed")
	}
	if err := m.ResizeMap(2, 20); err == nil || m.Map.Width != 90 {
		t.Fatal("cropped shared tiles")
	}
	if err := m.AddMapRoomEdge(0, 1); err != nil {
		t.Fatal(err)
	}
	if m.Map.RoomID(0, 2) != 67 {
		t.Fatal("reused retired ID")
	}
}

func TestMapRoomClearStripAndProtectedLayer(t *testing.T) {
	m := &Model{}
	var err error
	m.Map, err = assetsync.NewLayeredMap(34, 19)
	if err != nil {
		t.Fatal(err)
	}
	m.Map.Rooms = &assetsync.MapRoomLayout{Columns: 2, IDs: []int{6, 7}, ProtectedBG: []int{1}}
	m.Map.ObjectKinds = []string{"enemy"}
	m.Map.Objects = []assetsync.MapObject{{Kind: "enemy", X: 239}, {Kind: "enemy", X: 240}}
	for layer := range 4 {
		m.Map.LayerCells(layer)[29] = 1
		m.Map.LayerCells(layer)[30] = 2
		m.Map.LayerCells(layer)[34*19-1] = 3
	}
	if err := m.ClearMapRoom(1, 0, 1, true); err == nil || len(m.Map.Objects) != 2 || m.Map.Cell(1, 30, 0) != 2 {
		t.Fatal("protected clear did not reject the whole operation")
	}
	if err := m.ClearMapRoom(1, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if len(m.Map.Objects) != 2 || m.Map.Width != 34 || m.Map.RoomID(1, 0) != 7 || m.Map.Cell(0, 29, 0) != 1 || m.Map.Cell(0, 30, 0) != 0 || m.Map.Cell(0, 33, 18) != 0 || m.Map.Cell(2, 30, 0) != 2 {
		t.Fatal("clear changed strip geometry, other layers or placements")
	}
	if err := m.ClearMapRoom(1, 0, -1, true); err != nil {
		t.Fatal(err)
	}
	if len(m.Map.Objects) != 1 || m.Map.Objects[0].X != 239 || m.Map.Cell(3, 30, 0) != 2 {
		t.Fatal("objects-only clear crossed room boundary")
	}
}

func TestImplicitRoomsSurviveGridChangeSaveAndUndo(t *testing.T) {
	m, err := Open(editorFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	m.Map, err = assetsync.NewLayeredMap(60, 40)
	if err != nil {
		t.Fatal(err)
	}
	before := cloneMap(m.Map)
	if err := m.ResizeMap(90, 40); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Map.Rooms.IDs, []int{1, 2, 5, 3, 4, 6}) {
		t.Fatalf("changed old numbers: %v", m.Map.Rooms.IDs)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	m.Map = before
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(m.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Map.Rooms != nil || reloaded.Map.RoomID(1, 1) != 4 {
		t.Fatal("undo left stale explicit numbering")
	}
}

func TestDeletingStripRetiresID(t *testing.T) {
	m, err := Open(editorFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	m.Map, err = assetsync.NewLayeredMap(90, 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteMapRoom(1, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.AddMapRoomEdge(1, 0); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Map.Rooms.IDs, []int{1, 3, 4}) {
		t.Fatalf("strip IDs = %v", m.Map.Rooms.IDs)
	}
}
