"""goapi's browser commands print and write what pythonlib's `camoufox` CLI does (#594).

`pkg/browser`'s Sync, Fetch, Set, List, Active and Remove port `camoufox sync`,
`fetch`, `set`, `list`, `active` and `remove` (python/src/camoufox/__main__.py). Each
case runs pythonlib's own CLI, in click's test runner, over a scratch cache
and a fake GitHub, and records what it printed and left behind: config.json,
repo_cache.json and the installs. They are committed as vectors that goapi's own
test replays over the same cache and the same fake GitHub.

The host is a macOS arm64 one (the clock-independent parts of `list` only: every
asset date is in 2001 or 2099, so `format_asset_date` does not depend on the
year the case is generated in). `fetch` stops at the build it would install:
CamoufoxUpdate is replaced by a line naming that build.
"""

import itertools
import json
import re
import tempfile
from pathlib import Path
from unittest import mock

from ci._util import REPO_ROOT
from ci.tests.test_goapi_browser_active_vectors import name_ordered_listing

COPY = "goapi/testdata/browser-cli-vectors.json"


def _hex(c):
    return c * 64


def _meta(version, build, prerelease, sha, created, **extra):
    meta = {"version": version, "build": build, "prerelease": prerelease, "asset_id": 1, "asset_size": 100,
            "asset_updated_at": created, "sha256": sha, "created_at": created, "interface": 1}
    return json.dumps({**meta, **extra})


# name -> (repo, folder, version.json)
INSTALLS = {
    "L30": ("lang315", "156.0.1-beta.30-aaaaaaaa", _meta("156.0.1", "beta.30", True, _hex("a"), "2099-01-05T00:00:00Z")),
    "L33": ("lang315", "156.0.1-beta.33-bbbbbbbb", _meta("156.0.1", "beta.33", True, _hex("b"), "2099-02-06T00:00:00Z")),
    "L33c": ("lang315", "156.0.1-beta.33-cccccccc", _meta("156.0.1", "beta.33", True, _hex("c"), "2099-03-07T00:00:00Z")),
    "O28": ("official", "151.0-beta.28", _meta("151.0", "beta.28", False, None, None)),
    "O30": ("official", "152.0-beta.30-dddddddd", _meta("152.0", "beta.30", False, _hex("d"), "2001-05-06T00:00:00Z")),
}
REL = {name: f"browsers/{repo}/{folder}" for name, (repo, folder, _) in INSTALLS.items()}
FULL = ["L30", "L33", "L33c", "O28", "O30"]
SOME = ["L33", "O28"]

PIN_L33 = {"tag": "v156.0.1-beta.33", "repo": "lang315/camoufox", "repo_name": "lang315", "version": "156.0.1", "build": "beta.33"}
PIN_L30 = {**PIN_L33, "tag": "v156.0.1-beta.30", "build": "beta.30"}
PIN_GONE = {**PIN_L33, "tag": "v1.0-beta.1", "version": "1.0", "build": "beta.1"}


def _entry(version, build, prerelease, sha, created, iface=1):
    return {"version": version, "build": build, "url": f"https://example.invalid/dl/camoufox-{version}-{build}-mac.arm64.zip",
            "is_prerelease": prerelease, "asset_id": 1, "asset_size": 100, "asset_updated_at": created,
            "sha256": sha, "created_at": created, "interface": iface}


# What `camoufox sync` leaves behind, newest first.
REPO_CACHE = {
    "repos": [
        {"name": "lang315", "repo": "lang315/camoufox", "versions": [
            _entry("156.0.1", "beta.33", True, _hex("c"), "2099-03-07T00:00:00Z"),
            _entry("156.0.1", "beta.33", True, _hex("b"), "2099-02-06T00:00:00Z"),
            _entry("156.0.1", "beta.30", True, _hex("a"), "2099-01-05T00:00:00Z"),
            _entry("155.0", "beta.5", False, _hex("e"), "2001-02-03T00:00:00Z"),
        ]},
        {"name": "Official", "repo": "daijro/camoufox", "versions": [
            _entry("152.0", "beta.30", False, _hex("d"), "2001-05-06T00:00:00Z"),
            _entry("151.0", "beta.28", False, None, None),
        ]},
    ],
    "incompatible": [{"repo": "lang315", "version": "160.0", "build": "beta.40", "interface": 2}],
    "spoof_os": None, "spoof_arch": None,
}


