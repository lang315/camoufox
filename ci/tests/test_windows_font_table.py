"""The Windows font tables in browser/scripts/data/ describe the pinned font bundle (#345, #831).

A Windows browser that finds another bundle reads every font file in every
process, so a table left behind by a bundle update must fail here and in
packaging, not only cost time. verify-fonts.py compares it with the real fonts.
"""

import base64
import importlib.util
import struct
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


def test_the_names_cover_every_face_and_each_row_is_a_name_table():
    rows = [row.split("\t") for row in package.FONT_NAMES.read_text(encoding="utf-8").splitlines()[1:]]
    faces = {tuple(row[1:4]): row[4:] for row in rows if row[0] == "face"}
    assert {key: values[:3] for key, values in faces.items()} == {
        (row[1].lower(), row[2], row[3]): row[4:7] for row in ROWS if row[0] == "face"}
    assert all(name for *_, name in faces.values())
    names = [row[1:] for row in rows if row[0] == "names"]
    assert {(file, index) for file, index, _ in names} == {(file, index) for file, index, _ in faces}
    assert len(names) + sum(row[0] == "face" for row in rows) == len(rows)
    for name, index, text in names:
        data = base64.b64decode(text, validate=True)
        _, count, strings = struct.unpack(">3H", data[:6])
        assert count and strings == 6 + 12 * count, (name, index)
        records = [struct.unpack(">6H", data[at:at + 12]) for at in range(6, strings, 12)]
        assert {record[3] for record in records} <= {1, 4, 6, 16}, (name, index)
        assert max(strings + record[5] + record[4] for record in records) == len(data), (name, index)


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
    problems = package.font_table_problems(SIZES)
    assert len(problems) == 2 and all("not format 1 for the font bundle 0" in problem for problem in problems)
    assert package.FONT_NAMES.name in problems[1]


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
