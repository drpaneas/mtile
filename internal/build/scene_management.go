package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/drpaneas/mtile/internal/assetsync"
)

// Scene group membership is editable from the editor. A mutation is one
// transaction held under the group's OS advisory lock, from reading scenes.json
// to opening the destination: the manifest is read, the child project is staged
// in a temporary directory and copied into a folder this mutation created
// itself, scenes.json is replaced only if it still holds the exact bytes the
// mutation was planned against, and the caller's opener runs before the lock is
// released. The lock only serializes cooperating membership mutations; readers
// that do not take it - the CLI build among them - never see a torn manifest,
// because each replacement is atomic, but they can observe a committed
// manifest whose mutation is later rolled back by a destination that failed to
// open.
const (
	sceneManifestFile = "scenes.json"
	// sceneSharedDirectory mirrors sourcebundle's group-shared module root. A
	// scene may not take that name: its directory would shadow shared.*.
	sceneSharedDirectory = "shared"
	// MaxSceneNameLength bounds a name typed in the editor's scene popup.
	MaxSceneNameLength = 48
	// Give the starter enough retained map cells to allow mset in scene Lua.
	// Smaller, read-only maps can share the streamed cache too.
	sceneStarterSheetPixels = 16
	sceneStarterMapWidth    = 256
	sceneStarterMapHeight   = 128
	sceneStarterTileID      = 1
	sceneStarterFloorRow    = 12
	sceneStarterFloorCols   = 30
)

// SceneOpener opens the scene an edit designates. It runs inside the mutation,
// while the group lock is still held, so what it opens is exactly what was just
// committed; returning an error rolls the whole mutation back before any other
// process can read the group. The caller publishes its result only after the
// mutation returns successfully.
type SceneOpener func(groupDir, scene string) error

// SceneEdit describes a committed scenes.json mutation.
type SceneEdit struct {
	GroupDir string
	// Name is the scene that was added or removed; Open is the scene the
	// editor should display next, and Boot is the scene the cartridge starts
	// in after the edit. BootChanged reports that Boot is a new one.
	Name        string
	Open        string
	Boot        string
	BootChanged bool
	// Dir is the directory the edit created, empty for a removal. A removal
	// never touches the child's files: only its manifest entry goes away.
	Dir string
	// created identifies the directory this edit made, so a cleanup can refuse
	// to delete a different directory that has since taken the same path.
	created   os.FileInfo
	mode      os.FileMode
	previous  []byte
	committed []byte
}

// rollback restores the manifest this edit replaced and deletes the scene it
// generated. It runs with the group lock held. Nothing authored is removed, so
// a rolled back removal returns the scene to the group with its files intact,
// and a manifest that could not be restored keeps the generated folder: the
// group still declares it.
func (edit *SceneEdit) rollback() error {
	if edit == nil {
		return nil
	}
	if err := replaceSceneManifest(edit.GroupDir, edit.committed, edit.previous, edit.mode); err != nil {
		return err
	}
	return edit.discard()
}

// discard deletes the folder this edit created, and only that folder: if the
// path no longer names the directory the mutation made, it is left alone and
// reported rather than deleted out from under whoever now owns it.
func (edit *SceneEdit) discard() error {
	if edit == nil || edit.Dir == "" {
		return nil
	}
	info, err := os.Lstat(edit.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("clean up %s: %w", edit.Dir, err)
	}
	if !os.SameFile(info, edit.created) {
		return fmt.Errorf("left %s in place: it is no longer the folder this edit created", edit.Dir)
	}
	if err := os.RemoveAll(edit.Dir); err != nil {
		return fmt.Errorf("clean up %s: %w", edit.Dir, err)
	}
	return nil
}

// ValidateSceneName accepts the names that are safe as both a child directory
// of the group and a Lua scene("name") literal: no separators, no dot
// segments, and not the group's reserved shared module directory. That
// directory is reserved without regard to case: on the case-insensitive
// filesystems macOS and Windows ship by default, a scene called Shared would
// take the same folder as shared.
func ValidateSceneName(name string) error {
	switch {
	case name == "":
		return errors.New("type a name for the new scene")
	case len(name) > MaxSceneNameLength:
		return fmt.Errorf("scene names are at most %d characters", MaxSceneNameLength)
	case strings.EqualFold(name, sceneSharedDirectory):
		return fmt.Errorf("%q is the scene group's shared module directory", sceneSharedDirectory)
	}
	for index, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case index > 0 && (r == '-' || r == '_'):
		default:
			return errors.New("use letters, digits, - and _: a scene name is also its folder name")
		}
	}
	return nil
}

