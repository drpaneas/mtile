# Map asset schema

`assets/map.json` has two supported on-disk shapes. Both use spritesheet cell
IDs; sprite ID 0 is transparent.

## Legacy single plane

The arrays in the following schema examples are abridged for readability.

Projects created before background authoring omit `version` and store BG0 in
`cells`:

```json
{
  "width": 30,
  "height": 20,
  "cells": [0, 0, 0]
}
```

The array must contain exactly `width * height` entries. Loading, viewing,
editing BG0, and saving this shape does not migrate it. It is the logical BG0
plane: `map()` draws it when it is non-empty and `map(0)` selects it directly.
`mget(x,y)` and `mset(x,y,id)` continue to address BG0.
The explicit forms `mget(0,x,y)` and `mset(0,x,y,id)` are equivalent.

## Version 2: four background planes

The first material editor write to BG1, BG2, or BG3 expands the map to (erasing
an already transparent extra plane remains a no-op):

```json
{
  "version": 2,
  "width": 30,
  "height": 20,
  "layers": [
    {"id": 0, "cells": [0, 0, 0]},
    {"id": 1, "cells": [0, 0, 0]},
    {"id": 2, "cells": [0, 0, 0]},
    {"id": 3, "cells": [0, 0, 0]}
  ]
}
```

Real arrays still contain exactly `width * height` entries. All four IDs are
required exactly once; file order is not semantic. BG0 is composited at the
back and BG3 at the front. All planes share dimensions so camera coordinates,
screen guides, resizing, and layer switching refer to the same world grid.

The expansion is preservation-safe:

- BG0 is copied exactly.
- BG1-BG3 start transparent.
- Undo before saving restores the complete legacy shape.
- Saving a legacy project without an extra-plane edit writes the legacy shape.
- No automatic contraction occurs, so a later save cannot silently discard
  authored BG1-BG3 data. Git/file backup is the disk-level rollback after save.

## Editor behavior

The Map Editor displays a horizontal BG0-to-BG3 toolbar below the canvas: BG0
is the back plane on the left and BG3 is the front plane on the right. Clicking
a background selects the only plane modified by paint, stamp, or erase
operations. Resizing changes every plane together. Its separate eye control changes only the editor composite; it does
not delete cells or alter runtime visibility. Every project opens with BG0
active; number keys 1–4 select BG0–BG3 while Map Lab has focus.

