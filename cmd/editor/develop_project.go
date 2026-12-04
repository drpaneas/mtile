package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/codeeditor"
	"github.com/drpaneas/mtile/internal/sourcebundle"
)

type codeDocument struct {
	Path             string
	Relative         string
	Editor           *codeeditor.Editor
	ScrollLine       int
	ScrollColumn     int
	Diagnostic       string
	DiagnosticLine   int
	DiagnosticColumn int
	LastParsed       string
	DiskSource       string
	// Shared marks a document of the scene group's shared/ tree. It lives
	// beside the open scene, so its absolute path - not its ../shared display
	// name - is what identifies it to the source resolver.
	Shared bool
}

// overlayKey names a document for sourcebundle's overlay. Scene files keep
// their project-relative key; one physical group-shared file is keyed by path.
func (d *codeDocument) overlayKey() string {
	if d.Shared {
		return d.Path
	}
	return d.Relative
}

type developProjectEntry struct {
	Path      string
	Relative  string
	Name      string
	Depth     int
	Directory bool
}

func cloneGlobalUsage(usage build.GlobalUsage) build.GlobalUsage {
	usage.Symbols = append([]build.GlobalSymbol(nil), usage.Symbols...)
	return usage
}

func (g *Game) projectSourceOverlay() map[string]string {
	g.syncActiveCodeDocument()
	overlay := make(map[string]string, len(g.codeDocuments))
	for _, document := range g.codeDocuments {
		if document == nil || document.Editor == nil || document.Relative == "" {
			continue
		}
		overlay[document.overlayKey()] = document.Editor.Text()
	}
	return overlay
}

// refreshProjectSourceAnalysis updates the editor's source-file and global
// budget metadata without invoking TinyGo or writing a ROM.
func (g *Game) refreshProjectSourceAnalysis() (build.GlobalUsage, error) {
	if g == nil || g.model == nil {
		return build.GlobalUsage{}, fmt.Errorf("project is unavailable")
	}
	overlay := g.projectSourceOverlay()
	var analysis build.SourceAnalysis
	var err error
	if g.sceneEditor != nil {
		analysis, err = g.sceneEditor.AnalyzeProjectSources(overlay)
	} else {
		analysis, err = build.AnalyzeProjectSources(g.model.Dir, overlay)
	}
	g.queueProjectCheck()
	g.runMu.Lock()
	g.runEntry = analysis.Entry
	g.runSourceFiles = append([]string(nil), analysis.SourceFiles...)
	g.runGlobalUsage = cloneGlobalUsage(analysis.Globals)
	g.sourceAnalysisError = ""
	if err != nil {
		g.sourceAnalysisError = err.Error()
	}
	g.runMu.Unlock()
	g.requestRender()
	return analysis.Globals, err
}

func secureDevelopPath(root, path string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file is outside the project")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	realRelative, err := filepath.Rel(realRoot, realPath)
	if err != nil || realRelative == ".." || strings.HasPrefix(realRelative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file symlink is outside the project")
	}
	return filepath.Clean(path), nil
}

// secureDevelopSource is the single gate for every Lua file Develop opens,
// saves or reloads. A scene file keeps the project containment rules; a
// registered scene may additionally reach its group's validated shared/ root,
// named exactly as the source bundle names it in diagnostics.
func (g *Game) secureDevelopSource(path string) (string, string, bool, error) {
	if g == nil || g.model == nil {
		return "", "", false, fmt.Errorf("project is unavailable")
	}
	root, err := filepath.Abs(g.model.Dir)
	if err != nil {
		return "", "", false, err
	}
	clean, projectErr := secureDevelopPath(root, path)
	if projectErr == nil {
		if filepath.Ext(clean) != ".lua" {
			return "", "", false, fmt.Errorf("%s is not a Lua source file", filepath.Base(clean))
		}
		relative, err := filepath.Rel(root, clean)
		if err != nil {
			return "", "", false, err
		}
		return clean, filepath.ToSlash(relative), false, nil
	}
	if g.sceneEditor == nil {
		return "", "", false, projectErr
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", "", false, err
	}
	shared, relative, err := sourcebundle.SharedDocument(g.model.Dir, absolute)
	if err != nil {
		return "", "", false, projectErr
	}
	return shared, relative, true, nil
}

