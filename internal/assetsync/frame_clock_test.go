package assetsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectFrameClockDefaultsPersistsAndRejectsUnknown(t *testing.T) {
	dir := t.TempDir()
	p, err := LoadProject(dir)
	if err != nil || p.FrameClock != "" {
		t.Fatalf("legacy frame clock = %q, %v", p.FrameClock, err)
	}
	for _, clock := range []string{"", "game", "display"} {
		p.FrameClock = clock
		if err := SaveProject(dir, p); err != nil {
			t.Fatal(err)
		}
		got, err := LoadProject(dir)
		if err != nil || got.FrameClock != clock {
			t.Fatalf("clock roundtrip %q: %+v, %v", clock, got, err)
		}
	}
	p.FrameClock = "adaptive"
	if err := SaveProject(dir, p); err == nil || !strings.Contains(err.Error(), "frameClock") {
		t.Fatalf("invalid save: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "project.json"), []byte(`{"frameClock":"adaptive"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProject(dir); err == nil || !strings.Contains(err.Error(), "frameClock") {
		t.Fatalf("invalid load: %v", err)
	}
}
