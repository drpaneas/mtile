package audio

import (
	"math"
	"reflect"
	"testing"
	"unsafe"

	"github.com/drpaneas/mtile/runtime/hw"
)

func nativeTestWave() hw.WaveConfig {
	var wave hw.Waveform
	wave.Length = 32
	for i := 0; i < 32; i++ {
		wave.Samples[i] = uint8(i & 15)
	}
	return hw.WaveConfig{Wave: wave, Level: hw.Wave100, Route: hw.SoundRouteBoth}
}

func nativeTestLibrary() Library {
	envelope := hw.HardwareEnvelope{Initial: 15, Direction: hw.EnvelopeDown}
	sounds := []Sound{
		{ID: 10, Kind: SoundCH1, Pulse1: hw.Pulse1Config{Pulse: hw.PulseConfig{Duty: hw.PulseDuty50, Envelope: envelope, Route: hw.SoundRouteBoth}}},
		{ID: 11, Kind: SoundCH2, Pulse2: hw.PulseConfig{Duty: hw.PulseDuty25, Envelope: envelope, Route: hw.SoundRouteBoth}},
		{ID: 12, Kind: SoundCH3, Wave: nativeTestWave()},
		{ID: 13, Kind: SoundCH4, Noise: hw.NoiseConfig{Width: hw.Noise15Bit, Divisor: 3, Shift: 5, Envelope: envelope, Route: hw.SoundRouteBoth}},
	}
	clips := []Clip{
		{ID: 20, Kind: SoundCH1, LengthTicks: 4, NoteEvents: []NoteEvent{
			{Tick: 0, DurationTicks: 2, Note: 69, SoundID: 10, Priority: 100},
			{Tick: 2, DurationTicks: 2, Note: 72, SoundID: 10, Priority: 100},
		}},
		{ID: 21, Kind: SoundCH2, LengthTicks: 4, NoteEvents: []NoteEvent{
			{Tick: 1, DurationTicks: 2, Note: 57, SoundID: 11, Priority: 80},
		}},
		{ID: 22, Kind: SoundCH4, LengthTicks: 4, NoteEvents: []NoteEvent{
			{Tick: 0, DurationTicks: 1, SoundID: 13, Priority: 90},
		}},
	}
	part := Part{ID: 30, LengthTicks: 4, PSGClips: [4]int16{20, 21, -1, 22}}
	return Library{Sounds: sounds, Clips: clips, Parts: []Part{part}, Songs: []Song{{ID: 40, Tempo: 120, Sequence: []uint8{30}, LoopStart: -1}}}
}

func initNativeTestController(t *testing.T) *Controller {
	t.Helper()
	hw.ResetForTest()
	var controller Controller
	if !controller.Init(ProfilePSG) {
		t.Fatal("controller init failed")
	}
	if !controller.Bind(nativeTestLibrary()) {
		t.Fatal("controller bind failed")
	}
	return &controller
}

func TestSystemPauseHoldsNativeSongAndPendingCommands(t *testing.T) {
	c := initNativeTestController(t)
	c.PlaySong(40)
	c.Service()
	c.Service()
	c.PlaySFX(22, 110)
	before := *c
	SetSystemPaused(true, nil, nil)
	for i := 0; i < 512; i++ {
		c.Service()
	}
	if !reflect.DeepEqual(*c, before) || hw.GetReg16(hw.SOUNDCNT_L)&0xff00 != 0 {
		t.Fatal("system pause advanced a voice, processed a queued command or left a PSG route audible")
	}
	SetSystemPaused(false, nil, nil)
	c.Service()
	if c.songID != 40 || c.commandLen != 0 || c.absoluteTick <= before.absoluteTick || hw.GetReg16(hw.SOUNDCNT_L)&0xff00 == 0 {
		t.Fatal("native playback did not resume at the pending tick")
	}
}

func TestNativeControllerReinitClearsPlaybackAndQueuedCommands(t *testing.T) {
	c := initNativeTestController(t)
	c.PlaySong(40)
	c.Service()
	c.NoteOn(1, 69, 10, 0)
	if !c.Init(ProfilePSG) {
		t.Fatal("reinitialization failed")
	}
	var fresh Controller
	if !fresh.Init(ProfilePSG) || !reflect.DeepEqual(*c, fresh) {
		t.Fatal("reinitialization did not restore the complete initial state")
	}
}

