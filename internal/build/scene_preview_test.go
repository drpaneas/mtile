package build

import (
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestScenePreviewTargetsAreDeterministic(t *testing.T) {
	projects := []sceneProject{{Name: "title"}, {Name: "stage"}, {Name: "credits"}}
	targets, ids := scenePreviewTargets(projects, 1)
	want := []string{"stage", "title", "credits"}
	if !slices.Equal(targets, want) || len(ids) != len(want) {
		t.Fatalf("targets = %v, IDs = %v", targets, ids)
	}
	for id, name := range want {
		if got, ok := ids[name]; !ok || got != id {
			t.Fatalf("id for %q = %d, want %d", name, got, id)
		}
	}
	if projects[0].Name != "title" || projects[1].Name != "stage" {
		t.Fatal("preview reordered the original manifest")
	}
}

func TestScenePreviewShellPublishesExitAfterPresent(t *testing.T) {
	plan := sceneProfilePlan(t)
	source := renderScenePreviewShell(plan)
	if _, err := format.Source([]byte(source)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(source, `debugMailbox.Add("@scene_exit", rt.NumVal(rt.FromInt(sceneExit)))`) {
		t.Fatal("preview does not publish the exit destination")
	}
	loop := source[strings.Index(source, "func main()"):]
	present := strings.Index(loop, "ctx.EndMode0DisplayFrame()")
	publish := strings.Index(loop, "publishProfile()")
	halt := strings.Index(loop, "if sceneExit > 0 {\n")
	if present < 0 || publish <= present || halt <= publish || strings.Contains(loop, "enterScene(active)") {
		t.Fatal("scene preview must present and publish the exit before halting gameplay")
	}
	for _, profile := range []bool{false, true} {
		if strings.Contains(renderSceneShell(2, plan, profile), ScenePreviewExitWatch) {
			t.Fatalf("the full scene group retained the preview exit watch (profile=%v)", profile)
		}
	}
}

func TestSceneOnlyBuildRejectsUnknownSelectionAndDestination(t *testing.T) {
	group := sceneProfileGroupFixture(t)
	output := filepath.Join(t.TempDir(), "preview.gba")
	service := Service{UseProjectRenderer: true, ScenePreview: "missing"}
	if _, err := service.Build(group, output); err == nil || !strings.Contains(err.Error(), `"missing"`) {
		t.Fatalf("missing scene preview = %v", err)
	}
	service.ScenePreview = "stage"
	if _, err := service.Build(filepath.Join(group, "stage"), output); err == nil || !strings.Contains(err.Error(), "scene group") {
		t.Fatalf("scene-only single project = %v", err)
	}
	path := filepath.Join(group, "stage", "game.lua")
	source := "function _update() scene(\"never-declared\") end\nfunction _draw() map() end\n"
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Build(group, output); err == nil || !strings.Contains(err.Error(), "M0_SCENE_UNKNOWN") {
		t.Fatalf("unknown preview destination = %v", err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("invalid scene preview published a ROM: %v", err)
	}
}

func writeScenePreviewSource(t *testing.T, dir, source string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, GameFileName), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}
