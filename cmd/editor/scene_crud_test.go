package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

func TestSceneMenuPromptFitsFullDraft(t *testing.T) {
	draft := strings.Repeat("W", build.MaxSceneNameLength)
	g := &Game{sceneMenu: sceneMenuState{phase: sceneMenuNaming, draft: draft}}
	fieldWidth := g.sceneMenuPromptRect().W - 2*(sceneMenuPadding+sceneNameFieldInset)
	if smallTextWidth(draft+"_") > fieldWidth {
		t.Fatalf("the full draft and caret do not fit in the %dpx text field", fieldWidth)
	}
}

func TestSceneSwitchAfterSuspendedPlaytestCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &Game{mode: modeMap, playRunID: 1}
		worker := g.beginDevelopPlaytest()
		g.playtest.commands <- developPlaytestStep
		g.playtest.pending = true
		g.suspendPlaySession()
		stop := make(chan struct{})
		defer close(stop)
		session := &sceneExitStepper{}
		frames := make(chan previewFrame, 1)
		go g.runEmulator(session, emulator.NewPCMStream(32), frames, make(chan error, 1), stop, 1, worker)

		time.Sleep(time.Second / 30)
		synctest.Wait()
		if blocker := g.sceneSwitchBlocker(); blocker != "" {
			t.Fatalf("scene switch in Map remained blocked: %s", blocker)
		}
		if !g.playtest.status.Paused || len(frames) != 0 {
			t.Fatalf("queued command did not settle while suspended: %+v, frames %d", g.playtest.status, len(frames))
		}
	})
}

// addSceneThroughPopup drives the popup the way the user does: open it, pick
// the ADD SCENE action, type a name and confirm it.
func addSceneThroughPopup(t *testing.T, w *editorWindow, name string) {
	t.Helper()
	g := w.Game
	g.openSceneMenu()
	g.activateSceneMenuRow(len(g.sceneMenu.names) + sceneMenuActionAdd)
	if g.sceneMenu.phase != sceneMenuNaming {
		t.Fatalf("ADD SCENE did not ask for a name: %+v", g.sceneMenu)
	}
	g.sceneMenu.draft = name
	g.commitSceneMenuPrompt()
	edit := g.takeSceneEdit()
	if g.sceneMenu.open || edit.name != name || edit.remove {
		t.Fatalf("confirming the name did not request the new scene: %+v", edit)
	}
	w.addScene(edit.name)
}

// removeSceneThroughPopup confirms the removal of the scene being edited.
func removeSceneThroughPopup(t *testing.T, w *editorWindow) sceneEditRequest {
	t.Helper()
	g := w.Game
	g.openSceneMenu()
	g.activateSceneMenuRow(len(g.sceneMenu.names) + sceneMenuActionRemove)
	if g.sceneMenu.phase != sceneMenuRemoving {
		t.Fatalf("REMOVE CURRENT SCENE did not ask for confirmation: %+v", g.sceneMenu)
	}
	// The prompt must say what stays and what the user has to fix by hand.
	prompt := strings.Join(g.sceneMenuPromptLines(), " ")
	for _, want := range []string{"stay on disk", `scene("` + g.sceneEditor.Name + `")`} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("the removal prompt does not mention %q: %q", want, prompt)
		}
	}
	g.commitSceneMenuPrompt()
	edit := g.takeSceneEdit()
	if g.sceneMenu.open || !edit.remove {
		t.Fatalf("confirming did not request the removal: %+v", edit)
	}
	w.removeScene(edit.name)
	return edit
}

func TestSceneMenuAddCreatesAndOpensAFreshScene(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	w.setMode(modeMap)
	previous, course := w.Game, w.model.Dir
	w.code.SelectAll()
	w.code.Insert(groupDraw + "-- pending\n")

	addSceneThroughPopup(t, w, "cave")

	if w.Game == previous {
		t.Fatalf("the new scene did not open: %q", previous.statusMsg)
	}
	if w.sceneEditor.Name != "cave" || filepath.Base(w.model.Dir) != "cave" {
		t.Fatalf("the editor opened the wrong child: %+v", w.sceneEditor)
	}
	if w.mode != modeMap {
		t.Fatalf("the workspace was not preserved: %v", w.mode)
	}
	if !bytes.Contains(mustReadFile(t, filepath.Join(course, "game.lua")), []byte("-- pending")) {
		t.Fatal("the open scene was not saved before the group changed")
	}
	names := w.sceneMenu.names
	if strings.Join(names, ",") != "title,world1,cave" {
		t.Fatalf("the manifest order changed: %v", names)
	}
	manifest := string(mustReadFile(t, filepath.Join(root, "scenes.json")))
	if !strings.Contains(manifest, `"cave"`) {
		t.Fatalf("the new scene is not a group member: %s", manifest)
	}
	// The status has to say that Lua routes are the user's job.
	if !strings.Contains(w.statusMsg, `scene("cave")`) || !strings.Contains(w.statusMsg, "build") {
		t.Fatalf("the confirmation does not explain routing: %q", w.statusMsg)
	}
	// Switching away and back keeps the generated scene editable.
	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	w.sceneMenu.request = "cave"
	w.activateScene(w.takeSceneRequest())
	if w.sceneEditor.Name != "cave" {
		t.Fatalf("the new scene did not reopen: %q", w.statusMsg)
	}
	if w.model.Map.Width != 256 || w.model.Sheet.Width != 16 {
		t.Fatalf("the starter assets are not the fresh scene defaults: %dx%d map", w.model.Map.Width, w.model.Map.Height)
	}
}