func TestNativeControllerCriticalSectionsRestoreInterruptState(t *testing.T) {
	for _, enabled := range []uint16{0, 1} {
		c := initNativeTestController(t)
		var second Controller
		if !second.Init(ProfilePSG) || !second.Bind(nativeTestLibrary()) {
			t.Fatal("second controller setup failed")
		}
		check := func(name string, call func()) {
			t.Helper()
			hw.SetReg16(hw.INTERRUPT_IME, enabled)
			call()
			if got := hw.GetReg16(hw.INTERRUPT_IME); got != enabled {
				t.Fatalf("%s: interrupt state = %d, want %d", name, got, enabled)
			}
		}
		check("enqueue", func() { c.PlaySong(40) })
		for i := 0; i < NativeMaxCommandQueue; i++ {
			check("enqueue full", func() { c.PlaySong(40) })
		}
		check("start", func() {
			if !c.Start() {
				t.Fatal("start failed")
			}
		})
		check("claim rejected", func() {
			if second.Start() {
				t.Fatal("second controller claimed active timer")
			}
		})
		check("stop non-owner", second.Stop)
		check("stats", func() { c.Stats() })
		check("preview", func() {
			var preview NativePreview
			if !c.PreviewInto(&preview) {
				t.Fatal("preview failed")
			}
		})
		check("stop", c.Stop)
	}
}

func TestNativeControllerRunsTypedSongAtRationalClock(t *testing.T) {
	c := initNativeTestController(t)
	if !c.PlaySong(40) {
		t.Fatal("PlaySong enqueue failed")
	}
	c.Service()
	stats := c.Stats()
	if !stats.RunningSong || stats.PartTick != 0 || !stats.Channels[0].Active || !stats.Channels[3].Active {
		t.Fatalf("tick-zero state = %+v", stats)
	}
	if got := hw.GetReg16(hw.SOUND1CNT_X) & 0x07FF; got != 1750 {
		t.Errorf("A4 period = %d, want 1750", got)
	}

	// At 120 BPM and 96 PPQN, 256 Hz commits advance exactly three ticks
	// every four Service calls. One call was used to start at tick zero.
	for i := 0; i < 4; i++ {
		c.Service()
	}
	stats = c.Stats()
	if stats.AbsoluteTick != 3 || stats.PartTick != 3 {
		t.Fatalf("after four clock services tick = %d/%d, want 3/3", stats.AbsoluteTick, stats.PartTick)
	}
	if !stats.Channels[0].Active || stats.Channels[0].Note != 72 {
		t.Errorf("second CH1 event not active: %+v", stats.Channels[0])
	}

	for i := 0; i < 2; i++ {
		c.Service()
	}
	stats = c.Stats()
	if stats.RunningSong || stats.CompletedSongs != 1 {
		t.Fatalf("ending song did not stop exactly: %+v", stats)
	}
}

func TestNativeControllerRunsInstrumentMacrosAtHUGEDriverCadence(t *testing.T) {
	library := nativeTestLibrary()
	library.Sounds[0].Macro = SoundMacro{
		Steps: []SoundMacroStep{{PeriodDelta: 1}, {PeriodDelta: 1}}, LoopStart: 1,
	}
	library.Sounds[3].Noise.UseLength = true
	library.Sounds[3].Noise.Width = hw.Noise7Bit
	library.Sounds[3].Macro = SoundMacro{
		Steps: []SoundMacroStep{
			{NoiseDivisor: 7, NoiseShift: 0, HasNoise: true},
			{NoiseDivisor: 4, NoiseShift: 1, HasNoise: true},
		},
		LoopStart: 1,
	}
	hw.ResetForTest()
	var c Controller
	if !c.Init(ProfilePSG) || !c.Bind(library) || !c.NoteOn(1, 60, 10, 0) || !c.NoteOn(4, 60, 13, 0) {
		t.Fatal("macro fixture setup failed")
	}
	c.Service()
	if got := hw.GetReg16(hw.SOUND1CNT_X) & 0x07ff; got != 1547 {
		t.Fatalf("immediate duty macro period = %d, want 1547", got)
	}
	if got := hw.GetReg16(hw.SOUND4CNT_H); got != 0x400f {
		t.Fatalf("immediate noise macro register = %#04x, want 0x400f", got)
	}
	// The command service already accumulated one 65,536-cycle quantum. Four
	// further services cross one 280,896-cycle Game Boy frame boundary.
	for range 4 {
		c.Service()
	}
	if got := hw.GetReg16(hw.SOUND1CNT_X) & 0x07ff; got != 1548 {
		t.Fatalf("second duty macro period = %d, want 1548", got)
	}
	if got := hw.GetReg16(hw.SOUND4CNT_H); got != 0x401c {
		t.Fatalf("second noise macro register = %#04x, want 0x401c", got)
	}
}

