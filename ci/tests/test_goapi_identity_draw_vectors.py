"""goapi's identity draws from the fpgen model against pythonlib's (#587).

A launch with no fingerprint and no preset draws one with
fingerprints.generate_fingerprint and converts it with from_fpgen, and a
generated identity draws its GPU with webgl.sample_webgl_for_screen. goapi
ports both onto its byte-exact fpgen sampler, so for one seed the two must
agree. The cases run through pythonlib and are committed as vectors that
goapi's own test replays.

`generate` seeds the module generator, as generate_fingerprint draws from it,
and records from_fpgen's config. from_fpgen draws window.screenY from the
same generator only for a screenX outside [-50, 50]; goapi draws it from the
launch's generator, so such a case records no screenY. `gpu` records the
vendor and renderer drawn, or the error raised; the WebGL parameters behind
them are #553's. `fonts` records which list of font-lists.json each seed draws (#790).
"""

import json
import random

from ci._util import REPO_ROOT

COPY = "goapi/testdata/identity-draw-vectors.json"

SCREENS = [(1920, 1080), (1024, 600), (1366, 768), (2560, 1600), (None, None)]
CORES = [None, 4, 6, 8, 12]
CPUS = [None, {"cpu:arch": "arm"}, {"cpu:arch": "x86", "cpu:manufacturer": "amd"},
        {"cpu:arch": "x86", "cpu:manufacturer": "intel"},
        # A maker no recorded integrated GPU names: a netbook panel then has no GPU.
        {"cpu:arch": "x86", "cpu:manufacturer": "via"}]


# The OSes a drawn identity may claim when launch_options takes an os list or a cpu
# (utils._os_for_cpu), and an Intel Mac's machine (coherence.intel_mac_conditions).
EXTRA_GENERATE = [
    (["macos", "linux"], None, None), (["windows", "linux"], None, None),
    (["windows", "macos", "linux"], 1, None), ("macos", None, "intel_mac"),
    ("macos", 1, "intel_mac"), ("macos", 3, "intel_mac"),
]


def _generate_cases():
    from camoufox.fingerprints import Screen, from_fpgen, generate_fingerprint

    bounds = [None, {"max_width": 1920, "max_height": 1080}, {"min_width": 2560},
              {"max_width": 100, "max_height": 100}]
    out = []

    def case(seed, os_name, bound, **flags):
        random.seed(seed)
        fp = generate_fingerprint(os=os_name, screen=Screen(**bound) if bound else None, **flags)
        config = from_fpgen(fp, "150")
        screen_x = (fp.get("window") or {}).get("screenX")
        if screen_x and screen_x not in range(-50, 51):
            config.pop("window.screenY")
        return {"seed": seed, "os": os_name, "screen": bound, "config": config}

    for seed in range(1, 41):
        os_name = (None, "windows", "macos", "linux")[seed % 4]
        bound = bounds[(seed // 4) % len(bounds)]
        out.append(case(seed, os_name, bound))
    for seed in range(101, 201):
        os_name, bound_index, machine = EXTRA_GENERATE[seed % len(EXTRA_GENERATE)]
        bound = bounds[bound_index] if bound_index else None
        out.append({**case(seed, os_name, bound, intel_mac=bool(machine)), "machine": machine})
    # WithScreen's minimums, alone and mixed with a maximum.
    ranges = [{"min_height": 1440}, {"max_height": 800}, {"min_width": 1920, "min_height": 1080},
              {"max_width": 1366, "max_height": 1080}]
    for seed in range(201, 217):
        bound = ranges[seed % len(ranges)]
        out.append(case(seed, "windows", bound))
    # An x86 CPU among several OSes: a drawn Mac is drawn again as an Intel Mac (#679).
    for seed in range(301, 325):
        os_name = (None, ["macos", "linux"], ["windows", "macos", "linux"])[seed % 3]
        bound = bounds[1] if seed % 2 == 0 else None
        out.append({**case(seed, os_name, bound, intel_mac=True), "machine": "intel_mac"})
    # A bound no recorded screen of the OS fits is dropped whole (#677).
    for seed, os_name, width, height in ((401, "macos", 1366, 768), (402, "windows", 1024, 768),
                                         (403, "linux", 1024, 768), (404, None, 1024, 768)):
        out.append(case(seed, os_name, {"max_width": width, "max_height": height}))
    out.append({**case(405, "macos", {"max_width": 1366, "max_height": 768}, intel_mac=True), "machine": "intel_mac"})
    # Nor one that none of several OSes fits, though a screen of another OS is inside it.
    for seed, machine in ((406, None), (407, "intel_mac")):
        bound = {"max_width": 1152, "max_height": 864}
        out.append({**case(seed, ["macos", "linux"], bound, intel_mac=bool(machine)), "machine": machine})
    # A browser that renders at devicePixelRatio 1, with a bound some, only scaled and no Mac fits (#887).
    only_scaled = {"min_width": 1400, "max_width": 1600, "min_height": 850, "max_height": 1000}
    for seed in range(501, 533):
        os_name = ("macos", "windows", "linux", ["macos", "linux"])[seed % 4]
        bound = (None, bounds[1], only_scaled, bounds[3])[seed // 4 % 4]
        machine = "intel_mac" if seed % 8 in (0, 3) else None
        out.append({**case(seed, os_name, bound, intel_mac=bool(machine), unscaled=True),
                    "machine": machine, "unscaled": True})
    return out


def _gpu_cases():
    from camoufox.webgl import sample_webgl_for_screen

    out = []
    seed = 0
    for target_os in ("win", "mac", "lin"):
        for width, height in SCREENS:
            for cores in CORES:
                for cpu in CPUS:
                    seed += 1
                    case = {"os": target_os, "width": width, "height": height, "cores": cores,
                            "cpu": cpu, "seed": seed}
                    try:
                        webgl = sample_webgl_for_screen(target_os, width, height, seed=seed, cores=cores, cpu=cpu)
                        case["gpu"] = [webgl["webGl:vendor"], webgl["webGl:renderer"]]
                    except ValueError as exc:
                        case["error"] = str(exc)
                    out.append(case)
    return out


def _font_cases():
    from camoufox.fingerprints import _generate_random_font_subset

    lists = json.loads((REPO_ROOT / "python/src/camoufox/font-lists.json").read_text(encoding="utf-8"))
    return [{"os": os_name, "seed": seed,
             "list": [entry["fonts"] for entry in lists[key]].index(_generate_random_font_subset(os_name, seed=seed))}
            for os_name, key in (("windows", "win"), ("macos", "mac"), ("linux", "lin"))
            for seed in (*range(40), 2**32 + 1, 2**53 + 1)]


def identity_draw_vectors() -> str:
    state = random.getstate()
    try:
        vectors = {"generate": _generate_cases(), "gpu": _gpu_cases(), "fonts": _font_cases()}
    finally:
        random.setstate(state)
    return json.dumps(vectors, indent=1, sort_keys=True, ensure_ascii=False) + "\n"


def test_goapi_identity_draw_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == identity_draw_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_identity_draw_vectors import identity_draw_vectors; "
        f"print(identity_draw_vectors(), end='')\" > {COPY}"
    )
