# Aurora color constants and read-only locals

The title fixture selects the default `aurora` palette. It uses `cls(BLUE)`, a
read-only title X coordinate, and `print` with `WHITE`. The literal control
draws the same title with numeric operands.
[Native title fixture](../../../testdata/projects/aurora-constants/game.lua)

```lua
function _draw()
  cls(21)
  print("Press Start to Play", 63, 76, 15)
end
```

Both runs used TinyGo 0.42.0 and Go 1.27.1 on macOS arm64 with the headless
mGBA helper. Each discarded 20 warm-up frames and compared 120 synchronized
frames. The full pixel, memory, cycle, headroom, and cadence gate passed for
each program, with zero differing pixels and no missed frames.

| Program | Mode 4 median / p95 cycles | Mode 0 median / p95 cycles | Differing pixels |
| --- | ---: | ---: | ---: |
| Names and `<const>` | 44,099 / 44,099 | 18,686 / 18,686 | 0 |
| Numeric control | 44,082 / 44,082 | 18,686 / 18,686 | 0 |

Median draw cost matched the numeric control in both renderers (43,737 cycles
in Mode 4 and 14,600 in Mode 0). The final PNG from each renderer matched the
control byte for byte. Mode 0 used 57.6% fewer median cycles than Mode 4 in
the named program and had 543,106 cycles of p95 headroom. A normal build of
the named fixture selected Mode 0 under AUTO with `M0_AUTO_ELIGIBLE` and the
`tile-v1` profile.

Reproduce the two runs from the repository root. Save the numeric program
above to `/tmp/mtile-aurora-literals.lua` for the second run.

```sh
go run ./cmd/renderbench -project testdata/projects/aurora-constants \
  -warmup 20 -samples 120 -gate full
go run ./cmd/renderbench -project testdata/projects/aurora-constants \
  -source /tmp/mtile-aurora-literals.lua -warmup 20 -samples 120 -gate full
```

## Dark blue and red

The [second fixture](../../../testdata/projects/aurora-constants/red-dark-blue.lua)
clears with `DARK_BLUE` and draws the title with `RED`. Its numeric control
uses `cls(23)` and `print("Press Start to Play", 63, 76, 31)`. Both programs
passed the full gate with the same toolchain, warm-up, and sample count.
All four final PNGs matched byte for byte.

| Program | Mode 4 median / p95 cycles | Mode 0 median / p95 cycles | Differing pixels |
| --- | ---: | ---: | ---: |
| `DARK_BLUE` and `RED` | 44,099 / 44,099 | 18,686 / 18,686 | 0 |
| Slots 23 and 31 | 44,082 / 44,082 | 18,686 / 18,686 | 0 |

Median draw cost was 43,737 cycles in Mode 4 and 14,600 cycles in Mode 0 for
both programs. Neither renderer missed a frame. Mode 0 retained 543,106 cycles
of p95 headroom. The compiler tests also check that the named and numeric
programs select Mode 0 under AUTO.

```sh
cat > /tmp/mtile-aurora-red-dark-blue-literals.lua <<'LUA'
function _draw()
  cls(23)
  print("Press Start to Play", 63, 76, 31)
end
LUA
go run ./cmd/renderbench -project testdata/projects/aurora-constants \
  -source testdata/projects/aurora-constants/red-dark-blue.lua \
  -warmup 20 -samples 120 -gate full
go run ./cmd/renderbench -project testdata/projects/aurora-constants \
  -source /tmp/mtile-aurora-red-dark-blue-literals.lua \
  -warmup 20 -samples 120 -gate full
```