func TestNativeControllerLoopsAtPartBoundaryWithoutDrift(t *testing.T) {
	library := nativeTestLibrary()
	library.Songs[0].LoopStart = 0
	hw.ResetForTest()
	var c Controller
	c.Init(ProfilePSG)
	if !c.Bind(library) || !c.PlaySong(40) {
		t.Fatal("loop fixture setup failed")
	}
	c.Service()
	for i := 0; i < 16; i++ {
		c.Service()
	}
	stats := c.Stats()
	if !stats.RunningSong || stats.AbsoluteTick != 12 || stats.PartTick != 0 || stats.SequenceIndex != 0 {
		t.Fatalf("three exact loops = %+v", stats)
	}
}

func TestNativeControllerAppliesPartTempoAtBoundary(t *testing.T) {
	library := nativeTestLibrary()
	library.Parts = append(library.Parts, Part{ID: 31, LengthTicks: 4, Tempo: 240, PSGClips: [4]int16{-1, -1, -1, -1}})
	library.Parts = append(library.Parts, Part{ID: 32, LengthTicks: 1, PSGClips: [4]int16{-1, -1, -1, -1}})
	library.Songs[0].Sequence = []uint8{30, 31, 32}
	hw.ResetForTest()
	var c Controller
	c.Init(ProfilePSG)
	if !c.Bind(library) || !c.PlaySong(40) {
		t.Fatal("part-tempo fixture setup failed")
	}
	c.Service()
	if c.tempo != 120 {
		t.Fatalf("inherited first-part tempo = %d", c.tempo)
	}
	for range 4 {
		c.advanceTick()
	}
	if c.sequencePos != 1 || c.tempo != 240 {
		t.Fatalf("second part position/tempo = %d/%d", c.sequencePos, c.tempo)
	}
	for range 4 {
		c.advanceTick()
	}
	if c.sequencePos != 2 || c.tempo != 120 {
		t.Fatalf("inherited third-part position/tempo = %d/%d", c.sequencePos, c.tempo)
	}
	c.advanceTick()
	if c.songActive || c.tempo != NativeDefaultTempo {
		t.Fatalf("ended song state/tempo = active %t tempo %d", c.songActive, c.tempo)
	}
}

func TestNativePartTempoUsesExistingTargetRecordPadding(t *testing.T) {
	if got := unsafe.Sizeof(Part{}); got != 16 {
		t.Fatalf("native part record = %d bytes, want 16", got)
	}
}

func TestNativeLegatoCrossesPartBoundaryWithoutStopOrRetrigger(t *testing.T) {
	library := nativeTestLibrary()
	library.Clips[0].LengthTicks = 1
	library.Clips[0].NoteEvents = []NoteEvent{{Tick: 0, DurationTicks: 1, Note: 69, SoundID: 10, Priority: 100}}
	library.Parts[0].LengthTicks = 1
	library.Parts[0].PSGClips = [4]int16{20, -1, -1, -1}
	library.Clips = append(library.Clips, Clip{ID: 23, Kind: SoundCH1, LengthTicks: 1, NoteEvents: []NoteEvent{
		{Tick: 0, DurationTicks: 1, Note: 72, SoundID: 10, Priority: 100, Legato: true},
	}})
	library.Parts = append(library.Parts, Part{ID: 31, LengthTicks: 1, PSGClips: [4]int16{23, -1, -1, -1}})
	library.Songs[0].Sequence = []uint8{30, 31}

	hw.ResetForTest()
	var c Controller
	c.Init(ProfilePSG)
	if !c.Bind(library) || !c.PlaySong(40) {
		t.Fatal("legato boundary fixture setup failed")
	}
	c.Service()
	if got := c.Stats().EventsApplied; got != 1 {
		t.Fatalf("first note events applied = %d, want 1", got)
	}
	c.advanceTick()
	stats := c.Stats()
	if !stats.Channels[0].Active || stats.Channels[0].Note != 72 || stats.SequenceIndex != 1 {
		t.Fatalf("boundary legato state = %+v", stats)
	}
	if stats.EventsApplied != 2 {
		t.Fatalf("legato boundary inserted a stop/retrigger: events=%d, want 2", stats.EventsApplied)
	}
}

func TestNativeClipAndPartLookupChecksIDBeforeUsingPosition(t *testing.T) {
	clips := []Clip{{ID: 2}, {ID: 1}, {ID: 255}}
	parts := []Part{{ID: 2}, {ID: 1}, {ID: 255}}
	for id, want := range map[uint8]int16{0: -1, 1: 1, 2: 0, 3: -1, 255: 2} {
		clip, i := findClipIn(clips, id)
		if i != want || i < 0 && clip != nil || i >= 0 && clip != &clips[i] {
			t.Fatalf("clip %d returned %v at index %d, want %d", id, clip, i, want)
		}
		if i := findPartIndex(parts, id); i != want {
			t.Fatalf("part %d returned index %d, want %d", id, i, want)
		}
	}
}

