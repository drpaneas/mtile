// Package sourcebundle resolves Mtile's compile-time Lua source graph.
//
// Mtile cartridges do not carry a Lua interpreter. A top-level
// require("module") therefore means "compile this project source unit before
// this one", not Lua's runtime package loader. All source units share the
// cartridge global namespace and each module is included at most once.
package sourcebundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/drpaneas/mtile/internal/luaparser"
)

const DefaultEntry = "game.lua"

// A scene group may offer compile-time modules to the child projects its
// manifest declares. Only the explicit `shared.*` spelling consults the group,
// and only its shared/ directory is reachable.
const (
	sceneManifest   = "scenes.json"
	sharedDirectory = "shared"
	sharedBoundary  = "scene group's shared directory"
)

// Span maps a contiguous range in Source back to one project file. Lines are
// one-based and include the generated source marker on BundleStart.
type Span struct {
	Path         string
	Relative     string
	BundleStart  int
	BundleEnd    int
	ContentStart int
}

// Bundle is the deterministic, dependency-first source passed to the
// transpiler together with enough metadata for editor/build diagnostics.
type Bundle struct {
	Entry  string
	Source string
	Files  []string
	Spans  []Span
	// SharedFunctions names the plain top-level Lua functions declared by the
	// files that were actually resolved through the scene group's shared/
	// root. A project-local shared/ module, or any other ordinary fallback,
	// never contributes. The names are sorted and unique.
	SharedFunctions []string
}

type resolver struct {
	root       string
	rootReal   string
	overlay    map[string]string
	generated  string
	generate   func() (string, error)
	state      map[string]uint8
	stack      []string
	units      []unit
	groupPaths map[string]bool
	groupNames map[string]bool
	shared     string
	sharedReal string
	sharedErr  error
	sharedDone bool
}

type unit struct {
	path     string
	relative string
	source   string
}

type requirement struct {
	module string
	line   int
}

var staticRequireLine = regexp.MustCompile(`^\s*require\s*(?:\(\s*["']([^"']+)["']\s*\)|["']([^"']+)["'])\s*;?\s*(?:--.*)?$`)

// Resolve loads entry and all of its static dependencies from projectDir.
func Resolve(projectDir, entry string) (Bundle, error) {
	return ResolveWithOverlay(projectDir, entry, nil)
}

// ResolveWithOverlay resolves the same graph as Resolve while replacing the
// contents of selected project-relative files, including new unsaved modules.
// The editor uses this to analyze all open buffers without saving dirty tabs.
//
// A key may also be the absolute path of an existing Lua file inside the
// validated shared/ root of the scene group that declares this project. The
// editor needs it because a group-shared file is one physical file beside, not
// inside, the open scene. No other absolute key is accepted.
func ResolveWithOverlay(projectDir, entry string, overlay map[string]string) (Bundle, error) {
	return resolve(projectDir, entry, overlay, "", nil)
}

// ResolveWithGeneratedModule reserves one module name and loads its source
// only when a project-local Lua file requires it.
func ResolveWithGeneratedModule(projectDir, entry string, overlay map[string]string, module string, generate func() (string, error)) (Bundle, error) {
	path, err := cleanModulePath(module)
	if err != nil {
		return Bundle{}, err
	}
	return resolve(projectDir, entry, overlay, path, generate)
}

// SharedRoot reports the shared/ directory projectDir may use, applying the
// same manifest membership and symlink containment rules as a shared require.
func SharedRoot(projectDir string) (string, error) {
	_, real, err := absReal(projectDir)
	if err != nil {
		return "", err
	}
	shared, _, err := findSharedRoot(real)
	return shared, err
}

// SharedDocument validates path as an existing Lua file strictly inside that
// shared/ root and returns the cleaned path together with the name bundle
// diagnostics give it, so an editor can open exactly what a build resolves.
func SharedDocument(projectDir, path string) (string, string, error) {
	_, real, err := absReal(projectDir)
	if err != nil {
		return "", "", err
	}
	shared, sharedReal, err := findSharedRoot(real)
	if err != nil {
		return "", "", err
	}
	secure, err := sharedFile(shared, sharedReal, path)
	if err != nil {
		return "", "", err
	}
	return secure, relativeSlash(real, secure), nil
}