// AddScene generates a fresh scene project in the group and appends it to the
// manifest. Existing entries keep their order, so the boot scene and every
// build snapshot that reads the manifest order are unaffected. open is called
// with the group still locked and decides whether the edit survives.
func AddScene(groupDir, name string, open SceneOpener) (*SceneEdit, error) {
	if err := ValidateSceneName(name); err != nil {
		return nil, err
	}
	return mutateSceneGroup(groupDir, open, func(root string, manifest sceneManifest) (*SceneEdit, sceneManifest, error) {
		for _, scene := range manifest.Scenes {
			if scene.Name == name || filepath.Clean(filepath.FromSlash(scene.Path)) == name {
				return nil, manifest, fmt.Errorf("the scene group already has a scene named %q", name)
			}
		}
		capacity, err := bootMapEditCapacity(root, manifest)
		if err != nil {
			return nil, manifest, err
		}
		edit, err := reserveSceneDirectory(root, name)
		if err != nil {
			return nil, manifest, err
		}
		if err := fillSceneDirectory(root, edit.Dir, name, capacity); err != nil {
			return edit, manifest, err
		}
		next := manifest
		next.Scenes = append(slices.Clone(manifest.Scenes), sceneProject{Name: name, Path: name})
		edit.Name, edit.Open, edit.Boot = name, name, next.Scenes[0].Name
		return edit, next, nil
	})
}

// RemoveScene drops a scene from the manifest and reports which surviving
// scene to open. projectDir is the child the editor has open; the removal is
// refused unless the manifest still points the named scene at exactly that
// folder, so an entry rebound in the meantime cannot have a membership the
// user never saw dropped under its old name.
//
// The child project stays on disk: only group membership is removed, and its
// files remain for manual reuse. A later AddScene will not adopt them - it
// refuses any name whose folder already exists.
func RemoveScene(groupDir, name, projectDir string, open SceneOpener) (*SceneEdit, error) {
	return mutateSceneGroup(groupDir, open, func(root string, manifest sceneManifest) (*SceneEdit, sceneManifest, error) {
		index := slices.IndexFunc(manifest.Scenes, func(scene sceneProject) bool { return scene.Name == name })
		if index < 0 {
			return nil, manifest, fmt.Errorf("no scene named %q in %s", name, sceneManifestFile)
		}
		if len(manifest.Scenes) == 1 {
			return nil, manifest, errors.New("a scene group needs at least one scene; this is the last one")
		}
		if err := verifySceneTarget(root, manifest.Scenes[index], projectDir); err != nil {
			return nil, manifest, err
		}
		next := manifest
		next.Scenes = slices.Delete(slices.Clone(manifest.Scenes), index, index+1)
		// Keep the user at the same place in the surviving order: the scene that
		// moved into the removed slot, or the new last one.
		survivor := next.Scenes[min(index, len(next.Scenes)-1)].Name
		if next.EditorScene == name {
			next.EditorScene = survivor
		}
		return &SceneEdit{Name: name, Open: survivor, Boot: next.Scenes[0].Name, BootChanged: index == 0}, next, nil
	})
}

// mutateSceneGroup runs one membership change as a transaction. The group's
// advisory lock is taken first and released last, so reading the manifest,
// staging the change, the compare-and-replace commit and the caller's open all
// see the same group with respect to other mutations: another mutation either
// waits for its own lock or is told the group is busy. Plain readers such as
// the CLI build do not take the lock and are not held off; they read whichever
// manifest is committed at that moment.
func mutateSceneGroup(groupDir string, open SceneOpener,
	plan func(root string, manifest sceneManifest) (*SceneEdit, sceneManifest, error),
) (*SceneEdit, error) {
	root, err := canonicalSceneGroup(groupDir)
	if err != nil {
		return nil, unchangedSceneGroup(err)
	}
	lock, err := lockSceneGroup(root)
	if err != nil {
		return nil, unchangedSceneGroup(err)
	}
	defer func() { _ = lock.Close() }()
	previous, manifest, mode, err := readSceneManifest(root)
	if err != nil {
		return nil, unchangedSceneGroup(err)
	}
	edit, next, err := plan(root, manifest)
	if err != nil {
		return nil, withCleanup(unchangedSceneGroup(err), edit.discard())
	}
	edit.GroupDir, edit.mode, edit.previous = root, mode, previous
	committed, err := commitSceneManifest(root, previous, next, mode)
	if err != nil {
		return nil, withCleanup(unchangedSceneGroup(err), edit.discard())
	}
	edit.committed = committed
	if open == nil {
		return edit, nil
	}
	if err := open(root, edit.Open); err != nil {
		if undo := edit.rollback(); undo != nil {
			return nil, fmt.Errorf("could not open scene %q: %w; rolling the scene group back also failed: %w",
				edit.Open, err, undo)
		}
		return nil, fmt.Errorf("could not open scene %q; the scene group was rolled back: %w", edit.Open, err)
	}
	return edit, nil
}

