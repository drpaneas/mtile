# Render-mode compatibility

This document is the renderer contract for Mtile's public Lua API. It answers
which calls can preserve their current semantics in a GBA **Mode 0**
tile renderer and which calls require the existing **Mode 4** bitmap renderer.
The phased implementation, semantic gates, and paired benchmark methodology are
defined in the [Mode 0 / Mode 4 engineering plan](render-mode-plan.md).

> **Current status:** Fresh projects request `auto`; older projects without a
> renderer setting retain Mode 4 as their compatibility default. Mode 0 is a
> public, compile-time option for the statically proven subset below. `auto`
> selects Mode 0 only when both that semantic proof and the versioned cost
> proof pass; otherwise it falls back exactly to Mode 4 with a source-positioned
> diagnostic. A ROM always links one backend.

The executable source of truth is
`internal/transpiler/render_modes.go`. A coverage test requires every public
builtin to be classified here and in code.

## Compatibility classes

| Class | Meaning |
| --- | --- |
| Renderer-independent | The call does not read or mutate graphics state, so it does not affect renderer selection. |
| Both | The exact API semantics can be implemented by either backend for every valid call shape. |
| Mode 0 conditional | Mode 0 is possible only when static analysis proves the restrictions in this document. Otherwise AUTO must select Mode 4. |
| Forced Mode 0 | The call needs hardware features or a linked scene bank. AUTO and Mode 4 reject it at the call site. |
| Mode 4 only | Exact behavior requires arbitrary raster writes or readback of the composed software framebuffer. Any reachable call forces Mode 4. |

"Both" describes API semantics implemented by both linked backends. "Mode 0
conditional" still requires the exact call shape and resource proof below.

All public builtin arities are measured after Lua expression-list adjustment.
Only a bare final call expands to its declared result count; `(call())` is one
value, and a final zero-result builtin contributes no argument while still
executing. Mode 4 accepts adjusted lists for calls it supports. For a Mode 0
conditional drawing builtin, an expanded multi/zero-result argument list is
currently rejected with a source-positioned shape diagnostic because its
resource proof requires explicit argument expressions; adding parentheses or
spelling the arguments explicitly removes that ambiguity without changing the
runtime API.

## Project frame clock

Normal projects retain the existing two-display-frame game loop (about 30
updates per second). Set `"frameClock":"display"`
in `project.json` to request one input poll, one `_update`, one `_draw` and
one presentation per hardware display frame (about 59.7275 Hz), with backend-specific staging described below.
Changing the source's integration count alone does not select it.

Mode 4 performs update, drawing and presentation in the starting 68-scanline
VBlank window. Mode 0 instead stages CPU-only map/OAM shadows during visible
scan and commits them in the following VBlank. Its input phase therefore differs
from Mode 4 by one visible interval; compare logical updates rather than assuming
identical poll-to-scan latency. The ordinary 30 Hz shell is unchanged. All existing
Mode 0 semantic, resource and AUTO cost proofs still apply; the clock setting
does not make an ineligible drawing call eligible.

Arbitrary code is not guaranteed to fit either shell. Mode 0 records a missed
one-display-frame deadline if elapsed update, staging, wait and commit time reaches
280,896 cycles. Its existing complete-window VRAM/palette/OAM reservation remains
mandatory. A late commit retries one fresh VBlank and rechecks the reservation;
if that window is still too short it retains the complete hardware image and
pending palette state and increments the skipped-presentation diagnostic. Initial
uploads may run while the hardware display is force-blanked; the completed image
is enabled only in VBlank. Full-window steady work can therefore be deferred
repeatedly; the clock setting does not promise all eligible scenes will run at 60 Hz. Warm immutable-sheet work reserves 22,000 cycles plus
9,000 per pending visible map upload, and bounded native-audio IRQ work, capped
at the full 67 complete VBlank scanlines (82,544 cycles). Native benchmarks prove
only their bounded scene, not arbitrary 60 Hz workloads. Mode 4 records a missed
VBlank and skips an unsafe mid-scan page flip. There is no interpolation or
post-hoc time alignment.

The display shell reserves the entire final commit before changing hardware
palette or page state. A VBlank phase check alone cannot prove that the palette
flush will finish before line zero. Mode 4 reserves 2,000 cycles for a clean
palette/flip or 12,000 for a dirty palette/flip, plus the existing 16,384-cycle
native-audio IRQ bound when attached. Only complete remaining scanlines count
toward this reservation. A refused commit preserves the previous complete
image and pending palette state and increments the skipped-presentation
diagnostic. Native regression tests cover admitted and refused commits, every
rendered pixel, and an explicit unsafe legacy-guard negative control.

`btn`, `btnp`, `t`, `time` and `stat` remain **renderer-independent** because
they access keypad, logical-clock and performance state rather than renderer
pixels. `btn` returns the current update's cached poll. `btnp` retains its
update-tick repeat counts (first press, tick 15, then every four ticks), so the
display clock advances them at its selected update rate. `t`/`time` and implicit
`anim` elapsed time use a nominal tick rate of 60 in this profile, versus 30 in
the normal loop; explicit animation elapsed seconds keep their existing
semantics. `stat` retains the existing two-display-frame CPU percentage unit;
display-clock deadline diagnostics separately enforce each backend's physical
deadline. These API classifications add no Mode 0 restrictions of their own.

## Implemented Mode 0 subset

### Cartridge saves

`pause` is **renderer-independent** configuration. It takes one boolean
and returns no values; non-booleans are ignored. It changes input routing at
the next engine poll without drawing, mutating game graphics or allocating.
Pause starts **disabled**. While disabled, Start reaches `btn(6)`/`btnp(6)`
normally. While enabled, a new Start press freezes the game beneath the fixed
**P A U S E D** message and silences cartridge audio. Another press resumes.
Start held across enabling must be
released first. Disabling an active pause schedules exact restoration in the
normal presentation window before updates resume. There are no Mode 0-specific
API restrictions or fallback conditions; literal and dynamic booleans have
identical semantics in both renderers and AUTO.

There are no system menu actions or progress callbacks. The former `pause_menu`
API has been removed. Game-defined menus call the save API directly.

The system sprite preserves frozen BG/framebuffer pixels and restores borrowed
VRAM/OAM/palette/register state on resume. Its font, spacing and behavior are
fixed. Mode 0 reserves one OAM entry, 64 OBJ scanline cycles, the last 2 KiB of
OBJ tiles and physical OBJ palette indices 241..245. Game limits remain 127
OAM entries and 1,162 worst-line cycles, including games with no save support
or with pause disabled. Resources stay reserved so enabling at runtime is safe.
See [pausing](pause-menu.md) and [paired ARM evidence](benchmarks/render-modes/pause-only-v2.md).

The system OBJ must not recolor frozen game objects. Mode 0 rejects an 8bpp
sprite source sheet containing palette indices 241..245, a print color in
that range, or an `sset` color that is nonliteral or in that range while
sheet/pose objects are drawn. `M0_PAUSE_PALETTE` identifies this failure at
the offending call; AUTO falls back to Mode 4. The current proof scans the
whole relevant source sheet, including currently unused cells. Packed 4bpp
pose variants instead reserve one of the sixteen palette banks for the UI,
leaving fifteen game banks. BG colors and `pal`/`palset` mappings are unrestricted
by this reservation: physical OBJ indices, rather than their mapped RGB
values, determine conflicts. Mode 4 has no game hardware OBJs and has no
corresponding source, palette, OAM or scanline restrictions.

`btn` and `btnp` remain renderer-independent. Start is reserved by the generated
loop only while system pause is enabled or closing. While disabled it is normal
game input, allowing file selection or naming menus to own it. Game updates,
drawing, `t`/`time`, and button-repeat ticks stop only during an active pause.
Resume suppresses held menu keys until release. System pause mutes both
speaker routes and holds native and imported songs at their
current musical position. One-shot samples may expire
while muted. Closing the overlay restores the active routes.
These rules are identical in both renderers and AUTO; manual Go Context input
polling without `PollPauseMenu` is unaffected.

`save_get`, `save_set`, `save_read`, `save_write`, and `save_pending` are **renderer-independent**:
they only access a numeric staging buffer and byte-addressed cartridge save
memory. They never read or mutate graphics state. Both renderers preserve all
64 signed 16:16 fields, error results, record ordering, and recovery behavior.
Slots 0..31 each have independent recovery copies; omitted slots retain the
original slot-zero layout. Dynamic slot expressions run once; invalid types,
fractions or ranges return -5 without changing staging or SRAM. `save_pending`
is a boolean five-second power-off reminder advanced by engine polls: 150 at
the ordinary clock, 300 with `frameClock: "display"`, including while paused;
it never blocks resume and does not acknowledge SD completion.
There are no Mode 0-specific restrictions or fallback conditions. In every
renderer, read/write keys must be literal strings of 1..32 bytes; invalid keys
fail compilation with source-positioned `SAVE_KEY`. Field indices and values
may be dynamic, including invalid types with the documented zero/false results.
Saving does not relax the rest of a scene's AUTO proof. Calls are synchronous;
write on explicit player actions rather than every update. See the dedicated
[saving guide](saving.md) and [parity/cost evidence](benchmarks/render-modes/saving-slots-v2.md).

### Read-only locals and palette constants

Lua locals marked `<const>` are read-only in every renderer. The compiler
checks writes against the lexical binding and reports `CONST_ASSIGN` at the
write. A numeric literal initializer, including a reference to an earlier
read-only literal, is substituted at reads before renderer selection. Other
initializers retain their Lua runtime evaluation. For `cls` with a runtime
color, forced Mode 0 reports `M0_CLS_SHAPE` and AUTO selects Mode 4.

The built-in names `BLACK`, `BLUE`, `PURPLE`, `GREEN`, `BROWN`, `GREY`,
`YELLOW`, `ORANGE`, `PINK`, `CYAN`, `DARK_GREY`, `DARK_GREEN`, `WHITE`,
`MAGENTA`, `RED`, and `DARK_BLUE` are renderer-independent constants based
on stock Aurora swatches.

A built-in name resolves to the lowest slot whose authored color exactly
matches its Aurora swatch after GBA BGR555 quantization. An absent match
reports `PALETTE_COLOR_MISSING` at the reference in any renderer. Stock
Aurora supplies all 16. A local can shadow a built-in, while a write to the
built-in binding reports `CONST_ASSIGN`. The resolved operand has the same
renderer behavior as its numeric slot, including draw-order, transparency,
resource and AUTO cost restrictions. Normal `pal` changes still
affect that slot at runtime.

Numeric color arguments specify slots in the active palette.

The [native parity and frame-cost record](benchmarks/render-modes/aurora-constants-v1.md)
compares the title fixtures with their equivalent literal-slot programs.

### Scene requirements

`mtile build -renderer mode0 project-dir` succeeds only when the analyzer can
prove all of these conditions:

- the sheet is 8x8-aligned, and the logical map dimensions are positive whenever
  `map()` is called (its authored planes may all be transparent);
- the bundled source contains no Mode 4-only raster/readback builtin;
- `_draw` has exactly one unconditional direct `cls([color])`, then zero to
  four unconditional direct `map(...)` statements. The `cls` color is omitted
  or statically lowers through the runtime's signed 16:16 conversion to an
  integer from 0 to 255; otherwise Mode 0 could not preserve the Mode 4
  no-op semantics of an invalid color. No return may appear before `cls`,
  including in a nested branch or loop, so the clear dominates every `_draw`
  return path;
