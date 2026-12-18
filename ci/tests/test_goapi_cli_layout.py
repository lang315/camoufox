"""pythonlib reads what goapi's `camoufox` commands write (#594).

goapi's `fetch`, `sync` and `set` write config.json and repo_cache.json into
the cache the Python launcher reads. Here goapi runs them against a fake
GitHub in a scratch HOME, and pythonlib's own `get_active_path`, its loaders
and its `active` and `list all` commands must read the same choice back. The
other direction, Python's files read by goapi, is
test_goapi_browser_active_vectors.py and test_goapi_browser_cli_vectors.py.
"""

import json
import os
import subprocess
import sys

from ci._util import REPO_ROOT

PYTHON_READS = """
import json
import os

from click.testing import CliRunner

from camoufox.__main__ import cli
from camoufox.multiversion import get_active_path, load_config, load_repo_cache, remove_incompatible_data
from camoufox.pkgman import INSTALL_DIR

# remove_incompatible_data() deletes INSTALL_DIR when the flag is missing.
assert str(INSTALL_DIR).startswith(os.environ["HOME"]), INSTALL_DIR
remove_incompatible_data()
runner = CliRunner()
print(json.dumps({
    "active_path": get_active_path().relative_to(INSTALL_DIR).as_posix(),
    "config": load_config(),
    "synced": {repo["name"]: [f"{v['version']}-{v['build']}" for v in repo["versions"]] for repo in load_repo_cache()["repos"]},
    "active": runner.invoke(cli, ["active"]).output,
    "list_all": runner.invoke(cli, ["list", "all"]).output,
}))
"""


def test_pythonlib_reads_what_goapi_wrote(tmp_path):
    home = tmp_path / "home"
    home.mkdir()
    goapi = subprocess.run(
        ["go", "test", "-count=1", "-v", "-run", "^TestCommandsForPython$", "./cmd/camoufox/"],
        cwd=REPO_ROOT / "goapi", env={**os.environ, "CAMOUFOX_LAYOUT_HOME": str(home)},
        capture_output=True, text=True,
    )
    out = goapi.stdout + goapi.stderr
    assert "--- PASS: TestCommandsForPython" in out, f"goapi's commands failed:\n{out}"

    env = {k: v for k, v in os.environ.items() if k not in ("XDG_CACHE_HOME", "LOCALAPPDATA")}
    env.update(HOME=str(home), USERPROFILE=str(home))
    py = subprocess.run([sys.executable, "-I", "-c", PYTHON_READS], cwd=tmp_path, env=env,
                        capture_output=True, text=True)
    assert py.returncode == 0, py.stdout + py.stderr
    found = json.loads(py.stdout.strip().splitlines()[-1])

    assert found["active_path"].startswith("browsers/lang315/156.0.1-beta.33-")
    sha8 = found["active_path"].rsplit("-", 1)[1]
    assert found["config"] == {"channel": "lang315/stable", "pinned": "156.0.1-beta.33",
                               "active_version": found["active_path"]}
    assert found["synced"]["lang315"] == ["156.0.1-beta.33"]
    assert found["active"] == f"lang315/stable/156.0.1-beta.33 ({sha8})\n"
    assert "lang315/\n    └── v156.0.1-beta.33 (stable) (installed, active)\n" in found["list_all"]
