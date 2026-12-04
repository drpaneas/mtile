# Mtile IDE

Mtile keeps the complete game-making loop in one resizable Ebitengine
window. Its four workspaces share the same project model:

1. **Sprite Editor** paints shared tiles and poses, and assembles named animations. Shared
   tile 0 is the map eraser; animation tile 0 is paintable.
2. **Map Editor** places sprite cells on the GBA map.
3. **Audio Studio** authors the four Game Boy hardware channels available in
   the GBA: CH1 pulse+sweep, CH2 pulse, CH3 programmable wave, and CH4 noise.
4. **Develop** combines a multi-file Lua editor, build diagnostics, generated
   Go, and the live interactive cartridge in one workstation.

Use the tabs or Tab outside a text field to change workspace. Keys `1`–`4`
also switch workspaces, except in Map Lab where they select BG0–BG3. When the
cartridge preview owns keyboard focus, press Escape before using editor shortcuts.

## Find your workflow

Learning a feature for the first time? [Choose one small game](small-games.md)
with ready artwork and a visible checkpoint, then use the controls below
when you need them.

- [Paint tiles](#sprite-controls), [register poses](#register-a-pose), or [move artwork](#copy-or-move-artwork).
- [Recolor one pose without copying pixels](#color-variants).
- [Build and preview an animation](#register-and-preview-a-clip).
- [Paint maps and select background layers](#map-painting-and-layers), or [add/delete rooms](#map-rooms).
- [Compose music and gameplay effects](#audio-studio).
- [Edit, build, and play](#develop-controls), or [inspect memory](#memory-inspector).
- [Adjust text size, preview volume, and renderer](#preferences-and-readability).

The screenshots below are actual editor renders of a 1600×1000 logical window,
captured at 2× density (3200×2000 physical pixels) with COMFORT text.
They use checked-in examples, not interface mockups. The [capture notes](media/README.md#editor-screenshots)
identify each project and explain how to regenerate them.

## Saving your work

Ctrl/Cmd+S saves project assets in the graphics/audio workspaces and the active
source document in Develop. The bottom status line reports success or a failure.
Artwork, map cells, poses, variants, and clips support Ctrl/Cmd+Z; source files
have their own undo history. Registering or editing assets is separate from
rebuilding the cartridge: use **Build + Reload** after saving to test the result.

Keep project files under version control or make backups before large asset
migrations. Undo is session history, not a replacement for a disk backup.
Avoid editing the same asset JSON externally while an editor instance has it
open: a later editor save can replace external changes.

## Map painting and layers

Choose a tile or rectangular tile stamp in **Sprite Editor → Shared Tiles**,
then open **Map Editor**. Left-drag paints the selected stamp; right-drag erases
using transparent tile 0. Poses and animation frames are not map cells, but a
[linked tile](tile-links.md) draws one wherever you paint it; Map Lab outlines
linked cells in amber and names the link in the status line.

The BG0–BG3 buttons below the map select the plane you edit. BG0 is backmost;
BG3 is frontmost. Each eye control hides that plane only in the editor composite;
it does not change the game's Lua drawing calls. Painting affects the active
plane, not every visible plane. A legacy one-plane project expands to the
four-plane format on its first material edit to BG1–BG3.

Pan with the arrow keys/WASD or middle-button drag. Scroll over the canvas to
zoom around the pointer. **ROOMS** fits the full map so its room controls are
reachable. One room is 30×20 tiles, or 240×160 pixels; the header reports the
room grid and, while selected, the room coordinates.

### Move or copy a map region

1. Choose **MOVE AREA [M]** or **COPY AREA [C]** and drag a rectangle on the active layer.
2. Drag the selected region to its destination. Move removes the source on
   successful placement; Copy keeps it.
3. To transfer to another plane, click its BG button or press `1`–`4` while
   the region is selected. Transparent source cells merge into that target.
4. Release or press Enter to commit. If another target plane has occupied cells,
   hold Shift to explicitly confirm replacing them. Out-of-bounds placement
   is rejected.
5. Ctrl/Cmd+Z undoes the completed transfer. Escape cancels placement first,
   then clears the selection; pressing it with no selection returns to painting.
   Clicking the active area-tool button also returns to painting.

See [map storage and migration](map-assets.md) and [Lua drawing order](graphics-model.md#map-contract)
when connecting authored layers to your game.

### Place scene objects

In a scene with configured object kinds, open **Map Editor** and choose
**OBJECTS [O]**. Choose a thumbnail on the right, scrolling for more
kinds. Move the pointer onto the map. The translucent picture shows where
the object will appear. Click to place, or drag an existing picture or
marker. Check the room ID and pixel coordinates in the bottom strip.
Playable rooms use an 8-pixel grid. Other rooms use 16 pixels. Drags
preserve the original anchor's offset from the grid. Press `[` or `]` to
change kinds and `F` to cycle facing.
Right-click an object or select it and press Delete to remove it.
Ctrl/Cmd+Z undoes a committed edit. Ctrl/Cmd+S saves the placements.

The eye beside **OBJECTS [O]** shows or hides all object previews, including
in **Rooms**. It leaves BG0–BG3 and the saved map unchanged. Hiding cancels
any drag and exits object editing. Press **O** to show and edit objects
again. Hover over one to read its kind, position in map pixels and facing.
**DEFAULT** means the scene chooses the direction. Hidden objects are
included in the Clear Room count and are kept unless you choose to delete them.

The scene's [object file](map-assets.md#scene-objects) stores these placements.
Use **Build + Reload** in Develop to play the edited scene.

## Map rooms

![Map Lab showing the background-layers example, a selected room, BG0–BG3 controls, and room addition buttons.](media/editor/map-rooms.png)

Follow the [room walkthrough](map-rooms.md) to move a moth
between screens and play the result without saving.

Try [Lantern Rooms](../examples/lantern-rooms/README.md) for a complete
two-room program that selects a room and places the keeper at its entrance.
The controls below edit the artwork; the lesson supplies the transition code.

Select **ROOMS** to see the numbered screens. Click once to select, or
double-click to fit a screen in the canvas. Press **G**, type a room ID and
press Enter to jump there. **Room 2 (2, 1)** means ID 2, column 2, row 1.
After adding a column to the left it becomes **Room 2 (3, 1)**.
You can also launch the editor with `-project my-game -room 2`.
For a scene group, open the group directory and pass the child's name.
For example, `mtile edit -scene meadow -room 2 my-game` opens that room
in the Map Editor. See [how to preview a room in a group](map-rooms.md#open-a-room-in-a-scene-group).

- **+ Left**, **+ Right**, **+ Up** and **+ Down** add a column or row.
  Existing room IDs follow their tiles and objects. Protected backgrounds
  keep their origin. Click **ROOMS** again to resume tile painting.
- **CLEAR ROOM** highlights the selected area and shows its tile and object
  counts. Only the active, unprotected background is checked initially.
  Check **Objects** to include them. Uncheck the background to clear just
  objects. Choose **CLEAR** to apply or **CANCEL** to keep everything.
- In an unprotected strip, **CLOSE GAP** changes the operation to **DELETE**.
  This removes the entire screen on all backgrounds, including its objects.
  Ctrl/Cmd+Z undoes the operation. Ctrl/Cmd+S saves the changes.
- **PLAY ROOM** builds the selected screen from the open scene and unsaved
  edits when the scene has [enabled room previews](map-assets.md#numbered-rooms).
  Reset restarts the preview. **Back to Map** or Esc discards its temporary
  progress and returns to the same view. The campaign save and Develop
  session stay separate.

Map cells start at zero. Column 2 begins at tile X=30 and row 2 at Y=20.
Legacy games can still use a fixed position to draw a room.

For example, drawing one room from a horizontal BG0 strip can use this fragment
inside `_draw()` after `cls(0)`:

```lua
-- room = 0 for the first room, 1 for the second, and so on.
map(0, room * 30, 0, -room * 240, 0, 30, 20)
```

The negative destination offset cancels the source-cell world offset, placing
that room at screen X=0. Your game chooses `room` and manages player spawn,
camera, hazards, and completion; adding artwork does not generate those rules.

The keyboard alternatives remain `]` to add a column on the right and `[` to
add a row below. Ctrl/Cmd with those keys shrinks the map by one room width
or height, clamped to at least one tile. Shrinking can crop artwork and
objects. It is rejected if it would remove protected tiles.

## Sprite controls

![Sprite Lab Shared Tiles view with the pixel canvas, drawing tools, palette, flags, and shared sheet.](media/editor/shared-tiles.png)

The [current picker](map-rooms.md#inspect-the-artwork) adds two view buttons
above the tiles on the right. By default, **STANDARD** keeps each 8 × 8 tile at
32 × 32 logical pixels. Each source pixel occupies a 4 × 4 square.
Resizing the window changes how many tiles you see. Scroll over the
picker to move vertically or hold **Shift** to scroll horizontally.

Click **FIT ALL** to see the entire shared sheet or current OBJ page
with square cells. Select a tile and click **STANDARD** to bring it into
view at the fixed scale. These buttons leave your selection, the drawing
canvas zoom and the saved artwork unchanged. A two-tile selection can
still be rectangular.

The Sprite Editor keeps its everyday tools in one compact rail below the
pixel canvas. Pencil and Eraser support continuous click-drag painting. Fill
recolors one connected region; Line, Rectangle, and Circle use click-drag to
set their bounds. Hold Shift while releasing Rectangle or Circle to make a
filled primitive. Right-drag always erases, independently of the selected
tool.

| Action | Shortcut |
| --- | --- |
| Pencil / Eraser / Fill | P / E / F |
| Line / Rectangle / Circle | L / R / C |
| Flip selection horizontally / vertically | Shift+H / Shift+V |
| Copy / paste selected tiles | Ctrl/Cmd+C / Ctrl/Cmd+V |
| Cut selected tiles in Poses | Ctrl/Cmd+X |
| Paste in Poses (alternate shortcut) | Ctrl/Cmd+P |
| Resize the multi-sprite selection | Ctrl/Cmd+[ / Ctrl/Cmd+] |

In Shared tiles, the top-left spritesheet cell is sprite 0, the map's permanent transparent
eraser. A lock overlay marks it in both the sheet and pixel canvas; drawing,
fill, paste, primitives, and flips cannot modify it. The dashed spritesheet
grid remains a UI overlay and is never written into the game artwork.

## Poses and animations

Start with [Moth Study](../examples/moth-study/README.md) to draw one ready
pose and then play a clip. [Moon Door](../examples/moon-door/README.md)
introduces an action's own clock separately.

Use **Shared tiles** for map scenery and simple cells drawn with `spr`.
Use **Poses** for a complete authored character or object drawn with `pspr`,
even if it never animates. Use **Animations** when a sequence of those poses
should play at a saved speed with `anim`. Read
[when to use poses and animations](poses-and-animations.md) for the decision
table and examples before implementing frame selection or object assembly in Lua.

Sprite Lab separates three jobs:

- **Shared tiles** draws the bank used by `map`, `spr`, and `sspr`. Its
  **SPRITE FLAGS · LINK** panel links the selected tile to a pose or clip, or
  unlinks it; see [tile links](tile-links.md).
- **Poses** draws character artwork and registers complete poses for `pspr`.
- **Animations** assembles registered poses into named clips for `anim`.

OBJ pages are **512×320 pixels**, containing **2,560 8×8 tiles**. Choose
**FIT ALL** for an overview of the selected page. These are ROM artwork
pages, independent of the GBA's active OBJ memory. Mode 0's streaming path
stages the active pose working set; its immutable resident alternative holds
all statically reachable pose artwork in OBJ VRAM. OAM and scanline limits
still apply to the objects actually drawn. See the
[renderer contract](render-modes.md#implemented-mode-0-subset) for exact VRAM
and transfer rules.

**PAGE+** adds another page of the same size. When fewer source tile positions
remain, it adds a smaller final page: **512×192 pixels**. The full bank holds
**65,536 source tile positions** across 25 full pages and that final page;
PAGE+ is disabled once the bank is full. Switch with the tabs/arrows and click
the selected tab to rename it. Existing sheets are repacked into this layout
while retaining pose appearance, pose IDs and clip order. Page changes,
painting, pasting and undo update immediately, without restarting the editor.

### Register a pose

![Sprite Lab Poses view with Nerdo artwork on an OBJ page and its registered-pose strip below.](media/editor/poses.png)

The page grid shows artwork without repeated name/ID labels or a permanent
colored border on every pose. Select a pose to identify it; its name remains in
**Registered Poses**, and the right-hand preview shows the complete pose.

1. Open **Poses** and choose a page.
2. Draw artwork, or copy a PNG and click **PASTE**. Its width and height
   must be multiples of eight and fit the selected page. Click to place it;
   Escape cancels. Imported colors use the project's palette.
3. Drag a rectangle around the complete pose on the page. The enlarged canvas
   at the left edits those pixels using the visible drawing/flip tools.
4. Click **REGISTER POSE**, type a name, and press Enter. Repeat for the other
   poses. The registered-pose strip lets you select and rename existing poses.

**UPDATE POSE** replaces the selected pose's tile selection. **DELETE POSE**
removes its registration and references from clips; it does not erase artwork.
Select a registered pose and click **COPY LUA CALL** for
`pspr("pose_name", x, y)`. The name resolves during the build and remains valid
when other poses are deleted or reordered. Renaming or deleting that named
pose reports a source-positioned build error. Older unnamed poses copy a
numeric call. Deleting a pose shifts later numeric pose IDs, so update any
numeric `pspr` references in Lua. Out-of-range numeric literals produce
nonfatal warnings in Develop's Problems panel and the CLI build output.
Registering a pose refers to its existing source tiles;
registering two poses over the same tiles links their pixel edits.

### Copy or move artwork

In **Poses**, drag to select a rectangle of tiles, then use Ctrl/Cmd+C to copy
or Ctrl/Cmd+X to cut. Choose a destination page, or add one with **PAGE+**.
Press Ctrl/Cmd+P, Ctrl/Cmd+V, or **PASTE** to show a movable preview. Move the
pointer over the page and click to place it; Escape cancels. The entire
selection must fit inside the destination page.

Cut leaves the original artwork in place until placement succeeds. Clearing
the source and placing the destination form one undo step; canceling keeps
the original unchanged. Existing poses follow moved tiles, keeping their
appearance and animation references. If the source changed after cutting,
the move is rejected so newer edits cannot be erased. Undo and changing banks
cancel a pending cut.

Copied tiles keep their exact palette indices. Paste prefers your copied
selection over an older clipboard image; a newly copied external image takes
priority and uses the normal PNG import. Copies are independent artwork:
edit the new tiles, then click **REGISTER POSE** to make a separate pose for
an animation clip. Copying artwork does not duplicate its pose registration.

### Color variants

A variant is a named list of palette-index replacements, not another copy of
the pose pixels. Use it when geometry is identical and only the colors differ.
Keep separate poses when the silhouette, tile arrangement, or offsets change.

![Color Variants dialog showing only the selected Nerdo pose's used colors, their replacements, and original/recolored previews.](media/editor/color-variants.png)

1. In **Poses**, select a pose from **Registered Poses** and click **COLOR VARIANTS**.
2. Click **NEW**, enter a unique name such as `alternate`, and press Enter.
3. The middle column lists only opaque colors used by the selected pose.
   Click a replacement's **CHANGE** button, then choose its new color. The full
   palette appears only while choosing a replacement.
4. Compare **ORIGINAL** and **VARIANT** previews. Selecting a color's original
   index resets that row; source pixels are never repainted.
5. **COPY** duplicates the selected variant under a new name; **RENAME** changes
   its name; **DELETE** removes it. **SAVE** or Ctrl/Cmd+S persists the project;
   **CLOSE** exits the dialog. Escape first closes a picker or naming action,
   then the dialog. Scroll to reach additional variants or used colors.

Variants are project-wide. The selected pose filters which rows are visible;
it does not limit the variant to that pose. Another pose using the same source
color will receive the same replacement when drawn with that variant. Color 0
stays transparent and is excluded from the replacement editor.

```lua
function _draw()
  cls(0)
  pvariant()                 -- original colors
  anim("idle", 40, 60)
  pvariant("alternate")
  anim("idle", 120, 60)      -- same geometry, different colors
  pvariant()                 -- avoid affecting later pose draws
end
```

`pvariant` affects subsequent `pspr`/`anim` calls and stays active across frames
until reset. It does not recolor `spr` or maps. Prefer names in Lua: numeric
variant IDs are 1-based and can change after deletion. Update Lua after renaming
or deleting a referenced variant; an unknown literal name fails the build.

Mode 0 can share 4bpp pixels with separate hardware palettes when its static
proof succeeds. Mode 4 compiles recolored artwork, so RAM/ROM savings differ
by renderer; this feature does not promise universal compression. See
[exact limits and fallback conditions](render-modes.md#pose-color-variants-pvariant).

To replace older recolored pose copies safely, keep the original assets until
you have changed the Lua and clip references, rebuilt, and checked every color
state. **DELETE POSE** only removes registration; it does not erase leftover
pixels. Removing unused artwork is a separate edit. Shared-sheet graphics may
still be referenced by map cells or `spr`; do not erase them merely because a
similar pose appears in the OBJ bank.

### Register and preview a clip

![Animations workspace showing Nerdo's saved idle clip, ordered frames, FPS, loop controls, and pose preview.](media/editor/animations.png)

1. Open **Animations** and create a **NEW CLIP**. Name it, for example `idle`.
2. Open the pose dropdown, choose a registered pose, and use **ADD POSE**.
   The picker includes poses from every page. Repeat to build the sequence;
   a pose may appear more than once.
3. Reorder entries with the move controls. Removing an entry changes only this
   clip; it does not delete the registered pose or its artwork.
4. Set **FPS** and **LOOP**, then use **PLAY / PAUSE** or **STEP** to preview.
   A clip with Loop off stops on its final pose.
5. Click **REGISTER CLIP** to save it for game code. **SAVE CLIP** saves later
   changes. Ctrl/Cmd+S saves the whole project as well.

To draw the saved `idle` clip at its configured speed:

```lua
function _draw()
  cls(0)
  anim("idle", 100, 60)
end
```

The call draws the correct pose automatically using the game clock. To restart
an action independently for one character, store its start time and pass elapsed
seconds as the sixth argument:

```lua
-- When the character starts this action:
started = time()

-- In _draw():
anim("punch", x, y, false, false, time() - started)
```

The preview heading shows the clip's calculated width and height in pixels.
This area encloses all its poses and updates as you edit the clip. The optional
fourth/fifth arguments flip horizontally/vertically inside that fixed area:
`anim("idle", 100, 60, true)` faces the other way without changing the position.
mTile calculates the adjustment automatically when building; do not add a
width offset yourself. Standalone `pspr` calls use their pose's calculated area.
Use Loop off
for actions that should hold their final pose. Clips are saved in
`assets/animation.json`; builds compile their names, ordered pose IDs, speed and
loop behavior. See [the API reference](reference.md) for precise semantics.

### Tile reuse

**TILE REUSE** shows unique tile patterns and pixel-ROM savings. Select a tile
and enable **HIGHLIGHT MATCHING TILES** to mark equal cells, their page tabs,
and registered poses. Builds automatically store identical nonblank 8×8 pixel
patterns once and omit blank patterns. Editable copies remain independent;
poses referencing the exact same source tile share edits.

A full page fits 48 rectangular 40×80-pixel poses (12 across, four down).
Thirty such poses fit on one page per hero, so six pages comfortably hold six
heroes with 30 poses each. Animation clips can use poses from any page.

## Preferences and readability

Open **Preferences** with Ctrl/Cmd+`,`; **DONE** or Escape closes it.

![Preferences showing preview audio volume, autosave before build, interface text size, and project renderer.](media/editor/preferences.png)

| Setting | What it changes |
| --- | --- |
| Preview Audio | Desktop music, audition, metronome, and cartridge preview volume. Default 80%. It does not change the cartridge's saved sound levels. |
| Autosave Before Build | Default ON. Saves dirty source before building. OFF refuses dirty builds so you cannot accidentally test stale disk contents. |
| Interface Text | COMPACT, COMFORT (default), or LARGE. Changes editor labels and source font metrics without changing game pixels. |
| Project Renderer | AUTO, MODE0, or MODE4 for this project's builds. Forced Mode 0 rejects unsupported call shapes; AUTO can fall back to Mode 4. |

Use Ctrl/Cmd+`+` or `-` to change text size and Ctrl/Cmd+`0` to return to
COMFORT. Source uses JetBrains Mono with pixel hinting and an integer character
grid; increasing text size can help on dense displays. A horizontal scrollbar
can hide the start of every line: drag it fully left before assuming characters
are missing from the file.

The editor uses a clean, still interface. Older effect-level preferences are
normalized to CLEAN; there is no current F6 effect-cycle or Settings button in
the top-right corner. Teal indicates ordinary selection, while audio channel
colors identify CH1–CH4. Recording, errors, and build status have their own
meaningful colors.

Editor preferences live in the OS user configuration directory under
`mtile/editor.json`; renderer policy belongs to the project's `project.json`.
**RESTORE DEFAULTS** resets editor preferences, including volume and text size.

## Audio Studio

![Music Lab displaying the audio-gb-melody song, channel rail, piano roll, sound inspector, and song arrangement.](media/editor/audio.png)

Use **MUSIC** for songs or **SFX** for standalone gameplay effects. Select a
channel at the left, place notes in the center, and adjust that channel's
instrument at the right. The strip below the grid arranges song parts or lists
SFX. **PLAY**/Space auditions; **STOP** ends playback or recording.

For a first effect, choose **SFX**, select a hardware channel, create an effect
with **+**, draw its notes, and save. The library card shows the exact stable
`sfx(id)` call to use in Lua. For a first song, select **MUSIC**, create/select
a song in the header, place notes, add parts with **+ NEW**, and save; start it
from `_init()` with `music(id)`.

Read the [Music Lab walkthrough](audio/editor.md) for note lengths, snap,
selection, presets, arrangement, MIDI, recording, and retained takes. The
[audio API](audio/api-v2.md) explains IDs and channel ownership. Preview volume
is separate from the game's instrument volume: adjust saved envelopes/wave
levels to balance effects against music, and use priority to decide which
sound may take a shared hardware channel.

## Develop controls

![Develop workspace with Nerdo Lua source, project files, build controls, diagnostics, and the cartridge preview before its first build.](media/editor/develop.png)

1. Open a file from the project tree or Ctrl/Cmd+P. The active tab names the
   document; its dirty marker means changes have not been saved.
2. Edit Lua, save with Ctrl/Cmd+S, and click **BUILD + RELOAD** (Ctrl/Cmd+R).
3. Follow the **Build** log. If the build fails, read **Problems** and fix the
   reported file/line. Successful builds reload the embedded cartridge.
4. Click the cartridge screen to play. Press Escape to return input to code.
5. **RESET** restarts the loaded cartridge; **STOP** ends it. Building again
   compiles the current saved project and replaces the preview.

The build stops if source or asset changes cannot be saved. While a replacement
build is pending or has failed, the running cartridge is marked **PREVIOUS BUILD**.
The Build panel shows the latest attempt and its error separately.

### Edit a scene group

Open the directory with `scenes.json`. The **SCENE** menu lists the
children in manifest order. Switching scenes saves the open child and
keeps the current workspace. **Add Scene** appends a new child.
**Remove Current Scene** removes the manifest entry after confirmation
and keeps the folder on disk. Update any Lua calls that name a removed scene.

Choose how much of the game to run.

| Control | Starting point | Saves your edits? | Follows a transition to another scene? |
| --- | --- | --- | --- |
| Map Editor → Play Room | Selected playable room | No | No |
| Develop → Play Scene Only | Open scene's normal entry | Yes | No |
| Develop → Build + Reload | First scene in the group | Yes | Yes |

The two single-scene previews show the destination when the scene exits.
See the [scene authoring conventions](render-modes.md#scene-authoring-conventions)
for initialization, shared modules, audio and saved progress.

### Export a release ROM

Use **Export .gba** under the preview to build a release cartridge for hardware
or sharing. Choose the destination, then use **Show in Folder** to find the
result. Build + Reload uses its own temporary debug ROM, so testing changes
does not replace your export.

Open a Lua file directly under `lessons/` and choose **Run Lesson** in the
source tab bar. The preview labels the lesson it is running. **Build + Reload**
reruns the selected lesson, and **Back to My Game** reopens the project's main
entry and restarts the game. Both use the current Lua buffers and saved assets.
**Export .gba** builds the main game.

Open **Playtest** under the source editor to pause the live cartridge or
advance it by one GBA display frame. **Checkpoint** captures the current
moment and pauses. **Restore** returns to that moment without advancing a
frame. A replacement cartridge starts with its own checkpoint space.

**Record Input** restarts from the preview's initial emulator state and gives
the game keyboard focus. Play the sequence, then select **Stop Recording**.
Recordings hold up to 3,600 display frames. **Replay from Start** applies the
same sequence to the current ROM, including after **Build + Reload**, and
pauses at the end. The recording stays in this editor session.

The screenshot intentionally shows the state before a ROM has been built;
**BUILD A CARTRIDGE TO PLAY** is an instruction, not a broken preview.

| Action | Shortcut |
| --- | --- |
| Save active source / save all open sources | Ctrl/Cmd+S / Ctrl/Cmd+Shift+S |
| Quick-open a project file | Ctrl/Cmd+P |
| Build and run | Ctrl/Cmd+R |
| Reload file changed on disk | Ctrl/Cmd+Shift+R |
| Find | Ctrl/Cmd+F |
| API completion | Ctrl/Cmd+Space |
| Open the pose or clip at the cursor | Open Asset / F12 |
| Undo / redo | Ctrl/Cmd+Z / Ctrl/Cmd+Shift+Z |
| Copy / cut / paste / select all | platform-standard shortcuts |
| Indent / outdent selection | Tab / Shift+Tab |
| Format leading indentation | INDENT button / Shift+Alt+F |
| Move by word | Alt/Option or Ctrl/Cmd + arrow |

Double-click selects a word; triple-click selects a line. Shift-click extends
the selection. Dragging beyond the viewport scrolls it; wheel scrolling stays
where you put it until an editing/navigation command reveals the caret.
Shift+wheel scrolls horizontally. **INDENT** changes leading whitespace only,
preserving strings, numbers, and program logic, and is reversible with one Undo.

The project tree reflects real files. Static top-level `require("module")`
declarations resolve relative to the requiring file and then `src/`; missing
modules, traversal, absolute paths, and dependency cycles fail the build with
the source location. Each Lua document keeps its own cursor, selection, scroll,
undo, and dirty state. Saving uses an atomic replacement and refuses to
overwrite a file changed by another program until it is explicitly reloaded.

Develop's source badge reports `GLOBALS n / 256` from the complete explicit
`require` graph, including dirty text in every open document. The badge warns
at 224 fields, marks 256 as full, and blocks builds above the runtime limit.
Output lists each distinct persistent name and its first source position;
Problems lists every name beyond the limit. Top-level `local` state counts
because it persists in the generated game, while function locals, parameters,
loop variables, and fields inside a state table do not consume global slots.

Offsets are Unicode rune positions, so cursor movement and selection do not
split UTF-8 characters. Parser diagnostics use the same Lua parser as the
build, so a reported syntax error is not a separate linter's approximation.

In the first quoted argument to `pspr` or `anim`, Develop suggests names from
the current project with thumbnails. Choose one with the mouse or with the
arrow keys and Enter. Place the cursor inside a complete name and select
**Open Asset** to edit that pose or clip in Sprite Lab.

Problems, Lint, Output, Build, Runtime, Watches, Memory, and Generated Go are real bounded views.
Text panels wrap long messages without discarding their tails. Use the mouse
wheel, scrollbar, Page Up/Down or arrow keys to read every wrapped row. Drag to
select text; Cmd/Ctrl+A selects the entire panel, and Cmd/Ctrl+C copies the
selection (or the entire panel when there is no selection). **COPY ALL** copies
the full original text, including off-screen lines, without inserting visual
wrap breaks. Selection uses Unicode rune offsets and survives window resizing.
Panel focus is read-only: typing, cut and paste cannot change Lua source. Escape
returns keyboard focus to code; Cmd/Ctrl+S still saves the active document.
Click a Problems message or press Enter there to open its diagnostic source.

Generated Go is the exact build artifact and receives Go syntax color rather
than pretending to be editable Lua.

### Effective mTile checks

Open **Develop → Lint**, next to Problems, to review the same
[MTile Lint rules](lint.md) used by the command line. The editor checks the
configured entry and its `require()` graph in the background after edits,
including unsaved text in every open Lua document. It does not save buffers,
build a ROM or restart the running cartridge. Older results disappear as soon
as you edit and are discarded if a newer source revision has replaced them.

Advice appears with the original source lines, an explanation, its tradeoff
and a **Docs** link. Click a blue source/location row, or select it with the
arrow keys and press Enter, to open that exact file and position. For MTL008,
the first call, replacing call and replacing write are independently
navigable. Existing dirty documents keep their text and undo history.

Use **Show context notes** inside the panel to reveal conditional allocations
and recognized pool fallbacks. Notes explain context; they are not proven
optimization mistakes. Advice highlights the Lint tab and stays separate
from compiler/renderer errors in Problems, so it does not block Build + Reload.
An empty advice list is not a guarantee that the game meets its frame budget.

**Docs** opens the explanation in your browser. A source checkout with a built
learning website uses the local HTML guide; other installations open the
repository documentation. The panel retains its usual scrolling, selection
and **COPY ALL** behaviour. It grows at larger window sizes while retaining
the cartridge preview, and scrolls at the minimum supported size.

### Memory inspector

After **Build + Reload**, open **Memory** in the Develop debugger. The panel
grows to show the report while keeping the cartridge preview visible; scroll
inside it for details at smaller window or larger text sizes.

- **Cartridge / ROM** shows the complete built ROM and remaining space under
  mTile's 32 MiB ROM limit. This is a build limit, not a measurement of a
  physical cartridge's chip. ROM holds code and assets; it is separate from
  working RAM.
- **Pose library** shows registered poses/clips, actual linked OBJ pixels,
  and linked pose/clip/index arrays. Tile dedup compares painted source cells
  with unique pixel patterns; blank page capacity does not count as artwork.
  The array total excludes anonymous clip-name strings and alignment gaps.
- **Loaded now / pose cache** reports cached OBJ pixel bytes, cached windows,
  and the first four cached pose names/IDs, followed by a count if more remain.
  A cache window can retain a pose after the game stops drawing it. These are
  cache entries, not a list of currently visible characters.
- **OBJ upload / frame** is the actual number of OBJ tile bytes transferred
  in the latest completed presentation, including other sprites and any gaps
  inside a combined transfer. It excludes OAM. An unchanged pose can remain
  cached with **0 B** uploaded.
- **Runtime RAM** shows linker-measured main RAM (EWRAM) and fast RAM (IWRAM)
  use/headroom, including runtime state and reserved stacks. Pose staging is
  already included in these totals.
- **Why stream poses?** compares the unique artwork bytes that an
  all-artwork-in-RAM design would need with the actual linked pose staging
  buffer. It is an artwork-only comparison, not a second build or a measured
  total-game RAM saving. Other RAM and OBJ VRAM are excluded. No net saving is
  claimed for shared-sheet poses, absent buffers, or a library smaller than
  the staging allocation.

For example, Nerdo stores 10,752 bytes of unique OBJ pixels in ROM but reserves
only 2,816 bytes for pose staging. Its four idle poses retain 2,624–2,816 bytes
in OBJ VRAM as the clip advances; unchanged frames upload none. Keeping all
unique artwork in a RAM buffer would require 7,936 more bytes than that staging
buffer. Separately, merging identical source cells saves 64 bytes of pixel ROM.
These savings concern different memory pools and must not be added together.

Build figures belong to the running preview or the last successful build, not unsaved artwork. Live
pose names are matched only to that same preview generation. Missing/older
telemetry and pending uploads are labeled unavailable rather than shown as
zero. Mode 4 explains that poses draw from ROM into the bitmap framebuffer;
it does not report a nonexistent hardware OBJ cache.

The cache scan and telemetry are preview-only. Native verification preserves
the release ROM byte-for-byte and checks actual LCD frame cadence as well as
pixel identity. See the [native debugger evidence](benchmarks/render-modes/pose-memory-debugger-v1/report.json).

The Runtime view receives live mGBA diagnostics, preview startup messages,
and mTile runtime failure messages. Lua memory failures also appear in
Problems with a suggested next step. Messages are bounded and belong to one
preview session, so stopped cartridges cannot write into a newer build's log.
Resetting or rebuilding allows the same failure to be reported again.

Logging is enabled only in editor preview ROMs. It covers mTile's explicit
runtime checks and startup failures; arbitrary TinyGo panics are not captured.
TinyGo 0.42's `mgbadebug` tag is currently incomplete for GBA, so mTile writes
directly to the emulator's debug registers while keeping its normal startup.

Building is asynchronous, so the UI remains responsive. A newer build or Stop
invalidates any older pending result; a late build can never replace the
cartridge the user most recently requested. Build + Reload selects the Build
view immediately, and the bezel banner keeps the current build/preview state
visible while the log fills below.

| GBA control | Keyboard |
| --- | --- |
| D-pad | Arrow keys |
| A / B | Z / X |
| Start / Select | Enter / Backspace |
| L / R | A / S |
| Rebuild and reload | Ctrl/Cmd+R |
| Release game input | Escape |
| Stop cartridge | Stop button |

The embedded game display uses nearest-neighbor scaling of the actual
240×160 emulator frame. Editor text and the game image have separate rendering
paths; changing interface text size does not resize the game framebuffer.

The inspector reads real VCOUNT/input state, CH1–CH4 PSG registers, frame/update/
draw counters, and a bounded set of named top-level Lua globals from a fixed
debug mailbox. The build's linker map supplies static/preallocated EWRAM,
remaining EWRAM headroom, and IWRAM use beside the live CPU budget. The host
audio queue is explicitly a desktop-preview transport; its startup grace
period is excluded from actionable dropout counts. Debug telemetry is included
only in editor preview builds and is absent from normal release ROMs.

Heap telemetry is separate from linker-measured EWRAM. `HEAP` is the current
bump-allocation cursor and can include unreachable garbage; `LIVE` is the byte
count retained by the most recent collection, while `PEAK`, `HANDLES`, and `GC`
show the largest observed live set, occupied handle slots, and collection
count. Health colour is based on `LIVE` after the first collection. A terminal
collector failure is shown in red, including `HEAP OOM` when the reachable
graph plus a requested allocation cannot fit in one 56 KiB semispace. Arbitrary
locals and source breakpoints are not claimed.

## Emulator architecture

The Develop surface does not contain a second Go-written emulator and does not
embed mGBA through cgo. The editor starts a hidden `mtile-player` process
built against the pinned mGBA core. A small versioned binary protocol carries
the GBA key mask to the helper and returns one 240×160 RGBA frame, 48 kHz stereo
PCM, hardware registers, and the bounded debug mailbox. Ebitengine owns the
only visible window and audio device.

This process boundary isolates native crashes, keeps mGBA headers out of the Go
application, and makes helper replacement explicit. The source, version, and
MPL notice are documented in [third-party/mgba.md](third-party/mgba.md).

## Release dependency policy

The [desktop download](getting-started.md) includes the editor, Coin Quest,
the `mtile` CLI, the mGBA preview player, the Go and TinyGo toolchains, the
embedded GBA runtime, and their license notices. Playing, rebuilding Lua
and exporting a ROM all work offline. The operating system provides desktop
graphics and audio. For the CLI location on each platform, see
[Use mtile in a terminal](getting-started.md#use-mtile-in-a-terminal).

Maintainers create platform bundles with
[`scripts/release/build-bundle.sh`](../scripts/release/build-bundle.sh).

## Cartridge font

Open **FONT** in the top bar to choose a project font, type a live preview,
copy a preset, or create a blank fixed-size bitmap font. Greek, German and
combined presets are included. **SAVE PROJECT** persists the selection and
artwork; rebuild to use it in the game. See the illustrated [font guide](fonts.md).
