"""config.json keeps the user's choice while other launches use the cache (#858)."""

import errno
import os
import subprocess
import sys
import threading
import time
from pathlib import Path, PureWindowsPath
from types import SimpleNamespace

import pytest
from click.testing import CliRunner

from camoufox import __main__ as cli
from camoufox import browser_pin
from camoufox import multiversion as mv
from camoufox import pkgman
from camoufox.exceptions import CamoufoxNotInstalled

BUILD = "browsers/lang315/156.0.1-beta.33"

# A launch in a loop: read the config, record the build it runs.
LAUNCHES = f"""
import sys
from camoufox import multiversion as mv
assert str(mv.INSTALL_DIR) == sys.argv[1], mv.INSTALL_DIR
print("ready", flush=True)
while True:
    mv.set_active("{BUILD}")
    mv.get_active_path()
"""


def _install():
    build = mv.INSTALL_DIR / BUILD
    build.mkdir(parents=True)
    (build / "version.json").write_text('{"version": "156.0.1", "build": "beta.33"}')
    mv.COMPAT_FLAG.touch()
    return build


def test_a_choice_survives_launches_in_another_process():
    _install()
    mv.CONFIG_FILE.write_text('{"geoip": "kept", "channel": "lang315/stable"}')
    child = subprocess.Popen(
        [sys.executable, "-c", LAUNCHES, str(mv.INSTALL_DIR)], stdout=subprocess.PIPE, text=True
    )
    try:
        assert child.stdout.readline() == "ready\n"
        for i in range(300):
            channel = ("stable", "prerelease")[i % 2]
            cli._set_channel("lang315", channel)
            config = mv.load_config()
            assert (config.get("channel"), config.get("geoip")) == (f"lang315/{channel}", "kept"), i
        assert child.poll() is None, "the other launch failed"
    finally:
        child.kill()
        child.communicate()


def test_a_choice_made_before_the_first_install_survives_the_launch():
    cli._set_channel("lang315", "prerelease")
    mv.remove_incompatible_data()
    assert mv.load_config() == {"channel": "lang315/prerelease"}


def test_a_choice_without_any_install_is_reported_as_not_installed():
    cli._set_channel("lang315", "prerelease")
    with pytest.raises(CamoufoxNotInstalled, match="lang315/prerelease is not installed"):
        pkgman.camoufox_path(download_if_missing=False)


def test_unknown_keys_and_the_format_stay():
    _install()
    before = '{\n  "later": {\n    "é": [\n      1.0,\n      null\n    ]\n  },\n  "active_version": "%s"\n}'
    mv.CONFIG_FILE.write_text(before % "old", encoding="utf-8")
    mv.set_active(BUILD)
    assert mv.CONFIG_FILE.read_text(encoding="utf-8") == before % BUILD


def test_a_launch_with_nothing_to_record_writes_nothing():
    """So a cache the user cannot write still launches the install it names."""
    build = _install()
    mv.CONFIG_FILE.write_text('{"active_version": "%s"}' % BUILD)
    before = sorted(p.name for p in mv.INSTALL_DIR.iterdir())
    mv.INSTALL_DIR.chmod(0o555)
    try:
        assert pkgman.camoufox_path() == build
    finally:
        mv.INSTALL_DIR.chmod(0o755)
    assert sorted(p.name for p in mv.INSTALL_DIR.iterdir()) == before


@pytest.mark.parametrize(
    "chosen, pin, launched",
    [
        ({}, None, "1.0-b.2"),
        ({}, "1.0-b.1", "1.0-b.1"),
        ({"channel": "lang315/stable", "active_version": "browsers/lang315/1.0-b.3"}, "1.0-b.1", "1.0-b.3"),
    ],
    ids=["active_version", "release pin over active_version", "user's choice over both"],
)
def test_a_choice_made_while_a_launch_decides_wins(monkeypatch, chosen, pin, launched):
    for n in (1, 2, 3):
        build = mv.BROWSERS_DIR / "lang315" / f"1.0-b.{n}"
        build.mkdir(parents=True)
        (build / "version.json").write_text('{"version": "1.0", "build": "b.%d"}' % n)
    if pin:
        released = browser_pin.BrowserPin(tag="v" + pin, repo="x/y", repo_name="lang315", version="1.0", build="b.1")
        monkeypatch.setattr(browser_pin, "load_pin", lambda: released)
    update_config = mv.update_config

    def after_the_user(edit):
        update_config(lambda c: c.update({"active_version": "browsers/lang315/1.0-b.2", **chosen}))
        update_config(edit)

    monkeypatch.setattr(mv, "update_config", after_the_user)
    assert mv.get_active_path().name == launched
    assert mv.load_config()["active_version"] == f"browsers/lang315/{launched}"


