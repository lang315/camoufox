"""goapi's coherence rules against pythonlib's (#582).

goapi ports `camoufox.coherence` rule for rule, so a config that contradicts its
own identity is repaired, dropped or reported exactly as the Python launcher
does it. These cases run through pythonlib's `validate`, `apply` and
`drop_incoherent_source_values`, and through the screen and devicePixelRatio
repairs `launch_options` makes before the identity is bounded. The results are
committed as vectors that goapi's own test replays, so a rule changed on one
side and not the other fails here or there.

Every case uses only keys and values goapi's typed config can hold.
"""

import json

from ci._util import REPO_ROOT

COPY = "goapi/pkg/fingerprint/testdata/coherence-vectors.json"

UA_LINUX = "Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0"
IGP_MAC = "Intel(R) HD Graphics 400, or similar"
AMD_MAC = "Radeon R9 200 Series, or similar"
APPLE = "Apple M1, or similar"
ANGLE_NVIDIA = "ANGLE (NVIDIA, NVIDIA GeForce GTX 980 Direct3D11), or similar"
ANGLE_INTEL = "ANGLE (Intel, Intel(R) HD Graphics Direct3D11 vs_5_0 ps_5_0), or similar"
AMD_APU = "Radeon HD 3200 Graphics, or similar"
ZOOMED = {
    "window.devicePixelRatio": 1.0909090909090908,
    "screen.width": 1760, "screen.height": 990, "screen.availWidth": 1760, "screen.availHeight": 946,
    "screen.availLeft": 0, "screen.availTop": 0,
    "window.outerWidth": 1760, "window.outerHeight": 953, "window.innerWidth": 1760, "window.innerHeight": 807,
    "window.screenX": -7, "window.screenY": -7,
}