func absReal(dir string) (string, string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("resolve project directory: %w", err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve project directory: %w", err)
	}
	return root, real, nil
}

// sharedFile secures one absolute shared path. It is the single gate for every
// shared file an editor opens, saves or overlays.
func sharedFile(shared, sharedReal, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("shared paths must be absolute")
	}
	clean := filepath.Clean(path)
	if filepath.Ext(clean) != ".lua" {
		return "", fmt.Errorf("shared paths must name a Lua file")
	}
	// The caller may name the tree through a symlinked ancestor - /var on
	// macOS is one - so place the file inside the resolved shared root before
	// the ordinary containment check runs on it.
	directory, err := filepath.EvalSymlinks(filepath.Dir(clean))
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(sharedReal, directory)
	if err != nil || (relative != "." && !filepath.IsLocal(relative)) {
		return "", fmt.Errorf("path escapes the %s", sharedBoundary)
	}
	secure, err := secureExistingPath(shared, sharedReal, filepath.Join(shared, relative, filepath.Base(clean)), sharedBoundary)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(secure)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("shared module %s is a directory", relativeSlash(shared, secure))
	}
	return secure, nil
}

func resolve(projectDir, entry string, overlay map[string]string, generated string, generate func() (string, error)) (Bundle, error) {
	root, real, err := absReal(projectDir)
	if err != nil {
		return Bundle{}, err
	}
	if entry == "" {
		entry = DefaultEntry
	}
	r := &resolver{
		root:       root,
		rootReal:   real,
		generated:  generated,
		generate:   generate,
		state:      make(map[string]uint8),
		groupPaths: make(map[string]bool),
		groupNames: make(map[string]bool),
	}
	resolvedOverlay := make(map[string]string, len(overlay))
	for relative, source := range overlay {
		path, err := r.overlayPath(relative)
		if err != nil {
			return Bundle{}, fmt.Errorf("source overlay %q: %w", relative, err)
		}
		resolvedOverlay[path] = source
	}
	r.overlay = resolvedOverlay
	entryPath, err := secureProjectPath(root, real, entry)
	if err != nil {
		candidate := filepath.Clean(filepath.Join(root, filepath.FromSlash(entry)))
		if _, ok := resolvedOverlay[candidate]; !ok || !os.IsNotExist(err) {
			return Bundle{}, fmt.Errorf("entry %q: %w", entry, err)
		}
		entryPath = candidate
	}
	if err := r.visit(entryPath); err != nil {
		return Bundle{}, err
	}

	var source strings.Builder
	bundle := Bundle{Entry: relativeSlash(root, entryPath), SharedFunctions: r.sharedFunctionNames()}
	if len(r.units) == 1 {
		item := r.units[0]
		bundle.Files = []string{item.relative}
		bundle.Spans = []Span{{Path: item.path, Relative: item.relative, BundleStart: 1, BundleEnd: 1 + strings.Count(item.source, "\n"), ContentStart: 1}}
		bundle.Source = item.source
		return bundle, nil
	}
	line := 1
	for index, item := range r.units {
		if index != 0 {
			source.WriteByte('\n')
			line++
		}
		start := line
		marker := "-- mtile source: " + item.relative + "\n"
		source.WriteString(marker)
		line++
		source.WriteString(item.source)
		line += strings.Count(item.source, "\n")
		bundle.Files = append(bundle.Files, item.relative)
		bundle.Spans = append(bundle.Spans, Span{Path: item.path, Relative: item.relative, BundleStart: start, BundleEnd: line, ContentStart: start + 1})
	}
	bundle.Source = source.String()
	return bundle, nil
}

// Position translates a bundled one-based line back to its source unit.
func (b Bundle) Position(line, column int) (relative string, sourceLine, sourceColumn int, ok bool) {
	for _, span := range b.Spans {
		if line < span.ContentStart || line > span.BundleEnd {
			continue
		}
		return span.Relative, line - span.ContentStart + 1, column, true
	}
	return "", 0, 0, false
}

