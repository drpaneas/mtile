package build

import (
	"fmt"
	"strings"

	"github.com/drpaneas/mtile/internal/assetsync"
)

// ScenePreviewExitWatch is the mailbox watch name a preview cartridge uses to
// publish the positive ID of the first scene outside the preview it requests.
// The leading '@' cannot collide with a Lua global watch name.
const ScenePreviewExitWatch = "@scene_exit"

// scenePreviewTargets assigns the preview's deterministic scene() IDs. The
// selected scene is the only linked bank and keeps index 0; every other
// declared name follows in original manifest order with a positive ID.
func scenePreviewTargets(projects []sceneProject, selected int) ([]string, map[string]int) {
	targets := make([]string, 1, len(projects))
	targets[0] = projects[selected].Name
	ids := map[string]int{projects[selected].Name: 0}
	for i, scene := range projects {
		if i == selected {
			continue
		}
		ids[scene.Name] = len(targets)
		targets = append(targets, scene.Name)
	}
	return targets, ids
}

// Inspect only the candidate's Lua, independently of its maps and graphics.
func sceneUsesAudio(dir string, check func(string, string) (bool, error)) (bool, error) {
	project, err := assetsync.LoadProject(dir)
	if err != nil {
		return false, err
	}
	entry, err := (Service{}).resolveEntry(project)
	if err != nil {
		return false, err
	}
	bundle, err := ResolveProjectSources(dir, entry, nil)
	if err != nil {
		return false, err
	}
	used, err := check(bundle.Entry, bundle.Source)
	if err != nil {
		return false, bundle.RemapError(err)
	}
	return used, nil
}

// A positive request leaves the only linked bank. Publish the last completed
// frame and its destination, then keep VDraw running for the emulator reset.
func renderScenePreviewShell(plan sceneLinkPlan) string {
	var b strings.Builder
	writeSceneShellPrologue(&b, 1, plan, true)
	b.WriteString("var sceneExit int\n")
	b.WriteString(sceneProfileBegin)
	fmt.Fprintf(&b, `    if sceneExit > 0 { debugMailbox.Add(%q, rt.NumVal(rt.FromInt(sceneExit))) }
`, ScenePreviewExitWatch)
	b.WriteString(sceneProfileEnd)
	b.WriteString(sceneShellStart)
	b.WriteString(`            if next > 0 { sceneExit = next }
`)
	b.WriteString(sceneShellDraw)
	b.WriteString(sceneShellAudio)
	b.WriteString(sceneShellCommit)
	b.WriteString(`        if sceneExit > 0 {
            for {
                hw.WaitForPresentWindow()
                ctx.WaitVDraw()
            }
        }
`)
	b.WriteString(sceneShellWait)
	return b.String()
}
