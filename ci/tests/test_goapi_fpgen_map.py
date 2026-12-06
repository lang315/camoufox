"""goapi's fpgen mapping against pythonlib's fpgen.yml (#579).

goapi has no YAML parser, so it embeds the mapping as JSON. A stale copy would
map an fpgen fingerprint onto keys Python no longer sets.
"""

import json

import yaml

from ci._util import REPO_ROOT

SOURCE = "python/src/camoufox/fpgen.yml"
COPY = "goapi/pkg/fingerprint/data/fpgen.json"


def test_goapi_fpgen_map_matches_fpgen_yml():
    want = json.dumps(yaml.safe_load((REPO_ROOT / SOURCE).read_text(encoding="utf-8")), indent=2) + "\n"
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == want, (
        f"{COPY} differs from {SOURCE}; regenerate it: python3 -c \"import json, yaml; "
        f"print(json.dumps(yaml.safe_load(open('{SOURCE}')), indent=2))\" > {COPY}"
    )