// RemapError returns an equivalent diagnostic whose location names the
// original module. It handles parser errors structurally and the transpiler's
// established `source:line:column` semantic diagnostics textually.
func (b Bundle) RemapError(err error) error {
	if err == nil {
		return nil
	}
	var parseError *luaparser.Error
	if errors.As(err, &parseError) {
		if relative, line, column, ok := b.Position(parseError.Pos.Line, parseError.Pos.Column); ok {
			copyError := *parseError
			copyError.Pos.Source = relative
			copyError.Pos.Line = line
			copyError.Pos.Column = column
			return &copyError
		}
	}
	pattern := regexp.MustCompile(regexp.QuoteMeta(b.Entry) + `:(\d+):(\d+)`)
	message := pattern.ReplaceAllStringFunc(err.Error(), func(location string) string {
		match := pattern.FindStringSubmatch(location)
		if match == nil {
			return location
		}
		line, lineErr := strconv.Atoi(match[1])
		column, columnErr := strconv.Atoi(match[2])
		if lineErr != nil || columnErr != nil {
			return location
		}
		relative, sourceLine, sourceColumn, ok := b.Position(line, column)
		if !ok {
			return location
		}
		return fmt.Sprintf("%s:%d:%d", relative, sourceLine, sourceColumn)
	})
	if message == err.Error() {
		return err
	}
	return errors.New(message)
}

func (r *resolver) visit(path string) error {
	switch r.state[path] {
	case 2:
		return nil
	case 1:
		at := slices.Index(r.stack, path)
		cycle := append([]string(nil), r.stack[max(0, at):]...)
		cycle = append(cycle, path)
		for i := range cycle {
			cycle[i] = r.display(cycle[i])
		}
		return fmt.Errorf("require cycle in Lua modules: %s", strings.Join(cycle, " -> "))
	}

	source, ok := r.overlay[path]
	if !ok {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read Lua source %q: %w", r.display(path), err)
		}
		source = string(data)
	}
	relative := r.display(path)
	chunk, requirements, stripped, err := parseRequirements(path, source)
	if err != nil {
		return err
	}
	if r.groupPaths[path] {
		r.collectSharedFunctions(chunk)
	}
	r.state[path] = 1
	r.stack = append(r.stack, path)
	for _, req := range requirements {
		dependency, err := r.resolveModule(path, req.module)
		if err != nil {
			return fmt.Errorf("%s:%d: require %q: %w", relative, req.line, req.module, err)
		}
		if err := r.visit(dependency); err != nil {
			return err
		}
	}
	r.stack = r.stack[:len(r.stack)-1]
	r.state[path] = 2
	r.units = append(r.units, unit{path: path, relative: relative, source: stripped})
	return nil
}

