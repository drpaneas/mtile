package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/sourcebundle"
	"github.com/drpaneas/mtile/internal/transpiler"
	rt "github.com/drpaneas/mtile/runtime"
)

type sceneProject struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type sceneManifest struct {
	Scenes      []sceneProject `json:"scenes"`
	EditorScene string         `json:"editorScene,omitempty"`
}

func parseScenes(data []byte) (sceneManifest, error) {
	var manifest sceneManifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return sceneManifest{}, fmt.Errorf("parse scenes.json: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return sceneManifest{}, fmt.Errorf("scenes.json: expected exactly one manifest object")
	}
	if len(manifest.Scenes) == 0 {
		return sceneManifest{}, fmt.Errorf("scenes.json: at least one scene is required")
	}
	seen := make(map[string]bool, len(manifest.Scenes))
	for _, scene := range manifest.Scenes {
		if strings.TrimSpace(scene.Name) == "" || seen[scene.Name] {
			return sceneManifest{}, fmt.Errorf("scenes.json: scene names must be nonempty and unique, got %q", scene.Name)
		}
		seen[scene.Name] = true
		path := filepath.FromSlash(scene.Path)
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return sceneManifest{}, fmt.Errorf("scenes.json: scene %q requires a relative child project path", scene.Name)
		}
	}
	if manifest.EditorScene != "" && !seen[manifest.EditorScene] {
		return sceneManifest{}, fmt.Errorf("scenes.json: editorScene %q is not a declared scene", manifest.EditorScene)
	}
	return manifest, nil
}

func resolveSceneDirectory(root string, scene sceneProject) (string, error) {
	directory, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(scene.Path)))
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, directory)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return "", fmt.Errorf("scene project must stay inside its scene group: %q", scene.Path)
	}
	if _, err := os.Stat(filepath.Join(directory, "scenes.json")); !os.IsNotExist(err) {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("scene projects cannot contain another scene group")
	}
	return directory, nil
}

type sceneLinkPlan struct {
	backgrounds                              *transpiler.SceneBackgrounds
	bgRestoreTiles                           []int
	bgSwap                                   bool
	report                                   transpiler.RendererReport
	flagBytes, poseWords, audioBank, bgTiles int
	warnings                                 []string
	// mapChunks is the group's shared, deduplicated scene-map chunk pool and
	// mapPooled records, per bank, whether it adopted pooled map storage.
	mapChunks *transpiler.MapChunkPool
	mapPooled []bool
	// sharedNames collects every scene's group-shared simple top-level Lua
	// function names, the opt-in list handed to shareSceneCode.
	sharedNames []string
}

func (plan *sceneLinkPlan) add(index int, report transpiler.RendererReport) error {
	if report.NativeAudioLinked || report.PCMAudioLinked {
		if plan.audioBank >= 0 {
			return fmt.Errorf("only one scene may own the cartridge's audio assets")
		}
		plan.audioBank = index
	}
	plan.report.Mode0Layers = max(plan.report.Mode0Layers, report.Mode0Layers)
	plan.report.Mode0Objects = plan.report.Mode0Objects || report.Mode0Objects
	plan.report.Mode0Text = plan.report.Mode0Text || report.Mode0Text
	plan.report.Mode0PoseStreaming = plan.report.Mode0PoseStreaming || report.Mode0PoseStreaming
	plan.report.Mode0PoseResident = plan.report.Mode0PoseResident || report.Mode0PoseResident
	plan.report.Mode0ScanlineWindow = plan.report.Mode0ScanlineWindow || report.Mode0ScanlineWindow
	plan.report.Mode0Darkness = plan.report.Mode0Darkness || report.Mode0Darkness
	plan.report.Mode0BGCopy = plan.report.Mode0BGCopy || report.Mode0BGCopy
	plan.report.Mode0OAMEntries = max(plan.report.Mode0OAMEntries, report.Mode0OAMEntries)
	plan.report.Mode0OBJLineCycles = max(plan.report.Mode0OBJLineCycles, report.Mode0OBJLineCycles)
	plan.report.NativeAudioLinked = plan.report.NativeAudioLinked || report.NativeAudioLinked
	plan.report.PCMAudioLinked = plan.report.PCMAudioLinked || report.PCMAudioLinked
	plan.report.StaticStrings += report.StaticStrings
	if plan.report.StaticStrings > rt.MaxStaticStrings {
		return fmt.Errorf("scene group needs more than %d static string slots", rt.MaxStaticStrings)
	}
	plan.mapPooled = append(plan.mapPooled, report.SceneMapPooled)
	if !report.SceneFlagsReadOnly {
		plan.flagBytes = max(plan.flagBytes, report.SceneSpriteCount)
	}
	plan.bgTiles = max(plan.bgTiles, report.SceneBGTileCount)
	plan.poseWords = max(plan.poseWords, report.ScenePoseStageWords)
	return nil
}

