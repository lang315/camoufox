"""goapi's and TypeScript's display scale against pythonlib's (#724).

The screen clamp divides the monitor by the scale the browser renders at: what
Gecko makes of the layout.css.devPixelsPerPx that launch_options writes for the
claimed ratio (#749). These ratios and bounds run through pythonlib's `_dpr_pref`,
`_physical_scale` and the clamp's own division, and what comes out is committed
as vectors that goapi's and TypeScript's tests replay.
"""

import json

from ci._util import REPO_ROOT

COPY = "goapi/testdata/display-scale-vectors.json"

# Ratios no display mode offers (a repaired zoom, a caller's screen bound) and
# the steps that do, against the monitors a headful launch meets. Each renders at
# itself (60 / a whole number): a launch claims no other, so 1.1 and 1.75 are 12/11 and 60/34.
RATIOS = [5 / 3, 12 / 11, 1.3333333333333333, 1.25, 60 / 34, 2]
BOUNDS = [(1920, 1080), (2560, 1440), (3840, 2160), (1366, 768), (1430, 900)]


def display_scale_vectors() -> str:
    from camoufox import utils

    vectors = []
    saved, utils.OS_NAME = utils.OS_NAME, "lin"
    try:
        for ratio in RATIOS:
            scale = utils._physical_scale({"window.devicePixelRatio": ratio})
            for width, height in BOUNDS:
                vectors.append({
                    "ratio": ratio, "pref": utils._dpr_pref(ratio), "scale": scale,
                    "bound": [width, height], "screen": [int(width / scale), int(height / scale)],
                })
    finally:
        utils.OS_NAME = saved
    return json.dumps(vectors, indent=1) + "\n"


def test_goapi_display_scale_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == display_scale_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_display_scale_vectors import display_scale_vectors; print(display_scale_vectors(), end='')\" > {COPY}"
    )
