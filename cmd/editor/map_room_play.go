package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/drpaneas/mtile/internal/emulator"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// A separate player leaves both the map and any suspended Develop session
// alone. In particular, entering and leaving Play Room must not call
// setMode (which saves the user's project when changing workspaces).
type roomPlay struct {
	id     int
	player *Game
	cancel context.CancelFunc
	camera editor.Camera
}

func (g *Game) playMapRoom(id int) {
	if g.mapRoomPlay != nil || g.mode != modeMap || !g.model.Map.RoomPlayable(id) {
		return
	}
	// Take an immutable snapshot before a user can cancel and resume editing.
	data, err := json.Marshal(g.model)
	if err != nil {
		g.statusMsg = "Could not preview room: " + err.Error()
		g.requestRender()
		return
	}
	source := roomPlaySource{root: g.model.Dir, model: data, overlay: g.projectSourceOverlay()}
	if g.sceneEditor != nil {
		source.root = g.sceneEditor.GroupDir
		source.scene = g.sceneEditor.Name
	}
	ctx, cancel := context.WithCancel(context.Background())
	player := &Game{mode: modeCode, preferences: g.preferences, runReady: make(chan playLaunch, 1), runBusy: true, runID: 1}
	g.mapRoomPlay = &roomPlay{id: id, player: player, cancel: cancel, camera: g.mapCam}
	g.requestRender()
	go func() {
		launch := source.build(ctx, id)
		launch.id = 1
		if launch.err == nil && ctx.Err() == nil {
			player.launchPreviewROM(launch)
		} else {
			player.deliverPlayLaunch(launch)
		}
	}()
}

func (g *Game) stopRoomPlay() {
	p := g.mapRoomPlay
	if p == nil {
		return
	}
	p.cancel()
	p.player.stopPlaySession()
	p.player.retirePlayDeliveries()
	g.mapCam = p.camera
	g.mapRoomPlay = nil
	g.requestRender()
}

type roomPlaySource struct {
	root, scene string
	model       []byte
	overlay     map[string]string
}

func (src roomPlaySource) build(ctx context.Context, id int) playLaunch {
	dir, err := os.MkdirTemp("", "mtile-room-")
	if err != nil {
		return playLaunch{err: err}
	}
	// The ROM and any temporary SRAM are private to this single session.
	// The player owns dir after launch, including teardown on errors.
	project := filepath.Join(dir, "project")
	defer func() { _ = os.RemoveAll(project) }()
	if err := src.prepare(ctx, project); err != nil {
		return playLaunch{romDir: dir, err: err}
	}
	s, err := build.NewService("", "")
	if err != nil {
		return playLaunch{romDir: dir, err: err}
	}
	s.UseProjectRenderer = true
	s.ScenePreview, s.SceneProfile = src.scene, src.scene != ""
	s.PreviewRoom = id
	result, err := s.BuildContext(ctx, project, filepath.Join(dir, "room.gba"))
	return playLaunch{romDir: dir, result: result, err: err}
}

func (src roomPlaySource) prepare(ctx context.Context, project string) error {
	var model editor.Model
	if err := json.Unmarshal(src.model, &model); err != nil {
		return err
	}
	rel, err := filepath.Rel(src.root, model.Dir)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("scene is outside the preview project")
	}
	if err := copyRoomSources(ctx, src.root, project); err != nil {
		return err
	}
	for file, source := range src.overlay {
		if !filepath.IsAbs(file) {
			file = filepath.Join(model.Dir, file)
		}
		local, err := filepath.Rel(src.root, file)
		if err != nil || !filepath.IsLocal(local) || filepath.Ext(local) != ".lua" {
			return fmt.Errorf("invalid preview source %q", file)
		}
		target := filepath.Join(project, local)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(source), 0600); err != nil {
			return err
		}
	}
	model.Dir = filepath.Join(project, rel)
	return model.Save()
}

