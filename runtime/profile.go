package runtime

import (
	"github.com/drpaneas/mtile/runtime/audio"
	"github.com/drpaneas/mtile/runtime/hw"
)

// ProfilePhase identifies one generated-game phase in the optional production
// frame profiler. Profiling is off by default, so normal carts pay only the
// branch cost of the instrumentation calls.
type ProfilePhase uint8

const (
	ProfileUpdate ProfilePhase = iota
	ProfileDraw
)

const (
	StatAudioServiceCalls = 80 + iota
	StatAudioEventsApplied
	StatAudioActiveChannels
	StatAudioChannelReplaces
	StatAudioPriorityRejects
	StatAudioCommandsRejected
	StatAudioQueueOverflows
	StatAudioMaxServiceCycles
	StatAudioAbsoluteTick
	StatAudioCompletedSongs
	StatAudioMinServiceCycles
	StatAudioMeanServiceCycles
	StatAudioMeasuredServices
)

// PerformanceStats is a snapshot of the most recent measured frame and its
// update/draw/GC components. Cycle counts are ARM7TDMI cycles on hardware;
// host tests may inject deterministic values through runtime/hw.
type PerformanceStats struct {
	Frames          uint32
	MissedFrames    uint32
	LastFrame       uint32
	MaxFrame        uint32
	LastUpdate      uint32
	MaxUpdate       uint32
	LastDraw        uint32
	MaxDraw         uint32
	GCCount         uint32
	LastGC          uint32
	MaxGC           uint32
	LastBlit        uint32
	PresentStart    uint16
	PresentEnd      uint16
	DiagnosticSkips uint32
	HeapCapacity    uint32
	HeapAllocated   uint32
	HeapLive        uint32
	HeapPeakLive    uint32
	HeapHandles     uint32
	HeapHandleLimit uint32
	HeapError       HeapError
	// Preview-only OBJ cache telemetry, populated by DebugSnapshot rather
	// than the frame profiler or release rendering paths.
	OBJTelemetryValid        bool
	OBJStreamAvailable       bool
	OBJStreamResidencyValid  bool
	OBJStreamResidentBytes   uint32
	OBJStreamResidentSlots   uint32
	OBJUploadedBytes         uint32
	OBJStreamResidentPoseIDs [4]uint16
}

func (c *Context) SetProfiling(enabled bool) {
	if c == nil {
		return
	}
	if c.profileEnabled == enabled {
		return
	}
	c.profileEnabled = enabled
	if !enabled {
		if c.heapReady {
			c.heap.measureCollections = false
		}
		return
	}
	c.profileFrames = 0
	c.profileMisses = 0
	c.lastFrameCycles = 0
	c.maxFrameCycles = 0
	c.lastUpdateCycles = 0
	c.maxUpdateCycles = 0
	c.lastDrawCycles = 0
	c.maxDrawCycles = 0
	c.lastPresentStart = 0
	c.lastPresentEnd = 0
	if c.heapReady {
		c.heap.measureCollections = true
		c.heap.collectCount = 0
		c.heap.lastCollectCycles = 0
		c.heap.maxCollectCycles = 0
	}
}

func (c *Context) ProfilingEnabled() bool {
	return c != nil && c.profileEnabled
}

// BeginFrameProfile and EndFrameProfile measure one hardware frame in
// diagnostic cartridges. Generated games use the two-frame pace methods.
func (c *Context) BeginFrameProfile() {
	if c != nil && c.profileEnabled {
		hw.StartFrameCycleCounter()
	}
}

func (c *Context) EndFrameProfile() {
	if c == nil || !c.profileEnabled {
		return
	}
	cycles := hw.StopFrameCycleCounter()
	c.profileFrames++
	c.lastFrameCycles = cycles
	if cycles > c.maxFrameCycles {
		c.maxFrameCycles = cycles
	}
	if cycles >= cyclesPerFrame {
		c.profileMisses++
	}
}

// BeginDisplayFrame is the opt-in teaching clock's loop boundary. Input and
// rendering run inside this VBlank so the next scan shows this update, rather
// than a result queued behind the ordinary two-display-frame pace.
func (c *Context) BeginDisplayFrame() {
	c.WaitForPresentWindow()
	hw.StartFrameCycleCounter()
}

