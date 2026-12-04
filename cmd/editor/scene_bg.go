package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/drpaneas/mtile/internal/transpiler"
	"github.com/hajimehoshi/ebiten/v2"
)

type sceneBGResult struct {
	usage transpiler.SceneBGUsage
	err   error
}

type sceneBGState struct {
	sceneBGResult
	ready bool
	due   time.Time
	job   chan sceneBGResult
}

func (g *Game) showsSceneBG() bool {
	return g.sceneEditor != nil && len(g.sceneMenu.names) > 1 && g.lessonEntry == ""
}

func (g *Game) queueSceneBG() {
	if g.showsSceneBG() {
		g.sceneBG.ready = false
		g.sceneBG.due = time.Now().Add(250 * time.Millisecond)
		g.requestRender()
	}
}

// A stroke, typing or undo can supersede the work in flight. Coalesce
// edits and publish only if nothing new was queued since the snapshot.
func (g *Game) pollSceneBG(now time.Time) {
	if !g.showsSceneBG() {
		return
	}
	s := &g.sceneBG
	select {
	case result := <-s.job:
		s.job = nil
		if s.due.IsZero() {
			s.sceneBGResult, s.ready = result, true
			g.requestRender()
		}
	default:
	}
	if s.job != nil || s.due.IsZero() || now.Before(s.due) {
		return
	}
	s.due = time.Time{}
	// Flatten owns fresh pixel, flag and cell arrays. The worker must
	// never read the editor's mutable sheet or map, or save them to disk.
	m := g.model
	active, err := assetsync.Flatten(m.Project, m.Sheet, m.Map, m.ActivePalette)
	if err != nil {
		s.sceneBGResult, s.ready = sceneBGResult{err: err}, true
		g.requestRender()
		return
	}
	scene, overlay := g.sceneEditor, g.projectSourceOverlay()
	job := make(chan sceneBGResult, 1)
	s.job = job
	go func() {
		u, err := scene.CheckBackgrounds(overlay, active)
		job <- sceneBGResult{usage: u, err: err}
	}()
}

func (g *Game) sceneBGWarning() bool {
	s := &g.sceneBG
	return g.showsSceneBG() && s.ready && (s.err != nil || !s.usage.Shared)
}

func (g *Game) sceneBGLabel() string {
	s := &g.sceneBG
	u := s.usage
	switch {
	case !s.ready:
		return "SHARED BG    Checking…"
	case s.err != nil:
		return "SHARED BG    Unknown · See Problems"
	case u.Shared:
		label := fmt.Sprintf("SHARED BG ON    %d / %d used   ·   %d free", u.Used, u.Capacity, u.Capacity-u.Used)
		if u.Swaps == 1 {
			label += "   ·   1 swap slot"
		} else if u.Swaps > 1 {
			label += fmt.Sprintf("   ·   %d swap slots", u.Swaps)
		}
		return label
	case u.Required > u.Capacity:
		return fmt.Sprintf("SHARED BG OFF    %d / %d needed   ·   0 free (%d over)", u.Required, u.Capacity, u.Required-u.Capacity)
	default:
		return "SHARED BG OFF    " + u.Reason
	}
}

func (g *Game) sceneBGDetail() string {
	s := &g.sceneBG
	u := s.usage
	switch {
	case !s.ready:
		return "Checking background tiles for the entire scene group."
	case s.err != nil:
		return "Shared BG usage is unknown. " + s.err.Error()
	case u.Shared && u.Swaps > 0:
		return fmt.Sprintf("The group fits %d background tiles in %d VRAM slots. %d free.", u.Required, u.Used, u.Capacity-u.Used)
	case u.Shared:
		return fmt.Sprintf("All scenes share %d of %d background tile slots. %d free.", u.Used, u.Capacity, u.Capacity-u.Used)
	case u.Required > u.Capacity:
		return fmt.Sprintf("Shared BG off (%s). %d tiles for %d slots. Scenes load separate banks.", u.Reason, u.Required, u.Capacity)
	default:
		return "Shared BG off (" + u.Reason + "). Scenes load separate banks."
	}
}

func (g *Game) sceneBGSwapExample() string {
	pair := g.sceneBG.usage.FirstSwap
	names := g.sceneMenu.names
	for _, owner := range pair {
		if owner.Scene < 0 || owner.Scene >= len(names) || owner.Tile <= 0 {
			return ""
		}
	}
	a, b := pair[0], pair[1]
	if a.Scene == b.Scene {
		return ""
	}
	return fmt.Sprintf("Slot 1 holds tile %d in %s and tile %d in %s.", a.Tile, names[a.Scene], b.Tile, names[b.Scene])
}

const (
	sceneBGUploadLimit = 5
	sceneBGUploadNote  = "Includes animation resets. Excludes boot and other transfers."
)

type sceneBGUploadRow struct{ scene, amount string }

