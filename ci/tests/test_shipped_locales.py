"""The language list the geoip locale draw is restricted to (#783).

python/src/camoufox/shipped-locales.json is Firefox's browser/locales/shipped-locales at the pinned
version. A bump of browser/upstream.sh has to refresh it, or the draw keeps claiming the languages
of the previous Firefox.
"""

import json
import re

from ci._util import REPO_ROOT

DATA = REPO_ROOT / "python" / "src" / "camoufox" / "shipped-locales.json"


def test_shipped_locales_are_those_of_the_pinned_firefox():
    pinned = re.search(r"^version=(\S+)$", (REPO_ROOT / "browser" / "upstream.sh").read_text(), re.M).group(1)
    recorded = json.loads(DATA.read_text(encoding="utf-8"))["firefox"]
    assert recorded == pinned, (
        f"{DATA.name} lists the locales of Firefox {recorded}, but browser/upstream.sh pins {pinned}. "
        "Refresh it from browser/locales/shipped-locales at the new release tag, and record the tag."
    )