// unchangedSceneGroup marks the failures that gave up before the manifest was
// replaced, so the editor can say so without tracking where they happened. It
// speaks for the manifest only: a folder this mutation had already created may
// still have failed to be cleaned up, which withCleanup reports separately.
func unchangedSceneGroup(err error) error {
	return fmt.Errorf("%w; the scene manifest is unchanged", err)
}

func withCleanup(err, cleanup error) error {
	if cleanup == nil {
		return err
	}
	return fmt.Errorf("%w; cleaning up the new scene folder also failed: %w", err, cleanup)
}

// reserveSceneDirectory claims the scene's folder with a single exclusive
// mkdir. That is the whole existence check: an os.Lstat followed by a rename
// would happily replace an empty directory another tool created in between,
// and a rename over a directory is not even portable.
func reserveSceneDirectory(root, name string) (*SceneEdit, error) {
	target := filepath.Join(root, name)
	if err := os.Mkdir(target, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("%q already exists in the scene group folder", name)
		}
		return nil, fmt.Errorf("create scene folder: %w", err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		return nil, fmt.Errorf("create scene folder: %w", withCleanup(err, os.Remove(target)))
	}
	return &SceneEdit{Dir: target, created: info}, nil
}

// fillSceneDirectory writes the starter into a staging directory and copies it
// into the reserved folder. os.CopyFS never replaces an existing file, so a
// folder that is not the empty one just reserved stops the add instead of
// being written over.
func fillSceneDirectory(root, target, name string, capacity int) error {
	stage, err := os.MkdirTemp(root, ".mtile-scene-*")
	if err != nil {
		return fmt.Errorf("create scene staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }()
	source := filepath.Join(stage, name)
	if err := writeSceneStarter(source, name, capacity); err != nil {
		return err
	}
	if err := os.CopyFS(target, os.DirFS(source)); err != nil {
		return fmt.Errorf("write scene folder: %w", err)
	}
	return nil
}

// verifySceneTarget refuses to drop an entry that no longer describes the
// project the editor has open.
func verifySceneTarget(root string, scene sceneProject, projectDir string) error {
	if projectDir == "" {
		return fmt.Errorf("removing scene %q requires the folder the editor has open", scene.Name)
	}
	declared, err := resolveSceneDirectory(root, scene)
	if err != nil {
		return fmt.Errorf("scene %q: %w", scene.Name, err)
	}
	open, err := filepath.EvalSymlinks(projectDir)
	if err != nil {
		return fmt.Errorf("scene %q: %w", scene.Name, err)
	}
	if declared != open {
		return fmt.Errorf("scene %q now points at %s, not the folder you have open; reopen the scene group and try again",
			scene.Name, declared)
	}
	return nil
}

func canonicalSceneGroup(groupDir string) (string, error) {
	root, err := filepath.Abs(groupDir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(root)
}

// readSceneManifest reads a canonical group's manifest and the file mode a
// replacement has to keep. The manifest must be an ordinary file: replacing a
// symlink or a device with a regular file would redirect the write somewhere
// else or destroy what it named.
func readSceneManifest(root string) ([]byte, sceneManifest, os.FileMode, error) {
	path := filepath.Join(root, sceneManifestFile)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, sceneManifest{}, 0, fmt.Errorf("read %s: %w", sceneManifestFile, err)
	}
	if !info.Mode().IsRegular() {
		return nil, sceneManifest{}, 0, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, sceneManifest{}, 0, fmt.Errorf("read %s: %w", sceneManifestFile, err)
	}
	manifest, err := parseScenes(data)
	if err != nil {
		return nil, sceneManifest{}, 0, err
	}
	return data, manifest, info.Mode().Perm(), nil
}

func commitSceneManifest(root string, previous []byte, next sceneManifest, mode os.FileMode) ([]byte, error) {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if _, err := parseScenes(data); err != nil {
		return nil, err
	}
	if err := replaceSceneManifest(root, previous, data, mode); err != nil {
		return nil, err
	}
	return data, nil
}

// replaceSceneManifest is a compare-and-replace: it refuses to overwrite a
// manifest that changed since it was read, rather than discarding whatever an
// external tool - which holds no scene group lock - wrote in the meantime.
func replaceSceneManifest(root string, expected, data []byte, mode os.FileMode) error {
	path := filepath.Join(root, sceneManifestFile)
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", sceneManifestFile, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", sceneManifestFile, err)
	}
	if !bytes.Equal(current, expected) {
		return fmt.Errorf("%s changed on disk; reopen the scene group and try again", sceneManifestFile)
	}
	return atomicWrite(path, data, mode)
}

