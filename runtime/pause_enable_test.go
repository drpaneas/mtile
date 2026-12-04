package runtime

import (
	"testing"

	"github.com/drpaneas/mtile/runtime/hw"
)

func TestPauseDisabledByDefaultDeliversStartToGame(t *testing.T) {
	hw.ResetForTest()
	var c Context
	pauseKeys(&c, 8)
	if c.PauseActive() || !c.Btn(ButtonStart) {
		t.Fatal("default pause intercepted the menu's Start button")
	}
	c.AdvanceTick()
	if !c.Btnp(ButtonStart) {
		t.Fatal("default pause swallowed the Start press edge")
	}
	pauseKeys(&c, 8)
	c.AdvanceTick()
	if c.Btnp(ButtonStart) {
		t.Fatal("disabled pause changed held-button repeat")
	}
}

func TestPauseEnablingDoesNotCaptureHeldMenuStart(t *testing.T) {
	hw.ResetForTest()
	var c Context
	pauseKeys(&c, 8) // The menu uses Start to launch gameplay.
	c.PauseEnableV(BoolVal(true))
	if c.PauseActive() {
		t.Fatal("enabling paused immediately")
	}
	pauseKeys(&c, 8)
	if c.PauseActive() || c.Btn(ButtonStart) {
		t.Fatal("held menu Start triggered pause or leaked into gameplay")
	}
	pauseKeys(&c, 0)
	pauseKeys(&c, 8)
	if !c.PauseActive() {
		t.Fatal("fresh Start did not pause")
	}
	c.PreparePauseMenu()
	c.PresentPauseMenu()
	pauseKeys(&c, 0)
	pauseKeys(&c, 8)
	c.PresentPauseMenu()
	if c.PauseActive() {
		t.Fatal("fresh Start did not resume")
	}
	c.PauseEnableV(BoolVal(false))
	pauseKeys(&c, 8)
	if c.Btn(ButtonStart) {
		t.Fatal("held resume key leaked into menu")
	}
	pauseKeys(&c, 0)
	pauseKeys(&c, 8)
	if c.PauseActive() || !c.Btn(ButtonStart) {
		t.Fatal("disabled pause still owns Start")
	}
}

func TestDisablingActivePauseRestoresAtPresentation(t *testing.T) {
	hw.ResetForTest()
	var c Context
	var audio []bool
	c.SetPauseAudio(func(paused bool) { audio = append(audio, paused) })
	hw.SetReg16(hw.DISPCNT, 0x1454)
	hw.SetReg32(hw.OAM, 0x12345678)
	c.PauseEnableV(BoolVal(true))
	pauseKeys(&c, 8)
	if !hw.SoundOutputPaused() {
		t.Fatal("Start left the speakers connected")
	}
	c.PreparePauseMenu()
	c.PresentPauseMenu()
	c.PauseEnableV(BoolVal(false))
	pauseKeys(&c, 1)
	if !c.PauseActive() || !c.pause.closing || c.Btn(ButtonA) || !hw.SoundOutputPaused() {
		t.Fatal("disable resumed before restoring or leaked held input")
	}
	if len(audio) != 1 || !audio[0] {
		t.Fatalf("score should still be paused until the overlay closes: %v", audio)
	}
	c.PresentPauseMenu()
	if hw.SoundOutputPaused() {
		t.Fatal("restoring the game left the speakers muted")
	}
	if len(audio) != 2 || audio[1] {
		t.Fatalf("score should resume when the overlay closes: %v", audio)
	}
	if c.PauseActive() || hw.GetReg16(hw.DISPCNT) != 0x1454 || hw.GetReg32(hw.OAM) != 0x12345678 {
		t.Fatal("disabled pause did not restore graphics")
	}
	pauseKeys(&c, 0)
	pauseKeys(&c, 8)
	if !c.Btn(ButtonStart) || c.PauseActive() {
		t.Fatal("Start did not return to menu after disable")
	}
}

func TestPauseEnableIgnoresNonBooleans(t *testing.T) {
	var c Context
	for _, enabled := range []bool{false, true} {
		c.PauseEnableV(BoolVal(enabled))
		for _, invalid := range []Value{NilVal(), IntVal(0), IntVal(1), c.InternStatic("true")} {
			c.PauseEnableV(invalid)
			if c.pause.enabled != enabled {
				t.Fatal("non-boolean changed setting", invalid)
			}
		}
	}
}
