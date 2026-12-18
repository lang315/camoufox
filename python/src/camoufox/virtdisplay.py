import os
import signal
import select
import subprocess  # nosec
import time
from shutil import which
from typing import Dict, List, Optional

from camoufox.exceptions import (
    CannotExecuteXvfb,
    CannotFindXvfb,
    VirtualDisplayNotSupported,
)
from camoufox.pkgman import OS_NAME

# Safe timeout for Xvfb writing display num, prevents infinite hang.
#
# 30 s, not 10 s (#157). The first Xvfb on a fresh machine is slow and its
# time varies widely. Six fresh ubuntu-24.04 runners measured 603, 983, 2620,
# 4603, 5150 and 8434 ms for their first launch, then 25-39 ms for every
# launch after it. One CI run missed the old 10 s bound outright. A hung Xvfb
# still fails, just later.
DISPLAYFD_READ_TIMEOUT_S = 30.0

# How long get() waits for a server whose -displayfd pipe closed to be reaped,
# so its error can name the exit code (#763). EOF can arrive before the exit.
EXIT_REAP_TIMEOUT_S = 5.0

# Xvfb screen geometry for headless="virtual". The root size stays unobservable
# with the off-root occlusion and claimed-screen patches; see
# virtual-display-default-1x1x24 in ci/tribal-rules.yml.
# CAMOUFOX_VIRTUAL_DISPLAY_SIZE="<width>x<height>[x<depth>]" overrides it.
DEFAULT_SCREEN = "1x1x24"
SCREEN_ENV_VAR = "CAMOUFOX_VIRTUAL_DISPLAY_SIZE"

# The Composite extension, ENABLED by default (Xvfb's `+extension COMPOSITE`).
#
# Juggler has two video paths, and which one runs depends on the Playwright
# version, not on the browser:
#
#   Playwright <=1.57: record_video_dir -> Browser.setVideoRecordingOptions ->
#     PageTarget._startVideoRecording (browser/additions/juggler/TargetRegistry.js) ->
#     the native screencast recorder, with no headless check. Under Xvfb that is
#     libwebrtc's X11 window capturer, which delivers no frames without
#     Composite.
#   Playwright >=1.58: record_video_dir -> Page.startScreencast, which takes
#     compositor snapshots whenever the browser is not headless. Composite is
#     irrelevant there.
#
# pythonlib allows both (`playwright<1.63`), so Composite has to be on. Measured
# on ONE binary (build 35586323562, 152.0.4-beta.31; probe run 35622975837, #136),
# smoke.yml's guard page, bytes of the recorded .webm:
#
#                                         Playwright 1.55.0   Playwright 1.62.0
#   headless=True, no Xvfb (control)             48680              58375
#   headless="virtual", Composite off              110 (0 frames)   59716
#   headless="virtual", Composite on             54370              60326
#
# A 4 Hz black/white page confirmed each non-empty cell holds real frames (mean
# luma swinging ~16-235), and Composite on crashed in neither version.
#
# History, so the next reader does not flip this again: 2bb5383 turned it on for
# exactly this failure; cd6b4c0 turned it off after a probe that ran Playwright
# 1.62 -- the path that never needed it -- and read the result as a browser fix.
# Escape hatch: CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE=0 disables it.
COMPOSITE_ENV_VAR = "CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE"


def _resolve_screen() -> str:
    """Screen geometry for Xvfb's -screen argument."""
    value = os.environ.get(SCREEN_ENV_VAR, "").strip()
    if not value:
        return DEFAULT_SCREEN
    parts = value.lower().split("x")
    if len(parts) not in (2, 3) or not all(p.isdigit() and int(p) > 0 for p in parts):
        raise VirtualDisplayNotSupported(
            f"{SCREEN_ENV_VAR} must look like '1920x1080' or '1920x1080x24', got {value!r}"
        )
    if len(parts) == 2:
        parts.append("24")
    return "x".join(parts)