func parseRequirements(path, source string) (*luaparser.Chunk, []requirement, string, error) {
	chunk, err := luaparser.ParseString(path, source)
	if err != nil {
		return nil, nil, "", err
	}
	topLevel := make(map[int]requirement)
	for _, statement := range chunk.Body {
		callStatement, ok := statement.(*luaparser.CallStmt)
		if !ok || callStatement.Call == nil {
			continue
		}
		callee, ok := callStatement.Call.Callee.(*luaparser.VarExpr)
		if !ok || callee.Name != "require" {
			continue
		}
		if len(callStatement.Call.Args) != 1 {
			return nil, nil, "", fmt.Errorf("%s: require expects one static module name", callStatement.Pos())
		}
		name, ok := callStatement.Call.Args[0].(*luaparser.StringExpr)
		if !ok || name.Value == "" {
			return nil, nil, "", fmt.Errorf("%s: require expects one non-empty string literal", callStatement.Pos())
		}
		if callStatement.Call.LastPos().Line != callStatement.Pos().Line {
			return nil, nil, "", fmt.Errorf("%s: compile-time require must be written on one line", callStatement.Pos())
		}
		topLevel[callStatement.Pos().Line] = requirement{module: name.Value, line: callStatement.Pos().Line}
	}

	lines := strings.SplitAfter(source, "\n")
	var requirements []requirement
	for index, line := range lines {
		plain := strings.TrimSuffix(line, "\n")
		plain = strings.TrimSuffix(plain, "\r")
		match := staticRequireLine.FindStringSubmatch(plain)
		if match == nil {
			continue
		}
		lineNumber := index + 1
		req, ok := topLevel[lineNumber]
		if !ok {
			return nil, nil, "", fmt.Errorf("%s:%d: require is compile-time only and must be a top-level statement", path, lineNumber)
		}
		spelling := match[1]
		if spelling == "" {
			spelling = match[2]
		}
		if spelling != req.module {
			return nil, nil, "", fmt.Errorf("%s:%d: could not resolve require spelling", path, lineNumber)
		}
		requirements = append(requirements, req)
		if strings.HasSuffix(line, "\n") {
			lines[index] = "\n"
		} else {
			lines[index] = ""
		}
		delete(topLevel, lineNumber)
	}
	if len(topLevel) != 0 {
		for line := range topLevel {
			return nil, nil, "", fmt.Errorf("%s:%d: compile-time require must occupy its own line", path, line)
		}
	}
	return chunk, requirements, strings.Join(lines, ""), nil
}

// overlayPath secures one overlay key. Project-relative keys keep their exact
// previous behaviour; an absolute key only ever denotes a file of this
// project's validated group shared/ root.
func (r *resolver) overlayPath(key string) (string, error) {
	if !filepath.IsAbs(key) && filepath.VolumeName(key) == "" {
		return secureOverlayPath(r.root, r.rootReal, key)
	}
	shared, sharedReal, err := r.sharedRoot()
	if err != nil {
		return "", err
	}
	path, err := sharedFile(shared, sharedReal, key)
	if err != nil {
		return "", err
	}
	// An overlaid shared file is a shared file: it contributes to the group
	// namespace and obeys the shared require rules once it is visited.
	r.groupPaths[path] = true
	return path, nil
}

func (r *resolver) resolveModule(requiringPath, module string) (string, error) {
	modulePath, err := cleanModulePath(module)
	if err != nil {
		return "", err
	}
	if r.groupPaths[requiringPath] {
		return r.resolveFromShared(requiringPath, modulePath)
	}
	if modulePath == r.generated {
		path := filepath.Join(r.root, modulePath)
		if r.state[path] == 0 {
			source, err := r.generate()
			if err != nil {
				return "", err
			}
			r.overlay[path] = source
		}
		return path, nil
	}
	candidates := []string{
		filepath.Join(filepath.Dir(requiringPath), modulePath),
		filepath.Join(r.root, "src", modulePath),
	}
	seen := make(map[string]bool)
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		if _, ok := r.overlay[candidate]; ok {
			return candidate, nil // Overlay paths were secured during resolution.
		}
		secure, err := secureExistingPath(r.root, r.rootReal, candidate, "project")
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		info, err := os.Stat(secure)
		if err == nil && !info.IsDir() {
			return secure, nil
		}
	}
	if tail, ok := sharedModuleTail(modulePath); ok {
		return r.resolveSharedModule(tail)
	}
	return "", fmt.Errorf("module was not found relative to %s or src/", r.display(requiringPath))
}

// sharedModuleTail reports the part of an explicit `shared.*` module path that
// names a file inside the scene group's shared/ directory. A project-local
// shared/ module keeps resolving first, so this only runs after a local miss.
func sharedModuleTail(modulePath string) (string, bool) {
	prefix := sharedDirectory + string(filepath.Separator)
	if !strings.HasPrefix(modulePath, prefix) {
		return "", false
	}
	tail := modulePath[len(prefix):]
	return tail, tail != ""
}

