"""An install unpacks beside its target and never deletes another's (#862)."""

import io
import os
import shutil
import subprocess
import sys
import time
import zipfile
from pathlib import Path

import pytest

from camoufox import multiversion

TARGET = multiversion.BROWSERS_DIR / "example" / "156.0.1-beta.33"
ACTIVE = "browsers/example/156.0.1-beta.33"

# One launcher process. argv: the browser's content, where it fails, where it waits.
CHILD = r"""
import io, sys, zipfile
from camoufox import multiversion

payload, fail, wait = sys.argv[1:4]
replace = len(sys.argv) > 4

def pause():
    print("@paused", flush=True)
    sys.stdin.readline()

class Fetcher:
    github_repo, version, build, verstr = "example/camoufox", "156.0.1", "beta.33", "156.0.1-beta.33"
    url, is_prerelease, _selected_version = "https://example.invalid/x.zip", False, None
    installed_sha256 = "0" * 64 if fail == "digest" else None

    @staticmethod
    def download_file(file, url):
        if wait == "download":
            pause()
        if fail == "download":
            raise OSError("the connection dropped")
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, "w") as z:
            z.writestr("camoufox-bin", payload)
        file.write(b"not a zip" if fail == "unpack" else archive.getvalue())
        file.flush()

if wait == "unpack":
    real = multiversion.unzip
    multiversion.unzip = lambda *a, **k: (real(*a, **k), pause())

multiversion.install_versioned(Fetcher(), replace=replace)
print("@installed", flush=True)
"""


class Launcher:
    def __init__(self, payload, fail="", wait="", replace=False):
        args = [sys.executable, "-c", CHILD, payload, fail, wait] + ["replace"] * replace
        self.process = subprocess.Popen(
            args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True
        )
        self.output = ""
        if wait:
            self._read_to("@paused")

    def _read_to(self, marker):
        for line in self.process.stdout:
            self.output += line
            if marker in line:
                return
        pytest.fail(f"the launcher ended without {marker}:\n{self.output}")

    def finish(self):
        """Let it go on, and return whether it installed."""
        rest, _ = self.process.communicate("\n", timeout=60)
        self.output += rest
        assert (self.process.returncode == 0) == ("@installed" in self.output), self.output
        return self.process.returncode == 0

    def kill(self):
        self.process.kill()
        self.process.communicate()


def install(payload="new", **kwargs):
    assert Launcher(payload, **kwargs).finish()


def files(folder):
    return {p.relative_to(folder).as_posix(): p.read_bytes() for p in folder.rglob("*") if p.is_file()}


def assert_only_install(payload):
    assert files(TARGET)["camoufox-bin"] == payload.encode()
    assert set(files(TARGET)) == {"camoufox-bin", "version.json"}
    assert multiversion.load_config()["active_version"] == ACTIVE
    assert [p.name for p in multiversion.BROWSERS_DIR.iterdir()] == ["example"]


def leftover():
    """What an older launcher that was cut off leaves."""
    TARGET.mkdir(parents=True)
    (TARGET / "stale").write_text("half")
    multiversion.COMPAT_FLAG.touch()


@pytest.mark.parametrize("step", ["download", "digest", "unpack"])
def test_a_failed_install_keeps_the_one_another_process_finished(step):
    second = Launcher("second", fail=step, wait="download")
    install("first")
    installed = files(TARGET)
    assert not second.finish()
    assert files(TARGET) == installed
    assert_only_install("first")


def test_two_installs_at_once_both_succeed():
    second = Launcher("second", wait="download")
    install("first")
    assert second.finish()
    assert_only_install("first")


def test_an_install_that_was_killed_while_it_unpacked_is_not_installed():
    Launcher("cut off", wait="unpack").kill()
    assert not TARGET.exists()
    assert multiversion.list_installed() == []
    install()
    assert multiversion.list_installed()[0].path == TARGET
    assert files(TARGET)["camoufox-bin"] == b"new"


def test_a_folder_without_version_json_is_replaced():
    leftover()
    install()
    assert_only_install("new")


