"""stock-gpu-parity.probe says how a browser that never reported ended (#384).

Each test runs `probe` against a stand-in for the browser that exits or hangs.
"""

import importlib.util
import sys
import tempfile
from pathlib import Path

import pytest

SCRIPT = Path(__file__).resolve().parents[2] / "browser/tests/playwright/patches/stock-gpu-parity.py"


@pytest.fixture(scope="module")
def guard():
    sys.path.insert(0, str(SCRIPT.parent))
    spec = importlib.util.spec_from_file_location("stock_gpu_parity", SCRIPT)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


@pytest.mark.parametrize("body, ending", [
    ("print('crashed: boom', flush=True); sys.exit(3)", "exit status 3, page never requested"),
    ("print('crashed: boom', flush=True); time.sleep(60)", "still running, page never requested"),
    ("urllib.request.urlopen(sys.argv[-1]); print('crashed: boom', flush=True); time.sleep(60)",
     "still running, page requested"),
])
def test_a_browser_that_never_reports_shows_how_it_ended_and_its_output(
        guard, tmp_path, monkeypatch, capsys, body, ending):
    monkeypatch.setattr(tempfile, "tempdir", str(tmp_path))
    browser = tmp_path / "fake-firefox"
    browser.write_text(f"#!{sys.executable}\nimport sys, time, urllib.request\n{body}\n")
    browser.chmod(0o755)
    with pytest.raises(SystemExit, match=rf"did not report within 5s \({ending}\)"):
        guard.probe(browser, {}, timeout=5)
    assert "crashed: boom" in capsys.readouterr().out
    assert list(tmp_path.iterdir()) == [browser]
