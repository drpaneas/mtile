package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlayRoomRejectsFullGroupAndUnconfiguredChild(t *testing.T) {
	group := sceneProfileGroupFixture(t)
	writeScenePreviewSource(t, filepath.Join(group, "stage"), "require(\"mtile_map_objects\")\n")
	output := filepath.Join(t.TempDir(), "room.gba")
	for _, tc := range []struct {
		scene, diagnostic string
	}{
		{"", "play room requires a single scene preview"},
		{"title", "play room requires the mtile_map_objects module"},
		{"stage", "room 40 is not playable"},
	} {
		service := Service{UseProjectRenderer: true, ScenePreview: tc.scene, PreviewRoom: 40}
		if _, err := service.Build(group, output); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Fatalf("scene %q: expected %q, got %v", tc.scene, tc.diagnostic, err)
		}
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("rejected room launch published a ROM: %v", err)
	}
}
