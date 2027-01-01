"""#186: which font directories the runtime fontconfig scans for an identity's OS."""

import json
import os
import re
import sys
from pathlib import Path

import pytest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))
from camoufox import utils  # noqa: E402

READ_BY = {"lin": ["L", "LW"], "mac": ["M"], "win": ["W", "LW"]}


@pytest.fixture
def bundle(tmp_path, monkeypatch):
    monkeypatch.setattr(utils, "INSTALL_DIR", tmp_path / "cache")
    conf = tmp_path / "fontconfig"
    conf.mkdir()
    (conf / "fonts.conf").write_text('<fontconfig><dir prefix="cwd">fonts</dir></fontconfig>')
    fonts = tmp_path / "bin" / "fonts"
    for d in ("L", "LW", "M", "W"):
        (fonts / d).mkdir(parents=True)
    return conf, tmp_path / "bin" / "camoufox-bin", fonts


def scanned(runtime_conf):
    return [Path(line.split("<dir>")[1].split("</dir>")[0]).name
            for line in Path(runtime_conf).read_text().splitlines() if "<dir>" in line]


def test_groups_json_picks_the_os_groups(bundle):
    conf, binary, fonts = bundle
    (fonts / "groups.json").write_text(json.dumps({"readBy": READ_BY}))
    assert scanned(utils._generate_fontconfig(str(conf), binary, "windows")) == ["W", "LW"]


def test_a_corrupt_groups_json_fails_instead_of_scanning_every_os(bundle):
    conf, binary, fonts = bundle
    (fonts / "groups.json").write_text("{not json")
    with pytest.raises(ValueError):
        utils._generate_fontconfig(str(conf), binary, "windows")


def test_a_missing_groups_json_keeps_the_legacy_per_os_layout(bundle):
    conf, binary, fonts = bundle
    (fonts / "windows").mkdir()
    assert scanned(utils._generate_fontconfig(str(conf), binary, "windows")) == ["windows"]


def test_no_groups_json_and_no_per_os_directory_fails_instead_of_naming_the_parent(bundle):
    conf, binary, fonts = bundle
    with pytest.raises(FileNotFoundError):
        utils._generate_fontconfig(str(conf), binary, "windows")


def test_a_groups_json_whose_directories_are_missing_fails_instead_of_naming_the_parent(bundle):
    conf, binary, fonts = bundle
    (fonts / "groups.json").write_text(json.dumps({"readBy": {"win": ["MW", "LMW"]}}))
    with pytest.raises(FileNotFoundError):
        utils._generate_fontconfig(str(conf), binary, "windows")


@pytest.mark.parametrize("os_dir", ["linux", "macos", "windows"])
def test_each_os_has_a_font_cache_of_its_own(bundle, os_dir):
    """#914: fontconfig keys its cache by font directory, and the shipped confs name one cache."""
    _, binary, fonts = bundle
    (fonts / os_dir).mkdir()
    shipped = Path(__file__).resolve().parents[2] / "browser" / "bundle" / "fontconfig" / os_dir
    conf = Path(utils._generate_fontconfig(str(shipped), binary, os_dir)).read_text(encoding="utf-8")
    assert re.findall("<cachedir.*</cachedir>", conf) == [f'<cachedir prefix="xdg">fontconfig/{os_dir}</cachedir>']
