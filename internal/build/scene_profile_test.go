package build

import (
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/transpiler"
	rt "github.com/drpaneas/mtile/runtime"
)

func sceneProfilePlan(t *testing.T) sceneLinkPlan {
	t.Helper()
	plan := sceneLinkPlan{audioBank: -1, mapChunks: transpiler.NewMapChunkPool()}
	if err := plan.add(0, transpiler.RendererReport{Mode0Layers: 2, SceneSpriteCount: 64}); err != nil {
		t.Fatal(err)
	}
	return plan
}

// A shipped scene cartridge must contain no GLUD publication path at all: no
// mailbox storage in the reserved section, no snapshot read and no profiler.
func TestReleaseSceneShellHasNoProfilePath(t *testing.T) {
	source := renderSceneShell(1, sceneProfilePlan(t), false)
	if _, err := format.Source([]byte(source)); err != nil {
		t.Fatalf("release scene shell does not parse: %v", err)
	}
	for _, forbidden := range []string{
		"debugMailbox", "DebugMailbox", ".debug_mailbox", "SetProfiling",
		"PerformanceStats", "DebugSnapshot",
	} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("release scene shell retained %q", forbidden)
		}
	}
	if !strings.Contains(source, "func beginProfile() {}") || !strings.Contains(source, "func publishProfile() {}") {
		t.Fatal("release scene shell must stub both telemetry hooks")
	}
}

func TestSceneProfileShellPublishesTruthfulHeaplessTelemetry(t *testing.T) {
	source := renderSceneShell(1, sceneProfilePlan(t), true)
	if _, err := format.Source([]byte(source)); err != nil {
		t.Fatalf("profile scene shell does not parse: %v", err)
	}
	for _, required := range []string{
		"//go:section .debug_mailbox",
		"var debugMailbox rt.DebugMailbox",
		"func beginProfile() { ctx.SetProfiling(true) }",
		"stats := ctx.PerformanceStats()",
		"stats.HeapCapacity, stats.HeapHandleLimit = 0, 0",
		"debugMailbox.Begin(stats)",
		"debugMailbox.End()",
	} {
		if !strings.Contains(source, required) {
			t.Fatalf("profile scene shell is missing %q", required)
		}
	}
	// DebugSnapshot walks the OBJ pose cache; that scan is too expensive to
	// repeat on every display frame and a scene bank has no watches to carry.
	if strings.Contains(source, "DebugSnapshot") {
		t.Fatal("profile scene shell must not take the per-frame OBJ snapshot")
	}
	// The published snapshot must describe a closed display tick, and the
	// scene switch path must stay exactly as the release shell runs it.
	loop := source[strings.Index(source, "func main()"):]
	publish := strings.Index(loop, "publishProfile()")
	end := strings.Index(loop, "ctx.EndMode0DisplayFrame()")
	if publish < 0 || end < 0 || publish < end {
		t.Fatal("telemetry must be published after the display tick is closed")
	}
	if wait := strings.Index(loop, "ctx.WaitVDraw()"); wait < publish {
		t.Fatal("telemetry must be published before the frame's VDraw wait")
	}
	start := strings.Index(loop, "ctx.BeginProfilePhase(rt.ProfileUpdate)")
	enter := strings.Index(loop, "enterScene(active)")
	updated := strings.Index(loop, "ctx.EndProfilePhase(rt.ProfileUpdate)")
	commit := strings.Index(loop, "ctx.PresentMode0Scene(")
	if start < 0 || enter <= start || updated <= enter || commit <= updated || end <= commit || strings.Contains(loop, "continue") {
		t.Fatal("scene switches must complete and publish the same timed tick as other updates")
	}
}

// The preview reuses the helper's fixed mailbox contract rather than adding a
// wire format, so the reserved section must still fit the shared size.
func TestSceneProfileMailboxFitsReservedSection(t *testing.T) {
	if rt.DebugMailboxSize != 512 {
		t.Fatalf("preview mailbox contract changed: %d", rt.DebugMailboxSize)
	}
}

func TestSceneProfileIsSeparateFromDebugBuilds(t *testing.T) {
	// Scene groups reject Debug because scene banks need heapless forced
	// Mode 0; SceneProfile must not smuggle that rejected configuration in.
	service := Service{Renderer: transpiler.RendererMode0, SceneProfile: true}
	if service.Debug {
		t.Fatal("SceneProfile must not imply the full Debug preview")
	}
	if _, err := service.buildScenes(t.Context(), t.TempDir(), "", []byte(`{"scenes":[{"name":"a","path":"a"}]}`)); err == nil {
		t.Fatal("a missing scene project must still fail the build")
	}
	debugService := Service{Renderer: transpiler.RendererMode0, Debug: true, SceneProfile: true}
	_, err := debugService.buildScenes(t.Context(), t.TempDir(), "", []byte(`{"scenes":[{"name":"a","path":"a"}]}`))
	if err == nil || !strings.Contains(err.Error(), "scene groups require Mode 0 CLI builds") {
		t.Fatalf("Debug scene group = %v, want the heapless Mode 0 rejection", err)
	}
}

