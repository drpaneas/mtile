package main

import (
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/build"
	"github.com/drpaneas/mtile/internal/editor"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// The scene selector switches the editable child of a scene group inside the
// running window. It is a pure chrome control: the actual exchange of the
// window's Game happens in editorWindow.Update, because a Game owns a mutex,
// channels and goroutines and therefore can only be replaced, never copied.
const (
	sceneMenuRowHeight = 26
	sceneMenuPadding   = 6
	// A full SMB4 manifest (11 scenes) opens without scrolling; larger groups
	// scroll inside the same panel.
	sceneMenuMaxRows  = 11
	sceneMenuMinWidth = 190
	// The two membership actions sit in a fixed footer below the scrolling
	// list, so they are reachable without paging through every scene.
	sceneMenuActions       = 2
	sceneMenuActionAdd     = 0
	sceneMenuActionRemove  = 1
	sceneMenuSeparatorGap  = 9
	sceneMenuAddLabel      = "+  ADD SCENE"
	sceneMenuRemoveLabel   = "-  REMOVE CURRENT SCENE"
	sceneMenuPromptWidth   = 420
	sceneMenuPromptLine    = 20
	sceneMenuPromptButtonW = 104
	sceneMenuPromptButtonH = 24
	sceneNameFieldInset    = 4
)

// sceneMenuPhase is the popup's modal state. Naming and removing replace the
// list with a prompt: both need the whole keyboard and an explicit commit.
type sceneMenuPhase int

const (
	sceneMenuBrowse sceneMenuPhase = iota
	sceneMenuNaming
	sceneMenuRemoving
)

// sceneEditRequest is a confirmed membership change the Game asks the window
// adapter to perform once this tick is over. A Game can neither replace nor
// outlive itself, so it never mutates the group on its own.
type sceneEditRequest struct {
	name   string
	remove bool
}

type sceneMenuState struct {
	names  []string
	open   bool
	phase  sceneMenuPhase
	draft  string
	notice string
	cursor int
	scroll int
	// request is the scene to open and edit is the confirmed Add/Remove, both
	// handed to editorWindow.Update, the only owner allowed to retire this Game.
	request string
	edit    sceneEditRequest
	// scrollRemainder accumulates wheel deltas. A trackpad reports fractions of
	// a line per tick, which would otherwise always truncate to no movement.
	scrollRemainder float64
	// capture holds the mouse buttons that were still down when the popup
	// closed. They are swallowed until release so the click that dismissed the
	// menu, or picked a scene, cannot also paint a tile or drag a note in the
	// workspace underneath - which may already be the next scene's Game.
	capture []ebiten.MouseButton
}

var sceneMenuCaptureButtons = [...]ebiten.MouseButton{
	ebiten.MouseButtonLeft,
	ebiten.MouseButtonMiddle,
	ebiten.MouseButtonRight,
}

// sceneTriggerRect is the 104px chrome slot left of the workspace tabs.
func sceneTriggerRect() editor.Rect {
	return editor.Rect{X: 12, Y: 5, W: 104, H: editorTabsHeight - 10}
}

// A single-scene group keeps the selector so the group can grow.
func (g *Game) sceneSwitcherAvailable() bool {
	return g != nil && g.sceneEditor != nil && len(g.sceneMenu.names) > 0
}

// sceneMenuFooterHeight is the always-visible action block under the list.
const sceneMenuFooterHeight = sceneMenuSeparatorGap + sceneMenuActions*sceneMenuRowHeight

func (g *Game) sceneMenuVisibleRows() int {
	trigger := sceneTriggerRect()
	top := trigger.Y + trigger.H + 4
	room := (statusBarRect.Y - top - 8 - 2*sceneMenuPadding - sceneMenuFooterHeight) / sceneMenuRowHeight
	return max(1, min(len(g.sceneMenu.names), min(sceneMenuMaxRows, room)))
}

// sceneMenuRect is the popup panel. It is anchored under the trigger and never
// leaves the window.
func (g *Game) sceneMenuRect() editor.Rect {
	trigger := sceneTriggerRect()
	width := max(sceneMenuMinWidth, uiTextWidth(sceneMenuRemoveLabel)+2*sceneMenuPadding+28)
	for _, name := range g.sceneMenu.names {
		width = max(width, uiTextWidth(name)+2*sceneMenuPadding+28)
	}
	width = min(width, max(sceneMenuMinWidth, screenWidth-2*trigger.X))
	rect := editor.Rect{
		X: trigger.X,
		Y: trigger.Y + trigger.H + 4,
		W: width,
		H: g.sceneMenuVisibleRows()*sceneMenuRowHeight + 2*sceneMenuPadding + sceneMenuFooterHeight,
	}
	if rect.X+rect.W > screenWidth-8 {
		rect.X = max(8, screenWidth-8-rect.W)
	}
	return rect
}

// sceneMenuActionRect places one footer action. The footer never scrolls.
func (g *Game) sceneMenuActionRect(panel editor.Rect, action int) editor.Rect {
	top := panel.Y + sceneMenuPadding + g.sceneMenuVisibleRows()*sceneMenuRowHeight + sceneMenuSeparatorGap
	return editor.Rect{
		X: panel.X + sceneMenuPadding,
		Y: top + action*sceneMenuRowHeight,
		W: panel.W - 2*sceneMenuPadding,
		H: sceneMenuRowHeight,
	}
}

// sceneMenuPromptRect is the panel the naming and removal phases use instead
// of the list. It is anchored like the list and stays inside the window. A long
// scene name or draft makes the body wider than the default 420px, up to the
// same screen bound the list uses.
func (g *Game) sceneMenuPromptRect() editor.Rect {
	trigger := sceneTriggerRect()
	body := g.sceneMenuPromptLines()
	width := sceneMenuPromptWidth
	for _, line := range body {
		width = max(width, smallTextWidth(line)+2*sceneMenuPadding)
	}
	if g.sceneMenu.phase == sceneMenuNaming {
		width = max(width, smallTextWidth(g.sceneMenu.draft+"_")+2*(sceneMenuPadding+sceneNameFieldInset))
	}
	width = min(width, max(sceneMenuMinWidth, screenWidth-2*trigger.X))
	lines := len(body)
	rect := editor.Rect{
		X: trigger.X,
		Y: trigger.Y + trigger.H + 4,
		W: width,
		H: 3*sceneMenuPadding + uiTextHeight + lines*sceneMenuPromptLine + sceneMenuPromptButtonH + sceneMenuPadding,
	}
	if rect.X+rect.W > screenWidth-8 {
		rect.X = max(8, screenWidth-8-rect.W)
	}
	return rect
}

func (g *Game) sceneMenuPromptButtonRect(panel editor.Rect, confirm bool) editor.Rect {
	rect := editor.Rect{
		X: panel.X + panel.W - sceneMenuPadding - sceneMenuPromptButtonW,
		Y: panel.Y + panel.H - sceneMenuPadding - sceneMenuPromptButtonH,
		W: sceneMenuPromptButtonW,
		H: sceneMenuPromptButtonH,
	}
	if !confirm {
		rect.X -= sceneMenuPromptButtonW + sceneMenuPadding
	}
	return rect
}

func (g *Game) sceneMenuRowRect(panel editor.Rect, index int) editor.Rect {
	row := index - g.sceneMenu.scroll
	if row < 0 || row >= g.sceneMenuVisibleRows() {
		return editor.Rect{}
	}
	return editor.Rect{
		X: panel.X + sceneMenuPadding,
		Y: panel.Y + sceneMenuPadding + row*sceneMenuRowHeight,
		W: panel.W - 2*sceneMenuPadding,
		H: sceneMenuRowHeight,
	}
}

func (g *Game) openSceneMenu() {
	g.sceneMenu.open = true
	g.sceneMenu.phase = sceneMenuBrowse
	g.sceneMenu.draft, g.sceneMenu.notice = "", ""
	g.sceneMenu.cursor = max(0, g.sceneIndex(g.sceneEditor.Name))
	g.sceneMenu.scrollRemainder = 0
	g.clampSceneMenuScroll()
	if g.mode == modeCode {
		// The embedded preview holds the keys the developer was pressing. The
		// popup takes the keyboard, so the player would keep running against a
		// key it never sees released.
		g.releaseDevelopGameInput()
	}
	g.requestRender()
}

func (g *Game) closeSceneMenu() {
	if g.sceneMenu.open {
		g.sceneMenu.open = false
		g.sceneMenu.phase = sceneMenuBrowse
		g.sceneMenu.draft, g.sceneMenu.notice = "", ""
		g.captureHeldSceneMenuMouse()
		g.requestRender()
	}
}

func (g *Game) captureHeldSceneMenuMouse() {
	g.sceneMenu.capture = g.sceneMenu.capture[:0]
	for _, button := range sceneMenuCaptureButtons {
		if ebiten.IsMouseButtonPressed(button) {
			g.sceneMenu.capture = append(g.sceneMenu.capture, button)
		}
	}
}

// consumeSceneMenuMouse reports whether a button captured when the popup closed
// is still held, in which case this tick's pointer input belongs to the menu.
func (g *Game) consumeSceneMenuMouse() bool {
	held := g.sceneMenu.capture[:0]
	for _, button := range g.sceneMenu.capture {
		if ebiten.IsMouseButtonPressed(button) {
			held = append(held, button)
		}
	}
	g.sceneMenu.capture = held
	return len(held) > 0
}

func (g *Game) sceneIndex(name string) int {
	for index, candidate := range g.sceneMenu.names {
		if candidate == name {
			return index
		}
	}
	return -1
}

// clampSceneMenuScroll keeps the cursor inside the scene rows plus the two
// footer actions. The footer is always on screen, so a cursor on it never
// scrolls the list.
func (g *Game) clampSceneMenuScroll() {
	rows := g.sceneMenuVisibleRows()
	count := len(g.sceneMenu.names)
	g.sceneMenu.cursor = max(0, min(count+sceneMenuActions-1, g.sceneMenu.cursor))
	g.sceneMenu.scroll = max(0, min(count-rows, g.sceneMenu.scroll))
	if g.sceneMenu.cursor >= count {
		return
	}
	if g.sceneMenu.cursor < g.sceneMenu.scroll {
		g.sceneMenu.scroll = g.sceneMenu.cursor
	}
	if g.sceneMenu.cursor >= g.sceneMenu.scroll+rows {
		g.sceneMenu.scroll = g.sceneMenu.cursor - rows + 1
	}
}

// updateSceneMenuModal reports whether it consumed this tick's input. An open
// menu always consumes it, so neither the map, the tools nor the workspace tabs
// can react underneath the popup; a closed menu still consumes the pointer
// while a button it captured on closing is held.
func (g *Game) updateSceneMenuModal() bool {
	if !g.sceneSwitcherAvailable() {
		g.closeSceneMenu()
		return g.consumeSceneMenuMouse()
	}
	if !g.sceneMenu.open {
		return g.consumeSceneMenuMouse()
	}
	g.requestRender()
	if g.sceneMenu.phase != sceneMenuBrowse {
		g.updateSceneMenuPrompt()
		return true
	}
	mx, my := editorCursorPosition()
	clicked := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	panel := g.sceneMenuRect()
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		g.closeSceneMenu()
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowDown):
		g.sceneMenu.cursor++
		g.clampSceneMenuScroll()
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowUp):
		g.sceneMenu.cursor--
		g.clampSceneMenuScroll()
	case inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter):
		g.activateSceneMenuRow(g.sceneMenu.cursor)
	case clicked && rectContains(sceneTriggerRect(), mx, my):
		g.closeSceneMenu()
	case clicked && !rectContains(panel, mx, my):
		g.closeSceneMenu()
	case clicked:
		for index := range len(g.sceneMenu.names) + sceneMenuActions {
			if rectContains(g.sceneMenuEntryRect(panel, index), mx, my) {
				g.activateSceneMenuRow(index)
				break
			}
		}
	default:
		if _, wheel := ebiten.Wheel(); wheel != 0 && rectContains(panel, mx, my) {
			g.scrollSceneMenu(wheel)
		}
	}
	return true
}

