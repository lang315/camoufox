"""goapi's managed virtual display against pythonlib's virtdisplay (#588).

headless="virtual" starts Xvfb with virtdisplay's arguments, takes its screen
and Composite from two environment variables, and raises its own errors where
the display cannot start. goapi must give the same arguments for the same
environment, and the same message for a bad screen size and for a host that
cannot start the display. The cases run through pythonlib and are committed as
vectors that goapi's own test replays.
"""

import json
import os
from unittest import mock

from ci._util import REPO_ROOT

COPY = "goapi/testdata/virtual-display-vectors.json"

SIZES = [None, "", "  ", "1920x1080", "1920x1080x16", " 800X600 ", "0640x480", "1x1",
         "1920", "1920x0", "1920x1080x24x1", "1920 x1080", "+19x10", "-1x10", "enormous", "x1080"]
COMPOSITE = [None, "", "0", " 0 ", "false", "False", "1", "no"]


def _environ(name, value):
    env = dict(os.environ)
    env.pop(name, None)
    if value is not None:
        env[name] = value
    return mock.patch.dict(os.environ, env, clear=True)


def _raised(call):
    from camoufox.exceptions import VirtualDisplayError

    try:
        call()
    except VirtualDisplayError as exc:
        return {"error": type(exc).__name__, "message": str(exc)}
    raise AssertionError("pythonlib raised nothing")


def virtual_display_vectors() -> str:
    from camoufox import virtdisplay

    args, screens = [], []
    with _environ(virtdisplay.SCREEN_ENV_VAR, None):
        for value in COMPOSITE:
            with _environ(virtdisplay.COMPOSITE_ENV_VAR, value):
                args.append({"composite": value, "args": list(virtdisplay.VirtualDisplay().xvfb_args)})
    for value in SIZES:
        with _environ(virtdisplay.SCREEN_ENV_VAR, value):
            try:
                screens.append({"size": value, "screen": virtdisplay._resolve_screen()})
            except virtdisplay.VirtualDisplayNotSupported as exc:
                screens.append({"size": value, "error": type(exc).__name__, "message": str(exc)})

    errors = {}
    with mock.patch.object(virtdisplay, "OS_NAME", "mac"):
        errors["not Linux"] = _raised(virtdisplay.VirtualDisplay._assert_linux)
    with mock.patch.object(virtdisplay, "which", lambda name: None):
        errors["no Xvfb"] = _raised(lambda: virtdisplay.VirtualDisplay(screen="1x1x24").xvfb_path)
        errors["no setpriv"] = _raised(lambda: virtdisplay.VirtualDisplay(screen="1x1x24").setpriv_path)

    # A read-only /tmp/.X11-unix (#833).
    from camoufox import gpudisplay

    readonly = {"first": virtdisplay.READONLY_DISPLAYS[0], "last": virtdisplay.READONLY_DISPLAYS[-1],
                "stderr_tail_bytes": virtdisplay.STDERR_TAIL_BYTES}
    with mock.patch.object(virtdisplay, "OS_NAME", "lin"), \
            mock.patch.object(virtdisplay, "_socket_dir_unwritable", lambda: True), \
            mock.patch.object(gpudisplay, "_socket_dir_unwritable", lambda: True):
        readonly["gpu"] = _raised(gpudisplay.GpuDisplay(None).get)
        with mock.patch.object(virtdisplay.os.path, "exists", lambda path: True):
            readonly["none free"] = _raised(virtdisplay.VirtualDisplay(screen="1x1x24").get)

    vectors = {"readonly": readonly, "args": args, "screens": screens, "errors": errors,
               "timeout_s": virtdisplay.DISPLAYFD_READ_TIMEOUT_S,
               "reap_timeout_s": virtdisplay.EXIT_REAP_TIMEOUT_S}
    return json.dumps(vectors, indent=1, sort_keys=True) + "\n"


def test_goapi_virtual_display_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == virtual_display_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_virtual_display_vectors import virtual_display_vectors; "
        f"print(virtual_display_vectors(), end='')\" > {COPY}"
    )
