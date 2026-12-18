"""pythonlib finds the browser goapi installs (#595).

goapi's fetch writes into the cache the Python launcher reads
(multiversion.py's browsers/<repo>/<version>-<build>-<sha8>/ and its flag
file), so a browser either fetched is the one the other launches. Here goapi
installs a fake build into a scratch HOME, and pythonlib's own lookup, which
camoufox_path() calls before it would download, must return that build and
leave the cache alone, config.json included: goapi has already written the
active_version Python's own install writes. The build is newer than the floor the installed
Playwright sets (pkgman.effective_version_min), which goapi does not port.
"""

import json
import os
import subprocess
import sys

from ci._util import REPO_ROOT

PYTHON_LOOKUP = """
import json
import os
from camoufox.multiversion import get_active_path, list_installed, load_config, remove_incompatible_data
from camoufox.pkgman import INSTALL_DIR, camoufox_path, installed_verstr, launch_path

# remove_incompatible_data() deletes INSTALL_DIR when the flag is missing.
assert str(INSTALL_DIR).startswith(os.environ["HOME"]), INSTALL_DIR
remove_incompatible_data()
print(json.dumps({
    "launch": launch_path(camoufox_path(download_if_missing=False)),
    "verstr": installed_verstr(),
    "installed": [i.relative_path for i in list_installed()],
    "config": load_config(),
}))
"""


def test_pythonlib_finds_the_build_goapi_installed(tmp_path):
    home = tmp_path / "home"
    home.mkdir()
    goapi = subprocess.run(
        ["go", "test", "-count=1", "-v", "-run", "^TestEnsureForPython$", "./pkg/browser/"],
        cwd=REPO_ROOT / "goapi", env={**os.environ, "CAMOUFOX_LAYOUT_HOME": str(home)},
        capture_output=True, text=True,
    )
    out = goapi.stdout + goapi.stderr
    assert "--- PASS: TestEnsureForPython" in out, f"goapi did not install a build:\n{out}"
    exe = next(line.split("EXECUTABLE=", 1)[1].strip() for line in out.splitlines() if "EXECUTABLE=" in line)

    env = {k: v for k, v in os.environ.items() if k not in ("XDG_CACHE_HOME", "LOCALAPPDATA")}
    env.update(HOME=str(home), USERPROFILE=str(home))
    py = subprocess.run([sys.executable, "-I", "-c", PYTHON_LOOKUP], cwd=tmp_path, env=env,
                        capture_output=True, text=True)
    assert py.returncode == 0, py.stdout + py.stderr
    found = json.loads(py.stdout.strip().splitlines()[-1])
    assert os.path.realpath(found["launch"]) == os.path.realpath(exe)
    assert found["verstr"] == "156.0.1-beta.33"
    assert len(found["installed"]) == 1 and found["installed"][0].startswith("browsers/lang315/156.0.1-beta.33-")
    # goapi records the install as active_version, as install_versioned does.
    assert found["config"] == {"active_version": found["installed"][0]}
