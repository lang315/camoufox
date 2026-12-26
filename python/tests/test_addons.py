"""
Tests for camoufox.addons: uBlock Origin is the browser's bundled copy, on request.

Each browser release carries uBlock Origin under addons/UBO/ beside its binary
(Contents/Resources/addons/UBO/ in a macOS app bundle), put there by
browser/scripts/fetch-ubo.py when it is packaged. A launch with ublock=True loads
that copy, so the uBO a user runs is the one the release was tested with.

Run with:
    cd python && python -m pytest tests/test_addons.py -v
"""

import warnings
from pathlib import Path

import orjson
import pytest

from camoufox import utils
from camoufox.addons import DefaultAddons, add_default_addons, get_addon_path


def _build(root: Path, *, mac: bool = False, bundled: bool = True) -> Path:
    """A build's executable, with uBO bundled where packaging puts it."""
    if mac:
        binary = root / "Camoufox.app" / "Contents" / "MacOS" / "camoufox"
        files = root / "Camoufox.app" / "Contents" / "Resources"
    else:
        binary, files = root / "camoufox-bin", root
    binary.parent.mkdir(parents=True, exist_ok=True)
    binary.write_text("")
    if bundled:
        (files / "addons" / "UBO").mkdir(parents=True)
        (files / "addons" / "UBO" / "manifest.json").write_text("{}")
    return binary


def test_the_bundled_addon_beside_the_binary_is_loaded(tmp_path):
    binary = _build(tmp_path)
    out = []
    with warnings.catch_warnings():
        warnings.simplefilter("error")
        add_default_addons(out, None, binary)
    assert out == [str(tmp_path / "addons" / "UBO")]


def test_a_mac_app_bundle_keeps_it_in_resources(tmp_path):
    binary = _build(tmp_path, mac=True)
    expected = tmp_path / "Camoufox.app" / "Contents" / "Resources" / "addons" / "UBO"
    assert get_addon_path("UBO", binary) == str(expected)
    out = []
    add_default_addons(out, None, binary)
    assert out == [str(expected)]


def test_an_excluded_addon_is_left_out_without_a_warning(tmp_path):
    binary = _build(tmp_path, bundled=False)
    out = []
    with warnings.catch_warnings():
        warnings.simplefilter("error")
        add_default_addons(out, [DefaultAddons.UBO], binary)
    assert out == []


def test_a_build_without_the_addon_launches_without_it_and_says_so(tmp_path):
    """An older release or an unpackaged build: not an error, but not silent."""
    binary = _build(tmp_path, bundled=False)
    out = []
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        add_default_addons(out, None, binary)
    assert out == []
    assert len(caught) == 1
    message = str(caught[0].message)
    assert str(tmp_path / "addons" / "UBO") in message
    assert "ublock=True" in message


def test_a_partial_directory_does_not_count(tmp_path):
    """An interrupted staging leaves no manifest.json; that is not an addon."""
    binary = _build(tmp_path, bundled=False)
    (tmp_path / "addons" / "UBO").mkdir(parents=True)
    out = []
    with warnings.catch_warnings(record=True):
        warnings.simplefilter("always")
        add_default_addons(out, None, binary)
    assert out == []


def _launched_addons(monkeypatch, binary, **kwargs):
    """The addons a launch of this build tells the browser to load."""
    monkeypatch.setattr(utils, "launch_path", lambda *_a, **_k: str(binary))
    env = utils.launch_options(os="linux", headless=True, i_know_what_im_doing=True, **kwargs)["env"]
    config = orjson.loads("".join(env[f"CAMOU_CONFIG_{i}"] for i in range(1, 99) if f"CAMOU_CONFIG_{i}" in env))
    return config.get("addons", [])


@pytest.mark.parametrize("bundled", [True, False])
def test_a_launch_has_no_ublock_unless_asked(tmp_path, monkeypatch, bundled):
    """#856: stock Firefox has no ad blocker, and a page can see one."""
    with warnings.catch_warnings():
        warnings.filterwarnings("error", message=".*UBO addon")
        assert _launched_addons(monkeypatch, _build(tmp_path, bundled=bundled)) == []


def test_ublock_loads_the_bundled_copy_after_the_callers_addons(tmp_path, monkeypatch):
    custom = tmp_path / "custom"
    custom.mkdir()
    (custom / "manifest.json").write_text("{}")
    binary = _build(tmp_path)
    assert _launched_addons(monkeypatch, binary, addons=[str(custom)], ublock=True) == [
        str(custom), str(tmp_path / "addons" / "UBO")]


@pytest.mark.parametrize("excluded", [[DefaultAddons.UBO], ["UBO"]])
def test_a_launch_leaves_out_an_addon_named_by_member_or_string(tmp_path, monkeypatch, excluded):
    """#793: the string was ignored, so uBlock Origin was installed anyway."""
    assert _launched_addons(monkeypatch, _build(tmp_path), ublock=True, exclude_addons=excluded) == []


def test_an_addon_name_the_launcher_does_not_know_fails(tmp_path):
    with pytest.raises(ValueError, match="ubo"):
        add_default_addons([], ["ubo"], _build(tmp_path))