// resolveFromShared resolves a require written inside a file that was already
// reached through the group's shared/ root. Both the local spelling, relative
// to the requiring shared file, and the explicit shared.* spelling stay inside
// that one root: shared code never reaches a sibling scene.
func (r *resolver) resolveFromShared(requiringPath, modulePath string) (string, error) {
	shared, _, err := r.sharedRoot()
	if err != nil {
		return "", err
	}
	tail, ok := sharedModuleTail(modulePath)
	if !ok {
		relative, err := filepath.Rel(shared, filepath.Join(filepath.Dir(requiringPath), modulePath))
		if err != nil || !filepath.IsLocal(relative) {
			return "", fmt.Errorf("a shared module may only require modules of the scene group's %s/ directory", sharedDirectory)
		}
		tail = relative
	}
	return r.resolveSharedModule(tail)
}

func (r *resolver) resolveSharedModule(tail string) (string, error) {
	shared, sharedReal, err := r.sharedRoot()
	if err != nil {
		return "", err
	}
	candidate := filepath.Clean(filepath.Join(shared, tail))
	secure, err := secureExistingPath(shared, sharedReal, candidate, sharedBoundary)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("module %s was not found in the %s", filepath.ToSlash(tail), sharedBoundary)
		}
		return "", err
	}
	info, err := os.Stat(secure)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("shared module %s is a directory", relativeSlash(shared, secure))
	}
	r.groupPaths[secure] = true
	return secure, nil
}

// collectSharedFunctions records the plain top-level functions of one file
// reached through the scene group's shared/ root. Methods, dotted names and
// local declarations are not part of the cartridge-wide namespace, so they
// stay out of the set.
func (r *resolver) collectSharedFunctions(chunk *luaparser.Chunk) {
	for _, statement := range chunk.Body {
		fn, ok := statement.(*luaparser.FunctionDeclStmt)
		if !ok {
			continue
		}
		if len(fn.Name) == 1 && fn.Method == "" && !fn.Local {
			r.groupNames[fn.Name[0]] = true
		}
	}
}

