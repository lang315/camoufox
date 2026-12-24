#!/usr/bin/env python3
"""pythonlib's headless="virtual" where /tmp/.X11-unix is read-only (#833).

    ci/readonly_x11.sh python3 ci/check_readonly_x11.py path/to/camoufox-bin
"""

import subprocess
import sys
import zlib
from pathlib import Path

from camoufox.exceptions import CannotExecuteXorg
from camoufox.gpudisplay import GpuDisplay
from camoufox.sync_api import Camoufox


def first_pixel(png: bytes) -> bytes:
    """RGB of the top left pixel: every PNG filter leaves it as stored."""
    data, at = b"", 8
    while at < len(png):
        size = int.from_bytes(png[at : at + 4], "big")
        if png[at + 4 : at + 8] == b"IDAT":
            data += png[at + 8 : at + 8 + size]
        at += size + 12
    return zlib.decompress(data)[1:4]


# virtual-gpu refuses the mount before it looks at its GPU.
try:
    GpuDisplay(None).get()
except CannotExecuteXorg as error:
    assert "read-only mount" in str(error), error
else:
    raise AssertionError("virtual-gpu started on a read-only /tmp/.X11-unix")

with Camoufox(executable_path=sys.argv[1], headless="virtual", os="linux",
              i_know_what_im_doing=True) as browser:
    page = browser.new_page()
    page.set_content('<body style="background:#f00">')
    pixel = first_pixel(page.screenshot())
    assert pixel == b"\xff\x00\x00", f"the page drew {pixel!r}, not red"
    subprocess.run([str(Path(__file__).with_name("readonly_x11.sh")), "check"], check=True)
print("ok: the browser drew on :99 and :0 is untouched")