func (g *Game) openCodeDocument(path string) error {
	if g == nil || g.model == nil {
		return fmt.Errorf("project is unavailable")
	}
	path, relative, shared, err := g.secureDevelopSource(path)
	if err != nil {
		return err
	}
	if existing, ok := g.codeDocuments[path]; ok {
		g.activateCodeDocument(path)
		g.statusMsg = existing.Relative + " active"
		return nil
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	document := &codeDocument{
		Path:       path,
		Relative:   relative,
		Shared:     shared,
		Editor:     codeeditor.New(string(source)),
		DiskSource: string(source),
		Diagnostic: "No problems detected. Ready to build.",
	}
	g.codeDocuments[path] = document
	g.codeTabs = append(g.codeTabs, path)
	g.activateCodeDocument(path)
	g.refreshCodeDiagnostics()
	return nil
}

func (g *Game) syncActiveCodeDocument() {
	if g == nil || g.codePath == "" {
		return
	}
	document := g.codeDocuments[g.codePath]
	if document == nil {
		return
	}
	document.Editor = g.code
	document.ScrollLine = g.codeScrollLine
	document.ScrollColumn = g.codeScrollColumn
	document.Diagnostic = g.codeDiagnostic
	document.DiagnosticLine = g.codeDiagnosticLine
	document.DiagnosticColumn = g.codeDiagnosticColumn
	document.LastParsed = g.codeLastParsed
}

func (g *Game) activateCodeDocument(path string) {
	document := g.codeDocuments[path]
	if document == nil {
		return
	}
	g.syncActiveCodeDocument()
	g.codePath = document.Path
	g.code = document.Editor
	g.codeScrollLine = document.ScrollLine
	g.codeScrollColumn = document.ScrollColumn
	g.codeDiagnostic = document.Diagnostic
	g.codeDiagnosticLine = document.DiagnosticLine
	g.codeDiagnosticColumn = document.DiagnosticColumn
	g.codeLastParsed = document.LastParsed
	g.codeActiveTab = slices.Index(g.codeTabs, path)
	g.codeDragging = false
	g.codeHorizontalDragging = false
	g.codeVerticalDragging = false
	g.codeWheelX, g.codeWheelY = 0, 0
	g.codePointer = codePointerState{}
	g.codeSearchOpen = false
	g.codeCompletionOpen = false
	g.codeClosePending = ""
	if document.Shared {
		// Reveal the file inside the group's Shared folder of the same tree.
		for directory := filepath.Dir(path); ; directory = filepath.Dir(directory) {
			key, ok := g.sharedTreeKey(directory)
			if !ok {
				return
			}
			g.codeProjectExpanded[key] = true
			if key == g.codeSharedKey {
				return
			}
		}
	}
	for directory := filepath.Dir(path); directory != g.model.Dir && directory != "."; directory = filepath.Dir(directory) {
		relative, err := filepath.Rel(g.model.Dir, directory)
		if err != nil || strings.HasPrefix(relative, "..") {
			break
		}
		g.codeProjectExpanded[filepath.ToSlash(relative)] = true
	}
}

func (g *Game) saveCodeDocument(document *codeDocument) bool {
	if document == nil || document.Editor == nil || !document.Editor.Dirty() {
		return true
	}
	// Without a project there is no root to contain the write against; the gate
	// only applies to documents a real Develop session opened.
	if g.model != nil {
		if _, _, _, err := g.secureDevelopSource(document.Path); err != nil {
			g.statusMsg = "save code: " + err.Error()
			return false
		}
	}
	diskSource, err := os.ReadFile(document.Path)
	if err != nil {
		g.statusMsg = "save code: " + err.Error()
		return false
	}
	if string(diskSource) != document.DiskSource {
		g.codeReloadPending = document.Path
		g.codeReloadPendingAt = time.Now()
		g.statusMsg = "file changed outside editor; Cmd/Ctrl+Shift+R reloads it"
		return false
	}
	if err := writeFileAtomically(document.Path, []byte(document.Editor.Text())); err != nil {
		g.statusMsg = "save code: " + err.Error()
		return false
	}
	document.Editor.MarkSaved()
	document.DiskSource = document.Editor.Text()
	return true
}

// writeFileAtomically stages the content in a fresh temporary file next to the
// target and renames it into place, so a pre-existing symlink at the scratch
// path can never redirect the write outside the validated directory.
func writeFileAtomically(path string, content []byte) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		mode = info.Mode().Perm()
	}
	scratch, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	temporary := scratch.Name()
	if _, err := scratch.Write(content); err != nil {
		_ = scratch.Close()
		_ = os.Remove(temporary)
		return err
	}
	if err := scratch.Close(); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Chmod(temporary, mode); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func (g *Game) reloadActiveCodeDocument() {
	document := g.codeDocuments[g.codePath]
	if document == nil {
		return
	}
	if document.Editor.Dirty() && (g.codeReloadPending != document.Path || time.Since(g.codeReloadPendingAt) > 4*time.Second) {
		g.codeReloadPending = document.Path
		g.codeReloadPendingAt = time.Now()
		g.statusMsg = "unsaved changes; reload again within 4 seconds to discard"
		return
	}
	if _, _, _, err := g.secureDevelopSource(document.Path); err != nil {
		g.statusMsg = "reload code: " + err.Error()
		return
	}
	source, err := os.ReadFile(document.Path)
	if err != nil {
		g.statusMsg = "reload code: " + err.Error()
		return
	}
	// Activation copies the live editor and viewport back into the tab.
	g.code = codeeditor.New(string(source))
	document.DiskSource = string(source)
	g.codeScrollLine, g.codeScrollColumn = 0, 0
	g.activateCodeDocument(document.Path)
	g.refreshCodeDiagnostics()
	// Diagnostics are displayed through sourceAnalysisError; keep the project open.
	_, _ = g.refreshProjectSourceAnalysis()
	g.codeReloadPending = ""
	g.statusMsg = document.Relative + " reloaded from disk"
}

