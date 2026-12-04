# Character advance and counter bounds

AUTO selected Mode 0 (`M0_AUTO_ELIGIBLE`) in all four standalone projects.
Forced Mode 0 and Mode 4 produced identical pixels and missed zero frames
in each 49-frame capture. The table gives whole-frame GBA cycles measured
in mGBA at 30 Hz after four warmup frames.

| Mode 0 text / advance | Mode 0 median / p95 | Mode 4 median / p95 | Mode 0 OAM bound | Mode 0 EWRAM free |
| --- | ---: | ---: | ---: | ---: |
| [Atlas, 4 px](atlas-4.json) | 28,841 / 30,522 | 71,264 / 73,079 | 28 | 247,396 B |
| [Atlas, 12 px](atlas-12.json) | 28,841 / 30,522 | 71,264 / 73,079 | 28 | 247,396 B |
| [Packed, 4 px](packed-4.json) | 101,491 / 105,276 | 72,878 / 74,693 | 8 | 224,088 B |
| [Packed, 12 px](packed-12.json) | 116,261 / 122,163 | 72,878 / 74,693 | 12 | 215,896 B |

The [workload](counters.lua) cycles through −120 to 120 in steps of five.
The atlas budget includes 3 characters for `flr(mid(-99,n,99))`, 2 for
`flr(mid(0,n,99))`, 12 for the general decimal expression `n/8` and
11 literal characters. A solid sixth column on `A` exercises overlap
at 4 pixels. The strings include Greek Ω, clip at all four edges and
wrap near the right edge.

The packed project adds an alternate screen with 128 letters to exceed
the per-character OAM limit. The player holds all buttons released, so
both projects display the same workload. The alternate screen contributes
to the packed project's memory and OAM bounds. Both packed captures exceed
the Mode 4 median and fail the median-cycle gate. The atlas captures pass
all gates.

## Reproduce

Build the [native player](../../../third-party/mgba.md), then run from the
repository root with Python 3, Go and TinyGo installed.

```sh
python3 docs/benchmarks/fonts/advance/capture.py /tmp/mtile-advance
```

The [script](capture.py) stages temporary copies of `examples/font-demo`
with the local Misc Fixed artwork, checks AUTO, and runs `cmd/renderbench`
with `-gate parity`. Each output directory contains the paired ROMs,
final frames and `report.json`. The linked reports include toolchain
versions, hashes and individual gate results.
The reports use short paths for the temporary projects, player and outputs.