// sceneMenuEntryRect addresses the popup's rows by one index: the scene rows
// first, then the footer actions.
func (g *Game) sceneMenuEntryRect(panel editor.Rect, index int) editor.Rect {
	if index < len(g.sceneMenu.names) {
		return g.sceneMenuRowRect(panel, index)
	}
	return g.sceneMenuActionRect(panel, index-len(g.sceneMenu.names))
}

// activateSceneMenuRow opens a scene or enters one of the two membership
// prompts. Neither prompt changes anything on its own.
func (g *Game) activateSceneMenuRow(index int) {
	switch action := index - len(g.sceneMenu.names); {
	case action < 0:
		g.requestSceneAt(index)
	case action == sceneMenuActionAdd:
		g.sceneMenu.phase, g.sceneMenu.draft, g.sceneMenu.notice = sceneMenuNaming, "", ""
	case action == sceneMenuActionRemove:
		if len(g.sceneMenu.names) < 2 {
			g.sceneMenu.notice = "a scene group keeps at least one scene"
			return
		}
		g.sceneMenu.phase, g.sceneMenu.notice = sceneMenuRemoving, ""
	}
}

// updateSceneMenuPrompt runs the naming and removal phases. Both own the whole
// keyboard: Enter commits, Esc returns to the list, and a click outside the
// panel closes the popup exactly like the list does.
func (g *Game) updateSceneMenuPrompt() {
	if g.sceneMenu.phase == sceneMenuNaming {
		g.typeSceneName()
	}
	panel := g.sceneMenuPromptRect()
	mx, my := editorCursorPosition()
	clicked := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	confirm := inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) ||
		clicked && rectContains(g.sceneMenuPromptButtonRect(panel, true), mx, my)
	cancel := inpututil.IsKeyJustPressed(ebiten.KeyEscape) ||
		clicked && rectContains(g.sceneMenuPromptButtonRect(panel, false), mx, my)
	switch {
	case confirm:
		g.commitSceneMenuPrompt()
	case cancel:
		g.cancelSceneMenuPrompt()
	case clicked && !rectContains(panel, mx, my):
		g.closeSceneMenu()
	}
}