func (g *Game) saveAllCode() bool {
	g.syncActiveCodeDocument()
	saved := 0
	for _, path := range g.codeTabs {
		document := g.codeDocuments[path]
		if document != nil && document.Editor != nil && document.Editor.Dirty() {
			if !g.saveCodeDocument(document) {
				return false
			}
			saved++
		}
	}
	usage, analysisErr := g.refreshProjectSourceAnalysis()
	if analysisErr != nil {
		g.statusMsg = fmt.Sprintf("saved %d source file(s); source analysis found a problem", saved)
	} else if saved == 0 {
		g.statusMsg = "all source files already saved"
	} else {
		g.statusMsg = fmt.Sprintf("saved %d source file(s); globals %d/%d", saved, usage.Count, usage.Limit)
	}
	g.codeClosePending = ""
	return true
}

func (g *Game) hasDirtyCode() bool {
	g.syncActiveCodeDocument()
	for _, path := range g.codeTabs {
		if document := g.codeDocuments[path]; document != nil && document.Editor != nil && document.Editor.Dirty() {
			return true
		}
	}
	return false
}

func (g *Game) prepareCodeForBuild() bool {
	if g.preferences.AutoSaveBeforeBuild {
		return g.saveAllCode()
	}
	if g.hasDirtyCode() {
		g.statusMsg = "autosave is off; save source files before building"
		return false
	}
	return true
}

func (g *Game) closeCodeDocument(path string) {
	if len(g.codeTabs) <= 1 {
		g.statusMsg = "the last source tab stays open"
		return
	}
	document := g.codeDocuments[path]
	if document == nil {
		return
	}
	if document.Editor.Dirty() && (g.codeClosePending != path || time.Since(g.codeClosePendingAt) > 4*time.Second) {
		g.codeClosePending = path
		g.codeClosePendingAt = time.Now()
		g.statusMsg = "unsaved " + document.Relative + "; close again to discard or save first"
		return
	}
	index := slices.Index(g.codeTabs, path)
	if index < 0 {
		return
	}
	delete(g.codeDocuments, path)
	g.codeTabs = append(g.codeTabs[:index], g.codeTabs[index+1:]...)
	next := min(index, len(g.codeTabs)-1)
	g.activateCodeDocument(g.codeTabs[next])
	// Diagnostics are displayed through sourceAnalysisError; keep the project open.
	_, _ = g.refreshProjectSourceAnalysis()
	g.statusMsg = document.Relative + " closed"
}