func (r *resolver) sharedFunctionNames() []string {
	if len(r.groupNames) == 0 {
		return nil
	}
	names := make([]string, 0, len(r.groupNames))
	for name := range r.groupNames {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// sharedRoot locates the shared/ directory of the scene group that declares
// this project, resolving it at most once per bundle. The group is the nearest
// ancestor holding a scenes.json, and membership is never assumed from the
// directory layout: the manifest must list this very project as a scene.
func (r *resolver) sharedRoot() (string, string, error) {
	if r.sharedDone {
		return r.shared, r.sharedReal, r.sharedErr
	}
	r.sharedDone = true
	r.shared, r.sharedReal, r.sharedErr = findSharedRoot(r.rootReal)
	return r.shared, r.sharedReal, r.sharedErr
}

func findSharedRoot(projectReal string) (string, string, error) {
	for group := filepath.Dir(projectReal); ; {
		data, err := os.ReadFile(filepath.Join(group, sceneManifest))
		if err == nil {
			return sharedRootOfGroup(group, projectReal, data)
		}
		if !os.IsNotExist(err) {
			return "", "", fmt.Errorf("read %s: %w", filepath.Join(group, sceneManifest), err)
		}
		parent := filepath.Dir(group)
		if parent == group {
			return "", "", fmt.Errorf("shared modules need a scene group: no %s contains this project", sceneManifest)
		}
		group = parent
	}
}

func sharedRootOfGroup(group, projectReal string, data []byte) (string, string, error) {
	var manifest struct {
		Scenes []struct {
			Path string `json:"path"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", "", fmt.Errorf("parse %s: %w", filepath.Join(group, sceneManifest), err)
	}
	declared := false
	scenes := make([]string, 0, len(manifest.Scenes))
	for _, scene := range manifest.Scenes {
		path := filepath.FromSlash(scene.Path)
		if path == "" || !filepath.IsLocal(path) {
			continue
		}
		real, err := filepath.EvalSymlinks(filepath.Join(group, path))
		if err != nil {
			continue
		}
		scenes = append(scenes, real)
		if real == projectReal {
			declared = true
		}
	}
	if !declared {
		return "", "", fmt.Errorf("shared modules need a declared scene: %s does not list this project", filepath.Join(group, sceneManifest))
	}
	shared := filepath.Join(group, sharedDirectory)
	real, err := filepath.EvalSymlinks(shared)
	if err != nil {
		return "", "", err
	}
	if relative, err := filepath.Rel(group, real); err != nil || !filepath.IsLocal(relative) {
		return "", "", fmt.Errorf("%s/ escapes its scene group", sharedDirectory)
	}
	// An in-group alias is legitimate only while it names a tree of its own.
	// Aliasing the group root or a declared scene would expose sibling scene
	// files to shared requires and to shared editing.
	if real == group {
		return "", "", fmt.Errorf("%s/ must not alias its scene group", sharedDirectory)
	}
	for _, scene := range scenes {
		if real == scene || pathWithin(scene, real) || pathWithin(real, scene) {
			return "", "", fmt.Errorf("%s/ must not overlap the declared scene %s", sharedDirectory, relativeSlash(group, scene))
		}
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%s is not a directory", shared)
	}
	return shared, real, nil
}

// pathWithin reports whether child is a strict descendant of parent. Both are
// expected to be cleaned, symlink-resolved absolute paths.
func pathWithin(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && relative != "." && filepath.IsLocal(relative)
}

func cleanModulePath(module string) (string, error) {
	if strings.TrimSpace(module) != module || module == "" || strings.Contains(module, "\\") {
		return "", fmt.Errorf("invalid module name")
	}
	stem := strings.TrimSuffix(module, ".lua")
	path := strings.ReplaceAll(stem, ".", "/")
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" {
		return "", fmt.Errorf("absolute module paths are forbidden")
	}
	clean := filepath.Clean(path)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("module path escapes the project")
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("invalid module name")
		}
	}
	if filepath.Ext(clean) != "" {
		return "", fmt.Errorf("module components may not contain file extensions")
	}
	clean += ".lua"
	return clean, nil
}

func secureProjectPath(root, rootReal, relative string) (string, error) {
	if filepath.IsAbs(relative) || filepath.VolumeName(relative) != "" {
		return "", fmt.Errorf("absolute paths are forbidden")
	}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes the project")
	}
	return secureExistingPath(root, rootReal, filepath.Join(root, clean), "project")
}

// secureExistingPath keeps candidate inside root both lexically and after
// following symlinks. Boundary names the containment in diagnostics; it is the
// project for ordinary modules and the scene group's shared/ directory for
// shared ones.
func secureExistingPath(root, rootReal, candidate, boundary string) (string, error) {
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes the %s", boundary)
	}
	real, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	realRelative, err := filepath.Rel(rootReal, real)
	if err != nil || realRelative == ".." || strings.HasPrefix(realRelative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("symlink escapes the %s", boundary)
	}
	return filepath.Clean(candidate), nil
}

// A new unsaved file has no real path yet. Validate its nearest existing
// ancestor instead, retaining the same lexical and symlink boundary as disk
// sources. This never creates files or directories.
func secureOverlayPath(root, rootReal, relative string) (string, error) {
	path, err := secureProjectPath(root, rootReal, relative)
	if err == nil || !os.IsNotExist(err) {
		return path, err
	}
	path = filepath.Clean(filepath.Join(root, filepath.FromSlash(relative)))
	if _, statErr := os.Lstat(path); statErr == nil {
		return "", err // An existing dangling symlink is not a virtual file.
	}
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		if _, statErr := os.Lstat(parent); statErr == nil {
			if _, err := secureExistingPath(root, rootReal, parent, "project"); err != nil {
				return "", err
			}
			return path, nil
		} else if !os.IsNotExist(statErr) {
			return "", statErr
		}
	}
}

// display names a source unit for bundle metadata and diagnostics. Shared
// modules sit outside the project, and the scene group is found through the
// project's real path, so name them from the real tree when the project
// directory itself was opened through a symlink.
func (r *resolver) display(path string) string {
	if relative, err := filepath.Rel(r.root, path); err == nil && filepath.IsLocal(relative) {
		return filepath.ToSlash(relative)
	}
	return relativeSlash(r.rootReal, path)
}

func relativeSlash(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(relative)
}
