"""goapi's WebGL devices against pythonlib's webgl.py (#553).

A launch claims one device fpgen recorded behind the identity's GPU: its
extensions, parameters and shader precisions for WebGL1 and WebGL2, as
webgl.to_config corrects them for the shipped Firefox. goapi draws it from the
same model with the same generator, so for one seed the two claim the same
device. These cases run through pythonlib and are committed, gzipped, as
vectors goapi's own test replays.

`devices` holds every device fpgen recorded behind every GPU it has seen
Firefox report, as recorded_devices returns them. `draws` names the device a
seeded draw claims, by its position in its GPU's list: webgl_for_gpu for a GPU
the identity names, sample_webgl_for_screen for one it draws.
"""

import gzip
import json

from ci._util import REPO_ROOT

COPY = "goapi/testdata/webgl-vectors.json.gz"

SCREENS = [(1920, 1080), (1366, 768), (2560, 1600)]
CORES = [None, 4, 8]


def webgl_vectors() -> str:
    from camoufox.webgl import firefox_gpus, recorded_devices, sample_webgl_for_screen, webgl_for_gpu

    devices = {}
    for target_os in ("win", "mac", "lin"):
        devices[target_os] = [
            {"vendor": v, "renderer": r, "devices": recorded_devices(target_os, v, r)}
            for v, r in sorted(firefox_gpus(target_os))
        ]

    def locate(target_os, config):
        for gpu in devices[target_os]:
            if (gpu["vendor"], gpu["renderer"]) == (config["webGl:vendor"], config["webGl:renderer"]):
                return [gpu["vendor"], gpu["renderer"], gpu["devices"].index(config)]
        raise AssertionError(f"{target_os}: drew a device of an unrecorded GPU")

    draws = []
    seed = 0
    for target_os in ("win", "mac", "lin"):
        for gpu in devices[target_os]:
            for _ in range(3):
                seed += 1
                config = webgl_for_gpu(target_os, gpu["vendor"], gpu["renderer"], seed=seed)
                draws.append({"os": target_os, "named": [gpu["vendor"], gpu["renderer"]], "seed": seed,
                              "device": locate(target_os, config)})
        for width, height in SCREENS:
            for cores in CORES:
                for _ in range(3):
                    seed += 1
                    config = sample_webgl_for_screen(target_os, width, height, seed=seed, cores=cores)
                    draws.append({"os": target_os, "width": width, "height": height, "cores": cores, "seed": seed,
                                  "device": locate(target_os, config)})
    return json.dumps({"devices": devices, "draws": draws}, indent=1, sort_keys=True, ensure_ascii=False) + "\n"


def test_goapi_webgl_vectors_match_pythonlib():
    with gzip.open(REPO_ROOT / COPY, "rt", encoding="utf-8") as f:
        assert f.read() == webgl_vectors(), (
            f"{COPY} differs from pythonlib; regenerate it: python3 -c "
            f"\"import gzip; from ci.tests.test_goapi_webgl_vectors import webgl_vectors; "
            f"open('{COPY}', 'wb').write(gzip.compress(webgl_vectors().encode(), mtime=0))\""
        )
