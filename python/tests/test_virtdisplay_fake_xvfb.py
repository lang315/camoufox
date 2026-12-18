"""
VirtualDisplay.get() against a fake Xvfb (#722).

The fake and a pass-through `setpriv` sit first on PATH and the module believes
it runs on Linux, so these tests need no Xvfb and run on any host. The fake keeps
its socket in a temp dir; nothing here touches /tmp/.X11-unix.

Run with:
    cd python && python -m pytest tests/test_virtdisplay_fake_xvfb.py -v
"""

import os
import stat
import sys
import subprocess  # nosec
from pathlib import Path

import pytest

from camoufox import virtdisplay
from camoufox.exceptions import CannotExecuteXvfb
from camoufox.virtdisplay import VirtualDisplay

# Creates its socket, never reports a display, and removes the socket on SIGTERM
# the way a real Xvfb does. SIGKILL leaves the socket behind.
HANGING_XVFB = """#!/bin/sh
: > "$FAKE_DIR/socket"
echo $$ > "$FAKE_DIR/pid"
trap 'rm -f "$FAKE_DIR/socket"; kill $child; exit 0' TERM
sleep 60 &
child=$!
wait $child
"""


def _closing_xvfb(seconds: float, code: int) -> str:
    """A fake that closes the -displayfd pipe, which the launcher reads as EOF,
    waits, then exits. Python closes the fd: dash cannot redirect an fd above 9,
    and the pipe's number depends on how many fds the test run holds."""
    return f"""#!/bin/sh
echo $$ > "$FAKE_DIR/pid"
exec {sys.executable} -c 'import os, sys, time; os.close(int(sys.argv[1])); time.sleep({seconds}); sys.exit({code})' "$2"
"""


# EOF reaches the launcher while the server is still unreaped (#763).
LINGERING_XVFB = _closing_xvfb(0.5, 1)
# Closes the pipe and keeps running: the reap bound expires.
RUNNING_XVFB = _closing_xvfb(60, 0)


@pytest.fixture
def fake_dir(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    setpriv = bin_dir / "setpriv"
    setpriv.write_text('#!/bin/sh\nshift 2\nexec "$@"\n')
    setpriv.chmod(setpriv.stat().st_mode | stat.S_IXUSR)
    monkeypatch.setenv("PATH", f"{bin_dir}{os.pathsep}{os.environ['PATH']}")
    monkeypatch.setenv("FAKE_DIR", str(tmp_path))
    monkeypatch.setattr(virtdisplay, "OS_NAME", "lin")
    return tmp_path


def _install_xvfb(fake_dir: Path, script: str) -> None:
    xvfb = fake_dir / "bin" / "Xvfb"
    xvfb.write_text(script)
    xvfb.chmod(xvfb.stat().st_mode | stat.S_IXUSR)


def test_an_xvfb_that_exits_at_once_raises_the_launchers_error(fake_dir: Path) -> None:
    _install_xvfb(fake_dir, "#!/bin/sh\nexit 1\n")
    vd = VirtualDisplay()
    with pytest.raises(CannotExecuteXvfb, match=r"did not report a display .*exit=1"):
        vd.get()
    assert vd.proc is None


def test_an_xvfb_that_closes_displayfd_before_it_exits_reports_its_exit_code(
    fake_dir: Path,
) -> None:
    _install_xvfb(fake_dir, LINGERING_XVFB)
    vd = VirtualDisplay()
    with pytest.raises(CannotExecuteXvfb, match=r"did not report a display .*exit=1"):
        vd.get()
    assert vd.proc is None


def test_an_xvfb_that_closes_displayfd_and_keeps_running_is_named_then_killed(
    fake_dir: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    _install_xvfb(fake_dir, RUNNING_XVFB)
    monkeypatch.setattr(virtdisplay, "EXIT_REAP_TIMEOUT_S", 1.0)
    vd = VirtualDisplay()
    with pytest.raises(CannotExecuteXvfb, match=r"still running 1s after closing the pipe"):
        vd.get()
    assert vd.proc is None
    with pytest.raises(ProcessLookupError):
        os.kill(int((fake_dir / "pid").read_text()), 0)


def test_a_start_that_times_out_lets_xvfb_remove_its_own_socket(
    fake_dir: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    _install_xvfb(fake_dir, HANGING_XVFB)
    monkeypatch.setattr(virtdisplay, "DISPLAYFD_READ_TIMEOUT_S", 1.0)
    vd = VirtualDisplay()
    with pytest.raises(CannotExecuteXvfb, match="did not report a display within"):
        vd.get()
    pid = int((fake_dir / "pid").read_text())
    assert not (fake_dir / "socket").exists(), "SIGKILL stranded the socket"
    with pytest.raises(ProcessLookupError):
        os.kill(pid, 0)
