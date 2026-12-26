"""
#864: the launcher reads and writes its text as UTF-8, whatever the locale says.

Windows' code page and a Latin-1 locale are not UTF-8, so the default encoding
is replaced here to show that on every host.
"""

import builtins
import io
import json

import pytest

from camoufox import fingerprints, host_rendering, utils


@pytest.fixture
def latin1_locale(monkeypatch):
    real_open = io.open

    def locale_open(file, mode="r", buffering=-1, encoding=None, *args, **kwargs):
        if "b" not in mode and encoding in (None, "locale"):
            encoding = "latin-1"
        return real_open(file, mode, buffering, encoding, *args, **kwargs)

    monkeypatch.setattr(io, "open", locale_open)
    monkeypatch.setattr(builtins, "open", locale_open)


@pytest.mark.parametrize("ff_version", [None, "150"])
def test_presets_keep_their_non_ascii_names(latin1_locale, monkeypatch, ff_version):
    monkeypatch.setattr(fingerprints, "_PRESETS_CACHE", {})
    stored = fingerprints._select_presets_file(ff_version).read_bytes()
    assert not stored.isascii()

    assert fingerprints.load_presets(ff_version) == json.loads(stored.decode("utf-8"))


def test_the_runtime_fontconfig_keeps_non_ascii_text(latin1_locale, monkeypatch, tmp_path):
    home = tmp_path / "Amélie"
    monkeypatch.setattr(utils, "INSTALL_DIR", home / "cache")
    conf = tmp_path / "fontconfig"
    conf.mkdir()
    (conf / "fonts.conf").write_bytes(
        '<fontconfig><!-- Amélie --><dir prefix="cwd">fonts</dir></fontconfig>'.encode("utf-8")
    )
    (home / "bin" / "fonts" / "windows").mkdir(parents=True)

    written = utils._generate_fontconfig(str(conf), home / "bin" / "camoufox-bin", "windows")

    text = open(written, "rb").read().decode("utf-8")
    assert "<!-- Amélie -->" in text
    assert f"<dir>{home / 'bin' / 'fonts' / 'windows'}</dir>" in text


def test_a_failed_gpu_probe_reports_output_that_is_not_utf8(monkeypatch, tmp_path):
    # The probe's child imports this before it runs, and dies with a byte no UTF-8 text holds.
    (tmp_path / "sitecustomize.py").write_text(
        "import os\nos.write(2, b'no display for Am\\x81lie')\nos._exit(1)\n"
    )
    monkeypatch.setenv("PYTHONPATH", str(tmp_path))

    with pytest.raises(RuntimeError, match="no display for Am"):
        host_rendering.host_gpu("camoufox-not-launched", True, {}, {})