func TestNativeWaveLevelLegatoPreservesPhaseUntilRelease(t *testing.T) {
	hw.ResetForTest()
	library := nativeTestLibrary()
	library.Sounds[2].Wave.Wave.Length = 64
	softer := library.Sounds[2]
	softer.ID, softer.Wave.Level = 82, hw.Wave75
	library.Sounds = append(library.Sounds, softer)
	library.Clips = append(library.Clips, Clip{ID: 82, Kind: SoundCH3, LengthTicks: 4, NoteEvents: []NoteEvent{
		{Tick: 0, DurationTicks: 1, Note: 24, SoundID: 12},
		{Tick: 1, DurationTicks: 2, Note: 24, SoundID: 82, Legato: true},
	}})
	library.Parts[0].PSGClips = [4]int16{-1, -1, 82, -1}
	var c Controller
	if !c.Init(ProfilePSG) || !c.Bind(library) || !c.PlaySong(40) {
		t.Fatal("wave fixture setup failed")
	}
	c.Service()
	if hw.GetReg16(hw.SOUND3CNT_X)&0x8000 == 0 {
		t.Fatal("first note did not trigger")
	}
	// The host register shadow retains the trigger bit. Clear it to detect
	// a second trigger, and mark wave RAM to detect a redundant upload.
	period := hw.GetReg16(hw.SOUND3CNT_X) & 0x7ff
	hw.SetReg16(hw.SOUND3CNT_X, period)
	hw.SetReg16(hw.WAVE_RAM0, 0xfeed)
	c.advanceTick()
	if hw.GetReg16(hw.SOUND3CNT_H) != 0x8000 || hw.GetReg16(hw.SOUND3CNT_X) != period ||
		hw.GetReg16(hw.WAVE_RAM0) != 0xfeed || !c.channels[2].Active || c.channels[2].SoundID != 82 {
		t.Fatal("wave attenuation did not preserve phase and RAM")
	}
	c.advanceTick()
	if !c.channels[2].Active {
		t.Fatal("tie lost its duration")
	}
	c.advanceTick()
	if c.channels[2].Active {
		t.Fatal("tie did not release")
	}
}

func TestNativeWaveLevelTieRequiresCompatibleEvents(t *testing.T) {
	for _, reason := range []string{"attack", "pitch", "owner", "samples", "bank", "route", "length", "macro", "same level"} {
		t.Run(reason, func(t *testing.T) {
			hw.ResetForTest()
			library := nativeTestLibrary()
			next := library.Sounds[2]
			next.ID, next.Wave.Level = 82, hw.Wave50
			note, owner := uint8(57), OwnerSong
			switch reason {
			case "pitch":
				note++
			case "owner":
				owner = OwnerSFX
			case "samples":
				next.Wave.Wave.Samples[31] ^= 1
			case "bank":
				next.Wave.StartBank = 1
			case "route":
				next.Wave.Route = hw.SoundRouteLeft
			case "length":
				next.Wave.UseLength = true
			case "macro":
				next.Macro.Steps = []SoundMacroStep{{}}
			case "same level":
				next.Wave.Level = hw.Wave100
			}
			library.Sounds = append(library.Sounds, next)
			var c Controller
			if !c.Init(ProfilePSG) || !c.Bind(library) || !c.playNote(3, 57, 12, 1, OwnerSong, 0, false) {
				t.Fatal("wave fixture setup failed")
			}
			hw.SetReg16(hw.SOUND3CNT_X, 0)
			if !c.playNote(3, note, 82, 1, owner, 0, reason != "attack") || hw.GetReg16(hw.SOUND3CNT_X)&0x8000 == 0 {
				t.Fatal("incompatible event did not retrigger")
			}
		})
	}
}

func TestNativeOwnershipAndExplicitStopsAreIsolated(t *testing.T) {
	c := initNativeTestController(t)
	c.PlaySong(40)
	c.Service()

	// Lower-priority SFX cannot steal the active song note.
	c.PlaySFX(20, 50)
	c.Service()
	if got := c.Stats(); got.PriorityRejects != 1 || got.Channels[0].Owner != OwnerSong {
		t.Fatalf("low-priority SFX policy = %+v", got)
	}
	// A direct note always replaces the song owner and StopSong preserves it.
	c.NoteOn(1, 76, 10, 0)
	c.Service()
	c.StopSong()
	c.Service()
	if got := c.Stats().Channels[0]; !got.Active || got.Owner != OwnerDirect || got.Note != 76 {
		t.Fatalf("StopSong changed direct owner: %+v", got)
	}
	c.StopChannel(1)
	c.Service()
	if c.Stats().Channels[0].Active {
		t.Fatal("explicit native stop did not stop direct note")
	}
}

