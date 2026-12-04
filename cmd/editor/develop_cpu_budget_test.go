package main

import (
	"testing"

	"github.com/drpaneas/mtile/internal/emulator"
)

// A scene group ticks once per display frame, so the same measured cost is
// twice the load it would be on the usual two-display-frame tick.
func TestPreviewCPUBudgetFollowsLaunchedCartridgeClock(t *testing.T) {
	stats := emulator.DebugStats{LastFrame: 140448}
	ordinary := &Game{}
	if load := ordinary.previewCPULoad(stats); load != 0.25 {
		t.Fatalf("30 Hz load = %v, want 0.25 of 561792 cycles", load)
	}
	if ordinary.previewCPUBudget() != 561792 {
		t.Fatalf("30 Hz budget = %v", ordinary.previewCPUBudget())
	}
	display := &Game{playDisplayClock: true}
	if load := display.previewCPULoad(stats); load != 0.5 {
		t.Fatalf("display load = %v, want 0.5 of 280896 cycles", load)
	}
	if display.previewCPUBudget() != 280896 {
		t.Fatalf("display budget = %v", display.previewCPUBudget())
	}
}

// The inspector text and the history graph must never disagree: both read the
// one helper, so a display-clock cartridge records display-clock samples.
func TestPreviewCPUHistoryUsesTheLaunchedBudget(t *testing.T) {
	g := &Game{playDisplayClock: true}
	telemetry := emulator.Telemetry{
		Valid: true, DebugValid: true, Sequence: 2,
		Stats: emulator.DebugStats{LastFrame: 70224},
	}
	g.acceptPlayTelemetry(telemetry)
	if g.playCPUSamples != 1 {
		t.Fatalf("samples = %d, want one published snapshot", g.playCPUSamples)
	}
	if got := g.playCPULoad[len(g.playCPULoad)-1]; got != 0.25 {
		t.Fatalf("history sample = %v, want the display-frame budget", got)
	}
	if got := g.previewCPULoad(telemetry.Stats); got != g.playCPULoad[len(g.playCPULoad)-1] {
		t.Fatalf("text %v and graph %v disagree", got, g.playCPULoad[len(g.playCPULoad)-1])
	}
}

// Stopping a preview must not leave the next cartridge inheriting a budget or
// history that belongs to the previous one.
func TestStopPlaybackClearsPreviewCPUState(t *testing.T) {
	g := &Game{playDisplayClock: true, playCPUSamples: 7}
	g.stopPlayback()
	if g.playDisplayClock || g.playCPUSamples != 0 {
		t.Fatalf("stale CPU state after stop: clock=%v samples=%d", g.playDisplayClock, g.playCPUSamples)
	}
	if g.previewCPUBudget() != 561792 {
		t.Fatalf("stopped preview budget = %v, want the 30 Hz default", g.previewCPUBudget())
	}
}
