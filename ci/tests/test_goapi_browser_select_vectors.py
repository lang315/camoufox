"""goapi picks the browser release to download as pkgman.get_asset does (#595).

`pkg/browser.Select` ports CamoufoxFetcher.get_asset: which repos.yml entry is
the default, which asset of which release matches the platform, the entry's
version range and the pinned build. The cases run through pythonlib and are
committed as vectors that goapi's own test replays.

Each case is a repos.yml (one of `yamls`), an entry of it, a platform, the
releases each of the entry's repositories lists (or an error), and a pin. What
Python returns is the repository, the asset and its parsed version; what it
raises is a MissingRelease, or the listing's own error.

The interface check is not ported (pkgman.release_interface): no fixture
release carries a manifest.json, so every one is interface 1, which Python
accepts without asking the network.
"""

import itertools
import json

from ci._util import REPO_ROOT

COPY = "goapi/testdata/browser-select-vectors.json"

# A library version newer than every range repos.yml names, which makes
# pkgman take the entry for the newest range: what goapi does without a library version.
LIBRARY = "999.0.0"

PLATFORMS = [("mac", "x86_64"), ("mac", "arm64"), ("win", "x86_64"), ("win", "i686"),
             ("lin", "x86_64"), ("lin", "arm64"), ("lin", "i686")]

CUSTOM_YAML = """\
default:
  browser: second
browsers:
  - repo: one/camoufox, two/camoufox
    name: First
    pattern: "{name}-{version}-{build}-{os}.{arch}.zip"
    versions:
      - python_library:
          min: "0.5.0"
          max: "1"
        browser:
          stable:
            min: "beta.19"
            max: "1"
          prerelease:
            min: "alpha.5"
            max: "beta.30"
      - python_library:
          min: "1.0.0"
          max: "2"
        browser:
          stable:
            min: "beta.25"
            max: "1"
  - repo:
      - three/camoufox
      - four/camoufox
    name: Second
    pattern: "{name}-{version}-{build}-{os}.{arch}.zip"
    versions:
      - python_library:
          min: "0.5.0"
          max: "1"
        browser:
          min: "beta.20"
          max: "beta.30"
  - repo: five/camoufox
    name: Third
    pattern: "{name}_{version}_{build}_{os}_{arch}.zip"
"""


def _asset(name, digest=True, n=0):
    asset = {"id": 1000 + n, "name": name, "size": 100 + n, "created_at": f"2026-01-{n % 28 + 1:02d}T00:00:00Z",
             "updated_at": f"2026-02-{n % 28 + 1:02d}T00:00:00Z",
             "browser_download_url": f"https://example.invalid/dl/{name}"}
    if digest:
        asset["digest"] = "sha256:" + f"{n:02x}" * 32
    return asset


def _release(tag, assets, prerelease=False):
    return {"tag_name": tag, "prerelease": prerelease, "assets": assets}


def _names(os_name, arch, builds, sep="-"):
    return [f"camoufox{sep}{v}{sep}{b}{sep}{os_name}.{arch}.zip" if sep == "-"
            else f"camoufox{sep}{v}{sep}{b}{sep}{os_name}{sep}{arch}.zip" for v, b in builds]


def _release_sets(os_name, arch):
    """The releases a repository lists, in the order GitHub returns them (newest first)."""
    sets = {}
    sets["stable-newest-first"] = [
        _release("v150.0.2-beta.25", [_asset(n, n=i) for i, n in enumerate(_names(os_name, arch, [("150.0.2", "beta.25")]))]
                 + [_asset("camoufox-150.0.2-beta.25-other.platform.zip", n=50)]),
        _release("v150.0.1-beta.22", [_asset(n, n=10 + i) for i, n in enumerate(_names(os_name, arch, [("150.0.1", "beta.22")]))]),
    ]
    sets["alpha-and-prerelease"] = [
        _release("v152.0-beta.31", [_asset(n, n=20) for n in _names(os_name, arch, [("152.0", "beta.31")])], prerelease=True),
        _release("v151.0-beta.28", [_asset(n, n=21) for n in _names(os_name, arch, [("151.0", "beta.28")])]),
        _release("v140.0-alpha.3", [_asset(n, n=22) for n in _names(os_name, arch, [("140.0", "alpha.3")])]),
    ]
    sets["below-and-above-range"] = [
        _release("v2.0-2.0", [_asset(n, n=30) for n in _names(os_name, arch, [("200.0", "2.0")])]),
        _release("v100.0-beta.9", [_asset(n, n=31) for n in _names(os_name, arch, [("100.0", "beta.9")])]),
        _release("v150.0-beta.21", [_asset(n, n=32) for n in _names(os_name, arch, [("150.0", "beta.21")])]),
    ]
    sets["no-digest-and-trailing-name"] = [
        _release("v150.0.2-beta.25", [
            _asset(_names(os_name, arch, [("150.0.2", "beta.25")])[0] + ".sig", n=40),
        ]),
        _release("v150.0.1-beta.22", [_asset(n, digest=False, n=41) for n in _names(os_name, arch, [("150.0.1", "beta.22")])]),
    ]
    sets["underscore-pattern"] = [
        _release("v150.0.2-beta.25", [_asset(n, n=60) for n in _names(os_name, arch, [("150.0.2", "beta.25")], sep="_")]),
    ]
    sets["empty"] = []
    sets["another-os-only"] = [_release("v150.0.2-beta.25", [_asset("camoufox-150.0.2-beta.25-xyz.abc.zip", n=70)])]
    return sets


