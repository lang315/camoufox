"""browser/scripts/data/windows-font-table.tsv describes the pinned font bundle (#345).

A Windows browser that finds another bundle reads every font file in every
process, so a table left behind by a bundle update must fail here and in
packaging, not only cost time. verify-fonts.py compares it with the real fonts.
"""

import importlib.util
import sys
import types

import pytest

from ci._util import BROWSER_ROOT

sys.path.insert(0, str(BROWSER_ROOT / "scripts"))
spec = importlib.util.spec_from_file_location("package_script", BROWSER_ROOT / "scripts" / "package.py")
package = importlib.util.module_from_spec(spec)
spec.loader.exec_module(package)

ROWS = [row.split("\t") for row in package.FONT_TABLE.read_text(encoding="utf-8").splitlines()[1:]]
SIZES = {row[1]: int(row[2]) for row in ROWS if row[0] == "file"}


def test_the_table_is_for_the_pinned_bundle_and_every_row_is_whole():
    assert package.font_table_problems(SIZES) == []
    assert {len(row) for row in ROWS if row[0] == "file"} == {3}
    faces = [row for row in ROWS if row[0] == "face"]
    assert faces and {len(row) for row in faces} == {9}
    assert {row[1] for row in faces} <= SIZES.keys()
    assert all(name.isascii() for name in SIZES)


@pytest.mark.parametrize(
    "change, why",
    [
        (lambda sizes, name: sizes.pop(name), "not in the package"),
        (lambda sizes, name: sizes.update({"new.ttf": 1}), "not in the table"),
        (lambda sizes, name: sizes.update({name: sizes[name] + 1}), "of another size"),
    ],
)
def test_fonts_that_differ_from_the_table_are_a_problem(change, why):
    sizes = dict(SIZES)
    change(sizes, next(iter(sizes)))
    (problem,) = package.font_table_problems(sizes)
    assert why in problem


def test_a_new_bundle_pin_is_a_problem(tmp_path, monkeypatch):
    pin = tmp_path / "font-bundle.json"
    pin.write_text('{"sha256": "0"}', encoding="utf-8")
    monkeypatch.setattr(package, "FONT_SPEC", pin)
    (problem,) = package.font_table_problems(SIZES)
    assert "not format 1 for the font bundle 0" in problem


def test_the_release_checks_the_table_before_there_is_a_firefox_tree(tmp_path, monkeypatch):
    """release.yml runs verify-fonts.py before it fetches Firefox, so the bundle's own files are what it compares."""
    group = tmp_path / "fonts" / "LMW"
    group.mkdir(parents=True)
    (group / "TwemojiMozilla.ttf").write_bytes(b"font")
    read_by = '{"win": ["LMW"], "mac": ["LMW"], "lin": ["LMW"]}'
    (tmp_path / "fonts" / "groups.json").write_text(f'{{"groups": ["LMW"], "readBy": {read_by}}}', encoding="utf-8")

    # The launcher package, which only the draw checks after this one need.
    monkeypatch.setitem(sys.modules, "camoufox", types.ModuleType("camoufox"))
    monkeypatch.setitem(sys.modules, "camoufox.fingerprints", types.SimpleNamespace(
        _generate_random_font_subset=None, _load_font_bases=None, _load_font_groups=None))
    monkeypatch.setattr(sys, "path", list(sys.path))
    spec = importlib.util.spec_from_file_location("verify_fonts", BROWSER_ROOT / "scripts" / "verify-fonts.py")
    verify = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(verify)

    class Compared(Exception):
        pass

    def compare(sizes):
        raise Compared(sizes)

    monkeypatch.setattr(verify, "REPO", str(tmp_path))  # no camoufox-*/ in it
    monkeypatch.setattr(verify, "font_table_problems", compare)
    monkeypatch.setattr(sys, "argv", ["verify-fonts.py", "--quick", "--bundle", str(tmp_path)])
    with pytest.raises(Compared) as compared:
        verify.main()
    assert compared.value.args == ({"TwemojiMozilla.ttf": 4},)
    assert verify.failures == []
