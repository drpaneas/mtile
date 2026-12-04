# Mtile reference

[Documentation index](README.md) · [Getting started](getting-started.md)

Command flags, project structure, and the supported Lua language. For your first
ROM, follow the getting-started guide; for a working project, browse the
[examples](../examples/README.md).

- [Command examples](#command-examples)
- [Commands and options](#commands)
- [Project layout](#project-layout)
- [Game loop](#game-loop)
- [Input](#input)
- [Drawing](#drawing)
- [Audio](#audio)
- [Lua dialect](#lua-dialect)
- [Built-in functions](#built-in-functions)

## Command examples

These examples use `./mtile` from the folder containing the executable.
If you installed mTile on your `PATH`, use `mtile` in its place.
Run `./mtile -h` for the command list or `./mtile edit -h` for editor options.

### Create, edit and build a game

Choose a new folder name. The Coin Quest starter gives you a playable
game to open right away.

```bash
./mtile doctor
./mtile new -template coin-quest my-game
./mtile edit my-game
```

In **Develop**, choose **Build + Reload** to play. Save your edits and
close the editor before continuing in the same terminal.

```bash
./mtile lint my-game
./mtile build -o my-game/preview.gba my-game
```

`lint` reports opportunities to improve the Lua code. `build` writes
the ROM to the path after `-o`. Omit `-o` to write `my-game/game.gba`.

### Open a scene or jump to a room

For an existing scene group, pass the **folder containing `scenes.json`**
as the last argument. For example, if `my-puzzles` has a scene named
`dungeon` and that scene has a Room 40, run

```bash
./mtile edit -scene dungeon -room 40 my-puzzles
```

This opens the Map Editor, selects Room 40 and zooms to it. Use the
scene name from the manifest and a room ID from that scene. The ID
stays with the room when its row or column changes.

| To open… | Run… |
| --- | --- |
| The group's default editing scene | `./mtile edit my-puzzles` |
| A particular scene | `./mtile edit -scene dungeon my-puzzles` |
| The same group and room using the editor executable directly | `./mtile-editor -project my-puzzles -scene dungeon -room 40` |

For a standalone game, omit `-scene`. Try this from the repository root
to see the second screen of [Lantern Rooms](../examples/lantern-rooms/README.md).

```bash
./mtile edit -room 2 examples/lantern-rooms
```

Lantern Rooms handles entry in Lua and leaves **Play Room** disabled.
To visit the second room in the game, choose **Develop → Build + Reload**
and walk right through the doorway.

Put options before the folder in `mtile edit`. Quote paths containing
spaces. If the editor looks for `assets/spritesheet.json` in the current
directory, check the project path. The direct `mtile-editor` command
needs `-project` to open a different folder.

**To play from the selected room** in a game that supports it, click
**Play Room**. To enable it, list the ID in `rooms.playable` in
`map-objects.json`, add `require("mtile_map_objects")` at the top of
the Lua entry and use `mtile_preview_room` on entry when it is positive.
The preview includes unsaved edits and
leaves the campaign save alone. For the full game, use **Develop →
Build + Reload**. See the [room walkthrough](map-rooms.md) and
[room setup in Lua](map-assets.md#numbered-rooms).

### Look up a Lua call or share the AI guide

```bash
./mtile ai api print
./mtile ai guide
./mtile ai init my-game
```

The first two commands display help. The last installs instructions
in the game folder. See [Using mTile with an AI assistant](ai.md) for
more examples and how to keep existing instructions.

### Work with audio or an external editor

From the repository root, render song 0 from the
[Game Boy song example](../examples/audio-gb-song/README.md), then open
`preview.wav` to listen.

```bash
./mtile render-audio -song 0 -o preview.wav examples/audio-gb-song
```

| Task | Example |
| --- | --- |
| [Import a module and a sound effect](audio/samples.md) with `mmutil` installed | `./mtile import-audio -project my-game theme.xm jump.wav` |
| Configure an external editor to launch the Lua language server | `./mtile lsp my-game` |

Replace the audio filenames with your own. Importing writes assets to
the project. The language server communicates over standard input and
output and waits for requests from the external editor.

## Commands

Use the [CLI included with the desktop download](getting-started.md#use-mtile-in-a-terminal).
In the examples below, `project-dir` is the path to the folder containing
your game's `project.json`. Quote paths containing spaces.

```
mtile doctor [options]
mtile new   [options] project-dir
mtile build [options] project-dir
mtile lint  [options] [project-dir|entry.lua]
mtile import-audio -project project-dir [options] audio-file ...
mtile edit  [options] project-dir
mtile ai init [project-dir]
mtile ai guide [rooms]
mtile ai api [name]
mtile render-audio [options] project-dir
```

`new` writes a native project and refuses to overwrite an existing directory.

`doctor` checks the ROM toolchain, reports each failure with a suggested fix,
and exits nonzero if setup needs attention. It takes no project directory.
Use `-tinygo` to select a compiler as with `build`. It does not validate
graphics/audio availability or compile a ROM.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-template` | `blank` | `blank` or `coin-quest`, a playable game with four lessons; Coin Quest needs a sheet at least 24×8 pixels |
| `-width` | 240 | Sprite-sheet width in pixels |
| `-height` | 160 | Sprite-sheet height in pixels |
| `-map-width` | automatic | Map width in 8x8 cells; normally 30, or no map if the sheet has no complete cell |
| `-map-height` | automatic | Map height in 8x8 cells; normally 20, or no map if the sheet has no complete cell |

`build` transpiles `game.lua`, embeds the assets, and links a ROM.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-o` | `project-dir/game.gba` | Output ROM path |
| `-tinygo` | managed bundle, then `PATH` | TinyGo executable |
| `-runtime` | checkout or embedded runtime | Runtime module directory |
| `-keep-work` | off | Keep the temporary generated Go workspace |
| `-renderer` | project setting | One-build override: `mode4`, `mode0`, or `auto` |

`lint` reads the configured Lua entry and its `require()` graph, reporting
[Effective mTile opportunities](lint.md) without building or changing a ROM.
It accepts `-format text|json`, `-strict` (fail when advice is present), and
`-disable MTL001,MTL003` (exclude named rules for the whole analysis).
`-include-notes` shows conditional allocation and reuse-fallback context;
these notes do not fail `-strict`. Text reports include source/caret frames
and documentation URLs. `-docs-url` selects a rendered guide base URL.
With no input it checks the current directory. Advice requires review;
an empty report does not establish renderer eligibility or a frame budget.

`edit` opens the Ebitengine IDE. Audio Studio is one native four-channel Music
Lab: its piano/drum editor, CH1–CH4 hardware inspector, live-performance
controls, retained takes, and named song order remain visible together.
Develop is a multi-file Lua workstation with a real project tree, document
tabs, quick-open, selection, undo/redo, search, completion, syntax color, live
parser diagnostics, generated-Go inspection, structured build output, and a
persistent interactive mGBA preview. Its inspector reads the real PSG
registers, CPU cycles, linker-measured EWRAM/IWRAM use, and bounded debug
mailbox from the running cartridge; it does not invent CPU, memory, channel,
or watch values. Host audio buffering is labelled separately from cartridge
audio so a PSG-only game is never presented as using Direct Sound PCM.

Click the tabs or use Tab outside text fields to switch workspaces. Keys
`1` through `4` switch workspaces except in Map Lab, where they select BG0–BG3. Saves
go to disk on mode switch, Ctrl/Cmd+S, normal quit, and—when enabled—before a
build. The editor uses a clean, still shell. **Preferences** (Ctrl/Cmd+`,`) stores
preview volume, autosave-before-build, and compact/comfort/large interface
text; project renderer policy is saved in `project.json`. Legacy effect settings
normalize to CLEAN. See the [IDE guide](ide.md) for controls and architecture.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-editor` | auto | Editor executable |
| `-scene` | `editorScene` or first scene | Scene name from the group's `scenes.json` |
| `-room` | no selection requested | Select and zoom to an existing room ID in the Map Editor |

`render-audio` runs the same four-channel software PSG renderer used by the
Music Lab Play button and writes a deterministic 16-bit WAV. It is useful for
checking a song without a GBA, comparing editor output, or attaching an audio
preview to a review.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-o` | `project-dir/music-preview.wav` | Output WAV path |
| `-song` | 0 | Song ID to render |

## Project layout

`project.json` can set `"mapEditCapacity": 512` for a streamed map with
a known edit bound. The default is 4,096 sparse slots. The smaller overlay
uses 4 KiB of EWRAM and admits up to 384 distinct edited cells, subject to
the same probe limit. Existing cells can still be updated at capacity.
This setting has no effect on maps stored fully in EWRAM.


```
mygame/
├── game.lua
├── src/                         # optional required Lua modules
│   └── player.lua
├── project.json                 # palette, renderer policy, optional Lua entry
└── assets/
    ├── spritesheet.json         # 8bpp pixels, 8x8 sprite cells, flags
    ├── objsheet.json            # optional pose pixel bank
    ├── poses.json               # optional pose recipes and color variants
    ├── animation.json           # optional OBJ page layout and named clips
    ├── map.json                 # legacy BG0 grid or versioned BG0-BG3 planes
    ├── palettes/
    │   └── aurora.json          # 16 or 256 RGB15 colors
    └── audio/
        ├── settings.json        # Game Boy PSG output settings
        ├── sounds.json          # typed CH1–CH4 hardware sounds
        └── music.json           # clips, sections, and songs
```

Sheet and map sizes are project data. There is no shared sheet/map address
space: `sset` never writes map cells, and `mset` never writes sheet pixels.

Authored JSON must contain one complete value with valid UTF-8 text and unique
object keys. Duplicate keys, including escaped spellings or case aliases of
the same recognized field, are rejected with a file-specific error instead of
silently replacing a value. The editor writes valid JSON automatically.

Unknown fields in `project.json`, palettes, both sprite sheets, poses, maps,
animation workspaces, and tile links survive loading and saving, including
fields on nested records. Their JSON values and numeric precision are retained;
formatting and key order may change. Editing or clearing a recognized field
takes precedence over its original value. Metadata follows retained records
through undo/redo, resizing, and reordering; explicitly deleting a record also
deletes its metadata. An otherwise empty asset file is kept when it contains
unknown fields.

Unknown data has no runtime meaning to this version of Mtile, and references
inside it cannot be remapped automatically. OBJ sheet resizing refuses to trim
a tile with unknown metadata, and OBJ page normalization fails if it would
discard a page with unknown fields. Existing schema-version checks still apply.
Audio files retain their strict schema and reject unknown fields.

Projects contain one shared sheet and either a legacy BG0 map or four versioned
BG0-BG3 planes. The Map Editor selects and hides planes like a layer stack;
`map()` draws every non-empty authored plane, while every non-empty
`map(bg, ...)` call uses its first argument as the selected plane. Old
positional calls migrate by prefixing the intended BG number. Map data access
similarly accepts `mget(bg,x,y)` and `mset(bg,x,y,id)`, while the legacy shorter
forms remain exact BG0 aliases.
See the [graphics model](graphics-model.md) and
[map asset schema](map-assets.md) for ordering, migration, masks,
parallax, mutation, and Mode 0 BG/OBJ behavior.

Generated games whose Lua source never calls `sset` compact the sprite sheet
by 8x8 cell: only non-empty cells are copied into EWRAM, and a two-byte index
preserves every declared sprite ID. Empty or unused capacity therefore costs
two bytes per ID instead of 64 pixel bytes. If any function calls `sset`, the
build automatically emits the traditional complete mutable EWRAM sheet;
`sget` and `fset` do not require that copy. This selection is exact because
the dialect has no first-class functions or dynamic builtin lookup.

A compact sheet can contain at most 65,535 non-empty cells (the existing map
ID limit is 65,536 cells including empty ID 0). `spr`, `sspr`, `map`, and
`sget` preserve logical sheet coordinates; the compact representation is an
internal build/runtime detail.

## Pose sprites and animation storage

Choose `spr` for simple cells from the shared spritesheet, `pspr` for a
complete authored character or object, and `anim` for an ordered, timed
sequence of poses. A pose can be static; it does not need an animation clip.
See [when to use poses and animations](poses-and-animations.md) for the
decision table, editor workflow, and gameplay examples. A
[linked tile](tile-links.md) makes `map()` draw a pose or clip wherever the
tile is painted.

`pspr(name_or_id, x, y [, flip_x [, flip_y]])` draws a pose in
`assets/poses.json`. Prefer a literal name such as `pspr("hero_idle", x, y)`:
the build resolves it to the current zero-based index before renderer analysis,
without runtime lookup or name storage. Names are case-sensitive and must be
string literals, optionally parenthesized; generated symbols and dynamic string
lookup are not supported. Renaming or deleting a referenced name fails the build
with `PSPR_UNKNOWN_POSE`, its source position, and a close spelling suggestion
when available. Other poses can be deleted or reordered without changing this
reference. Each pose lists 8x8 tile IDs, pixel offsets from its origin,
and optional per-part flips. Call-level flips mirror inside the pose's calculated
tile bounds, keeping that rectangle in place at the same `(x, y)`. Missing or
out-of-range numeric IDs draw nothing. Provably out-of-range numeric literals
emit nonfatal `PSPR_ID_OUT_OF_RANGE` build warnings after the normal signed
16:16 conversion. Numeric references can still select the wrong pose after
library edits; those in-range mistakes cannot be diagnosed. Camera, painter order, palette, and transparency
follow the renderer contract.

When `assets/objsheet.json` exists, pose IDs reference tiles in that animation
sheet; otherwise they reference the shared spritesheet. `spr`, `sspr`, `sget`,
`sset`, and map flags continue to use the shared sheet. The separate object bank is immutable during gameplay and remains in compact
ROM in both renderers. Without it, poses read the shared sheet, whose runtime
pixels can be changed by `sset`.

The editor organizes this bank into 512×320-pixel OBJ pages (2,560 tiles).
`PAGE+` adds full pages until only 1,536 of the 65,536 source slots remain,
then adds a final 512×192 page. Page size is an authoring layout, not a live
GBA VRAM allocation.
`assets/animation.json` stores page rectangles and registered clips with names,
ordered global pose IDs, speed (1–60 FPS), and optional `loop` (default `true`).
Changing a clip's order does not change pose IDs.

`anim(name, x, y [, flip_x [, flip_y [, elapsed_seconds]]])` draws the current
frame of a registered clip using the pose renderer. For example:

```lua
function _init()
 attack_started = time()
end

function _draw()
 cls()
 anim("idle", 40, 80)
 anim("attack", 160, 80, true, false, time()-attack_started)
end
```

Flipping needs no manual width or position adjustment:

```lua
anim("walk", 100, 60, facing_left)
```

The build calculates one fixed rectangle enclosing the local 8×8 part bounds
of every pose in the clip. Both flip directions mirror inside that rectangle,
so changing to a narrower frame does not move the flip axis. A standalone
`pspr` uses just its own pose's bounds. These bounds include tile padding and
authored offsets, including negative offsets; they do not depend on where the
artwork is stored on an OBJ page. Unflipped coordinates are unchanged.

The generated ROM tables store the horizontal and vertical adjustments
(`min + max` on each axis). Gameplay performs no bounds scan or allocation,
and a flip alone does not reload resident OBJ tiles. Bounds are regenerated
when poses or clips change and the game is rebuilt. Existing games that added
manual flip offsets must remove those offsets when rebuilding with this version.

Without `elapsed_seconds`, clips advance from the shared game update clock at
their saved FPS; changing the name does not restart this clock. Supply elapsed
seconds to restart a clip or give characters independent timing. Negative
elapsed time selects the first frame. Looping clips wrap; `loop: false` holds
the last frame. This call creates no entity or playback state.

Clip names are case-sensitive. A missing literal name is a build error
(`ANIM_UNKNOWN_CLIP`); a missing dynamic name or an empty registered clip draws
nothing. Both renderers support dynamic names. Mode 0 budgets every registered
clip they could select, while literal names budget only that clip. The normal
`pspr` VRAM/OAM/scanline/transfer limits still apply.

Literal clip names are resolved at build time, so `anim("idle", x, y)` does not
search clip names during drawing. `pspr` and `anim` allocate no Lua objects;
allocation-free games can omit the Lua heap altogether. Expressions passed to
these calls may still allocate, such as constructing a clip name at runtime.

Use **COLOR VARIANTS** in the Poses dock to create, copy, rename, delete and
save named color replacements. Only the selected pose’s visible colors appear, paired with their current
replacements. Click a replacement to choose a new color; choosing the original
color resets that row. The original and recolored pose previews show the result. Variants are project-wide and stored once in `assets/poses.json`.

```lua
pvariant("spent")
anim("walk", x, y)
pvariant() -- restore the original colors
```

`pvariant(name)` or its 1-based numeric ID affects subsequent `pspr` and `anim`
calls until reset, including across frames. It does not change the source
artwork, maps or `spr`. Replacements happen simultaneously and keep index zero
transparent. Rename/delete requires updating Lua references; unknown literal
names fail builds, while unknown dynamic names/IDs reset to original colors.
Mode 4 compiles exact recolored artwork. Mode 0 shares 4bpp pixels with independent
hardware palette banks, subject to the [renderer contract](render-modes.md#pose-color-variants-pvariant).

At build time, identical nonblank 8×8 pixel patterns share one ROM payload;
blank tiles need none. The source cell IDs and independently editable copies
are preserved. Multiple poses may also reference the same source tile, in
which case editing that tile changes every linked pose. This storage sharing
does not reduce the renderer's active-pose working-set requirements.

The animation bank supports 65,536 cells in any eight-pixel-aligned aspect
ratio. Its four-byte compact indices represent every cell, including a fully
painted final tile. Pose starts use 32-bit offsets, so animation libraries can
contain more than 65,535 total parts. Pose IDs are bounded by Lua's signed 16.16
integer range (0–32,767), individual recipes by their 16-bit part count, and the
complete cartridge by ROM capacity. These storage limits do not imply that all
frames can be displayed simultaneously.

In Mode 0, complete nonoverlapping rectangles are packed into larger hardware
objects. A 64x64 rectangular pose can use one OAM entry. Sparse, overlapping,
or individually flipped art may need more objects. The streaming path stages
the active pose working set; the immutable resident alternative holds all
statically reachable pose artwork in OBJ VRAM. Both paths budget the objects
actually drawn against OAM and scanline limits. Mode 4 keeps the original
ordered cell recipe. Consult [render modes](render-modes.md#implemented-mode-0-subset)
for the exact storage, transfer, eligibility, and AUTO fallback rules.

## Game loop

`game.lua` may define:

```lua
function _init()
end

function _update()
end

function _draw()
  cls(0)
  print("hello gba", 8, 8, 7)
end
```

`_init` runs once at startup. `_update` and `_draw` target one update every
two GBA display frames (about 30 Hz). Work must fit the 561,792-cycle budget
to maintain that rate; expensive frames can miss it. `_update60` is rejected.
See the [performance guide](performance.md) for measurements and limits.

Numbers are 16:16 fixed point. `sin(0.25)` is `-1` because Y grows downward.

## Input

`btn(i)` and `btnp(i)` expose all ten GBA controls. Indices 0..5 retain
the original Mtile mapping for compatibility; the remaining native buttons
are appended:

| Index | GBA | `runtime` Go constant |
| ---: | --- | --- |
| 0 | Left | `ButtonLeft` |
| 1 | Right | `ButtonRight` |
| 2 | Up | `ButtonUp` |
| 3 | Down | `ButtonDown` |
| 4 | B | `ButtonB` |
| 5 | A | `ButtonA` |
| 6 | Start | `ButtonStart` |
| 7 | Select | `ButtonSelect` |
| 8 | L | `ButtonL` |
| 9 | R | `ButtonR` |

Held-button repeat for `btnp`: first fire on held tick 1, repeat on held tick 15, then
every 4 - PICO-8's native schedule at the same 30 Hz rate.

## Drawing

The compatibility renderer draws into a 240x160 Mode 4 software framebuffer:

- Color 0 is transparent for `spr` / `sspr` / `map` until `palt` changes it
- `cls` does not change the current draw color
- `print` uses a fixed 6x8 cell / 4x5 bitmap font (40 columns by 20 rows).
  [Choose or draw the project font](fonts.md) in FONT; only one font is linked.
  Mode 4 decodes precomposed UTF-8; Mode 0 retains its proven ASCII subset.
- `print(str, color)` vs `print(str, x, y [, color])`

The exhaustive [render-mode compatibility matrix](render-modes.md)
classifies every builtin as renderer-independent, compatible with both
backends, conditionally compatible with Mode 0, or Mode 4 only. Mode 0 supports
statically proven map layers, camera/streaming/mutations, bounded `spr`, `pspr`,
`anim`, and text, palette remaps, full clip reset, and aligned unscaled `sspr`;
unsupported forms fail before TinyGo. `auto` combines that semantic proof with the
benchmark-backed `tile-v1` cost profile: bounded `sset`/`mset` remain eligible,
including literal-layer `mset(bg,...)`, while runtime `fset`, dynamic-layer
mutation, and unbounded mutation fall back exactly to Mode 4 with a diagnostic.
The corresponding
[engineering and benchmark plan](render-mode-plan.md) defines the semantic
and performance gates.

## Audio

Audio v2 is the PSG runtime, asset format, and Music Lab editor contract.
Legacy PICO-compatible or audio-v1 PCM assets are rejected with an unsupported-format
diagnostic rather than silently converted. The superseded software mixer and its tooling have been removed.

Opening Audio Studio in an older graphics-only project initializes empty v2
PSG assets. Projects with actual legacy audio remain unchanged and require an
explicit conversion.

Audio v2 is a deliberate hard reset around the four Game Boy PSG channels in
the Game Boy Advance: CH1 pulse with sweep, CH2 pulse, CH3 programmable wave,
and CH4 noise. The GBA hardware generates the sound; Mtile only schedules
bounded register updates at 256 Hz. A PSG-only game keeps this inexpensive path.
For the WAV effects and MOD/XM/S3M/IT tracker music supported by Butano, use
the optional [Direct Sound import path](audio/samples.md):

```sh
mtile import-audio -project mygame theme.xm jump.wav
```

`-mmutil` selects the Maxmod converter, otherwise `MMUTIL` or `PATH` is used.
The command prints stable `pcm_music(id)` and `sample(id)` IDs. An imported
project builds and plays in the IDE without needing the converter again.

One runtime controller owns the shared sound registers, Timer 0, and CH1–CH4.
The v2 asset model contains `sounds.json`, `music.json`, and `settings.json`
only. Imported PCM/tracker assets have a separate versioned manifest under
`assets/audio/direct/`; existing PSG JSON files and their IDs are preserved.

The implemented design is documented in the [audio overview](audio/README.md),
[engineering plan](audio/plan.md), [hardware model](audio/gba-hardware.md),
and [editor specification](audio/editor.md). Physical-GBA listening and
capture is the remaining release sign-off gate.

## Lua dialect

Mtile Lua is a small language, not full Lua 5.x. Supported extras:

- `?expr` print shorthand at the start of a line
- `!=` alongside `~=`
- compound assignment (`+=`, `<<=`, ...), including table fields
- binary literals (`0b1010`) and integer division (`\`)
- bitwise operators `& | ^^ ~ << >> >>> <<> >><`
- single-line `if (condition) statement`

Mtile treats the first statically observed numeric type of a global, local,
numeric-for counter, arithmetic expression, or record field as permanent and
lowers it to native 16:16 storage. Static field access (`object.x`) likewise
assumes a stable table layout after its first checked lookup. Code that changes
those types or record shapes is outside the optimized language contract; use a
separate binding or bracket indexing (`object["x"]`) for dynamic values.
Fixed global array literals containing only numbers also use compact 4-byte
numeric elements when they are accessed only through direct indexing or
`#array`, never escape, and are not shadowed or explicitly assigned a
non-number. Such arrays retain Lua's one-based indexing but their element type
is permanent; escaping, mixed, or otherwise unproven arrays keep ordinary
12-byte `rt.Value` table slots.
User-function parameters and return positions also lower to native numbers
when every static call site supplies numbers, every path returns a number in
that position, and the function cannot fall through. Multi-return functions
are analyzed slot by slot, so `(number, string, number)` becomes
`(rt.Number, rt.Value, rt.Number)`. Mixed, missing, recursive-unknown, or
otherwise unproven positions retain general Lua values. A specialized
parameter or result position must remain numeric for the duration of the call.
Lua expression-list adjustment is preserved at assignments, returns, table
constructors, and calls: only a bare final call expands to its declared result
count; parentheses collapse it to one value; a zero-result final call supplies
no value but still executes; missing destinations are nil-filled and excess
results are discarded. Builtin arity checks use that effective list rather
than the number of written argument expressions.
Calls to transitively proven non-allocating user functions bypass the temporary
GC-root wrapper. Functions that may create/grow tables or strings, contain an
unknown allocation effect, or participate in an unproven recursive cycle keep
the protected call path. The transpiler proves the complete transitive root
budget and rejects an over-capacity call chain or a recursive cycle whose live
roots can grow without bound; it never defers that case to a silent runtime
nil/OOM fallback. This changes call cost, not Lua-visible semantics.

Arithmetic uses the runtime's signed 16:16 domain. `%` follows Lua floor-modulo
sign rules, string ordering is bytewise lexicographic for both static and heap
strings, and `^` currently requires an integer literal exponent (including a
parenthesized or negated literal) so the fixed-point result is exact and
bounded. Dynamic or fractional exponents fail at their source position.
Table literals, static strings, and their generated registries are checked
against runtime capacities before Go generation.

Calls are statically bound. Function/builtin values, dynamic calls, local
function declarations, namespace aliases/escapes, and later mutation of a
statically lowered function or namespace are rejected explicitly. Every
explicitly initialized table that backs such a namespace must use a fresh table
constructor, including nested namespace fields; this prevents an older table
alias from mutating statically lowered dispatch. An implicit method `self` may
access and mutate ordinary data fields, but it cannot escape, be rebound, or be
shadowed. A genuinely local data table may shadow a namespace for ordinary
field/index access, but calling through that shadow is still dynamic and
unsupported. Top-level locals have declaration-order
visibility and become persistent Game fields; nested block locals remain
lexical, including compiler-generated temporaries for compound assignment.

Rejected at parse time: closures, `goto` / labels, variadic functions, and
`string.format`. PICO-8-style `foreach(table, function_name)` is supported as
statement syntax and lowers to an `all(table)` loop; the callback must be a
static user-function or builtin name, not a closure or dynamic expression.
See the dedicated [`foreach` guide](loops/foreach.md) for semantics,
examples, performance guidance, and mutation pitfalls.

## Built-in functions

The [complete Lua API walkthrough](lua-api.md) gives common signatures,
examples, and behavior notes for every supported builtin. Use the detailed
[pose/animation reference](#pose-sprites-and-animation-storage),
[audio API](audio/api-v2.md), and [renderer contract](render-modes.md) for their
full storage, channel, and hardware restrictions.


The function set and calling conventions follow
[PIGO8](https://drpaneas.com/pigo8/)'s PICO-8-style API.
Renderer compatibility and the exact Mode 0 restrictions for every function
are documented in [docs/render-modes.md](render-modes.md).

Graphics: `pvariant`, `cls`, `pset`, `pget`, `line`, `rect`, `rectfill`, `circ`,
`circfill`, `spr`, `sspr`, `pspr`, `anim`, `map`, `camera`, `clip`, `pal`, `palt`,
`color`, `cursor`, `print`

Assets: `sget`, `sset`, `fget`, `fset`, `mget`, `mset`

Input: `btn`, `btnp`

Math: `flr`, `ceil`, `abs`, `sgn`, `min`, `max`, `mid`, `sin`, `cos`,
`atan2`, `sqrt`, `rnd`, `srand`, `band`, `bor`, `bxor`, `bnot`, `shl`,
`shr`, `lshr`, `rotl`, `rotr`

Tables: `add`, `del`, `deli`, `count`, `all`, `pairs`, `foreach`

Cartridge saving: `save_set`, `save_get`, `save_write`, `save_read`, `save_pending` — see the
dedicated [saving guide](saving.md) and [Save Game example](../examples/save-game/README.md).

System pause: `pause(true)` enables Start pause/resume, showing only
**P A U S E D** over the frozen game. It starts disabled; `pause(false)`
returns Start to normal game input. Save/Load belong to game-defined menus. See [pausing](pause-menu.md).

Strings: `sub`, `tostr`, `tonum`, `chr`, `ord`

Time/telemetry: `t`, `time`, `stat`

Compatibility: `printh` accepts arguments but writes no log or file.

`stat(n)` reports runtime telemetry: `stat(1)` is last tick's CPU load and
`stat(2)` is the worst since boot, each as a fraction of the approximately 30 Hz
budget (1.0 = the whole tick consumed; values above 1 indicate overload).

Native Audio v2 games expose these bounded integer counters:

| ID | Audio value |
| ---: | --- |
| `80` | 256 Hz scheduler service calls |
| `81` | Applied hardware events |
| `82` | Active PSG channels |
| `83` | Channel ownership replacements |
| `84` | Priority rejections |
| `85` | Rejected commands |
| `86` | Command-queue overflows |
| `87` | Maximum scheduler service cycles |
| `88` | Absolute 96-PPQN song tick |
| `89` | Completed songs |
| `90` | Minimum measured scheduler cycles |
| `91` | Mean measured scheduler cycles |
| `92` | Measured scheduler services |

Missing audio returns zero. Cumulative values saturate at 32,767 so they stay
representable as 16:16 integers instead of wrapping negative.