func TestSceneMenuRemoveKeepsTheSourceFolder(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	removed := w.Game
	edit := removeSceneThroughPopup(t, w)
	if edit.name != "world1" {
		t.Fatalf("removal targeted the wrong scene: %+v", edit)
	}
	if w.Game == removed || w.sceneEditor.Name != "title" {
		t.Fatalf("the survivor did not open: %+v", w.sceneEditor)
	}
	if _, err := os.Stat(filepath.Join(root, "course", "game.lua")); err != nil {
		t.Fatalf("removing group membership deleted the scene's files: %v", err)
	}
	if strings.Contains(string(mustReadFile(t, filepath.Join(root, "scenes.json"))), `"world1"`) {
		t.Fatal("the removed scene is still declared in the manifest")
	}
	if !strings.Contains(w.statusMsg, "stays on disk") || !strings.Contains(w.statusMsg, `scene("world1")`) {
		t.Fatalf("the confirmation does not explain the aftermath: %q", w.statusMsg)
	}
	if len(w.sceneMenu.names) != 1 || !w.sceneSwitcherAvailable() {
		t.Fatalf("the popup is gone from a valid single-scene group: %v", w.sceneMenu.names)
	}
	// The last scene cannot be removed, and the action says so in place.
	g := w.Game
	g.openSceneMenu()
	g.activateSceneMenuRow(len(g.sceneMenu.names) + sceneMenuActionRemove)
	if g.sceneMenu.phase != sceneMenuBrowse || !strings.Contains(g.sceneMenu.notice, "at least one scene") {
		t.Fatalf("removing the last scene was offered: %+v", g.sceneMenu)
	}
	g.closeSceneMenu()
}

func TestSceneMenuRemoveOfTheBootSceneNamesTheNextOne(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	if w.sceneEditor.Name != "title" {
		t.Fatalf("could not open the boot scene: %q", w.statusMsg)
	}
	removeSceneThroughPopup(t, w)
	if w.sceneEditor.Name != "world1" {
		t.Fatalf("the survivor did not open: %+v", w.sceneEditor)
	}
	if !strings.Contains(w.statusMsg, "world1 boots first now") {
		t.Fatalf("removing the boot scene did not explain the new boot: %q", w.statusMsg)
	}
}