def _pins(os_name, arch, repo_name):
    return [None,
            {"tag": "v150.0.1-beta.22", "repo": "x/y", "repo_name": repo_name, "version": "150.0.1", "build": "beta.22"},
            {"tag": "v152.0-beta.31", "repo": "x/y", "repo_name": repo_name.upper(), "version": "152.0", "build": "beta.31"},
            {"tag": "v1-beta.99", "repo": "x/y", "repo_name": repo_name, "version": "1", "build": "beta.99"},
            {"tag": "v150.0.2-beta.25", "repo": "x/y", "repo_name": "somebody-else", "version": "150.0.2", "build": "beta.25"}]


def _python_result(yaml_text, entry, os_name, arch, listings, pin, tmp):
    import yaml as pyyaml
    from camoufox import browser_pin, multiversion, pkgman

    cfg = pkgman.RepoConfig.from_dict(pyyaml.safe_load(yaml_text)["browsers"][entry], LIBRARY)
    fetcher = pkgman.CamoufoxFetcher(repo_config=cfg, selected_version=pkgman.AvailableVersion(
        version=pkgman.Version(build="alpha.1", version="1"), url="", is_prerelease=False))
    fetcher.pattern = cfg.build_pattern(spoof_os=os_name, spoof_arch=arch)
    fetcher.installed_sha256 = None

    def listing(repo):
        got = listings[repo]
        if got == "error":
            raise ConnectionError(repo)
        return got

    fetcher._get_releases = listing
    pinned = browser_pin.BrowserPin(tag=pin["tag"], repo=pin["repo"], repo_name=pin["repo_name"].lower(),
                                    version=pin["version"], build=pin["build"]) if pin else None
    saved = browser_pin.load_pin, multiversion.load_config
    browser_pin.load_pin, multiversion.load_config = (lambda path=None: pinned), (lambda: {})
    try:
        version, url = fetcher.get_asset()
    except pkgman.MissingRelease:
        return {"error": "MissingRelease"}
    except ConnectionError:
        return {"error": "list"}
    finally:
        browser_pin.load_pin, multiversion.load_config = saved
    return {"repo": fetcher.github_repo, "repo_name": cfg.name.lower(), "version": version.version,
            "build": version.build, "url": url, "sha256": fetcher.installed_sha256 or "",
            "prerelease": fetcher.is_prerelease}


def _default_name(yaml_text, tmp):
    from camoufox import pkgman

    (tmp / "repos.yml").write_text(yaml_text, encoding="utf-8")
    saved = pkgman.LOCAL_DATA
    pkgman.LOCAL_DATA = tmp
    try:
        return pkgman.RepoConfig.get_default().name
    finally:
        pkgman.LOCAL_DATA = saved


def browser_select_vectors() -> str:
    import tempfile
    from pathlib import Path

    import yaml as pyyaml

    real = (REPO_ROOT / "python/src/camoufox/repos.yml").read_text(encoding="utf-8")
    yamls = [real, CUSTOM_YAML]
    releases = {}  # "<os>/<arch>/<set>" -> the releases one repository lists
    cases = []
    with tempfile.TemporaryDirectory() as tmp:
        for index, text in enumerate(yamls):
            entries = pyyaml.safe_load(text)["browsers"]
            for entry, (os_name, arch) in itertools.product(range(len(entries)), PLATFORMS):
                config = entries[entry]
                repos = [r.strip() for r in config["repo"].split(",")] if isinstance(config["repo"], str) else config["repo"]
                underscore = "_" in config["pattern"]
                for set_name, listed in _release_sets(os_name, arch).items():
                    if (set_name == "underscore-pattern") != underscore:
                        continue
                    key = f"{os_name}/{arch}/{set_name}"
                    releases[key] = listed
                    # The first repository lists the set; the others list the same, nothing, or fail.
                    # A first repository that fails is tried against the rest.
                    shapes = [({repo: key for repo in repos}, True)]
                    if len(repos) > 1:
                        shapes += [({repos[0]: key, **{r: "error" for r in repos[1:]}}, True),
                                   ({repos[0]: key, **{r: "empty" for r in repos[1:]}}, False),
                                   ({repos[0]: "error", **{r: key for r in repos[1:]}}, False),
                                   ({repos[0]: "error", **{r: "empty" for r in repos[1:]}}, False)]
                    for listings, every_pin in shapes:
                        resolved = {repo: ("error" if v == "error" else [] if v == "empty" else releases[v])
                                    for repo, v in listings.items()}
                        pins = _pins(os_name, arch, config["name"])
                        for pin in pins if every_pin else pins[:2]:
                            cases.append({
                                "yaml": index, "entry": entry, "os": os_name, "arch": arch,
                                "listings": listings, "pin": pin,
                                "want": _python_result(text, entry, os_name, arch, resolved, pin, Path(tmp)),
                            })
        defaults = [{"yaml": i, "name": _default_name(text, Path(tmp))} for i, text in enumerate(yamls)]
    dump = lambda v: json.dumps(v, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    return ("{\n" + f'"yamls":{dump(yamls)},\n"defaults":{dump(defaults)},\n"releases":{dump(releases)},\n"cases":[\n'
            + ",\n".join(dump(c) for c in cases) + "\n]}\n")


def test_goapi_browser_select_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == browser_select_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_browser_select_vectors import browser_select_vectors; "
        f"print(browser_select_vectors(), end='')\" > {COPY}"
    )