// newSceneLinkPlan is the empty group plan every scene link starts from: no
// audio owner yet and the group's shared, empty map chunk pool.
func newSceneLinkPlan() sceneLinkPlan {
	return sceneLinkPlan{audioBank: -1, mapChunks: transpiler.NewMapChunkPool(),
		report: transpiler.RendererReport{Requested: transpiler.RendererMode0,
			Selected: transpiler.RendererMode0, Reason: "M0_SCENE_BANKS_PROVEN", MapStreaming: true, SheetReadOnly: true}}
}

// sceneNativeLibrary finds the authored PSG library used by its owner. The
// editor can also leave empty audio documents in a scene with no score.
func sceneNativeLibrary(root string, projects []sceneProject) (*assetsync.NativeAudioAssets, error) {
	var library *assetsync.NativeAudioAssets
	var uncheckedDirs []string
	var sourceErr error
	for _, scene := range projects {
		dir, err := resolveSceneDirectory(root, scene)
		if err != nil {
			continue
		}
		audioDir := filepath.Join(dir, "assets", "audio")
		_, musicErr := os.Stat(filepath.Join(audioDir, "music.json"))
		_, soundsErr := os.Stat(filepath.Join(audioDir, "sounds.json"))
		if os.IsNotExist(musicErr) && os.IsNotExist(soundsErr) {
			continue
		}
		used, err := sceneUsesAudio(dir, transpiler.UsesNativeAudio)
		if err != nil {
			uncheckedDirs = append(uncheckedDirs, dir)
			sourceErr = fmt.Errorf("scene %q native audio provider: %w", scene.Name, err)
			continue
		}
		if !used {
			continue
		}
		native, err := assetsync.LoadNativeAudio(dir)
		if err != nil {
			return nil, fmt.Errorf("scene %q native audio: %w", scene.Name, err)
		}
		if !hasNativeSounds(native) {
			continue
		}
		if library != nil {
			return nil, fmt.Errorf("only one scene may own the cartridge's audio assets")
		}
		library = native
	}
	if library != nil || sourceErr == nil {
		return library, nil
	}
	// Play Scene Only can still use the sole candidate's saved music while
	// its Lua is being edited. Full builds also check that scene's source.
	if len(uncheckedDirs) == 1 {
		native, err := assetsync.LoadNativeAudio(uncheckedDirs[0])
		if err != nil {
			return nil, fmt.Errorf("loading native audio from %s: %w", uncheckedDirs[0], err)
		}
		if hasNativeSounds(native) {
			return native, nil
		}
		return nil, nil
	}
	return nil, sourceErr
}