A room spans 30 × 20 tiles. The final row or column can be smaller.
The editor moves room artwork and objects together when adding space along
the left or top edge. Shared backgrounds can opt out. Clearing a room
defaults to the active background and requires confirmation. See the
[room controls](ide.md#map-rooms).

## Scene objects

An optional `map-objects.json` beside the scene's `project.json` stores
placements edited with the Map Editor's Objects tool. This example places a
Goomba at pixel (224, 400).

```json
{
  "objectKinds": ["goomba"],
  "objectPreviews": {
    "goomba": {"pose": "walk_0", "leftPose": "walk_left", "offsetY": -2}
  },
  "objects": [
    {"kind": "goomba", "x": 224, "y": 400, "facing": -1}
  ]
}
```

Coordinates are map-relative pixels. Each placement uses a kind listed in
`objectKinds`. Facing is `-1` for left, `1` for right, or `0` to let the
scene choose a direction. The optional `warmup` field holds a frame count
from 0 to 255 for scenes that initialize an object before normal spawning.

The Map Editor displays a still pose with the same name as the object kind.
Use the optional `objectPreviews` table to choose another named `pose`.
Optional `leftPose` and `rightPose` override it for facing −1 and 1.
`offsetX` and `offsetY` shift the picture in pixels from the placement.
If the named pose is missing, the editor draws a marker at the placement.
These settings affect only the preview. Lua controls the in-game artwork
and receives the original coordinates.

In scene Lua, `require("mtile_map_objects")` includes the companion file as
data. It provides `mtile_map_object_count`, a numeric constant for each
configured kind (such as `mtile_map_object_kind_goomba`), and the lookup
`mtile_map_object_at(index)`. The lookup takes a 1-based index and returns
kind ID, x, y, facing, and warmup in that order. It returns five zeros if the
index is out of range. The scene decides what each kind does. Kind names use
ASCII letters, digits, and underscores.

Keep the companion file with the scene's source so asset reimports preserve
its placements. An empty `objects` array keeps the configured kinds
available in the editor.

## Numbered rooms

See the [room walkthrough](map-rooms.md) for a drag between screens and
a preview of the unsaved change.

A legacy map starts with screen IDs numbered from 1 across each row.
Changing the grid size saves a `rooms` record in `map-objects.json`, even
for a map without objects. This keeps IDs stable across insertions and
removals. Resizing does not enable Play Room automatically.

For a 60 × 40 tile map with two columns and two rows, the companion file
could look like this.

```json
{
  "rooms": {
    "columns": 2,
    "ids": [1, 2, 3, 4],
    "nextID": 5,
    "protectedBG": [1, 2, 3],
    "playable": [1, 2, 3]
  },
  "objectKinds": ["hero"],
  "objects": [{"kind": "hero", "x": 264, "y": 24}]
}
```

IDs are unique positive integers through 32767. The grid includes every
screen, even empty ones. The editor tracks the next unused number in
`nextID`. The optional `protectedBG` list protects shared backgrounds
from room operations. It does not lock ordinary painting. List only
supported boot IDs in `playable` and handle the preview ID in scene Lua.

With a room layout, the generated object module also supplies a preview
ID and two ordinary Lua lookup functions. The following sketch uses
the project's own `spawn` function.

```lua
require("mtile_map_objects")

function _init()
  local room = 1
  if mtile_preview_room > 0 then room = mtile_preview_room end
  local mx, my, first, last = mtile_room_at(room)
  for n = first, last do
    local index = mtile_room_object_index(n)
    local kind, x, y, facing, warmup = mtile_map_object_at(index)
    spawn(kind, x - mx*8, y - my*8, facing, warmup)
  end
end
```

- `mtile_preview_room` is zero in a normal build and the chosen ID in
  Play Room. Initialize the scene on every entry. Keep preview state out
  of durable saves.
- `mtile_room_at(id)` gives the zero-based tile origin and inclusive
  iteration range. An empty room returns the range `1, 0`. A missing
  ID also returns the origin `-1, -1`.
- `mtile_room_object_index(n)` maps a grouped iteration position back
  to the original placement index. It returns zero for an invalid position.

Each build groups placements by their pixel anchor and preserves the
authored order within each room. Moving an anchor across a screen edge
moves it between those ranges. The preview art offset has no effect on
ownership. Existing calls to `mtile_map_object_at` keep their original
indices. Game code must use the generated ranges to follow room edits.

## Build and runtime layout

The on-disk version-2 schema always contains four planes, but the build scans
their cells and stores only non-empty planes. Their logical IDs remain BG0-BG3;
a plane mask maps those IDs to dense ROM/EWRAM storage. For example, authored
BG1 and BG3 occupy two planes of map storage, not four. A source that calls
legacy `mset(x,y,id)` keeps BG0 allocated even when it starts empty.
`mset(bg,x,y,id)` keeps a statically named target plane; if `bg` is dynamic,
the build conservatively retains all four logical planes.

Mode 0 independently allocates one hardware screen shadow per plane actually
drawn. `map()` draws every stored non-empty plane in BG0-to-BG3 order, so the
same BG1/BG3 example reserves two hardware backgrounds. `map(3)` reserves only
one hardware background while still reading logical BG3. Small maps use a
complete mutable EWRAM copy of the compact data; maps whose compact cell count
crosses the streaming threshold keep ROM authoritative and include the logical
BG ID in each cache key.

The standalone `assetsync` generator has no Lua source to analyze for an
`mset`, so it conservatively retains every schema plane. Normal `mtile build`
has the complete source bundle and performs the sparse packing described above.

The Lua forms are:

```lua
map()
map(bg)
map(bg, cell_x, cell_y, screen_x, screen_y, cells_w, cells_h, mask)

mget(x, y)
mget(bg, x, y)

mset(x, y, sprite_id)
mset(bg, x, y, sprite_id)
```

`map()` draws all authored non-empty planes. For every call with arguments,
the first argument is always the integer-literal logical BG ID 0..3. Every
following argument is optional and retains the established order and default;
for example `map(2, 10, 4)` draws BG2 starting at source cell `(10,4)`.
Migrating an old `map(cell_x, cell_y, ...)` call means prefixing its intended
BG: `map(0, cell_x, cell_y, ...)`. The final `mask` remains a spritesheet-flag
filter, not a background number. The two-argument `mget` and three-argument
`mset` forms remain source-compatible BG0 operations. Their longer forms put
the logical BG first. Invalid BGs and coordinates make `mget` return 0 and
`mset` do nothing, matching the existing out-of-range policy.

See [Graphics model](graphics-model.md) and
[Render-mode compatibility](render-modes.md) for ordering, storage retention,
AUTO restrictions, and the renderer contract.
