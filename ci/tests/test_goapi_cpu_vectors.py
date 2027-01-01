"""goapi's CPU identity against pythonlib's (#610).

A launch claims the CPU its page computes as: `cpu=` is checked against the
OS (coherence.resolve_cpu), picks the OSes a machine with it can run
(utils._os_for_cpu), and every identity gets the CPU its GPU and cores imply or
Firefox's own x86 split draws (fingerprints.set_cpu_default), which becomes
general.cpu_identity and media.libvpx.realtime_only. The cases run through
pythonlib and are committed as vectors that goapi's own test replays.
"""

import itertools
import json
import random

from ci._util import REPO_ROOT

COPY = "goapi/testdata/cpu-vectors.json"

ARCHES = [None, "x86", "arm", "mips"]
MAKERS = [None, "intel", "amd", "apple", "qualcomm", "via"]
OSES = [None, "windows", "macos", "linux", "Linux"]
IDENTITY = {
    "win": ("Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0", "Win32"),
    "mac": ("Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:150.0) Gecko/20100101 Firefox/150.0", "MacIntel"),
    "lin": ("Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0", "Linux x86_64"),
}
# One of each kind of GPU coherence.gpu_cpu tells apart.
RENDERERS = [None, "Intel(R) HD Graphics 400, or similar", "Radeon HD 3200 Graphics, or similar", "Apple M1, or similar",
             "Adreno (TM) 740", "Mali-G610, or similar", "NVIDIA GeForce RTX 3060", "llvmpipe (LLVM 15.0.7, 256 bits)"]
CALLERS = [{}, {"cpu:arch": "arm"}, {"cpu:arch": "x86"}, {"cpu:manufacturer": "amd"},
           {"cpu:arch": "arm", "cpu:manufacturer": "apple"}]


def _cpus():
    out = []
    for arch, maker in itertools.product(ARCHES, MAKERS):
        out.append({k: v for k, v in (("arch", arch), ("manufacturer", maker)) if v})
    return out


def _outcome(call):
    try:
        return {"result": call()}
    except Exception as exc:
        return {"error": type(exc).__name__}


def cpu_vectors() -> str:
    from camoufox import coherence, fingerprints, utils, webgl

    resolve = [{"cpu": cpu, "os": os_name, **_outcome(lambda: coherence.resolve_cpu(cpu, os_name))}
               for cpu in _cpus() for os_name in ("win", "mac", "lin")]
    os_for = []
    for cpu in _cpus():
        # The reported core count rules out an x86 Mac (#697): none, one an Intel Mac has, one none has.
        for os_name, cores in itertools.product(OSES, (None, 16, 22)):
            case = {"cpu": cpu, "os": os_name, "cores": cores,
                    **_outcome(lambda: utils._os_for_cpu(cpu, os_name, cores))}
            if isinstance(case.get("result"), str):
                case["result"] = [case["result"]]
            os_for.append(case)
    defaults = []
    for target_os, renderer, cores, caller in itertools.product(IDENTITY, RENDERERS, (4, 14), CALLERS):
        salt = len(defaults)
        ua, platform = IDENTITY[target_os]
        config = {"navigator.userAgent": ua, "navigator.platform": platform, "screen.width": 1920,
                  "screen.height": 1080, "navigator.hardwareConcurrency": cores, **caller}
        if renderer:
            config["webGl:renderer"] = renderer
        given = dict(config)
        fingerprints.set_cpu_default(config, target_os, salt)
        defaults.append({"os": target_os, "salt": salt, "config": given,
                         "cpu": {k: v for k, v in config.items() if k.startswith("cpu:")},
                         "pref": utils.cpu_identity_pref(config),
                         "realtimeOnly": utils.vpx_realtime_only(config, target_os)})
    # draw_os_for_cpu's draw is random, so a vector is the OSes 300 draws reach.
    draws = []
    state = random.getstate()
    try:
        for arch in ("x86", "arm"):
            random.seed(663)
            draws.append({"arch": arch, "oses": sorted({webgl.draw_os_for_cpu(arch) for _ in range(300)})})
    finally:
        random.setstate(state)
    claimed = []
    for target_os, renderer, cores, caller in itertools.product(IDENTITY, RENDERERS, (4, 14), CALLERS):
        config = {"navigator.hardwareConcurrency": cores, **caller}
        if renderer:
            config["webGl:renderer"] = renderer
        claimed.append({"os": target_os, "config": config, "arch": fingerprints.claimed_cpu_arch(config, target_os)})
    vectors = {"resolve": resolve, "osFor": os_for, "default": defaults, "osDraw": draws, "claimed": claimed}
    return json.dumps(vectors, indent=1, sort_keys=True, ensure_ascii=False) + "\n"


def test_goapi_cpu_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == cpu_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_cpu_vectors import cpu_vectors; print(cpu_vectors(), end='')\" > {COPY}"
    )
