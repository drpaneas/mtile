package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/emulator"
)

const groupDraw = "function _draw() cls(1) map(0,0,0,0,0,30,20) end\n"

func testEditableSceneGroup(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, scene := range []string{"opening", "course"} {
		dir := filepath.Join(root, scene)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := assetsync.SaveProject(dir, assetsync.Project{ActivePalette: assetsync.CanonicalPaletteName, Renderer: "mode0", FrameClock: "display"}); err != nil {
			t.Fatal(err)
		}
		if err := assetsync.SaveSpritesheet(dir, &assetsync.Spritesheet{Width: 16, Height: 16}); err != nil {
			t.Fatal(err)
		}
		cells := make([]int, 256*128)
		// Retain an authored, ROM-backed map plane without obscuring the test backdrop.
		cells[len(cells)-1] = 1
		if err := assetsync.SaveMap(dir, &assetsync.Map{Width: 256, Height: 128, Cells: cells}); err != nil {
			t.Fatal(err)
		}
		source := groupDraw
		if scene == "opening" {
			source += `function _update() if btnp(5) then scene("world1") end end` + "\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "game.lua"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest := `{"editorScene":"world1","scenes":[{"name":"title","path":"opening"},{"name":"world1","path":"course"}]}`
	if err := os.WriteFile(filepath.Join(root, "scenes.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestDevelopSceneGroupOpensEditableChildAndResolvesSceneNames(t *testing.T) {
	root := testEditableSceneGroup(t)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	if filepath.Base(g.model.Dir) != "course" || g.buildProjectDir() != g.sceneEditor.GroupDir || g.sceneEditor.Name != "world1" {
		t.Fatalf("opened wrong scene or build directory: %+v", g.sceneEditor)
	}
	title, err := newGameAtScene(root, "title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(title.closeNativePerformance)
	analysis := title.sceneEditor.CheckProject(build.Service{UseProjectRenderer: true}, title.projectSourceOverlay())
	if !analysis.RendererReady || len(analysis.Diagnostics) != 0 || analysis.Renderer.SceneSpriteCount != 4 {
		t.Fatalf("the editor rejected a manifest destination: %+v", analysis.Diagnostics)
	}
}

func TestDevelopSceneGroupNativePreviewSavesAndBuildsAllScenes(t *testing.T) {
	if os.Getenv("MTILE_VERIFY_SCENE_EDITOR") == "" {
		t.Skip("set MTILE_VERIFY_SCENE_EDITOR to use the native toolchain and mGBA")
	}
	root := testEditableSceneGroup(t)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	t.Cleanup(g.closePlayMode)
	g.preferences.AutoSaveBeforeBuild = true
	g.code.SelectAll()
	g.code.Insert("function _draw() cls(6) map(0,0,0,0,0,30,20) end\n")
	if err := g.model.SetSpritePixel(2, 0, 0, 3); err != nil {
		t.Fatal(err)
	}
	if changed, err := g.model.SetMapCell(0, 1, 1, 2); !changed || err != nil {
		t.Fatalf("map edit: changed=%t, %v", changed, err)
	}
	g.startRun()
	var launch playLaunch
	select {
	case launch = <-g.runReady:
	case <-time.After(90 * time.Second):
		t.Fatal("scene-group preview build timed out")
	}
	defer launch.discard()
	if launch.err != nil || launch.result.SceneBanks != 2 || launch.session == nil {
		t.Fatalf("native group launch: %+v", launch)
	}
	var frame emulator.Frame
	step := func(keys uint16, count int) {
		t.Helper()
		for range count {
			frame, err = launch.session.Step(keys, false)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	palette := assetsync.CanonicalPaletteROM()
	color := func(index int) []byte {
		word := palette[index]
		pixel := []byte{0, 0, 0, 255}
		for channel := range 3 {
			value := byte(word >> (5 * channel) & 31)
			pixel[channel] = value<<3 | value>>2
		}
		return pixel
	}
	step(0, 45)
	if !bytes.Equal(frame.RGBA[:4], color(1)) {
		t.Fatalf("preview did not boot the first bank: %v", frame.RGBA[:4])
	}
	step(emulator.KeyA, 1)
	step(0, 10)
	tile := 4 * (8*240 + 8)
	if !bytes.Equal(frame.RGBA[:4], color(6)) || !bytes.Equal(frame.RGBA[tile:tile+4], color(3)) {
		t.Fatalf("preview lost a Lua, sprite or map edit: background=%v tile=%v", frame.RGBA[:4], frame.RGBA[tile:tile+4])
	}
	if !bytes.Contains(mustReadFile(t, filepath.Join(g.model.Dir, "game.lua")), []byte("cls(6)")) {
		t.Fatal("the active scene edit was not saved")
	}
}

// openSceneGroupWindow opens a group the way main does, so tests exercise the
// real owner of the live *Game.
func openSceneGroupWindow(t *testing.T, root string) *editorWindow {
	t.Helper()
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	w := &editorWindow{Game: g, project: filepath.Base(root)}
	t.Cleanup(func() { w.closeNativePerformance() })
	return w
}

func TestSceneSwitchKeepsWorkspaceAndGroup(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	w.setMode(modeMap)
	previous := w.Game
	w.sceneMenu.request = "title"
	name := w.takeSceneRequest()
	if name != "title" {
		t.Fatalf("the selector did not hand its request to the window: %q", name)
	}
	w.activateScene(name)
	if w.Game == previous {
		t.Fatalf("the window kept the old scene: %v", w.statusMsg)
	}
	if w.sceneEditor.Name != "title" || filepath.Base(w.model.Dir) != "opening" {
		t.Fatalf("switched to the wrong child: %+v", w.sceneEditor)
	}
	if w.mode != modeMap {
		t.Fatalf("the Map workspace was not preserved: %v", w.mode)
	}
	if w.buildProjectDir() != previous.buildProjectDir() {
		t.Fatalf("the build group changed: %q", w.buildProjectDir())
	}
	if w.windowTitle() != "mtile editor - "+filepath.Base(root)+" / title" {
		t.Fatalf("the window title does not name the open scene: %q", w.windowTitle())
	}
	// Switching must not start a build or leave a preview running.
	w.runMu.Lock()
	busy := w.runBusy
	w.runMu.Unlock()
	if busy || w.playStop != nil {
		t.Fatalf("switching started a build or preview: busy=%t", busy)
	}
	// Develop stays Develop, again without building anything.
	w.mode = modeCode
	w.sceneMenu.request = "world1"
	w.activateScene(w.takeSceneRequest())
	if w.sceneEditor.Name != "world1" || w.mode != modeCode {
		t.Fatalf("Develop was not preserved: %v / %+v", w.mode, w.sceneEditor)
	}
	w.runMu.Lock()
	busy = w.runBusy
	w.runMu.Unlock()
	if busy || w.playStop != nil {
		t.Fatal("returning to Develop started a build automatically")
	}
}

func TestSceneSwitchPreservesEditsAcrossRoundTrip(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	w.code.SelectAll()
	w.code.Insert("function _draw() cls(7) end\n")
	if changed, err := w.model.SetMapCell(0, 2, 3, 3); !changed || err != nil {
		t.Fatalf("map edit: changed=%t, %v", changed, err)
	}
	course := w.model.Dir
	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	if w.sceneEditor.Name != "title" {
		t.Fatalf("switching away failed: %v", w.statusMsg)
	}
	if !bytes.Contains(mustReadFile(t, filepath.Join(course, "game.lua")), []byte("cls(7)")) {
		t.Fatal("the Lua edit was not saved before switching")
	}
	w.sceneMenu.request = "world1"
	w.activateScene(w.takeSceneRequest())
	if w.sceneEditor.Name != "world1" {
		t.Fatalf("switching back failed: %v", w.statusMsg)
	}
	if !strings.Contains(w.code.Text(), "cls(7)") {
		t.Fatalf("the Lua edit did not survive the round trip: %q", w.code.Text())
	}
	if cell := w.model.Map.Cells[3*w.model.Map.Width+2]; cell != 3 {
		t.Fatalf("the map edit did not survive the round trip: %d", cell)
	}
}

// TestSceneSwitchRetiresQueuedPreview covers the window switching scenes while a
// preview build is still in flight: the switch must not be blocked by the build,
// and the ROM the finished build left behind must be cleaned up instead of
// leaking into the temporary directory.
func TestSceneSwitchRetiresQueuedPreview(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	w.setMode(modeMap)
	old := w.Game

	old.runMu.Lock()
	old.runBusy = true
	old.runID = 1
	old.runMu.Unlock()

	romDir := filepath.Join(t.TempDir(), "rom")
	if err := os.Mkdir(romDir, 0o755); err != nil {
		t.Fatal(err)
	}
	select {
	case old.runReady <- playLaunch{id: 1, romDir: romDir}:
	default:
		t.Fatal("the in-flight preview could not be delivered to the editor")
	}

	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	if w.Game == old {
		t.Fatalf("an in-flight preview blocked the scene switch: %v", old.statusMsg)
	}
	if w.sceneEditor.Name != "title" || filepath.Base(w.model.Dir) != "opening" {
		t.Fatalf("switched to the wrong child: %+v", w.sceneEditor)
	}
	if _, err := os.Stat(romDir); !os.IsNotExist(err) {
		t.Fatalf("the buffered preview ROM was not retired: %v", err)
	}
}

func TestSceneSwitchFailureKeepsCurrentScene(t *testing.T) {
	root := testEditableSceneGroup(t)
	w := openSceneGroupWindow(t, root)
	current := w.Game
	if err := os.RemoveAll(filepath.Join(root, "opening")); err != nil {
		t.Fatal(err)
	}
	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	if w.Game != current || w.sceneEditor.Name != "world1" {
		t.Fatal("an unopenable destination replaced the live scene")
	}
	if !strings.Contains(w.statusMsg, "could not open scene title") {
		t.Fatalf("the failure is not actionable: %q", w.statusMsg)
	}

	// A refused code save keeps the current scene too.
	root = testEditableSceneGroup(t)
	w = openSceneGroupWindow(t, root)
	current = w.Game
	w.code.Insert("-- edited\n")
	if err := os.WriteFile(filepath.Join(w.model.Dir, "game.lua"), []byte(groupDraw+"-- external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	if w.Game != current || w.sceneEditor.Name != "world1" {
		t.Fatal("a failed code save still switched the scene")
	}
	if !strings.Contains(w.statusMsg, "the scene was not switched") {
		t.Fatalf("the save failure is not actionable: %q", w.statusMsg)
	}
}

func TestSceneMenuListsManifestOrderWithinBounds(t *testing.T) {
	root := testEditableSceneGroup(t)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	if !g.sceneSwitcherAvailable() {
		t.Fatal("a multi-scene group has no selector")
	}
	if got := g.sceneMenu.names; len(got) != 2 || got[0] != "title" || got[1] != "world1" {
		t.Fatalf("the popup lost the manifest order: %v", got)
	}
	g.mode = modeSprites
	g.openSceneMenu()
	if !g.sceneMenu.open || g.sceneMenu.cursor != 1 {
		t.Fatalf("the popup did not highlight the open scene: %+v", g.sceneMenu)
	}
	trigger := sceneTriggerRect()
	panel := g.sceneMenuRect()
	if panel.Y < trigger.Y+trigger.H || panel.X < 0 || panel.X+panel.W > screenWidth || panel.Y+panel.H > statusBarRect.Y {
		t.Fatalf("the popup leaves the window: %+v", panel)
	}
	if rows := g.sceneMenuVisibleRows(); rows != 2 {
		t.Fatalf("two scenes need two rows, got %d", rows)
	}
	first, second := g.sceneMenuRowRect(panel, 0), g.sceneMenuRowRect(panel, 1)
	if first.Y+first.H > second.Y || second.Y+second.H > panel.Y+panel.H {
		t.Fatalf("overlapping or clipped rows: %+v %+v", first, second)
	}
	g.requestSceneAt(0)
	if g.sceneMenu.open || g.sceneMenu.request != "title" {
		t.Fatalf("selecting the first manifest entry did not request it: %+v", g.sceneMenu)
	}

	standalone, err := newGame(filepath.Join(root, "course"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(standalone.closeNativePerformance)
	if standalone.sceneSwitcherAvailable() {
		t.Fatal("a standalone project shows the scene selector")
	}
}

// writeGroupShared gives the group a shared/ tree and makes the editable child
// require one of its modules, which is how a real group shares Lua.
func writeGroupShared(t *testing.T, root string) string {
	t.Helper()
	shared := filepath.Join(root, "shared")
	if err := os.MkdirAll(filepath.Join(shared, "physics"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, source string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(shared, "physics", "gravity.lua"), "function gravity_core() return 1 end\n")
	write(filepath.Join(shared, "player.lua"), "require(\"shared.physics.gravity\")\nfunction steer_core() return gravity_core() end\n")
	write(filepath.Join(shared, "notes.md"), "not Lua\n")
	for _, scene := range []string{"opening", "course"} {
		game := filepath.Join(root, scene, "game.lua")
		write(game, "require(\"shared.player\")\n"+string(mustReadFile(t, game)))
	}
	// Develop canonicalises shared paths, so hand tests the resolved tree.
	real, err := filepath.EvalSymlinks(shared)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func findProjectEntry(entries []developProjectEntry, relative string) (developProjectEntry, bool) {
	for _, entry := range entries {
		if entry.Relative == relative {
			return entry, true
		}
	}
	return developProjectEntry{}, false
}

func TestDevelopListsGroupSharedFolderInTreeAndQuickOpen(t *testing.T) {
	root := testEditableSceneGroup(t)
	shared := writeGroupShared(t, root)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)

	folder, ok := findProjectEntry(g.codeProjectEntries, "shared")
	if !ok || !folder.Directory || folder.Name != "shared" || folder.Depth != 0 {
		t.Fatalf("the Shared folder is missing from the tree: %+v", folder)
	}
	player, ok := findProjectEntry(g.codeProjectEntries, "shared/player.lua")
	if !ok || player.Path != filepath.Join(shared, "player.lua") || player.Depth != 1 {
		t.Fatalf("the shared Lua file is missing from the tree: %+v", player)
	}
	if _, ok := findProjectEntry(g.codeProjectEntries, "shared/notes.md"); ok {
		t.Fatal("the Shared folder lists files that are not Lua")
	}
	if _, ok := findProjectEntry(g.codeProjectEntries, "shared/physics/gravity.lua"); !ok {
		t.Fatal("the Shared folder does not reach nested modules")
	}
	// The scene's own files keep their place; Shared is collapsed beside them.
	if _, ok := findProjectEntry(g.codeProjectEntries, "game.lua"); !ok {
		t.Fatal("the scene files disappeared from the tree")
	}
	for _, entry := range g.visibleDevelopProjectEntries() {
		if entry.Relative == "shared/player.lua" {
			t.Fatal("the collapsed Shared folder already shows its files")
		}
	}
	g.activateProjectEntry(folder)
	if _, ok := findProjectEntry(g.visibleDevelopProjectEntries(), "shared/player.lua"); !ok {
		t.Fatal("expanding the Shared folder did not reveal its files")
	}

	g.codeQuickDraft = "player"
	g.updateQuickOpenMatches()
	if len(g.codeQuickMatches) != 1 || g.codeQuickMatches[0] != player.Path {
		t.Fatalf("Quick Open does not offer the shared file: %v", g.codeQuickMatches)
	}

	// An ordinary project keeps its plain tree.
	standalone, err := newGame(filepath.Join(root, "course"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(standalone.closeNativePerformance)
	if _, ok := findProjectEntry(standalone.codeProjectEntries, "shared"); ok {
		t.Fatal("a standalone project grew a group Shared folder")
	}
	if standalone.codeSharedRoot != "" || standalone.codeSharedKey != "" {
		t.Fatalf("a standalone project kept a shared root: %q", standalone.codeSharedRoot)
	}
}

// A scene that owns a shared/ folder keeps it: the group folder takes a tree
// key of its own so neither row can hide or collapse the other.
func TestDevelopGroupSharedFolderKeepsLocalSharedFolder(t *testing.T) {
	root := testEditableSceneGroup(t)
	shared := writeGroupShared(t, root)
	local := filepath.Join(root, "course", "shared")
	if err := os.Mkdir(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "own.lua"), []byte("own = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	if g.codeSharedKey != "shared (group)" {
		t.Fatalf("the group folder did not take a unique tree key: %q", g.codeSharedKey)
	}
	if _, ok := findProjectEntry(g.codeProjectEntries, "shared/own.lua"); !ok {
		t.Fatal("the scene's own shared/ folder was displaced")
	}
	group, ok := findProjectEntry(g.codeProjectEntries, "shared (group)/player.lua")
	if !ok || group.Path != filepath.Join(shared, "player.lua") {
		t.Fatalf("the group file is not reachable under its own key: %+v", group)
	}
	g.codeProjectExpanded["shared"] = true
	for _, entry := range g.visibleDevelopProjectEntries() {
		if entry.Relative == "shared (group)/player.lua" {
			t.Fatal("expanding the local folder revealed the group folder's files")
		}
	}
}

// shared/ may be an in-group symlink to another directory of the group. The
// tree has to enter it, label its files by the shared key so they never read
// as local files of the same base name, and save through the logical path.
func TestDevelopGroupSharedFolderFollowsInGroupSymlink(t *testing.T) {
	root := testEditableSceneGroup(t)
	modules := filepath.Join(root, "modules")
	if err := os.Mkdir(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "player.lua"), []byte("function steer_core() return 1 end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(modules, filepath.Join(root, "shared")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	if len(g.codeProjectEntries) == 0 || g.codeProjectEntries[0].Relative != "shared" {
		t.Fatalf("the Shared folder does not lead the tree: %+v", g.codeProjectEntries)
	}
	entry, ok := findProjectEntry(g.codeProjectEntries, "shared/player.lua")
	if !ok {
		t.Fatal("the tree did not enter the symlinked shared/ root")
	}
	if err := g.openCodeDocument(entry.Path); err != nil {
		t.Fatalf("the symlinked shared file did not open: %v", err)
	}
	if document := g.codeDocuments[entry.Path]; document == nil || !document.Shared {
		t.Fatalf("the symlinked shared file opened as a local document: %+v", document)
	}
	if label := g.codeDocumentLabel(entry.Path); label != "shared/player.lua" {
		t.Fatalf("the shared tab label = %q", label)
	}
	g.code.SelectAll()
	g.code.Insert("function steer_core() return 7 end\n")
	if !g.saveAllCode() {
		t.Fatalf("saving through the shared alias failed: %q", g.statusMsg)
	}
	if !bytes.Contains(mustReadFile(t, filepath.Join(modules, "player.lua")), []byte("return 7")) {
		t.Fatal("the edit did not reach the one physical file behind the alias")
	}
	// A local file of the same base name keeps its plain tab label.
	local := filepath.Join(g.model.Dir, "player.lua")
	if err := os.WriteFile(local, []byte("local_player = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.scanDevelopProject()
	if err := g.openCodeDocument(local); err != nil {
		t.Fatal(err)
	}
	if label := g.codeDocumentLabel(local); label != "player.lua" {
		t.Fatalf("the local tab label = %q", label)
	}
}

func TestDevelopSharedDocumentIsDirtyOverlayAndSavesOnce(t *testing.T) {
	root := testEditableSceneGroup(t)
	shared := writeGroupShared(t, root)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	player := filepath.Join(shared, "player.lua")
	if err := g.openCodeDocument(player); err != nil {
		t.Fatal(err)
	}
	document := g.codeDocuments[player]
	if document == nil || !document.Shared || document.Relative != "../shared/player.lua" {
		t.Fatalf("the shared document was not opened as shared: %+v", document)
	}
	if !g.codeProjectExpanded["shared"] {
		t.Fatal("opening a shared file did not reveal it in the tree")
	}
	g.code.SelectAll()
	g.code.Insert("require(\"shared.physics.gravity\")\nfunction steer_core() return gravity_core() + 41 end\n")

	overlay := g.projectSourceOverlay()
	if overlay[player] == "" || !strings.Contains(overlay[player], "41") {
		t.Fatalf("the dirty shared buffer is not in the overlay: %v", overlay)
	}
	if _, ok := overlay["../shared/player.lua"]; ok {
		t.Fatal("the overlay keyed the shared document by its display name")
	}
	analysis := g.sceneEditor.CheckProject(build.Service{UseProjectRenderer: true}, overlay)
	if len(analysis.Diagnostics) != 0 {
		t.Fatalf("live diagnostics rejected the unsaved shared edit: %+v", analysis.Diagnostics)
	}
	// An unsaved syntax error inside the shared file is reported live.
	g.code.SelectAll()
	g.code.Insert("function steer_core( end\n")
	broken := g.sceneEditor.CheckProject(build.Service{UseProjectRenderer: true}, g.projectSourceOverlay())
	if len(broken.Diagnostics) == 0 || !strings.Contains(broken.Diagnostics[0].Source, "shared/player.lua") {
		t.Fatalf("the unsaved shared file is invisible to diagnostics: %+v", broken.Diagnostics)
	}

	g.code.SelectAll()
	g.code.Insert("require(\"shared.physics.gravity\")\nfunction steer_core() return gravity_core() + 41 end\n")
	if !g.saveAllCode() {
		t.Fatalf("saving the shared document failed: %q", g.statusMsg)
	}
	if !bytes.Contains(mustReadFile(t, player), []byte("+ 41")) {
		t.Fatal("the shared edit did not reach the one physical file")
	}
	if g.codeDocuments[player].Editor.Dirty() {
		t.Fatal("the shared document stayed dirty after saving")
	}
}

func TestSceneSwitchSavesSharedEditOnce(t *testing.T) {
	root := testEditableSceneGroup(t)
	shared := writeGroupShared(t, root)
	w := openSceneGroupWindow(t, root)
	player := filepath.Join(shared, "player.lua")
	if err := w.openCodeDocument(player); err != nil {
		t.Fatal(err)
	}
	w.code.SelectAll()
	w.code.Insert("function steer_core() return 7 end\n")
	w.sceneMenu.request = "title"
	w.activateScene(w.takeSceneRequest())
	if w.sceneEditor.Name != "title" {
		t.Fatalf("the switch was refused: %v", w.statusMsg)
	}
	if !bytes.Contains(mustReadFile(t, player), []byte("return 7")) {
		t.Fatal("the shared edit was not saved before switching scenes")
	}
	// The other scene edits the very same file, with the edit already in it.
	if err := w.openCodeDocument(player); err != nil {
		t.Fatal(err)
	}
	document := w.codeDocuments[player]
	if document == nil || !strings.Contains(document.Editor.Text(), "return 7") {
		t.Fatalf("the shared edit did not survive the scene switch: %+v", document)
	}
}

func TestDevelopRefusesPathsOutsideSceneAndSharedRoot(t *testing.T) {
	root := testEditableSceneGroup(t)
	shared := writeGroupShared(t, root)
	g, err := newGame(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.closeNativePerformance)
	refused := []string{
		filepath.Join(root, "opening", "game.lua"),              // a sibling scene
		filepath.Join(shared, "..", "opening", "game.lua"),      // traversal out of shared/
		filepath.Join(shared, "notes.md"),                       // not Lua
		filepath.Join(shared, "missing.lua"),                    // no such shared file
		filepath.Join(filepath.Dir(root), "elsewhere", "x.lua"), // an arbitrary parent path
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.lua"), []byte("secret = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(shared, "secret.lua")
	if err := os.Symlink(filepath.Join(outside, "secret.lua"), link); err == nil {
		refused = append(refused, link)
	}
	for _, path := range refused {
		if err := g.openCodeDocument(path); err == nil {
			t.Fatalf("Develop opened %q", path)
		}
		if _, ok := g.codeDocuments[filepath.Clean(path)]; ok {
			t.Fatalf("a refused path still produced a tab: %q", path)
		}
	}
	// A standalone project reaches nothing of the group either.
	standalone, err := newGame(filepath.Join(root, "course"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(standalone.closeNativePerformance)
	if err := standalone.openCodeDocument(filepath.Join(shared, "player.lua")); err == nil {
		t.Fatal("a standalone project opened a group-shared file")
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
