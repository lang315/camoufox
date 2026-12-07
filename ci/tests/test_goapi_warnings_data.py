"""goapi's leak warning texts against pythonlib's warnings.yml (#582).

goapi has no YAML parser, so it embeds the texts as JSON. A stale copy would
warn with words Python no longer uses.
"""

import json

import yaml

from ci._util import REPO_ROOT

SOURCE = "python/src/camoufox/warnings.yml"
COPY = "goapi/data/warnings.json"


def test_goapi_warnings_match_warnings_yml():
    want = json.dumps(yaml.safe_load((REPO_ROOT / SOURCE).read_text(encoding="utf-8")), indent=2) + "\n"
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == want, (
        f"{COPY} differs from {SOURCE}; regenerate it: python3 -c \"import json, yaml; "
        f"print(json.dumps(yaml.safe_load(open('{SOURCE}')), indent=2))\" > {COPY}"
    )
