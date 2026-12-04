package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditorSceneSelectionDoesNotChangeBootOrder(t *testing.T) {
	root := t.TempDir()
	if scene, err := OpenSceneEditorProject(root, ""); err != nil || scene != nil {
		t.Fatalf("ordinary project: %+v, %v", scene, err)
	}
	for _, child := range []string{"opening", "course"} {
		if err := os.Mkdir(filepath.Join(root, child), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data := []byte(`{"editorScene":"world1","scenes":[{"name":"title","path":"opening"},{"name":"world1","path":"course"}]}`)
	if err := os.WriteFile(filepath.Join(root, "scenes.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	defaultScene, err := OpenSceneEditorProject(root, "")
	if err != nil || defaultScene.Name != "world1" || filepath.Base(defaultScene.ProjectDir) != "course" || defaultScene.sceneIDs["title"] != 0 {
		t.Fatalf("configured scene: %+v, %v", defaultScene, err)
	}
	chosen, err := OpenSceneEditorProject(root, "title")
	if err != nil || chosen.Name != "title" || filepath.Base(chosen.ProjectDir) != "opening" {
		t.Fatalf("chosen scene: %+v, %v", chosen, err)
	}
	if _, err := OpenSceneEditorProject(root, "unknown"); err == nil {
		t.Fatal("unknown editor scene was accepted")
	}
}