class VirtualDisplay:
    """A minimal virtual display implementation for Linux."""

    def __init__(
        self,
        debug: bool = False,
        screen: Optional[str] = None,
        composite: Optional[bool] = None,
    ) -> None:
        self.debug = debug
        self.screen = screen or _resolve_screen()
        if composite is None:
            composite = os.environ.get(COMPOSITE_ENV_VAR, "1").strip() not in ("0", "false")
        self.composite = composite
        self.proc: Optional[subprocess.Popen] = None
        self._display: Optional[int] = None

    @property
    def xvfb_args(self) -> tuple:
        return (
            # fmt: off
            "-screen", "0", self.screen,
            "-ac",
            "-nolisten", "tcp",
            "-extension", "RENDER",
            "+extension", "GLX",
            "+extension" if self.composite else "-extension", "COMPOSITE",
            "-extension", "XVideo",
            "-extension", "XVideo-MotionCompensation",
            "-extension", "XINERAMA",
            "-fp", "built-ins",
            "-nocursor",
            "-br",
            # fmt: on
        )

    @property
    def xvfb_path(self) -> str:
        path = which("Xvfb")
        if not path:
            raise CannotFindXvfb("Please install Xvfb to use headless mode.")
        if not os.access(path, os.X_OK):
            raise CannotExecuteXvfb(f"I do not have permission to execute Xvfb: {path}")
        return path

    @property
    def setpriv_path(self) -> str:
        path = which("setpriv")
        if not path:
            raise CannotFindXvfb("Please install util-linux (for setpriv) to use headless mode.")
        return path

    # What get() calls the server in its errors, and what it raises.
    _name = "Xvfb"
    _error = CannotExecuteXvfb

    def _wrapper(self) -> List[str]:
        """What execs the server. setpriv's parent-death signal stops Xvfb when
        this process dies without reaching kill(), even by SIGKILL; SIGTERM lets
        Xvfb remove its own lock and socket. See xvfb-dies-with-its-launcher in
        ci/tribal-rules.yml."""
        return [self.setpriv_path, "--pdeathsig", "TERM"]

    def _command(self) -> List[str]:
        """The server's argv, less -displayfd, which get() adds."""
        return [self.xvfb_path, *self.xvfb_args]

    def _server_env(self) -> Optional[Dict[str, str]]:
        # Force Mesa software GLX; we don't use the GPU anyway.
        return {**os.environ, "__GLX_VENDOR_LIBRARY_NAME": "mesa", "LIBGL_ALWAYS_SOFTWARE": "1"}

    def _starting(self) -> None:
        """Called about every 100ms while the server has not reported a display."""

    def _ready(self) -> None:
        """Called once the server has reported its display."""

    def get(self) -> str:
        self._assert_linux()

        if self.proc is None:
            # Launch the server with -displayfd so it picks a free display
            # number atomically and reports it back. Avoids userspace races.
            # subprocess.Popen's pass_fds keeps an fd at its parent number in
            # the child (unlike Node's `stdio: [..., 'pipe']` which renumbers
            # to 3), so we tell the server that exact number.
            program, *args = self._command()
            read_fd, write_fd = os.pipe()
            cmd = [*self._wrapper(), program, "-displayfd", str(write_fd), *args]
            if self.debug:
                print("Starting virtual display:", " ".join(cmd))
            self.proc = subprocess.Popen(  # nosec
                cmd,
                stdin=subprocess.DEVNULL,
                stdout=None if self.debug else subprocess.DEVNULL,
                stderr=None if self.debug else subprocess.DEVNULL,
                start_new_session=True,
                pass_fds=(write_fd,),
                env=self._server_env(),
            )
            os.close(write_fd)  # so the read end EOFs when the server closes its end

            buf = b""
            deadline = time.monotonic() + DISPLAYFD_READ_TIMEOUT_S
            try:
                while b"\n" not in buf:
                    remaining = deadline - time.monotonic()
                    if remaining <= 0:
                        self.kill()
                        raise self._error(
                            f"{self._name} did not report a display within "
                            f"{int(DISPLAYFD_READ_TIMEOUT_S * 1000)}ms"
                        )
                    if not select.select([read_fd], [], [], min(remaining, 0.1))[0]:
                        self._starting()
                        continue
                    chunk = os.read(read_fd, 64)
                    if not chunk:
                        try:
                            status = f"exit={self.proc.wait(timeout=EXIT_REAP_TIMEOUT_S)}"
                        except subprocess.TimeoutExpired:
                            status = f"still running {EXIT_REAP_TIMEOUT_S:g}s after closing the pipe"
                        self.kill()  # clears self.proc
                        raise self._error(
                            f"{self._name} did not report a display (got {buf!r}, {status})"
                        )
                    buf += chunk
            finally:
                os.close(read_fd)

            try:
                self._display = int(buf.strip())
            except ValueError:
                self.kill()
                raise self._error(f"{self._name} wrote non-integer display: {buf!r}")
            self._ready()
        elif self.debug:
            print(f"Using virtual display: {self._display}")

        return f":{self._display}"

    def kill(self) -> None:
        """Stop Xvfb if it is running, and remove its lock and socket either way.

        The cleanup deliberately does NOT depend on whether we did the killing.
        It used to: the whole body sat behind `self.proc.poll() is None`, so a
        display whose Xvfb had already died -- crashed, OOM-killed, or reaped
        with the browser's process group -- was never cleaned up at all.

        That is backwards. A SIGKILLed Xvfb never gets to remove its own socket,
        so the crash path is precisely the one where /tmp/.X11-unix/X<n> is left
        behind. Those accumulate, and because -displayfd scans upward for a free
        number, every stranded socket pushes the next display higher until a
        long-running host stops being able to allocate one.

        Before the server has reported its number those paths cannot be named,
        so SIGTERM comes first and Xvfb removes them itself (a start that timed
        out is here).
        """
        if not self.proc:
            return

        if self.proc.poll() is None:
            if self.debug:
                print("Terminating virtual display:", self._display)
            try:
                if self._display is None:
                    self.proc.terminate()
                    try:
                        self.proc.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        pass
                self.proc.send_signal(signal.SIGKILL)
                self.proc.wait(timeout=5)
            except Exception:
                pass
        elif self.debug:
            print("Virtual display already exited:", self._display)

        for path in (
            f"/tmp/.X{self._display}-lock",
            f"/tmp/.X11-unix/X{self._display}",
        ):
            try:
                os.remove(path)
            except OSError:
                # Missing is the normal case; anything else (a permission error
                # from a number another user has since claimed) must not take
                # down a teardown path.
                pass

        self.proc = None

    @staticmethod
    def _assert_linux() -> None:
        if OS_NAME != "lin":
            raise VirtualDisplayNotSupported("Virtual display is only supported on Linux.")
