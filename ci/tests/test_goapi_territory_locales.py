"""goapi's territory locale table against pythonlib's own from_region (#551).

python/scripts/goapi-territory-locales.py writes the table from SELECTOR and normalize_locale,
so it changes when territoryInfo.xml, the locale code or the installed language-tags registry
does. goapi draws a geoip locale from the committed copy; a stale copy would draw locales
Python no longer would.
"""

import subprocess
import sys

from ci._util import REPO_ROOT

SCRIPT = "python/scripts/goapi-territory-locales.py"
TABLE = "goapi/pkg/fingerprint/data/territory-locales.json"


def test_goapi_territory_locales_match_from_region():
    generated = subprocess.run(
        [sys.executable, SCRIPT], cwd=REPO_ROOT, capture_output=True, text=True, check=True
    ).stdout
    committed = (REPO_ROOT / TABLE).read_text(encoding="utf-8")
    # pyproject.toml does not pin language-tags, so a release that changes the registry turns this
    # red on an unchanged tree: Python users draw from the new registry, and goapi must follow.
    assert committed == generated, (
        f"{TABLE} differs from what from_region draws now (a changed territoryInfo.xml, locales.py, "
        f"or language-tags release); regenerate it: python3 {SCRIPT} > {TABLE}"
    )