def test_replace_installs_the_new_build():
    install("old")
    (TARGET / "stale").write_text("from the old build")
    install("new", replace=True)
    assert_only_install("new")


@pytest.mark.parametrize("step", ["download", "digest", "unpack"])
def test_a_replace_that_fails_keeps_the_old_build(step):
    install("old")
    installed = files(TARGET)
    assert not Launcher("new", fail=step, replace=True).finish()
    assert files(TARGET) == installed
    assert_only_install("old")


def test_old_work_folders_go_and_young_ones_stay():
    old, young = (multiversion.BROWSERS_DIR / name for name in (".fetch-old", ".fetch-young"))
    for folder, age in ((old, 25 * 3600), (young, 23 * 3600)):
        (folder / "tree").mkdir(parents=True)
        os.utime(folder, (time.time() - age,) * 2)
    multiversion.COMPAT_FLAG.touch()
    install()
    assert not old.exists()
    assert young.exists()


class Fetcher:
    github_repo, version, build, verstr = "example/camoufox", "156.0.1", "beta.33", "156.0.1-beta.33"
    url, is_prerelease, _selected_version = "https://example.invalid/x.zip", False, None

    @staticmethod
    def download_file(file, url):
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, "w") as z:
            z.writestr("camoufox-bin", "new")
        file.write(archive.getvalue())
        file.flush()


def test_an_install_finished_just_before_it_is_moved_aside_is_put_back(monkeypatch):
    leftover()
    rename = os.rename

    def another_finishes_first(source, destination):
        if Path(source) == TARGET:
            (TARGET / "version.json").write_text("{}")
        rename(source, destination)

    monkeypatch.setattr(os, "rename", another_finishes_first)
    assert multiversion.install_versioned(Fetcher())
    assert set(files(TARGET)) == {"stale", "version.json"}


def test_an_install_that_lands_while_another_is_put_back_is_no_failure(monkeypatch):
    leftover()
    rename = os.rename

    def another_lands_after(source, destination):
        if Path(source) == TARGET:
            (TARGET / "version.json").write_text("{}")
        rename(source, destination)
        if Path(source) == TARGET:
            TARGET.mkdir()
            (TARGET / "version.json").write_text("{}")

    monkeypatch.setattr(os, "rename", another_lands_after)
    assert multiversion.install_versioned(Fetcher())
    assert set(files(TARGET)) == {"version.json"}
    assert [p.name for p in multiversion.BROWSERS_DIR.iterdir()] == ["example"]


def test_a_leftover_another_process_moved_first_is_no_failure(monkeypatch):
    leftover()
    rename = os.rename

    def another_moves_it_first(source, destination):
        if Path(source) == TARGET:
            shutil.rmtree(TARGET)
        rename(source, destination)

    monkeypatch.setattr(os, "rename", another_moves_it_first)
    assert multiversion.install_versioned(Fetcher())
    assert set(files(TARGET)) == {"camoufox-bin", "version.json"}


def test_a_replace_whose_new_build_cannot_move_in_puts_the_old_one_back(monkeypatch):
    install("old")
    installed = files(TARGET)
    rename = os.rename

    def refuse_the_new_tree(source, destination):
        if Path(source).name == "tree":
            raise PermissionError(13, "refused", str(source), None, str(destination))
        rename(source, destination)

    monkeypatch.setattr(os, "rename", refuse_the_new_tree)
    with pytest.raises(PermissionError, match="156.0.1-beta.33"):
        multiversion.install_versioned(Fetcher(), replace=True)
    assert files(TARGET) == installed
    assert_only_install("old")


@pytest.mark.skipif(sys.platform != "win32", reason="only Windows refuses to move a folder in use")
def test_a_replace_of_a_build_in_use_leaves_it_and_names_its_folder():
    install("old")
    installed = files(TARGET)
    # A running browser refuses the rename as this does (winerror 32). An
    # executable alone, running from the folder, does not.
    holder = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(120)"], cwd=TARGET)
    try:
        second = Launcher("new", replace=True)
        assert not second.finish()
    finally:
        holder.kill()
        holder.wait()
    assert TARGET.name in second.output
    assert files(TARGET) == installed
