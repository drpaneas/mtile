# Two rooms and a pair of moths

Use Left and Right to visit two fixed screens. Each starts with one
fluttering moth. Drag either moth into the other room in the Map Editor
and both should appear there, without changing Lua.

## Create the artwork

Start in a fresh directory.

```sh
mtile new -map-width 60 -map-height 20 moths
cd moths
mtile edit .
```

1. In **Sprite Editor → Shared Tiles**, paint tile 1 green. In **Map Editor**
   paint grass along the bottom of both screens on BG0. Leave the top clear
   for the HUD. These edits go in `assets/spritesheet.json` and `assets/map.json`.
2. In **Poses**, draw a moth with raised wings on one 8 × 8 tile. Select
   it and click **REGISTER POSE**. Name it `wings_up`. On a separate tile
   draw the wings lowered and register `wings_down`. The pixels live in
   `assets/objsheet.json` and the named tile selections in `assets/poses.json`.
3. In **Animations**, create a **NEW CLIP** named `flutter`. Use **ADD POSE**
   to add `wings_up` then `wings_down`. Set 2 FPS, turn on **LOOP** and
   click **REGISTER CLIP**. The ordered pose IDs, FPS and loop setting
   live in `assets/animation.json`.
4. Open **FONT**, select `arcade`, type `moth-hud` in the name field and
   click **COPY**. Edit one pixel of `R`. Click **SAVE PROJECT** to select
   `assets/fonts/moth-hud.json` in `project.json`.

Save and close the editor before changing the following files on disk.

## map-objects.json

Create this file beside `project.json`. Each screen spans 30 × 20 tiles.
The anchors use map pixels, so the second moth appears at (120, 96)
relative to its screen. The editor uses a still pose for the preview.

```json
{
  "rooms": {"columns": 2, "ids": [1, 2], "nextID": 3, "playable": [1, 2]},
  "objectKinds": ["moth"],
  "objectPreviews": {"moth": {"pose": "wings_up"}},
  "objects": [
    {"kind": "moth", "x": 48, "y": 64},
    {"kind": "moth", "x": 360, "y": 96}
  ]
}
```

## game.lua

Replace the new project's entry file. The generated module supplies
the room origins and placement indices. Two draw calls cover both moths
even after moving them into one room. This example leaves `warmup` at zero.

```lua
require("mtile_map_objects")

local room = 1

function _init()
  room = 1
  if mtile_preview_room > 0 then room = mtile_preview_room end
end

function _update()
  if btnp(0) then room = 1 end
  if btnp(1) then room = 2 end
end

function draw_moth(n, mx, my)
  local index = mtile_room_object_index(n)
  local kind, x, y, facing, warmup = mtile_map_object_at(index)
  if kind == mtile_map_object_kind_moth then
    anim("flutter", x - mx*8, y - my*8, facing == -1)
  end
end

function _draw()
  local mx, my, first, last = mtile_room_at(room)
  cls(0)
  map(0, mx, my, -mx*8, -my*8, 30, 20)
  if first <= last then draw_moth(first, mx, my) end
  if first < last then draw_moth(first + 1, mx, my) end
  if room == 1 then
    print("ROOM 1", 8, 8, 7)
  else
    print("ROOM 2", 8, 8, 7)
  end
end
```

## Check the edit

```sh
mtile edit -room 2 .
```

Click **PLAY ROOM 2**. Look for the edited `R` and alternating wings.
Press Left, then **Reset** to return to Room 2. Press **Esc**, zoom out
and open **OBJECTS**. Drag the first moth into Room 2, away from the
second. Choose **ROOMS**, select Room 2 and play it again before saving.
Expect two moths here and none in Room 1. Return to the map to undo or
save the move.
