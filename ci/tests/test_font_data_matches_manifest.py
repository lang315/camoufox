"""The launchers' font data against what browser/scripts/gen-fonts-json.py writes (#400, #790).

Regenerating needs the 1.13 GB font bundle and BrowserForge, which only the generator uses, so no
test here can regenerate. These checks need only the files: a name the generator cannot report, a
list that is not whole and drawable, or an essential family that is not common to every base means
the files were edited by hand or not regenerated together.
"""

import importlib.util
import json
import re
import sys

import pytest

from ci._util import REPO_ROOT

SCRIPTS = REPO_ROOT / "browser/scripts"
PACKAGE = REPO_ROOT / "python/src/camoufox"
CHAINS = REPO_ROOT / "browser/additions/camoucfg/FontAliasesLinux.hpp"
OSES = ["win", "mac", "lin"]
REGENERATE = "regenerate it: python3 browser/scripts/gen-fonts-json.py, and refresh the goapi copies"


@pytest.fixture(scope="module")
def gen():
    sys.path.insert(0, str(SCRIPTS))  # gen-fonts-json imports its sibling _font_bundle
    try:
        spec = importlib.util.spec_from_file_location("gen_fonts_json", SCRIPTS / "gen-fonts-json.py")
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
    finally:
        sys.path.remove(str(SCRIPTS))
    return mod


@pytest.fixture(scope="module")
def manifest():
    return json.loads((SCRIPTS / "data/font-manifests.json").read_text(encoding="utf-8"))


def load(name):
    return json.loads((PACKAGE / name).read_text(encoding="utf-8"))


LISTS = load("font-lists.json")


@pytest.mark.parametrize("os_key", OSES)
def test_fonts_json_names_only_families_the_generator_can_report(gen, manifest, os_key):
    wanted = gen.manifest_names(manifest, os_key) | set(gen.ALIASES[os_key]) | set(gen.REPORTABLE_EXTRA[os_key])
    wanted |= {name for entry in LISTS[os_key] for name in entry["fonts"]}
    stale = sorted(set(load("fonts.json")[os_key]) - wanted)
    assert not stale, f"fonts.json[{os_key}] names {len(stale)} families nothing reports, e.g. {stale[:3]}; {REGENERATE}"


@pytest.mark.parametrize("os_key", OSES)
def test_every_recorded_list_is_whole_weighted_and_drawable(os_key):
    reportable = set(load("fonts.json")[os_key])
    lists = LISTS[os_key]
    assert sum(entry["p"] for entry in lists) == pytest.approx(1, abs=1e-4)
    assert [entry["p"] for entry in lists] == sorted((entry["p"] for entry in lists), reverse=True)
    assert len({tuple(entry["fonts"]) for entry in lists}) == len(lists)
    for entry in lists:
        assert entry["fonts"] == sorted(set(entry["fonts"]))
        assert set(entry["fonts"]) <= reportable, f"font-lists.json[{os_key}]: {REGENERATE}"


def test_every_linux_list_names_the_release_its_families_show(gen, manifest):
    for entry in LISTS["lin"]:
        assert entry["release"] == gen.ubuntu_release(entry["fonts"], manifest["lin"]["bases"])
    assert not any("release" in entry for os_key in ("win", "mac") for entry in LISTS[os_key])


@pytest.mark.parametrize("generic", ["SansSerif", "Serif", "Monospace"])
def test_every_linux_list_has_a_face_for_each_generic(generic):
    header = CHAINS.read_text(encoding="utf-8")
    chain = set(re.findall(r'"([^"]+)"', re.search(rf"kCamouLinux{generic}Chain\[\] = \{{(.*?)\}}", header).group(1)))
    bare = [entry["p"] for entry in LISTS["lin"] if not chain & {name.lower() for name in entry["fonts"]}]
    assert not bare, f"{len(bare)} Linux lists have no family of the {generic} chain, so its text has no face"


def font_key(name):
    return name.translate({c: c + 32 for c in range(ord("A"), ord("Z") + 1)})


def linux_alias_targets():
    """What fontconfig substitutes for each Linux alias, from the header the browser compiles in."""
    header = re.sub(r"\\u([0-9a-f]{4})", lambda m: chr(int(m[1], 16)), CHAINS.read_text(encoding="utf-8"))
    targets = {array: set(re.findall(r'"([^"]+)"', body))
               for array, body in re.findall(r"(kCamouAliasTargets\d+)\[\] = \{(.*?)\}", header)}
    return {name: targets[array] for name, array in re.findall(r'\{"([^"]+)", (kCamouAliasTargets\d+), ', header)}


@pytest.mark.parametrize("os_key", OSES)
def test_a_list_that_claims_an_alias_claims_a_family_that_draws_it(gen, os_key):
    # The browser asks the list about the alias, then about the family fonts.conf gives for it.
    targets = {font_key(alias): {font_key(target)} for alias, target in gen.ALIASES[os_key].items()}
    if os_key == "lin":
        header = linux_alias_targets()
        assert set(targets) <= set(header)
        assert all(targets[alias] <= header[alias] for alias in targets)
        targets = header
    for entry in LISTS[os_key]:
        fonts = {font_key(name) for name in entry["fonts"]}
        undrawn = [alias for alias in targets if alias in fonts and not targets[alias] & fonts]
        assert not undrawn, f"{os_key} list p={entry['p']}: {undrawn}"


def test_an_alias_answered_without_a_list_is_in_no_list_and_has_a_listed_family():
    # The generics a page quotes are answered too, and are families of no machine.
    generics = {"cursive", "mono", "monospace", "sans", "sans serif", "sans-serif", "serif"}
    marked = set(re.findall(r'\{"([^"]+)", kCamouAliasTargets\d+, true\}', CHAINS.read_text(encoding="utf-8")))
    assert generics < marked and "itc bookman" in marked
    claimed = {font_key(n) for os_key in OSES for n in load("fonts.json")[os_key]}
    claimed |= {font_key(n) for lists in LISTS.values() for entry in lists for n in entry["fonts"]}
    assert not marked & claimed, f"a font list answers for {sorted(marked & claimed)}"
    linux = {font_key(n) for entry in LISTS["lin"] for n in entry["fonts"]}
    targets = linux_alias_targets()
    assert not [name for name in marked if not targets[name] & linux]


@pytest.mark.parametrize("os_key", OSES)
def test_the_essential_fonts_are_common_to_every_base_or_an_alias_of_such_a_family(gen, manifest, os_key):
    bases = [set(b["fonts"]) for b in manifest[os_key]["bases"].values() if b["fonts"] and not b.get("deferred")]
    common = set.intersection(*bases)
    allowed = common | {name for name, target in gen.ALIASES[os_key].items() if target in common}
    essential = set(load("essential-fonts.json")[os_key])
    extra = sorted(essential - allowed)
    assert not extra, f"essential-fonts.json[{os_key}] holds {len(extra)} other families, e.g. {extra[:3]}; {REGENERATE}"
    assert essential <= set(load("fonts.json")[os_key]), f"essential-fonts.json[{os_key}] names a family fonts.json does not"
