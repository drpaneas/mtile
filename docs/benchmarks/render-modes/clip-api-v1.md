# Clip API evidence: explicit frames and background animation

Captured on 2026-11-15 with TinyGo 0.42.0 and the repository's headless mGBA
emulator, using 2 warm-up frames and **120 synchronized ARM frames** per
fixture. Both fixtures report **zero differing pixels** and no missed frames.

## `animframe` renderer parity

`clip-frames-v1.json` records the explicit-frame fixture. One program draws
six clip frames per `_draw` through literal, dynamic, helper, and
multi-result call shapes, mixes `pspr`/`spr`, and includes a negative and an
out-of-range index that must draw nothing. Every index is chosen by the
program. No FPS, elapsed time, or clock participates.

| Fixture | Pixel diff | OAM | Mode 0 / Mode 4 median cycles | Mode 0 saving | Max commit | EWRAM gain |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `animframe` | 0 | 21 | 34,966 / 137,408 | 74.55% | 6,976 | -7,584 B |

The maximum Mode 0 commit stays far below the 82,544-cycle usable VBlank
window, and the EWRAM difference is inside the ±8 KiB non-regression bound.
Explicit frames reuse the existing clip tables, pose compiler, streaming
windows, and draw ordering. The parity gate compares Mode 0 and Mode 4 pixel
output on each of the 120 synchronized frames. It measures that both renderers
draw the same frames for the same program-selected indices. It does not measure
pose-compiler internals.

## `bganim` equivalence with literal `bgcopy`

`bg-animation-v1.json` records two forced Mode 0 display-clock ROMs built
from the same background sheet and map. One calls `bganim("water", tick)`
and `bganim("flash", tick)`. The other is the hand-written literal `bgcopy`
program an author writes today, including the `flr` cadence arithmetic, the
held final frame, and a cleared character. Both are captured at identical
runtime frame numbers.

| Fixture | Pixel diff | Median cycles | Max commit | Missed frames |
| --- | ---: | ---: | ---: | ---: |
| `bganim` clip | 0 | 3,544 | 3,732 | 0 |
| literal `bgcopy` | — | 3,601 | 3,732 | 0 |

The clip program evaluates the tick once and indexes static branch tables. Its
median is 3,544 cycles against 3,601 for the hand-written branches, and both
ROMs commit the same characters in the same VBlank. Because `bganim` lowers to
`bgcopy` requests, it has no Mode 4 counterpart to compare against. The literal
program is the exact semantic oracle instead.

## Reproducing

Build the headless mGBA player first (see
[mGBA component](../../third-party/mgba.md)), then run:

```sh
MTILE_CLIP_OUT=/tmp/mtile-clip-evidence \
  go test -tags=runtimeperfdiagnostic ./cmd/renderbench \
  -run '^(TestAnimFrameTargetDiagnostic|TestBGAnimTargetDiagnostic)$' \
  -count=1 -v
```

The run writes `report.json`, both ROMs, and the final frames of each
renderer into that directory.
