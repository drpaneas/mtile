package assetsync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	// MaxBGAnimDestinations matches the renderer's bgcopy destination budget.
	// A clip may not reserve more character slots than one frame can commit.
	MaxBGAnimDestinations = 16
	// Cadence and phase are authored in whole scene ticks. The bound keeps the
	// generated integer frame index far inside the Lua 16.16 tick range.
	MaxBGAnimTicks = 65535
	// A clip is compiled into a static branch per frame, so the authored frame
	// count is bounded like any other generated table.
	MaxBGAnimFrames = 1024
)

// BGAnimationTrack animates a fixed group of background character slots.
// Destinations are authored tile IDs; each frame supplies one source tile per
// destination, in the same order.
type BGAnimationTrack struct {
	UnknownFields UnknownFields `json:"-"`
	Destinations  []int         `json:"destinations"`
	TicksPerFrame int           `json:"ticksPerFrame"`
	PhaseTicks    int           `json:"phaseTicks,omitempty"`
	Frames        [][]int       `json:"frames"`
}

// BGAnimationClip is one named, scene-tick driven background animation.
// Omitted loop holds the final frame.
type BGAnimationClip struct {
	UnknownFields UnknownFields      `json:"-"`
	Name          string             `json:"name"`
	Loop          *bool              `json:"loop,omitempty"`
	Tracks        []BGAnimationTrack `json:"tracks"`
}

type BGAnimationFile struct {
	UnknownFields UnknownFields     `json:"-"`
	Version       int               `json:"version"`
	Clips         []BGAnimationClip `json:"clips"`
}

// FlatBGAnimTrack is a validated track. Frames[i] has one source tile per
// entry of Destinations, in the authored order.
type FlatBGAnimTrack struct {
	Destinations  []uint16
	TicksPerFrame uint32
	PhaseTicks    uint32
	Frames        [][]uint16
}

// FlatBGAnimClip is a validated clip. Track order is preserved because each
// call stages its source/destination pairs in that order.
type FlatBGAnimClip struct {
	Name   string
	Loop   bool
	Tracks []FlatBGAnimTrack
}

// DestinationSet returns every distinct destination tile a clip can write,
// in authored order. The compiler merges this set with direct bgcopy targets.
func (c FlatBGAnimClip) DestinationSet() []uint16 {
	var out []uint16
	seen := make(map[uint16]bool)
	for _, track := range c.Tracks {
		for _, dst := range track.Destinations {
			if seen[dst] {
				continue
			}
			seen[dst] = true
			out = append(out, dst)
		}
	}
	return out
}

func bgAnimationPath(projectDir string) string {
	return filepath.Join(projectDir, "assets", "bg-animation.json")
}

// LoadBGAnimation returns an empty file when the project has no background
// animation clips.
func LoadBGAnimation(projectDir string) (*BGAnimationFile, error) {
	path := bgAnimationPath(projectDir)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return &BGAnimationFile{Version: 1}, nil
	} else if err != nil {
		return nil, fmt.Errorf("stat bg-animation.json: %w", err)
	}
	var file BGAnimationFile
	if err := readJSON(path, &file); err != nil {
		return nil, fmt.Errorf("read bg-animation.json: %w", err)
	}
	return &file, nil
}

