"""goapi's config validation against pythonlib's (#614).

launch_options() checks the config against the build's properties.json with
utils.validate_type, validate_voices and validate_speechd_voices, and raises
InvalidPropertyType. goapi ports the rules (pkg/config/schema.go); each case
below is a value as JSON text, and whether pythonlib takes it for the type, or
for the voices key. The cases run through pythonlib and are committed as
vectors that goapi's own test replays.
"""

import json

from ci._util import REPO_ROOT

COPY = "goapi/testdata/config-validation-vectors.json"

TYPES = ["str", "int", "uint", "double", "bool", "array", "dict", "nope"]
VALUES = ["\"x\"", "5", "-5", "0", "1920.0", "1920.5", "-1.0", "1e3", "true", "false", "null", "[]", "[1]", "{}", "{\"a\": 1}"]
VOICE = {"lang": "en-US", "name": "n", "voiceUri": "u", "isDefault": False, "isLocalService": True}
VOICES = [
    [VOICE],
    [],
    ["Samantha:en-US:local"],
    [{"lang": "en-US"}],
    [{k: v for k, v in VOICE.items() if k != "name"}],
    [VOICE, 5],
]
SPEECHD = [
    {"languages": [["Afrikaans", "af"]], "variants": ["Adam"]},
    {"languages": [], "variants": []},
    {"languages": [["Afrikaans"]], "variants": []},
    {"languages": [["a", "b", "c"]], "variants": []},
    {"languages": [["a", 1]], "variants": []},
    {"languages": [], "variants": [1]},
    {"languages": []},
    [],
]


def _raises(check, value) -> bool:
    from camoufox.exceptions import InvalidPropertyType

    try:
        check(value)
    except InvalidPropertyType:
        return True
    return False


def config_validation_vectors() -> str:
    from camoufox.utils import validate_speechd_voices, validate_type, validate_voices

    vectors = {
        "types": [{"type": t, "value": v, "ok": validate_type(json.loads(v), t)} for t in TYPES for v in VALUES],
        "voices": [{"value": v, "ok": not _raises(validate_voices, v)} for v in VOICES],
        "speechd": [{"value": v, "ok": not _raises(validate_speechd_voices, v)} for v in SPEECHD],
    }
    return json.dumps(vectors, indent=1, sort_keys=True, ensure_ascii=False) + "\n"


def test_goapi_config_validation_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == config_validation_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_config_validation_vectors import config_validation_vectors; "
        f"print(config_validation_vectors(), end='')\" > {COPY}"
    )
