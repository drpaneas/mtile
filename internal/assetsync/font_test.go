package assetsync

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSharedFontMembershipAndLocalOverride(t *testing.T) {
	root := t.TempDir()
	scene := filepath.Join(root, "chapters", "game")
	other := filepath.Dir(scene)
	if err := os.MkdirAll(scene, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scenes.json"), []byte(`{"scenes":[{"path":"chapters/game"}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	f := fontBFixture()
	f.Name, f.Advance = "small", 4
	if err := SaveFont(root, f); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "assets"), filepath.Join(root, "shared")); err != nil {
		t.Fatal(err)
	}
	if names, err := ListFonts(scene); err != nil || !slices.Contains(names, f.Name) || !IsSharedFont(scene, f.Name) {
		t.Fatalf("nested scene cannot select shared font: %v %v", names, err)
	}
	if _, err := LoadFont(other, f.Name); err == nil {
		t.Fatal("undeclared directory inherited group font")
	}
	f.Advance = 8
	if err := writeJSON(filepath.Join(scene, "assets", "fonts", "small.json"), f); err != nil {
		t.Fatal(err)
	}
	if local, err := LoadFont(scene, f.Name); err != nil || local.Advance != 8 || IsSharedFont(scene, f.Name) {
		t.Fatalf("local font did not take precedence: %v", err)
	}
}

func contractFont() *Font {
	f := &Font{Version: 1, Name: "test", CellWidth: 6, CellHeight: 8, Width: 4, Height: 5}
	for cp := 32; cp <= 126; cp++ {
		cols := []int{0, 0, 0, 0}
		if cp == '?' {
			cols[0] = 1
		}
		f.Glyphs = append(f.Glyphs, FontGlyph{Codepoint: cp, Columns: cols})
	}
	return f
}

func TestFontAdvanceRoundTripAndROM(t *testing.T) {
	dir := t.TempDir()
	f := fontBFixture()
	for _, advance := range []int{0, 1, 4, 6, 12} {
		f.Advance = advance
		if err := SaveFont(dir, f); err != nil {
			t.Fatal(err)
		}
		saved, err := LoadFont(dir, f.Name)
		if err != nil {
			t.Fatal(err)
		}
		font, err := CompileFont(saved)
		if err != nil {
			t.Fatal(err)
		}
		want := advance
		if want == 0 {
			want = 6
		}
		if saved.Advance != advance || font.CharAdvance() != want || font.Columns('A')[5] != 512 {
			t.Fatalf("advance %d lost spacing or glyph pixels", advance)
		}
		decl := FontGoDeclaration(font)
		if advance == 0 && strings.Contains(decl, "Advance:") ||
			advance != 0 && !strings.Contains(decl, "Advance:"+strconv.Itoa(advance)) {
			t.Fatalf("ROM declaration does not match advance %d", advance)
		}
	}
	for _, invalid := range []int{-1, 13} {
		f.Advance = invalid
		if err := SaveFont(dir, f); err == nil {
			t.Fatalf("saved invalid advance %d", invalid)
		}
	}
	saved, err := LoadFont(dir, f.Name)
	if err != nil || saved.Advance != 12 {
		t.Fatal("invalid advance damaged the saved font")
	}
}