def _asset(name, n, digest=True, created="2099-01-01T00:00:00Z"):
    asset = {"id": n, "name": name, "size": 100 + n, "created_at": created, "updated_at": created,
             "browser_download_url": f"https://example.invalid/dl/{name}"}
    if digest:
        asset["digest"] = "sha256:" + f"{n:02x}" * 32
    return asset


def _release(tag, builds, prerelease=True, manifest=None, digest=True, created="2099-01-01T00:00:00Z", n=0):
    assets = []
    for i, (version, build) in enumerate(builds):
        for os_name, arch in [("mac", "arm64"), ("mac", "x86_64"), ("win", "x86_64")]:
            assets.append(_asset(f"camoufox-{version}-{build}-{os_name}.{arch}.zip", n + i, digest, created))
    if manifest is not None:
        assets.append({"id": 900 + n, "name": "manifest.json", "browser_download_url": f"https://example.invalid/m/{tag}"})
    return {"tag_name": tag, "prerelease": prerelease, "assets": assets}


MANIFESTS = {"https://example.invalid/m/v160.0-beta.40": {"interface": 2}, "https://example.invalid/m/v156.0.1-beta.33": {},
             "https://example.invalid/m/v156.0.1-beta.30": {"interface": 1}}

RELEASES = {
    "lang315/camoufox": [
        _release("v160.0-beta.40", [("160.0", "beta.40")], manifest=True, n=40),
        _release("v156.0.1-beta.33", [("156.0.1", "beta.33")], manifest=True, created="2099-03-07T00:00:00Z", n=33),
        _release("v156.0.1-beta.33-b", [("156.0.1", "beta.33")], created="2099-02-06T00:00:00Z", n=34),
        _release("v156.0.1-beta.30", [("156.0.1", "beta.30")], manifest=True, created="2099-01-05T00:00:00Z", n=30),
        _release("v155.0-beta.5", [("155.0", "beta.5"), ("154.0", "alpha.3")], prerelease=False, created="2001-02-03T00:00:00Z", n=5),
    ],
    "daijro/camoufox": [
        _release("v152.0-beta.30", [("152.0", "beta.30")], prerelease=False, created="2001-05-06T00:00:00Z", n=60),
        _release("v151.0-beta.28", [("151.0", "beta.28")], prerelease=False, digest=False, created="2001-04-05T00:00:00Z", n=61),
        _release("v135.0-beta.18", [("135.0", "beta.18")], prerelease=False, n=62),
    ],
    "coryking/camoufox": "error",
    "JWriter20/camoufox": [],
}
# A release read by its tag, as `camoufox fetch <spec>` does.
TAGS = {
    "lang315/camoufox|v156.0.1-beta.33": RELEASES["lang315/camoufox"][1],
    "lang315/camoufox|v156.0.1-beta.30": RELEASES["lang315/camoufox"][3],
    "lang315/camoufox|v160.0-beta.40": RELEASES["lang315/camoufox"][0],
    "daijro/camoufox|v151.0-beta.28": RELEASES["daijro/camoufox"][1],
}
GITHUB = {"releases": RELEASES, "tags": TAGS, "manifests": MANIFESTS}


def _cfg(**keys):
    return json.dumps(keys, indent=2)


CONFIGS = {
    "none": None,
    "empty": "{}",
    "active": _cfg(active_version=REL["L33"]),
    "channel": _cfg(channel="lang315/prerelease"),
    "channel-official": _cfg(channel="official/stable", active_version=REL["O30"]),
    "pinned": _cfg(channel="lang315/prerelease", pinned="156.0.1-beta.30", active_version=REL["L30"]),
    "pinned-sha": _cfg(channel="lang315/prerelease", pinned="156.0.1-beta.33", pinned_sha=_hex("b"), active_version=REL["L33"]),
    "pinned-gone": _cfg(channel="lang315/prerelease", pinned="157.0-beta.1"),
    "pinned-no-channel": _cfg(pinned="151.0-beta.28", unknown_key=[1, 2]),
}