func (g *Game) scanDevelopProject() {
	if g == nil || g.model == nil {
		return
	}
	entries := make([]developProjectEntry, 0, 64)
	_ = filepath.WalkDir(g.model.Dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == g.model.Dir {
			return nil
		}
		relative, err := filepath.Rel(g.model.Dir, path)
		if err != nil {
			return nil
		}
		relative = filepath.ToSlash(relative)
		base := entry.Name()
		if entry.IsDir() && (base == ".git" || base == ".idea" || base == ".vscode") {
			return filepath.SkipDir
		}
		if strings.HasPrefix(base, ".") || strings.HasSuffix(base, ".tmp") || base == "game.gba" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		depth := strings.Count(relative, "/")
		entries = append(entries, developProjectEntry{Path: path, Relative: relative, Name: base, Depth: depth, Directory: entry.IsDir()})
		if len(entries) >= 600 {
			return fs.SkipAll
		}
		return nil
	})
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		adir, bdir := filepath.ToSlash(filepath.Dir(a.Relative)), filepath.ToSlash(filepath.Dir(b.Relative))
		if adir == bdir && a.Directory != b.Directory {
			return a.Directory
		}
		return strings.ToLower(a.Relative) < strings.ToLower(b.Relative)
	})
	g.codeProjectEntries = g.appendGroupSharedEntries(entries)
	if g.codePath != "" {
		g.activateCodeDocument(g.codePath)
	}
	g.updateQuickOpenMatches()
}

// A registered scene lists its group's Lua beside its own files. The folder is
// named after the real directory it edits; a scene that owns a shared/ folder
// of its own keeps that row, so the group takes a tree key of its own.
const (
	sharedTreeName      = "shared"
	sharedGroupTreeName = "shared (group)"
	sharedTreeLimit     = 200
)

// appendGroupSharedEntries adds the scene group's shared/ tree as one folder of
// the same sidebar. Ordinary projects and unregistered scenes get nothing.
func (g *Game) appendGroupSharedEntries(entries []developProjectEntry) []developProjectEntry {
	g.codeSharedRoot, g.codeSharedKey = "", ""
	if g.sceneEditor == nil {
		return entries
	}
	shared, err := sourcebundle.SharedRoot(g.model.Dir)
	if err != nil {
		return entries
	}
	key := sharedTreeName
	for _, entry := range entries {
		if entry.Relative == sharedTreeName {
			key = sharedGroupTreeName
			break
		}
	}
	// SharedRoot may itself be an in-group symlink, which WalkDir never enters.
	// Walk the validated real tree and map every hit back onto the logical
	// shared/ path, so opening, saving and overlays agree with require.
	real, err := filepath.EvalSymlinks(shared)
	if err != nil {
		return entries
	}
	group := make([]developProjectEntry, 0, 16)
	_ = filepath.WalkDir(real, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == real {
			return nil
		}
		base := entry.Name()
		if strings.HasPrefix(base, ".") || strings.HasSuffix(base, ".tmp") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && filepath.Ext(base) != ".lua" {
			return nil
		}
		relative, err := filepath.Rel(real, path)
		if err != nil {
			return nil
		}
		logical := filepath.Join(shared, relative)
		relative = key + "/" + filepath.ToSlash(relative)
		group = append(group, developProjectEntry{
			Path:      logical,
			Relative:  relative,
			Name:      base,
			Depth:     strings.Count(relative, "/"),
			Directory: entry.IsDir(),
		})
		if len(group) >= sharedTreeLimit {
			return fs.SkipAll
		}
		return nil
	})
	sort.SliceStable(group, func(i, j int) bool {
		a, b := group[i], group[j]
		if filepath.Dir(a.Relative) == filepath.Dir(b.Relative) && a.Directory != b.Directory {
			return a.Directory
		}
		return strings.ToLower(a.Relative) < strings.ToLower(b.Relative)
	})
	g.codeSharedRoot, g.codeSharedKey = shared, key
	// The group folder leads the tree so the shared files are discoverable
	// without scrolling; the local entries keep the order they were sorted in.
	head := make([]developProjectEntry, 0, 1+len(group)+len(entries))
	head = append(head, developProjectEntry{Path: shared, Relative: key, Name: key, Directory: true})
	head = append(head, group...)
	return append(head, entries...)
}