// Copy only native project inputs. Ignore saves, ROMs, VCS files and
// symlinks. Root keeps reads inside the project if the source changes.
func copyRoomSources(ctx context.Context, root, dst string) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	return fs.WalkDir(r.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if name != "." && (strings.HasPrefix(d.Name(), ".") || filepath.Join(root, name) == dst) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		switch d.Name() {
		case "scenes.json", "project.json", "map-objects.json":
		default:
			ext := path.Ext(name)
			asset := strings.Contains("/"+name, "/assets/") || strings.Contains("/"+name, "/shared/fonts/")
			bank := strings.Contains("/"+name, "/assets/audio/direct/bank-") && ext == ".bin"
			assetFile := asset && (ext == ".json" || ext == ".s8")
			if ext != ".lua" && !bank && !assetFile {
				return nil
			}
		}
		target := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		b, err := r.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0600)
	})
}

type roomPlayLayout struct {
	screen, back, reset editor.Rect
}

func newRoomPlayLayout(w, h int) roomPlayLayout {
	scale := max(1, min((w-40)/emulator.Width, (h-132)/emulator.Height))
	sw, sh := scale*emulator.Width, scale*emulator.Height
	return roomPlayLayout{
		screen: editor.Rect{X: (w - sw) / 2, Y: (h - sh) / 2, W: sw, H: sh},
		back:   editor.Rect{X: w - 212, Y: 14, W: 192, H: 36},
		reset:  editor.Rect{X: w - 336, Y: 14, W: 112, H: 36},
	}
}

func (g *Game) updateRoomPlay() {
	p := g.mapRoomPlay.player
	l := newRoomPlayLayout(screenWidth, screenHeight)
	x, y := editorCursorPosition()
	click := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || click && rectContains(l.back, x, y) {
		g.stopRoomPlay()
		return
	}
	p.pumpPlaySession()
	g.requestRender()
	if p.playStop == nil {
		return
	}
	keys, pressed := playKeyMask(), playJustPressedKeyMask()
	p.runMu.Lock()
	if click && rectContains(l.reset, x, y) {
		p.playReset = true
	}
	p.playKeys = keys
	if pressed != 0 {
		p.playPendingKeys |= pressed
		p.playPendingTicks = 2
	}
	p.runMu.Unlock()
}

func (g *Game) drawRoomPlay(screen *ebiten.Image) {
	p := g.mapRoomPlay.player
	l := newRoomPlayLayout(screenWidth, screenHeight)
	fillRect(screen, editor.Rect{W: screenWidth, H: 64}, colorPanel)
	drawText(screen, fmt.Sprintf("ROOM %d", g.mapRoomPlay.id), 24, 23, colorMap)
	drawText(screen, "Temporary preview  ·  Progress is discarded", 160, 23, colorText)
	drawTactileButton(screen, l.back, "BACK TO MAP [Esc]", true, colorMap, false)
	if p.playStop != nil {
		drawTactileButton(screen, l.reset, "RESET", false, colorMap, false)
	}
	p.runMu.Lock()
	failure, exit := p.runError, p.playSceneExitTarget
	p.runMu.Unlock()
	switch {
	case failure != "":
		drawText(screen, "ROOM PREVIEW ERROR", l.screen.X, l.screen.Y+12, colorHighlight)
		view := &p.developText[developBuild]
		view.sync(failure, l.screen.W/codeCharWidth)
		for i, row := range view.rows[:min(len(view.rows), (l.screen.H-52)/codeLineHeight)] {
			drawCodeText(screen, row.text, l.screen.X, l.screen.Y+46+i*codeLineHeight, colorText)
		}
	case p.playImage == nil:
		drawTextCentered(screen, "Building room preview…", l.screen, colorDim)
	default:
		p.drawPlayDisplay(screen, playLayout{Screen: l.screen})
	}
	help := "Arrows   D-pad     Z / X   A / B     A / S   L / R     Enter   Start     Backspace   Select"
	if exit != "" {
		help = "Scene exit to " + exit + "   ·   Reset to play again or press Esc to return to the map."
	}
	drawTextCentered(screen, help, editor.Rect{X: 16, Y: screenHeight - 56, W: screenWidth - 32, H: 48}, colorText)
}