def _run(state, argv, stdin):
    import click
    import click.testing
    import requests
    from camoufox import __main__ as cli_module
    from camoufox import browser_pin, geolocation, multiversion, pkgman

    with tempfile.TemporaryDirectory() as tmp:
        tmp = Path(tmp)
        cache = tmp / "cache"
        cache.mkdir()
        for name in state["installs"]:
            repo, folder, version_json = INSTALLS[name]
            directory = cache / "browsers" / repo / folder
            directory.mkdir(parents=True)
            (directory / "version.json").write_text(version_json)
        if not state.get("cache_dir"):
            (cache / ".0.5_FLAG").touch()  # without it `fetch` deletes the cache (remove_incompatible_data)
        if state.get("geoip"):
            (cache / "geoip" / "mmdb").mkdir(parents=True)
            if state["geoip"] == "downloaded":
                (cache / "geoip" / "mmdb" / "geoip aio by daijro-combined.mmdb").touch()
        files = {"config.json": CONFIGS[state["config"]],
                 "repo_cache.json": json.dumps(REPO_CACHE, indent=2) if state["repo_cache"] else None}
        for name, text in files.items():
            if text is not None:
                (cache / name).write_text(text)
        if state.get("cache_dir") in ("empty", "missing"):
            assert not any(cache.iterdir()), "an empty or missing cache holds nothing"
        if state.get("cache_dir") == "missing":
            cache.rmdir()
        before = {name: (cache / name).read_text() if (cache / name).exists() else None for name in files}
        pin_file = tmp / "browser-pin.json"
        pin_file.write_text(json.dumps(state["pin"]) if state["pin"] else "{}")
        github = state.get("github", GITHUB)

        def api(path):
            tag = re.fullmatch(r"repos/(.+?/.+?)/releases/tags/(.+)", path)
            if tag:
                found = github["tags"].get(f"{tag[1]}|{tag[2]}")
                if found == "error" or found is None:
                    response = requests.Response()
                    response.status_code = 500 if found == "error" else 404
                    raise requests.HTTPError(f"{response.status_code} for {path}", response=response)
                return found
            listed = github["releases"].get(re.fullmatch(r"repos/(.+?/.+?)/releases", path)[1], [])
            if listed == "error":
                raise requests.ConnectionError("unreachable")
            return listed

        def get(url, timeout=None):
            response = mock.Mock()
            response.json.return_value = github["manifests"][url]
            return response

        pkgman._release_interfaces.clear()
        spoof = lambda self, spoof_os=None: spoof_os or "mac"
        spoof_arch = lambda self, spoof_arch=None: spoof_arch or "arm64"

        def fake_update(repo_config=None, selected_version=None):
            s = selected_version
            line = (f"UPDATE {repo_config.name if repo_config else None} {s.version.full_string} sha={s.sha8} url={s.url} "
                    f"prerelease={s.is_prerelease} interface={s.interface}")
            return mock.Mock(update=lambda i_know_what_im_doing=False: print(f"{line} ikwid={i_know_what_im_doing}"))

        patches = [
            name_ordered_listing(),
            mock.patch.object(pkgman, "console", pkgman.Console(width=100000)),
            mock.patch.object(pkgman, "github_api", api),
            mock.patch.object(pkgman.requests, "get", get),
            mock.patch.object(pkgman, "OS_NAME", "mac"),
            mock.patch.object(pkgman.RepoConfig, "get_os_name", spoof),
            mock.patch.object(pkgman.RepoConfig, "get_arch", spoof_arch),
            mock.patch.object(cli_module, "CamoufoxUpdate", fake_update),
            mock.patch.object(cli_module, "download_mmdb", lambda *a, **k: None),
            mock.patch.object(cli_module, "ensure_fpgen_model", lambda *a, **k: None),
            mock.patch.object(browser_pin, "PIN_FILE", pin_file),
        ]
        for module in (pkgman, multiversion, cli_module):
            patches.append(mock.patch.object(module, "INSTALL_DIR", cache))
        for module in (multiversion, cli_module):
            patches += [mock.patch.object(module, "BROWSERS_DIR", cache / "browsers"),
                        mock.patch.object(module, "CONFIG_FILE", cache / "config.json"),
                        mock.patch.object(module, "REPO_CACHE_FILE", cache / "repo_cache.json")]
        patches.append(mock.patch.object(multiversion, "COMPAT_FLAG", cache / ".0.5_FLAG"))
        patches += [mock.patch.object(geolocation, "GEOIP_DIR", cache / "geoip"),
                    mock.patch.object(geolocation, "MMDB_DIR", cache / "geoip" / "mmdb"),
                    mock.patch.object(geolocation, "GEOIP_CONFIG", cache / "geoip" / "config.yml"),
                    mock.patch.object(cli_module, "GEOIP_DIR", cache / "geoip")]
        for p in patches:
            p.start()
        try:
            # An abort is recorded as a fact: the line rich-click prints for it depends on its version
            # and on the CI environment. Exiting 1 in its place keeps that line out of the output.
            aborted = []
            invoke = cli_module.cli.invoke

            def invoke_recording_abort(ctx):
                try:
                    return invoke(ctx)
                except click.Abort:
                    aborted.append(True)
                    raise SystemExit(1) from None

            with mock.patch.object(cli_module.cli, "invoke", invoke_recording_abort):
                result = click.testing.CliRunner().invoke(cli_module.cli, argv, input=stdin)
        finally:
            for p in reversed(patches):
                p.stop()
        changed = {}
        for name in files:
            path = cache / name
            text = path.read_text() if path.exists() else None
            parsed = json.loads(text) if text is not None else None
            # Whether it was rewritten is a matter of what it holds, not of how it is laid out.
            changed[name] = parsed if parsed is not None and (before[name] is None or parsed != json.loads(before[name])) else None
        installs = sorted(p.parent.relative_to(cache).as_posix() for p in (cache / "browsers").rglob("version.json"))
        # Without the lock file, as in goapi's test: when it appears is no part of the parity (#858).
        entries = sorted({p.name for p in cache.iterdir()} - {multiversion.CACHE_LOCK_NAME}) if cache.exists() else None  # `remove` empties it
        return {"stdout": result.output.replace(str(cache), "<cache>"), "exit": result.exit_code, "config": changed["config.json"],
                "repo_cache": changed["repo_cache.json"], "installs": installs, "entries": entries, **({"aborted": True} if aborted else {})}


