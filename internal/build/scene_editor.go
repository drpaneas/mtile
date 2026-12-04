package build

import (
	"fmt"
	"os"
	"path/filepath"
)

// SceneEditorProject identifies the editable child of a scene group. Its
// source and assets belong to ProjectDir. Build and export target GroupDir.
type SceneEditorProject struct {
	GroupDir   string
	ProjectDir string
	Name       string
	sceneIDs   map[string]int
	projects   []sceneProject
}

// OpenSceneEditorProject resolves the editor's requested, configured, or first
// scene in that order. An ordinary project returns nil without an error.
func OpenSceneEditorProject(dir, requested string) (*SceneEditorProject, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "scenes.json"))
	if os.IsNotExist(err) {
		if requested == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("-scene requires a project containing scenes.json")
	}
	if err != nil {
		return nil, fmt.Errorf("read scenes.json: %w", err)
	}
	manifest, err := parseScenes(data)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if requested == "" {
		requested = manifest.EditorScene
		if requested == "" {
			requested = manifest.Scenes[0].Name
		}
	}
	ids := make(map[string]int, len(manifest.Scenes))
	for i, scene := range manifest.Scenes {
		ids[scene.Name] = i
	}
	index, ok := ids[requested]
	if !ok {
		return nil, fmt.Errorf("no scene named %q in scenes.json", requested)
	}
	project, err := resolveSceneDirectory(root, manifest.Scenes[index])
	if err != nil {
		return nil, fmt.Errorf("scene %q: %w", requested, err)
	}
	return &SceneEditorProject{GroupDir: root, ProjectDir: project, Name: requested, sceneIDs: ids, projects: manifest.Scenes}, nil
}

// Names lists every scene of the validated manifest in its declared order, as
// it read at open time. The editor's scene selector presents exactly these
// names, but reopening one with OpenSceneEditorProject can still fail: the
// manifest and the scene directories may have changed on disk since.
func (scene *SceneEditorProject) Names() []string {
	if scene == nil {
		return nil
	}
	names := make([]string, len(scene.projects))
	for i, project := range scene.projects {
		names[i] = project.Name
	}
	return names
}

// CheckProject analyzes the edited child with the same literal scene names
// as the group build. The overlay applies only to the open child's files.
func (scene *SceneEditorProject) CheckProject(s Service, overlay map[string]string) ProjectAnalysis {
	return s.checkProject(scene.ProjectDir, overlay, scene)
}