# (target_os, config, keys the caller set)
CASES = [
    # An available area that runs past its screen, as a second monitor records it (#792)
    *[("win", {"screen.width": 1920, "screen.height": 1080, "screen.availWidth": 1920, "screen.availHeight": 1040,
               **area}, keep)
      for area, keep in [({"screen.availLeft": 1920}, []), ({"screen.availTop": 1080}, []),
                         ({"screen.availLeft": 1920}, ["screen.availLeft"]), ({"screen.availTop": 40}, [])]],
    ("mac", {"webGl:renderer": APPLE, "navigator.hardwareConcurrency": 2}, []),
    ("mac", {"webGl:renderer": APPLE, "navigator.hardwareConcurrency": 33}, []),
    # A count Apple does not ship takes the next lower one, and 8 below that (#707).
    *[("mac", {"webGl:renderer": APPLE, "navigator.hardwareConcurrency": n}, []) for n in (6, 9, 13, 18, 22)],
    ("mac", {"webGl:renderer": APPLE, "navigator.hardwareConcurrency": 2}, ["navigator.hardwareConcurrency"]),
    ("mac", {"webGl:vendor": "Google Inc. (Intel)", "webGl:renderer": ANGLE_INTEL}, []),
    ("mac", {"webGl:vendor": "Google Inc. (NVIDIA)", "webGl:renderer": ANGLE_NVIDIA}, ["webGl:renderer", "webGl:vendor"]),
    ("mac", {"webGl:renderer": "llvmpipe, or similar"}, []),
    ("mac", {"webGl:vendor": "Intel Inc.", "webGl:renderer": IGP_MAC, "navigator.hardwareConcurrency": 20}, []),
    ("mac", {"webGl:vendor": "Intel Inc.", "webGl:renderer": IGP_MAC, "navigator.hardwareConcurrency": 8}, []),
    ("mac", {"webGl:renderer": AMD_MAC, "navigator.hardwareConcurrency": 22}, []),
    ("mac", {"webGl:renderer": AMD_MAC, "navigator.hardwareConcurrency": 56}, []),
    ("mac", {"webGl:renderer": IGP_MAC, "screen.width": 1512, "screen.height": 982}, []),
    ("mac", {"webGl:renderer": APPLE, "screen.width": 1470, "screen.height": 956}, []),
    ("mac", {"webGl:renderer": APPLE, "screen.colorDepth": 24}, []),
    ("mac", {"webGl:renderer": IGP_MAC, "screen.colorDepth": 24}, []),
    ("mac", {"webGl:renderer": APPLE, "screen.colorDepth": 24, "screen.pixelDepth": 30,
             "window.devicePixelRatio": 1.5}, ["screen.colorDepth", "window.devicePixelRatio"]),
    ("mac", {"navigator.maxTouchPoints": 5}, []),
    ("mac", {"window.devicePixelRatio": 1.5}, []),
    ("mac", {"window.devicePixelRatio": 2}, []),
    ("lin", {"screen.colorDepth": 32}, []),
    ("lin", {"screen.colorDepth": 24, "screen.pixelDepth": 32}, []),
    ("lin", {"window.innerHeight": 800, "window.outerHeight": 820}, ["window.innerHeight"]),
    ("lin", {"window.innerHeight": 1000, "window.outerHeight": 1020, "screen.height": 1050}, []),
    ("lin", {"window.innerHeight": 1000, "window.outerHeight": 1020, "screen.availHeight": 1040,
             "screen.height": 1080}, ["window.outerHeight"]),
    ("lin", {"screen.width": 1920, "screen.height": 1080, "screen.availWidth": 2000, "screen.availHeight": 1100}, []),
    ("lin", {"navigator.userAgent": UA_LINUX, "navigator.platform": "Linux armv81"}, []),
    # ua-matches-platform: reported as kept only for a key the caller set
    ("lin", {"navigator.userAgent": UA_LINUX, "navigator.platform": "Win32"}, ["navigator.userAgent"]),
    ("lin", {"navigator.userAgent": UA_LINUX, "navigator.platform": "MacIntel"}, ["navigator.platform", "navigator.userAgent"]),
    ("lin", {"navigator.userAgent": UA_LINUX, "navigator.platform": "Win32"}, []),
    ("lin", {"navigator.userAgent": UA_LINUX, "navigator.platform": "Linux x86_64", "navigator.hardwareConcurrency": 16,
             "navigator.maxTouchPoints": 0, "screen.width": 1920, "screen.height": 1080, "screen.colorDepth": 24,
             "webGl:renderer": AMD_APU}, []),
    ("lin", {"webGl:renderer": AMD_APU, "navigator.hardwareConcurrency": 14}, []),
    ("lin", {"webGl:renderer": AMD_APU, "navigator.hardwareConcurrency": 14}, ["webGl:renderer"]),
    ("lin", {"webGl:renderer": "Apple M1, or similar"}, []),
    ("lin", {"cpu:arch": "x86", "cpu:manufacturer": "apple"}, []),
    ("lin", {"cpu:arch": "mips"}, []),
    ("lin", {"cpu:manufacturer": "acme"}, []),
    ("lin", {"cpu:arch": "arm", "webGl:renderer": "Radeon R9 200 Series, or similar"}, []),
    ("lin", {"cpu:arch": "x86", "cpu:manufacturer": "amd", "navigator.hardwareConcurrency": 22}, []),
    ("lin", {"cpu:arch": "x86", "cpu:manufacturer": "amd", "webGl:renderer": IGP_MAC}, ["cpu:manufacturer"]),
    ("lin", {"cpu:arch": "arm", "cpu:manufacturer": "qualcomm", "webGl:renderer": "Mali-G610, or similar"}, []),
    ("mac", {"cpu:arch": "arm", "webGl:renderer": AMD_MAC}, []),
    ("mac", {"webGl:renderer": APPLE, "screen.colorDepth": 30, "screen.pixelDepth": 30}, []),
    ("win", {"webGl:renderer": APPLE}, []),
    ("win", {"cpu:arch": "arm", "cpu:manufacturer": "broadcom"}, []),
    ("win", {"navigator.maxTouchPoints": 256}, []),
    ("win", {"navigator.maxTouchPoints": 10}, []),
    ("win", {"window.devicePixelRatio": 1.8181818181818181}, []),
    ("win", {"window.devicePixelRatio": 1.375}, []),
    # 175% renders at 60/34 (#762): the nominal 1.75 and 60/34 are the mode, 60/35 is a zoom
    *[("win", {"window.devicePixelRatio": r}, []) for r in (1.75, 60 / 34, 1.76470588235294, 60 / 35)],
    ("win", ZOOMED, []),
    ("win", {"window.devicePixelRatio": 1.0909090909090908, "screen.width": 1760, "screen.height": 990,
             "window.outerWidth": 1760}, ["screen.width"]),
    ("win", {"window.devicePixelRatio": 1.0909090909090908, "screen.width": 1760, "screen.height": 990},
     ["window.devicePixelRatio", "screen.width"]),
    ("win", {"screen.width": 1440, "screen.height": 2560}, []),
    ("win", {"screen.width": 736, "screen.height": 414}, []),
    ("win", {"navigator.platform": "Win32", "navigator.hardwareConcurrency": 16, "navigator.maxTouchPoints": 5,
             "screen.width": 1382, "screen.height": 864, "screen.colorDepth": 24, "webGl:renderer": ANGLE_INTEL}, []),
]

# Screens launch_options turns landscape and lifts to the modern floor.
# (target_os, screen)
SCREENS = [
    ("win", {"screen.width": 1440, "screen.height": 2560, "screen.availWidth": 1440, "screen.availHeight": 2520}),
    ("win", {"screen.width": 736, "screen.height": 414, "screen.availWidth": 736, "screen.availHeight": 390}),
    ("win", {"screen.width": 600, "screen.height": 1000, "screen.availWidth": 560, "screen.availHeight": 960}),
    ("win", {"screen.width": 1024, "screen.height": 600}),
    ("win", {"screen.width": 1920, "screen.height": 1080, "screen.availWidth": 1920, "screen.availHeight": 1040}),
    # A Mac takes its own floor, a screen fpgen records for one (#792)
    ("mac", {"screen.width": 736, "screen.height": 414, "screen.availWidth": 736, "screen.availHeight": 390}),
]