def _state(installs, config, repo_cache, pin=None):
    return {"installs": installs, "config": config, "repo_cache": repo_cache, "pin": pin}


def _cases():
    # Where the build in use shows: path, active, list.
    for installs, config, repo_cache, pin in itertools.product(
            [[], SOME, FULL], CONFIGS, [False, True], [None, PIN_L33, PIN_GONE]):
        state = _state(installs, config, repo_cache, pin)
        for argv in (["path"], ["active"], ["list"], ["list", "--path"], ["list", "all"], ["list", "all", "--path"]):
            yield state, argv, None
    yield _state(SOME, "active", True), ["list", "installed"], None
    for geoip in ("empty", "downloaded"):
        for argv in (["list"], ["list", "--path"]):
            yield {**_state(SOME, "active", True), "geoip": geoip}, argv, None
    # set: every form of specifier, with and without installs, a cache and a config to keep.
    specs = ["lang315/prerelease", "lang315/stable", "official/stable", "Official/Prerelease", "lang315/foo",
             "156.0.1-beta.30", "v156.0.1-beta.30", "156.0.1-beta.33", "156.0.1-beta.33-bbbbbbbb", "156.0.1-beta.33-cccccccc",
             "156.0.1-beta.33-zzzzzzzz", "lang315/prerelease/156.0.1-beta.33", "lang315/stable/156.0.1-beta.33",
             "official/stable/151.0-beta.28", "official/prerelease/152.0-beta.30", "Official/Stable/152.0-beta.30",
             "nonexistent/stable/1.0-beta.1", "lang315/stable/155.0-beta.5", "999-beta.1", "a/b/c/d", "lang315//x"]
    for installs, config, repo_cache, spec in itertools.product(
            [[], SOME, FULL], ["none", "pinned", "channel-official", "pinned-no-channel"], [False, True], specs):
        yield _state(installs, config, repo_cache, PIN_L33), ["set", spec], None
    for installs, config, pin in itertools.product([[], FULL], ["none", "pinned", "pinned-sha", "active"], [None, PIN_L33]):
        yield _state(installs, config, True, pin), ["set", "--release"], None
    # remove, by every name an install has, answering the prompt in each way.
    removes = ["lang315/prerelease/156.0.1-beta.30", "browsers/lang315/156.0.1-beta.30-aaaaaaaa", "156.0.1-beta.30",
               "beta.30", "official/beta.30", "lang315/stable", "official/stable", "lang315/prerelease",
               "official/151.0-beta.28", "151.0-beta.28", "Lang315/Prerelease/156.0.1-beta.33", "nonexistent", "beta.33"]
    for installs, config, spec in itertools.product([FULL, SOME], ["none", "pinned", "active", "channel-official"], removes):
        state = _state(installs, config, True)
        yield state, ["remove", spec, "--yes"], None
        yield state, ["remove", spec, "-y"], None
    # click.confirm: y or yes is yes, n, no or nothing is no, anything else asks again, and the
    # end of the input aborts: `remove` does not catch it.
    answers = ["y\n", "Y\n", "yes\n", "n\n", "no\n", "\n", "  YES \n", "No\n", "", "maybe\n", "maybe\ny\n",
               "maybe\nn\n", "yes please\nmaybe\nyes\n", "\n\n", "y"]
    for answer in answers:
        for config in ["none", "active", "pinned"]:
            yield _state(FULL, config, False), ["remove", "beta.30"], answer
    # Without a build, it removes the whole data directory.
    wipe = _state(FULL, "active", True)
    for answer in answers:
        yield wipe, ["remove"], answer
    for installs, config, repo_cache in itertools.product([FULL, SOME], ["none", "active", "pinned"], [False, True]):
        state = _state(installs, config, repo_cache)
        yield state, ["remove", "--yes"], None
        yield state, ["remove"], "y\n"
        yield state, ["remove"], "n\n"
        yield state, ["remove"], ""
    yield {**_state(SOME, "active", True), "geoip": "downloaded"}, ["remove", "-y"], None
    for cache_dir in ("empty", "missing"):
        state = {**_state([], "none", False), "cache_dir": cache_dir}
        for argv, stdin in ((["remove"], "y\n"), (["remove"], ""), (["remove", "--yes"], None), (["remove", "beta.30"], "y\n")):
            yield state, argv, stdin
    yield _state(["O28"], "active", False), ["remove", "151.0-beta.28", "-y"], None  # the last build of its repo
    yield _state(["L33"], "active", False), ["remove", "156.0.1-beta.33", "-y"], None
    # sync: the host, a spoofed one, and a source that fails.
    for config, installs in itertools.product(["none", "active"], [[], SOME]):
        state = _state(installs, config, False)
        for argv in (["sync"], ["sync", "--spoof-os", "win", "--spoof-arch", "x86_64"], ["sync", "--spoof-os", "auto"],
                     ["sync", "--spoof-os", "lin", "--spoof-arch", "arm64"], ["sync", "--spoof-os", "win", "--spoof-arch", "arm64"]):
            yield state, argv, None
    yield _state([], "none", True), ["sync"], None
    yield {**_state([], "none", False), "github": {**GITHUB, "releases": {"daijro/camoufox": [], "lang315/camoufox": "error"}}}, ["sync"], None
    # fetch: the build it would install.
    versions = [None, "lang315/156.0.1-beta.33", "156.0.1-beta.30", "v156.0.1-beta.30", "official/stable/151.0-beta.28",
                "lang315/prerelease/156.0.1-beta.33", "lang315/160.0-beta.40", "lang315/156.0.1-beta.33-bbbbbbbb",
                "official/152.0-beta.30", "999-beta.1", "a/b/c/d", "nonexistent/1.0-beta.1", "official/153.0-beta.1"]
    for installs, config, pin, version in itertools.product([[], SOME], ["none", "channel", "channel-official", "pinned", "pinned-sha", "pinned-gone"],
                                                           [None, PIN_L33, PIN_GONE], versions):
        yield _state(installs, config, False, pin), ["fetch"] + ([version] if version else []), None
    yield _state([], "none", False, None), ["fetch"], None


def browser_cli_vectors() -> str:
    states, cases = {}, []
    for state, argv, stdin in _cases():
        index = states.setdefault(json.dumps(state, sort_keys=True), len(states))
        cases.append({"state": index, "argv": argv, "stdin": stdin, "want": _run(state, argv, stdin)})
    dump = lambda v: json.dumps(v, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    fixed = {"states": [json.loads(k) for k in states], "installs": {name: list(v) for name, v in INSTALLS.items()}, "configs": CONFIGS, "repo_cache": REPO_CACHE, "github": GITHUB}
    return "{\n" + ",\n".join(f'"{k}":{dump(v)}' for k, v in fixed.items()) + ',\n"cases":[\n' + ",\n".join(dump(c) for c in cases) + "\n]}\n"


def test_goapi_browser_cli_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == browser_cli_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_browser_cli_vectors import browser_cli_vectors; "
        f"print(browser_cli_vectors(), end='')\" > {COPY}"
    )