func TestNativeLibraryRejectsWrongKindsOverlapAndBadProfiles(t *testing.T) {
	hw.ResetForTest()
	var c Controller
	if c.Init(Profile(99)) {
		t.Fatal("invalid profile accepted")
	}
	c.Init(ProfilePSG)
	library := nativeTestLibrary()
	library.Clips[0].NoteEvents[0].SoundID = 11
	if c.Bind(library) {
		t.Fatal("CH1 clip accepted CH2 sound")
	}
	library = nativeTestLibrary()
	library.Clips[0].NoteEvents[1].Tick = 1
	if c.Bind(library) {
		t.Fatal("overlapping PSG notes accepted")
	}
	if c.Stats().InvalidAssets != 2 {
		t.Errorf("invalid asset telemetry = %d, want 2", c.Stats().InvalidAssets)
	}
}

func TestNativeCommandQueueIsBounded(t *testing.T) {
	c := initNativeTestController(t)
	for i := 0; i < NativeMaxCommandQueue; i++ {
		if !c.NoteOn(1, 69, 10, 1) {
			t.Fatalf("command %d unexpectedly rejected", i)
		}
	}
	if c.NoteOn(1, 69, 10, 1) {
		t.Fatal("queue overflow accepted")
	}
	if c.Stats().QueueOverflows != 1 {
		t.Errorf("queue overflow telemetry = %d", c.Stats().QueueOverflows)
	}
}

func TestNativePitchTablesCoverHardwareRanges(t *testing.T) {
	if _, ok := NativeTonePeriod(SoundCH1, 35); ok {
		t.Error("CH1 accepted note below pulse range")
	}
	if got, ok := NativeTonePeriod(SoundCH1, 69); !ok || got != 1750 {
		t.Errorf("CH1 A4 = %d/%v, want 1750/true", got, ok)
	}
	if got, ok := NativeTonePeriod(SoundCH3, 57); !ok || got != 1750 {
		t.Errorf("CH3 A3 = %d/%v, want 1750/true", got, ok)
	}
	wave64 := Sound{Kind: SoundCH3, Wave: nativeTestWave()}
	wave64.Wave.Wave.Length = 64
	if got, ok := NativeSoundPeriod(wave64, 57); !ok || got != 1899 {
		t.Errorf("64-sample CH3 A3 = %d/%v, want 1899/true", got, ok)
	}
	if got, ok := NativeSoundPeriod(wave64, 24); !ok || got != 1046 {
		t.Errorf("64-sample CH3 C1 = %d/%v, want 1046/true", got, ok)
	}
	if got, ok := NativeSoundPeriod(wave64, 127); !ok || got != 2045 {
		t.Errorf("64-sample CH3 G9 = %d/%v, want 2045/true", got, ok)
	}
	if low, high, ok := NativeSoundNoteRange(Sound{Kind: SoundCH1}); !ok || low != 36 || high != 127 {
		t.Errorf("pulse range = %d..%d/%v, want 36..127/true", low, high, ok)
	}
	wave32 := Sound{Kind: SoundCH3, Wave: nativeTestWave()}
	if low, high, ok := NativeSoundNoteRange(wave32); !ok || low != 24 || high != 127 {
		t.Errorf("32-sample CH3 range = %d..%d/%v, want 24..127/true", low, high, ok)
	}
	if low, high, ok := NativeSoundNoteRange(wave64); !ok || low != 12 || high != 127 {
		t.Errorf("64-sample CH3 range = %d..%d/%v, want 12..127/true", low, high, ok)
	}
	if _, _, ok := NativeSoundNoteRange(Sound{Kind: SoundCH4}); ok {
		t.Error("noise channel reported a pitched range")
	}
}

