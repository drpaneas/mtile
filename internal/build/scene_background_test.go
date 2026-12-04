package build

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
)

func TestCheckBackgroundsUsesLiveSheetMapAndGroupSources(t *testing.T) {
	editor, err := OpenSceneEditorProject(sceneProfileGroupFixture(t), "title")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range editor.Names() {
		pixels := make([][]int, 8)
		for i := range pixels {
			pixels[i] = make([]int, 8)
		}
		pixels[0][0] = 5
		sheet := &assetsync.Spritesheet{Width: 16, Height: 16, Sprites: []assetsync.SpriteRecord{
			{ID: 1, X: 8, Width: 8, Height: 8, Pixels: pixels},
		}}
		if err := assetsync.SaveSpritesheet(filepath.Join(editor.GroupDir, name), sheet); err != nil {
			t.Fatal(err)
		}
	}
	// Only the inactive scene imports this file. Scene-relative overlays
	// must never mask its entrypoint, while unsaved shared edits must apply.
	shared := filepath.Join(editor.GroupDir, "shared", "stage.lua")
	if err := os.MkdirAll(filepath.Dir(shared), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, []byte("function edit() end"), 0644); err != nil {
		t.Fatal(err)
	}
	writeScenePreviewSource(t, filepath.Join(editor.GroupDir, "stage"),
		"require(\"shared.stage\")\nfunction _update() edit() end\n"+scenePrintSource)
	saved, err := editor.CheckBackgrounds(nil, nil)
	if err != nil || !saved.Shared || saved.Required != 2 || saved.Capacity != 960 {
		t.Fatalf("saved backgrounds: %+v, %v", saved, err)
	}
	active, err := loadSceneBGAssets(editor.ProjectDir)
	if err != nil {
		t.Fatal(err)
	}
	active.MapROM[0] = 2
	active.SheetROM[8*active.SheetW] = 7
	overlay := map[string]string{GameFileName: scenePrintSource}
	u, err := editor.CheckBackgrounds(overlay, active)
	if err != nil || !u.Shared || u.Required != 3 || !strings.Contains(sceneBGMessage(u), "3/960 used, 957 free") {
		t.Fatalf("unsaved tile: %+v, %v", u, err)
	}
	overlay[shared] = "function edit() mset(0,0,1) end"
	u, err = editor.CheckBackgrounds(overlay, active)
	if err != nil || u.Shared || !strings.Contains(u.Reason, "stage") || !strings.Contains(u.Reason, "mset") {
		t.Fatalf("unsaved shared source: %+v, %v", u, err)
	}
	overlay[shared] = "function ("
	if _, err = editor.CheckBackgrounds(overlay, active); err == nil || !strings.Contains(err.Error(), "stage") {
		t.Fatalf("expected a named analysis failure, got %v", err)
	}
	if u, err := editor.CheckBackgrounds(nil, nil); err != nil || !reflect.DeepEqual(u, saved) {
		t.Fatalf("saved content changed: %+v, %v", u, err)
	}
}

func TestSceneBGCapacityRejectsOversizedIndependentBank(t *testing.T) {
	if _, err := sceneBGCapacity(4, 769); err == nil {
		t.Fatal("oversized independent bank presented as a sharing fallback")
	}
}