// EndDisplayFrame measures the entire active update/draw/present window. A
// missed VBlank is counted even if work consumed less than a whole LCD frame.
// The generated display loop reserves its commit with CanPresentDisplayFrame.
// stat() retains its established two-display-frame CPU units in this profile.
func (c *Context) EndDisplayFrame() {
	if c == nil {
		return
	}
	cycles := hw.ReadFrameCycleCounter()
	c.profileFrames++
	c.lastFrameCycles = cycles
	if cycles > c.maxFrameCycles {
		c.maxFrameCycles = cycles
	}
	const vblankCycles = (scanlinesPerFrame - ScreenHeight) * cyclesPerScanline
	if cycles >= vblankCycles || hw.GetReg16(hw.VCOUNT) < ScreenHeight {
		c.profileMisses++
	}
}

// BeginMode0DisplayFrame starts one input/update/render operation in the
// visible interval. CPU render work only stages shadows; PresentRender keeps
// its existing independently guarded VBlank commit.
func (c *Context) BeginMode0DisplayFrame() {
	if c != nil {
		c.mode0DisplayPace = true
		c.lastFrameCycles = 0
	}
	hw.StartFrameCycleCounter()
}

// PrepareMode0DisplayPresent records work before the explicit VBlank wait.
// accountPostPaceWork adds the actual transfer, excluding deliberate idle time.
func (c *Context) PrepareMode0DisplayPresent() {
	if c != nil {
		c.lastFrameCycles = hw.ReadFrameCycleCounter()
	}
}

// EndMode0DisplayFrame counts the physical one-frame deadline, including a
// deferred presentation and debug publication. It does not certify a scene's
// transfer size: PresentRender retains its complete-window reservation.
func (c *Context) EndMode0DisplayFrame() {
	if c == nil {
		return
	}
	c.profileFrames++
	if hw.ReadFrameCycleCounter() >= cyclesPerFrame {
		c.profileMisses++
	}
	if c.lastFrameCycles > c.maxFrameCycles {
		c.maxFrameCycles = c.lastFrameCycles
	}
	c.mode0DisplayPace = false
}

// 30 Hz pacing. The GBA LCD always scans at 59.73 Hz; a stable 30 Hz game
// presents on every second VBlank. The LCD event counter remains truthful
// when a long audio IRQ delays the main loop past an entire visible interval.
// BeginFramePace anchors the next presentation frame and the TM2/TM3 work
// counter. PaceFrame30 sleeps until that LCD frame has begun; the following
// WaitForPresentWindow selects its VBlank. Overloaded work can still miss a
// presentation, but fast work cannot accidentally present one refresh early.
func (c *Context) BeginFramePace() {
	hw.BeginFramePace()
}

// PaceFrame30 samples the true work cost (everything since BeginFramePace:
// input, update, draw, blit, GC) *before* burning the leftover, so stat()
// reports real load rather than the always-~85% post-pace reading. It
// records unconditionally - one timer read and three stores per tick -
// so stat(1) works without arming the profiler.
func (c *Context) PaceFrame30() {
	if c != nil {
		cycles := hw.ReadFrameCycleCounter()
		c.profileFrames++
		c.lastFrameCycles = cycles
		if cycles > c.maxFrameCycles {
			c.maxFrameCycles = cycles
		}
		if cycles >= 2*cyclesPerFrame {
			c.profileMisses++
		}
	}
	hw.WaitFramePace()
}

// accountPostPaceWork folds renderer work that must run in the presentation
// window into stat(1)/debug CPU totals. Mode 4 draws directly into its hidden page
// before pacing; Mode 0's visible VRAM/OAM commit necessarily runs after
// WaitForPresentWindow. elapsed is the free-running tick counter at the end of
// that commit, so deadline misses remain wall-clock truthful while
// lastFrameCycles continues to exclude the deliberate pace wait itself.
func (c *Context) accountPostPaceWork(work, elapsed uint32) {
	if c == nil {
		return
	}
	prePresent := c.lastFrameCycles
	total := uint64(prePresent) + uint64(work)
	if total > uint64(^uint32(0)) {
		total = uint64(^uint32(0))
	}
	c.lastFrameCycles = uint32(total)
	if c.lastFrameCycles > c.maxFrameCycles {
		c.maxFrameCycles = c.lastFrameCycles
	}
	if !c.mode0DisplayPace && prePresent < 2*cyclesPerFrame && elapsed >= 2*cyclesPerFrame {
		c.profileMisses++
	}
}

// EndFramePace30 is kept as the loop's post-flip hook. Work-cost sampling
// happens in PaceFrame30 (before the event wait); nothing is left to record
// here, but the generated loop calls it so future flip-timing diagnostics
// have a stable place to live.
func (c *Context) EndFramePace30() {
}

