package build

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/transpiler"
)

func TestBuildContextPreservesExistingROMOnCancellation(t *testing.T) {
	dir := checkProjectFixture(t)
	output := filepath.Join(dir, "game.gba")
	if err := os.WriteFile(output, []byte("existing cartridge"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := Service{TinyGoBin: filepath.Join(dir, "must-not-run"), RuntimeDir: t.TempDir(), Trace: func(e Event) {
		if e.Phase == PhaseToolchain {
			cancel()
		}
	}}
	if _, err := s.BuildContext(ctx, dir, output); !errors.Is(err, context.Canceled) {
		t.Fatalf("BuildContext = %v, want cancellation", err)
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "existing cartridge" {
		t.Fatalf("cancelled build replaced the existing ROM: %q %v", data, err)
	}
}

func TestBuildContextInterruptsStalledToolchain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake toolchain uses a POSIX shell")
	}
	dir := t.TempDir()
	tool := filepath.Join(dir, "tinygo")
	// exec replaces the shell, so the cancelled helper leaves no child behind.
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"discovery", "link"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			start := time.Now()
			var err error
			if phase == "discovery" {
				_, err = discoverTinyGoRootContext(ctx, tool)
			} else {
				err = (Service{TinyGoBin: tool}).runTinyGoContext(ctx, dir, "target.json", "game.gba", "", transpiler.RendererReport{})
			}
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
				t.Fatalf("stalled %s did not cancel promptly: %v (%s)", phase, err, time.Since(start))
			}
		})
	}
}