// codeDocumentLabel names a tab or the active-file header. A group-shared file
// is labelled with its sidebar key, so shared/player.lua is never mistaken for
// a local player.lua of the same base name.
func (g *Game) codeDocumentLabel(path string) string {
	if document := g.codeDocuments[path]; document != nil && document.Shared {
		if key, ok := g.sharedTreeKey(path); ok {
			return key
		}
	}
	return filepath.Base(path)
}

// sharedTreeKey maps a path of the group shared tree to its sidebar key.
func (g *Game) sharedTreeKey(path string) (string, bool) {
	if g.codeSharedRoot == "" || g.codeSharedKey == "" {
		return "", false
	}
	relative, err := filepath.Rel(g.codeSharedRoot, path)
	if err != nil {
		return "", false
	}
	if relative == "." {
		return g.codeSharedKey, true
	}
	if !filepath.IsLocal(relative) {
		return "", false
	}
	return g.codeSharedKey + "/" + filepath.ToSlash(relative), true
}

func (g *Game) visibleDevelopProjectEntries() []developProjectEntry {
	visible := make([]developProjectEntry, 0, len(g.codeProjectEntries))
	for _, entry := range g.codeProjectEntries {
		show := true
		parent := filepath.ToSlash(filepath.Dir(entry.Relative))
		for parent != "." && parent != "" {
			if !g.codeProjectExpanded[parent] {
				show = false
				break
			}
			parent = filepath.ToSlash(filepath.Dir(parent))
		}
		if show {
			visible = append(visible, entry)
		}
	}
	return visible
}

func (g *Game) activateProjectEntry(entry developProjectEntry) {
	if entry.Directory {
		g.codeProjectExpanded[entry.Relative] = !g.codeProjectExpanded[entry.Relative]
		return
	}
	clean := filepath.ToSlash(entry.Relative)
	switch {
	case filepath.Ext(entry.Path) == ".lua":
		if err := g.openCodeDocument(entry.Path); err != nil {
			g.statusMsg = "open code: " + err.Error()
		}
	case clean == "assets/spritesheet.json":
		g.setMode(modeSprites)
	case clean == "assets/map.json":
		g.setMode(modeMap)
	case clean == "map-objects.json":
		g.setMode(modeMap)
	case strings.HasPrefix(clean, "assets/audio/"):
		g.setMode(modeMusic)
	default:
		g.statusMsg = entry.Relative + " is visible but has no built-in text editor"
	}
}

// quickOpenLabel names a match the way the tree does, so a group-shared file
// is recognisable instead of being spelled out as a path out of the scene.
func (g *Game) quickOpenLabel(path string) string {
	for _, entry := range g.codeProjectEntries {
		if entry.Path == path {
			return entry.Relative
		}
	}
	relative, err := filepath.Rel(g.model.Dir, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(relative)
}

func (g *Game) updateQuickOpenMatches() {
	needle := strings.ToLower(strings.TrimSpace(g.codeQuickDraft))
	g.codeQuickMatches = g.codeQuickMatches[:0]
	for _, entry := range g.codeProjectEntries {
		if entry.Directory || filepath.Ext(entry.Path) != ".lua" {
			continue
		}
		candidate := strings.ToLower(entry.Relative)
		if needle == "" || strings.Contains(candidate, needle) {
			g.codeQuickMatches = append(g.codeQuickMatches, entry.Path)
		}
	}
	if len(g.codeQuickMatches) == 0 {
		g.codeQuickIndex = 0
	} else {
		g.codeQuickIndex = min(g.codeQuickIndex, len(g.codeQuickMatches)-1)
	}
}