// Stat implements the stat() builtin. stat(1) is CPU load for the
// last tick, where 1.0 means the whole 30 Hz tick (two display frames)
// was consumed by update+draw+blit; stat(2) is the maximum since boot.
// stat(80)..stat(92) expose bounded audio counters; unknown ids return 0.
func (c *Context) Stat(n int) Number {
	if c == nil {
		return 0
	}
	// stat(80)..stat(92) report the four-channel PSG scheduler.
	if c.nativeAudio != nil && n >= StatAudioServiceCalls && n <= StatAudioMeasuredServices {
		return nativeAudioStatValue(n, c.nativeAudio.Stats())
	}
	switch n {
	case 1:
		return cyclesToTickFraction(c.lastFrameCycles)
	case 2:
		return cyclesToTickFraction(c.maxFrameCycles)

	}
	return 0
}

func nativeAudioStatValue(n int, stats audio.NativeStats) Number {
	var value uint32
	switch n {
	case 80:
		value = stats.ServiceCalls
	case 81:
		value = stats.EventsApplied
	case 82:
		for _, channel := range stats.Channels {
			if channel.Active {
				value++
			}
		}
	case 83:
		value = stats.ChannelReplaces
	case 84:
		value = stats.PriorityRejects
	case 85:
		value = stats.CommandsRejected
	case 86:
		value = stats.QueueOverflows
	case 87:
		value = stats.MaxServiceCycles
	case 88:
		value = stats.AbsoluteTick
	case 89:
		value = stats.CompletedSongs
	case 90:
		value = stats.MinServiceCycles
	case 91:
		value = stats.MeanServiceCycles
	case 92:
		value = stats.MeasuredServices
	default:
		return 0
	}
	return boundedStatCounter(value)
}

func boundedStatCounter(value uint32) Number {
	const maxStatInteger = uint32(0x7fff)
	if value > maxStatInteger {
		value = maxStatInteger
	}
	return FromInt(int(value))
}

// cyclesToTickFraction converts cycles to a 16:16 fraction of the 561,792
// cycle tick. FromInt(561792) would overflow 16:16, so divide in int64.
func cyclesToTickFraction(cycles uint32) Number {
	return Number(int64(cycles) << 16 / (2 * cyclesPerFrame))
}

func (c *Context) BeginProfilePhase(_ ProfilePhase) {
	if c != nil && c.profileEnabled {
		c.profilePhaseTick = startShortCycleMeasurement()
	}
}

func (c *Context) EndProfilePhase(phase ProfilePhase) {
	if c == nil || !c.profileEnabled {
		return
	}
	cycles := stopShortCycleMeasurement(c.profilePhaseTick)
	switch phase {
	case ProfileUpdate:
		c.lastUpdateCycles = cycles
		if cycles > c.maxUpdateCycles {
			c.maxUpdateCycles = cycles
		}
	case ProfileDraw:
		c.lastDrawCycles = cycles
		if cycles > c.maxDrawCycles {
			c.maxDrawCycles = cycles
		}
	}
}

func (c *Context) PerformanceStats() PerformanceStats {
	if c == nil {
		return PerformanceStats{}
	}
	stats := PerformanceStats{
		Frames:          c.profileFrames,
		MissedFrames:    c.profileMisses,
		LastFrame:       c.lastFrameCycles,
		MaxFrame:        c.maxFrameCycles,
		LastUpdate:      c.lastUpdateCycles,
		MaxUpdate:       c.maxUpdateCycles,
		LastDraw:        c.lastDrawCycles,
		MaxDraw:         c.maxDrawCycles,
		LastBlit:        c.lastBlitCycles,
		PresentStart:    c.lastPresentStart,
		PresentEnd:      c.lastPresentEnd,
		DiagnosticSkips: c.frameSkips,
		HeapCapacity:    uint32(heapSize),
		HeapHandleLimit: uint32(maxHandles),
		HeapError:       c.lastHeapErr,
	}
	if c.heapReady {
		stats.GCCount = c.heap.collectCount
		stats.LastGC = c.heap.lastCollectCycles
		stats.MaxGC = c.heap.maxCollectCycles
		stats.HeapAllocated = c.heap.cursor
		stats.HeapLive = c.heap.lastLiveBytes
		stats.HeapPeakLive = c.heap.peakLiveBytes
		stats.HeapHandles = uint32(c.heap.handleN)
		if c.heap.terminal != HeapOK {
			stats.HeapError = c.heap.terminal
		}
	}
	return stats
}
