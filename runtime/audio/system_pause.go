package audio

import "github.com/drpaneas/mtile/runtime/hw"

// SetSystemPaused changes speaker routing and playback state together, before
// a timer or display IRQ can start another note or swap a Direct Sound buffer.
func SetSystemPaused(paused bool, pcm *PCMController, pauseScore func(bool)) {
	state := disableAudioInterrupts()
	hw.SetSoundOutputPaused(paused)
	if pcm != nil && pcm.ready {
		pcm.pauseMusicPCM(paused)
	}
	if pauseScore != nil {
		pauseScore(paused)
	}
	restoreAudioInterrupts(state)
}