// sceneProfileGroupFixture writes a two-scene group with streamed maps.
func sceneProfileGroupFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	names := []sceneProject{{Name: "title", Path: "title"}, {Name: "stage", Path: "stage"}}
	for index, scene := range names {
		dir := filepath.Join(root, scene.Path)
		// Exercise the large-map path in both children.
		if err := CreateProject(dir, NewProjectOptions{SheetWidth: 16, SheetHeight: 16, MapWidth: 160, MapHeight: 120}); err != nil {
			t.Fatal(err)
		}
		project, err := assetsync.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		project.Renderer = "mode0"
		project.FrameClock = "display"
		if err := assetsync.SaveProject(dir, project); err != nil {
			t.Fatal(err)
		}
		// An all-empty plane is not retained, and an unretained plane is not
		// streamed; give the scene one real tile to place.
		mapData, err := assetsync.LoadMap(dir)
		if err != nil {
			t.Fatal(err)
		}
		for cell := range mapData.Cells {
			mapData.Cells[cell] = 1
		}
		if err := assetsync.SaveMap(dir, mapData); err != nil {
			t.Fatal(err)
		}
		source := "function _update()\nend\n\nfunction _draw()\n  cls(" + string(rune('0'+index)) + ")\n  map(0, 0, 0, 0, 0, 31, 21)\nend\n"
		if err := os.WriteFile(filepath.Join(dir, GameFileName), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := json.Marshal(sceneManifest{Scenes: names})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scenes.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// The shell above is only proven by a real link: TinyGo must accept the
// mailbox in its reserved section alongside the scene banks, and the linked
// ROM must still pass this package's own validation. Skips without tinygo so
// the rest of the suite stays hermetic.
func TestSceneProfileShellLinksWithRealTinyGo(t *testing.T) {
	if _, err := exec.LookPath("tinygo"); err != nil {
		t.Skip("tinygo not found on PATH")
	}
	if testing.Short() {
		t.Skip("skipping a real TinyGo link in -short mode")
	}
	root := sceneProfileGroupFixture(t)
	output := t.TempDir()
	for _, profile := range []bool{false, true} {
		service, err := NewService("", "")
		if err != nil {
			t.Fatal(err)
		}
		service.UseProjectRenderer = true
		service.SceneProfile = profile
		rom := filepath.Join(output, fmt.Sprintf("scene-profile-%t.gba", profile))
		result, err := service.Build(root, rom)
		if err != nil {
			t.Fatalf("scene group link with profile=%t: %v", profile, err)
		}
		if result.SceneBanks != 2 || !result.DisplayFrameClock {
			t.Fatalf("result = %d banks, display clock %v", result.SceneBanks, result.DisplayFrameClock)
		}
		linked, err := os.ReadFile(rom)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateROM(linked); err != nil {
			t.Fatalf("scene cartridge with profile=%t fails validation: %v", profile, err)
		}
	}
}

func TestSceneBorrowsNativeSoundsFromLaterBank(t *testing.T) {
	root := sceneProfileGroupFixture(t)
	guest, owner := filepath.Join(root, "title"), filepath.Join(root, "stage")
	writeNativeCH1Fixture(t, owner)
	draw := "function _draw() cls(0) map(0, 0, 0, 0, 0, 31, 21) end\n"
	writeScenePreviewSource(t, owner, "function _init() sfx(0) end\n"+draw)
	writeScenePreviewSource(t, guest, "function _init() sfx(99) end\n"+draw)
	service := Service{UseProjectRenderer: true}
	rom := filepath.Join(t.TempDir(), "game.gba")
	for _, selection := range []string{"", "title"} {
		service.ScenePreview = selection
		if _, err := service.Build(root, rom); err == nil || !strings.Contains(err.Error(), "sfx ID 99") {
			t.Fatalf("preview %q: guest should validate against its owner's clip IDs: %v", selection, err)
		}
	}
	editor, err := OpenSceneEditorProject(root, "title")
	if err != nil {
		t.Fatal(err)
	}
	overlay := map[string]string{"game.lua": "function _init() sfx(0) end\n" + draw}
	if result := editor.CheckProject(service, overlay); !result.RendererReady {
		t.Fatalf("editor rejected the guest's unsaved call to a shared sound: %+v", result.Diagnostics)
	}
	writeScenePreviewSource(t, owner, "function _init(\n")
	if result := editor.CheckProject(service, overlay); !result.RendererReady {
		t.Fatalf("a valid guest should be able to use the sole library while its owner's Lua is unfinished: %+v", result.Diagnostics)
	}
	writeScenePreviewSource(t, owner, "function _init() sfx(0) end\n"+draw)
	if _, err := exec.LookPath("tinygo"); err != nil || testing.Short() {
		t.Skip("the positive checks link real TinyGo cartridges")
	}
	writeScenePreviewSource(t, guest, "function _init() sfx(0) end\n"+draw)
	builder, err := NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	builder.UseProjectRenderer = true
	for _, selection := range []string{"", "title"} {
		builder.ScenePreview = selection
		result, err := builder.Build(root, rom)
		if err != nil || result.AudioVoices != 4 || result.AudioROMBytes == 0 {
			t.Fatalf("preview %q: expected one linked PSG library, got %d voices and %d audio bytes: %v", selection, result.AudioVoices, result.AudioROMBytes, err)
		}
	}
}

func TestSceneBuildReportsGeneratedGoWarningsAndAudio(t *testing.T) {
	if _, err := exec.LookPath("tinygo"); err != nil {
		t.Skip("tinygo not found on PATH")
	}
	if testing.Short() {
		t.Skip("skipping a real TinyGo link in -short mode")
	}
	root := sceneProfileGroupFixture(t)
	title, stage := filepath.Join(root, "title"), filepath.Join(root, "stage")
	writeNativeCH1Fixture(t, title)
	writeScenePreviewSource(t, title, "function _init() sfx(0) end\nfunction _draw() cls(0) map(0, 0, 0, 0, 0, 31, 21) end\n")
	writeScenePreviewSource(t, stage, "function _draw() cls(1) map(0, 0, 0, 0, 0, 31, 21) pspr(999, 8, 8) end\n")

	for _, preview := range []string{"", "stage"} {
		t.Run("preview="+preview, func(t *testing.T) {
			service, err := NewService("", "")
			if err != nil {
				t.Fatal(err)
			}
			service.UseProjectRenderer, service.SceneProfile, service.KeepWork = true, true, true
			service.ScenePreview = preview
			var warnings []string
			service.Trace = func(event Event) {
				if event.Phase == PhaseTranspile && strings.HasPrefix(event.Message, "Warning: ") {
					warnings = append(warnings, strings.TrimPrefix(event.Message, "Warning: "))
				}
			}
			result, err := service.Build(root, filepath.Join(t.TempDir(), "game.gba"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(result.WorkDir) })

			sources := []string{"main.go", "bank0/scene.go"}
			if preview == "" {
				sources = append(sources, "bank1/scene.go")
				if result.AudioROMBytes == 0 || result.AudioVoices != 4 ||
					result.AudioProfile != assetsync.NativeAudioProfile || result.AudioPSGRatio != 100 {
					t.Fatalf("expected linked PSG summary, got bytes=%d voices=%d profile=%q ratio=%d",
						result.AudioROMBytes, result.AudioVoices, result.AudioProfile, result.AudioPSGRatio)
				}
			} else if result.AudioROMBytes != 0 || result.AudioVoices != 0 || result.AudioProfile != "" || result.AudioPSGRatio != 0 {
				t.Fatal("preview included audio from an unlinked sibling")
			}
			if result.SceneBanks != len(sources)-1 {
				t.Fatalf("unexpected scene bank count %d", result.SceneBanks)
			}
			var wantSource strings.Builder
			for i, path := range sources {
				data, err := os.ReadFile(filepath.Join(result.WorkDir, filepath.FromSlash(path)))
				if err != nil {
					t.Fatal(err)
				}
				if i > 0 {
					wantSource.WriteByte('\n')
				}
				fmt.Fprintf(&wantSource, "// %s\n", path)
				wantSource.Write(data)
			}
			if result.GeneratedGo != wantSource.String() {
				t.Fatalf("generated Go differs from staged source (got %d bytes, want %d)", len(result.GeneratedGo), wantSource.Len())
			}
			if len(warnings) != 1 || len(result.Warnings) != 1 || warnings[0] != result.Warnings[0] ||
				!strings.HasPrefix(warnings[0], "scene \"stage\": ") ||
				!strings.Contains(warnings[0], filepath.Join("stage", GameFileName)+":1:") ||
				!strings.Contains(warnings[0], "PSPR_ID_OUT_OF_RANGE") {
				t.Fatalf("trace warnings=%q, result warnings=%q", warnings, result.Warnings)
			}
		})
	}
}
