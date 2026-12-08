"""goapi's copy of pythonlib's GeoIP sources (#586).

goapi has no YAML parser, so it embeds the `geoip:` list and the default source
of repos.yml as JSON. A stale copy would download or read a database Python
no longer uses, in the shared cache the launchers use together.
"""

import json

import yaml

from ci._util import REPO_ROOT

SOURCE = "python/src/camoufox/repos.yml"
COPY = "goapi/pkg/geoip/data/sources.json"


def test_goapi_geoip_sources_match_repos_yml():
    repos = yaml.safe_load((REPO_ROOT / SOURCE).read_text(encoding="utf-8"))
    want = json.dumps({"default": repos["default"]["geoip"], "geoip": repos["geoip"]}, indent=2) + "\n"
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == want, (
        f"{COPY} differs from {SOURCE}; regenerate it from its default.geoip and geoip keys"
    )