// A guest validates literal IDs against the owner and keeps the audio timing
// budget. A scene-only preview must also link the controller into its one bank.
func bindSceneNativeAudio(assets *assetsync.Assets, opts *transpiler.Options, bundle sourcebundle.Bundle, preview bool, lookup func() (*assetsync.NativeAudioAssets, error)) error {
	if hasNativeSounds(assets.NativeAudio) {
		return nil
	}
	used, err := transpiler.UsesNativeAudio(bundle.Entry, bundle.Source)
	if err != nil {
		return bundle.RemapError(err)
	}
	if !used {
		return nil
	}
	native, err := lookup()
	if err != nil {
		return err
	}
	if native != nil {
		assets.NativeAudio, opts.NativeAudio = native, native
		opts.SceneNativeAudioShared = !preview
	}
	return nil
}

func hasNativeSounds(native *assetsync.NativeAudioAssets) bool {
	return native != nil && (len(native.Library.Songs) != 0 || len(native.Library.Sounds) != 0 || len(native.Library.Clips) != 0)
}

func (s Service) buildScenes(ctx context.Context, root, output string, data []byte) (Result, error) {
	if (!s.UseProjectRenderer && s.Renderer != transpiler.RendererMode0) || s.ExperimentalTileCanvas || s.Debug || s.EntryOverride != "" || len(s.SourceOverlay) != 0 {
		return Result{}, fmt.Errorf("scene groups require Mode 0 CLI builds with each project's configured Lua entry")
	}
	manifest, err := parseScenes(data)
	if err != nil {
		return Result{}, err
	}
	projects := manifest.Scenes
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Result{}, err
	}
	var previewTargets []string
	var ids map[string]int
	if s.ScenePreview != "" {
		selected := slices.IndexFunc(projects, func(scene sceneProject) bool { return scene.Name == s.ScenePreview })
		if selected < 0 {
			return Result{}, fmt.Errorf("scene preview: no scene named %q in this scene group", s.ScenePreview)
		}
		previewTargets, ids = scenePreviewTargets(projects, selected)
		projects = projects[selected : selected+1]
		s.emit(PhaseSource, fmt.Sprintf("Scene preview: linking only scene %q of %d", s.ScenePreview, len(manifest.Scenes)))
	} else {
		ids = make(map[string]int, len(projects))
		for i, scene := range projects {
			ids[scene.Name] = i
		}
	}
	borrowNative := sync.OnceValues(func() (*assetsync.NativeAudioAssets, error) {
		return sceneNativeLibrary(root, manifest.Scenes)
	})
	plan := newSceneLinkPlan()
	if len(projects) > 1 {
		plan.backgrounds = &transpiler.SceneBackgrounds{}
	}
	var banks []string
	var audioAssets *assetsync.Assets
	audioBytes := 0
	for i, scene := range projects {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		s.emit(PhaseSource, fmt.Sprintf("Resolving scene %q", scene.Name))
		dir, err := resolveSceneDirectory(root, scene)
		if err != nil {
			return Result{}, fmt.Errorf("scene %q: %w", scene.Name, err)
		}
		project, err := assetsync.LoadProject(dir)
		if err != nil {
			return Result{}, fmt.Errorf("scene %q: %w", scene.Name, err)
		}
		if i == 0 {
			s.compactMapEdits = project.MapEditCapacity == 512
		} else if s.compactMapEdits != (project.MapEditCapacity == 512) {
			return Result{}, fmt.Errorf("scene %q: all scenes must use the same map edit capacity", scene.Name)
		}
		generated, report, assets, bytes, err := s.compileScene(dir, i, project, ids, &plan, borrowNative)
		if err != nil {
			return Result{}, fmt.Errorf("scene %q: %w", scene.Name, err)
		}
		banks = append(banks, generated)
		if plan.audioBank == i {
			audioAssets, audioBytes = assets, bytes
		}
		for _, warning := range report.Warnings {
			warning = fmt.Sprintf("scene %q: %s", scene.Name, warning)
			plan.warnings = append(plan.warnings, warning)
			s.emit(PhaseTranspile, "Warning: "+warning)
		}
	}
	if pooled := countPooledSceneMaps(plan.mapPooled); pooled != 0 {
		s.emit(PhaseTranspile, fmt.Sprintf("Scene maps: %d of %d banks share %d deduplicated 32x32 map chunks",
			pooled, len(banks), plan.mapChunks.ChunkCount()))
	}
	capacity, err := sceneBGCapacity(plan.report.Mode0Layers, plan.bgTiles)
	if err != nil {
		return Result{}, err
	}
	if s.DisableStaticStringSpecialization {
		plan.report.StaticStrings = rt.MaxStaticStrings
	}
	var bgUsage transpiler.SceneBGUsage
	if plan.backgrounds != nil {
		plan.bgRestoreTiles, bgUsage = plan.backgrounds.LinkWithUsage(banks, capacity)
		bgUsage = nameSceneBGUsage(bgUsage, projects)
		plan.bgSwap = bgUsage.Swaps != 0
		s.sharedSceneBG = bgUsage.Shared
		s.emit(PhaseTranspile, sceneBGMessage(bgUsage))
	}
	names := slices.Clone(plan.sharedNames)
	slices.Sort(names)
	names = slices.Compact(names)
	banks, sharedCode, err := shareSceneCode(banks, names)
	if err != nil {
		return Result{}, fmt.Errorf("share scene code: %w", err)
	}
	if sharedCode != "" {
		s.emit(PhaseTranspile, "Scene code: coalescing shared functions into one package")
	}
	s.linkSceneBanks = true
	var generated string
	if s.ScenePreview != "" {
		generated = renderScenePreviewShell(plan)
	} else {
		generated = renderSceneShell(len(banks), plan, s.SceneProfile)
	}
	result, err := s.linkCartridge(ctx, root, output, generated, banks, sharedCode, plan.report, audioAssets)
	result.Warnings = plan.warnings
	if err != nil {
		return result, err
	}
	result.SceneBanks, result.AudioROMBytes = len(banks), audioBytes
	result.SceneBGUsage = bgUsage
	result.AudioVoices, result.AudioProfile, result.AudioPSGRatio = linkedAudioSummary(plan.report, audioAssets)
	result.GeneratedGo = sceneGeneratedGo(generated, banks, sharedCode)
	result.ScenePreviewTargets = previewTargets
	// Every scene group paces one tick per display frame.
	result.DisplayFrameClock = true
	result.RendererRequested, result.Renderer, result.RendererReason = plan.report.Requested, plan.report.Selected, plan.report.Reason
	result.RendererLayers, result.RendererObjects = plan.report.Mode0Layers, plan.report.Mode0Objects
	result.RendererText = plan.report.Mode0Text
	result.RendererOAMEntries, result.RendererLineCycles = plan.report.Mode0OAMEntries, plan.report.Mode0OBJLineCycles
	s.emit(PhaseComplete, "Build completed successfully")
	return result, nil
}

