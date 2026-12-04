package assetsync

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMapObjectsCompanionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	sheet, authored := nativeFixture()
	authored.ObjectKinds = []string{"goomba"}
	authored.ObjectPreviews = map[string]MapObjectPreview{
		"goomba": {Pose: "Idle", LeftPose: "Stride L", RightPose: "Stride R", OffsetX: 2, OffsetY: -2},
	}
	authored.Objects = []MapObject{{Kind: "goomba", X: 8, Y: 1, Facing: -1, Warmup: 23}}
	writeTestProject(t, dir, canonicalPalette(), sheet, authored)
	got, err := LoadMap(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Objects, authored.Objects) || !slices.Equal(got.ObjectKinds, authored.ObjectKinds) {
		t.Fatalf("got kinds %v and objects %v", got.ObjectKinds, got.Objects)
	}
	if !maps.Equal(got.ObjectPreviews, authored.ObjectPreviews) {
		t.Fatalf("got previews %+v", got.ObjectPreviews)
	}
	tiles, err := os.ReadFile(filepath.Join(dir, "assets", "map.json"))
	if err != nil || strings.Contains(string(tiles), "\"object") {
		t.Fatalf("tile map contains companion data or failed to open: %s (%v)", tiles, err)
	}
	got.Objects = nil
	if err := SaveMap(dir, got); err != nil {
		t.Fatal(err)
	}
	companion, err := LoadMapObjects(dir)
	if err != nil || !slices.Equal(companion.ObjectKinds, []string{"goomba"}) || companion.Objects == nil || len(companion.Objects) != 0 {
		t.Fatalf("last object reappeared or the kind was lost: %+v (%v)", companion, err)
	}
	if !maps.Equal(companion.ObjectPreviews, authored.ObjectPreviews) {
		t.Fatalf("lost preview when removing last object: %+v", companion)
	}
}

func TestMapObjectPreviewSnapshot(t *testing.T) {
	// The editor snapshots the merged map through JSON for undo and redo.
	m := Map{ObjectKinds: []string{"hero"}, ObjectPreviews: map[string]MapObjectPreview{
		"hero": {Pose: "front", OffsetY: -2},
	}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var restored Map
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(m.ObjectPreviews, restored.ObjectPreviews) {
		t.Fatalf("lost preview in snapshot: %+v", restored)
	}
}

func TestMapObjectPreviewValidation(t *testing.T) {
	m := Map{ObjectKinds: []string{"hero"}, ObjectPreviews: map[string]MapObjectPreview{
		"hero": {Pose: "missing"},
	}}
	if err := m.ValidateObjects(); err != nil {
		t.Fatalf("missing pose blocked scene: %v", err)
	}
	m.ObjectPreviews["hero"] = MapObjectPreview{OffsetX: 32768}
	if err := m.ValidateObjects(); err == nil {
		t.Fatal("accepted oversized offset")
	}
	m.ObjectPreviews = map[string]MapObjectPreview{"disabled": {Pose: "idle"}}
	if err := m.ValidateObjects(); err == nil {
		t.Fatal("accepted disabled kind")
	}
}

func TestMapObjectValidation(t *testing.T) {
	for name, object := range map[string]MapObject{
		"disabled kind": {Kind: "koopa"},
		"outside map":   {Kind: "goomba", X: 16},
		"negative":      {Kind: "goomba", Y: -1},
		"facing":        {Kind: "goomba", Facing: 2},
		"warmup":        {Kind: "goomba", Warmup: 256},
	} {
		t.Run(name, func(t *testing.T) {
			data := Map{Width: 2, Height: 1, ObjectKinds: []string{"goomba"}, Objects: []MapObject{object}}
			if err := data.ValidateObjects(); err == nil {
				t.Fatalf("accepted %+v", object)
			}
		})
	}
}