// Keep the tooltip short, with the edited scene always in view.
// Develop → Memory shows the same live figures for the entire group.
func (g *Game) sceneBGUploadRows(limit int) []sceneBGUploadRow {
	s := &g.sceneBG
	names := g.sceneMenu.names
	if !g.showsSceneBG() || !s.ready || s.err != nil || len(s.usage.Uploads) != len(names) {
		return nil
	}
	rows := make([]sceneBGUploadRow, min(limit, len(names)))
	for i := range rows {
		index := i
		if i == limit-1 && limit < len(names) {
			index = max(i, g.sceneIndex(g.sceneEditor.Name))
		}
		tiles := s.usage.Uploads[index]
		bytes := strconv.Itoa(64 * tiles)
		if n := len(bytes); n > 3 {
			bytes = bytes[:n-3] + "," + bytes[n-3:]
		}
		rows[i] = sceneBGUploadRow{names[index], memoryCount(tiles, "tile") + "  (" + bytes + " bytes)"}
	}
	return rows
}

func (g *Game) sceneBGRect() editor.Rect {
	if !g.showsSceneBG() {
		return editor.Rect{}
	}
	r := statusBarRect
	w := min(r.W*3/5, max(smallTextWidth("SHARED BG ON    000 / 000 used   ·   000 free"), smallTextWidth(g.sceneBGLabel()))+24)
	return editor.Rect{X: r.X + r.W - w, Y: r.Y + 1, W: w, H: r.H - 1}
}

func (g *Game) drawSceneBG(screen *ebiten.Image, r editor.Rect) {
	s := &g.sceneBG
	u := s.usage
	accent := colorDim
	if s.ready {
		accent = colorSelection
		if g.sceneBGWarning() || u.Used == u.Capacity {
			accent = colorHighlight
		}
	}
	fillRect(screen, r, colorButtonFace)
	drawSmallTextCentered(screen, truncateTextToWidth(g.sceneBGLabel(), r.W-12, uiSmallFace), r, accent)
	track := editor.Rect{X: r.X, Y: r.Y + r.H - 3, W: r.W, H: 3}
	fillRect(screen, track, colorSectionBorder)
	if s.ready && s.err == nil && u.Capacity > 0 && (u.Shared || u.Required > u.Capacity) {
		if u.Shared {
			track.W = r.W * u.Used / u.Capacity
		}
		fillRect(screen, track, accent)
	}
	mx, my := editorCursorPosition()
	if !rectContains(r, mx, my) {
		return
	}
	lines := []string{strings.Join(strings.Fields(g.sceneBGDetail()), " ")}
	if s.ready {
		switch {
		case s.err != nil:
			lines = append(lines, "Open Develop → Problems for the full diagnostic.")
		case u.Shared && u.Swaps > 0:
			lines = append(lines, "Swap slots load scene-specific tiles on entry. Shared artwork stays in VRAM.")
			if example := g.sceneBGSwapExample(); example != "" {
				lines = append(lines, strings.Join(strings.Fields(example), " "))
			}
		case u.Shared:
			lines = append(lines, "Matching and mirrored tiles share slots. Animation targets use private slots.")
		}
	}
	uploads := g.sceneBGUploadRows(sceneBGUploadLimit)
	const heading = "BG tile uploads on scene entry"
	all := fmt.Sprintf("All %d scenes in Develop → Memory", len(g.sceneMenu.names))
	const timing = "A switch may show black if the total transfer exceeds VBlank."
	lineHeight := uiSmallTextHeight + 4
	w := r.W
	for _, line := range lines {
		w = max(w, smallTextWidth(line)+24)
	}
	h := len(lines)*lineHeight + 16
	if len(uploads) > 0 {
		w = max(w, smallTextWidth(heading)+smallTextWidth(all)+48, smallTextWidth(sceneBGUploadNote)+24, smallTextWidth(timing)+24)
		for _, row := range uploads {
			w = max(w, smallTextWidth(row.scene)+smallTextWidth(row.amount)+48)
		}
		h += (len(uploads)+3)*lineHeight + 12
	}
	w = min(w, statusBarRect.W-16)
	box := editor.Rect{X: r.X + r.W - w - 8, Y: r.Y - h - 5, W: w, H: h}
	fillRect(screen, box, colorBackground)
	strokeRect(screen, box, accent)
	x, y, right := box.X+12, box.Y+8, box.X+w-12
	for _, line := range lines {
		drawSmallText(screen, truncateTextToWidth(line, right-x, uiSmallFace), x, y, colorText)
		y += lineHeight
	}
	if len(uploads) > 0 {
		drawLine(screen, x, y+2, right, y+2, colorSectionBorder)
		y += 8
		drawSmallText(screen, heading, x, y, colorSelection)
		drawSmallText(screen, all, right-smallTextWidth(all), y, colorDim)
		y += lineHeight
		for _, row := range uploads {
			amountX := right - smallTextWidth(row.amount)
			drawSmallText(screen, truncateTextToWidth(row.scene, amountX-x-16, uiSmallFace), x, y, colorText)
			drawSmallText(screen, row.amount, amountX, y, colorText)
			y += lineHeight
		}
		drawSmallText(screen, sceneBGUploadNote, x, y+4, colorDim)
		drawSmallText(screen, timing, x, y+4+lineHeight, colorDim)
	}
}