// sceneGeneratedGo presents the linked sources as labeled files in the
// Generated Go panel. Each section contains the source staged for TinyGo.
func sceneGeneratedGo(shell string, banks []string, sharedCode string) string {
	var source strings.Builder
	size := len(shell) + len(sharedCode)
	for _, bank := range banks {
		size += len(bank)
	}
	source.Grow(size + 64 + len(banks)*32)
	source.WriteString("// main.go\n")
	source.WriteString(shell)
	for i, bank := range banks {
		fmt.Fprintf(&source, "\n// bank%d/scene.go\n", i)
		source.WriteString(bank)
	}
	if sharedCode != "" {
		fmt.Fprintf(&source, "\n// %s/%s\n", SharedCodeDir, SharedCodeFile)
		source.WriteString(sharedCode)
	}
	return source.String()
}

func (s Service) compileScene(dir string, index int, project assetsync.Project, ids map[string]int, plan *sceneLinkPlan,
	borrowNative func() (*assetsync.NativeAudioAssets, error)) (string, transpiler.RendererReport, *assetsync.Assets, int, error) {
	empty := transpiler.RendererReport{}
	renderer, err := s.resolveRenderer(project)
	if err != nil {
		return "", empty, nil, 0, err
	}
	entry, err := s.resolveEntry(project)
	if err != nil {
		return "", empty, nil, 0, err
	}
	bundle, err := resolveRoomSources(dir, entry, nil, s.PreviewRoom)
	if err != nil {
		return "", empty, nil, 0, err
	}
	assets, err := loadBuildAssets(dir)
	if err != nil {
		return "", empty, nil, 0, err
	}
	plan.sharedNames = append(plan.sharedNames, bundle.SharedFunctions...)
	opts := s.transpilerOptions(project, assets, renderer)
	if err := bindSceneNativeAudio(assets, &opts, bundle, s.ScenePreview != "", borrowNative); err != nil {
		return "", empty, nil, 0, err
	}
	opts.PackageName = fmt.Sprintf("bank%d", index)
	opts.Mode0SceneBank, opts.Mode0SceneIDs = true, ids
	opts.MapChunkPool = plan.mapChunks
	opts.SceneBackgrounds = plan.backgrounds
	generated, report, err := transpiler.TranspileWithReport(bundle.Entry, bundle.Source, opts)
	if err != nil {
		return "", empty, nil, 0, bundle.RemapError(err)
	}
	for i := range report.Warnings {
		warning := bundle.RemapError(errors.New(report.Warnings[i])).Error()
		// In the editor the active project may be a different member of
		// the group, with its own file at the same relative path.
		for _, span := range bundle.Spans {
			if suffix, ok := strings.CutPrefix(warning, span.Relative+":"); ok {
				warning = span.Path + ":" + suffix
				break
			}
		}
		report.Warnings[i] = warning
	}
	bytes, err := validateLinkedAssetFootprintForPlanes(assets, report.MapPlaneMask, report.NativeAudioLinked, report.PCMAudioLinked)
	if err != nil {
		return "", empty, nil, 0, err
	}
	if err := plan.add(index, report); err != nil {
		return "", empty, nil, 0, err
	}
	return generated, report, assets, bytes, nil
}

