"""goapi runs the browser config.json names as multiversion.get_active_path does (#594).

`pkg/browser.ActivePath` ports get_active_path: the library's pin, the install
config.json's active_version names, the newest install when the user chose
nothing, and the active_version it writes back. The cases run through pythonlib
over scratch caches and are committed as vectors that goapi's own test replays
over the same trees.

Each case is the installs under browsers/ (the folder and the text of its
version.json, or none), the pin the library was released with, and the text of
config.json (or none). What Python returns is the active install, relative to
the cache, and config.json when Python rewrote it. A config.json that is a JSON
array raises in Python (AttributeError), so no case has one; goapi reads it as empty.

Two installs of one build (two sha8 folders) tie in list_installed's sort, and
Python breaks the tie by the order the directory lists in, which the host's
filesystem decides (APFS: by name; ext4: by hash). The vectors list in name
order, and goapi breaks that tie by name too.
"""

import itertools
import json
import tempfile
from pathlib import Path
from unittest import mock

from ci._util import REPO_ROOT

COPY = "goapi/testdata/browser-active-vectors.json"


def _meta(version, build, key="build", **extra):
    return json.dumps({"version": version, key: build, "prerelease": True, **extra})


B30 = ("lang315", "156.0.1-beta.30-aaaaaaaa", _meta("156.0.1", "beta.30", sha256="a" * 64))
B33 = ("lang315", "156.0.1-beta.33-bbbbbbbb", _meta("156.0.1", "beta.33", sha256="b" * 64))
B33_NEWER_DAY = ("lang315", "156.0.1-beta.33-cccccccc", _meta("156.0.1", "beta.33", sha256="c" * 64))
OFFICIAL = ("official", "151.0-beta.28", _meta("151.0", "beta.28"))
LEGACY_RELEASE = ("official", "150.0.1-beta.22", _meta("150.0.1", "beta.22", key="release"))
LEGACY_TAG = ("lang315", "149.0-beta.20", _meta("149.0", "beta.20", key="tag"))
NO_VERSION_JSON = ("lang315", "156.0.1-beta.40", None)
CORRUPT_VERSION_JSON = ("lang315", "156.0.1-beta.41", "{not json")

INSTALL_SETS = [
    [],
    [B33],
    [B30, B33, OFFICIAL],
    [B33, B33_NEWER_DAY],
    [LEGACY_RELEASE, LEGACY_TAG, B30],
    [NO_VERSION_JSON, CORRUPT_VERSION_JSON, B30],
]

PINS = [
    None,
    {"repo_name": "lang315", "version": "156.0.1", "build": "beta.30"},
    {"repo_name": "lang315", "version": "156.0.1", "build": "beta.33"},
    {"repo_name": "official", "version": "151.0", "build": "beta.28"},
    {"repo_name": "lang315", "version": "157.0", "build": "beta.1"},
]

B30_REL = "browsers/lang315/156.0.1-beta.30-aaaaaaaa"
B33_REL = "browsers/lang315/156.0.1-beta.33-bbbbbbbb"


def _config(**keys):
    return json.dumps(keys, indent=2)


CONFIGS = [
    None,
    "",
    "{not json",
    "{}",
    _config(active_version=B30_REL),
    _config(active_version=B33_REL),
    _config(active_version="browsers/lang315/gone"),
    _config(active_version=None),
    _config(active_version=""),
    _config(channel="lang315/prerelease"),
    _config(channel=""),
    _config(channel="lang315/prerelease", active_version=B30_REL),
    _config(channel="lang315/prerelease", pinned="156.0.1-beta.30"),
    _config(channel="lang315/prerelease", pinned="156.0.1-beta.30", active_version=B30_REL),
    _config(channel="lang315/prerelease", pinned="156.0.1-beta.30", pinned_sha="a" * 64, active_version=B30_REL),
    _config(channel="lang315/prerelease", pinned="156.0.1-beta.30", active_version="browsers/lang315/gone"),
    _config(pinned="156.0.1-beta.33"),
    _config(active_version=B33_REL, unknown_key={"kept": [1, 2.5, "x"]}, big=12345678901234567890),
]


def name_ordered_listing():
    """Patch for Path.iterdir that lists by name, whatever the filesystem does."""
    original = Path.iterdir

    def listing(self):
        return iter(sorted(original(self), key=lambda p: p.name))

    return mock.patch.object(Path, "iterdir", listing)


def _python_result(tmp: Path, installs, pin, config):
    from camoufox import browser_pin, multiversion

    cache = tmp / "cache"
    for repo, folder, version_json in installs:
        directory = cache / "browsers" / repo / folder
        directory.mkdir(parents=True)
        if version_json is not None:
            (directory / "version.json").write_text(version_json)
    cache.mkdir(exist_ok=True)
    if config is not None:
        (cache / "config.json").write_text(config)
    pin_file = tmp / "browser-pin.json"
    pin_file.write_text(json.dumps({"tag": "v1", "repo": "x/y", **pin}) if pin else "{}")
    with mock.patch.object(multiversion, "INSTALL_DIR", cache), \
            mock.patch.object(multiversion, "BROWSERS_DIR", cache / "browsers"), \
            mock.patch.object(multiversion, "CONFIG_FILE", cache / "config.json"), \
            mock.patch.object(multiversion, "COMPAT_FLAG", cache / ".0.5_FLAG"), \
            mock.patch.object(browser_pin, "PIN_FILE", pin_file), \
            name_ordered_listing():
        active = multiversion.get_active_path()
    written = cache / "config.json"
    return {
        "active": active.relative_to(cache).as_posix() if active else None,
        "config": json.loads(written.read_text()) if written.exists() and config != written.read_text() else None,
    }


def browser_active_vectors() -> str:
    cases = []
    for installs, pin, config in itertools.product(INSTALL_SETS, PINS, CONFIGS):
        with tempfile.TemporaryDirectory() as tmp:
            want = _python_result(Path(tmp), installs, pin, config)
        cases.append({"installs": [list(i) for i in installs], "pin": pin, "config": config, "want": want})
    dump = lambda v: json.dumps(v, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    return '{"cases":[\n' + ",\n".join(dump(c) for c in cases) + "\n]}\n"


def test_goapi_browser_active_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == browser_active_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_browser_active_vectors import browser_active_vectors; "
        f"print(browser_active_vectors(), end='')\" > {COPY}"
    )
