"""goapi's storage quota pref against pythonlib's (#612).

dom.quotaManager.temporaryStorage.fixedLimit is half the capacity of the disk a
stock profile lives on, in KB, clamped to the pref's int32 (utils.quota_limit_kb).
The disk is read per OS in each port; this arithmetic is the part they must
share. It runs through pythonlib and is committed as vectors that goapi's own
test replays.
"""

import json

from ci._util import REPO_ROOT

COPY = "goapi/testdata/quota-limit-vectors.json"

# Bytes: a disk with no size, one a KB short of a pref KB, ordinary disks, and
# the edges of the int32 the pref holds (2**31 - 1 KB is 2**42 - 2048 bytes of disk).
TOTALS = [1, 2047, 2048, 2049, 4096, 10**9, 250 * 10**9, 2**40, 2**42 - 2049, 2**42 - 2048, 2**42, 2**42 + 2048, 2**50, 2**63, 2**64 - 1]


def quota_limit_vectors() -> str:
    from camoufox import utils

    return json.dumps([{"total": t, "want": utils.quota_limit_kb(t)} for t in TOTALS], indent=1) + "\n"


def test_goapi_quota_limit_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == quota_limit_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_quota_vectors import quota_limit_vectors; print(quota_limit_vectors(), end='')\" > {COPY}"
    )
