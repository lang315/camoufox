"""pythonlib reads what goapi's `camoufox` commands write (#594).

goapi's `fetch`, `set` and `remove` write config.json and repo_cache.json into
the cache the Python launcher reads. Here goapi runs them against a fake
GitHub in a scratch HOME, one step at a time, and after each step pythonlib's own
`get_active_path`, `load_config`, `list_installed`, `active` and `list all` read
the cache back. The other direction, Python's files read by goapi, is
test_goapi_browser_active_vectors.py and test_goapi_browser_cli_vectors.py.
"""

import json
import os
import subprocess
import sys

from ci._util import REPO_ROOT

# The browser a library release pairs with, for the steps that run as one.
PIN = {"tag": "v156.0.1-beta.33", "repo": "lang315/camoufox", "repo_name": "lang315", "version": "156.0.1", "build": "beta.33"}

PYTHON_READS = """
import json
import os
from pathlib import Path

from click.testing import CliRunner

from camoufox import browser_pin
from camoufox.__main__ import cli
from camoufox.multiversion import (get_active_path, list_installed, load_config, load_repo_cache,
                                   remove_incompatible_data)
from camoufox.pkgman import INSTALL_DIR

# remove_incompatible_data() deletes INSTALL_DIR when the flag is missing.
assert str(INSTALL_DIR).startswith(os.environ["HOME"]), INSTALL_DIR
browser_pin.PIN_FILE = Path(os.environ["LAYOUT_PIN_FILE"])
remove_incompatible_data()
runner = CliRunner()
active_path = get_active_path()
print(json.dumps({
    "active_path": active_path.relative_to(INSTALL_DIR).as_posix() if active_path else None,
    "config": load_config(),
    "installed": [[v.channel_path, v.is_active] for v in list_installed()],
    "synced": {repo["name"]: [f"{v['version']}-{v['build']}" for v in repo["versions"]] for repo in load_repo_cache()["repos"]},
    "active": runner.invoke(cli, ["active"]).output,
    "list_all": runner.invoke(cli, ["list", "all"]).output,
}))
"""

BUILD = "lang315/stable/156.0.1-beta.33"
FOLDER = "browsers/lang315/156.0.1-beta.33-"


def _goapi(home, commands, pinned):
    env = {**os.environ, "CAMOUFOX_LAYOUT_HOME": str(home), "CAMOUFOX_LAYOUT_COMMANDS": json.dumps(commands)}
    env.pop("CAMOUFOX_LAYOUT_PIN", None)
    if pinned:
        env["CAMOUFOX_LAYOUT_PIN"] = "1"
    goapi = subprocess.run(
        ["go", "test", "-count=1", "-v", "-run", "^TestCommandsForPython$", "./cmd/camoufox/"],
        cwd=REPO_ROOT / "goapi", env=env, capture_output=True, text=True,
    )
    out = goapi.stdout + goapi.stderr
    assert "--- PASS: TestCommandsForPython" in out, f"goapi's {commands} failed:\n{out}"


def _pythonlib(tmp_path, home, pinned):
    pin_file = tmp_path / "browser-pin.json"
    pin_file.write_text(json.dumps(PIN if pinned else {}))
    env = {k: v for k, v in os.environ.items() if k not in ("XDG_CACHE_HOME", "LOCALAPPDATA")}
    env.update(HOME=str(home), USERPROFILE=str(home), LAYOUT_PIN_FILE=str(pin_file))
    py = subprocess.run([sys.executable, "-I", "-c", PYTHON_READS], cwd=tmp_path, env=env,
                        capture_output=True, text=True)
    assert py.returncode == 0, py.stdout + py.stderr
    return json.loads(py.stdout.strip().splitlines()[-1])


def test_pythonlib_reads_what_goapi_wrote(tmp_path):
    home = tmp_path / "home"
    home.mkdir()

    # fetch installs the build and makes it active; set pins it.
    _goapi(home, [["fetch"], ["set", BUILD]], pinned=False)
    found = _pythonlib(tmp_path, home, pinned=False)
    path = found["active_path"]
    assert path.startswith(FOLDER)
    sha8 = path.rsplit("-", 1)[1]
    assert found["config"] == {"channel": "lang315/stable", "pinned": "156.0.1-beta.33", "active_version": path}
    assert found["installed"] == [[BUILD, True]]
    assert found["synced"]["lang315"] == ["156.0.1-beta.33"]
    assert found["active"] == f"{BUILD} ({sha8})\n"
    assert "lang315/\n    └── v156.0.1-beta.33 (stable) (installed, active)\n" in found["list_all"]

    # set <channel> follows the channel and forgets the pin.
    _goapi(home, [["set", "lang315/stable"]], pinned=False)
    found = _pythonlib(tmp_path, home, pinned=False)
    assert found["config"] == {"channel": "lang315/stable", "active_version": path}
    assert found["active_path"] == path
    assert found["active"] == f"{BUILD} ({sha8})\n"

    # set --release forgets every choice: the library's own build is the one in use.
    _goapi(home, [["set", "--release"]], pinned=True)
    found = _pythonlib(tmp_path, home, pinned=True)
    assert found["active_path"] == path
    assert found["installed"] == [[BUILD, True]]
    assert found["active"] == f"{BUILD} ({sha8}) (paired with this release)\n"
    assert "channel" not in found["config"] and "pinned" not in found["config"]

    # remove --yes takes the build away, and Python finds no install.
    _goapi(home, [["remove", "--yes", "beta.33"]], pinned=True)
    found = _pythonlib(tmp_path, home, pinned=True)
    assert found["active_path"] is None
    assert found["installed"] == []
    assert found["config"].get("active_version") is None
