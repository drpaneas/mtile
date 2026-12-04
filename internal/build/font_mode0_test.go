package build

import (
	"os"

	"path/filepath"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"

	"github.com/drpaneas/mtile/internal/transpiler"
)

func TestProjectFontAndBoundedPrintStayMode0(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "text")
	if err := CreateProject(dir, NewProjectOptions{SheetWidth: 8, SheetHeight: 8, MapWidth: 1, MapHeight: 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, GameFileName), []byte(`score=0 function _update() score=score+1 end function _draw() cls() print("Grüße Ω " .. score,0,0,7) end`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pico8", "arcade", "international"} {
		project, err := assetsync.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		project.Font, project.Renderer = name, "mode0"
		if err := assetsync.SaveProject(dir, project); err != nil {
			t.Fatal(err)
		}
		analysis := (Service{UseProjectRenderer: true}).CheckProject(dir, nil)
		if !analysis.RendererReady || analysis.Renderer.Selected != transpiler.RendererMode0 {
			t.Fatalf("%s: %+v", name, analysis.Diagnostics)
		}
	}
}
