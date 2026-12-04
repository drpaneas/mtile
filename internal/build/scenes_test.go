package build

import (
	"fmt"
	"go/format"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/transpiler"
)

const scenePrintSource = `function _draw()
 cls(0)
 map(0,0,0,0,0,31,21)
 print("A",8,8,7)
end
`

func TestSceneEditorChecksAtlasAndPackedText(t *testing.T) {
	group := sceneProfileGroupFixture(t)
	editor, err := OpenSceneEditorProject(group, "stage")
	if err != nil {
		t.Fatal(err)
	}
	svc := Service{UseProjectRenderer: true}
	edit := map[string]string{GameFileName: scenePrintSource}
	result := editor.CheckProject(svc, edit)
	if !result.RendererReady || !result.Renderer.Mode0Text || result.Renderer.HeapLinked {
		t.Fatalf("editor rejected unsaved atlas text: %+v", result.Diagnostics)
	}
	edit[GameFileName] = strings.Replace(scenePrintSource, "A", strings.Repeat("A", 128), 1)
	result = editor.CheckProject(svc, edit)
	if result.RendererReady || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "M0_SCENE_TEXT_PACKED" ||
		result.Diagnostics[0].Source != GameFileName || result.Diagnostics[0].Line != 4 {
		t.Fatalf("editor packed text diagnostic: %+v", result.Diagnostics)
	}
}

func TestSceneAtlasGroupAndPreviewLink(t *testing.T) {
	if _, err := exec.LookPath("tinygo"); err != nil || testing.Short() {
		t.Skip("requires a TinyGo link")
	}
	root := sceneProfileGroupFixture(t)
	writeScenePreviewSource(t, filepath.Join(root, "stage"), scenePrintSource)
	for _, preview := range []string{"", "stage"} {
		builder, err := NewService("", "")
		if err != nil {
			t.Fatal(err)
		}
		builder.UseProjectRenderer, builder.ScenePreview = true, preview
		result, err := builder.Build(root, filepath.Join(t.TempDir(), "game.gba"))
		if err != nil {
			t.Fatalf("preview %q: %v", preview, err)
		}
		if !result.RendererText || !strings.Contains(result.GeneratedGo, "ctx.InitHardware()\n    ctx.StageMode0SceneText(scenes[active].assets)") {
			t.Fatalf("preview %q did not link and stage text after hardware initialization", preview)
		}
	}
}

func TestSceneManifestRequiresNamedChildProjects(t *testing.T) {
	valid, err := parseScenes([]byte(`{"scenes":[{"name":"theater","path":"start"},{"name":"World 1","path":"worlds/one"}]}`))
	if err != nil || len(valid.Scenes) != 2 || valid.Scenes[0].Name != "theater" || valid.Scenes[1].Path != "worlds/one" {
		t.Fatalf("ordered scene manifest: %#v, %v", valid, err)
	}
	for _, invalid := range []string{
		`{"scenes":[]}`,
		`{"scenes":[{"name":"","path":"child"}]}`,
		`{"scenes":[{"name":"outer","path":"../other"}]}`,
		`{"scenes":[{"name":"same","path":"."}]}`,
		`{"scenes":[{"name":"outer","path":"start"},{"name":"outer","path":"stage"}]}`,
		`{"scenes":[{"name":"outer","path":"start","extra":true}]}`,
		`{"scenes":[{"name":"outer","path":"start"}]}{}`,
	} {
		if _, err := parseScenes([]byte(invalid)); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}

func TestSceneLinkPlanUsesMaximumRendererWorkingSet(t *testing.T) {
	plan := sceneLinkPlan{audioBank: -1}
	for i, report := range []transpiler.RendererReport{
		{Mode0Layers: 4, SceneSpriteCount: 144, ScenePoseStageWords: 0, Mode0PoseResident: true, Mode0OAMEntries: 8, Mode0Darkness: true},
		{Mode0Layers: 3, SceneSpriteCount: 96, ScenePoseStageWords: 688, Mode0PoseStreaming: true, Mode0OAMEntries: 20, NativeAudioLinked: true, Mode0BGCopy: true},
	} {
		if err := plan.add(i, report); err != nil {
			t.Fatal(err)
		}
	}
	if plan.flagBytes != 144 || plan.poseWords != 688 || plan.report.Mode0Layers != 4 || plan.report.Mode0OAMEntries != 20 || plan.audioBank != 1 || !plan.report.Mode0PoseStreaming || !plan.report.Mode0PoseResident || !plan.report.Mode0BGCopy || !plan.report.Mode0Darkness {
		t.Fatalf("plan did not reuse the maximum working set: %+v", plan)
	}
	if err := plan.add(2, transpiler.RendererReport{NativeAudioLinked: true}); err == nil {
		t.Fatal("two audio banks cannot own the same hardware")
	}
	source := renderSceneShell(2, plan, false)
	if _, err := format.Source([]byte(source)); err != nil {
		t.Fatal(err)
	}
	if strings.Count(source, "var ctx rt.Context") != 1 || !strings.Contains(source, "poseStageRAM [688]uint32") || !strings.Contains(source, "bank1.InitAudio") || !strings.Contains(source, "bank1.PresentAudio") {
		t.Fatal("generated shell does not share cartridge working memory and services")
	}
}

func TestSceneFlagRAMUsesLargestWritableBank(t *testing.T) {
	plan := newSceneLinkPlan()
	for i, bank := range []transpiler.RendererReport{
		{SceneSpriteCount: 800, SceneFlagsReadOnly: true},
		{SceneSpriteCount: 64},
		{SceneSpriteCount: 32},
	} {
		if err := plan.add(i, bank); err != nil {
			t.Fatal(err)
		}
		preview := newSceneLinkPlan()
		if err := preview.add(0, bank); err != nil {
			t.Fatal(err)
		}
		want := []int{0, 64, 32}[i]
		if preview.flagBytes != want || !strings.Contains(renderScenePreviewShell(preview), fmt.Sprintf("var flagRAM [%d]byte", want)) {
			t.Errorf("scene %d preview expected %d flag bytes", i, want)
		}
	}
	if plan.flagBytes != 64 || !strings.Contains(renderSceneShell(3, plan, false), "var flagRAM [64]byte") {
		t.Fatal("mixed group should reuse 64 bytes for both writable scenes")
	}
}

func TestSceneGeneratedGoIncludesCoalescedSource(t *testing.T) {
	got := sceneGeneratedGo("package main\n", []string{"package bank0\n", "package bank1\n"}, "package sharedcode\n")
	want := "// main.go\npackage main\n\n// bank0/scene.go\npackage bank0\n\n// bank1/scene.go\npackage bank1\n\n// sharedcode/shared.go\npackage sharedcode\n"
	if got != want {
		t.Fatalf("labeled Go source = %q, want %q", got, want)
	}
}