- `map()` is the single automatic form and draws every non-empty authored
  plane. Every call with arguments starts with a unique static BG0..BG3 ID
  present in the asset; its remaining zero-to-seven arguments retain the
  source/destination/size/mask order and defaults. Explicit calls appear in
  ascending back-to-front order and cannot be mixed with `map()`;
- every map viewport has a static width no greater than 64 cells and a static
  height no greater than 32 cells; map origin, destination, layer mask, camera,
  and the logical map size may be dynamic/large;
- all `spr`, supported `sspr`, `pspr`, `anim`, `animframe`, and `print` calls run from `_draw`, including
  through user helpers (including helpers used inside expressions), `if`
  branches, and numeric `for` loops with a proven finite trip count. Every
  possible bound and step must allow termination without signed 16:16 wrap.
  The finite-set proof rejects any combination over 128 trips. Fixed literal
  loops with a known larger count still have that count charged to the budget.
  Generic `for`, `while`, and `repeat` loops that reach
  `spr`/`sspr`/`pspr`/`anim`/`animframe`/`print` cannot prove an object count, so forced Mode 0 fails
  with `M0_OBJ_BUDGET` ("unproven object count") and AUTO falls back to Mode 4.
  They are not required to be top-level statements in `_draw`. `cls` and `map`
  remain unconditional direct `_draw` statements. `spr`/`sspr`/`pspr`/`anim`/`animframe` may follow any
  materialized explicit map
  (including when the object call lives in a helper invoked after that map)
  and thereby occupy its exact object-depth lane; an object behind every
  materialized BG is unrepresentable. `pspr` uses compiled pose layouts and
  disjoint streamed tile windows alongside ordinary sheet objects. Precise
  pose-ID proofs narrow the budget; otherwise all authored poses are considered.
  Mutually exclusive `if`/`elseif`/`else` paths retain every pose call site and
  text glyph for allocation. OAM counts and each hardware scanline use
  independent maxima across alternatives, then add the surrounding draws;
  the branch using most objects need not have the highest scanline cost.
  Nested helpers and branches follow the same rule. Ordinary sprite packing
  is discounted in a branched scene only when every possible packed source
  fits the shared cache; otherwise the proof charges its per-cell fallback.
  Empty or out-of-range poses are no-ops. Up to 127 bounded pose invocations
  may share a frame, subject to the actual hardware budgets. Streamed windows
  use up to 480 OBJ tiles, reduced by the selected text allocation or to 416
  when the ordinary-sprite packing cache is linked; identity-mapped `spr`/`sspr` source
  tiles are reserved before those windows. Background `sset` edits preserve
  separate-bank poses and update shared-sheet poses on the next draw. Standalone `print` follows every map. Scene-bank atlas text can follow any materialized map. After
  the deterministic packing plan they use at most 127 OAM entries and at most
  1,162 game OBJ rendering cycles on every scanline. Literal Y positions are
  first quantized exactly like the runtime's signed 16:16 numbers, then compose
  as circular 8-bit hardware intervals; independently dynamic Y positions and
  object groups separated by a `_draw` camera change are conservatively assumed
  to coincide. The analysis includes camera changes in loop bodies and
  conditions, including calls through user helpers. A camera change in a loop
  with unproven bounds leaves the camera position unknown after the loop.
  Static text X positions include wrapping at the selected font advance. Dynamic
  text X positions and camera phases use a conservative coincident-glyph bound.
- `spr` uses a source ID whose complete integer set is statically proven:
  an integer literal, a scalar assigned from an explicit finite integer set,
  a helper/local/parameter/field expression built from those values, or a
  public numeric builtin (`flr`, `ceil`, `min`, `max`, `mid`, `abs`, `sin`,
  `cos`, `rnd`, and arithmetic, including `%` ranges). Array indexes of a
  numeric table literal, indexes into a nested named numeric array field of an
  immutable table (`idle.fr1[1]`), and parameters narrowed by a returning comparison
  guard (`if n < 1 or n > 5 then return`) are included. Width and height are
  proven integers from 1 to 32: either literals or the same finite integer
  sets as IDs. The object budget uses the worst proven width and height, so a
  call that may be 1x1 or 2x2 counts as four OAM entries. x/y and flips may
  be dynamic;
- `sspr` uses a static, in-bounds, 8x8-aligned source rectangle and performs no
  scaling. The rectangle is a proven singleton integer for `sx`/`sy`/`sw`/`sh`
  (and `dw`/`dh` when present): an integer literal, or the same finite-number
  proof as `spr` IDs restricted to one value, including indexes into a numeric
  table literal (`idle={0,8,40,80}` then `sspr(idle[1],idle[2],idle[3],idle[4],x,y)`,
  or a nested named numeric array (`idle={fr1={0,8,40,80}}` then `idle.fr1[1]`).
  A set of more than one source value, an unproven index, or a mutated table is
  not eligible. Destination position and flips may be dynamic;
- `print` uses the four-argument form with printable UTF-8 literals, proven
  decimal numbers, `tostr(number)`, or bounded concatenations of those values.
  The original expression evaluation, conversion and allocation semantics are
  preserved. Numbers reserve the decimal charset `-.0123456789` and at most
  12 characters. Direct `flr`/`ceil` results need at most six.
  For `flr(mid(lo, value, hi))` with ordered literal integer endpoints in
  −32768..32767, the longer decimal endpoint bounds the character count.
  The atlas needs digits and, for a negative lower bound, the minus sign. Unbounded strings,
  `chr`/`sub`, booleans, hex conversion and control sequences remain unproven
  and fail forced Mode 0 or make AUTO fall back with source-positioned
  `M0_PRINT_SHAPE`. Selecting a Greek, German, international or custom font
  does not itself require Mode 4. Missing glyphs and malformed UTF-8 use the
  same question-mark artwork, selected horizontal advance and ten-pixel line spacing.
  Non-empty calls require a literal color 1..255, excluding the system's
  reserved OBJ colors 241..245. Color 0 remains unproven because ordinary
  OBJ palette slot zero is transparent while software print draws it opaquely.
  x/y preserve the existing explicit/non-numeric cursor semantics.
  The normal backend interns `(codepoint,color)` tiles in ROM: one 8x8 tile
  when rows 8/9 are blank, otherwise an exact 8x16 pair. The reservation grows
  downwards from physical OBJ tile 480 as required, with a 32-tile minimum;
  32 is no longer the capacity limit. Sprites and pose banks must fit below
  that reservation. The ordinary packing cache is disabled when text needs
  its range. Standalone text aliases and editor locks stay at sheet IDs 480..511. Scene banks preserve those background tiles.
  Each character occurrence still consumes one OAM entry on this atlas path.
  In standalone projects with resident color variants, or text-only projects exceeding 127 character
  occurrences without `spr`/`sspr`/`pspr`, text uses a shared 4bpp palette with
  at most 15 text colors and compiler-sized transparent OBJ surfaces. The
  allocator reserves **two** copies of the proven maximum surface tiles.
  `PrepareRender` uploads the next frame into the inactive bank while current
  OAM continues referencing the displayed bank. VBlank changes OAM only;
  font-pixel transfers cannot extend the visible map/audio commit. Positioned
  text-only helpers can combine literals, numeric prints and conditional
  concatenations into one surface without crossing another draw or camera
  change. Other calls retain individual surfaces. The compiler accounts for
  rectangle padding, wrapping, clipping, branch maxima, actual hardware shapes
  and scanline widths. The surface proof includes all six bitmap columns
  even when the next character starts inside that width. Real shared VRAM, OAM or scanline exhaustion remains a stable
  `M0_RESOURCE_LIMIT`/`M0_OBJ_BUDGET` rejection or AUTO fallback.
- `clip` is only `clip()` or `clip(0,0,240,160)`;
- `pal`/`palt` run outside `_draw`, including through every helper reachable
  from `_draw`; palette reset, layer reset, draw/display remaps, and the default
  transparency no-op forms are supported, but arbitrary transparent keys are
  not;
- user code does not call or retain `_init`, `_update`, or `_draw` as a value;
  the generated lifecycle is the only invocation path, which preserves the
  proven render-frame boundary and resource-call bounds; and
- `sset` is a direct unconditional statement in `_init` or `_update`; `_init`
  mutations commit while force-blanked and `_update` permits at most 16 calls
  so the visible dirty-tile upload is bounded to VBlank; and
- when native audio is linked and four BGs are materialized, no `sset` or
  `pal` call is reachable from `_update` or `_draw`, including through helpers.
  This combination has no proven VBlank commit bound: forced Mode 0 rejects it
  at the mutation call with `M0_RESOURCE_LIMIT`, and AUTO falls back to Mode 4.
  Initialization-only mutations remain supported while force-blanked. Unused
  authored audio does not trigger this restriction, nor do four authored
  planes when fewer than four are drawn; and
- the BG tile budget fits: zero/one/two/three/four map layers allow at most
  1024/960/896/832/768 sheet cells respectively.

`camera`, `sset`, both `mget`/`mset` arities, and `fset` are supported. Large
logical maps use a deterministic 64x32 hardware window; mutations patch or invalidate only the
affected visible tile/map state and off-screen cells never alias a wrapped
screen-block entry. Layered mutation patches only hardware passes backed by
the same logical source BG. An `mset`/`fset` after a map pass leaves that already
rasterized frame unchanged and rematerializes the affected layer on the next
pass, matching Mode 4 call-order semantics. Each map pass owns a regular 8bpp
BG layer, objects/text use OAM and OBJ VRAM, source color 0 remains transparent, and
`cls` supplies the backdrop. With no `map()` calls, no regular BG is enabled;
backdrop-only and OBJ/text scenes remain valid Mode 0 frames. The Mode 4
framebuffer and page-copy code are excluded by build tag. Unsupported forced
Mode 0 source fails before TinyGo
with a source position and stable `M0_*` reason code; it is never approximated.

The optional OBJ animation bank is stored in ROM. Its 512×320-pixel editor
pages describe artwork locations independently of VRAM allocation and global
pose IDs. PAGE+ adds another page until the 65,536 source tile positions are
used; after 25 full pages, the final page is 512×192 pixels. Named clips in
`assets/animation.json` store ordered pose IDs, FPS and loop behavior. `anim`
selects a pose from those immutable tables
and follows exactly the `pspr` rendering path. `animframe` reads the same
tables through the same path and differs only in selection. It draws the
explicit zero-based frame index it is given, with no FPS, clock or loop
involvement, and draws nothing for an invalid index. Builds store each exactly equal
nonblank 8×8 pixel pattern once and skip blank patterns, preserving logical
source IDs. This saves ROM; it does not relax active-pose tile, OAM, scanline,
or transfer budgets. Normally an entire animation library stays in ROM while
only its current visible poses occupy OBJ VRAM.

If the existing streaming-window or upload proof fails, Mode 0 can instead
keep an immutable reachable pose library resident in OBJ VRAM. This alternative
requires no `sset` anywhere in the program and complete source pixel data at
build time. It preserves each hardware object's exact contiguous tile pixels,
layout, authored flips, and painter order, sharing equal pixel runs across
poses and draw sites. The resulting bank must fit after every reachable
legacy sprite tile and below the text and ordinary-object packing reservations
(at most 480 8bpp-equivalent tiles in total). Unreachable poses do not consume this bank;
unknown pose IDs or clip names still conservatively include every possible
pose. The bank uploads once while the LCD is force-blanked, so animation and
motion subsequently change OAM without visible pose uploads or EWRAM staging.
Already accepted streaming scenes keep their existing allocation. A library
that cannot fit retains the original streaming proof and its stable,
source-positioned rejection or AUTO fallback. Residency does not relax finite
draw counts, OAM, scanline, layering, palette, or native-audio restrictions.
See [resident-pose evidence](benchmarks/render-modes/pose-resident-v1.md).

Literal `pspr` pose names and `anim` clip names resolve to indices at build
time. `pspr("hero_idle", x, y)` is lowered to the identical numeric call before
renderer selection, including its subset budget, flips, variants, and argument
evaluation. Names are case-sensitive, nonempty string literals (parentheses
are allowed); generated symbols and dynamic string lookup are not supported.
Missing names fail every renderer with source-positioned `PSPR_UNKNOWN_POSE`
and a nearby spelling suggestion when available. Names survive other poses'
deletion/reordering; renaming or deleting the referenced name fails the build.
Numeric calls retain signed 16:16 conversion and invalid-ID no-ops. A proven
out-of-range numeric literal emits a nonfatal `PSPR_ID_OUT_OF_RANGE` warning;
dynamic numeric IDs keep their behavior, and stale in-range IDs cannot be
detected. No names or lookup tables are added to pose runtime records. See
[named-pose parity and cost evidence](benchmarks/render-modes/pose-names-v1.md). A whole-program
allocation proof lets pose/clip-only games omit Lua heap storage and root
registration, including games that choose between static clip names in global
variables. Programs that create strings or tables retain their heap and GC
roots. Immutable OBJ pixels are word-aligned in ROM so pose staging can use
aligned ARM copies; unchanged poses retain their staged tiles. These are
implementation optimizations and do not relax the scene proof or change
playback semantics. See the [CPU and memory audit](benchmarks/render-modes/obj-optimization-v1.md).

### Background animation clips

`assets/bg-animation.json` registers named background clips beside the
existing animation bank. The schema is version 1. Each clip owns ordered
tracks.

```json
{"version":1,"clips":[{"name":"course_tiles","loop":true,
  "tracks":[{"destinations":[207,208],"ticksPerFrame":8,"phaseTicks":0,
             "frames":[[207,208],[320,322]]}]}]}
```

A track animates a fixed group of background characters. `destinations`
lists the authored tile IDs it rewrites, and every entry of `frames` supplies
one source tile per destination, in the same order. Loading validates the schema
version, case-sensitive unique clip names, nonempty tracks and frames, an
explicit `ticksPerFrame` above zero, a nonnegative `phaseTicks` (an omitted
phase is 0), rows of exactly one source per destination, destination tiles
inside the sheet and never tile 0, source tiles inside the sheet, and that no
destination is animated twice in one clip.

`bganim("clip", tick)` is a pure function of the scene tick the program
passes in. For a looping clip the frame is
`floor((tick + phaseTicks) / ticksPerFrame) % frameCount`. A clip with
`loop` false or omitted holds its final frame once the quotient reaches it.
Each call then stages that frame's source/destination pairs in track order
through the same requests `bgcopy` makes, so source 0 clears a character,
a source equal to the destination restores its authored pixels, and the last
request for a destination in a frame wins. The tick is evaluated once per
call as an integer, with no generated frame-time floating point.

Both APIs share one budget and one packing decision. A build merges every
literal `bgcopy` destination with the destinations of every reachable clip,
rejects more than 16 distinct destinations with `M0_BGCOPY_BUDGET`, and keeps
each of those characters a unique hardware character in the Mode 0 background
packing. Clips compile to static bounded data and operations. The clip tables
never enter the cartridge, no Lua heap support is required for the asset, and
no tile ID is looked up at runtime.

See the [clip API benchmark evidence](benchmarks/render-modes/clip-api-v1.md)
for measured renderer parity and cycle counts.

### Finite-map caching and hardware scrolling

An admitted `map` rectangle can now remain in the existing 64x32 screen shadow
and VRAM across camera moves, including whole-tile moves. This is a runtime
optimization of the same finite map semantics; it adds no public API, changes
no renderer classification, and does not expand AUTO eligibility. Give `map`
the stable source rectangle and move `camera` to benefit from hardware scroll
registers without rebuilding a sliding source window.

Caching requires a full-screen clip and a viewport that cannot see a repeated
hardware copy of the finite rectangle. For source origin `(cx,cy)`, destination
`(x,y)`, size `(w,h)`, and camera `(camX,camY)`, define
`left = camX-x-cx*8` and `top = camY-y-cy*8`. The exact conditions are
`w*8-512 <= left`, `left+240 <= 512`, `h*8-256 <= top`, and
`top+160 <= 256`. The rectangle still obeys the existing 64x32 admission limit.
Outside these bounds the existing viewport materializer is used automatically;
the renderer does not wrap a finite Lua map or approximate its clipping.

A `map` call without a size covers the clip. Mode 4 counts every cell hidden
before the clip as part of that rectangle; once the camera is far enough into
a wide or tall map for that count to exceed 64x32, Mode 0 starts the
rectangle at the first visible cell instead. Cells keep their positions, so
the image is identical.

### Linked tiles

A shared tile linked to a pose or clip in `assets/tilelinks.json` never draws
as a map tile. Each `map` call draws the linked objects of its visible cells
after its tiles, in row-major order, exactly like `pspr`/`anim` calls at that
point; the map's flag mask filters linked marker IDs using their current
`fget` flags too. An omitted width or height includes off-screen anchors
whose poses reach into the clip; a positive size still limits the explicit
source rectangle. The map still stores the tile for `mget`, `fget`, and
`mset`. See the [tile links guide](tile-links.md) for the full semantics.

Mode 0 hides linked tiles from every BG shadow (viewport, full-rectangle
cache, and `mset` patches) and draws the objects through the pose machinery.
The compiler adds one pose call site to each `map` call, repeated once for the
most linked cells that call can show at once: the largest count in any window
of the call's cell size (or the screen widened by the objects' reach) over
each drawn plane. Positions are treated as unknown and flips as absent, so the
OAM and scanline proofs assume every object coincides. Those sites share the
ordinary 127-entry, 1,162-cycle, and OBJ VRAM budgets.