def _user_chooses_meanwhile(monkeypatch, active):
    """Set active_version between a caller's look at the config and its change."""
    update_config = mv.update_config

    def after_the_user(edit):
        update_config(lambda c: c.update(active_version=active))
        update_config(edit)

    monkeypatch.setattr(mv, "update_config", after_the_user)


def test_an_installed_build_does_not_replace_one_activated_meanwhile(monkeypatch):
    _install()
    monkeypatch.setattr(mv, "get_repo_name", lambda repo: "lang315")
    fetcher = SimpleNamespace(
        github_repo="x/y", version="156.0.1", build="beta.33", verstr="156.0.1-beta.33", _selected_version=None
    )
    assert mv.install_versioned(fetcher) is False
    assert mv.load_config() == {"active_version": BUILD}
    mv.CONFIG_FILE.unlink()
    _user_chooses_meanwhile(monkeypatch, "other")
    assert mv.install_versioned(fetcher) is False
    assert mv.load_config() == {"active_version": "other"}


def test_removing_a_build_keeps_one_activated_meanwhile(monkeypatch):
    build = _install()
    mv.set_active(BUILD)
    _user_chooses_meanwhile(monkeypatch, "other")
    mv.remove_version(build)
    assert mv.load_config() == {"active_version": "other"}


@pytest.mark.skipif(sys.platform == "win32", reason="Windows does not replace a file that Python has open")
def test_a_reader_with_the_file_open_keeps_the_old_content():
    mv.set_active("old")
    before = mv.CONFIG_FILE.read_text()
    with mv.CONFIG_FILE.open() as reader:
        mv.set_active(BUILD)
        assert reader.read() == before
    assert mv.load_config() == {"active_version": BUILD}


def _in_thread(target):
    done = []
    thread = threading.Thread(target=lambda: done.append(target()), daemon=True)
    thread.start()
    return thread, done


def test_a_change_waits_for_the_holder_of_the_lock():
    with mv._cache_lock():
        thread, done = _in_thread(lambda: mv.set_active(BUILD))
        time.sleep(0.1)
        assert not done and not mv.CONFIG_FILE.exists()
    thread.join(10)
    assert done and mv.load_config() == {"active_version": BUILD}


def test_a_held_lock_ends_with_an_error_that_names_the_file(monkeypatch):
    monkeypatch.setattr(mv, "LOCK_WAIT", 0.05)
    with mv._cache_lock(), pytest.raises(TimeoutError, match=r"\.config\.lock"):
        mv.set_active(BUILD)


def test_a_missing_repo_cache_does_not_wait_for_the_holder_of_the_lock(monkeypatch):
    monkeypatch.setattr(mv, "LOCK_WAIT", 0.05)
    with mv._cache_lock():
        assert mv.load_repo_cache() == {}
        with pytest.raises(TimeoutError):
            mv.load_config()


def test_a_missing_config_is_empty_when_the_lock_cannot_be_taken(monkeypatch):
    with mv._cache_lock():
        pass

    def fails(fd):
        raise OSError(errno.EIO, "Input/output error")

    monkeypatch.setattr(mv, "_try_lock", fails)
    assert mv.load_config() == {}


def test_a_launch_ignores_a_repo_cache_it_cannot_read(monkeypatch):
    monkeypatch.setattr(pkgman, "_outdated_warned", False)
    monkeypatch.setattr(mv, "REFUSED_WAIT", 0.05)
    mv.REPO_CACHE_FILE.mkdir(parents=True)  # a read of a folder fails for every user
    with pytest.raises(OSError):
        mv.load_repo_cache()
    pkgman.warn_if_package_outdated()


def test_a_file_missing_during_a_write_is_read_again():
    with mv._cache_lock():
        thread, done = _in_thread(mv.load_config)
        time.sleep(0.1)
        mv.CONFIG_FILE.write_text('{"channel": "lang315/stable"}')
    thread.join(10)
    assert done == [{"channel": "lang315/stable"}]


def test_a_half_written_file_is_read_again(monkeypatch):
    mv.INSTALL_DIR.mkdir(parents=True)
    mv.CONFIG_FILE.write_text('{"channel": "lang3')
    monkeypatch.setattr(mv, "HALF_WRITTEN_WAIT", 60)
    thread, done = _in_thread(mv.load_config)
    time.sleep(0.1)
    assert not done
    mv.CONFIG_FILE.write_text('{"channel": "lang315/stable"}')
    thread.join(10)
    assert done == [{"channel": "lang315/stable"}]


@pytest.mark.parametrize("content", ["", '{"channel": "lang3', "[1]", "null"])
def test_a_file_that_holds_no_object_is_empty(content):
    mv.INSTALL_DIR.mkdir(parents=True)
    mv.CONFIG_FILE.write_text(content)
    assert mv.load_config() == {}


