"""The zones the launchers accept for `timezone` (#787).

python/src/camoufox/timezones.json is written from the pinned Firefox's ICU data. A bump of
browser/upstream.sh has to refresh it, or the launchers refuse a zone the new Firefox knows.
"""

import json
import re

from ci._util import REPO_ROOT

DATA = REPO_ROOT / "python" / "src" / "camoufox" / "timezones.json"


def test_timezones_are_those_of_the_pinned_firefox():
    pinned = re.search(r"^version=(\S+)$", (REPO_ROOT / "browser" / "upstream.sh").read_text(encoding="utf-8"), re.M).group(1)
    recorded = json.loads(DATA.read_text(encoding="utf-8"))["firefox"]
    assert recorded == pinned, (
        f"{DATA.name} lists the zones of Firefox {recorded}, but browser/upstream.sh pins {pinned}. "
        "Refresh it: python3 python/scripts/icu-timezones.py browser/camoufox-<version>-<release>"
    )