The count is sound only while linked cells stay where the map placed them, so
Mode 0 rejects any `mset` whose value may be a linked tile. A value must be a
literal or a finite set that the ID analysis enumerates, and none of its
values may be linked. Expanded multi-result argument lists such as
`mset(values())` are rejected for linked maps because the syntax's last
expression need not be the written tile ID. A linked or unproven ID, or an
expanded argument list, fails forced Mode 0 with `M0_TILE_LINKS` at that
`mset`, and AUTO falls back to Mode 4. Mode 4 has no
such restriction: placing a linked tile on a cell outside the build-time index
switches that layer to scanning its visible cells.

Independent runtime pixel fixtures cover both lookup paths, live flag changes,
all mask defaults, right/bottom reach, and explicit rectangle limits in both
renderers. The [native regression records](benchmarks/tile-links/README.md#regression-call-shapes)
add synchronized pixel comparisons and cycle measurements for filtered maps
with default or explicit extents and unlinked `mset` writes.

The cache uses the existing screen storage and one state flag per BG. Source,
size, flags and cache/materializer transitions invalidate it as needed. `mset`
and `fset` also update affected cached off-screen cells, since those cells can
later scroll into view; cells outside the cached rectangle cannot alias it.
Mutations after a map pass retain the existing draw-order snapshot semantics.
Resident and streaming logical maps use the same visible result.

Independent finite-map pixel fixtures cover wrap boundaries, negative origins,
four and sparse planes, clipping, masks, mutation and streaming. Native examples
and before/after CPU/upload measurements are recorded in
[the general optimization report](mode0-general-optimizations-2026-09-06.md).

A bounded runtime `spr(id, ...)` variable must be initialized by an
unconditional top-level or direct `_init` assignment. Every assignment to that
same scalar must be either an integer literal, an immutable top-level integer
constant, or arithmetic the compiler can close to a finite integer set. The
enumerated form is:

```lua
PLAYER_IDLE = 1
PLAYER_RUN_A = 32
PLAYER_RUN_B = 35
player_sprite = PLAYER_IDLE

function _update()
  if btn(0) then
    player_sprite = PLAYER_RUN_A
  else
    player_sprite = PLAYER_RUN_B
  end
end

function _draw()
  cls()
  spr(player_sprite, 40, 60)
end
```

The set above is exactly `{1,32,35}`; IDs need not be adjacent. Increment and
decrement counters are closed by abstract interpretation across complete
`_init`/`_update`/`_draw` callbacks, including Pico-8 `+=` / `-=`, wrap
assignments such as `if sprite == 9 then sprite = 1 end` or `if sprite > 8`,
modulo reduction, frozen integer bounds assigned once at top level or in
`_init`, and helpers statically inlined from those callbacks. The proof is the
values the variable can hold when `_draw` starts, so a wrap sentinel that only
exists between statements inside `_update` is not a drawn id. An unguarded
`sprite += 1` with no reset or modulus still fails. `_draw` called from
`_update` or `_init` also fails closed, because the callback boundary no longer
hides those intermediates.

A `spr` id may
also be a helper, local, parameter, or field expression whose integer set the
analyzer can close: public numeric builtins (`flr`, `ceil`, `min`, `max`,
`mid`, `abs`, `sin`, `cos`, `rnd`), arithmetic including `%` ranges, numeric
array-literal indexes, returning comparison guards that close a parameter to
a finite integer range or equality set, user functions that only return those,
and field increments that stop at a compared bound. Unbounded or
unknown ids still fail. Forced Mode 0 rejects them with source-positioned
`M0_SPR_SHAPE`; AUTO uses the same diagnostic and falls back to Mode 4. Every
enumerated source rectangle must fit the sheet, OBJ IDs 0..479, the optional
text reservation, and the existing OAM/scanline budgets. This is renderer
eligibility only and does not change `spr()` semantics in either renderer.
Named clip playback is provided separately by `anim()`.

For `pspr` and `anim`, both renderers preserve the same calculated rectangle
when flipping: each flipped axis adds `min + max` to the supplied coordinate
before the internal origin-relative mirror. Bounds are the union of local
8×8 part rectangles, including signed offsets and tile padding. `pspr` uses
its own pose; `anim` uses every pose referenced by that clip. Empty poses do
not enlarge the union. Camera and authored per-part flips still compose with
this adjustment, and unflipped drawing is unchanged. The two signed 32-bit
adjustments live in ROM metadata; there is no gameplay bounds scan or
flip-only pixel transfer. Existing manual flip position offsets must be
removed when rebuilding. This changes neither Mode 0 eligibility nor the
resource and fallback conditions listed below.

The [automatic flip verification](benchmarks/render-modes/pose-flip-v1.md)
checks both renderers against independent expected pixels across 120 game
frames and every sampled Mode 0 LCD scan. It also covers one pose shared by
clips with different bounds and confirms zero tile uploads for cached flips.

The enumerated set may include `0`, so a one-cell dynamic draw can use
`0` as its inactive value. Under Mode 0, `spr(0,x,y)` consumes no runtime OAM
entry when logical sprite 0 contains only the default-transparent source color
0. This is a semantic fast path, not a compiler-budget discount: every such
call still counts as one OAM entry and eight scanline cycles in the static
worst-case proof. If authored data or `sset()` makes any sprite-0 pixel
nonzero, tile 0 is synchronized into OBJ VRAM and the same call draws a normal
hardware object; changing the last nonzero pixel back to 0 restores the
inactive path in that frame. Map cell ID 0 remains the empty-map sentinel and
is never populated from the mutable sprite-0 OBJ tile.

Explicit `map(bg,...)` calls also define exact object-depth lanes without a new
Lua argument. Mode 4 already paints in statement order. Mode 0 counts only the
non-empty planes that receive dense hardware BG slots; after the `k`th such map
out of `N`, `spr()`/`sspr()` uses OBJ priority `N-k`. Because an OBJ wins a tie
with a BG of the same priority, the object is in front of every map already
drawn and behind every later map:

| Four-BG statement position | OBJ priority | Result |
| --- | ---: | --- |
| after BG0 | 3 | in front of BG0, behind BG1-BG3 |
| after BG1 | 2 | in front of BG0-BG1, behind BG2-BG3 |
| after BG2 | 1 | in front of BG0-BG2, behind BG3 |
| after BG3 | 0 | in front of every BG |

Empty logical planes create no phantom lane. `map()` in its automatic form
materializes every non-empty plane as one indivisible operation, so objects can
only follow it in the front lane. GBA OBJ priority has no value below all four
BG priorities; a `spr`/`sspr` before the first materialized map therefore fails
forced Mode 0 with source-positioned `M0_SPR_SHAPE`, while AUTO falls back to
Mode 4. Multiple objects in one lane retain their ordinary painter order.
`print()` is front-only in standalone projects. In scene groups, atlas text
can share the depth of a pose between two materialized maps.

Within that existing proof, immutable `spr(...,2,2)`/`spr(...,4,4)` calls and
exact, unscaled 16x16/32x32 `sspr` rectangles use one square hardware OBJ
instead of four/sixteen 8x8 objects. The link-time optimization reserves OBJ
tiles 416-447 as a 32-cell mixed cache: a unique 16x16 source consumes four
contiguous cells and a unique 32x32 source consumes sixteen. First use uploads
the rectangle in row-major hardware order and later frames reuse it. It is
enabled only when there is no `sset` call and every statically referenced
sprite cell is below 416. Any bounded runtime source variable currently
disables this whole-cart packing optimization and retains the ordinary
metasprite path, whose allocation is independent of the selected frame. If the
cache cannot fit another rectangle, that draw
retains its ordinary four/sixteen-object metasprite path. OBJ text keeps tiles
448-479. The analyzer simulates the same first-use/cache-capacity order as the
runtime: a packed rectangle costs one OAM entry, while a fallback costs all of
its cells. Packing does not reduce scanline rendering time: normal OBJ cost is
still its pixel width, so both a packed 32x32 and one visible row of its
metasprite fallback cost 32 cycles.

The hardware has 1,226 cycles with H-Blank Interval Free disabled (`308*4-6`);
the game ceiling is 1,162 after reserving 64 for the pause overlay. X position never discounts the
proof because horizontally undisplayed OBJs can still consume evaluation work.
The 8-bit Y model includes hardware wrapping and a shared dynamic camera shift.
Any source that exceeds 127 OAM entries or the scanline-cycle ceiling fails
forced Mode 0 with `M0_OBJ_BUDGET`; AUTO falls back to Mode 4 with the same
source-positioned diagnostic.

BG identity has two unambiguous forms. `map()` automatically draws all
authored non-empty planes in logical BG0-to-BG3 order. `map(bg, ...)` selects
one logical plane; every argument after `bg` is optional. BG0 is back and BG3
is front. Empty logical gaps are removed from storage and Mode 0 allocation:
if only BG1 and BG3 contain cells, they occupy two dense hardware BG slots
while retaining their logical IDs and painter order. A legacy `mset(x,y,id)`
keeps initially empty BG0 resident; `mset(bg,x,y,id)` keeps a literal target
resident, while a dynamic target conservatively retains every logical plane.

Mixing `map()` with explicit calls, duplicating a plane, using a
dynamic/missing ID, reversing order, or nesting/conditioning a map call is an
invalid cross-renderer API program and fails with `MAP_EXPLICIT_CONTRACT`
rather than falling back. The final optional argument remains the sprite-flag
mask and defaults to zero. Existing positional calls migrate by prefixing BG0
or another intended plane: `map(mx,my,...)` becomes `map(0,mx,my,...)`.

## Graphics API

| Builtin | Class | Reason and Mode 0 condition |
| --- | --- | --- |
| `cls` | Mode 0 conditional | A frame-initial clear can reset the backdrop and assigned BG/OAM layers. Multiple clears, a clear after drawing, or reliance on the persistent framebuffer requires Mode 4. |
| `pset` | Mode 4 only | Writes one arbitrary pixel into the current composed image. Mode 0 tile data is not a screen-sized writable pixel buffer. |
| `pget` | Mode 4 only | Reads the result of earlier draw calls from the composed framebuffer. Tile/OBJ VRAM does not contain that composited screen image. |
| `line` | Mode 4 only | Produces arbitrary pixel coverage rather than reusable tile cells. |
| `rect` | Mode 4 only | Its inclusive, camera-aware, clipped raster semantics require arbitrary pixel writes. |
| `rectfill` | Mode 4 only | Arbitrary coordinates, sizes, overlap, and clipping require bitmap rasterization. |
| `circ` | Mode 4 only | Midpoint-circle pixels cannot generally be represented as a fixed tile or OBJ allocation. |
| `circfill` | Mode 4 only | Arbitrary span-filled circles require bitmap rasterization. |
| `pspr` | Mode 0 conditional | Accepts a numeric ID or case-sensitive literal pose name. Literal names lower to identical numeric calls before renderer selection; missing names fail all renderers with source-positioned `PSPR_UNKNOWN_POSE` and a close spelling suggestion when available. Numeric out-of-range literals emit nonfatal `PSPR_ID_OUT_OF_RANGE` warnings without changing invalid-ID no-ops. Names add no runtime storage or lookup and preserve every existing restriction below. Draws an authored pose from the animation bank, or the shared sheet when no animation bank exists. Call-level flips mirror inside its build-calculated local tile bounds, preserving the bounds at the same destination. The compiler packs complete nonoverlapping unflipped tile rectangles into exact 8–64px hardware objects; overlapping or individually flipped parts retain their original cell semantics. Known IDs use a subset budget; unknown IDs conservatively use every authored pose. Bounded invocations may mix with `spr`/`sspr` and use mutable shared-sheet art. Nonoverlapping streaming windows, or the exact immutable resident bank described above, must coexist with static sheet objects, text, and any ordinary-object packing cache within OBJ VRAM. Programs using `sset` cannot use the resident alternative. Both paths must satisfy finite-draw, OAM, scanline, and applicable upload budgets. An oversized or unbounded scene fails forced Mode 0 and makes AUTO select Mode 4; the runtime never silently truncates an admitted scene. |
| `anim` | Mode 0 conditional | Selects a registered clip frame at saved FPS, then uses the pose draw path and budgets. Call-level flips use one build-calculated union of every referenced pose’s local tile bounds, not the current frame’s bounds; this fixes the mirror axis throughout playback. Omitted elapsed time follows the shared game update clock; explicit seconds clamp below zero, loop or hold the last frame according to the clip. Literal names budget that clip; dynamic names budget all registered clips. Empty/missing dynamic names draw nothing; missing literal names fail with `ANIM_UNKNOWN_CLIP`. Bounded `_draw` invocations must satisfy the same ordering, VRAM, OAM, scanline, and transfer proofs as `pspr`; otherwise forced Mode 0 fails and AUTO uses Mode 4. |
| `animframe` | Mode 0 conditional | `animframe(name, x, y, frame [, flip_x [, flip_y]])` draws one explicit zero-based integer frame of a registered clip. It uses the same clip lookup, the same build-calculated union reflection area, the same pose draw path, the same site allocation, and the same working-set, VRAM, OAM, scanline and transfer proofs as `anim`. Only frame selection differs. The index is independent of the clip's FPS, loop flag, elapsed time, and every clock, so it never advances by itself. A fractional, negative, out-of-range or non-numeric frame draws nothing, as do an empty clip and a missing dynamic name. Literal names resolve to a clip index at build time and missing literal names fail every renderer with `ANIM_UNKNOWN_CLIP`. A literal name with a literal frame narrows the proof to that single pose, while a dynamic name or frame budgets every reachable pose exactly as `anim` does. |
| `bganim` | Forced Mode 0 | `bganim("clip", tick)` in `_draw` stages one registered background clip for an explicit nonnegative whole-number scene tick. It is stateless. The same tick always stages the same frame, and nothing advances between calls. Every staged source/destination pair goes through the `bgcopy` machinery, so VBlank commit, persistence, last-request-wins replacement, display-clock, mapped-background, no-`sset`, original-sheet/map/flag semantics and the shared 16-destination budget are exactly `bgcopy`'s. Clip names must be string literals, matching `bgcopy`'s static destination proof. An unknown literal, a dynamic name, a wrong arity, an invalid clip or an unsupported renderer fails the build with a source-positioned `M0_BGANIM_*` diagnostic. An invalid dynamic tick is a runtime no-op. See [Background animation clips](#background-animation-clips). |
| `spr` | Mode 0 conditional | A literal source or scalar assigned only from an explicitly enumerable integer frame set can become hardware OBJ/metasprites when every candidate fits resident tiles plus OAM, scanline, size/shape, flip, layering, clipping, and the order-derived BG depth lane. Width and height use the worst proven 1..32 values in the object budget. An enumerated one-cell ID 0 is an OAM-free runtime inactive slot only while its logical source tile is fully default-transparent; the static proof still budgets it conservatively. Arithmetic, table, and helper-derived IDs are admitted when the finite-number proof above succeeds; otherwise use Mode 4. |
| `sspr` | Mode 0 conditional | Requires a backend-proven pixel-identical mapping: an 8x8-aligned in-bounds source rectangle whose `sx`/`sy`/`sw`/`sh` (and `dw`/`dh` if present) are proven singleton integers, not merely similar crops. Literals and singleton table-index/helper results from the `spr` finite-number proof count, including indexes into a nested named numeric array field (`idle.fr1[1]` when `idle.fr1` is a single immutable `{0,8,40,80}`-style table). A multi-value set or unproven index does not. Like `spr`, an admitted call after a materialized explicit map derives its OBJ depth from painter order. Arbitrary source crops, resampling, or scaling require Mode 4. |
| `map` | Mode 0 conditional | `map()` draws every authored non-empty plane. Any 1..8-argument call uses its first argument as logical BG0..BG3 and keeps the remaining optional source/destination/size/mask semantics. Larger logical maps and compact multi-plane maps use deterministic layer-aware window streaming; the selected dense BG/screen-block and tile budgets must fit. Outside scene groups, retained compact maps select a link-time compact runtime in both renderers; large maps select the fixed streaming runtime in Mode 0, while Mode 4 keeps the semantically identical generic path because target benchmarks reject the fixed variant there. Linked tiles draw their poses or clips instead; see [Linked tiles](#linked-tiles). |
| `camera` | Both | It is logical draw state. Mode 0 can apply it through BG scroll and OBJ coordinates; other reachable calls still decide whether that frame is compatible. |
| `clip` | Mode 0 conditional | Only `clip()` and `clip(0,0,240,160)` are currently admitted. Every other clipping rectangle requires Mode 4; a forced Mode 0 build rejects it. |
| `pal` | Mode 0 conditional | Display-time palette remaps are native. Draw-time remaps are compatible only when palette/tile/OBJ assignments can preserve every simultaneous remap without conflicts or excess duplicated assets. |
| `windowmask`, `windowspan` | Forced Mode 0 | Programs WIN0 inside and outside masks and one interval per visible screen row. The renderer stages two small row tables and commits the finished back table during VBlank. DMA0 is reserved while the window is active. |
| `bgcopy` | Forced Mode 0 | From `_draw`, copies one immutable authored tile into an existing BG character slot during the next VBlank. It persists until replaced or the scene is initialized. Both tile IDs must be literals, destination must be nonzero, and the source may be zero for transparency. Requires the display clock, at least one mapped BG, no `sset`, and at most 16 distinct destinations. Map IDs, flags, the original sprite sheet and OBJ pixels are unchanged. |
| `darkness` | Forced Mode 0 | Stages a hardware brightness decrease from `_draw` for the next successful VBlank. Scanline windows retain control of the color effects mask. |
| `palt` | Mode 0 conditional | Only default-transparency reset/no-op forms outside `_draw` are currently admitted. Arbitrary transparent source colors require Mode 4; asset conversion is not a current public fallback. |
| `color` | Both | Changes logical default draw/text color and does not itself rasterize. |
| `cursor` | Both | Changes logical text position/color and does not itself rasterize. |
| `print` | Mode 0 conditional | Selected-font printable UTF-8 literals, proven decimal numbers, `tostr(number)`, and bounded concatenations use exact hardware OBJ text. The normal ROM atlas grows from the shared OBJ bank instead of imposing a 32-tile capacity. Standalone projects with resident variants or eligible text-only draws use palette-compatible 4bpp surfaces, automatically group eligible positioned text helpers, and upload into an inactive double-buffered OBJ bank before VBlank. The selected horizontal advance, ten-pixel line spacing, missing-glyph fallback, return value, cursor and painter order are preserved. The four-argument literal-color form, bounded call/occurrence shapes, proven painter order, full-screen clipping, palette compatibility and true VRAM/OAM/scanline budgets remain mandatory. Unbounded strings, controls, `chr`/`sub`, hex output, unproven values and opaque color zero remain unproven and produce source-positioned `M0_PRINT_SHAPE`; resource exhaustion uses `M0_RESOURCE_LIMIT` or `M0_OBJ_BUDGET`. Standalone prints follow every map. Scene groups admit heapless atlas calls after the first materialized map, with additional restrictions described in the scene section. |

The classification is intentionally semantic, not merely based on whether a
similar picture could be produced. A Mode 0 backend must not silently round
coordinates, discard sprites, change overlap order, substitute a different
palette mapping, or return an invented value from `pget`.

### Window masks and fades

Call `windowmask(inside, outside)` in `_draw` to reset the scanline
window. Each mask is a number from 0 to 63. Bits 0–3 enable the
materialized backgrounds in draw order, bit 4 enables hardware objects
and bit 5 enables color effects. For each screen row, set
`windowspan(y, left, right)` with y in 0–159 and endpoints in 0–255.
The span includes the left endpoint and excludes the right. An invalid
row or endpoint is ignored. An unset row or a pair of equal endpoints
gives an empty span. `windowmask()` or an invalid mask disables the
window. These calls use WIN0 and DMA0. They require explicit arguments
and cannot run during initialization or updates.

`darkness(level)` in `_draw` requests a hardware fade. The renderer
clamps the integer level to 0–16. Zero leaves colors unchanged, 16
gives black wherever the window allows effects. The last request wins.
The window and fade reset on each draw. If the next VBlank commit is
skipped, the previous complete image and its effects stay visible.

The mGBA test `TestLiveSceneWindowDarkness` alternates a diagonal strip
and a full blackout. All pixels matched the expected masks across 120
scans. The peak frame used 17,825 cycles and no frame missed its
deadline. Run it with the [scene cut tests](#independently-planned-mode-0-scenes).

## Asset API

These calls access the same logical cartridge data in both backends. `mset`
is Mode 0 conditional when linked tiles require an object-count proof. A
Mode 0 implementation also synchronizes the logical data with separate
visible VRAM tile/map copies.

When no `sset` call exists, the generated compact sheet is immutable. Mode 4
selects a measured compile-time read-only sampler that removes the mutable
representation branch. Mode 0 keeps the generic sampler because the analogous
representation specialization improved cold upload but slightly regressed
steady frame time. Its narrower immutable-sheet tag instead removes the
unreachable per-frame dirty-tile scan while retaining the faster generic
sampler. These build choices do not change either API's semantics.

| Builtin | Class | Mode 0 responsibility |
| --- | --- | --- |
| `sget` | Both | Read the logical 8bpp spritesheet, not whichever compact VRAM copy happens to be resident. |
| `sset` | Both | Update the mutable logical sheet and invalidate or upload every affected BG/OBJ tile before it is next drawn. Mode 0 additionally applies the statically bounded call-placement rule above. |
| `fget` | Both | Read the logical sprite flag byte used by map-layer filtering. |
| `fset` | Both | Update flags so later `map` calls observe the new value in either backend. |
| `mget` | Both | `mget(x,y)` reads legacy BG0; `mget(bg,x,y)` reads logical BG0..BG3. Invalid layers/coordinates and sparse absent planes return 0. Both forms read the authoritative compact or streamed map plus its edit overlay, independently of renderer. Compact maps lower implicit BG0 and proven-constant layers directly to their dense storage slot; dynamic layers and streaming maps retain logical lookup. |
| `mset` | Mode 0 conditional | `mset(x,y,id)` updates legacy BG0; `mset(bg,x,y,id)` updates logical BG0..BG3. Invalid inputs are no-ops. Mode 0 patches or invalidates only visible passes whose logical source matches the target, preserving draw-call order exactly. A literal target retains that plane in compact generated storage; a dynamic target retains all logical planes. Compact-map constant layers use their proven dense slot while retaining the logical BG for invalidation. With linked tiles, Mode 0 requires explicit arguments and a literal or enumerated finite tile-ID set containing no linked ID, because linked-object allocations come from authored map cells; unproven IDs, linked writes, or expanded multi-results fail with source-positioned `M0_TILE_LINKS`, and AUTO falls back to Mode 4. Without linked tiles, expanded arguments remain supported. AUTO additionally requires a literal layer and the bounded placement/count rule, while forced Mode 0 supports dynamic layers exactly. |

For streamed maps in either renderer, the optional `mapEditCapacity`
project setting selects 512 sparse slots instead of the default 4,096. This
lowers the distinct-edit admission limit from 3,072 cells to 384, subject
to the same probe bound. The setting does not alter compact maps.

The [numbered room module](map-assets.md#numbered-rooms) generates ordinary
scene Lua from map data. Its queries and preview ID are independent
of the renderer. They read placement indices and tile origins without
issuing drawing commands. The scene chooses how to draw the room and must
still meet the renderer's requirements for those calls. The editor's
thumbnails, zoom, and selection stay on the desktop.

## Renderer-independent API

The following calls do not choose a renderer. Their normal CPU and memory
costs still count toward the frame budget.

| Area | Builtins | Notes |
| --- | --- | --- |
| Input | `btn`, `btnp` | Same GBA keypad state in either backend. |
| Math | `flr`, `ceil`, `abs`, `sgn`, `min`, `max`, `mid`, `sin`, `cos`, `atan2`, `sqrt`, `rnd`, `srand` | Fixed-point math and PRNG behavior remain unchanged. `%` uses Lua floor-modulo signs and `^` requires an integer literal exponent; both rules are renderer-independent. First-observed numeric globals, locals, loops, expressions, and numeric record fields lower to native `rt.Number` identically in both renderers and must retain that type. A once-initialized chunk-scope numeric literal, or an alias of an earlier proven constant, is propagated as its exact 16:16 value in both renderers; any write, shadow, pre-declaration read, computed initializer, ambiguous capture, or disabled proof keeps runtime storage. Direct user-function parameters do likewise only when all static call sites are numeric. Return positions specialize independently when every path supplies a number in that slot and no path falls through; a mixed tuple may therefore use both `rt.Number` and `rt.Value`. Missing, mixed, or unproven positions retain `rt.Value` in both renderers. Transitively non-allocating user calls bypass temporary GC-root wrappers identically in both renderers; any possible table/string allocation or unknown call effect retains protection. Transitive root-stack overflow and root-growing recursion fail during transpilation in either renderer. |
| Bitwise | `band`, `bor`, `bxor`, `bnot`, `shl`, `shr`, `lshr`, `rotl`, `rotr` | No graphics state. |
| Tables | `add`, `del`, `deli`, `count`, `all`, `pairs`, `foreach` | Renderer-independent. Indexed `add(table, value, index)` grows the array before shifting when its dense prefix fills the current capacity; it preserves hash fields and fails with the existing heap-capacity error when no additional array slot is available. Both renderers use this same insertion behavior. Bracket indexing remains fully dynamic except for fixed global numeric array literals proven not to escape, shadow, use hash fields, or receive an explicit non-number; those use compact native Number slots identically in both renderers and must remain numeric. A fixed-shape chunk-scope numeric record used only through its declared static fields is scalar-replaced identically in both renderers. Any alias, bracket access, rebinding, shape change, explicit non-number, or shadowing retains the ordinary table. Other static field syntax (`object.x`) resolves and validates its field slot once per access site, then assumes a stable table type/layout in both renderers; use `object["x"]` for dynamic shapes. If the complete post-lowering program cannot allocate, both renderers omit the periodic collector, target semispaces, and unreachable handle/root metadata; any unproven allocation retains the full heap unchanged. |
| Strings | `sub`, `tostr`, `tonum`, `chr`, `ord` | No graphics state. Static and heap strings compare with the same bytewise lexicographic ordering in both renderers; over-capacity static strings fail during transpilation instead of becoming nil at runtime. The exact unique-static count selects the same smallest safe `Context` capacity tier in both renderers without changing the 256-string source limit. |
| Time/telemetry | `t`, `time`, `stat` | API shape is unchanged; renderer-dependent CPU counters reported by `stat` will naturally differ. |
| Audio | `sfx`, `music`, `sample`, `pcm_music`, `gba_note`, `gba_stop` | Renderer-independent: these calls change sound state without reading or writing pixels, palettes, maps, OAM or graphics registers. `music` and `sfx` retain the PSG v2 library. An imported Direct Sound companion bank enables `pcm_music(id [, loop])` for MOD/XM/S3M/IT songs and `sample(id [, volume [, priority]])` for WAV effects. `pcm_music(-1)` and `sample(-1)` stop their respective imported voices; PSG playback remains independent. A PSG-only v2 project still rejects `sample`. The PCM Editor can delete an asset while reserving its public ID: deleted literal IDs fail at their source position, dynamic IDs mapped to deleted slots do nothing, and other IDs keep their meaning in both renderers. Maxmod uses Timer 1, DMA1/2, a short VBlank DMA reset and line-0 mixing at 59.73 Hz through shared LCD dispatchers in either renderer. A remembered frame event and BIOS HALT pace the game at 30 FPS without losing an entire visible interval to a long mix; PSG retains Timer 0. Native callers with masked IRQs preserve their polling fallback, and actual VRAM transfer guards remain unchanged. There is no drawing fallback or pixel approximation. Mixing CPU/RAM costs must fit the actual cartridge; imported audio does not waive any Mode 0/AUTO graphics or transfer restriction. `sfx(id)` uses priority 160 by default, above Music Lab's default note priority 128. |
| Debug | `printh` | Compatibility no-op: arguments are evaluated but no log or file is written. Does not affect display-mode selection. |

## What a Mode 0 backend must own

A correct tile renderer is more than changing `DISPCNT`:

1. Allocate character blocks, screen blocks, BG layers, palettes, and OAM
   without overlap.
2. Keep the logical spritesheet and map authoritative while maintaining
   visible VRAM caches for `sset` and `mset`.
3. Convert large maps into a deterministic streamed window when they exceed
   one hardware tilemap layout.
4. Preserve camera, clip, palette, transparency, overlap, and draw-order
   semantics or reject the build with a source location and a reason.
5. Validate worst-case OBJ and scanline use. Runtime overflow must never turn
   into silently missing sprites.
6. Keep audio, input, heap, update cadence, and fixed-point behavior identical.

Mode 0 removes Mode 4's full-page clear and software redraw for compatible
tile scenes and lets the PPU compose BGs and OBJs. It does not make Lua, the
TinyGo runtime, garbage collection, audio scheduling, or game logic free.

The normal Mode 0 presenter starts visible VRAM/OAM commits at the first
VBlank scanline (160), waiting for a fresh window if the outer frame pacer
returns later. This reserves all 67 remaining complete scanlines; it does
not make an oversized commit fit. `LastBlitWindow` records the actual writes,
excluding the wait. Native fixtures must still demonstrate that the commit
finishes before active display resumes.

Pose streaming prepares pixels and transfer bookkeeping before VBlank in an
EWRAM buffer sized to the allocated pose windows: 64 bytes per tile, up to
32 KiB for all 512 tiles. One contiguous DMA commits the changed range. Small
pose workloads do not pay for a full-size buffer, and ordinary sheet objects
do not consume this staging allocation.

The compiler also budgets worst-case pose transfers together with dirty BGs,
direct `_update` tile edits, palette changes, the ordinary-sprite packing cache,
and native-audio interrupts. A conservative estimate above the usable
82,544-cycle window rejects forced Mode 0 and selects Mode 4 under AUTO, even
when the tiles fit VRAM. Initialization edits are committed while force-blanked.
[Pose-streaming evidence](benchmarks/render-modes/pspr-stream-v1.md) covers
960 matching game frames and every intervening LCD scan, plus 240 matching
AUTO-fallback frames. Hardware-safe transfers do not guarantee a frame rate:
game logic and pose preparation must also fit the CPU frame budget.

A dense native-audio trial with four dirty maps, 16 tile mutations, palette
remaps, and 128 OBJs measured a 100,599-cycle warm commit and exposed first-scan
tearing. The full 68-line VBlank is only 83,776 cycles. Moving palette work
outside the commit reduced the maximum to 93,211 cycles but did not establish
safe admission, so that runtime prototype was dropped. A separate control with
four dirty maps and the same audio/OBJ load, but no per-frame `sset` or `pal`,
passed 120 synchronized first-scan frames with a 64,540-cycle maximum. The
compiler therefore conservatively excludes the combined mutation shape above;
it does not claim that every excluded program would tear. Audio scheduling
and the public API's renderer classifications remain unchanged.

BG and OBJ palette uploads share the palette dirty flag. Moving sprites
alone does not rewrite the unchanged OBJ palette. Palette changes made by
`_init` are committed in `FinalizeInitHardware`, while the LCD remains
force-blanked, before the first visible map/OAM commit. Later remaps and
resets update both banks at the next presentation, including frames with
no visible objects. These are general lifecycle/cost fixes; no public Lua
classification or AUTO admission rules change.

## Renderer selection and project policy

Selection is build-time:

1. `mode4` always selects the software framebuffer backend (`M4_FORCED`).
2. `mode0` selects Mode 0 only after the proof above succeeds
   (`M0_FORCED_PROVEN`); otherwise the build fails at the violating call.
3. `auto` selects Mode 0 when the semantic and cost proofs succeed
   (`M0_AUTO_ELIGIBLE`). A semantic failure selects Mode 4 with
   `M4_AUTO_MODE0_INELIGIBLE`; a semantically exact but cost-unproven shape uses
   `M4_AUTO_MODE0_COST_UNPROVEN`. Both include the exact source-positioned
   fallback diagnostic.

AUTO profile `tile-v1` accepts the semantic subset above plus only these
mutation shapes: the already bounded direct `sset` calls, at most 16 direct
`mset` calls per `_update` (any number of direct initialization calls), and
`fset` during `_init` only. Four-argument `mset` calls additionally use a
numeric-literal layer. Nested/unbounded or dynamic-layer `mset` and runtime
`fset` remain available under forced `mode0`, but AUTO chooses Mode 4 because
their widest cost is not statically proven. `mget(bg,x,y)` adds no renderer
upload and has no extra AUTO restriction. The checked-in
[paired benchmark evidence](benchmarks/render-modes/README.md) records the
accepted shapes and crossover decisions.

The project preference lives in `project.json`:

```json
{
  "activePalette": "aurora",
  "renderer": "auto"
}
```

`mtile new` writes `renderer: "auto"`. Existing projects with no `renderer`
field normalize to `mode4`, preserving their established framebuffer behavior.
The editor's Preferences panel changes this project setting and its Develop
inspector/build log show requested renderer, selected renderer, stable reason,
and fallback.
`mtile build -renderer mode4|mode0|auto` is an explicit one-build override;
without the flag, the project preference is used.

CPU telemetry must not switch modes in the middle of a scene. Mode 0 and Mode 4
assign VRAM, palettes, BGs, OAM, and persistent image state differently, so a
threshold-based live switch would lose or reinterpret state. An explicit scene
transition may switch backends only through a controlled blanking/reinitializing
step with the required assets uploaded again. Telemetry may recommend a renderer
for the next build; it must not mutate the current one.

## Private tile-canvas experiment

The private `mtile_tilecanvas` engineering build tag combines up to four tiled
backgrounds with a sparse foreground canvas presented as 16×16 hardware OBJs.
The current implementation derives behavior from map geometry, pixel coverage,
and hardware/storage limits; it no longer reserves Celeste colors or admits
only one fixed room. A complete-map cache uses hardware scrolling only where
its camera/wrap bounds preserve the finite map call's exact image.

It is not a project renderer value, public Mode 0 capability, or AUTO profile,
and it changes no builtin classification above. The private path requires an
immutable sheet, ordered map calls before raster drawing, identity map palette,
key-zero transparency and full map clip. It admits one frame-initial `cls`,
up to 96 occupied 16×16 foreground blocks, and a bounded VBlank upload. Opaque
color zero requires an unused nonzero OBJ palette entry; no fixed source index
is reserved. Composed `pget` remains unsupported. Unsupported private behavior
is rejected rather than silently rendered approximately.

See [the current implementation and constraints](celeste-parallax-2026-09-06.md).
The earlier scene-specific allocation and measurements remain in the
[historical tile-canvas notes](celeste-tilecanvas-experiment-2026-09-06.md).
Public builds continue to reject/fall back for unsupported raster calls as
documented above; the experiment is not evidence for wider public eligibility.

For interactive engineering work with the original locally supplied Celeste
project, run `mtile build -experimental-tilecanvas examples/celeste` or
`mtile edit -experimental-tilecanvas examples/celeste` from the folder
containing that project path. The experiment requires its Lua and artwork.
These commands opt only the selected project into the experiment. They use Mode 4 code
generation with the private runtime tag and report the actual Mode 0
presentation as `experimental-tilecanvas`. This explicit opt-in is not public
Mode 0/AUTO eligibility; the private composition and resource bounds above still
apply. Omit the flag to use the normal project renderer policy.

## `testdata/projects/testio`

`testdata/projects/testio` is the first accepted vertical slice. With TinyGo 0.41.1 and
the pinned headless mGBA helper, the paired 120-frame capture produced zero
differing LCD pixels and zero missed frames. Forced Mode 0 used 34,040 fewer
EWRAM bytes and measured 38,409 median total cycles versus 544,417 for forced
Mode 4. These results apply to this static `cls()+map()` workload; they do not
justify accepting a call shape that the analyzer cannot prove. The CI renderer
job now builds Mode 4, forced Mode 0, and AUTO, then runs a frame-synchronized
paired mGBA parity/memory/cycle gate and uploads its report.

The mapless `cls()+print()` fresh-project shape has its own paired 120-frame
evidence: zero differing pixels and missed frames, 35,032 more free EWRAM, and
a 49.84% lower median work cost in Mode 0. It therefore belongs to AUTO's
evidence-backed subset without requiring an artificial empty `map()` call.

The duplicate-heavy `text_intern.lua` proof draws 32 `A` glyph occurrences
from one unique `(glyph,color)` tile. Compared with the former per-occurrence
staging path, Mode 0 median work falls from 162,434 to 71,117 cycles (56.22%),
draw work falls from 94,901 to 16,062 cycles (83.08%), and EWRAM free rises by
1,984 bytes. Its paired Mode 4/Mode 0 capture has zero differing pixels and no
missed frames. The proof does not weaken object budgeting: it still reports 32
OAM entries and 256 worst-line OBJ cycles.

## `examples/coin-block`

`examples/coin-block` is the current-API stateful-background proof. One direct
`mset()` per update alternates a single active map cell, then leaves it on a
stable used tile after a deterministic player hit and one coin award. Its
paired 120-frame Mode 4/Mode 0 capture covers the transition with zero
differing pixels and zero missed frames.

Mode 0 measured 102,790 median total cycles against Mode 4's 305,554, reclaimed
30,952 EWRAM bytes, and produced a 23,024-byte ROM instead of 31,564 bytes. The
Mode 0 cold upload cost 3,273,893 cycles. This supports AUTO for the already
bounded direct-`mset` shape in a persistent tile scene; it does not remove the
cold-load trade-off or justify accepting unbounded/indirect mutations.

[Named animation evidence](benchmarks/render-modes/anim-runtime-v1.md) verifies
automatic game-clock advancement, explicit timing, looping/final-frame holds,
and mixed dynamic-name playback with zero differences across 240 game frames
and 480 LCD scans. The fixtures use the same pose resource proof as `pspr`.

### Pose color variants: `pvariant`

`pvariant(name)` selects a named replacement map from `poses.json` for subsequent
`pspr` and `anim` calls. `pvariant()` or `pvariant(0)` resets to the original
colors. Positive numeric IDs select variants in their authored order (1-based);
prefer names because deleting a variant changes numeric IDs. Unknown dynamic
names/IDs reset to original colors; unknown literal names fail compilation with
`PVARIANT_UNKNOWN`. Selection persists until changed, including between frames.
It affects neither `spr`, maps, nor the global palette. Only nonzero indices
1–255 can be replaced; transparency stays at zero. Replacement is simultaneous,
before global `pal`/`palt` processing in Mode 4.

Classification: **Mode 0 conditional**. Mode 4 builds exact recolored pose
pixels from the canonical source. Mode 0 requires immutable resident 4bpp poses,
15 visible colors per hardware object, at most 15 compatible palette banks,
and sufficient OBJ VRAM. All declared variants of every reachable canonical
pose are included in OAM, scanline and storage proofs, even when selected via
helpers or dynamic names. `spr`, `sspr`, `pal`, `palt`, and `sset` cannot
be combined with this Mode 0 variant bank: their existing 8bpp palette/mutation
semantics would conflict. `print` can coexist through its palette-compatible
4bpp surface path; its text palette, double-buffered storage and draw budget
are proved alongside the poses. Unsupported allocation fails forced Mode 0 with a
source-positioned `M0_RESOURCE_LIMIT`; AUTO falls back to Mode 4. Projects
without variants keep a fitting streaming or 8bpp resident plan. If both
plans exceed the hardware limits, the compiler tries the same exact 4bpp
packing for ordinary immutable poses, without creating a user-visible
variant. If the ordinary 4bpp allocation is too large, byte-identical
reflected tile runs may share storage and use the object's hardware flip bits
to reproduce the authored pixels. Every object and the palette allocation
must still fit. Palette banks are uploaded while initializing; switching variants
changes OAM attributes and never recolors or uploads sprite pixels during
a frame.

[Palette sharing and native parity evidence](benchmarks/render-modes/pose-color-variants-v1.md)
covers the accepted pose/animation variant shapes and resource savings.

### Project fonts and UTF-8 `print`

`print` remains **Mode 0 conditional**; `cursor` remains **both renderers**.
Arcade ASCII (95 glyphs) is the default when no font is selected. Greek,
German and international repertoires require an explicit project selection;
unsupported characters use `?` and only the selected font enters the ROM.
All compiled fonts use a monochrome 6×10 bitmap. The default 6-pixel
horizontal advance fits 40 columns and 16 rows. A version-2 custom font
can set `advance` to 1–12 pixels. Zero or omission preserves the default.
Both renderers use that distance for wrap, cursor movement and the rightmost
x returned by `print`. A line still advances 10 pixels. Mode 4 backspace,
four-character tabs and colored background cells use the same advance.
At narrow spacing the full bitmap can overlap the next character or clip at
the screen edge. The spacing never crops or scales the glyph itself.
Legacy version-1 4×5 documents are padded during compilation; see
[font migration](fonts.md#existing-projects-and-version-1-fonts).

Mode 4 decodes printable UTF-8 codepoints from the selected project font.
Unsupported codepoints and malformed UTF-8 use `?`. Repeat controls consume a
whole UTF-8 character; other control parameters and Lua string APIs remain
byte based. No runtime normalization, shaping or combining-mark composition
is performed.

Mode 0 admits the bounded printable UTF-8/decimal/concatenation shapes above.
It uses exactly the **selected** font, including custom tenth-row pixels,
Greek/German accents and missing-glyph fallback. The normal atlas allocates
one or two physical tiles per glyph and grows within shared OBJ VRAM. Its
minimum reservation and authored aliases remain 32 tiles; exceeding that
minimum is supported. Standalone variant projects pack complete text surfaces into legal
4bpp hardware rectangles and keep two nonoverlapping VRAM copies. Palette
allocation never changes an existing pose slot. Continuous positioned text
inside eligible helpers shares one surface, preserving text-over-text order;
other drawing operations and uncertain cameras prevent that grouping.
The same planner bounds the exact runtime surface shapes and their padded
OAM/scanline footprint. Changing the advance reruns the wrap, surface
and scanline proofs at build time. Unproven call shapes and real
hardware-budget exhaustion retain the diagnostics documented above.

The one selected 1bpp font remains in cartridge ROM for software/system text.
The Mode 0 atlas is a derived cache, uploaded once during blanked startup.
Packed variant text uses a compiler-sized staging buffer and a 19,200-byte
4bpp composition surface, then transfers its completed pixels into inactive
OBJ VRAM during PrepareRender. Neither path links a second selectable font.
Every ASCII glyph in every preset is compared across the full 8×16 extent
with Mode 4 at colors 1, 7 and 255. [Production B evidence](../research/font-typography/production-b.md)
records 360 synchronized real-ROM parity frames across empty/HUD/edge scenes,
including negative origins, wrapping, bottom/right clipping and descenders,
with ARM cycle and ROM/RAM measurements.

### Expanded selected-font text evidence

[Spacing and counter measurements](benchmarks/fonts/advance/README.md)
cover atlas and packed text in both renderers. Runtime tests compare
composed hardware pixels for all presets, custom tenth-row ink, overlapping
colors, negative origins, wrapping and right/bottom clipping. Compiler tests
cover grouping barriers, palette preservation, shared-VRAM collisions and
source-positioned AUTO fallback.

## Independently planned Mode 0 scenes

`scene` is **Mode 0 only**. Each scene can have a different logical palette,
map, background tile index and pose library. The cartridge reuses one
renderer, streamed map cache and pose staging area. The normal Mode 0
resource proof runs on each scene independently.

A directory with `scenes.json` is a scene group. Build it with
`mtile build path/to/group`. Every path in the manifest names a child
project relative to the group. The first scene is active on boot.

```json
{
  "scenes": [
    {"name": "title", "path": "title"},
    {"name": "course", "path": "course"}
  ]
}
```

Both child projects select `"renderer": "mode0"` and
`"frameClock": "display"`. They share a streamed map cache and a common
map edit capacity. Scenes with up to 16,384 retained map cells and
no `mset` calls use the same cache. This lets a 60 × 20 tile stage
share a cartridge with a larger title map. A compact map normally has
unrestricted writes. The streamed cache has a bounded edit overlay,
so the compiler rejects `mset` in a small scene at the call site with
`M0_SCENE_ASSETS`. Standalone small maps keep their original storage.

The [scene cut test](../internal/emulator/scene_cut_integration_test.go)
compares every visible pixel through four transitions. With TinyGo 0.42
and mGBA, both the large stage and the two-screen stage used 60,184 bytes
of EWRAM and 17,380 bytes of IWRAM. Both had zero black scans and zero
missed frames. The two-screen stage peaked at 110,875 cycles out of
280,896. To repeat these two cases, point `MTILE_PLAYER` at the native
helper and run the following from the repository root.

```sh
MTILE_LIVE_INTEGRATION=1 go test -count=1 -v ./internal/emulator -run 'TestLiveSceneCut/2_tiles'
```

Each bank needs immutable background sheets
and heapless Lua. Map and pose
rendering can use `map`, `pspr`, `anim`, `animframe` and bounded `print`.
Scene banks omit `spr`, `sspr` and linked tiles. Debug support is limited to the
preview telemetry described below. Each child
retains its ordinary editable Lua, palette, map and pose files. Open the
group with `mtile edit path/to/group`. The first scene opens for editing
unless `editorScene` names another default in `scenes.json`. Use
`mtile edit -scene course path/to/group` to choose a different child.
Build + Reload and Export .gba build the full group from the first scene.

**Play Scene Only** in Develop links one forced Mode 0 scene bank into a
preview ROM. The scene resolves shared Lua from its group and can borrow the
group's native PSG library. Its startup runs the selected scene's `_init()`
with fresh cartridge state. Scene names still resolve against the manifest.
A request for another declared scene holds the preview at its last frame and
reports the destination to the editor.

**Play Room** uses the same single-bank preview. Select the child that
owns the map, then pick a playable room. The preview sets
`mtile_preview_room` to its ID. Reset starts that room again and Esc
returns to the map. See the [room workflow](map-rooms.md) for setup and
the behavior of unsaved changes.

**Scene text.** Use `print(text, x, y, color)` in `_draw` or a drawing
helper. Printable literals and proven numbers need no Lua heap. Calls that
require allocating strings still fail the heapless bank check. With visible
maps, print after the first materialized map. Later backgrounds can cover
the text, and poses and glyphs at the same depth follow Lua draw order.
A print behind all backgrounds fails with `M0_PRINT_SHAPE`. The color,
clip, glyph, occurrence and hardware limits above still apply.

Each bank has its own selected font and ROM glyph atlas. The builder checks
the shared OBJ allocation against that bank's poses. Boot, scene changes
and Play Scene Only stage the selected atlas while the display is hidden.
A scene without text regains the entire game OBJ tile range. A group that
uses text shares one glyph lookup table in work RAM. There is no per-frame
glyph image upload. Each visible character requires one hardware object.
Mutually exclusive branches share the frame budget. Resident variant
palettes requiring 4bpp text or text alone exceeding 127 entries on a
proven path fail with `M0_SCENE_TEXT_PACKED`. Combined pose and text
overflow still fails the ordinary object budget. Scene groups require forced
Mode 0, so there is no AUTO fallback.

A child can select a group font from `shared/fonts/<name>.json`. A local
`assets/fonts/<name>.json` with the same name takes precedence.
For literal labels, the scene compiler resolves the glyph tile and shape
once and stores two bytes per character in ROM. Repeated labels in the
same color share this list. Literals used only in these runs need no Lua
string slots or registration on scene entry. A proven `flr(mid(lo, value, hi))` with
integer endpoints in `0..999` selects from ten digit entries directly.
Other proven numbers keep the general formatter. The common drawing loop
for these precomputed entries runs in internal RAM. It checks a whole line
at once when the origins fit on screen. Clipping, wrapping and cursor
updates still follow the normal rules. Font edits take effect on rebuild.
There is no change to which calls qualify or to the object limits.

See the [font editor guide](fonts.md) and [spacing and renderer parity checks](benchmarks/fonts/advance/README.md).
The live scene test checks text between maps, changed fonts and scene re-entry.

A group with one scene is valid and is the usual starting point. The editor's
SCENE control can add a scene and remove the open one. An added scene is
appended, so the boot scene is unchanged, and it is generated as a forced
Mode 0 child on the display clock with a streamed starter map and the group's
map edit capacity, which every valid child of a group shares. A removal edits
`scenes.json` and leaves the child's directory and assets on disk. The
manifest is the only record of membership, so restoring an entry by hand is
what brings a removed scene back. The last scene
cannot be removed, and removing the first one promotes the next entry to boot
scene. `editorScene` selects the editor's default child and never the boot
scene.

### Scene authoring conventions

Scene names in Lua are authored literals, not generated links. A call naming a
scene the manifest does not declare fails the build at that call, so an
incoming `scene("name")` has to be removed before its destination is removed,
and a new scene has to exist in the manifest before a call names it.

Scenes of one group can share Lua through a `shared/` directory beside them,
reached with a static top-level `require("shared.module")`. Resolution stays
local first: beside the requiring file, then the scene's own `src/`, then the
group's `shared/`. A shared file may require other shared files and never a
sibling scene's sources. The compiler bundles the source of each required
module into the scene's Lua chunk before the code that requires it. Each scene
has its own Lua state. Mutable module locals are created again on entry. Give
each mutable instance a scene owner and initialize it to deterministic
defaults in `_init`. Prefer shared rules that take and return explicit values.
When a reusable component holds its own per-scene state, give it an explicit
reset that the owning scene calls on entry.

**Anti-pattern: relying on a module local to carry state across scenes**

```lua
-- In shared/room.lua: the second scene expects to inherit this clock.
local ticks = 0
function advance_room()
  ticks = (ticks + 1) % 120
  return ticks
end

-- Another anti-pattern: raw indexes conceal their purpose and can collide
-- with durable progress fields.
save_set(61, checkpoint_id)
save_set(60, 1)
```

**Correct: scene-owned state and named handoff fields declared once**

```lua
-- shared/room.lua: pure helper; both scenes require this module.
function advance_room(ticks)
  return (ticks + 1) % 120
end

-- shared/handoff.lua: these field indexes have one shared declaration.
local pending_field = 60
local checkpoint_field = 61
local checkpoint_ready = 1

function handoff_stage_checkpoint(checkpoint_id)
  save_set(checkpoint_field, checkpoint_id)
  save_set(pending_field, checkpoint_ready)
end

function handoff_clear()
  save_set(pending_field, 0)
  save_set(checkpoint_field, 0)
end

function handoff_take_checkpoint()
  if save_get(pending_field) ~= checkpoint_ready then return nil end
  local checkpoint_id = save_get(checkpoint_field)
  handoff_clear()
  return checkpoint_id
end
```

Each scene requires the modules at top level. The sender stages a one-shot
handoff before requesting the transition:

```lua
require("shared.room")
require("shared.handoff")
local room_ticks = 0
local checkpoint_id = 0

function _init()
  room_ticks = 0
  checkpoint_id = 3
end

function _update()
  room_ticks = advance_room(room_ticks)
  if btnp(5) then
    handoff_stage_checkpoint(checkpoint_id)
    scene("course")
  end
end
```

The destination defines direct-boot defaults first, then consumes the marker
at the destination entry point where the value is needed. Use `_init` when the
value must affect the first draw; consume later if the destination deliberately
stages entry before using it:

```lua
require("shared.handoff")
local checkpoint_id = 0
function _init()
  checkpoint_id = 0
  local incoming = handoff_take_checkpoint()
  if incoming ~= nil then checkpoint_id = incoming end
end
```

All scenes share one 64-field save staging buffer, and a successful
`save_read` replaces its contents. Do not read a durable save before consuming
a pending handoff. Clear transient fields before `save_write`, because a write
serializes all 64 fields. Use `save_read`/`save_write` for progress that must
survive reset or power-off; do not write a transition handoff as durable
progress.

A shared function is compiled into each bank that requires it, and the linker
keeps one copy in ROM only for eligible routines the banks emit identically as
plain scalar code. Anything that touches scene state, the renderer or the
runtime context stays per bank. For Mode 0 scene-bank drawing, use only the
proven subset of map, pose, animation and atlas text calls. `spr`, `sspr` and linked
tiles remain unavailable. Each child must independently pass Mode 0 resource
proofs and fit its ordinary display-frame budget.

When a scene's immutable background sheet exceeds its regular tile capacity,
the compiler can place equal or mirrored 8×8 cells in one physical slot.
The map entry supplies the hardware flip bits. Lua still sees the original
IDs and flags, and background-copy destinations retain their own unflipped
slots. This fallback applies only to scene banks without mutable sheets,
linked tiles or background sheet sprites. The group is rejected if its
largest physical sheet cannot coexist with the largest background layer
count. Packing changes scene load work and does not guarantee the same
hardware frame deadline for arbitrarily large maps.

```lua
function _update()
  if btnp(5) then scene("course") end
end
```

The argument is one literal name from the manifest. A request made during
`_update` or one of its helpers takes effect after the callback returns.
The first request wins. A request for the current scene leaves it active.
Calls during initialization or drawing have no effect. The previous scene
stops updating when the request is consumed.
The destination runs `_init` and its first `_update` before
presenting a complete image. A request from that first update is handled
on the next display boundary. Lua globals, map edits, pose and drawing
state start fresh each time. The cart input and clock keep their existing state.
All scenes share the save API. Keep the native PSG sounds and music in one
scene that plays them. Other scenes can use the same song and effect IDs.
The builder checks those IDs against the owner's library and links one
controller. Play Scene Only includes the same library when the selected
scene calls it. Each scene starts its own cue in `_init()` if it needs one.

Call `scene("course")` from `_update` for a direct cut. The shell prepares
the destination's first image in the existing map and object buffers while
the old hardware image remains visible. At VBlank it disables the layers,
sets the backdrop to black and transfers the graphics and palette data
the destination still needs. It checks the remaining scanlines after the transfer. If there
is time to restore the backdrop, effects and layers together, the next
scan shows the destination with no black frame. Otherwise the display
stays black until a safe VBlank. The guard reserves two complete scanlines
plus the native audio interrupt allowance. A late start or a long
`_init` or draw can also delay a switch. There is no fixed tile threshold.

The linker automatically shares background graphics when every scene draws
a background, none calls `mset`, and at least two scenes use matching
nonblank artwork. It finds the required tiles in the authored maps and
reserves a distinct tile for each `bganim` or `bgcopy` destination in
its scene. Matching immutable tiles and their mirrors share a slot.
Logical sheet and map IDs stay intact.

The largest number of BG layers drawn by any scene determines the space
left for graphics. With four layers there are 768 physical slots, including
blank slot zero. If the whole group fits, its tiles stay in VRAM from boot.
Otherwise, the linker keeps immutable tiles used by multiple scenes in
VRAM and assigns tiles exclusive to different scenes to the same slot.
A slot can hold a different tile for each of several scenes.

The linker first finds the fewest swap slots that fit the group.
It then estimates the work for each scene's BG layers and animation
targets, allowing up to 64 additional swap slots (4 KiB, the size of
one 64×32 screen). Within that limit it finds the lowest common work
budget that frees enough slots. This keeps more tiles resident for busy
scenes while bounding how much the swap range can grow. Animation
targets participate first because they already need a reset. Targets
outside the swap range can extend an individual scene's upload.
Scene names and game-specific tuning are unnecessary.

On entry, the loader restores the incoming scene's swap slots and
animation targets in a contiguous transfer from ROM before applying the
first draw's copies. This needs no extra work RAM or Lua calls. The
transfer can still exceed VBlank and trigger the black-frame fallback.
The loader skips clearing an already empty map-edit table. For an
unedited map stored in pooled chunks, a complete collision chunk can
load in one copy. A screen rectangle aligned to a single chunk can
read its rows directly when it contains no linked tiles. These paths
use the existing map buffers.
If the group cannot share artwork or has too few scene-exclusive tiles
to fit, it uses separate banks. Each scene must still fit on its own.

In the editor, **SHARED BG** at the bottom right shows the full group's
used slots, capacity and free slots. It updates after a short pause in
editing, including unsaved changes to the current map, sheet and Lua.
At capacity sharing stays **ON** with zero slots free. If swapping is
needed, the counter also shows the number of physical swap slots.
Hover to see the group's tile count and two scene tiles that reuse the
first swap slot. For example, 769 tiles can fit in 768 slots with one
swap slot. The tooltip lists the BG tiles and bytes uploaded on entry
for up to five scenes, including the current one. **Develop → Memory**
lists every scene. A shared bank uploads its
restore range, skipping blank slot zero. A separate bank uploads all
its tiles. These counts exclude the initial boot, map screens, first
draw's animation copies, text, sprites and palettes. They describe
transfer size, and cannot guarantee that a cut will fit in VBlank.
When sharing turns **OFF**,
hover or open **Develop → Problems** to see why.
**Develop → Build** records the decision from the last group build.
An incomplete or invalid background plan shows **Unknown** until it can
be checked again. The counter describes the group even during
**Play Scene Only**, which builds just one scene.

On both paths the renderer can retain a clean, matching hardware palette
with default remaps and transparency and no custom OBJ palette.
Palette changes in the incoming scene still take effect. A wholly
offscreen, uncached finite map can wait for the next draw while
preserving its place in the draw order.

For an authored fade, draw `darkness(16)` and request `scene(...)` on
the following update. Full darkness releases the layers a VBlank earlier,
so bank uploads can use the black scan. Both sides of an active window
must allow color effects (bit 5). With a partial or pending fade, or
a window that leaves some pixels unaffected, the ordinary cut applies.

Every switch completes one profiled display tick. Its update includes the
outgoing update, binding, initialization and the first destination update.
CPU cycles include the transfer and exclude deliberate display waits.
The deadline uses elapsed time including waits. A late tick increments
the missed-frame counter once even if it spans several refreshes.

The direct-cut fixture compares every LCD scan against the authored
pixels in both release and profiled ROMs. It changes the tile bank,
map, palette remap and text, and switches back to a smaller bank.
Run it with the built mGBA player from the repository root.

```sh
MTILE_LIVE_INTEGRATION=1 MTILE_PLAYER="$PWD/build/player/mtile-player" \
  go test -v ./internal/emulator -run '^TestLiveSceneCut$' -count=1
```

| Destination tiles and bank | Peak entry CPU cycles | Entry commit cycles | Black scans per entry | Late ticks per entry | EWRAM / IWRAM bytes |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 2, separate | 177,213 | 34,694 | 0 | 0 | 60,216 / 17,436 |
| 320, separate | 208,917 | 65,478 | 0 | 0 | 60,536 / 17,436 |
| 600, separate | 234,577 | 90,402 | 1 | 1 | 60,792 / 17,436 |
| 600, shared | 180,267 | 31,553 | 0 | 0 | 60,792 / 17,436 |

Each fixture used the same RAM before and after enabling direct cuts.
The separate 600-tile commit exceeded the full 83,776-cycle VBlank despite
total CPU work below the 280,896-cycle frame budget. All returns were
seamless.

The sheet and pose staging areas are planned from the maxima across the
group. A scene that never writes sprite flags uses the authored flags
directly from ROM. Either form of `fset`, including a call in a shared
helper, requires writable flags. Those scenes reuse a single RAM buffer
sized for the largest sheet among them and reload their own flags on
every entry. An entirely read-only group needs no flag RAM.
The map streaming cache is
a fixed working buffer, independent of the maps behind it. A scene map is
stored as deduplicated 32x32 chunks out of one build-wide pool when the chunks
that scene contributes plus its chunk index encode to fewer bytes than the
dense array, and keeps the dense copy otherwise, so pooling never grows the
cartridge. The build reports how many banks took that path. Each scene keeps
its own Lua state in EWRAM and links its own assets into ROM.

An editor preview of a group adds one narrow telemetry mailbox that publishes
live frame, update and draw cycle costs from the existing profiler, against
the 280,896-cycle display frame and excluding deliberate waiting. That mailbox
exists in preview builds only. Full Lua watches and heap telemetry remain
unavailable for groups, because scene banks link neither the Lua heap nor the
whole preview instrumentation. A released scene cartridge contains no
publication path at all.