def _refuse(monkeypatch, owner, name, times):
    """Make owner.name fail as on Windows while another process has the file open."""
    monkeypatch.setattr(mv, "OS_NAME", "win")
    real, calls = getattr(owner, name), []

    def refused(*args, **kwargs):
        calls.append(args)
        if len(calls) <= times:
            raise PermissionError(errno.EACCES, "Permission denied", str(args[0]))
        return real(*args, **kwargs)

    monkeypatch.setattr(owner, name, refused)


def test_a_read_and_a_replace_refused_for_a_moment_go_through(monkeypatch):
    mv.set_active("old")
    with monkeypatch.context() as patch:
        _refuse(patch, Path, "read_bytes", 3)
        assert mv.load_config() == {"active_version": "old"}
    with monkeypatch.context() as patch:
        _refuse(patch, pkgman.os, "replace", 3)
        mv.set_active(BUILD)
    assert mv.load_config() == {"active_version": BUILD}


def _count_waits(monkeypatch):
    waits = []
    monkeypatch.setattr(mv, "OS_NAME", "win")
    monkeypatch.setattr(mv.time, "sleep", waits.append)
    return waits


def test_a_file_missing_while_typescript_replaces_it_is_read_again(monkeypatch):
    """TypeScript holds no lock, so the look under the lock finds no file either."""
    mv.set_active(BUILD)
    config = mv.CONFIG_FILE.read_bytes()
    mv.CONFIG_FILE.unlink()
    waits = _count_waits(monkeypatch)
    monkeypatch.setattr(
        mv.time, "sleep", lambda s: (waits.append(s), len(waits) == 3 and mv.CONFIG_FILE.write_bytes(config))
    )
    assert mv.load_config() == {"active_version": BUILD}
    assert len(waits) == 3


def test_a_launch_waits_neither_in_an_empty_cache_nor_for_a_missing_repo_cache(monkeypatch):
    waits = _count_waits(monkeypatch)
    assert mv.get_active_path() is None
    assert mv.load_repo_cache() == {}
    mv.set_active(BUILD)
    waits.clear()  # the first save looks for a file for MISSING_WAIT, once
    assert mv.load_repo_cache() == {}
    assert waits == []


def test_a_refused_read_is_an_error_not_an_empty_config(monkeypatch):
    mv.set_active(BUILD)
    monkeypatch.setattr(mv, "REFUSED_WAIT", 0.05)
    with monkeypatch.context() as patch:
        _refuse(patch, Path, "read_bytes", 10**6)
        for use in (mv.load_config, mv.get_active_path, lambda: mv.set_active("other")):
            with pytest.raises(PermissionError):
                use()
    assert mv.load_config() == {"active_version": BUILD}


def test_a_filesystem_without_locks_warns_and_goes_on(monkeypatch, capsys):
    def no_locks(fd):
        raise OSError(errno.ENOTSUP, "Operation not supported")

    monkeypatch.setattr(mv, "_try_lock", no_locks)
    mv.set_active(BUILD)
    assert mv.load_config() == {"active_version": BUILD}
    assert "has no file locks" in " ".join(capsys.readouterr().out.split())  # rich wraps the line


def test_removing_a_build_moves_active_version_with_windows_separators(monkeypatch):
    build = _install()
    mv.set_active(BUILD)
    monkeypatch.setattr(
        Path, "relative_to", lambda self, other: PureWindowsPath(os.path.relpath(self, other))
    )
    mv.remove_version(build)
    assert mv.load_config() == {"active_version": None}


def test_remove_says_what_it_could_not_delete(monkeypatch):
    _install()
    monkeypatch.setattr(mv, "REFUSED_WAIT", 0.05)
    _refuse(monkeypatch, mv.shutil, "rmtree", 10**6)
    result = CliRunner().invoke(cli.cli, ["remove", "-y"])
    assert result.exit_code == 1
    output = result.output.replace("\n", "")  # rich wraps the line
    # OSError quotes the path as repr() does, which doubles Windows' separators.
    assert "Not everything was removed" in output and repr(str(mv.INSTALL_DIR)) in output


@pytest.mark.skipif(sys.platform == "win32", reason="Windows has no umask")
def test_another_user_can_read_files_saved_under_a_strict_umask():
    umask = os.umask(0o077)
    try:
        mv.set_active(BUILD)
        mv.save_repo_cache({})
    finally:
        os.umask(umask)
    assert [f.stat().st_mode & 0o777 for f in (mv.CONFIG_FILE, mv.REPO_CACHE_FILE)] == [0o644, 0o644]


@pytest.mark.skipif(sys.platform == "win32", reason="Windows has no umask")
def test_another_user_can_lock_a_cache_made_under_a_strict_umask():
    umask = os.umask(0o077)
    try:
        mv.set_active(BUILD)
    finally:
        os.umask(umask)
    lock = mv.INSTALL_DIR / mv.CACHE_LOCK_NAME
    assert lock.stat().st_mode & 0o777 == 0o644
    lock.chmod(0o444)  # as another user's: open for reading only
    mv.set_active("other")
    assert mv.load_config() == {"active_version": "other"}
