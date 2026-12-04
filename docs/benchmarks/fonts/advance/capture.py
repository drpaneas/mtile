"""Capture paired renderer measurements in the supplied output directory."""

import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


here = Path(__file__).resolve().parent
root = here.parents[3]
output = Path(sys.argv[1]).resolve()
source = (here / "counters.lua").read_text()
font = json.loads((root / "research/font-typography/6x10.json").read_text())
font.update(name="counter", version=2, cellWidth=6, cellHeight=10)
# Mark the last column and row so overlap and clipping are visible.
next(g for g in font["glyphs"] if g["codepoint"] == ord("A"))["columns"][5] = 1023

with tempfile.TemporaryDirectory() as temp:
    for advance in (4, 12):
        for path in ("atlas", "packed"):
            name = f"{path}-{advance}"
            project = Path(temp) / name
            shutil.copytree(root / "examples/font-demo/assets", project / "assets")
            settings = {"activePalette": "aurora", "font": "counter", "renderer": "auto"}
            (project / "project.json").write_text(json.dumps(settings))
            font["advance"] = advance
            fonts = project / "assets/fonts"
            fonts.mkdir(exist_ok=True)
            (fonts / "counter.json").write_text(json.dumps(font))
            lua = source
            if path == "packed":
                # Exceed the per-character OBJ limit without changing the
                # captured frames. renderbench holds all buttons released.
                alternate = '  if btn(4) then print("' + 'A' * 128 + '", 0, 80, 7) else\n'
                lua = source.replace("  counters()\n", alternate + "  counters()\n") + "end\n"
            (project / "game.lua").write_text(lua)
            auto = subprocess.check_output(["go", "run", "./cmd/mtile", "build", str(project)],
                                           cwd=root, text=True)
            print(auto)
            if "M0_AUTO_ELIGIBLE" not in auto:
                raise RuntimeError(f"{name}: AUTO did not select Mode 0")
            subprocess.run(["go", "run", "./cmd/renderbench", "-project", str(project),
                            "-out", str(output / name), "-warmup", "4", "-samples", "49",
                            "-gate", "parity"], check=True, cwd=root)