func TestNativePitchTableMatchesHUGEDriverExactly(t *testing.T) {
	want := [...]uint16{
		44, 156, 262, 363, 457, 547, 631, 710, 786, 854, 923, 986,
		1046, 1102, 1155, 1205, 1253, 1297, 1339, 1379, 1417, 1452, 1486, 1517,
		1546, 1575, 1602, 1627, 1650, 1673, 1694, 1714, 1732, 1750, 1767, 1783,
		1798, 1812, 1825, 1837, 1849, 1860, 1871, 1881, 1890, 1899, 1907, 1915,
		1923, 1930, 1936, 1943, 1949, 1954, 1959, 1964, 1969, 1974, 1978, 1982,
		1985, 1988, 1992, 1995, 1998, 2001, 2004, 2006, 2009, 2011, 2013, 2015,
	}
	for offset, period := range want {
		note := uint8(36 + offset)
		for _, kind := range []SoundKind{SoundCH1, SoundCH2} {
			got, ok := NativeTonePeriod(kind, note)
			if !ok || got != period {
				t.Fatalf("%v note %d period = %d/%t, want %d/true", kind, note, got, ok, period)
			}
		}
	}
}

func TestNativeCH3PeriodsPreserveConventionalMIDIPitch(t *testing.T) {
	for _, length := range []uint8{32, 64} {
		sound := Sound{Kind: SoundCH3, Wave: nativeTestWave()}
		sound.Wave.Wave.Length = length
		period, ok := NativeSoundPeriod(sound, 57) // conventional MIDI A3
		if !ok {
			t.Fatalf("%d-sample CH3 rejected MIDI A3", length)
		}
		gotHz := 2097152.0 / float64(length) / float64(2048-period)
		if math.Abs(gotHz-220) > 0.2 {
			t.Fatalf("%d-sample CH3 MIDI A3 = %.3f Hz (period %d), want 220 Hz", length, gotHz, period)
		}
	}
}

func TestNativeGBStudioNoisePolynomialMatchesHUGEDriver(t *testing.T) {
	tests := []struct {
		note   uint8
		offset int8
		want   uint8
	}{
		{60, 32, 0x07}, // C5 + G#8 table row: Closed Hi-Hat
		{60, 27, 0x24}, // C5 + D#8 table row: Bass Drum 2 attack
		{60, -2, 0x95}, // C5 + A#2-relative row: Bass Drum 2 body
		{72, 32, 0xD7}, // the same table follows the played note by one octave
	}
	for _, test := range tests {
		divisor, shift, ok := NativeGBStudioNoisePolynomial(test.note, test.offset)
		if got := shift<<4 | divisor; !ok || got != test.want {
			t.Fatalf("note %d offset %d polynomial = %#02x valid=%t, want %#02x", test.note, test.offset, got, ok, test.want)
		}
	}
	if _, _, ok := NativeGBStudioNoisePolynomial(35, 0); ok {
		t.Fatal("noise note below GB Studio C3 range was accepted")
	}
}

func TestNativeControllerAppliesRelativeNoiseMacroFromPlayedNote(t *testing.T) {
	for _, test := range []struct {
		note uint8
		want uint16
	}{
		{60, 0x07},
		{72, 0xd7},
	} {
		library := nativeTestLibrary()
		library.Sounds[3].Macro = SoundMacro{
			Steps:     []SoundMacroStep{{NoiseNoteOffset: 32, HasNoiseNote: true}},
			LoopStart: 0,
		}
		library.Clips[2].NoteEvents[0].Note = 60
		hw.ResetForTest()
		var controller Controller
		if !controller.Init(ProfilePSG) || !controller.Bind(library) || !controller.NoteOn(4, test.note, 13, 0) {
			t.Fatalf("relative noise fixture note %d setup failed", test.note)
		}
		controller.Service()
		if got := hw.GetReg16(hw.SOUND4CNT_H); got != test.want {
			t.Fatalf("relative noise note %d NR43 = %#04x, want %#04x", test.note, got, test.want)
		}
	}
}

func TestNativeNoiseTriggerUsesPlayedNoteBeforeRelativeMacroRowZero(t *testing.T) {
	sound := nativeTestLibrary().Sounds[3]
	sound.Noise.Divisor = 0
	sound.Noise.Shift = 0
	sound.Macro = SoundMacro{
		Steps:     []SoundMacroStep{{NoiseNoteOffset: 32, HasNoiseNote: true}},
		LoopStart: 0,
	}
	for _, note := range []uint8{60, 72} {
		config, ok := nativeNoiseTriggerConfig(&sound, note)
		wantDivisor, wantShift, wantOK := NativeGBStudioNoisePolynomial(note, 0)
		if !ok || !wantOK || config.Divisor != wantDivisor || config.Shift != wantShift {
			t.Fatalf("note %d trigger polynomial = shift %d divisor %d valid=%t, want %d/%d/true", note, config.Shift, config.Divisor, ok, wantShift, wantDivisor)
		}
		rowDivisor, rowShift, rowOK := NativeGBStudioNoisePolynomial(note, 32)
		if !rowOK || rowDivisor == config.Divisor && rowShift == config.Shift {
			t.Fatalf("note %d fixture did not distinguish trigger from row zero", note)
		}
	}

	static := nativeTestLibrary().Sounds[3]
	config, ok := nativeNoiseTriggerConfig(&static, 60)
	if !ok || config.Divisor != static.Noise.Divisor || config.Shift != static.Noise.Shift {
		t.Fatalf("static noise trigger changed saved polynomial: %#v valid=%t", config, ok)
	}
}

