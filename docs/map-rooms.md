# Move an object between rooms and play the result

Drag a moth from Room 1 into Room 2, then start the game in Room 2
without saving. The grass stays where you painted it. Both moths should
flutter on the second screen.

## Start with two screens

Follow [Two rooms and a pair of moths](../cmd/mtile/guides/rooms.md)
through the `game.lua` step. The recipe includes the artwork instructions,
the object file and all the Lua. You can also read it with
`mtile ai guide rooms`. From the new `moths` folder, run

```sh
mtile edit -room 2 .
```

The Map Editor selects and zooms to Room 2. Scroll out until both rooms
are visible. Each outline is one GBA screen of 30 × 20 tiles
(240 × 160 pixels).

Click **ROOMS** to select screens. Double-click a screen to fit it in
the canvas, or press **G**, type an ID and press **Enter** to jump there.
**Room 2 (2, 1)** means ID 2, column 2, row 1. If you later add a
column on the left, the same screen becomes **Room 2 (3, 1)**.
Its ID stays 2.

## Move the moth

Press **O** or click **OBJECTS** to open the palette. The moths appear
as still pictures using the `wings_up` pose. Drag the one in Room 1 to
the same spot relative to Room 2's top-left corner. Release to place it
or press **Esc** during the drag to cancel.

The status bar shows the object's position in pixels from the top-left
of the whole map. This point, its **anchor**, determines which room
owns it. Dragging snaps to 8-pixel steps in playable rooms and 16-pixel
steps elsewhere.

| Moth | Map position before | Map position after | Position on screen in Room 2 |
| --- | --- | --- | --- |
| Moved from Room 1 | (48, 64) | (288, 64) | (48, 64) |
| Already in Room 2 | (360, 96) | (360, 96) | (120, 96) |

Room 2 starts 240 pixels from the left edge of the map. The recipe
looks up the room's origin and subtracts it when drawing each moth.
That's why a drag across the room boundary can change where a moth
appears without a Lua edit.

To place another object, select its thumbnail and point at an empty
spot. Press **F** to cycle through **DEFAULT**, **LEFT** and **RIGHT**.
**DEFAULT** lets the scene choose the direction. Click to place the
object shown by the translucent preview. For this exercise, keep just
the original two moths. The recipe draws at most two per room.

## Play the unsaved edit

Click **ROOMS**, select Room 2 and click **PLAY ROOM 2**.
Look for two moths with alternating wing poses. Press **Left** to visit
Room 1 and check that it's empty. **RESET** starts Room 2 again.
**Esc** or **BACK TO MAP** discards preview progress and returns to the
same map view. The campaign save is untouched.

## See what Clear Room would remove

Click the eye beside **OBJECTS** to hide placements across all
backgrounds. The grass remains visible because it's painted on BG0.
With BG0 active and Room 2 selected, click **CLEAR ROOM**.
The dialog counts both objects even when they're hidden.

By default, **CLEAR** would erase the grass and keep both moths.
To clear just the moths, uncheck **BG0** and check **Objects**.
Choose **CANCEL** to keep everything and click the eye again.
Press **Ctrl/Cmd+Z** to undo the move or **Ctrl/Cmd+S** to save it.

On an unprotected single row or column of rooms, **CLOSE GAP** changes
the action to **DELETE**. This removes the whole screen on every
background, including all its objects.

## Inspect the artwork

In **Sprite Editor → Poses**, select `wings_up` or `wings_down` in the
strip below the OBJ page to inspect its 8 × 8 tile. **STANDARD** keeps
each tile in the picker at 32 × 32 logical pixels. To find a tile,
click **FIT ALL**, select it and return to **STANDARD**. The same
[view controls](ide.md#sprite-controls) work in **Shared Tiles**.

## Open a room in a scene group

For a group, open the folder containing `scenes.json`. Choose the scene
that owns the map from **SCENE**, then open **Map Editor**. If your
manifest names the scene `meadow` and that scene has a Room 2, either
command selects it.

```sh
mtile edit -scene meadow -room 2 path/to/group
mtile-editor -project path/to/group -scene meadow -room 2
```

Room IDs belong to the selected scene. Omit `-scene` to use
`editorScene`, or the first scene if there's no editor default.

**Play Room** builds only the open scene. It includes unsaved edits to
the map, artwork and Lua, resolves shared modules and fonts, and can
borrow the group's Game Boy PSG library. If `scene()` would leave this
scene, the preview holds the last frame and shows the destination.
To play through the transition, return to the map and use **Develop →
Build + Reload**. That saves edits and starts the group at its entry scene.

## Set up your own scene

- If **Play Room** is disabled, list the supported IDs in `rooms.playable`
  in `map-objects.json`. Put `require("mtile_map_objects")` at the top
  of your Lua entry file and initialize from `mtile_preview_room` when
  it's positive. Its value is zero in a normal build.
- To make the game follow editor moves, read placements using the
  [generated room lookups](map-assets.md#numbered-rooms).
- Add kinds to `objectKinds` and give each a matching named pose or
  [choose a preview pose](map-assets.md#scene-objects). Without a pose,
  the editor shows a marker. A preview offset shifts the picture while
  keeping the anchor fixed.
- To keep a HUD layer in place, list its background in `rooms.protectedBG`.
  Room operations preserve it. You can still paint on that layer.
- For a Mode 0 scene group with a small map, check the
  [group requirements](render-modes.md#independently-planned-mode-0-scenes)
  before using `mset()` to change cells during play.
