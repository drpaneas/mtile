package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/transpiler"
)

func TestSceneBGStatusAtMinimumWidth(t *testing.T) {
	t.Cleanup(func() { setInterfaceTextSize(textComfort); setEditorLayout(defaultScreenWidth, defaultScreenHeight) })
	setInterfaceTextSize(textLarge)
	setEditorLayout(minimumScreenWidth, minimumScreenHeight)
	g := &Game{}
	if g.sceneBGRect().W != 0 || g.sceneBGWarning() {
		t.Fatal("standalone project shows a scene group budget")
	}
	g.sceneEditor = &build.SceneEditorProject{}
	g.sceneMenu.names = []string{"title", "stage"}
	for _, test := range []struct {
		result sceneBGResult
		label  string
		warn   bool
	}{
		{sceneBGResult{usage: transpiler.SceneBGUsage{Shared: true, Required: 768, Used: 768, Capacity: 768}}, "0 free", false},
		{sceneBGResult{usage: transpiler.SceneBGUsage{Shared: true, Required: 769, Used: 768, Capacity: 768, Swaps: 1}}, "1 swap slot", false},
		{sceneBGResult{usage: transpiler.SceneBGUsage{Shared: true, Required: 1200, Used: 960, Capacity: 960, Swaps: 240}}, "240 swap slots", false},
		{sceneBGResult{usage: transpiler.SceneBGUsage{Required: 769, Capacity: 768, Reason: "no shared artwork"}}, "1 over", true},
		{sceneBGResult{usage: transpiler.SceneBGUsage{Reason: "stage uses mset()"}}, "stage uses mset()", true},
		{sceneBGResult{err: errors.New("unfinished Lua")}, "Unknown", true},
	} {
		g.sceneBG = sceneBGState{ready: true, sceneBGResult: test.result}
		r, label := g.sceneBGRect(), g.sceneBGLabel()
		if !strings.Contains(label, test.label) || g.sceneBGWarning() != test.warn {
			t.Fatalf("unexpected status %q", label)
		}
		if reason := test.result.usage.Reason; reason != "" && !strings.Contains(g.sceneBGDetail(), reason) {
			t.Fatalf("missing fallback reason %q in %q", reason, g.sceneBGDetail())
		}
		if smallTextWidth(label) > r.W-12 || r.X < 400 || r.X+r.W > screenWidth {
			t.Fatalf("label %q clips or covers the editor status in %+v", label, r)
		}
	}
}

func TestSceneBGDiscardsResultsSupersededByEdit(t *testing.T) {
	g := &Game{sceneEditor: &build.SceneEditorProject{}}
	g.sceneMenu.names = []string{"title", "stage"}
	g.sceneBG.job = make(chan sceneBGResult, 1)
	g.queueSceneBG()
	g.sceneBG.job <- sceneBGResult{usage: transpiler.SceneBGUsage{Shared: true, Required: 674, Capacity: 768}}
	g.pollSceneBG(time.Time{})
	if g.sceneBG.ready || g.sceneBG.due.IsZero() || g.sceneBG.job != nil {
		t.Fatal("publishing the older result lost a pending check")
	}
}

func TestSceneBGSwapExampleRequiresKnownOwners(t *testing.T) {
	g := &Game{}
	g.sceneMenu.names = []string{"first", "second"}
	for _, owner := range []transpiler.SceneBGOwner{{}, {Scene: 0, Tile: 2}, {Scene: 2, Tile: 3}} {
		g.sceneBG.usage.FirstSwap = [2]transpiler.SceneBGOwner{{Scene: 0, Tile: 1}, owner}
		if example := g.sceneBGSwapExample(); example != "" {
			t.Fatalf("unexpected hover example %q", example)
		}
	}
}

func TestSceneBGUploadRowsIncludeEditedSceneAndScrollInMemory(t *testing.T) {
	t.Cleanup(func() { setInterfaceTextSize(textComfort); setEditorLayout(defaultScreenWidth, defaultScreenHeight) })
	setInterfaceTextSize(textLarge)
	setEditorLayout(minimumScreenWidth, minimumScreenHeight)
	g := &Game{sceneEditor: &build.SceneEditorProject{Name: "dungeon"}}
	g.sceneMenu.names = []string{"title", "select", "intro", "demo", "end", "credits", "dungeon"}
	g.sceneBG.ready = true
	g.sceneBG.usage.Uploads = []int{187, 187, 0, 1, 16, 0, 69}
	rows := g.sceneBGUploadRows(sceneBGUploadLimit)
	if len(rows) != sceneBGUploadLimit || rows[len(rows)-1].scene != "dungeon" {
		t.Fatalf("missing current scene: %v", rows)
	}
	for _, row := range rows {
		if smallTextWidth(row.scene)+smallTextWidth(row.amount)+48 > statusBarRect.W-16 {
			t.Fatalf("upload row clips in tooltip: %v", row)
		}
	}
	memory := strings.Join(g.developPanelLines(developMemory), "\n")
	for _, want := range []string{
		"LIVE / BG TILE UPLOADS", sceneBGUploadNote, "title  /  187 tiles  (11,968 bytes)",
		"dungeon  /  69 tiles  (4,416 bytes)", "demo  /  1 tile  (64 bytes)", "credits  /  0 tiles  (0 bytes)",
	} {
		if !strings.Contains(memory, want) {
			t.Fatalf("missing %q in live memory report", want)
		}
	}
	g.queueSceneBG()
	if len(g.sceneBGUploadRows(sceneBGUploadLimit)) != 0 || strings.Contains(strings.Join(g.developPanelLines(developMemory), "\n"), "11,968") {
		t.Fatal("pending edit still displays old entry sizes")
	}
}