func TestSceneMenuRefusesDuplicateAndUnsafeNames(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	g := w.Game
	g.openSceneMenu()
	g.activateSceneMenuRow(len(g.sceneMenu.names) + sceneMenuActionAdd)
	for name, want := range map[string]string{
		"title":    "already has a scene",
		"shared":   "shared module directory",
		"../usurp": "letters, digits",
		"":         "type a name",
	} {
		g.sceneMenu.draft = name
		g.commitSceneMenuPrompt()
		if edit := g.takeSceneEdit(); edit.name != "" {
			t.Fatalf("the popup accepted %q", name)
		}
		if g.sceneMenu.phase != sceneMenuNaming || !strings.Contains(g.sceneMenu.notice, want) {
			t.Fatalf("%q did not explain the refusal: %q", name, g.sceneMenu.notice)
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 3 {
		t.Fatalf("a refused name left something behind: %v, %v", entries, err)
	}
}

// TestSceneMenuRemoveRollsBackWhenTheSurvivorCannotOpen covers the destination
// failing after the manifest was already replaced.
func TestSceneMenuRemoveRollsBackWhenTheSurvivorCannotOpen(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	current := w.Game
	if err := os.WriteFile(filepath.Join(root, "opening", "project.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	removeSceneThroughPopup(t, w)
	if w.Game != current || w.sceneEditor.Name != "world1" {
		t.Fatal("a failed removal still replaced the live scene")
	}
	if !strings.Contains(w.statusMsg, "rolled back") {
		t.Fatalf("the failure is not actionable: %q", w.statusMsg)
	}
	manifest := string(mustReadFile(t, filepath.Join(root, "scenes.json")))
	if !strings.Contains(manifest, `"world1"`) || !strings.Contains(manifest, `"title"`) {
		t.Fatalf("the manifest was not rolled back: %s", manifest)
	}
}

// TestSceneMenuRemoveRefusesARetargetedScene covers the manifest entry that is
// rebound to another folder while the editor has the scene open: dropping it
// under the old name would remove a membership the user never saw.
func TestSceneMenuRemoveRefusesARetargetedScene(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	current := w.Game
	rebound := `{"editorScene":"world1","scenes":[{"name":"title","path":"opening"},{"name":"world1","path":"opening"}]}`
	if err := os.WriteFile(filepath.Join(root, "scenes.json"), []byte(rebound), 0o644); err != nil {
		t.Fatal(err)
	}
	removeSceneThroughPopup(t, w)
	if w.Game != current || w.sceneEditor.Name != "world1" {
		t.Fatal("a removal that no longer describes the open scene still replaced it")
	}
	if !strings.Contains(w.statusMsg, "not the folder you have open") {
		t.Fatalf("the refusal is not actionable: %q", w.statusMsg)
	}
	if string(mustReadFile(t, filepath.Join(root, "scenes.json"))) != rebound {
		t.Fatal("the refused removal rewrote the manifest")
	}
}

// TestSceneMenuWheelKeepsFooterFocus checks the one place scrolling and focus
// meet: the footer is always on screen, so a wheel nudge must not drag the
// highlight off an action and onto whatever row scrolled under the cursor.
func TestSceneMenuWheelKeepsFooterFocus(t *testing.T) {
	root := testEditableSceneGroup(t)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	for i := range 40 {
		g.sceneMenu.names = append(g.sceneMenu.names, fmt.Sprintf("world%d-%d", i/4+2, i%4+1))
	}
	g.openSceneMenu()
	g.sceneMenu.cursor = len(g.sceneMenu.names) + sceneMenuActionRemove
	g.scrollSceneMenu(-3)
	if g.sceneMenu.scroll == 0 {
		t.Fatal("the wheel did not scroll the list")
	}
	if g.sceneMenu.cursor != len(g.sceneMenu.names)+sceneMenuActionRemove {
		t.Fatalf("scrolling moved the focus off the footer action: %d", g.sceneMenu.cursor)
	}
	// A cursor on a scene row still follows the view, as before.
	g.sceneMenu.cursor = g.sceneMenu.scroll
	g.scrollSceneMenu(-2)
	if g.sceneMenu.cursor < g.sceneMenu.scroll || g.sceneMenu.cursor >= g.sceneMenu.scroll+g.sceneMenuVisibleRows() {
		t.Fatalf("the list cursor left the visible rows: %+v", g.sceneMenu)
	}
}

// TestSceneMenuCancelReturnsToTheList keeps Esc in a prompt from closing the
// popup: it goes back to the list it came from, with the draft discarded.
func TestSceneMenuCancelReturnsToTheList(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	g := w.Game
	g.openSceneMenu()
	g.activateSceneMenuRow(len(g.sceneMenu.names) + sceneMenuActionAdd)
	g.sceneMenu.draft = "cave"
	g.cancelSceneMenuPrompt()
	if !g.sceneMenu.open || g.sceneMenu.phase != sceneMenuBrowse || g.sceneMenu.draft != "" {
		t.Fatalf("cancelling the prompt did not return to the list: %+v", g.sceneMenu)
	}
	if edit := g.takeSceneEdit(); edit.name != "" || edit.remove {
		t.Fatalf("a cancelled prompt still requested an edit: %+v", edit)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 3 {
		t.Fatalf("a cancelled prompt touched the group folder: %v, %v", entries, err)
	}
}

// TestSceneMenuActionsStayReachableInLargeGroups keeps both actions on screen
// no matter how many scenes the group declares.
func TestSceneMenuActionsStayReachableInLargeGroups(t *testing.T) {
	root := testEditableSceneGroup(t)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	for i := range 40 {
		g.sceneMenu.names = append(g.sceneMenu.names, fmt.Sprintf("world%d-%d", i/4+2, i%4+1))
	}
	g.openSceneMenu()
	panel := g.sceneMenuRect()
	if panel.Y+panel.H > statusBarRect.Y {
		t.Fatalf("the popup leaves an ordinary window: %+v", panel)
	}
	rows := g.sceneMenuVisibleRows()
	if rows >= len(g.sceneMenu.names) {
		t.Fatalf("the fixture is too small to scroll: %d rows", rows)
	}
	lastRow := g.sceneMenuRowRect(panel, g.sceneMenu.scroll+rows-1)
	for action := range sceneMenuActions {
		rect := g.sceneMenuActionRect(panel, action)
		if rect.Y < lastRow.Y+lastRow.H || rect.Y+rect.H > panel.Y+panel.H {
			t.Fatalf("action %d is not inside the footer: %+v", action, rect)
		}
	}
	// The actions are one key away from the current scene, with no scrolling.
	g.sceneMenu.cursor, g.sceneMenu.scroll = len(g.sceneMenu.names)-1, 0
	g.clampSceneMenuScroll()
	scrolled := g.sceneMenu.scroll
	g.sceneMenu.cursor = len(g.sceneMenu.names) + sceneMenuActionRemove
	g.clampSceneMenuScroll()
	if g.sceneMenu.scroll != scrolled || g.sceneMenu.cursor != len(g.sceneMenu.names)+sceneMenuActionRemove {
		t.Fatalf("moving onto the footer scrolled the list: %+v", g.sceneMenu)
	}
	g.sceneMenu.cursor++
	g.clampSceneMenuScroll()
	if g.sceneMenu.cursor != len(g.sceneMenu.names)+sceneMenuActions-1 {
		t.Fatalf("the cursor left the popup: %d", g.sceneMenu.cursor)
	}
}