// ValidateBGAnimation checks clips against the shared background sheet. Tile
// 0 is the transparent eraser: it is a legal source but never a destination,
// matching bgcopy.
func ValidateBGAnimation(file BGAnimationFile, spriteN int) error {
	if file.Version != 1 {
		return fmt.Errorf("bg-animation.json: version %d is unsupported (want 1)", file.Version)
	}
	names := make(map[string]bool, len(file.Clips))
	for _, clip := range file.Clips {
		if !animationNameValid(clip.Name) || names[clip.Name] {
			return fmt.Errorf("bg-animation.json: clip names must be unique, nonempty, and at most %d bytes: %q", MaxPoseNameBytes, clip.Name)
		}
		names[clip.Name] = true
		if len(clip.Tracks) == 0 {
			return fmt.Errorf("bg-animation.json: clip %q has no tracks", clip.Name)
		}
		destinations := make(map[int]bool)
		for index, track := range clip.Tracks {
			label := fmt.Sprintf("bg-animation.json: clip %q track %d", clip.Name, index)
			if track.TicksPerFrame < 1 || track.TicksPerFrame > MaxBGAnimTicks {
				return fmt.Errorf("%s: ticksPerFrame must be 1..%d", label, MaxBGAnimTicks)
			}
			if track.PhaseTicks < 0 || track.PhaseTicks > MaxBGAnimTicks {
				return fmt.Errorf("%s: phaseTicks must be 0..%d", label, MaxBGAnimTicks)
			}
			if len(track.Destinations) == 0 {
				return fmt.Errorf("%s: needs at least one destination tile", label)
			}
			if len(track.Destinations) > MaxBGAnimDestinations {
				return fmt.Errorf("%s: %d destinations exceed the limit of %d", label, len(track.Destinations), MaxBGAnimDestinations)
			}
			for _, dst := range track.Destinations {
				if dst <= 0 || dst >= spriteN {
					return fmt.Errorf("%s: destination tile %d must be 1..%d", label, dst, maxInt(spriteN-1, 0))
				}
				if destinations[dst] {
					return fmt.Errorf("%s: destination tile %d is animated more than once in this clip", label, dst)
				}
				destinations[dst] = true
			}
			if len(track.Frames) == 0 {
				return fmt.Errorf("%s: needs at least one frame", label)
			}
			if len(track.Frames) > MaxBGAnimFrames {
				return fmt.Errorf("%s: %d frames exceed the limit of %d", label, len(track.Frames), MaxBGAnimFrames)
			}
			for frame, row := range track.Frames {
				if len(row) != len(track.Destinations) {
					return fmt.Errorf("%s frame %d: has %d sources, want one per destination (%d)", label, frame, len(row), len(track.Destinations))
				}
				for _, src := range row {
					if src < 0 || src >= spriteN {
						return fmt.Errorf("%s frame %d: source tile %d must be 0..%d", label, frame, src, maxInt(spriteN-1, 0))
					}
				}
			}
		}
		if len(destinations) > MaxBGAnimDestinations {
			return fmt.Errorf("bg-animation.json: clip %q animates %d destination tiles, exceeding the limit of %d", clip.Name, len(destinations), MaxBGAnimDestinations)
		}
	}
	return nil
}

// FlattenBGAnimation converts validated clips, preserving authored order.
func FlattenBGAnimation(file BGAnimationFile) []FlatBGAnimClip {
	clips := make([]FlatBGAnimClip, 0, len(file.Clips))
	for _, clip := range file.Clips {
		flat := FlatBGAnimClip{Name: clip.Name, Loop: clip.Loop != nil && *clip.Loop}
		for _, track := range clip.Tracks {
			out := FlatBGAnimTrack{TicksPerFrame: uint32(track.TicksPerFrame), PhaseTicks: uint32(track.PhaseTicks)}
			for _, dst := range track.Destinations {
				out.Destinations = append(out.Destinations, uint16(dst))
			}
			for _, row := range track.Frames {
				frame := make([]uint16, len(row))
				for i, src := range row {
					frame[i] = uint16(src)
				}
				out.Frames = append(out.Frames, frame)
			}
			flat.Tracks = append(flat.Tracks, out)
		}
		clips = append(clips, flat)
	}
	return clips
}

// attachBGAnimation validates and flattens bg-animation.json against the
// shared background sheet.
func attachBGAnimation(projectDir string, assets *Assets) error {
	file, err := LoadBGAnimation(projectDir)
	if err != nil {
		return err
	}
	if err := ValidateBGAnimation(*file, assets.SpriteN); err != nil {
		return err
	}
	assets.BGAnimClips = FlattenBGAnimation(*file)
	return nil
}