// cancelSceneMenuPrompt abandons a naming or removal prompt and returns to the
// list the user came from. The popup stays open: cancelling an action is not
// the same as dismissing the selector, and nothing has been written yet.
func (g *Game) cancelSceneMenuPrompt() {
	g.sceneMenu.phase, g.sceneMenu.draft, g.sceneMenu.notice = sceneMenuBrowse, "", ""
}

func (g *Game) typeSceneName() {
	for _, r := range ebiten.AppendInputChars(nil) {
		if unicode.IsControl(r) || len(g.sceneMenu.draft)+len(string(r)) > build.MaxSceneNameLength {
			continue
		}
		g.sceneMenu.draft += string(r)
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && g.sceneMenu.draft != "" {
		_, size := utf8.DecodeLastRuneInString(g.sceneMenu.draft)
		g.sceneMenu.draft = g.sceneMenu.draft[:len(g.sceneMenu.draft)-size]
	}
}

// commitSceneMenuPrompt validates what it can without touching the disk and
// hands the rest to the window adapter, which owns saving and retiring.
func (g *Game) commitSceneMenuPrompt() {
	if g.sceneMenu.phase == sceneMenuRemoving {
		name := g.sceneEditor.Name
		g.closeSceneMenu()
		g.sceneMenu.edit = sceneEditRequest{name: name, remove: true}
		return
	}
	name := strings.TrimSpace(g.sceneMenu.draft)
	if err := build.ValidateSceneName(name); err != nil {
		g.sceneMenu.draft, g.sceneMenu.notice = name, err.Error()
		return
	}
	if g.sceneIndex(name) >= 0 {
		g.sceneMenu.draft = name
		g.sceneMenu.notice = "the scene group already has a scene named " + name
		return
	}
	g.closeSceneMenu()
	g.sceneMenu.edit = sceneEditRequest{name: name}
}

// scrollSceneMenu accumulates wheel deltas instead of rounding each tick, so a
// trackpad - which reports a fraction of a line per tick - scrolls the popup
// just like a notched wheel.
func (g *Game) scrollSceneMenu(wheel float64) {
	g.sceneMenu.scrollRemainder -= wheel
	steps := int(g.sceneMenu.scrollRemainder)
	if steps == 0 {
		return
	}
	g.sceneMenu.scrollRemainder -= float64(steps)
	rows := g.sceneMenuVisibleRows()
	g.sceneMenu.scroll = max(0, min(max(0, len(g.sceneMenu.names)-rows), g.sceneMenu.scroll+steps))
	if g.sceneMenu.cursor >= len(g.sceneMenu.names) {
		// The cursor is on a footer action. The footer never scrolls, so the
		// action stays under the cursor and keeps the focus: Enter after a
		// wheel nudge must still do what the highlighted row says.
		return
	}
	// Keep the keyboard cursor on a visible row: the arrow keys must continue
	// from what the user is looking at, not from a row scrolled out of sight.
	g.sceneMenu.cursor = max(g.sceneMenu.scroll, min(g.sceneMenu.scroll+rows-1, g.sceneMenu.cursor))
}

// updateSceneMenuTrigger opens the popup from the closed chrome button or its
// shortcut. It runs after the modal name/animation typing handlers, so typing a
// name keeps every key - including the shortcut - for itself.
func (g *Game) updateSceneMenuTrigger() bool {
	if !g.sceneSwitcherAvailable() || g.sceneMenu.open {
		return false
	}
	// A rename draft owns both the keyboard and the click that commits or
	// cancels it; the selector stays out of the way until its handler is done.
	if g.mode == modeSprites && g.poseNameEditing {
		return false
	}
	if g.mode == modeMusic && g.nativeNameTarget != nativeEditNone {
		return false
	}
	mod := ebiten.IsKeyPressed(ebiten.KeyMeta) || ebiten.IsKeyPressed(ebiten.KeyControl)
	if mod && ebiten.IsKeyPressed(ebiten.KeyShift) && inpututil.IsKeyJustPressed(ebiten.KeyO) {
		g.openSceneMenu()
		return true
	}
	mx, my := editorCursorPosition()
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && rectContains(sceneTriggerRect(), mx, my) {
		g.openSceneMenu()
		return true
	}
	return false
}

func (g *Game) requestSceneAt(index int) {
	if index < 0 || index >= len(g.sceneMenu.names) {
		return
	}
	g.closeSceneMenu()
	if name := g.sceneMenu.names[index]; name != g.sceneEditor.Name {
		g.sceneMenu.request = name
	}
}

// takeSceneRequest hands the pending selection to the window adapter, which is
// the only owner allowed to retire this Game.
func (g *Game) takeSceneRequest() string {
	request := g.sceneMenu.request
	g.sceneMenu.request = ""
	return request
}

// takeSceneEdit hands over the confirmed Add or Remove in the same way.
func (g *Game) takeSceneEdit() sceneEditRequest {
	edit := g.sceneMenu.edit
	g.sceneMenu.edit = sceneEditRequest{}
	return edit
}

func (g *Game) drawSceneTrigger(screen *ebiten.Image, rect editor.Rect) {
	drawTactileButton(screen, rect, "", g.sceneMenu.open, colorHighlight, true)
	chevron := rect.X + rect.W - 14
	// 104px fits "SCENE" and the chevron, nothing more: a scene name squeezed
	// in here would be truncated to a few letters. The popup and the window
	// title both name the current scene in full.
	drawSmallText(screen, "SCENE", rect.X+8, rect.Y+(rect.H-uiSmallTextHeight)/2, colorText)
	drawSceneChevron(screen, chevron, rect.Y+rect.H/2, g.sceneMenu.open)
}

func drawSceneChevron(screen *ebiten.Image, x, y int, open bool) {
	clr := color.Color(colorDim)
	if open {
		clr = colorHighlight
		drawLine(screen, x-4, y+2, x, y-2, clr)
		drawLine(screen, x, y-2, x+4, y+2, clr)
		return
	}
	drawLine(screen, x-4, y-2, x, y+2, clr)
	drawLine(screen, x, y+2, x+4, y-2, clr)
}

func (g *Game) drawSceneMenu(screen *ebiten.Image) {
	if !g.sceneSwitcherAvailable() || !g.sceneMenu.open {
		return
	}
	if g.sceneMenu.phase != sceneMenuBrowse {
		g.drawSceneMenuPrompt(screen)
		return
	}
	panel := g.sceneMenuRect()
	fillRect(screen, panel, colorPanel)
	strokeRect(screen, panel, colorHighlight)
	mx, my := editorCursorPosition()
	for index, name := range g.sceneMenu.names {
		row := g.sceneMenuRowRect(panel, index)
		if row.W == 0 {
			continue
		}
		current := name == g.sceneEditor.Name
		if index == g.sceneMenu.cursor || rectContains(row, mx, my) {
			fillRect(screen, row, color.RGBA{R: 50, G: 48, B: 104, A: 255})
		}
		clr := color.Color(colorText)
		if current {
			clr = colorHighlight
			fillRect(screen, editor.Rect{X: row.X + 4, Y: row.Y + row.H/2 - 3, W: 6, H: 6}, colorHighlight)
		}
		drawText(screen, truncateUIText(name, row.W-22), row.X+16, row.Y+(row.H-uiTextHeight)/2, clr)
	}
	g.drawSceneMenuActions(screen, panel, mx, my)
	if len(g.sceneMenu.names) > g.sceneMenuVisibleRows() {
		drawSmallTextCentered(screen, "SCROLL FOR MORE SCENES",
			editor.Rect{X: panel.X, Y: panel.Y + panel.H, W: panel.W, H: 14}, colorDim)
	}
	if g.sceneMenu.notice != "" {
		drawSmallTextCentered(screen, g.sceneMenu.notice,
			editor.Rect{X: panel.X, Y: panel.Y + panel.H + 14, W: panel.W, H: 14}, colorDanger)
	}
}

// drawSceneMenuActions paints the fixed footer. It is separated from the list
// by a rule so the two membership actions never read as another scene.
func (g *Game) drawSceneMenuActions(screen *ebiten.Image, panel editor.Rect, mx, my int) {
	rule := g.sceneMenuActionRect(panel, sceneMenuActionAdd).Y - sceneMenuSeparatorGap/2
	drawLine(screen, panel.X+sceneMenuPadding, rule, panel.X+panel.W-sceneMenuPadding, rule, colorDim)
	removable := len(g.sceneMenu.names) > 1
	for action, label := range [sceneMenuActions]string{sceneMenuAddLabel, sceneMenuRemoveLabel} {
		row := g.sceneMenuActionRect(panel, action)
		if len(g.sceneMenu.names)+action == g.sceneMenu.cursor || rectContains(row, mx, my) {
			fillRect(screen, row, color.RGBA{R: 50, G: 48, B: 104, A: 255})
		}
		clr := color.Color(colorText)
		if action == sceneMenuActionRemove && !removable {
			clr = colorDim
		}
		drawText(screen, truncateUIText(label, row.W-22), row.X+16, row.Y+(row.H-uiTextHeight)/2, clr)
	}
}

// sceneMenuPromptLines is the body of the naming and removal prompts. The
// first naming line is the text field; every other entry is a sentence.
func (g *Game) sceneMenuPromptLines() []string {
	if g.sceneMenu.phase == sceneMenuNaming {
		lines := []string{"", "Creates a folder beside the other scenes and opens it.",
			`Add scene("name") in Lua where the player should reach it.`}
		return g.appendSceneMenuNotice(lines)
	}
	name := g.sceneEditor.Name
	lines := []string{
		"Removes " + name + " from the group's scenes.json.",
		"Its folder and files stay on disk.",
		`Update every scene("` + name + `") call, which the build reports as stale.`,
	}
	if g.sceneIndex(name) == 0 && len(g.sceneMenu.names) > 1 {
		lines = append(lines, g.sceneMenu.names[1]+" boots first after this removal.")
	}
	return g.appendSceneMenuNotice(lines)
}

func (g *Game) appendSceneMenuNotice(lines []string) []string {
	if g.sceneMenu.notice == "" {
		return lines
	}
	return append(lines, g.sceneMenu.notice)
}

func (g *Game) drawSceneMenuPrompt(screen *ebiten.Image) {
	panel := g.sceneMenuPromptRect()
	fillRect(screen, panel, colorPanel)
	strokeRect(screen, panel, colorHighlight)
	title, confirm := "NEW SCENE", "CREATE"
	if g.sceneMenu.phase == sceneMenuRemoving {
		title, confirm = "REMOVE SCENE "+g.sceneEditor.Name, "REMOVE"
	}
	drawText(screen, truncateUIText(title, panel.W-2*sceneMenuPadding),
		panel.X+sceneMenuPadding, panel.Y+sceneMenuPadding, colorHighlight)
	top := panel.Y + 2*sceneMenuPadding + uiTextHeight
	for index, line := range g.sceneMenuPromptLines() {
		row := editor.Rect{X: panel.X + sceneMenuPadding, Y: top + index*sceneMenuPromptLine,
			W: panel.W - 2*sceneMenuPadding, H: sceneMenuPromptLine}
		if index == 0 && g.sceneMenu.phase == sceneMenuNaming {
			g.drawSceneNameField(screen, row)
			continue
		}
		clr := color.Color(colorText)
		if line == g.sceneMenu.notice {
			clr = colorDanger
		}
		drawSmallText(screen, truncateTextToWidth(line, row.W, uiSmallFace), row.X, row.Y+(row.H-uiSmallTextHeight)/2, clr)
	}
	drawSmallText(screen, "ENTER CONFIRMS - ESC GOES BACK", panel.X+sceneMenuPadding,
		panel.Y+panel.H-sceneMenuPadding-sceneMenuPromptButtonH+(sceneMenuPromptButtonH-uiSmallTextHeight)/2, colorDim)
	drawTactileButton(screen, g.sceneMenuPromptButtonRect(panel, false), "CANCEL", false, colorDim, true)
	drawTactileButton(screen, g.sceneMenuPromptButtonRect(panel, true), confirm, true, colorHighlight, true)
}

func (g *Game) drawSceneNameField(screen *ebiten.Image, row editor.Rect) {
	field := editor.Rect{X: row.X, Y: row.Y, W: row.W, H: sceneMenuPromptLine - 2}
	fillRect(screen, field, colorSpriteCheckerA)
	strokeRect(screen, field, colorHighlight)
	text, clr := g.sceneMenu.draft+"_", color.Color(colorText)
	if g.sceneMenu.draft == "" {
		text, clr = "type a name, letters digits - _", colorDim
	} else if width := field.W - 2*sceneNameFieldInset; smallTextWidth(text) > width {
		// Keep the caret and the characters being typed visible in a narrow window.
		for smallTextWidth("..."+text) > width && len(text) > 1 {
			_, size := utf8.DecodeRuneInString(text)
			text = text[size:]
		}
		text = "..." + text
	}
	drawSmallText(screen, text, field.X+sceneNameFieldInset, field.Y+(field.H-uiSmallTextHeight)/2, clr)
}

// sceneSwitchBlocker reuses the Develop guards: an export, a recording or a
// pending playtest action owns the current Game and must finish first. A
// running preview build is not a blocker: it can finish while a workspace that
// never pumps runReady (Map) owns Update, which would strand the user. The
// retiring Game advances runID and drains its deliveries, so a build that lands
// afterwards is rejected and disposed instead of reaching the new scene.
func (g *Game) sceneSwitchBlocker() string {
	g.pumpDevelopPlaytest()
	if g.playtest.pending {
		return "Wait for the current playtest action to finish before switching scenes."
	}
	if g.playtest.status.Recording {
		return "Finish recording input before switching scenes."
	}
	if g.romExport.ready != nil {
		return "Wait for the .gba export to finish before switching scenes."
	}
	return ""
}

// saveForSceneSwitch commits every in-progress edit of the current scene.
// Failure keeps the editor exactly where it is.
func (g *Game) saveForSceneSwitch() bool {
	g.finishNativeNoteDrag()
	g.setNativeArmed(false)
	g.stopAudioPreview()
	if !g.saveAllCode() {
		g.statusMsg = "save failed; the scene was not switched: " + g.statusMsg
		return false
	}
	if err := g.persist(); err != nil {
		g.statusMsg = "save failed; the scene was not switched: " + err.Error()
		return false
	}
	return true
}

// retireForSceneSwitch releases everything the replaced Game owns. The preview
// is stopped when a scene changes.
func (g *Game) retireForSceneSwitch() {
	g.pcmDiscardBatch()
	g.closePlayMode()
	g.retirePlayDeliveries()
	g.closeNativePerformance()
	g.releaseSceneImages()
}

func (g *Game) releaseSceneImages() {
	if g.playImage != nil {
		g.playImage.Deallocate()
		g.playImage = nil
	}
}

func (g *Game) hasNativeAudio() bool {
	return g != nil && g.model != nil && g.model.AudioVersion == assetsync.NativeAudioSchemaVersion
}

// adoptWorkspace opens the destination scene in the workspace the user was
// already using, without any of setMode's transition side effects: Develop must
// not start a build, and Music must not create an audio owner in a scene that
// has none.
func (g *Game) adoptWorkspace(mode editorMode) editorMode {
	switch mode {
	case modeMap:
		g.mode = modeMap
		g.prepareMapView()
	case modeMusic:
		if !g.hasNativeAudio() {
			return modeSprites
		}
		g.mode = modeMusic
		g.clampNativeMusicSelection()
		g.refreshNativeMusicPreview()
		g.refreshNativePerformanceSounds()
		g.initNativeMIDI()
	case modeCode:
		g.mode = modeCode
	default:
		return modeSprites
	}
	return g.mode
}

// activateScene exchanges the window's Game for the requested scene of the
// same group. Nothing is replaced until the current scene is fully saved and
// the destination has opened.
func (w *editorWindow) activateScene(name string) {
	g := w.Game
	if g == nil || g.sceneEditor == nil || name == "" || name == g.sceneEditor.Name {
		return
	}
	if blocker := g.sceneSwitchBlocker(); blocker != "" {
		g.statusMsg = blocker
		g.requestRender()
		return
	}
	if !g.saveForSceneSwitch() {
		g.requestRender()
		return
	}
	next, err := newGameAtScene(g.sceneEditor.GroupDir, name)
	if err != nil {
		g.statusMsg = "could not open scene " + name + "; the current scene is unchanged: " + err.Error()
		g.requestRender()
		return
	}
	w.publishScene(next, "scene: "+name)
}

// publishScene retires the current Game and installs the destination in the
// workspace the user was already using.
func (w *editorWindow) publishScene(next *Game, status string) {
	g := w.Game
	mode := g.mode
	if mode == modeMusic && !next.hasNativeAudio() {
		// Opening Music here would have to create a native audio document in
		// the destination. Merely switching scenes must not author assets.
		mode = modeSprites
	}
	// The candidate is sound from here on; retire the old Game and publish it.
	g.retireForSceneSwitch()
	// The button that picked this scene is still down. Hand its capture to the
	// new Game so releasing it over the destination workspace draws nothing.
	next.sceneMenu.capture = append(next.sceneMenu.capture[:0], g.sceneMenu.capture...)
	next.adoptWorkspace(mode)
	next.statusMsg = status
	next.requestRender()
	w.Game = next
	ebiten.SetWindowTitle(w.windowTitle())
}

// sceneOpener is the callback the group mutation runs while it still holds the
// group lock. It only opens the destination Game and parks it: publishing,
// which retires the live Game, happens after the mutation returned and the
// lock is gone, so nothing irreversible is done to the window while an edit
// can still be rolled back.
func sceneOpener(opened **Game) build.SceneOpener {
	return func(groupDir, scene string) error {
		next, err := newGameAtScene(groupDir, scene)
		if err != nil {
			return err
		}
		*opened = next
		return nil
	}
}

// addScene generates a new scene, appends it to the manifest and opens it. The
// current scene is saved first and only retired once the new one is open; a
// destination that fails to open takes the manifest entry and the generated
// folder with it.
func (w *editorWindow) addScene(name string) {
	g := w.Game
	if !w.beginSceneEdit(name) {
		return
	}
	var next *Game
	if _, err := build.AddScene(g.sceneEditor.GroupDir, name, sceneOpener(&next)); err != nil {
		g.statusMsg = sceneEditFailed("add", name, err)
		discardUnpublishedScene(next)
		g.requestRender()
		return
	}
	w.publishScene(next, "scene added: "+name+` - add scene("`+name+
		`") in Lua where the player should reach it, then build to check every route.`)
}

// removeScene drops the open scene from the manifest and opens a survivor. The
// scene's folder is left on disk: only group membership is removed. The open
// child's directory is handed to the mutation, which refuses the removal
// unless the manifest still binds the name to exactly that folder.
func (w *editorWindow) removeScene(name string) {
	g := w.Game
	// Check the target before beginSceneEdit saves: a pending removal that no
	// longer names the open scene must not commit that scene's assets.
	if g == nil || g.sceneEditor == nil || name != g.sceneEditor.Name {
		if g != nil {
			g.statusMsg = "could not remove scene " + name + ": it is no longer the open scene."
			g.requestRender()
		}
		return
	}
	if !w.beginSceneEdit(name) {
		return
	}
	var next *Game
	edit, err := build.RemoveScene(g.sceneEditor.GroupDir, name, g.sceneEditor.ProjectDir, sceneOpener(&next))
	if err != nil {
		g.statusMsg = sceneEditFailed("remove", name, err)
		discardUnpublishedScene(next)
		g.requestRender()
		return
	}
	status := "scene removed: " + name + ` - its folder stays on disk. Update every scene("` +
		name + `") call, which the build now reports as stale.`
	if edit.BootChanged {
		status += " " + edit.Boot + " boots first now."
	}
	w.publishScene(next, status)
}

// discardUnpublishedScene releases a destination that opened but whose edit
// then failed. It never reaches the window, so nothing else would close it.
func discardUnpublishedScene(next *Game) {
	if next != nil {
		next.closeNativePerformance()
		next.releaseSceneImages()
	}
}

// beginSceneEdit applies the switch guards and commits the open scene's edits
// before the group is mutated. A refusal leaves the editor exactly where it is.
func (w *editorWindow) beginSceneEdit(name string) bool {
	g := w.Game
	if g == nil || g.sceneEditor == nil || name == "" {
		return false
	}
	if blocker := g.sceneSwitchBlocker(); blocker != "" {
		g.statusMsg = blocker
		g.requestRender()
		return false
	}
	if !g.saveForSceneSwitch() {
		g.requestRender()
		return false
	}
	return true
}

// sceneEditFailed reports a refused membership change. What happened to the
// group on disk - nothing, or a rollback that did or did not succeed - is part
// of the error the mutation returns, which is the only place that knows.
func sceneEditFailed(action, name string, err error) string {
	return "could not " + action + " scene " + name + ": " + err.Error()
}