func TestFontContract(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Font)
	}{
		{"version", func(f *Font) { f.Version = 2 }},
		{"legacy advance", func(f *Font) { f.Advance = 4 }},
		{"name traversal", func(f *Font) { f.Name = "../font" }},
		{"cell width", func(f *Font) { f.CellWidth = 5 }},
		{"cell height", func(f *Font) { f.CellHeight = 9 }},
		{"bitmap width", func(f *Font) { f.Width = 5 }},
		{"bitmap height", func(f *Font) { f.Height = 6 }},
		{"short columns", func(f *Font) { f.Glyphs[1].Columns = []int{1} }},
		{"long columns", func(f *Font) { f.Glyphs[1].Columns = []int{1, 2, 3, 4, 5} }},
		{"sixth row", func(f *Font) { f.Glyphs[1].Columns[0] = 32 }},
		{"negative pixel", func(f *Font) { f.Glyphs[1].Columns[0] = -1 }},
		{"nonblank space", func(f *Font) { f.Glyphs[0].Columns[0] = 1 }},
		{"blank fallback", func(f *Font) { f.Glyphs['?'-32].Columns[0] = 0 }},
		{"missing ascii", func(f *Font) { f.Glyphs = f.Glyphs[1:] }},
		{"duplicate", func(f *Font) { f.Glyphs[1].Codepoint = 32 }},
		{"control", func(f *Font) { f.Glyphs[1].Codepoint = 127 }},
		{"surrogate", func(f *Font) { f.Glyphs[1].Codepoint = 0xd800 }},
		{"beyond unicode", func(f *Font) { f.Glyphs[1].Codepoint = 0x110000 }},
		{"combining mark", func(f *Font) { f.Glyphs[1].Codepoint = 0x301 }},
		{"bidi control", func(f *Font) { f.Glyphs[1].Codepoint = 0x202e }},
		{"capacity", func(f *Font) {
			for i := 0; i <= MaxFontExtraGlyphs; i++ {
				f.Glyphs = append(f.Glyphs, FontGlyph{Codepoint: 0x400 + i, Columns: []int{0, 0, 0, 0}})
			}
		}},
	}
	if err := ValidateFont(contractFont()); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFont(nil); err == nil {
		t.Fatal("nil accepted")
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := contractFont()
			tt.change(f)
			if err := ValidateFont(f); err == nil {
				t.Fatal("invalid font accepted")
			}
		})
	}
	f := contractFont()
	f.Glyphs = append(f.Glyphs, FontGlyph{Codepoint: 'Ω', Columns: []int{31, 17, 31, 0}})
	if err := ValidateFont(f); err != nil {
		t.Fatal(err)
	}
}

func TestFontPresetsAndRoundTrip(t *testing.T) {
	for _, name := range BuiltinFontNames {
		t.Run(name, func(t *testing.T) {
			f, err := LoadFont(t.TempDir(), name)
			if err != nil {
				t.Fatal(err)
			}
			if err = ValidateFont(f); err != nil {
				t.Fatal(err)
			}
			compiled, err := CompileFont(f)
			if err != nil {
				t.Fatal(err)
			}
			if len(compiled.Extra) > 128 {
				t.Fatal("capacity")
			}
		})
	}
	f, _ := LoadFont("", "international")
	f.Name = "my-font"
	dir := t.TempDir()
	if err := SaveFont(dir, f); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFont(dir, f.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Glyphs) != len(f.Glyphs) {
		t.Fatal("lost glyphs")
	}
	names, err := ListFonts(dir)
	if err != nil || len(names) != len(BuiltinFontNames)+1 {
		t.Fatalf("names=%v: %v", names, err)
	}
	if _, err := LoadFont(dir, "../font"); err == nil {
		t.Fatal("traversal accepted")
	}
	f.Name = "pico8"
	if err := SaveFont(dir, f); err == nil {
		t.Fatal("overwrote builtin")
	}
	for _, entry := range []struct{ name, text string }{{"greek", "ΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡΣΤΥΦΧΨΩαβγδεζηθικλμνξοπρςστυφχψωΆΈΉΊΌΎΏάέήίόύώΪΫϊϋΐΰ"}, {"german", "ÄÖÜäöüßẞ"}} {
		f, _ := LoadFont("", entry.name)
		compiled, _ := CompileFont(f)
		for _, cp := range entry.text {
			found := false
			for _, g := range compiled.Extra {
				if g.Codepoint == cp {
					found = true
					if g.Columns == [6]uint16{} {
						t.Errorf("blank %c", cp)
					}
				}
			}
			if !found {
				t.Errorf("missing %c", cp)
			}
		}
	}
}
