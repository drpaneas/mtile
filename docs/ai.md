# Using mTile with an AI assistant

Give the assistant the [game authoring guide](../cmd/mtile/guides/game.md)
and describe the game you want to make. You can attach the guide directly
or keep it in your game folder. It helps the assistant choose native mTile
features, keep content editable and test what matters to your game.

## Keep the guide with your game

Run this once in the game folder, or at the root of a scene group.

```sh
mtile ai init .
```

The command writes the guide to `AGENTS.md` and adds a `CLAUDE.md` with
[`@AGENTS.md` for Claude Code](https://code.claude.com/docs/en/memory#share-one-file-with-other-coding-tools).
Open your game folder in your assistant. If it doesn't load project
instructions, ask it to read `AGENTS.md`. You can add your own design
notes there.

These files are copies. If either already contains different instructions,
the installer leaves both alone. To update an earlier copy, review
`mtile ai guide` and merge the changes you want. mTile runs these commands
locally. Check what your assistant shares before attaching private assets.

## Give the assistant a concrete task

> Read AGENTS.md and look at how this game works. Add a walk animation
> that I can edit in mTile. Keep the camera and movement speed unchanged.
> Show me where to change the frames and verify the result in the game.

For this task, the [pose and animation editors](poses-and-animations.md)
are useful. A still image may only need a pose. For text, start with
`print` and use the [Font Editor](fonts.md) if the game needs custom glyphs
or spacing. Keep scrolling areas continuous. For separate fixed-screen
puzzles, consider giving each puzzle its own [editor room](map-rooms.md).
The [two-room walkthrough](../cmd/mtile/guides/rooms.md) illustrates that
choice for one small game.

## Look up features from the terminal

Run these from the folder containing the mTile executable. Use `mtile`
in place of `./mtile` if it is on your `PATH`. These commands display
help without writing files or requiring a game project.

```bash
./mtile ai guide         # Read the general game authoring guide
./mtile ai guide rooms   # Read the optional two-room example
./mtile ai api           # List available Lua builtins
./mtile ai api anim      # Look up clip playback
./mtile ai api print     # Look up text drawing and renderer restrictions
```

Ask the assistant to give you the command to open the part of the game
it changed. For example, if the change is in Room 40 of a scene named
`dungeon`, the command could be

```bash
./mtile edit -scene dungeon -room 40 my-puzzles
```

Replace `my-puzzles` with the folder containing `scenes.json`. This
selects the room in the editor. Click **Play Room** if the game supports
starting there. For a standalone game, `./mtile edit my-game` is enough.
See the [command examples](reference.md#command-examples) for creating,
opening and building a project, and the [renderer rules](render-modes.md)
for supported Lua calls.