// bootMapEditCapacity reads the overlay capacity of the group's boot scene. A
// group build requires every scene to agree on it.
func bootMapEditCapacity(root string, manifest sceneManifest) (int, error) {
	dir, err := resolveSceneDirectory(root, manifest.Scenes[0])
	if err != nil {
		return 0, fmt.Errorf("scene %q: %w", manifest.Scenes[0].Name, err)
	}
	project, err := assetsync.LoadProject(dir)
	if err != nil {
		return 0, fmt.Errorf("scene %q: %w", manifest.Scenes[0].Name, err)
	}
	return project.MapEditCapacity, nil
}

// writeSceneStarter authors the smallest project a Mode 0 scene bank accepts:
// the display clock, an immutable 16x16 sheet, a streamed map with one
// authored plane, and a draw that only clears and blits the map. It links no
// audio, no tile links and no watches, so it compiles in any group.
func writeSceneStarter(dir, name string, capacity int) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := assetsync.SaveProject(dir, assetsync.Project{
		ActivePalette:   assetsync.CanonicalPaletteName,
		Renderer:        "mode0",
		FrameClock:      "display",
		MapEditCapacity: capacity,
	}); err != nil {
		return fmt.Errorf("write project.json: %w", err)
	}
	if err := assetsync.SaveSpritesheet(dir, &assetsync.Spritesheet{
		Width: sceneStarterSheetPixels, Height: sceneStarterSheetPixels,
		Sprites: []assetsync.SpriteRecord{sceneStarterSprite()},
	}); err != nil {
		return fmt.Errorf("write spritesheet: %w", err)
	}
	if err := assetsync.SaveMap(dir, &assetsync.Map{
		Width: sceneStarterMapWidth, Height: sceneStarterMapHeight, Cells: sceneStarterCells(),
	}); err != nil {
		return fmt.Errorf("write map: %w", err)
	}
	source := fmt.Sprintf(sceneStarterGame, name, name)
	if err := os.WriteFile(filepath.Join(dir, GameFileName), []byte(source), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", GameFileName, err)
	}
	return nil
}

// sceneStarterSprite fills sheet cell 1 so the authored map row is visible.
// Cell 0 stays blank and keeps showing the backdrop color.
func sceneStarterSprite() assetsync.SpriteRecord {
	pixels := make([][]int, 8)
	for row := range pixels {
		pixels[row] = make([]int, 8)
		for col := range pixels[row] {
			pixels[row][col] = 7
		}
	}
	return assetsync.SpriteRecord{ID: sceneStarterTileID, X: 8, Y: 0, Width: 8, Height: 8, Pixels: pixels}
}

// sceneStarterCells lays a short floor across the first screen. It makes the
// fresh scene recognizable in the preview and keeps the streamed plane
// nonempty, so the map is retained rather than optimized away.
func sceneStarterCells() []int {
	cells := make([]int, sceneStarterMapWidth*sceneStarterMapHeight)
	for x := range sceneStarterFloorCols {
		cells[sceneStarterFloorRow*sceneStarterMapWidth+x] = sceneStarterTileID
	}
	return cells
}

const sceneStarterGame = `-- Scene %q, created by the mtile editor.
-- Another scene reaches this one with scene("%s"); add that call yourself.
function _init()
end

function _update()
end

function _draw()
  cls(12)
  map(0, 0, 0, 0, 0, 30, 20)
end
`
