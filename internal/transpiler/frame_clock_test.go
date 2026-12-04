package transpiler

import (
	"go/format"
	"strings"
	"testing"
)

func TestDisplayFrameClockPollsUpdatesAndPresentsInSameWindow(t *testing.T) {
	source := `x=0
function _update()
 if btn(1) then x+=1 end
 if btnp(0) then x-=1 end
 x+=time()*0
end
function _draw() cls(0) rectfill(x,152,x+7,159,1) end`
	got, err := Transpile("clock.lua", source, Options{FrameClock: "display"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := format.Source([]byte(got)); err != nil {
		t.Fatalf("invalid Go: %v", err)
	}
	ordered := []string{"ctx.BeginDisplayFrame()", "ctx.PollInput()", "ctx.AdvanceTick()", "game.Update(&ctx)", "game.Draw(&ctx)", "ctx.PrepareRender()", "if ctx.CanPresentDisplayFrame()", "ctx.PresentRender()", "ctx.EndDisplayFrame()", "ctx.WaitVDraw()"}
	start := 0
	for _, text := range ordered {
		i := strings.Index(got[start:], text)
		if i < 0 {
			t.Fatalf("missing/out-of-order %q", text)
		}
		start += i + len(text)
	}
	for _, text := range []string{"ctx.PaceFrame30()", "ctx.BeginFramePace()", "ctx.EndFramePace30()", "ctx.SetTickRate(30)", "ctx.BlitToHiddenPage()"} {
		if strings.Contains(got, text) {
			t.Errorf("display loop retains %q", text)
		}
	}
	if !strings.Contains(got, "ctx.SetTickRate(60)") || strings.Count(got, "ctx.PollInput()") != 1 || strings.Count(got, "game.Update(&ctx)") != 1 {
		t.Fatal("display clock lost one-poll/one-update or time clock contract")
	}
	legacy, err := Transpile("clock.lua", source, Options{})
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := Transpile("clock.lua", source, Options{FrameClock: "game"})
	if err != nil {
		t.Fatal(err)
	}
	if explicit != legacy {
		t.Fatal("explicit game clock changed legacy generated code")
	}
	if !strings.Contains(legacy, "ctx.PaceFrame30()") || !strings.Contains(legacy, "ctx.SetTickRate(30)") {
		t.Fatal("legacy clock changed")
	}
	debug, err := Transpile("clock.lua", source, Options{FrameClock: "display", Debug: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(debug, "debugMailbox.End()") > strings.Index(debug, "ctx.EndDisplayFrame()") {
		t.Fatal("debug publication escaped display deadline accounting")
	}
}

func TestMode0DisplayFrameClockStagesThenCommitsInSafeWindow(t *testing.T) {
	const source = `x=0
function _update() if btn(1) then x+=1 end end
function _draw() cls(0) end`
	for _, renderer := range []Renderer{RendererMode0, RendererAuto} {
		got, report, err := TranspileWithReport("clock.lua", source, Options{FrameClock: "display", Renderer: renderer, SheetW: 8, SheetH: 8})
		if err != nil || report.Selected != RendererMode0 {
			t.Fatalf("%s: %+v, %v", renderer, report, err)
		}
		if _, err := format.Source([]byte(got)); err != nil {
			t.Fatalf("invalid Go: %v", err)
		}
		ordered := []string{"ctx.BeginMode0DisplayFrame()", "ctx.PollInput()", "ctx.AdvanceTick()", "game.Update(&ctx)", "game.Draw(&ctx)", "ctx.PrepareRender()", "ctx.PrepareMode0DisplayPresent()", "ctx.WaitForPresentWindow()", "ctx.PresentRender()", "ctx.EndMode0DisplayFrame()", "ctx.WaitVDraw()"}
		start := 0
		for _, text := range ordered {
			i := strings.Index(got[start:], text)
			if i < 0 {
				t.Fatalf("missing/out-of-order %q", text)
			}
			start += i + len(text)
		}
		for _, text := range []string{"ctx.BeginDisplayFrame()", "ctx.CanPresentDisplayFrame()", "ctx.PaceFrame30()", "ctx.EndFramePace30()"} {
			if strings.Contains(got, text) {
				t.Errorf("Mode0 display retains %q", text)
			}
		}
		if !strings.Contains(got, "ctx.SetTickRate(60)") || strings.Count(got, "ctx.PollInput()") != 1 || strings.Count(got, "game.Update(&ctx)") != 1 {
			t.Fatal("lost one-poll/one-update/tick contract")
		}
	}
	_, _, err := TranspileWithReport("clock.lua", source, Options{FrameClock: "adaptive"})
	if err == nil || !strings.Contains(err.Error(), "[FRAME_CLOCK]") {
		t.Fatalf("unknown clock: %v", err)
	}
}

func TestDisplayFrameClockConfiguresSaveReminderWithoutTimeOrInput(t *testing.T) {
	const source = `pending=false
function _init() save_write("clock-test") end
function _update() pending=save_pending() end
function _draw() cls(0) end`
	got, err := Transpile("save-clock.lua", source, Options{FrameClock: "display"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "ctx.SetTickRate(60)") {
		t.Fatal("poll-based reminder lacks display clock when game has no time/input builtin")
	}
	legacy, err := Transpile("save-clock.lua", source, Options{})
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := Transpile("save-clock.lua", source, Options{FrameClock: "game"})
	if err != nil {
		t.Fatal(err)
	}
	if explicit != legacy || strings.Contains(legacy, "ctx.SetTickRate(") {
		t.Fatal("save-only source changed ordinary clock shell")
	}
}
