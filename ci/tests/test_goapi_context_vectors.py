"""goapi's per-context identity against pythonlib's (#583).

goapi's `Browser.NewContext` ports `NewContext`: the OS and GPU a context may
claim (`context_identity`), the init script that hands the identity to the
browser (`_build_init_script`), and the viewport and screen a context gets
inside the launch window (`generate_context_fingerprint`). These cases run
through pythonlib, and the results are committed as vectors that goapi's own
test replays, so a change on one side and not the other fails here or there.
"""

import json
from types import SimpleNamespace

from ci._util import REPO_ROOT

COPY = "goapi/testdata/context-vectors.json"

UA_WIN = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0"
UA_MAC = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0"
APPLE = ("Apple", "Apple M1, or similar")

# _build_init_script's input: every setter, the escapes Python's json.dumps makes
# (non-ASCII, quotes, <>&), and the values it skips (None, '', 0, []).
INIT_VALUES = [
    {
        "canvasSeed": 4294967295, "navigatorPlatform": "Win32", "navigatorOscpu": "Windows NT 10.0; Win64; x64",
        "navigatorUserAgent": UA_WIN, "navigatorAppVersion": "5.0 (Windows)", "hardwareConcurrency": 8,
        "webglVendor": "Google Inc. (NVIDIA)",
        "webglRenderer": "ANGLE (NVIDIA, NVIDIA GeForce GTX 980 Direct3D11 vs_5_0 ps_5_0), or similar",
        "screenWidth": 1920, "screenHeight": 1080, "screenColorDepth": 24, "timezone": "Europe/Berlin",
        "fontList": ["Arial", "Segoe UI"],
        "speechVoices": [{"name": "Microsoft David - English (United States)"}, {"name": "Microsoft Zira"}],
        "webrtcIP": "203.0.113.7", "hevcSupport": "yes",
    },
    {
        "navigatorPlatform": "MacIntel", "navigatorUserAgent": 'a "quoted" <b>&amp; \\ path',
        "screenWidth": 1512, "screenHeight": 982, "fontList": ["Hiragino Kaku Gothic ProN W3", "游ゴシック", "Noto 😀"],
        "speechVoices": ["Amélie", "Ting-Ting 婷婷"], "webrtcIP": "2001:db8::1", "hevcSupport": "real",
    },
    {
        "navigatorPlatform": "Linux x86_64", "hevcSupport": "no",
        "speechVoices": {"speechd": {"languages": [["Afrikaans", "af"], ["Français", "fr"]], "variants": ["Adam", "Zoë"]}},
    },
    {
        "canvasSeed": None, "navigatorPlatform": "", "navigatorOscpu": None, "hardwareConcurrency": 0,
        "screenWidth": 0, "screenHeight": 1080, "screenColorDepth": 24, "timezone": "", "fontList": [],
        "speechVoices": [], "webrtcIP": "",
    },
    {"screenWidth": 1920, "screenHeight": 1080, "screenColorDepth": 0},
]

# context_identity's input: the host identity the launch recorded, the os and the preset asked for.
IDENTITIES = [
    (None, None, None),
    (None, "linux", None),
    (["mac", None], None, None),
    (["mac", None], "macos", None),
    (["mac", None], "windows", None),
    (["mac", list(APPLE)], None, None),
    (["mac", list(APPLE)], "linux", None),
    (["mac", list(APPLE)], None, {"navigator": {"platform": "MacIntel"}, "webgl": {"unmaskedVendor": "Apple", "unmaskedRenderer": "Apple M1, or similar"}}),
    (["mac", list(APPLE)], None, {"navigator": {"platform": "MacIntel"}, "webgl": {"unmaskedVendor": "Apple", "unmaskedRenderer": "Apple M2, or similar"}}),
    (["mac", None], None, {"navigator": {"platform": "Win32"}}),
    (["win", ["Google Inc. (Intel)", "ANGLE (Intel, Intel(R) UHD Graphics Direct3D11 vs_5_0 ps_5_0), or similar"]], "windows", {"navigator": {"platform": "Win32"}}),
    (["lin", None], None, {"navigator": {"platform": "Linux x86_64"}}),
]

# generate_context_fingerprint's viewport and screen: a preset's screen, inside the
# launch window the browser recorded (attach_launch_window), or none.
VIEWS = [
    ({"width": 1920, "height": 1080}, None),
    ({"width": 1440, "height": 600, "devicePixelRatio": 2}, None),
    ({"width": 1920, "height": 1080}, {"outer": [1280, 1040], "inner": [1280, 900], "screen": [1920, 1080]}),
    ({"width": 1920, "height": 1080}, {"outer": [1280, 1040], "inner": [None, None], "screen": [1920, 1080]}),
    ({"width": 1366, "height": 768}, {"outer": [1920, 1050], "inner": [None, None], "screen": [1920, 1080]}),
    ({"width": 1366, "height": 768}, {"outer": [1920, 1050], "inner": [1904, 950], "screen": [1920, 1080]}),
    ({"width": 1920, "height": 1080, "devicePixelRatio": 1.25}, {"outer": [2560, 1400], "inner": [None, None], "screen": [None, None]}),
    # The recorded frame caps the viewport inside the available screen (#882).
    ({"width": 1920, "height": 1080}, {"outer": [1920, 1080], "inner": [None, None], "screen": [1920, 1080], "frame": [0, 85]}),
    ({"width": 1920, "height": 1080}, {"outer": [1920, 1032], "inner": [1920, 1000], "screen": [1920, 1080], "frame": [16, 93]}),
]


def _identity(host, os, preset):
    from camoufox.utils import context_identity

    browser = SimpleNamespace(_camoufox_host_identity=None if host is None else (host[0], host[1] and tuple(host[1])))
    try:
        claimed, gpu = context_identity(browser, os, preset)
    except ValueError as e:
        return {"error": str(e)}
    return {"claims_os": claimed, "claims_gpu": gpu and list(gpu)}


def _view(screen, launch_window):
    from camoufox.fingerprints import generate_context_fingerprint

    preset = {"navigator": {"userAgent": UA_MAC, "platform": "MacIntel"}, "screen": screen}
    window = launch_window and {k: tuple(v) for k, v in launch_window.items()}
    fp = generate_context_fingerprint(preset=preset, ff_version="152", canvas_seed=False, launch_window=window)
    opts = fp["context_options"]
    return {
        "viewport": opts.get("viewport"),
        "device_scale_factor": opts.get("device_scale_factor"),
        "claims_screen": [fp["config"].get("screen.width"), fp["config"].get("screen.height")],
    }


def context_vectors() -> str:
    from camoufox.fingerprints import _build_init_script

    return json.dumps({
        "init_scripts": [{"values": v, "script": _build_init_script(v)} for v in INIT_VALUES],
        "identities": [
            {"host": host, "os": os, "preset": preset, **_identity(host, os, preset)}
            for host, os, preset in IDENTITIES
        ],
        "views": [{"screen": s, "launch_window": w, **_view(s, w)} for s, w in VIEWS],
    }, indent=1, ensure_ascii=False) + "\n"


def test_goapi_context_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == context_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_context_vectors import context_vectors; print(context_vectors(), end='')\" > {COPY}"
    )
