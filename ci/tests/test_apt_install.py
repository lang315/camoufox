"""ci/apt_install.py: the one place CI installs runtime packages with apt (#275).

A runner's apt-get update once printed nothing for an hour, under -qq, until the
job's time limit cancelled it. The script bounds each apt command and names the
one that ran out of time.
"""

import os
import re
import subprocess
import sys

from ci import apt_install
from ci._util import REPO_ROOT

SCRIPT = REPO_ROOT / "ci" / "apt_install.py"
WORKFLOWS = REPO_ROOT / ".github"


def _run(tmp_path, update="exit 0", install="exit 0", sources=True):
    """Run the script with a stand-in `sudo` and `apt-get`; return the process and the apt-get calls."""
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    calls = tmp_path / "calls"
    (bin_dir / "sudo").write_text('#!/bin/sh\nexec "$@"\n')
    (bin_dir / "apt-get").write_text(
        f'#!/bin/sh\necho "$*" >> "{calls}"\n'
        f'case "$1" in update) {update};; install) {install};; esac\n'
    )
    for tool in bin_dir.iterdir():
        tool.chmod(0o755)
    listed = tmp_path / "ubuntu.sources"
    if sources:
        listed.write_text("")
    proc = subprocess.run(
        [sys.executable, str(SCRIPT), "xvfb", "zstd"],
        env={**os.environ, "PATH": f"{bin_dir}:{os.environ['PATH']}", "APT_TIMEOUT": "900", "APT_SOURCES": str(listed)},
        capture_output=True,
        text=True,
        timeout=60,
    )
    return proc, calls.read_text().splitlines() if calls.exists() else []


def test_updates_then_installs_the_packages_it_is_given(tmp_path):
    proc, calls = _run(tmp_path)
    assert proc.returncode == 0, proc.stderr
    only = f"-o Dir::Etc::SourceList={tmp_path / 'ubuntu.sources'} -o Dir::Etc::SourceParts=/dev/null"
    assert calls == [f"update {only}", f"install -y --no-install-recommends xvfb zstd {only}"]


def test_a_third_party_source_that_refuses_does_not_fail_the_step(tmp_path):
    """The hosted image lists packages.microsoft.com beside Ubuntu's sources; a
    403 from it failed jobs that install nothing from it (#712). The stand-in's
    update fails unless the other source files are left unread."""
    proc, _ = _run(tmp_path, update='case "$*" in *Dir::Etc::SourceParts=/dev/null*) exit 0;; *) exit 100;; esac')
    assert proc.returncode == 0, proc.stdout


def test_a_host_without_the_ubuntu_sources_fails_and_names_the_file(tmp_path):
    proc, calls = _run(tmp_path, sources=False)
    assert proc.returncode == 1
    assert f"::error::{tmp_path / 'ubuntu.sources'} is missing" in proc.stdout
    assert calls == []


def _stall(monkeypatch, command):
    """Make `command` run out of its budget without any waiting; return the apt-get calls recorded."""
    calls = []

    def run(argv, timeout):
        calls.append((argv[2], timeout))
        if argv[2] == command:
            raise subprocess.TimeoutExpired(argv, timeout)
        return subprocess.CompletedProcess(argv, 0)

    monkeypatch.setattr(apt_install, "LIMIT", 7)
    monkeypatch.setattr(apt_install, "SOURCES", __file__)
    monkeypatch.setattr(apt_install.subprocess, "run", run)
    return calls


# The stall tests do not wait for a real timer. A 1 s budget starts at the spawn
# of `sudo`, so under load the stand-in apt-get could start after it had expired
# and the test failed for a reason that is not the code's (#316).
def test_a_stalled_update_fails_the_step_and_names_the_command(monkeypatch, capsys):
    calls = _stall(monkeypatch, "update")
    assert apt_install.main(["xvfb", "zstd"]) == 124
    assert "::error::apt-get update did not finish in 7s" in capsys.readouterr().out
    assert calls == [("update", 7)], "the install must not run after a stalled update"


def test_a_stalled_install_fails_the_step_and_names_the_command(monkeypatch, capsys):
    calls = _stall(monkeypatch, "install")
    assert apt_install.main(["xvfb", "zstd"]) == 124
    assert "::error::apt-get install did not finish in 7s" in capsys.readouterr().out
    assert calls == [("update", 7), ("install", 7)]


def test_a_failed_install_keeps_its_exit_code(tmp_path):
    proc, _ = _run(tmp_path, install="exit 100")
    assert proc.returncode == 100


def test_no_workflow_hides_the_progress_of_apt_get_update():
    """-qq printed nothing for the hour the step hung, so the log could not say
    which stage stalled. Every update prints its progress."""
    offenders = [
        f"{path.relative_to(REPO_ROOT)}:{n}"
        for path in [*WORKFLOWS.glob("workflows/*.yml"), *WORKFLOWS.glob("actions/*/action.yml")]
        for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1)
        if re.search(r"apt-get update\s+-qq", line)
    ]
    assert not offenders, offenders


def test_drop_third_party_leaves_only_the_ubuntu_sources(tmp_path):
    """`playwright install --with-deps` and `llvm.sh` run their own `apt-get update`
    and take no apt options, so the sources they would read are removed first (#716)."""
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    (bin_dir / "sudo").write_text('#!/bin/sh\nexec "$@"\n')
    (bin_dir / "sudo").chmod(0o755)
    parts = tmp_path / "sources.list.d"
    parts.mkdir()
    for name in ("ubuntu.sources", "microsoft-prod.list", "azure-cli.sources"):
        (parts / name).write_text("")
    proc = subprocess.run(
        [sys.executable, str(SCRIPT), "--drop-third-party"],
        env={**os.environ, "PATH": f"{bin_dir}:{os.environ['PATH']}", "APT_SOURCES": str(parts / "ubuntu.sources")},
        capture_output=True,
        text=True,
        timeout=60,
    )
    assert proc.returncode == 0, proc.stderr
    assert [f.name for f in parts.iterdir()] == ["ubuntu.sources"]


def _run_blocks():
    """Every `run` script of every workflow and composite action, without comments."""
    import yaml

    for path in [*WORKFLOWS.glob("workflows/*.yml"), *WORKFLOWS.glob("actions/*/action.yml")]:
        doc = yaml.safe_load(path.read_text(encoding="utf-8"))
        jobs = [j for j in doc.get("jobs", {}).values()] or [doc.get("runs", {})]
        for job in jobs:
            for step in job.get("steps", []):
                if step.get("run"):
                    yield path.relative_to(REPO_ROOT), "\n".join(
                        line for line in step["run"].splitlines() if not line.lstrip().startswith("#")
                    )


def test_no_step_updates_apt_from_every_source():
    """Each apt update in CI reads Ubuntu's sources alone (plus apt.llvm.org for
    the compiler), so a refusal from a third-party source the image lists cannot
    fail a job (#716). A tool that updates by itself must drop them in its own step."""
    offenders = [
        f"{path}: {script.strip().splitlines()[0]}"
        for path, script in _run_blocks()
        if re.search(r"apt-get update", script)
        or (re.search(r"--with-deps|llvm\.sh", script) and "apt_install.py --drop-third-party" not in script)
    ]
    assert not offenders, offenders
