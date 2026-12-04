package sourcebundle

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/luaparser"
)

func writeSource(t *testing.T, root, relative, source string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBundleRemapsParserAndSemanticDiagnostics(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/player.lua", "score = (\n")
	writeSource(t, root, "game.lua", `require("player")`+"\n")
	// Resolve parses each unit first, so use a valid graph to inspect mapping.
	writeSource(t, root, "src/player.lua", "score = 1\n")
	bundle, err := Resolve(root, "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	span := bundle.Spans[0]
	parse := &luaparser.Error{Pos: luaparser.Position{Source: bundle.Entry, Line: span.ContentStart, Column: 4}, Message: "broken"}
	remapped := bundle.RemapError(parse)
	var got *luaparser.Error
	if !errors.As(remapped, &got) || got.Pos.Source != "src/player.lua" || got.Pos.Line != 1 || got.Pos.Column != 4 {
		t.Fatalf("parser remap = %#v / %v", got, remapped)
	}
	semantic := bundle.RemapError(errors.New("transpiler: " + bundle.Entry + ":" + strconv.Itoa(span.ContentStart) + ":7: bad value"))
	if !strings.Contains(semantic.Error(), "src/player.lua:1:7") {
		t.Fatalf("semantic remap = %v", semantic)
	}
}

func TestResolveLegacySingleFile(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "game.lua", "score = 0\n")
	bundle, err := Resolve(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Entry != "game.lua" || len(bundle.Files) != 1 || bundle.Files[0] != "game.lua" {
		t.Fatalf("bundle metadata = %#v", bundle)
	}
	if !strings.Contains(bundle.Source, "score = 0") {
		t.Fatalf("bundle source = %q", bundle.Source)
	}
}

func TestOverlaySupportsNewEntryAndModuleWithoutWriting(t *testing.T) {
	root := t.TempDir()
	bundle, err := ResolveWithOverlay(root, "game.lua", map[string]string{
		"game.lua":           "require(\"new_module\")\n",
		"src/new_module.lua": "score = 1\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(bundle.Files, ",") != "src/new_module.lua,game.lua" {
		t.Fatalf("files = %v", bundle.Files)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("overlay wrote files: %v / %v", entries, err)
	}
	if _, err := ResolveWithOverlay(root, "game.lua", map[string]string{"../escape.lua": "", "game.lua": ""}); err == nil {
		t.Fatal("overlay escaped the root")
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "src")); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveWithOverlay(root, "game.lua", map[string]string{"game.lua": "", "src/new.lua": ""}); err == nil {
		t.Fatal("new overlay escaped through a symlink")
	}
	if err := os.Remove(filepath.Join(root, "src")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing"), filepath.Join(root, "src")); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveWithOverlay(root, "game.lua", map[string]string{"game.lua": "", "src/new.lua": ""}); err == nil {
		t.Fatal("new overlay accepted a dangling symlink ancestor")
	}
}

func TestResolveDependenciesDepthFirstOnce(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/shared.lua", "shared = 1\n")
	writeSource(t, root, "src/player.lua", "require(\"shared\")\nplayer = shared + 1\n")
	writeSource(t, root, "game.lua", "require \"player\"\nrequire(\"shared\") -- once\nstart = player\n")
	bundle, err := Resolve(root, "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"src/shared.lua", "src/player.lua", "game.lua"}
	if strings.Join(bundle.Files, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %#v, want %#v", bundle.Files, want)
	}
	if strings.Contains(bundle.Source, "require") {
		t.Fatalf("static require leaked into transpiler source:\n%s", bundle.Source)
	}
	if strings.Count(bundle.Source, "shared = 1") != 1 {
		t.Fatalf("dependency was not deduplicated:\n%s", bundle.Source)
	}
}

func TestResolveWithOverlayUsesOpenDocumentContentsAcrossModules(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "src/player.lua", "player_x = 1\n")
	writeSource(t, root, "game.lua", "require(\"player\")\nscore = 0\n")
	bundle, err := ResolveWithOverlay(root, "game.lua", map[string]string{
		"src/player.lua": "player_x = 2\nplayer_y = 3\n",
		"game.lua":       "require(\"player\")\nscore = 4\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"player_x = 2", "player_y = 3", "score = 4"} {
		if !strings.Contains(bundle.Source, want) {
			t.Fatalf("overlay bundle is missing %q:\n%s", want, bundle.Source)
		}
	}
	if strings.Contains(bundle.Source, "player_x = 1") || strings.Contains(bundle.Source, "score = 0") {
		t.Fatalf("overlay bundle retained disk contents:\n%s", bundle.Source)
	}
}

func TestResolveRejectsMissingAndTraversal(t *testing.T) {
	for _, source := range []string{`require("missing")`, `require("../outside")`} {
		root := t.TempDir()
		writeSource(t, root, "game.lua", source+"\n")
		if _, err := Resolve(root, "game.lua"); err == nil {
			t.Fatalf("Resolve(%q) succeeded", source)
		}
	}
}

func TestResolveRejectsCycle(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "game.lua", `require("a")`+"\n")
	writeSource(t, root, "src/a.lua", `require("b")`+"\n")
	writeSource(t, root, "src/b.lua", `require("a")`+"\n")
	_, err := Resolve(root, "game.lua")
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestResolveRejectsNestedRequire(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "game.lua", "function load()\n  require(\"player\")\nend\n")
	writeSource(t, root, "src/player.lua", "player = 1\n")
	_, err := Resolve(root, "game.lua")
	if err == nil || !strings.Contains(err.Error(), "top-level") {
		t.Fatalf("nested require error = %v", err)
	}
}

// writeSceneGroup lays out a scene group whose manifest declares the given
// child project paths and returns the group root.
func writeSceneGroup(t *testing.T, declared ...string) string {
	t.Helper()
	group := t.TempDir()
	scenes := make([]string, len(declared))
	for i, path := range declared {
		scenes[i] = `{"name":"scene` + strconv.Itoa(i) + `","path":"` + path + `"}`
	}
	writeSource(t, group, "scenes.json", `{"scenes":[`+strings.Join(scenes, ",")+`]}`+"\n")
	return group
}

func TestResolveSharedSceneGroupModule(t *testing.T) {
	group := writeSceneGroup(t, "world1-1", "world1-2")
	writeSource(t, group, "shared/player.lua", "function steer_core(v) return v end\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\nplayer = steer_core(1)\n")
	project := filepath.Join(group, "world1-1")
	bundle, err := Resolve(project, "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"../shared/player.lua", "game.lua"}
	if strings.Join(bundle.Files, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %#v, want %#v", bundle.Files, want)
	}
	if !strings.Contains(bundle.Source, "function steer_core") {
		t.Fatalf("shared module was not bundled:\n%s", bundle.Source)
	}
	// Diagnostics must name the shared file by its real path from the project.
	relative, line, column, ok := bundle.Position(bundle.Spans[0].ContentStart, 10)
	if !ok || relative != "../shared/player.lua" || line != 1 || column != 10 {
		t.Fatalf("position = %q:%d:%d (%v)", relative, line, column, ok)
	}
	// Editing the child keeps working; the shared module is read from disk.
	overlaid, err := ResolveWithOverlay(project, "game.lua", map[string]string{
		"game.lua": "require(\"shared.player\")\nplayer = steer_core(2)\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(overlaid.Source, "steer_core(2)") || !strings.Contains(overlaid.Source, "function steer_core") {
		t.Fatalf("overlay bundle = %q", overlaid.Source)
	}
}

func TestResolveSharedFunctions(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/player.lua", strings.Join([]string{
		"function steer_core(v) return v end",
		"function clamp_core(v) return v end",
		"local function helper(v) return v end",
		"function player.step(v) return v end",
		"function player:method(v) return v end",
	}, "\n")+"\n")
	writeSource(t, group, "world1-1/local.lua", "function local_only(v) return v end\n")
	writeSource(t, group, "world1-1/game.lua",
		"require(\"shared.player\")\nrequire(\"local\")\nplayer = steer_core(1)\n")
	bundle, err := Resolve(filepath.Join(group, "world1-1"), "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"clamp_core", "steer_core"}
	if strings.Join(bundle.SharedFunctions, ",") != strings.Join(want, ",") {
		t.Fatalf("shared functions = %#v, want %#v", bundle.SharedFunctions, want)
	}
}

// A project-local shared/ module resolves before the scene group's one, so it
// must not opt its functions into the shared name set.
func TestResolveSharedFunctionsIgnoresProjectLocalFallback(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/player.lua", "function group_core(v) return v end\n")
	writeSource(t, group, "world1-1/shared/player.lua", "function local_core(v) return v end\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\n")
	bundle, err := Resolve(filepath.Join(group, "world1-1"), "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.SharedFunctions) != 0 {
		t.Fatalf("shared functions = %#v, want none", bundle.SharedFunctions)
	}
}

func TestResolveSharedModuleRequiresDeclaredChild(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/player.lua", "shared_player = 1\n")
	writeSource(t, group, "helpers/game.lua", "require(\"shared.player\")\n")
	_, err := Resolve(filepath.Join(group, "helpers"), "game.lua")
	if err == nil || !strings.Contains(err.Error(), "declared scene") {
		t.Fatalf("undeclared child error = %v", err)
	}
}

func TestResolveSharedModuleNeedsSceneGroup(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "game.lua", "require(\"shared.player\")\n")
	_, err := Resolve(root, "game.lua")
	if err == nil || !strings.Contains(err.Error(), "scene group") {
		t.Fatalf("ordinary project error = %v", err)
	}
}

func TestResolveSharedModulePrefersProjectLocal(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/player.lua", "origin = \"group\"\n")
	writeSource(t, group, "world1-1/shared/player.lua", "origin = \"local\"\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\n")
	bundle, err := Resolve(filepath.Join(group, "world1-1"), "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(bundle.Files, ",") != "shared/player.lua,game.lua" {
		t.Fatalf("files = %#v", bundle.Files)
	}
	if !strings.Contains(bundle.Source, `origin = "local"`) {
		t.Fatalf("project-local module lost to the scene group:\n%s", bundle.Source)
	}
}

func TestResolveSharedModuleRejectsEscapingSymlink(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	outside := t.TempDir()
	writeSource(t, outside, "secret.lua", "secret = 1\n")
	if err := os.MkdirAll(filepath.Join(group, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.lua"), filepath.Join(group, "shared/player.lua")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\n")
	_, err := Resolve(filepath.Join(group, "world1-1"), "game.lua")
	if err == nil || !strings.Contains(err.Error(), "symlink escapes the scene group's shared directory") {
		t.Fatalf("shared symlink error = %v", err)
	}
	if err := os.RemoveAll(filepath.Join(group, "shared")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(group, "shared")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(filepath.Join(group, "world1-1"), "game.lua"); err == nil ||
		!strings.Contains(err.Error(), "escapes its scene group") {
		t.Fatalf("shared directory symlink error = %v", err)
	}
}

// The editor keeps one physical group-shared file open beside a scene, so an
// absolute overlay key inside the validated shared/ root must replace exactly
// that file while keeping its ../shared diagnostic name.
func TestResolveWithOverlayAcceptsGroupSharedAbsoluteKey(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/player.lua", "function steer_core(v) return v end\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\nplayer = steer_core(1)\n")
	project := filepath.Join(group, "world1-1")
	shared, display, err := SharedDocument(project, filepath.Join(group, "shared/player.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if display != "../shared/player.lua" {
		t.Fatalf("shared display name = %q", display)
	}
	bundle, err := ResolveWithOverlay(project, "game.lua", map[string]string{
		shared: "function steer_core(v) return v + 1 end\nunsaved_marker = 1\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bundle.Source, "unsaved_marker") {
		t.Fatalf("the dirty shared buffer was not used:\n%s", bundle.Source)
	}
	if bundle.Files[0] != display || bundle.Spans[0].Relative != display {
		t.Fatalf("files = %#v, spans = %#v", bundle.Files, bundle.Spans)
	}
	if strings.Join(bundle.SharedFunctions, ",") != "steer_core" {
		t.Fatalf("shared functions = %#v", bundle.SharedFunctions)
	}
	// A dirty overlay still wins over the file on disk.
	if strings.Contains(bundle.Source, "return v end") {
		t.Fatalf("the saved shared source leaked into the bundle:\n%s", bundle.Source)
	}
}

func TestResolveWithOverlayRejectsAbsoluteKeysOutsideSharedRoot(t *testing.T) {
	group := writeSceneGroup(t, "world1-1", "world1-2")
	writeSource(t, group, "shared/player.lua", "shared_player = 1\n")
	writeSource(t, group, "world1-1/game.lua", "game = 1\n")
	writeSource(t, group, "world1-2/game.lua", "sibling = 1\n")
	project := filepath.Join(group, "world1-1")
	for _, key := range []string{
		filepath.Join(group, "world1-2/game.lua"),           // a sibling scene
		filepath.Join(group, "scenes.json"),                 // not Lua
		filepath.Join(group, "shared/../world1-2/game.lua"), // traversal out of shared/
		filepath.Join(group, "shared"),                      // the root itself
		filepath.Join(group, "shared/missing.lua"),          // no such shared file
	} {
		if _, err := ResolveWithOverlay(project, "game.lua", map[string]string{key: "x = 1\n"}); err == nil {
			t.Fatalf("absolute overlay key %q was accepted", key)
		}
	}
	// An ordinary project has no shared root at all.
	plain := t.TempDir()
	writeSource(t, plain, "game.lua", "game = 1\n")
	if _, err := ResolveWithOverlay(plain, "game.lua", map[string]string{filepath.Join(plain, "game.lua"): "x = 1\n"}); err == nil {
		t.Fatal("an ordinary project accepted an absolute overlay key")
	}
}

func TestSharedDocumentRejectsSymlinkOutOfSharedRoot(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/player.lua", "shared_player = 1\n")
	writeSource(t, group, "world1-1/game.lua", "game = 1\n")
	outside := t.TempDir()
	writeSource(t, outside, "secret.lua", "secret = 1\n")
	link := filepath.Join(group, "shared/secret.lua")
	if err := os.Symlink(filepath.Join(outside, "secret.lua"), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	project := filepath.Join(group, "world1-1")
	if _, _, err := SharedDocument(project, link); err == nil ||
		!strings.Contains(err.Error(), "symlink escapes the scene group's shared directory") {
		t.Fatalf("shared symlink error = %v", err)
	}
	if _, err := ResolveWithOverlay(project, "game.lua", map[string]string{link: "x = 1\n"}); err == nil {
		t.Fatal("an escaping symlink was accepted as an overlay key")
	}
}

// shared/ may be an in-group symlink to a directory of its own, but never to
// the group root or a declared scene: either alias would hand sibling scene
// files to shared requires and to shared editing.
func TestSharedRootRejectsAliasOntoGroupOrScene(t *testing.T) {
	for name, target := range map[string]string{"group": ".", "scene": "world1-2"} {
		t.Run(name, func(t *testing.T) {
			group := writeSceneGroup(t, "world1-1", "world1-2")
			writeSource(t, group, "world1-1/game.lua", "game = 1\n")
			writeSource(t, group, "world1-2/game.lua", "sibling = 1\n")
			if err := os.Symlink(filepath.Join(group, target), filepath.Join(group, "shared")); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			if _, err := SharedRoot(filepath.Join(group, "world1-1")); err == nil ||
				!strings.Contains(err.Error(), "must not") {
				t.Fatalf("shared alias onto the %s was accepted: %v", name, err)
			}
		})
	}
	// A separate modules/ directory of the same group stays legitimate.
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "modules/player.lua", "function steer_core() return 1 end\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\nplayer = steer_core()\n")
	if err := os.Symlink(filepath.Join(group, "modules"), filepath.Join(group, "shared")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Resolve(filepath.Join(group, "world1-1"), "game.lua"); err != nil {
		t.Fatalf("an in-group shared alias was rejected: %v", err)
	}
}

// A module already resolved from shared/ may depend on another shared module,
// by the explicit shared.* spelling or by its plain name, and on nothing else.
func TestResolveSharedModuleRequiresWithinSharedRoot(t *testing.T) {
	group := writeSceneGroup(t, "world1-1")
	writeSource(t, group, "shared/physics.lua", "function gravity_core() return 1 end\n")
	writeSource(t, group, "shared/tiles.lua", "function tile_core() return 2 end\n")
	writeSource(t, group, "shared/player.lua",
		"require(\"shared.physics\")\nrequire(\"tiles\")\nfunction steer_core() return gravity_core() + tile_core() end\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\nplayer = steer_core()\n")
	bundle, err := Resolve(filepath.Join(group, "world1-1"), "game.lua")
	if err != nil {
		t.Fatal(err)
	}
	want := "../shared/physics.lua,../shared/tiles.lua,../shared/player.lua,game.lua"
	if strings.Join(bundle.Files, ",") != want {
		t.Fatalf("files = %#v, want %q", bundle.Files, want)
	}
	if strings.Join(bundle.SharedFunctions, ",") != "gravity_core,steer_core,tile_core" {
		t.Fatalf("shared functions = %#v", bundle.SharedFunctions)
	}
}

func TestResolveSharedModuleCannotRequireSceneFiles(t *testing.T) {
	group := writeSceneGroup(t, "world1-1", "world1-2")
	writeSource(t, group, "world1-2/secret.lua", "secret = 1\n")
	writeSource(t, group, "shared/player.lua", "require(\"world1-2.secret\")\n")
	writeSource(t, group, "world1-1/secret.lua", "own = 1\n")
	writeSource(t, group, "world1-1/game.lua", "require(\"shared.player\")\n")
	_, err := Resolve(filepath.Join(group, "world1-1"), "game.lua")
	if err == nil || !strings.Contains(err.Error(), "was not found in the scene group's shared directory") {
		t.Fatalf("sibling scene import error = %v", err)
	}
	if !strings.Contains(err.Error(), "world1-2/secret.lua was not found") {
		t.Fatalf("the diagnostic does not name the attempted shared module: %v", err)
	}
}

func TestResolveRejectsEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeSource(t, outside, "secret.lua", "secret = 1\n")
	if err := os.Symlink(filepath.Join(outside, "secret.lua"), filepath.Join(root, "escape.lua")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeSource(t, root, "game.lua", `require("escape")`+"\n")
	if _, err := Resolve(root, "game.lua"); err == nil || !strings.Contains(err.Error(), "symlink escapes") {
		t.Fatalf("symlink error = %v", err)
	}
}
