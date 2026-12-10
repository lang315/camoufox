"""goapi's copy of pythonlib's rendering facts (#581): the GPUs fpgen has seen
Firefox report on each OS, the renderer names taken for software rasterizers,
the prefs that choose the device the host renders on, and the discrete GPUs no
netbook panel sits behind, which a drawn GPU respects.

goapi claims the host's GPU only when fpgen recorded it, as plan_rendering does,
and asks this copy rather than the model, so a launch that claims the host's GPU
never unpacks values.dat. A stale copy would claim a GPU Python covers, or cover
one Python claims.
"""

import json

from ci._util import REPO_ROOT

COPY = "goapi/pkg/fingerprint/data/rendering.json"


def rendering_json() -> str:
    from camoufox.fingerprints import _DISCRETE_GPU_BUCKETS, _NETBOOK_MAX_PIXELS, _SOFTWARE_RENDERERS
    from camoufox.gpudisplay import GPU_PREFS
    from camoufox.webgl import firefox_gpus

    return json.dumps({
        "gpus": {os: sorted(map(list, firefox_gpus(os))) for os in ("lin", "mac", "win")},
        "software": list(_SOFTWARE_RENDERERS),
        "gpu_prefs": sorted(GPU_PREFS),
        "discrete_gpu_buckets": sorted(_DISCRETE_GPU_BUCKETS),
        "netbook_max_pixels": _NETBOOK_MAX_PIXELS,
    }, indent=1) + "\n"


def test_goapi_rendering_data_matches_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == rendering_json(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_rendering_data import rendering_json; print(rendering_json(), end='')\" > {COPY}"
    )