func TestNativeControllerPrograms64SampleWaveAtMusicalPitch(t *testing.T) {
	library := nativeTestLibrary()
	library.Sounds[2].Wave.Wave.Length = 64
	for index := 32; index < 64; index++ {
		library.Sounds[2].Wave.Wave.Samples[index] = uint8(index & 15)
	}
	hw.ResetForTest()
	var controller Controller
	if !controller.Init(ProfilePSG) || !controller.Bind(library) {
		t.Fatal("64-sample wave library did not bind")
	}
	if !controller.NoteOn(3, 57, 12, 1) {
		t.Fatal("64-sample CH3 note was rejected")
	}
	controller.Service()
	if got := hw.GetReg16(hw.SOUND3CNT_X) & 0x07ff; got != 1899 {
		t.Fatalf("64-sample CH3 A3 period = %d, want 1899", got)
	}
}

func TestNativeControllerOwnsExact256HzTimerAndStopsCleanly(t *testing.T) {
	c := initNativeTestController(t)
	if !c.Start() {
		t.Fatal("Start failed")
	}
	if got := hw.GetReg16(hw.TM0CNT_L); got != 0 {
		t.Fatalf("TM0 reload = %#04x, want 0", got)
	}
	if got := hw.GetReg16(hw.TM0CNT_H); got != nativeTimerEnabled {
		t.Fatalf("TM0 control = %#04x, want %#04x", got, nativeTimerEnabled)
	}
	if got := hw.GetReg16(hw.INTERRUPT_IE) & nativeTimer0IRQ; got == 0 {
		t.Fatal("Timer 0 IRQ was not enabled")
	}
	if !c.PlaySong(40) {
		t.Fatal("PlaySong enqueue failed")
	}
	serviceNativeTimerForTest()
	if got := c.Stats(); !got.ClockRunning || !got.RunningSong || got.ServiceCalls != 1 {
		t.Fatalf("IRQ-driven state = %+v", got)
	}
	// Manual servicing is disabled while the IRQ clock owns the controller.
	c.Service()
	if got := c.Stats().ServiceCalls; got != 1 {
		t.Fatalf("manual Service advanced running clock: %d", got)
	}
	c.Stop()
	if got := hw.GetReg16(hw.TM0CNT_H); got != 0 {
		t.Fatalf("TM0 still running after Stop: %#04x", got)
	}
	if got := hw.GetReg16(hw.INTERRUPT_IE) & nativeTimer0IRQ; got != 0 {
		t.Fatal("Timer 0 IRQ still enabled after Stop")
	}
	if got := c.Stats(); got.ClockRunning || got.RunningSong {
		t.Fatalf("controller still running after Stop: %+v", got)
	}
}

func TestSecondNativeControllerCannotReinitializeOrStopActiveHardware(t *testing.T) {
	first := initNativeTestController(t)
	if !first.Start() {
		t.Fatal("first controller failed to start")
	}
	first.NoteOn(1, 69, 10, 0)
	serviceNativeTimerForTest()
	want := hw.GetReg16(hw.SOUND1CNT_X)

	var second Controller
	if second.Init(ProfilePSG) {
		t.Fatal("second controller initialized while Timer 0 was owned")
	}
	second.Stop()
	if got := hw.GetReg16(hw.TM0CNT_H); got != nativeTimerEnabled {
		t.Fatalf("second controller stopped Timer 0: %#04x", got)
	}
	if got := hw.GetReg16(hw.SOUND1CNT_X); got != want {
		t.Fatalf("second controller changed CH1: %#04x want %#04x", got, want)
	}
	first.Stop()
}