func renderSceneShell(count int, plan sceneLinkPlan, profile bool) string {
	var b strings.Builder
	writeSceneShellPrologue(&b, count, plan, false)
	writeSceneProfile(&b, profile)
	b.WriteString(sceneShell)
	return b.String()
}

// writeSceneShellPrologue emits everything a scene shell needs before its
// telemetry hooks and loop: the bank imports, per-bank games, the scene table,
// the shared flag/pose/map storage and the audio owner's forwarders.
func writeSceneShellPrologue(b *strings.Builder, count int, plan sceneLinkPlan, preview bool) {
	b.WriteString("package main\nimport (\n rt \"github.com/drpaneas/mtile/runtime\"\n")
	if preview {
		b.WriteString(" \"github.com/drpaneas/mtile/runtime/hw\"\n")
	}
	for i := range count {
		fmt.Fprintf(b, "\"mtile-generated/bank%d\"\n", i)
	}
	b.WriteString(")\n")
	for i := range count {
		fmt.Fprintf(b, "//go:section .ewram\nvar game%d bank%d.Game\n", i, i)
	}
	b.WriteString("var scenes = [...]scene{\n")
	for i := range count {
		fmt.Fprintf(b, "{&bank%d.Assets, &game%d},\n", i, i)
	}
	b.WriteString("}\n")
	fmt.Fprintf(b, "//go:section .ewram\nvar flagRAM [%d]byte\n//go:section .ewram\nvar poseStageRAM [%d]uint32\n", plan.flagBytes, plan.poseWords)
	writeSceneMapPool(b, plan)
	b.WriteString("func bindSceneBackgrounds() {\n")
	for i, restore := range plan.bgRestoreTiles {
		if i > 0 && !plan.bgSwap {
			fmt.Fprintf(b, "    scenes[%d].assets.Background = scenes[0].assets.Background\n", i)
		}
		if restore > 0 {
			fmt.Fprintf(b, "    scenes[%d].assets.BGRestoreTiles = %d\n", i, restore)
		}
	}
	b.WriteString("}\n")
	b.WriteString("func validScene(assets *rt.Mode0SceneAssets) bool {\n")
	if plan.bgSwap {
		b.WriteString("    return ctx.ValidateMode0SwapScene(assets, scenes[0].assets, &memory, flagRAM[:], poseStageRAM[:])\n")
	} else {
		b.WriteString("    return ctx.ValidateMode0Scene(assets, &memory, flagRAM[:], poseStageRAM[:])\n")
	}
	b.WriteString("}\n")
	if plan.audioBank >= 0 {
		fmt.Fprintf(b, "func initAudio() { bank%d.InitAudio(&ctx) }\nfunc startAudio() { bank%d.StartAudio() }\nfunc presentAudio() { bank%d.PresentAudio() }\n", plan.audioBank, plan.audioBank, plan.audioBank)
	} else {
		b.WriteString("func initAudio() {}\nfunc startAudio() {}\nfunc presentAudio() {}\n")
	}
}

