"""goapi's core count against pythonlib's (#659).

fingerprints.fix_hardware_concurrency snaps navigator.hardwareConcurrency to
the host's count, or keeps the drawn one when the launch will pin the browser
to it, never as a count only Intel reports for another maker's CPU (#506), nor
as one no Mac reports for a Mac (#710). The
cases run through pythonlib and are committed as vectors that goapi's own test
replays.
"""

import itertools
import json
from unittest import mock

from ci._util import REPO_ROOT

COPY = "goapi/testdata/core-count-vectors.json"

HOSTS = [1, 3, 4, 9, 10, 11, 14, 16, 17, 22, 26, 32, 64]
DRAWN = [None, 1, 2, 3, 4, 7, 8, 9, 10, 11, 14, 16, 18, 22, 24, 28, 32, 48]
CPUS = [("", ""), ("x86", "amd"), ("x86", "intel"), ("arm", "apple"), ("", "amd"), ("x86", "")]
OSES = ["mac", "lin"]


def core_count_vectors() -> str:
    from camoufox import cpu_affinity, fingerprints

    rows = []
    for host, can_pin, drawn, (arch, maker), os in itertools.product(HOSTS, (True, False), DRAWN, CPUS, OSES):
        config = {k: v for k, v in (("navigator.hardwareConcurrency", drawn), ("cpu:arch", arch),
                                    ("cpu:manufacturer", maker)) if v}
        with mock.patch.object(fingerprints, "host_cpu_count", lambda: host), \
                mock.patch.object(cpu_affinity, "supported", lambda: True):
            fingerprints.fix_hardware_concurrency(config, can_pin=can_pin, target_os=os)
        rows.append([host, can_pin, drawn or 0, arch, maker, os, config["navigator.hardwareConcurrency"]])
    return "[\n" + ",\n".join(json.dumps(row) for row in rows) + "\n]\n"


def test_goapi_core_count_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == core_count_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_core_count_vectors import core_count_vectors; "
        f"print(core_count_vectors(), end='')\" > {COPY}"
    )


FIT_COPY = "goapi/testdata/fit-core-count-vectors.json"

# A context's fit of its launch's count (#717), which the three launchers each write by hand.
RENDERERS = [None, "Apple M1, or similar", "Intel(R) HD Graphics 400, or similar", "Radeon R9 200 Series, or similar",
             "ANGLE (AMD, Radeon HD 3200 Graphics Direct3D11 vs_5_0 ps_5_0), or similar"]


def fit_core_count_vectors() -> str:
    from camoufox.coherence import fit_core_count

    cases = itertools.product(range(1, 65), ["win", "mac", "lin"], RENDERERS, [None, "x86", "arm"])
    rows = [[cores, os, renderer or "", arch or "", fit_core_count(cores, os, renderer, arch)]
            for cores, os, renderer, arch in cases]
    return "[\n" + ",\n".join(json.dumps(row) for row in rows) + "\n]\n"


def test_goapi_fit_core_count_vectors_match_pythonlib():
    assert (REPO_ROOT / FIT_COPY).read_text(encoding="utf-8") == fit_core_count_vectors(), (
        f"{FIT_COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_core_count_vectors import fit_core_count_vectors; "
        f"print(fit_core_count_vectors(), end='')\" > {FIT_COPY}"
    )