# A fingerprint's drawn devicePixelRatio, repaired as launch_options repairs it:
# (target_os, drawn ratio, the caller's layout.css.devPixelsPerPx or None)
RATIOS = [
    ("win", 1.0909090909090908, None),
    ("win", 1.0909090909090908, 1.5),
    ("mac", 1.5, None),
    ("lin", 1.125, None),
    ("lin", 1.25, None),
    ("win", 2, None),
    # Windows at 175% renders at 60/34 (#762): the nominal step, a preset's truncated value
    # and fpgen's 1.75 claim it; 60/35 is a zoom
    ("win", 60 / 34, None),
    ("win", 1.75, None),
    ("win", 1.76470588235294, None),
    ("win", 60 / 35, None),
    ("lin", 1.75, None),
    ("mac", 2.4, None),
    # A pref no display mode offers leaves the ratio out of the config (#725)
    ("win", 1.0909090909090908, 1.09091),
    ("mac", 2.2, 1.25),
    ("mac", 2.2, 2.66667),
    # Control: a pref that is a display mode is claimed
    ("mac", 2.2, 2),
]

# A window size set on a drawn identity: (fingerprint screen, window, the size)
WINDOWS = [
    ({"width": 1920, "height": 1080}, {"screenX": 12}, (1000, 600)),
    ({"width": 800, "height": 600}, {}, (1001, 701)),
    ({}, {"screenX": 5}, (1280, 720)),
    ({"width": 1366, "height": 768}, {"screenX": 900}, (1000, 600)),
]


def _violations(found):
    return [[v.rule, v.detail, list(v.kept)] for v in found]


def _table_cases(coherence):
    """One row per entry of coherence.py's GPU tables, so an entry added there
    changes the vectors and the Go copy has to follow."""
    return [
        *[("lin", {"cpu:arch": "x86", "webGl:renderer": f"{marker}, or similar"}, [])
          for marker, _ in coherence._ARM_GPUS],
        *[("win", {"cpu:arch": "x86", "cpu:manufacturer": "amd", "webGl:renderer": igpu}, [])
          for igpu in coherence._INTEL_IGPUS],
        *[("win", {"cpu:arch": "x86", "cpu:manufacturer": "intel", "webGl:renderer": igpu}, [])
          for igpu in coherence._AMD_IGPUS],
        *[("mac", {"webGl:renderer": f"{gpu} test, or similar"}, []) for gpu in coherence._NOT_A_MAC_GPU],
    ]


def coherence_vectors() -> str:
    from camoufox import coherence
    from camoufox.fingerprints import clamp_window_position, handle_window_size, raise_screen_to_modern_floor

    rules = []
    for target_os, config, keep in [*CASES, *_table_cases(coherence)]:
        applied, dropped = dict(config), dict(config)
        rules.append({
            "os": target_os, "config": config, "keep": keep,
            "validate": _violations(coherence.validate(dict(config), target_os)),
            "apply": _violations(coherence.apply(applied, target_os, frozenset(keep))), "applied": applied,
            "drop": _violations(coherence.drop_incoherent_source_values(dropped, target_os, frozenset(keep))),
            "dropped": dropped,
        })
    screens = []
    for target_os, config in SCREENS:
        repaired = dict(config)
        if coherence.screen_is_implausible(repaired):
            coherence.repair_screen_orientation(repaired)
            raise_screen_to_modern_floor(repaired, target_os)
        screens.append({"os": target_os, "config": config, "repaired": repaired})
    ratios = []
    for target_os, drawn, scale in RATIOS:
        config = {k: v for k, v in ZOOMED.items() if k != "window.devicePixelRatio"}
        repaired = dict(config)
        if coherence.is_zoomed_ratio(drawn, target_os):
            repaired["window.devicePixelRatio"] = drawn
            coherence.repair_device_pixel_ratio(repaired, target_os, scale)
        # A fingerprint's screen then gets the floor, as launch_options gives a drawn identity.
        if coherence.screen_is_implausible(repaired):
            coherence.repair_screen_orientation(repaired)
        raise_screen_to_modern_floor(repaired, target_os)
        ratios.append({"os": target_os, "drawn": drawn, "scale": scale, "config": config, "repaired": repaired})
    windows = []
    for screen, window, (width, height) in WINDOWS:
        sized = {"screen": dict(screen), "window": dict(window)}
        handle_window_size(sized, width, height)
        clamped = {f"screen.{k}": v for k, v in screen.items()}
        clamped.update({f"window.{k}": v for k, v in sized["window"].items()})
        clamp_window_position(clamped)
        windows.append({"screen": screen, "window": window, "size": [width, height],
                        "sized": sized["window"], "clamped": clamped})
    return json.dumps({"rules": rules, "screens": screens, "ratios": ratios, "windows": windows}, indent=1) + "\n"


def test_goapi_coherence_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == coherence_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_coherence_vectors import coherence_vectors; print(coherence_vectors(), end='')\" > {COPY}"
    )
