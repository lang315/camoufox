"""
VirtualDisplay.get() against a fake Xvfb (#722).

The fake and a pass-through `setpriv` sit first on PATH and the module believes
it runs on Linux, so these tests need no Xvfb and run on any Unix host. The fake keeps
its socket in a temp dir; nothing here touches /tmp/.X11-unix.

Run with:
    cd python && python -m pytest tests/test_virtdisplay_fake_xvfb.py -v
"""

import os
import stat
import sys
import subprocess  # nosec
from pathlib import Path

from dataclasses import fields
from types import SimpleNamespace

import pytest

from camoufox import virtdisplay
from camoufox.exceptions import CannotExecuteXorg, CannotExecuteXvfb
from camoufox.gpudisplay import GpuDevice, GpuDisplay
from camoufox.virtdisplay import VirtualDisplay

pytestmark = pytest.mark.skipif(
    sys.platform == "win32",
    reason="Xvfb and Xorg are Linux subjects; the fakes need a Unix shell, fd inheritance and statvfs",
)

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


# A read-only /tmp/.X11-unix (WSLg, #833). This fake takes the number it is
# given (7 when it is given none) and records it. A TAKEN number exits with
# Xvfb's line for a number already bound; a HELD one exits silently with its
# abstract name listed in the fake /proc/net/unix.
NUMBERED_XVFB = f"""#!{sys.executable}
import os, sys, time
fd, number = int(sys.argv[2]), next((a[1:] for a in sys.argv[3:4] if a[0] == ":"), "7")
with open(os.environ["FAKE_DIR"] + "/starts", "a") as f:
    print(*sys.argv[3:], file=f)
if number in os.environ.get("TAKEN", "").split():
    sys.stderr.write("_XSERVTransMakeAllCOTSServerListeners: server already running\\n")
    sys.exit(1)
if number in os.environ.get("HELD", "").split():
    with open(os.environ["FAKE_DIR"] + "/proc_net_unix", "a") as f:
        print("0: 2 0 10000 1 1 8 @/tmp/.X11-unix/X" + number, file=f)
    sys.exit(1)
if "BROKEN" in os.environ:
    sys.stderr.write("x" * 100_000 + "\\nFatal server error: no fonts\\n")
    sys.exit(1)
os.write(fd, (number + "\\n").encode())
time.sleep(60)
"""


@pytest.fixture
def readonly_x11(fake_dir: Path, monkeypatch: pytest.MonkeyPatch):
    sockets = fake_dir / ".X11-unix"
    sockets.mkdir()
    proc_net_unix = fake_dir / "proc_net_unix"
    proc_net_unix.write_text(
        "Num RefCount Protocol Flags Type St Inode Path\n"
        "0: 2 0 10000 1 1 7 @/tmp/.X11-unix/X101\n"
    )
    monkeypatch.setattr(virtdisplay, "X11_DIR", str(fake_dir))
    monkeypatch.setattr(virtdisplay, "PROC_NET_UNIX", str(proc_net_unix))
    _install_xvfb(fake_dir, NUMBERED_XVFB)

    def freeze() -> Path:
        sockets.chmod(0o555)
        return fake_dir

    freeze.sockets = sockets
    yield freeze
    sockets.chmod(0o755)


def _starts(fake_dir: Path) -> list:
    return [line.split()[0] for line in (fake_dir / "starts").read_text().splitlines()]


def test_a_read_only_socket_folder_gets_an_abstract_only_server_on_a_free_number(
    readonly_x11, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setenv("TAKEN", "102")
    monkeypatch.setenv("HELD", "103")
    # :99 has a lock, :100 a path socket only (WSLg's X0), :101 an abstract one.
    (readonly_x11.sockets / "X100").touch()
    fake_dir = readonly_x11()
    (fake_dir / ".X99-lock").touch()
    vd = VirtualDisplay()
    try:
        assert vd.get() == ":104"
        assert _starts(fake_dir) == [":102", ":103", ":104"]
        assert (fake_dir / "starts").read_text().split()[-2:] == ["-nolisten", "unix"]
        # Another server's files under our number stay: none there is ours.
        lock = fake_dir / ".X104-lock"
        lock.touch()
    finally:
        vd.kill()
    assert lock.exists()

    # Started again once the folder is writable, its files are its own.
    readonly_x11.sockets.chmod(0o755)
    assert vd.get() == ":7"
    own = fake_dir / ".X7-lock"
    own.touch()
    vd.kill()
    assert not own.exists()


def test_a_broken_xvfb_under_a_read_only_folder_starts_once_and_shows_its_stderr_tail(
    readonly_x11, monkeypatch: pytest.MonkeyPatch
) -> None:
    fake_dir = readonly_x11()
    monkeypatch.setenv("BROKEN", "1")
    with pytest.raises(CannotExecuteXvfb, match="Fatal server error: no fonts") as error:
        VirtualDisplay().get()
    assert len(str(error.value)) < virtdisplay.STDERR_TAIL_BYTES + 200
    assert _starts(fake_dir) == [":99"]


def _gpu() -> GpuDevice:
    return GpuDevice(*[None] * len(fields(GpuDevice)))


def test_virtual_gpu_refuses_a_read_only_mount(readonly_x11, monkeypatch: pytest.MonkeyPatch) -> None:
    fake_dir = readonly_x11()
    monkeypatch.setattr(os, "statvfs", lambda path: SimpleNamespace(f_flag=os.ST_RDONLY))
    with pytest.raises(CannotExecuteXorg, match=r"/tmp/\.X11-unix is on a read-only mount"):
        GpuDisplay(_gpu()).get()
    assert not (fake_dir / "starts").exists()


def test_virtual_gpu_leaves_a_folder_only_root_can_write_to_xorg(
    readonly_x11, monkeypatch: pytest.MonkeyPatch
) -> None:
    fake_dir = readonly_x11()  # 0555 on a normal mount, as root's 0755 is to a user
    monkeypatch.setattr(GpuDisplay, "_command", lambda self: [str(fake_dir / "bin" / "Xvfb")])
    monkeypatch.setattr(GpuDisplay, "_ready", lambda self: None)
    monkeypatch.setattr(GpuDisplay, "_display_processes", lambda self: [])  # no /proc on macOS
    gpu = GpuDisplay(_gpu())
    try:
        assert gpu.get() == ":7"
        assert "-nolisten" not in (fake_dir / "starts").read_text()
    finally:
        gpu.kill()
