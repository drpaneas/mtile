# Working on this mTile game

Start with the player's experience and the author's workflow. Follow the
project's design and the user's request. Choose the mTile editors that
fit the content, then test the behavior the change affects. A scrolling
world, a fixed-screen puzzle and a game drawn entirely in Lua can each
use a different structure.

## Understand the project

- Read the local instructions and the Lua entry in `project.json`. If
  `scenes.json` exists, find the child that owns the feature. Identify
  the renderer, clock, asset files and any persistent progress.
- For a port, compare a short playable sequence with the original.
  Record the controls, timing, layout and sound that matter to the user.
  Make intentional differences explicit before converting more content.
- Use `mtile ai api` to list the installed compiler's builtins.
  `mtile ai api print` shows a signature, renderer rules and an example.
  mTile compiles a Lua subset with signed 16.16 numbers. Check unfamiliar
  calls and bound long-running counters.

Preserve existing IDs, saves, staged changes and original source material.
Treat imports as data. Check permission before redistributing artwork,
music, captures or cartridges. Keep experiments in temporary copies.

## Choose how to author content

| If the design calls for… | Start with… |
| --- | --- |
| Painted terrain or scenery | Shared Tiles and Map Editor backgrounds. Tile 0 clears a cell. |
| Hand-placed actors or pickups | Map Objects for placement, named poses for previews and Lua for behavior. |
| A reusable still character | A named pose drawn with `pspr`. Moving it across the screen needs no clip. |
| A sequence of poses | A named clip in Animations. Use `anim` for timed playback or `animframe` for a zero-based frame chosen by gameplay. |
| Labels, counters or dialogue | `print` with a suitable preset. Copy a font in the Font Editor when glyphs or spacing need changes. |
| Music or effects | Audio Studio for PSG songs and effects, or the PCM Editor for supported imported audio. Trigger cues on game events. |

Keep each authored value in one place. For example, if the editor owns
enemy positions, spawn from its data. Keep procedural generation and
game rules in Lua. Make importers preserve subsequent hand edits.

Keep logic in `_update()` and drawing in `_draw()`. When changing clocks,
preserve movement speeds, animation timing and short button presses.
Respect the chosen renderer. For a new game, choose one that supports
the required drawing operations. Investigate compiler diagnostics before
changing the art or renderer. If a native feature falls short, explain
the tradeoff and show a small reproducer before proposing an engine change.

## If the game has a map

Keep scrolling areas continuous. For distinct, fixed screens consider
one editor room per playable screen, with stable IDs and the intended
margins. A 240 × 160 screen spans 30 × 20 tiles.

- Hand-placed objects live in `map-objects.json` beside `project.json`.
  The map-relative pixel anchor determines room ownership. An
  `objectPreviews` offset moves only the picture. Lua draws the actor.
- For numbered rooms, use `require("mtile_map_objects")` at the top
  level. `mtile_room_at(id)` returns a tile origin and an inclusive range.
  Pass each position through `mtile_room_object_index` to
  `mtile_map_object_at`. For room-local pixels, subtract eight times
  the tile origin from the anchor.
- To enable **Play Room**, list supported IDs in `rooms.playable` and
  honor a positive `mtile_preview_room` on entry. Zero means normal boot.
  Run `mtile ai guide rooms` for an optional worked example.

## If the game uses a scene group

Separate scenes when assets or lifecycles benefit from independent
ownership. Several levels can share a scene. The first manifest entry
boots the game. `editorScene` selects the default editing view.

- Linked children require Mode 0, the display clock, equal map edit
  capacities, immutable sheets and heapless Lua. Use bounded draws.
  Scene banks exclude `spr`, `sspr` and linked tiles. Small maps with
  up to 16,384 retained cells cannot use `mset`. For HUD text, draw
  the map first and use a literal color, as in `print("READY", 8, 8, 7)`.
- Share rules through static imports such as `require("shared.rules")`.
  Module locals start fresh. Reset scene-owned state in `_init()` on
  each entry and supply deterministic defaults for direct boot.
- Keep a linked PSG library in one owner scene. Author each direct-boot
  cue in the scene's Lua. Group fonts live in `shared/fonts/`. A local
  font of the same name takes precedence.
- Declare transfer kinds and save fields once. Stage data before
  `scene("name")` in `_update()`, using a literal manifest name.
  Consume the matching transfer once before `save_read` replaces the
  buffer. Document durable fields and clear transient fields before
  `save_write`.

## Verify what changed

Choose checks that would catch a mistake in this game.

- Build from the game root with `mtile build -o OUTPUT.gba .`, replacing
  the output with a temporary path. Review warnings and the selected
  renderer. Use `mtile doctor` for toolchain problems.
- For an editor workflow, change one relevant asset in a copy and
  confirm the game reflects it. For audio, listen during gameplay.
- **Play Room** includes unsaved edits. **Play Scene Only** tests direct
  boot. Both stop on an external scene request. **Build + Reload** saves
  edits and runs the full game. Test re-entry or save recovery when relevant.
- For performance, replay the same inputs with normal audio settings.
  Measure cartridge CPU, missed frames, black frames and RAM separately.
  For Mode 0 cuts, inspect per-scene BG uploads. Transfers that exceed
  VBlank use a black frame. Disable authored fades only in a test copy.

Report what changed, how to run it, what you observed and what remains
unverified. A successful build alone cannot establish visual fidelity,
audio quality or frame rate.