func TestNativeSFXPlaysEveryEventAndFinishesWithoutSong(t *testing.T) {
	c := initNativeTestController(t)
	if !c.PlaySFX(20, 100) {
		t.Fatal("PlaySFX enqueue failed")
	}
	c.Service()
	if got := c.Stats(); !got.SFX[0].Active || got.Channels[0].Note != 69 || got.RunningSong {
		t.Fatalf("SFX tick zero = %+v", got)
	}
	for i := 0; i < 4; i++ {
		c.Service()
	}
	if got := c.Stats(); !got.SFX[0].Active || got.SFX[0].Tick != 3 || got.Channels[0].Note != 72 {
		t.Fatalf("SFX second event = %+v", got)
	}
	c.Service()
	if got := c.Stats(); got.SFX[0].Active || got.Channels[0].Active {
		t.Fatalf("completed SFX remained active = %+v", got)
	}
}

func TestNativeTimedDirectNoteStopsWithoutSong(t *testing.T) {
	c := initNativeTestController(t)
	c.NoteOn(2, 57, 11, 2)
	c.Service()
	if !c.Stats().Channels[1].Active {
		t.Fatal("direct note did not start")
	}
	for i := 0; i < 3; i++ {
		c.Service()
	}
	if got := c.Stats().Channels[1]; got.Active {
		t.Fatalf("timed direct note did not stop: %+v", got)
	}
}

func TestNativeSFXChannelsRunIndependentlyAndDirectCancelsOne(t *testing.T) {
	c := initNativeTestController(t)
	c.PlaySFX(20, 100)
	c.PlaySFX(21, 100)
	c.Service()
	if got := c.Stats(); !got.SFX[0].Active || !got.SFX[1].Active {
		t.Fatalf("independent effects did not start: %+v", got.SFX)
	}
	c.NoteOn(1, 76, 10, 0)
	c.Service()
	if got := c.Stats(); got.SFX[0].Active || !got.SFX[1].Active || got.Channels[0].Owner != OwnerDirect {
		t.Fatalf("direct ownership did not cancel only CH1 SFX: %+v", got)
	}
}

func TestNativeLongLoopKeepsExactRationalTickCount(t *testing.T) {
	library := nativeTestLibrary()
	library.Songs[0].Tempo = 137
	library.Songs[0].LoopStart = 0
	hw.ResetForTest()
	var c Controller
	c.Init(ProfilePSG)
	if !c.Bind(library) || !c.PlaySong(40) {
		t.Fatal("long-loop setup failed")
	}
	const services = 10_000
	for i := 0; i < services; i++ {
		c.Service()
	}
	wantTicks := uint32(uint64(services) * 137 * NativePPQN / (60 * 256))
	if got := c.Stats(); got.AbsoluteTick != wantTicks || got.PartTick != wantTicks%4 {
		t.Fatalf("rational clock = absolute %d part %d, want %d/%d", got.AbsoluteTick, got.PartTick, wantTicks, wantTicks%4)
	}
}

func TestNativeServiceAndPreviewAllocateNothing(t *testing.T) {
	c := initNativeTestController(t)
	var preview NativePreview
	if allocations := testing.AllocsPerRun(1_000, func() {
		c.Service()
		if !c.PreviewInto(&preview) {
			t.Fatal("PreviewInto rejected a valid destination")
		}
	}); allocations != 0 {
		t.Fatalf("Service/PreviewInto allocations = %v, want 0", allocations)
	}
	if got := c.Preview(); got != preview {
		t.Fatal("by-value Preview disagrees with PreviewInto")
	}
	if c.PreviewInto(nil) || (*Controller)(nil).PreviewInto(&preview) {
		t.Fatal("PreviewInto accepted a nil controller or destination")
	}
}

func TestNativeCycleTelemetryIgnoresImpossibleZeroSample(t *testing.T) {
	var c Controller
	c.recordServiceCycles(0)
	if c.measuredServices != 0 || c.minServiceCycles != 0 || c.totalServiceCycles != 0 {
		t.Fatalf("zero sample changed telemetry: %+v", c.statsLocked())
	}
	c.recordServiceCycles(117)
	c.recordServiceCycles(0)
	c.recordServiceCycles(819)
	stats := c.statsLocked()
	if stats.MeasuredServices != 2 || stats.MinServiceCycles != 117 ||
		stats.MeanServiceCycles != 468 || stats.MaxServiceCycles != 819 {
		t.Fatalf("filtered cycle telemetry = %+v", stats)
	}
}

func TestNativeServiceCycleBudgetMatchesDocumentedIRQBound(t *testing.T) {
	if NativeServicePeriodCycles != 65536 {
		t.Fatalf("period %d want 65536", NativeServicePeriodCycles)
	}
	if NativeServiceCycleBudget != 16384 {
		t.Fatalf("budget %d want 16384", NativeServiceCycleBudget)
	}
	if NativeServiceCycleBudget*2 > NativeServicePeriodCycles {
		t.Fatal("two IRQ budgets already exceed one service period")
	}
}
