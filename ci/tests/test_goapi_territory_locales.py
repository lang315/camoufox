"""goapi's locale tables against pythonlib and its language-tags registry (#551, #615).

python/scripts/goapi-territory-locales.py writes the tables from SELECTOR, normalize_locale and the
registry, so they change when territoryInfo.xml, the locale code or the installed language-tags registry
does. goapi draws and validates locales from the committed copies; a stale copy would answer
as Python no longer does.
"""

import subprocess
import sys

import pytest

from ci._util import REPO_ROOT

SCRIPT = "python/scripts/goapi-territory-locales.py"
TABLES = {
    "territories": "goapi/pkg/fingerprint/data/territory-locales.json",
    "languages": "goapi/pkg/fingerprint/data/language-locales.json",
    "tags": "goapi/pkg/fingerprint/data/language-tags.json",
}


@pytest.mark.parametrize("name", TABLES)
def test_goapi_locale_tables_match_pythonlib(name):
    table = TABLES[name]
    generated = subprocess.run(
        [sys.executable, SCRIPT, name], cwd=REPO_ROOT, capture_output=True, text=True, check=True
    ).stdout
    committed = (REPO_ROOT / table).read_text(encoding="utf-8")
    # pyproject.toml does not pin language-tags, so a release that changes the registry turns this
    # red on an unchanged tree: Python users draw from the new registry, and goapi must follow.
    assert committed == generated, (
        f"{table} differs from pythonlib now (a changed territoryInfo.xml, locales.py, "
        f"or language-tags release); regenerate it: python3 {SCRIPT} {name} > {table}"
    )
