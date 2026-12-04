package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/assetsync"
)

// testSceneGroup writes a manifest whose children are the same starter the
// editor generates, so a fixture scene and an added scene are comparable.
func testSceneGroup(t *testing.T, capacity int, names ...string) string {
	t.Helper()
	root := t.TempDir()
	manifest := sceneManifest{}
	for _, name := range names {
		if err := writeSceneStarter(filepath.Join(root, name), name, capacity); err != nil {
			t.Fatal(err)
		}
		manifest.Scenes = append(manifest.Scenes, sceneProject{Name: name, Path: name})
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, sceneManifestFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func sceneNames(t *testing.T, root string) []string {
	t.Helper()
	_, manifest, _, err := readSceneManifest(mustCanonicalGroup(t, root))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(manifest.Scenes))
	for i, scene := range manifest.Scenes {
		names[i] = scene.Name
	}
	return names
}

func mustCanonicalGroup(t *testing.T, root string) string {
	t.Helper()
	canonical, err := canonicalSceneGroup(root)
	if err != nil {
		t.Fatal(err)
	}
	return canonical
}

// openedScene records what a mutation handed its opener, which is the scene
// the editor would display next.
func openedScene(seen *string) SceneOpener {
	return func(_, scene string) error {
		*seen = scene
		return nil
	}
}

// failingOpener stands in for a destination the editor cannot open.
func failingOpener(_, scene string) error {
	return fmt.Errorf("broken scene %q", scene)
}

func TestAddSceneAppendsACompatibleStarter(t *testing.T) {
	root := testSceneGroup(t, 512, "title", "world1")
	opened := ""
	edit, err := AddScene(root, "cave", openedScene(&opened))
	if err != nil {
		t.Fatal(err)
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title,world1,cave" {
		t.Fatalf("the new scene did not append to the manifest order: %v", got)
	}
	if edit.Open != "cave" || edit.Boot != "title" || edit.BootChanged {
		t.Fatalf("adding a scene changed where the cartridge boots: %+v", edit)
	}
	if opened != "cave" {
		t.Fatalf("the mutation opened %q instead of the new scene", opened)
	}
	project, err := assetsync.LoadProject(edit.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if project.Renderer != "mode0" || project.FrameClock != "display" || project.MapEditCapacity != 512 {
		t.Fatalf("the starter does not match the boot project: %+v", project)
	}
	sheet, err := assetsync.LoadSpritesheet(edit.Dir)
	if err != nil || sheet.Width != 16 || sheet.Height != 16 {
		t.Fatalf("starter sheet: %+v, %v", sheet, err)
	}
	mapData, err := assetsync.LoadMap(edit.Dir)
	if err != nil || mapData.Width != 256 || mapData.Height != 128 {
		t.Fatalf("starter map: %+v, %v", mapData, err)
	}
	if len(mapData.Cells) <= assetsync.MapStreamingThresholdCells {
		t.Fatalf("the starter map is not streamed: %d cells", len(mapData.Cells))
	}
	authored := 0
	for _, cell := range mapData.Cells {
		if cell != 0 {
			authored++
		}
	}
	if authored == 0 {
		t.Fatal("the starter map plane is empty, so nothing is visible in the preview")
	}
	// The editor opens the new scene exactly as it opens any other, and the
	// same analysis the Develop workspace runs must accept it.
	scene, err := OpenSceneEditorProject(root, "cave")
	if err != nil {
		t.Fatal(err)
	}
	analysis := scene.CheckProject(Service{UseProjectRenderer: true}, nil)
	if !analysis.RendererReady || len(analysis.Diagnostics) != 0 {
		t.Fatalf("the generated scene does not compile as a scene bank: %+v", analysis.Diagnostics)
	}
}

func TestAddSceneRefusesUnsafeNames(t *testing.T) {
	root := testSceneGroup(t, 0, "title")
	if err := os.Mkdir(filepath.Join(root, "occupied"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "title", "shared", "Shared", "SHARED", "../escape", "a/b", "sub dir", "-leading", strings.Repeat("x", MaxSceneNameLength+1)} {
		if _, err := AddScene(root, name, nil); err == nil {
			t.Fatalf("the group accepted the scene name %q", name)
		}
	}
	if _, err := AddScene(root, "occupied", nil); err == nil {
		t.Fatal("an existing directory was reused for a new scene")
	}
	if entries, err := os.ReadDir(filepath.Join(root, "occupied")); err != nil || len(entries) != 0 {
		t.Fatalf("the refused add wrote into an existing directory: %v, %v", entries, err)
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title" {
		t.Fatalf("a refused add changed the manifest: %v", got)
	}
}

// removeScene drops a member whose folder is the group child of the same name,
// which is how the fixtures are laid out.
func removeScene(root, name string, open SceneOpener) (*SceneEdit, error) {
	return RemoveScene(root, name, filepath.Join(root, name), open)
}

func TestRemoveSceneKeepsFilesAndPicksASurvivor(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1", "cave")
	opened := ""
	edit, err := removeScene(root, "world1", openedScene(&opened))
	if err != nil {
		t.Fatal(err)
	}
	if opened != "cave" {
		t.Fatalf("the mutation opened %q instead of the survivor", opened)
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title,cave" {
		t.Fatalf("removal reordered the survivors: %v", got)
	}
	if edit.Open != "cave" || edit.Boot != "title" || edit.BootChanged {
		t.Fatalf("removing a middle scene changed the boot scene: %+v", edit)
	}
	if _, err := os.Stat(filepath.Join(root, "world1", GameFileName)); err != nil {
		t.Fatalf("the removed scene's source was deleted: %v", err)
	}
	boot, err := removeScene(root, "title", nil)
	if err != nil {
		t.Fatal(err)
	}
	if boot.Open != "cave" || boot.Boot != "cave" || !boot.BootChanged {
		t.Fatalf("removing the boot scene did not report the new one: %+v", boot)
	}
	if _, err := removeScene(root, "cave", nil); err == nil {
		t.Fatal("the last scene of the group was removed")
	}
	if _, err := removeScene(root, "world1", nil); err == nil {
		t.Fatal("a scene that is no longer a member was removed again")
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "cave" {
		t.Fatalf("a refused removal changed the manifest: %v", got)
	}
}

func TestRemoveSceneRetargetsTheEditorScene(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1")
	data := []byte(`{"scenes":[{"name":"title","path":"title"},{"name":"world1","path":"world1"}],"editorScene":"world1"}`)
	if err := os.WriteFile(filepath.Join(root, sceneManifestFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := removeScene(root, "world1", nil); err != nil {
		t.Fatal(err)
	}
	_, manifest, _, err := readSceneManifest(mustCanonicalGroup(t, root))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.EditorScene != "title" {
		t.Fatalf("the manifest still points the editor at a removed scene: %q", manifest.EditorScene)
	}
}

// TestSceneEditsRollBackWhenTheDestinationCannotOpen is the lifecycle the
// editor depends on: an opener that fails undoes the whole mutation, with the
// lock still held, before anything else can read the group.
func TestSceneEditsRollBackWhenTheDestinationCannotOpen(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1")
	before, err := os.ReadFile(filepath.Join(root, sceneManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddScene(root, "cave", failingOpener); err == nil {
		t.Fatal("an unopenable new scene stayed in the group")
	} else if !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("the failure does not say what happened to the group: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(root, sceneManifestFile))
	if err != nil || string(after) != string(before) {
		t.Fatalf("rollback did not restore the manifest: %q", after)
	}
	if _, err := os.Stat(filepath.Join(root, "cave")); !os.IsNotExist(err) {
		t.Fatalf("rollback kept the generated scene folder: %v", err)
	}
	if _, err := removeScene(root, "world1", failingOpener); err == nil {
		t.Fatal("a removal whose survivor cannot open was kept")
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title,world1" {
		t.Fatalf("rollback did not restore the removed membership: %v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "world1", GameFileName)); err != nil {
		t.Fatalf("the rolled back scene lost its files: %v", err)
	}
	// A rollback that cannot restore the manifest reports both failures, and
	// keeps the folder the group still declares.
	stale := []byte(`{"scenes":[{"name":"title","path":"title"},{"name":"world1","path":"world1"}]} `)
	_, err = AddScene(root, "cave", func(groupDir, scene string) error {
		if err := os.WriteFile(filepath.Join(groupDir, sceneManifestFile), stale, 0o644); err != nil {
			t.Fatal(err)
		}
		return errors.New("cannot open")
	})
	if err == nil || !strings.Contains(err.Error(), "cannot open") || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("a failed rollback did not combine both failures: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "cave", GameFileName)); statErr != nil {
		t.Fatalf("the folder a declaring manifest still names was deleted: %v", statErr)
	}
}

// TestSceneEditsRefuseAConcurrentlyChangedManifest covers the writer the lock
// cannot stop: an external tool that holds no group lock at all. Every
// replacement compares the bytes it planned against first, so such a write is
// reported instead of being discarded.
func TestSceneEditsRefuseAConcurrentlyChangedManifest(t *testing.T) {
	root := mustCanonicalGroup(t, testSceneGroup(t, 0, "title", "world1"))
	previous, _, mode, err := readSceneManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	external := []byte(`{"scenes":[{"name":"title","path":"title"}]}` + "\n")
	if err := os.WriteFile(filepath.Join(root, sceneManifestFile), external, 0o644); err != nil {
		t.Fatal(err)
	}
	err = replaceSceneManifest(root, previous, []byte(`{"scenes":[]}`), mode)
	if err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("a manifest written behind the mutation's back was replaced: %v", err)
	}
	if string(mustRead(t, filepath.Join(root, sceneManifestFile))) != string(external) {
		t.Fatal("the refused replacement still wrote the manifest")
	}
}

// TestSceneEditsPreserveTheManifestFileMode keeps a group whose manifest is
// read-only for the group or world exactly as permissive as it was.
func TestSceneEditsPreserveTheManifestFileMode(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1")
	path := filepath.Join(root, sceneManifestFile)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	// Windows reports a platform-normalized mode for a chmod(0600), so the
	// guarantee is that the mutation preserves whatever the file already had.
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := removeScene(root, "world1", nil); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode().Perm() != before.Mode().Perm() {
		t.Fatalf("the mutation changed the manifest's mode from %v to %v",
			before.Mode().Perm(), after.Mode().Perm())
	}
}

// TestSceneEditsRefuseANonRegularManifest covers a scenes.json that is a
// symlink: replacing it would write through to whatever it names.
func TestSceneEditsRefuseANonRegularManifest(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1")
	path := filepath.Join(root, sceneManifestFile)
	elsewhere := filepath.Join(t.TempDir(), sceneManifestFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(elsewhere, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := removeScene(root, "world1", nil); err == nil {
		t.Fatal("a symlinked scenes.json was replaced")
	}
	if _, err := AddScene(root, "cave", nil); err == nil {
		t.Fatal("a symlinked scenes.json was replaced by an add")
	}
	if _, err := os.Stat(filepath.Join(root, "cave")); !os.IsNotExist(err) {
		t.Fatalf("the refused add left a scene folder behind: %v", err)
	}
	if string(mustRead(t, elsewhere)) != string(data) {
		t.Fatal("the mutation wrote through the symlink")
	}
}

// TestSceneEditsRefuseALockedGroup proves the lock spans the whole mutation:
// a second editor cannot interleave with one that is still open.
func TestSceneEditsRefuseALockedGroup(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1")
	canonical := mustCanonicalGroup(t, root)
	contended := make(chan error, 1)
	_, err := AddScene(root, "cave", func(_, _ string) error {
		// The opener runs inside the transaction; the group must be held.
		if file, err := lockSceneGroup(canonical); err == nil {
			_ = file.Close()
			contended <- errors.New("the group was unlocked while a mutation was open")
			return nil
		}
		_, err := removeScene(root, "world1", nil)
		contended <- err
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-contended; err == nil || !strings.Contains(err.Error(), "another process") {
		t.Fatalf("a concurrent mutation was not refused: %v", err)
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title,world1,cave" {
		t.Fatalf("the contended mutation changed the group: %v", got)
	}
	// Releasing the lock at the end of the mutation leaves the group editable.
	if _, err := removeScene(root, "world1", nil); err != nil {
		t.Fatalf("the group stayed locked after the mutation: %v", err)
	}
}

// TestAddSceneRefusesAnInterveningDirectory covers the directory an external
// tool creates after the group was read: the reservation, not a later rename,
// has to lose that race.
func TestAddSceneRefusesAnInterveningDirectory(t *testing.T) {
	root := testSceneGroup(t, 0, "title")
	intervening := filepath.Join(root, "cave")
	if err := os.Mkdir(intervening, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(intervening, "notes.txt")
	if err := os.WriteFile(keep, []byte("authored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AddScene(root, "cave", nil); err == nil {
		t.Fatal("an existing directory was adopted as a new scene")
	} else if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("the refusal does not name the cause: %v", err)
	}
	if string(mustRead(t, keep)) != "authored" {
		t.Fatal("the refused add wrote into a directory it did not create")
	}
	if entries, err := os.ReadDir(intervening); err != nil || len(entries) != 1 {
		t.Fatalf("the refused add added files to an existing directory: %v, %v", entries, err)
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title" {
		t.Fatalf("the refused add was published: %v", got)
	}
}

// TestSceneEditCleanupSparesAReplacedDirectory keeps a rollback from deleting
// a directory that is no longer the one the add created.
func TestSceneEditCleanupSparesAReplacedDirectory(t *testing.T) {
	root := testSceneGroup(t, 0, "title")
	_, err := AddScene(root, "cave", func(groupDir, _ string) error {
		target := filepath.Join(groupDir, "cave")
		if err := os.RemoveAll(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "theirs.txt"), []byte("theirs"), 0o644); err != nil {
			t.Fatal(err)
		}
		return errors.New("cannot open")
	})
	if err == nil || !strings.Contains(err.Error(), "no longer the folder this edit created") {
		t.Fatalf("the cleanup did not report what it refused to delete: %v", err)
	}
	if string(mustRead(t, filepath.Join(root, "cave", "theirs.txt"))) != "theirs" {
		t.Fatal("the rollback deleted a directory it did not create")
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title" {
		t.Fatalf("the manifest was not rolled back: %v", got)
	}
}

// TestRemoveSceneRefusesARetargetedEntry covers a manifest entry rebound to
// another folder while the editor had the scene open.
func TestRemoveSceneRefusesARetargetedEntry(t *testing.T) {
	root := testSceneGroup(t, 0, "title", "world1")
	open := filepath.Join(root, "world1")
	if err := writeSceneStarter(filepath.Join(root, "elsewhere"), "world1", 0); err != nil {
		t.Fatal(err)
	}
	rebound := []byte(`{"scenes":[{"name":"title","path":"title"},{"name":"world1","path":"elsewhere"}]}`)
	if err := os.WriteFile(filepath.Join(root, sceneManifestFile), rebound, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveScene(root, "world1", open, nil); err == nil {
		t.Fatal("a rebound membership was removed under the open scene's name")
	} else if !strings.Contains(err.Error(), "not the folder you have open") {
		t.Fatalf("the refusal does not explain the mismatch: %v", err)
	}
	if got := sceneNames(t, root); strings.Join(got, ",") != "title,world1" {
		t.Fatalf("the refused removal changed the manifest: %v", got)
	}
	// The entry as it now stands can still be removed by its actual folder.
	if _, err := RemoveScene(root, "world1", filepath.Join(root, "elsewhere"), nil); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
