"""goapi's toggle prefs against pythonlib's set_toggle_pref (#616).

A toggle that is off writes stock back over what an earlier launch left in a
persistent profile. These profiles run through set_toggle_pref, and what it
writes is committed as vectors that goapi's own test replays.
"""

import json
import tempfile
from pathlib import Path

from ci._util import REPO_ROOT

COPY = "goapi/testdata/toggle-pref-vectors.json"

# (pref, stock, toggled), as launch_options passes them.
TOGGLES = [
    ("permissions.default.image", 1, 2),
    ("media.peerconnection.enabled", True, False),
    ("browser.tabs.remote.useCrossOriginOpenerPolicy", True, False),
]


def _cases():
    for pref, stock, toggled in TOGGLES:
        lines = {value: f'user_pref("{pref}", {json.dumps(value)});\n' for value in (stock, toggled)}
        other = 'user_pref("browser.startup.page", 0);\n'
        # No profile, one without prefs.js, then prefs.js as Firefox writes it.
        for js in (None, "", other, other + lines[stock], other + lines[toggled]):
            for on in (False, True):
                yield pref, stock, toggled, on, js, {}
        yield pref, stock, toggled, False, lines[toggled], {pref: toggled}
        yield pref, stock, toggled, True, lines[stock], {pref: stock}
    yield "permissions.default.image", 1, 2, False, 'user_pref("permissions.default.image", 3);\n', {}


def toggle_pref_vectors() -> str:
    from camoufox import utils

    vectors = []
    with tempfile.TemporaryDirectory() as scratch:
        for i, (pref, stock, toggled, on, js, caller) in enumerate(_cases()):
            profile = Path(scratch) / str(i)
            profile.mkdir()
            if js:
                (profile / "prefs.js").write_text(js, encoding="utf-8")
            prefs = dict(caller)
            utils.set_toggle_pref(prefs, pref, on, stock, toggled, None if js is None else str(profile))
            vectors.append({"pref": pref, "stock": stock, "toggled": toggled, "on": on,
                            "prefs_js": js, "caller": caller, "want": prefs})
    return json.dumps(vectors, indent=1) + "\n"


def test_goapi_toggle_pref_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == toggle_pref_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_toggle_pref_vectors import toggle_pref_vectors; print(toggle_pref_vectors(), end='')\" > {COPY}"
    )
