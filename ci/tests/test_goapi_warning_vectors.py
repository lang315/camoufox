"""goapi's manual-config leak warnings against pythonlib's (#584).

`warn_manual_config` decides which `warnings.yml` keys a caller's own config
raises. These configs run through it, and the keys it raises are committed as
vectors that goapi's own test replays, so a change on one side and not the
other fails here or there.
"""

import json
from unittest import mock

from ci._util import REPO_ROOT

COPY = "goapi/testdata/warning-vectors.json"

CONFIGS = [
    {},
    {"navigator.doNotTrack": "1", "navigator.globalPrivacyControl": True},
    {"navigator.maxTouchPoints": 5},
    {"navigator.language": "de"},
    {"headers.User-Agent": "x"},
    {"locale:language": "pt", "locale:region": "BR", "headers.Accept-Language": "pt-BR"},
    {"timezone": "America/São_Paulo"},
    {"geolocation:latitude": 10.5, "geolocation:longitude": 20.25},
    {"instantAnimations": True},
    {"instantAnimations": False},
    {"screen.width": 1440, "window.outerWidth": 1200},
    {"document.body.clientWidth": 1200},
    {"webGl:vendor": "Intel", "fonts": ["Arial"], "timezoneOffset": 0},
]


def _raised(config):
    from camoufox import utils

    keys = []
    with mock.patch.object(utils.LeakWarning, "warn", side_effect=lambda key, *_: keys.append(key)):
        utils.warn_manual_config(config)
    return keys


def warning_vectors() -> str:
    return json.dumps(
        [{"config": c, "warns": _raised(c)} for c in CONFIGS], indent=1, ensure_ascii=False,
    ) + "\n"


def test_goapi_warning_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == warning_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_warning_vectors import warning_vectors; print(warning_vectors(), end='')\" > {COPY}"
    )
