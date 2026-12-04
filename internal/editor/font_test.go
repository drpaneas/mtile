package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
)

func TestSharedFontSavedOnlyAfterAnEdit(t *testing.T) {
	group := t.TempDir()
	manifest := []byte(`{"scenes":[{"path":"title"},{"path":"game"}]}`)
	if err := os.WriteFile(filepath.Join(group, "scenes.json"), manifest, 0644); err != nil {
		t.Fatal(err)
	}
	font, err := assetsync.LoadFont("", "pico8")
	if err != nil {
		t.Fatal(err)
	}
	font.Name = "shared"
	if err := assetsync.SaveFont(group, font); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(group, "assets"), filepath.Join(group, "shared")); err != nil {
		t.Fatal(err)
	}
	open := func(scene string) *Model {
		m := &Model{Dir: filepath.Join(group, scene)}
		if err := os.Mkdir(m.Dir, 0755); err != nil {
			t.Fatal(err)
		}
		m.Project.Font = font.Name
		if err := m.LoadFonts(); err != nil || !m.IsSharedFont(font.Name) {
			t.Fatalf("open shared font in %s: %v", scene, err)
		}
		return m
	}
	title, game := open("title"), open("game")
	if err := title.SetFontAdvance(4); err != nil {
		t.Fatal(err)
	}
	if err := title.saveFonts(); err != nil {
		t.Fatal(err)
	}
	if err := game.saveFonts(); err != nil {
		t.Fatal(err)
	}
	saved, err := assetsync.LoadFont(game.Dir, font.Name)
	if err != nil || saved.Advance != 4 {
		t.Fatalf("saving unedited game scene lost the title scene's font edit: %v", err)
	}
}

func TestFontEditingCannotBypassContract(t *testing.T) {
	m := &Model{Dir: t.TempDir()}
	if err := m.LoadFonts(); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFontPixel('A', 0, 0, true); err == nil {
		t.Fatal("edited builtin")
	}
	if err := m.CreateFont("custom", true); err != nil {
		t.Fatal(err)
	}
	if len(m.ActiveFont().Glyphs) <= 95 {
		t.Fatal("blank lacks international repertoire")
	}
	for _, point := range [][2]int{{6, 0}, {0, 10}, {-1, 0}, {0, -1}, {100, 100}} {
		if err := m.SetFontPixel('A', point[0], point[1], true); err == nil {
			t.Fatal("painted outside bitmap")
		}
	}
	if err := m.SetFontPixel(' ', 0, 0, true); err == nil {
		t.Fatal("painted spacing")
	}
	if err := m.SetFontPixel('Ω', 3, 4, true); err != nil {
		t.Fatal(err)
	}
	if err := m.AddFontGlyph('Ж'); err != nil {
		t.Fatal(err)
	}
	if err := m.AddFontGlyph(0xd800); err == nil {
		t.Fatal("invalid scalar")
	}
	if err := m.AddFontGlyph(0x301); err == nil {
		t.Fatal("combining mark accepted")
	}
	if err := m.CreateFont("../escape", false); err == nil {
		t.Fatal("traversal")
	}
	if err := m.saveFonts(); err != nil {
		t.Fatal(err)
	}
	saved, err := assetsync.LoadFont(m.Dir, "custom")
	if err != nil {
		t.Fatal(err)
	}
	compiled, _ := assetsync.CompileFont(saved)
	if *compiled.Columns('Ω') != [6]uint16{0, 0, 0, 16} {
		t.Fatal("glyph persistence")
	}
	if err := m.SelectFont("german"); err != nil {
		t.Fatal(err)
	}
	if err := m.SelectFont("custom"); err != nil {
		t.Fatal(err)
	}
	copied := m.ActiveFont()
	if err := m.CreateFont("copy", false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFontPixel('Ω', 0, 0, true); err != nil {
		t.Fatal(err)
	}
	if copied.Glyphs[0].Columns[0] != 0 {
		t.Fatal("copy aliased source")
	}
	if err := m.validateFonts(); err != nil {
		t.Fatal(err)
	}
}
