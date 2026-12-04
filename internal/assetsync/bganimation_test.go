package assetsync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const bgAnimationExample = `{"version":1,"clips":[{"name":"course_tiles","loop":true,"tracks":[{"destinations":[207,208],"ticksPerFrame":8,"phaseTicks":0,"frames":[[207,208],[320,322]]}]}]}`

func writeBGAnimation(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "bg-animation.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBGAnimationMissingFileIsEmpty(t *testing.T) {
	file, err := LoadBGAnimation(t.TempDir())
	if err != nil || file.Version != 1 || len(file.Clips) != 0 {
		t.Fatalf("absent bg-animation.json: %+v, %v", file, err)
	}
	if err := ValidateBGAnimation(*file, 8); err != nil {
		t.Fatal(err)
	}
	if clips := FlattenBGAnimation(*file); len(clips) != 0 {
		t.Fatalf("empty file produced %d clips", len(clips))
	}
}

func TestBGAnimationLoadsDocumentedSchema(t *testing.T) {
	file, err := LoadBGAnimation(writeBGAnimation(t, bgAnimationExample))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateBGAnimation(*file, 1024); err != nil {
		t.Fatal(err)
	}
	clips := FlattenBGAnimation(*file)
	if len(clips) != 1 || clips[0].Name != "course_tiles" || !clips[0].Loop || len(clips[0].Tracks) != 1 {
		t.Fatalf("clip = %+v", clips)
	}
	track := clips[0].Tracks[0]
	if track.TicksPerFrame != 8 || track.PhaseTicks != 0 || len(track.Frames) != 2 {
		t.Fatalf("track = %+v", track)
	}
	if track.Destinations[0] != 207 || track.Destinations[1] != 208 {
		t.Fatalf("destination order changed: %v", track.Destinations)
	}
	if track.Frames[0][0] != 207 || track.Frames[0][1] != 208 || track.Frames[1][0] != 320 || track.Frames[1][1] != 322 {
		t.Fatalf("frame order changed: %v", track.Frames)
	}
	if got := clips[0].DestinationSet(); len(got) != 2 || got[0] != 207 || got[1] != 208 {
		t.Fatalf("destination set = %v", got)
	}
}

func TestBGAnimationDefaultsHoldFinalFrameWithoutPhase(t *testing.T) {
	const body = `{"version":1,"clips":[{"name":"hold","tracks":[{"destinations":[3],"ticksPerFrame":4,"frames":[[1],[2]]}]}]}`
	file, err := LoadBGAnimation(writeBGAnimation(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateBGAnimation(*file, 8); err != nil {
		t.Fatal(err)
	}
	clips := FlattenBGAnimation(*file)
	if clips[0].Loop {
		t.Fatal("omitted loop must hold the final frame")
	}
	if clips[0].Tracks[0].PhaseTicks != 0 {
		t.Fatal("omitted phase must default to zero")
	}
}

func TestBGAnimationRejectsInvalidLayoutAndIDs(t *testing.T) {
	for _, test := range []struct{ name, body, want string }{
		{"version", `{"version":2,"clips":[]}`, "version 2 is unsupported"},
		{"empty name", `{"version":1,"clips":[{"name":"","tracks":[{"destinations":[1],"ticksPerFrame":1,"frames":[[0]]}]}]}`, "clip names must be unique"},
		{"duplicate name", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1],"ticksPerFrame":1,"frames":[[0]]}]},{"name":"a","tracks":[{"destinations":[2],"ticksPerFrame":1,"frames":[[0]]}]}]}`, "clip names must be unique"},
		{"no tracks", `{"version":1,"clips":[{"name":"a","tracks":[]}]}`, "has no tracks"},
		{"no cadence", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1],"ticksPerFrame":0,"frames":[[0]]}]}]}`, "ticksPerFrame must be 1.."},
		{"negative phase", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1],"ticksPerFrame":1,"phaseTicks":-1,"frames":[[0]]}]}]}`, "phaseTicks must be 0.."},
		{"no destinations", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[],"ticksPerFrame":1,"frames":[[]]}]}]}`, "needs at least one destination"},
		{"no frames", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1],"ticksPerFrame":1,"frames":[]}]}]}`, "needs at least one frame"},
		{"short row", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1,2],"ticksPerFrame":1,"frames":[[0]]}]}]}`, "want one per destination"},
		{"zero destination", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[0],"ticksPerFrame":1,"frames":[[0]]}]}]}`, "destination tile 0 must be 1.."},
		{"destination out of range", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[8],"ticksPerFrame":1,"frames":[[0]]}]}]}`, "destination tile 8 must be 1.."},
		{"source out of range", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1],"ticksPerFrame":1,"frames":[[9]]}]}]}`, "source tile 9 must be 0.."},
		{"duplicate destination", `{"version":1,"clips":[{"name":"a","tracks":[{"destinations":[1],"ticksPerFrame":1,"frames":[[0]]},{"destinations":[1],"ticksPerFrame":2,"frames":[[2]]}]}]}`, "animated more than once"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, err := LoadBGAnimation(writeBGAnimation(t, test.body))
			if err == nil {
				err = ValidateBGAnimation(*file, 8)
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestBGAnimationRejectsMoreDestinationsThanTheCopyBudget(t *testing.T) {
	var body strings.Builder
	body.WriteString(`{"version":1,"clips":[{"name":"wide","tracks":[`)
	for id := 1; id <= MaxBGAnimDestinations+1; id++ {
		if id > 1 {
			body.WriteString(",")
		}
		fmt.Fprintf(&body, `{"destinations":[%d],"ticksPerFrame":1,"frames":[[0]]}`, id)
	}
	body.WriteString(`]}]}`)
	file, err := LoadBGAnimation(writeBGAnimation(t, body.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateBGAnimation(*file, 64); err == nil || !strings.Contains(err.Error(), "exceeding the limit of 16") {
		t.Fatalf("17 destinations accepted: %v", err)
	}
}

func TestBGAnimationAttachesToLoadedProject(t *testing.T) {
	assets := &Assets{SpriteN: 1024}
	if err := attachBGAnimation(writeBGAnimation(t, bgAnimationExample), assets); err != nil {
		t.Fatal(err)
	}
	if len(assets.BGAnimClips) != 1 || assets.BGAnimClips[0].Name != "course_tiles" {
		t.Fatalf("clips = %+v", assets.BGAnimClips)
	}
	assets.SpriteN = 256
	if err := attachBGAnimation(writeBGAnimation(t, bgAnimationExample), assets); err == nil {
		t.Fatal("a clip outside the sheet was accepted")
	}
}
