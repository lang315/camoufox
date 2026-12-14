"""ci/dist_digest.py: a short browser artifact fails where it is downloaded (#712).

actions/download-artifact@v4 reported success for a download that had stopped
half way, and the job failed later in zstd. The digest the producing job records
travels in the artifact, and every job that downloads it checks it first.
"""

import hashlib
import subprocess
import sys

import pytest
import yaml

from ci._util import REPO_ROOT

SCRIPT = REPO_ROOT / "ci" / "dist_digest.py"
DIST = "camoufox-dist.tar.zst"
SIDECAR = DIST + ".sha256"
BLOB = b"browser" * 1000
DIGEST = hashlib.sha256(BLOB).hexdigest()


def _run(cwd, command):
    return subprocess.run([sys.executable, str(SCRIPT), command], cwd=cwd, capture_output=True, text=True)


def _recorded(tmp_path):
    (tmp_path / DIST).write_bytes(BLOB)
    assert _run(tmp_path, "record").returncode == 0
    return tmp_path


def test_a_whole_download_passes(tmp_path):
    proc = _run(_recorded(tmp_path), "check")
    assert proc.returncode == 0, proc.stdout
    assert DIGEST in proc.stdout and str(len(BLOB)) in proc.stdout


def test_a_short_download_fails_with_both_digests_and_the_size(tmp_path):
    (_recorded(tmp_path) / DIST).write_bytes(BLOB[:3000])
    proc = _run(tmp_path, "check")
    assert proc.returncode == 1
    assert "::error::" in proc.stdout and "3000 bytes" in proc.stdout
    assert DIGEST in proc.stdout and hashlib.sha256(BLOB[:3000]).hexdigest() in proc.stdout


def test_a_download_that_stopped_before_the_digest_fails(tmp_path):
    (_recorded(tmp_path) / SIDECAR).unlink()
    proc = _run(tmp_path, "check")
    assert proc.returncode == 1
    assert "::error::" in proc.stdout and f"{len(BLOB)} bytes" in proc.stdout


def test_a_download_that_stopped_before_the_browser_fails(tmp_path):
    (_recorded(tmp_path) / DIST).unlink()
    proc = _run(tmp_path, "check")
    assert proc.returncode == 1
    assert "::error::" in proc.stdout and "0 bytes" in proc.stdout


def _step_lists():
    """Every list of steps in the workflows and composite actions, by where it is."""
    github = REPO_ROOT / ".github"
    for path in [*github.glob("workflows/*.yml"), *github.glob("actions/*/action.yml")]:
        data = yaml.safe_load(path.read_text(encoding="utf-8"))
        jobs = data.get("jobs") or {"": data.get("runs", {})}
        for name, job in jobs.items():
            yield f"{path.name}:{name}", job.get("steps", [])


def _artifact_steps(action):
    for where, steps in _step_lists():
        for i, step in enumerate(steps):
            if f"actions/{action}@" in step.get("uses", "") and step.get("with", {}).get("name") == "camoufox-dist":
                yield where, steps, i


def test_every_download_of_the_browser_is_checked_at_once():
    found = []
    for where, steps, i in _artifact_steps("download-artifact"):
        found.append(where)
        assert "ci/dist_digest.py check" in steps[i + 1].get("run", ""), where
    assert sorted(found) == ["action.yml:", "tests.yml:carry-browser"]


def test_every_upload_of_the_browser_carries_its_digest():
    found = []
    for where, steps, i in _artifact_steps("upload-artifact"):
        found.append(where)
        assert steps[i]["with"]["path"].split() == [DIST, SIDECAR], where
        if where != "tests.yml:carry-browser":
            assert "ci/dist_digest.py record" in steps[i - 1].get("run", ""), where
    assert sorted(found) == ["tests.yml:build", "tests.yml:carry-browser", "tests.yml:fetch-browser"]


def test_a_carried_run_relays_the_digest_and_never_records_its_own():
    """Recording here would bless a short download and cache it for main."""
    steps = dict(_step_lists())["tests.yml:carry-browser"]
    assert not any("dist_digest.py record" in s.get("run", "") for s in steps)
    uses = [s.get("uses", "") + s.get("run", "") for s in steps]
    check = next(i for i, u in enumerate(uses) if "dist_digest.py check" in u)
    assert all(i > check for i, u in enumerate(uses) if "cache/save" in u or "upload-artifact" in u)
    assert any("actions/checkout@" in u for u in uses[:check])


@pytest.mark.parametrize("command", ["check", "record"])
def test_nothing_on_disk_fails(tmp_path, command):
    """Two missing files are not two equal digests."""
    proc = _run(tmp_path, command)
    assert proc.returncode == 1
    assert "::error::" in proc.stdout
    assert not (tmp_path / SIDECAR).exists()
