package assetsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMapRoomIDsAndPositions(t *testing.T) {
	m := Map{Width: 61, Height: 21}
	if cols, rows := m.RoomGrid(); cols != 3 || rows != 2 {
		t.Fatalf("room grid = %d by %d", cols, rows)
	}
	for _, layout := range []*MapRoomLayout{nil, {Columns: 3, IDs: []int{6, 40, 5, 9, 8, 7}}} {
		m.Rooms = layout
		for i := 0; i < 6; i++ {
			id := i + 1
			if layout != nil {
				id = layout.IDs[i]
			}
			c, r, ok := m.RoomPosition(id)
			if !ok || c != i%3 || r != i/3 || m.RoomID(c, r) != id {
				t.Fatalf("wrong position for room %d", id)
			}
		}
		if m.RoomID(3, 0) != 0 || m.RoomID(-1, 1) != 0 || m.RoomID(0, 2) != 0 {
			t.Fatal("point outside grid aliased a real room")
		}
		if _, _, ok := m.RoomPosition(100); ok {
			t.Fatal("found unknown ID")
		}
	}
}

func TestRoomLayoutCompanionWithoutObjects(t *testing.T) {
	dir := t.TempDir()
	sheet, m := nativeFixture()
	r := &MapRoomLayout{Columns: 1, IDs: []int{40}, NextID: 55, Playable: []int{40}, ProtectedBG: []int{1, 2, 3}}
	m.Rooms = r
	writeTestProject(t, dir, canonicalPalette(), sheet, m)
	raw, err := os.ReadFile(filepath.Join(dir, "assets", "map.json"))
	if err != nil || strings.Contains(string(raw), `"rooms"`) {
		t.Fatalf("tile map included rooms or read failed: %v", err)
	}
	got, err := LoadMap(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Rooms, r) || !got.RoomPlayable(40) || got.RoomPlayable(1) || got.RoomLayerProtected(0) || !got.RoomLayerProtected(2) {
		t.Fatalf("loaded layout = %+v", got.Rooms)
	}
	raw, err = json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot Map
	if err := json.Unmarshal(raw, &snapshot); err != nil || !reflect.DeepEqual(snapshot.Rooms, r) {
		t.Fatalf("undo snapshot lost room data: %v", err)
	}
}

func TestMapRoomLayoutValidation(t *testing.T) {
	for name, r := range map[string]MapRoomLayout{
		"empty":            {Columns: 2},
		"incomplete row":   {Columns: 2, IDs: []int{2}},
		"repeated":         {Columns: 2, IDs: []int{1, 1}},
		"zero":             {Columns: 2, IDs: []int{1, 0}},
		"too high":         {Columns: 2, IDs: []int{1, 32768}},
		"retired ID":       {Columns: 2, IDs: []int{2, 3}, NextID: 1},
		"wrong columns":    {Columns: 1, IDs: []int{1, 2}},
		"unknown playable": {Columns: 2, IDs: []int{1, 2}, Playable: []int{3}},
		"invalid layer":    {Columns: 2, IDs: []int{1, 2}, ProtectedBG: []int{4}},
	} {
		m := Map{Width: 60, Height: 20, Rooms: &r}
		if m.ValidateObjects() == nil {
			t.Errorf("accepted %s", name)
		}
	}
	file := MapObjectsFile{Rooms: &MapRoomLayout{Columns: 1, IDs: []int{1}}, ObjectKinds: []string{"actor"}, Objects: []MapObject{{Kind: "actor", X: 240}}}
	if file.validate() == nil {
		t.Error("companion accepted spawn outside grid")
	}
}
