//go:build runtimeperfdiagnostic

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/transpiler"
)

// clipFixtureCell paints one 8x8 cell with a deterministic pattern that stays
// clear of the OBJ palette indices the fixed pause overlay reserves.
func clipFixtureCell(id, cols, seed int) assetsync.SpriteRecord {
	cell := assetsync.SpriteRecord{ID: id, X: (id % cols) * 8, Y: (id / cols) * 8, Width: 8, Height: 8}
	for y := 0; y < 8; y++ {
		row := make([]int, 8)
		for x := range row {
			if (x+2*y+seed)%7 != 0 {
				row[x] = 1 + (seed*13+x*3+y*7)%200
			}
		}
		cell.Pixels = append(cell.Pixels, row)
	}
	return cell
}

func clipDiagnosticHelper(t *testing.T) string {
	t.Helper()
	helper := filepath.Join("..", "..", "build", "player", "mtile-player")
	if _, err := os.Stat(helper); err != nil {
		t.Skip("build the headless mtile-player first")
	}
	return helper
}

func clipDiagnosticOutput(t *testing.T, name string) string {
	t.Helper()
	out := os.Getenv("MTILE_CLIP_OUT")
	if out == "" {
		out = t.TempDir()
	}
	dir := filepath.Join(out, name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestAnimFrameTargetDiagnostic proves the explicit-frame API on the real
// ARM/PPU path: Mode 0 and Mode 4 must publish identical pixels for program
// chosen indices, including proven invalid indices that draw nothing.
// Run with -tags=runtimeperfdiagnostic; MTILE_CLIP_OUT preserves evidence.
func TestAnimFrameTargetDiagnostic(t *testing.T) {
	helper := clipDiagnosticHelper(t)
	dir := clipDiagnosticOutput(t, "animframe")
	project := filepath.Join(dir, "project")
	if err := build.CreateProject(project, build.NewProjectOptions{SheetWidth: 32, SheetHeight: 16, MapWidth: 30, MapHeight: 20}); err != nil {
		t.Fatal(err)
	}
	sheet := assetsync.Spritesheet{Width: 32, Height: 16}
	for id := 0; id < 8; id++ {
		sheet.Sprites = append(sheet.Sprites, clipFixtureCell(id, 4, id+20))
	}
	writePSprJSON(t, filepath.Join(project, "assets", "spritesheet.json"), sheet)
	obj := assetsync.Spritesheet{Width: 32, Height: 24}
	for id := 0; id < 12; id++ {
		obj.Sprites = append(obj.Sprites, clipFixtureCell(id, 4, id+3))
	}
	writePSprJSON(t, filepath.Join(project, "assets", "objsheet.json"), obj)
	poses := assetsync.PoseFile{Version: 1}
	for frame := 0; frame < 3; frame++ {
		poses.Poses = append(poses.Poses, assetsync.PoseRecord{Name: fmt.Sprintf("frame%d", frame), Parts: []assetsync.PosePartRecord{
			{Tile: frame * 4}, {Tile: frame*4 + 1, X: 8}, {Tile: frame*4 + 2, Y: 8, FlipX: frame == 1}, {Tile: frame*4 + 3, X: 8, Y: 8},
		}})
	}
	writePSprJSON(t, filepath.Join(project, "assets", "poses.json"), poses)
	hold := false
	writePSprJSON(t, filepath.Join(project, "assets", "animation.json"), assetsync.AnimationWorkspace{Version: 1, Clips: []assetsync.AnimationClip{
		{Name: "loop", Frames: []int{0, 1, 2}, FPS: 60}, {Name: "once", Frames: []int{2, 1, 0}, FPS: 12, Loop: &hold}, {Name: "empty", FPS: 8},
	}})
	// Explicit indices only: no FPS, elapsed time, or clock may move them.
	source := `tick=0
name="loop"
missing="absent"
function actor(x,frame) animframe(name,x,110,frame,false,false) end
function marker() animframe("loop",210,20,1) return 30 end
function _update() tick=tick+1 end
function _draw()
 cls(4)
 animframe("loop",marker(),40,0)
 animframe("once",80,40,flr(tick/12)%3,true,false)
 animframe("loop",125,80,2,false,true)
 actor(40,tick%3) actor(90,(tick+1)%3)
 animframe("loop",0,20,-1)
 animframe("loop",0,40,3)
 animframe("empty",0,0,0)
 animframe(missing,0,0,0)
 pspr(tick%3,170,110)
 spr(0,190,135)
end`
	if err := os.WriteFile(filepath.Join(project, "game.lua"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	service, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	service.Debug = true
	environment, err := benchmarkEnvironment(service, project, helper)
	if err != nil {
		t.Fatal(err)
	}
	const warmup, samples = 2, 120
	mode4Build, mode4, err := buildAndCapture(service, transpiler.RendererMode4, project, helper, dir, warmup, samples)
	if err != nil {
		t.Fatal(err)
	}
	mode0Build, mode0, err := buildAndCaptureAtFrames(service, transpiler.RendererMode0, project, helper, dir, warmup, samples, mode4.frameNumbers)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSynchronizedFrames(mode4.frameNumbers, mode0.frameNumbers); err != nil {
		t.Fatal(err)
	}
	differences := compareFrames(mode4.frames, mode0.frames)
	if index, _ := firstDifferingFrame(mode4.frames, mode0.frames); index >= 0 {
		_ = writePNG(filepath.Join(dir, "mode4-first-diff.png"), mode4.frames[index])
		_ = writePNG(filepath.Join(dir, "mode0-first-diff.png"), mode0.frames[index])
		t.Errorf("first differing runtime frame: %d", mode0.frameNumbers[index])
	}
	m4, err := summarize(mode4Build, mode4, filepath.Join(dir, "mode4-final.png"))
	if err != nil {
		t.Fatal(err)
	}
	m0, err := summarize(mode0Build, mode0, filepath.Join(dir, "mode0-final.png"))
	if err != nil {
		t.Fatal(err)
	}
	report := gateReport{
		SchemaVersion: reportSchemaVersion, GatePolicy: gateParity,
		Project: project, Helper: helper, Environment: environment,
		WarmupFrames: warmup, CapturedFrames: samples, DifferingPixels: differences,
		EWRAMGain:           int64(m0.EWRAMFree) - int64(m4.EWRAMFree),
		Mode0MedianSavingPC: 100 * (1 - float64(m0.MedianCycles)/float64(m4.MedianCycles)),
		Mode0P95Headroom:    int64(twoFrameCycleBudget) - int64(m0.P95Cycles),
		Mode0:               m0, Mode4: m4, ParityPass: differences == 0,
		MemoryPass:      memoryGatePass(int64(m0.EWRAMFree) - int64(m4.EWRAMFree)),
		MedianCyclePass: uint64(m0.MedianCycles)*100 <= uint64(m4.MedianCycles)*mode0MedianPercent,
		P95HeadroomPass: int64(twoFrameCycleBudget)-int64(m0.P95Cycles) >= minimumP95Headroom,
		MissedFramePass: mode4.missed == 0 && mode0.missed == 0,
	}
	if err := applyGatePolicy(&report, gateParity); err != nil {
		t.Fatal(err)
	}
	writePSprJSON(t, filepath.Join(dir, "report.json"), report)
	t.Logf("animframe: %d exact ARM frames; pixels=%d, OAM=%d, median Mode0/Mode4=%d/%d, max commit=%d, EWRAM gain=%d; %s",
		samples, differences, m0.OAMEntries, m0.MedianCycles, m4.MedianCycles, percentile(mode0.commit, 100), report.EWRAMGain, dir)
	if differences != 0 {
		t.Fatalf("ARM Mode0/Mode4 differ by %d pixels", differences)
	}
	if compareFrames(mode0.frames[:1], mode0.frames[1:2]) == 0 {
		t.Fatal("explicit-frame fixture produced static pixels")
	}
	if maximum := percentile(mode0.commit, 100); maximum >= 67*1232 {
		t.Fatalf("Mode0 commit %d exceeds the 82,544-cycle usable VBlank window", maximum)
	}
}

// bgAnimFixtureProject writes one background-animation project. The clip and
// the hand-written literal bgcopy program must stage the same characters for
// every scene tick, so the two ROMs are compared pixel for pixel.
func bgAnimFixtureProject(t *testing.T, dir, source string, clips bool) string {
	t.Helper()
	project := filepath.Join(dir, "project")
	if err := build.CreateProject(project, build.NewProjectOptions{SheetWidth: 64, SheetHeight: 64, MapWidth: 30, MapHeight: 20}); err != nil {
		t.Fatal(err)
	}
	sheet := assetsync.Spritesheet{Width: 64, Height: 64}
	for id := 0; id < 64; id++ {
		sheet.Sprites = append(sheet.Sprites, clipFixtureCell(id, 8, id+5))
	}
	writePSprJSON(t, filepath.Join(project, "assets", "spritesheet.json"), sheet)
	cells := make([]int, 600)
	for cell := range cells {
		cells[cell] = 1 + cell%4 // characters 1..4 are the animated destinations
	}
	writePSprJSON(t, filepath.Join(project, "assets", "map.json"), assetsync.Map{Version: 0, Width: 30, Height: 20, Cells: cells})
	project0, err := assetsync.LoadProject(project)
	if err != nil {
		t.Fatal(err)
	}
	project0.FrameClock = "display"
	if err := assetsync.SaveProject(project, project0); err != nil {
		t.Fatal(err)
	}
	if clips {
		loop := true
		writePSprJSON(t, filepath.Join(project, "assets", "bg-animation.json"), assetsync.BGAnimationFile{Version: 1, Clips: []assetsync.BGAnimationClip{
			{Name: "water", Loop: &loop, Tracks: []assetsync.BGAnimationTrack{
				{Destinations: []int{1, 2}, TicksPerFrame: 8, Frames: [][]int{{1, 2}, {9, 10}, {17, 18}}},
				{Destinations: []int{3}, TicksPerFrame: 5, PhaseTicks: 2, Frames: [][]int{{3}, {11}}},
			}},
			{Name: "flash", Tracks: []assetsync.BGAnimationTrack{
				{Destinations: []int{4}, TicksPerFrame: 4, Frames: [][]int{{4}, {12}, {0}}},
			}},
		}})
	}
	if err := os.WriteFile(filepath.Join(project, "game.lua"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	return project
}

const bgAnimClipSource = `tick=0
function _update() tick=tick+1 end
function _draw()
 cls(0)
 map()
 bganim("water",tick)
 bganim("flash",tick)
end`

// The literal program is the hand-written equivalent an author writes today.
const bgAnimLiteralSource = `tick=0
function _update() tick=tick+1 end
function _draw()
 cls(0)
 map()
 local water=flr(tick/8)%3
 if water==0 then bgcopy(1,1) bgcopy(2,2)
 elseif water==1 then bgcopy(1,9) bgcopy(2,10)
 else bgcopy(1,17) bgcopy(2,18) end
 local ripple=flr((tick+2)/5)%2
 if ripple==0 then bgcopy(3,3) else bgcopy(3,11) end
 local flash=flr(tick/4)
 if flash>2 then flash=2 end
 if flash==0 then bgcopy(4,4)
 elseif flash==1 then bgcopy(4,12)
 else bgcopy(4,0) end
end`

// TestBGAnimTargetDiagnostic proves on hardware that a registered clip stages
// exactly the characters the equivalent literal bgcopy program stages, for
// every captured scene tick, including the held final frame and the cleared
// source. Both ROMs are forced Mode 0 with the display clock.
func TestBGAnimTargetDiagnostic(t *testing.T) {
	helper := clipDiagnosticHelper(t)
	out := clipDiagnosticOutput(t, "bganim")
	clipDir, literalDir := filepath.Join(out, "clip"), filepath.Join(out, "literal")
	for _, dir := range []string{clipDir, literalDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	clipProject := bgAnimFixtureProject(t, clipDir, bgAnimClipSource, true)
	literalProject := bgAnimFixtureProject(t, literalDir, bgAnimLiteralSource, false)
	service, err := build.NewService("", "")
	if err != nil {
		t.Fatal(err)
	}
	service.Debug = true
	environment, err := benchmarkEnvironment(service, clipProject, helper)
	if err != nil {
		t.Fatal(err)
	}
	const warmup, samples = 2, 120
	literalBuild, literal, err := buildAndCapture(service, transpiler.RendererMode0, literalProject, helper, literalDir, warmup, samples)
	if err != nil {
		t.Fatal(err)
	}
	clipBuild, clip, err := buildAndCaptureAtFrames(service, transpiler.RendererMode0, clipProject, helper, clipDir, warmup, samples, literal.frameNumbers)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSynchronizedFrames(literal.frameNumbers, clip.frameNumbers); err != nil {
		t.Fatal(err)
	}
	differences := compareFrames(literal.frames, clip.frames)
	if index, _ := firstDifferingFrame(literal.frames, clip.frames); index >= 0 {
		_ = writePNG(filepath.Join(out, "literal-first-diff.png"), literal.frames[index])
		_ = writePNG(filepath.Join(out, "clip-first-diff.png"), clip.frames[index])
		t.Errorf("first differing runtime frame: %d", clip.frameNumbers[index])
	}
	literalSummary, err := summarize(literalBuild, literal, filepath.Join(out, "literal-final.png"))
	if err != nil {
		t.Fatal(err)
	}
	clipSummary, err := summarize(clipBuild, clip, filepath.Join(out, "clip-final.png"))
	if err != nil {
		t.Fatal(err)
	}
	writePSprJSON(t, filepath.Join(out, "report.json"), map[string]any{
		"schemaVersion": reportSchemaVersion, "environment": environment,
		"warmupFrames": warmup, "capturedFrames": samples, "differingPixels": differences,
		"literalBGCopy": literalSummary, "bganimClip": clipSummary,
		"clipMaximumCommitCycles":    percentile(clip.commit, 100),
		"literalMaximumCommitCycles": percentile(literal.commit, 100),
		"clipMedianCycles":           clipSummary.MedianCycles,
		"literalMedianCycles":        literalSummary.MedianCycles,
	})
	t.Logf("bganim: %d exact ARM frames; pixels=%d, median clip/literal=%d/%d, max commit=%d; %s",
		samples, differences, clipSummary.MedianCycles, literalSummary.MedianCycles, percentile(clip.commit, 100), out)
	if differences != 0 {
		t.Fatalf("clip and literal bgcopy programs differ by %d pixels", differences)
	}
	// The slowest track advances every eight ticks, so compare across one
	// full cadence: a frozen pair of ROMs must not pass by matching twice.
	if compareFrames(clip.frames[:1], clip.frames[8:9]) == 0 {
		t.Fatal("background animation fixture produced static pixels")
	}
	if clip.missed != 0 || literal.missed != 0 {
		t.Fatalf("missed frames: clip=%d literal=%d", clip.missed, literal.missed)
	}
	if maximum := percentile(clip.commit, 100); maximum >= 67*1232 {
		t.Fatalf("clip commit %d exceeds the 82,544-cycle usable VBlank window", maximum)
	}
}