// writeSceneProfile emits the scene group's CPU telemetry hooks. The release
// shell gets two empty functions and no mailbox storage, so a shipped scene
// cartridge contains no GLUD publication path at all.
func writeSceneProfile(b *strings.Builder, profile bool) {
	if !profile {
		b.WriteString("func beginProfile() {}\nfunc publishProfile() {}\n")
		return
	}
	b.WriteString(sceneProfileShell)
}

// sceneProfileShell is the preview-only telemetry published once per completed
// display tick, reusing the fixed 512-byte GLUD mailbox the headless mGBA
// helper already parses. Two deliberate narrowings keep it affordable and
// truthful inside a heapless forced Mode 0 scene group:
//
//   - PerformanceStats, not DebugSnapshot: the snapshot's OBJ residency walk
//     scans every pose index entry, which is too costly to repeat per frame
//     and has no Lua watch data to accompany it in a scene bank.
//   - Scene banks never link the Lua heap, so the heap capacity and handle
//     limit are published as zero instead of an unused linker reserve. The
//     editor already reads zero capacity as "no heap telemetry".
//
// SetProfiling arms the existing update/draw phase timers; without it
// BeginProfilePhase and EndProfilePhase in the loop below stay no-ops and the
// published update/draw costs would be a constant zero.
const sceneProfileShell = sceneProfileBegin + sceneProfileEnd

const sceneProfileBegin = `
//go:section .debug_mailbox
var debugMailbox rt.DebugMailbox

func beginProfile() { ctx.SetProfiling(true) }

func publishProfile() {
    stats := ctx.PerformanceStats()
    stats.HeapCapacity, stats.HeapHandleLimit = 0, 0
    debugMailbox.Begin(stats)
`

const sceneProfileEnd = `    debugMailbox.End()
}
`

func countPooledSceneMaps(pooled []bool) int {
	n := 0
	for _, ok := range pooled {
		if ok {
			n++
		}
	}
	return n
}

// writeSceneMapPool emits the group's shared scene-map chunk pool and binds it
// once, before any scene is validated or bound. Scene banks that kept dense
// map arrays never read it, so a group with no pooled bank emits nothing.
func writeSceneMapPool(b *strings.Builder, plan sceneLinkPlan) {
	chunks := plan.mapChunks.Chunks()
	if len(chunks) == 0 {
		b.WriteString("func bindMapPool() {}\n")
		return
	}
	fmt.Fprintf(b, "//go:section .rodata\nvar mapChunkPoolROM = [%d]uint16{", len(chunks))
	for i, cell := range chunks {
		if i%16 == 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(b, "0x%04x,", cell)
	}
	b.WriteString("\n}\n")
	b.WriteString("func bindMapPool() { ctx.BindMode0MapPool(mapChunkPoolROM[:]) }\n")
}

