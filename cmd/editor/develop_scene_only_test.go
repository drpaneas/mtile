package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

func TestDevelopSceneOnlySavesOpenSceneAndLaunchesOneBank(t *testing.T) {
	if os.Getenv("MTILE_VERIFY_SCENE_EDITOR") == "" {
		t.Skip("set MTILE_VERIFY_SCENE_EDITOR to use the native toolchain and mGBA")
	}
	group := testEditableSceneGroup(t)
	g, err := newGame(group)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	t.Cleanup(g.closePlayMode)
	g.preferences.AutoSaveBeforeBuild = true
	g.code.SelectAll()
	const edited = "function _draw() cls(6) map(0,0,0,0,0,30,20) end\n"
	g.code.Insert(edited)
	g.startSceneOnly()
	var launch playLaunch
	select {
	case launch = <-g.runReady:
	case <-time.After(90 * time.Second):
		t.Fatal("scene-only preview build timed out")
	}
	defer launch.discard()
	if launch.err != nil || launch.session == nil || launch.result.SceneBanks != 1 ||
		!slices.Equal(launch.result.ScenePreviewTargets, []string{"world1", "title"}) {
		t.Fatalf("scene-only launch: %+v", launch)
	}
	if got := string(mustReadFile(t, filepath.Join(g.model.Dir, "game.lua"))); got != edited {
		t.Fatalf("scene edit was not saved: %q", got)
	}
	var frame emulator.Frame
	for range 45 {
		frame, err = launch.session.Step(0, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	if !frame.Telemetry.DebugValid || frame.Telemetry.Stats.LastFrame == 0 {
		t.Fatalf("missing scene-only CPU telemetry: %+v", frame.Telemetry)
	}
}

func TestSceneOnlyExitKeepsResetAvailable(t *testing.T) {
	g := &Game{playRunID: 1, playKeys: emulator.KeyA, playReset: true, playSceneExitTarget: "title"}
	stepper := &fakePlayStepper{}
	pcm := emulator.NewPCMStream(32)
	frames := make(chan previewFrame, 1)
	if stepped, err := g.stepEmulator(stepper, pcm, frames, 1, nil); err != nil || !stepped {
		t.Fatalf("reset tick = %v, %v", stepped, err)
	}
	if g.playLastSentKeys != 0 || g.playReset {
		t.Fatalf("scene exit did not suppress keys or consume reset: keys=%x reset=%v", g.playLastSentKeys, g.playReset)
	}
}

// sceneExitStepper is a checkpoint-capable preview whose frames report the
// reserved @scene_exit record while exiting is true.
type sceneExitStepper struct {
	keys    uint16
	exiting bool
	loads   int
}

func (s *sceneExitStepper) Step(keys uint16, _ bool) (emulator.Frame, error) {
	s.keys = keys
	frame := emulator.Frame{
		RGBA:      make([]byte, 4),
		Telemetry: emulator.Telemetry{Valid: true, DebugValid: true},
	}
	if s.exiting {
		frame.Telemetry.Watches = []emulator.Watch{{Name: build.ScenePreviewExitWatch, Raw: 1 << 16}}
	}
	return frame, nil
}

func (s *sceneExitStepper) Close() error { return nil }

func (s *sceneExitStepper) SaveState() ([]byte, error) { return []byte{7}, nil }

func (s *sceneExitStepper) LoadState([]byte) error {
	s.loads++
	s.exiting = false
	return nil
}

// A scene-only preview that already exited keeps muting input until the exit
// clears. Replaying from the start reloads the boot checkpoint, so the preview
// is live again: the worker must drop its transition right away instead of
// waiting for the UI latch, which would zero the first recorded frame's input
// and silently desynchronise the replay.
func TestReplayFromStartClearsSceneExitBeforeFirstRecordedFrame(t *testing.T) {
	g := &Game{runID: 1, playRunID: 1, playScenePreviewTargets: []string{"", "title"}}
	// Three frames keep the replay running past the two ticks below, so the
	// final command is genuinely a Stop Replay.
	g.playtest.recorded = []uint16{emulator.KeyA, emulator.KeyB, emulator.KeyA}
	stepper := &sceneExitStepper{exiting: true}
	pcm := emulator.NewPCMStream(32)
	frames := make(chan previewFrame, 4)
	worker := g.beginDevelopPlaytest()
	worker.initialize(stepper)
	if !worker.state.status().HasBoot {
		t.Fatal("the preview did not capture a boot checkpoint")
	}

	if stepped, err := g.stepEmulator(stepper, pcm, frames, 1, worker); err != nil || !stepped {
		t.Fatalf("exit tick = %v, %v", stepped, err)
	}
	exit := <-frames
	if !exit.sceneExitStamped || exit.sceneExit != "title" || worker.lastFrame.sceneExit != "title" {
		t.Fatalf("exit frame was not stamped: %q, worker %q", exit.sceneExit, worker.lastFrame.sceneExit)
	}
	g.acceptPlayFrame(exit)
	if g.playSceneExitTarget != "title" {
		t.Fatalf("UI latch = %q, want title", g.playSceneExitTarget)
	}

	g.playtest.commands <- developPlaytestReplay
	if !worker.command(pcm, frames) {
		t.Fatal("replay from start did not report a checkpoint load")
	}
	if stepper.loads != 1 || worker.lastFrame.sceneExit != "" {
		t.Fatalf("boot load did not clear the transition: loads=%d target=%q", stepper.loads, worker.lastFrame.sceneExit)
	}
	// The UI latch is deliberately still stale here; only the worker's
	// authority may decide what the next emulator tick sends.
	if g.playSceneExitTarget != "title" {
		t.Fatalf("the test no longer reproduces a stale latch: %q", g.playSceneExitTarget)
	}
	if stepped, err := g.stepEmulator(stepper, pcm, frames, 1, worker); err != nil || !stepped {
		t.Fatalf("first replay tick = %v, %v", stepped, err)
	}
	if stepper.keys != emulator.KeyA {
		t.Fatalf("first replayed input = %#x, want %#x", stepper.keys, emulator.KeyA)
	}
	if status := worker.state.status(); !status.Replaying || status.ReplayFrame != 1 {
		t.Fatalf("replay did not advance exactly one frame: %+v", status)
	}
	replayed := <-frames
	if !replayed.sceneExitStamped || replayed.sceneExit != "" {
		t.Fatalf("replayed frame kept a transition: %q", replayed.sceneExit)
	}
	g.acceptPlayFrame(replayed)
	if g.playSceneExitTarget != "" {
		t.Fatalf("painting the replayed frame kept the stale latch: %q", g.playSceneExitTarget)
	}

	// Stopping the replay loads nothing, so the live transition survives.
	stepper.exiting = true
	if stepped, err := g.stepEmulator(stepper, pcm, frames, 1, worker); err != nil || !stepped {
		t.Fatalf("second replay tick = %v, %v", stepped, err)
	}
	<-frames
	g.playtest.commands <- developPlaytestReplay
	if worker.command(pcm, frames) {
		t.Fatal("stop replay reported a checkpoint load")
	}
	if stepper.loads != 1 || worker.lastFrame.sceneExit != "title" {
		t.Fatalf("stop replay disturbed the transition: loads=%d target=%q", stepper.loads, worker.lastFrame.sceneExit)
	}
}

func TestDecodeScenePreviewExitValidatesTelemetry(t *testing.T) {
	targets := []string{"", "title"}
	valid := emulator.Telemetry{Valid: true, DebugValid: true, Watches: []emulator.Watch{{Name: build.ScenePreviewExitWatch, Raw: 1 << 16}}}
	if target, ok := decodeScenePreviewExit(valid, targets); !ok || target != "title" {
		t.Fatalf("valid record = %q, %v", target, ok)
	}
	outOfRange := valid
	outOfRange.Watches = []emulator.Watch{{Name: build.ScenePreviewExitWatch, Raw: 9 << 16}}
	if _, ok := decodeScenePreviewExit(outOfRange, targets); ok {
		t.Fatal("an out-of-range scene ID was accepted")
	}
	lowBits := valid
	lowBits.Watches = []emulator.Watch{{Name: build.ScenePreviewExitWatch, Raw: 1<<16 | 3}}
	if _, ok := decodeScenePreviewExit(lowBits, targets); ok {
		t.Fatal("a malformed exit record was accepted")
	}
	if _, ok := decodeScenePreviewExit(emulator.Telemetry{Valid: true}, targets); ok {
		t.Fatal("an incomplete mailbox was accepted")
	}
	invalidFrame := valid
	invalidFrame.Valid = false
	if _, ok := decodeScenePreviewExit(invalidFrame, targets); ok {
		t.Fatal("an invalid telemetry frame was accepted")
	}
	if _, ok := decodeScenePreviewExit(valid, nil); ok {
		t.Fatal("a preview without declared scenes decoded a transition")
	}
	resumed := valid
	resumed.Watches = nil
	if target, ok := decodeScenePreviewExit(resumed, targets); !ok || target != "" {
		t.Fatalf("resumed record = %q, %v", target, ok)
	}
}
