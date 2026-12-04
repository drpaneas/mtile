package build

import (
	"fmt"
	"path/filepath"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/transpiler"
)

// Two of the 32 screen blocks are reserved for each materialized BG.
// A scene that does not fit on its own is a build error even if the
// linker would otherwise try to share characters between scenes.
func sceneBGCapacity(layers, largest int) (int, error) {
	capacity := transpiler.SceneBGCapacity(layers)
	if largest > capacity {
		return 0, fmt.Errorf("scene group needs %d background tiles; its shared %d-layer renderer can hold %d", largest, layers, capacity)
	}
	return capacity, nil
}

func nameSceneBGUsage(u transpiler.SceneBGUsage, projects []sceneProject) transpiler.SceneBGUsage {
	if !u.Shared && u.Scene >= 0 && u.Scene < len(projects) {
		u.Reason = projects[u.Scene].Name + " " + u.Reason
	}
	return u
}

func sceneBGMessage(u transpiler.SceneBGUsage) string {
	if u.Shared {
		if u.Swaps != 0 {
			suffix := ""
			if u.Swaps != 1 {
				suffix = "s"
			}
			return fmt.Sprintf("Shared BG on (%d/%d used, %d free, %d swap slot%s for %d tiles)", u.Used, u.Capacity, u.Capacity-u.Used, u.Swaps, suffix, u.Required)
		}
		return fmt.Sprintf("Scene backgrounds share one resident tile bank (%d/%d used, %d free)", u.Used, u.Capacity, u.Capacity-u.Used)
	}
	size := ""
	if u.Required > 0 {
		size = fmt.Sprintf(" (%d/%d needed, %d free)", u.Required, u.Capacity, max(0, u.Capacity-u.Required))
	}
	return fmt.Sprintf("Shared BG off%s — %s. Using separate banks.", size, u.Reason)
}

// CheckBackgrounds plans the group's character VRAM without generating Go or
// building a ROM. active is an immutable Flatten snapshot for the open scene.
// A nil snapshot or nil BGAnimClips uses the corresponding saved assets.
// Only absolute overlay keys denote group-shared Lua documents.
func (scene *SceneEditorProject) CheckBackgrounds(overlay map[string]string, active *assetsync.Assets) (transpiler.SceneBGUsage, error) {
	shared := make(map[string]string)
	for name, source := range overlay {
		if filepath.IsAbs(name) {
			shared[name] = source
		}
	}
	var backgrounds transpiler.SceneBackgrounds
	var layers, largest int
	for _, child := range scene.projects {
		dir, err := resolveSceneDirectory(scene.GroupDir, child)
		if err != nil {
			return transpiler.SceneBGUsage{}, fmt.Errorf("scene %q: %w", child.Name, err)
		}
		sources := shared
		var assets *assetsync.Assets
		if dir == scene.ProjectDir {
			assets, sources = active, overlay
		}
		report, err := scene.checkBackground(dir, sources, assets, &backgrounds)
		if err != nil {
			return transpiler.SceneBGUsage{}, fmt.Errorf("scene %q: %w", child.Name, err)
		}
		layers = max(layers, report.Mode0Layers)
		largest = max(largest, report.SceneBGTileCount)
	}
	capacity, err := sceneBGCapacity(layers, largest)
	if err != nil {
		return transpiler.SceneBGUsage{}, err
	}
	return nameSceneBGUsage(backgrounds.Usage(capacity), scene.projects), nil
}

func (scene *SceneEditorProject) checkBackground(dir string, overlay map[string]string, assets *assetsync.Assets, group *transpiler.SceneBackgrounds) (transpiler.RendererReport, error) {
	var empty transpiler.RendererReport
	if assets == nil {
		var err error
		assets, err = loadSceneBGAssets(dir)
		if err != nil {
			return empty, err
		}
	}
	s := Service{UseProjectRenderer: true}
	project := assets.Project
	renderer, err := s.resolveRenderer(project)
	if err != nil {
		return empty, err
	}
	if renderer != transpiler.RendererMode0 || project.FrameClock != "display" {
		return empty, fmt.Errorf("scene groups require Mode 0 with the display clock")
	}
	entry, err := s.resolveEntry(project)
	if err != nil {
		return empty, err
	}
	bundle, err := ResolveProjectSources(dir, entry, overlay)
	if err != nil {
		return empty, err
	}
	opts := transpiler.Options{
		Renderer: renderer, FrameClock: project.FrameClock,
		Mode0SceneBank: true, Mode0SceneIDs: scene.sceneIDs, SceneBackgrounds: group,
		Sheet: assets.SheetROM, SheetW: assets.SheetW, SheetH: assets.SheetH, Flags: assets.FlagROM,
		Map: assets.MapROM, MapW: assets.MapW, MapH: assets.MapH, MapLayers: assets.MapLayers,
		Palette: assets.PaletteROM[:], BGAnimClips: assets.BGAnimClips,
	}
	if opts.BGAnimClips == nil {
		file, err := assetsync.LoadBGAnimation(dir)
		if err != nil {
			return empty, err
		}
		if err := assetsync.ValidateBGAnimation(*file, assets.SpriteN); err != nil {
			return empty, err
		}
		opts.BGAnimClips = assetsync.FlattenBGAnimation(*file)
	}
	report, err := transpiler.AnalyzeSceneBackground(bundle.Entry, bundle.Source, opts)
	if err != nil {
		return empty, bundle.RemapError(err)
	}
	return report, nil
}

// Omit unrelated assets (particularly audio and OBJ images) on every edit.
func loadSceneBGAssets(dir string) (*assetsync.Assets, error) {
	project, err := assetsync.LoadProject(dir)
	if err != nil {
		return nil, err
	}
	sheet, err := assetsync.LoadSpritesheet(dir)
	if err != nil {
		return nil, err
	}
	data, err := assetsync.LoadMap(dir)
	if err != nil {
		return nil, err
	}
	if err := validateBuildAssetFootprint(*sheet, *data); err != nil {
		return nil, err
	}
	palette, err := assetsync.LoadPalette(dir, project.ActivePalette)
	if err != nil {
		return nil, err
	}
	return assetsync.Flatten(project, *sheet, *data, *palette)
}
