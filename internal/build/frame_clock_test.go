package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/transpiler"
)

func TestProjectDisplayClockReachesBuildAndEditorFrontEnd(t *testing.T) {
	dir := checkProjectFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "game.lua"), []byte("function _draw() cls(0) end"), 0o644); err != nil {
		t.Fatal(err)
	}
	project, err := assetsync.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	project.FrameClock = "display"
	project.Renderer = "auto"
	if err := assetsync.SaveProject(dir, project); err != nil {
		t.Fatal(err)
	}
	for _, service := range []Service{{Renderer: transpiler.RendererAuto}, {UseProjectRenderer: true}} {
		analysis := service.CheckProject(dir, nil)
		if !analysis.RendererReady || analysis.Renderer.Selected != transpiler.RendererMode0 {
			t.Fatalf("project clock lost: %+v", analysis)
		}
	}
	analysis := (Service{Renderer: transpiler.RendererMode0}).CheckProject(dir, nil)
	if !analysis.RendererReady || analysis.Renderer.Selected != transpiler.RendererMode0 {
		t.Fatalf("forced M0 lost display clock: %+v", analysis)
	}
	analysis = (Service{ExperimentalTileCanvas: true}).CheckProject(dir, nil)
	if analysis.RendererReady || len(analysis.Diagnostics) == 0 || !strings.Contains(analysis.Diagnostics[0].Message, "[DISPLAY_CLOCK_MODE4]") {
		t.Fatalf("unproven experimental canvas accepted clock: %+v", analysis)
	}
}