const sceneShell = sceneShellStart + sceneShellSwitch + sceneShellPresent + sceneShellWait

const sceneShellStart = `
type runnable interface { Init(*rt.Context); Update(*rt.Context); Draw(*rt.Context) }
type scene struct { assets *rt.Mode0SceneAssets; game runnable }
//go:section .ewram
var ctx rt.Context
//go:section .ewram
var memory rt.AssetMemory
//go:section .ewram
var mapRAM [rt.MapCacheCells]uint16
//go:section .ewram
var mapChunksRAM [rt.MapCacheSlots]rt.MapChunk
//go:section .ewram
var mapEditsRAM [rt.MapEditCapacity]rt.MapEdit
//go:section .ewram
var saveMemory rt.SaveMemory

func bind(index int) {
    ctx.BindMode0Scene(scenes[index].assets, &memory, flagRAM[:], poseStageRAM[:])
}

func update(index int) {
    ctx.AdvanceTick()
    ctx.BeginMode0SceneUpdate()
    scenes[index].game.Update(&ctx)
    ctx.EndMode0SceneUpdate()
}

func enterScene(index int) {
    bind(index)
    ctx.PrepareMode0Scene(scenes[index].assets)
    scenes[index].game.Init(&ctx)
    ctx.PollInput()
    update(index)
}

func main() {
    memory.Map, memory.MapChunks, memory.MapEdits = mapRAM[:], mapChunksRAM[:], mapEditsRAM[:]
    bindMapPool()
    bindSceneBackgrounds()
    for _, scene := range scenes {
        if !validScene(scene.assets) { for {} }
        if scene.assets.NeedsSave { ctx.AttachSaveMemory(&saveMemory) }
    }
    active := 0
    bind(active)
    ctx.InitHardware()
    ctx.StageMode0SceneText(scenes[active].assets)
    ctx.SetTickRate(60)
    initAudio()
    scenes[active].game.Init(&ctx)
    ctx.FinalizeInitHardware()
    startAudio()
    beginProfile()
    for {
        entering := false
        ctx.BeginMode0DisplayFrame()
        ctx.PollInput()
        ctx.PollPauseMenu()
        if ctx.PauseActive() {
            ctx.PreparePauseMenu()
        } else {
            ctx.BeginProfilePhase(rt.ProfileUpdate)
            next := ctx.TakeMode0SceneRequest()
            if next < 0 || next == active {
                update(active)
                next = ctx.TakeMode0SceneRequest()
            }
`

const sceneShellSwitch = `            if next >= 0 && next < len(scenes) && next != active {
                active = next
                enterScene(active)
                entering = true
            }
`

const sceneShellPresent = sceneShellDraw + sceneShellAudio + sceneShellCommit

const sceneShellDraw = `            ctx.EndProfilePhase(rt.ProfileUpdate)
            ctx.BeginProfilePhase(rt.ProfileDraw)
            ctx.BeginRenderFrame()
            scenes[active].game.Draw(&ctx)
            ctx.EndProfilePhase(rt.ProfileDraw)
            ctx.PrepareRender()
        }
`

const sceneShellAudio = "        presentAudio()\n"

const sceneShellCommit = `        ctx.PrepareMode0DisplayPresent()
        ctx.WaitForPresentWindow()
        if entering { ctx.PresentMode0Scene(scenes[active].assets) } else if ctx.PauseActive() { ctx.PresentPauseMenu() } else { ctx.PresentRender() }
        ctx.EndMode0DisplayFrame()
        // Publish after the tick is closed: the frame counter, the miss
        // counter and the worst-case frame cost all describe a completed
        // display tick, including scene uploads and any delayed reveal.
        publishProfile()
`

const sceneShellWait = `        ctx.WaitVDraw()
    }
}
`
