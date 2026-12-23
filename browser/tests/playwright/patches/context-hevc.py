"""
Verify a context's own HEVC answer (media-codec-spoofing.patch, #739).

The codec claims were read from the launch's CAMOU_CONFIG alone, so every
context of a browser answered HEVC as the launch's OS did: a context of another
OS claimed the wrong decoders, and one of the host's own OS inherited the
launch's claim. window.setHevcSupport() gives a context its own state:

  "yes"    hvc1/hev1 play, hardware-decoded (Windows, macOS)
  "no"     they do not (Linux)
  "real"   the host's decoder answers, whatever the launch claims
  unset    the launch's mediaCapabilities keys answer, as before

Two launches claim yes and no for HEVC, and each opens one context per state,
all at once. A third launch with no codec keys gives the host's real answers.
Each context reads canPlayType, MediaSource.isTypeSupported and
mediaCapabilities.decodingInfo from the page's own script, and decodingInfo
from a dedicated worker, which has no video element and no MediaSource.
The non-HEVC control (VP9) must answer alike in every context.

On Linux and on a hosted Windows runner the host decodes no HEVC, so "real" and
"no" both read unsupported there: only the launch that claims yes shows that a
"real" context leaves the claim, and a host that decodes HEVC tells the two apart.
EME, addSourceBuffer and changeType read the same answer and are not probed.

    CAMOUFOX_EXECUTABLE_PATH=/path/to/camoufox-bin python browser/tests/playwright/patches/context-hevc.py
"""

import http.server
import json
import platform
import socketserver
import sys
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import check, launch_kwargs  # noqa: E402

HOST_OS = {"Linux": "linux", "Darwin": "macos", "Windows": "windows"}[platform.system()]
HEVC = ('video/mp4; codecs="hvc1.1.6.L93.B0"', 'video/mp4; codecs="hev1.1.6.L93.B0"')
# VP9 is decoded by the browser's own libvpx; H.264 needs the host's libraries.
CONTROL = 'video/webm; codecs="vp9"'

PROBE = """
async function probe() {
  const out = {};
  for (const type of %s) {
    const video = {contentType: type, width: 1920, height: 1080, bitrate: 5000000, framerate: 30};
    const info = await navigator.mediaCapabilities.decodingInfo({type: 'media-source', video});
    out[type] = {decodingInfo: [info.supported, info.smooth, info.powerEfficient]};
    if (self.MediaSource) out[type].isTypeSupported = MediaSource.isTypeSupported(type);
    if (self.document) out[type].canPlayType = document.createElement('video').canPlayType(type);
  }
  return out;
}
""" % json.dumps([*HEVC, CONTROL])

PAGE = """<!DOCTYPE html><html><head><title>pending</title></head><body>
<script>
%s
const code = document.scripts[0].textContent.split('//WORKER')[0] + 'probe().then(postMessage)';
const worker = new Worker(URL.createObjectURL(new Blob([code], {type: 'text/javascript'})));
const fromWorker = new Promise(r => { worker.onmessage = e => r(e.data); });
Promise.all([probe(), fromWorker]).then(([w, k]) => { document.title = JSON.stringify({window: w, worker: k}); });
</script>
</body></html>""" % (PROBE + "//WORKER")


def serve():
    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            body = PAGE.encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/html")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    httpd = socketserver.TCPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    return httpd, f"http://127.0.0.1:{httpd.server_address[1]}/"


def claim(hevc):
    """The launch's codec keys, as the launchers write them for another OS."""
    return {
        "mediaCapabilities:canPlayType": {c: "probably" if hevc else "" for c in ("hvc1", "hev1")},
        "mediaCapabilities:decodingInfo": {
            c: {"supported": hevc, "smooth": hevc, "powerEfficient": hevc} for c in ("hvc1", "hev1")
        },
    }


def answers(hevc):
    """What a probe reads for one HEVC type under a claim."""
    return {"decodingInfo": [hevc] * 3, "isTypeSupported": hevc, "canPlayType": "probably" if hevc else ""}


def read(page, url):
    page.goto(url)
    page.wait_for_function("document.title !== 'pending'", timeout=30000)
    return {**json.loads(page.title()),
            "setter": page.evaluate("document.documentElement.dataset.hevcSetter || null")}


def read_settled(page, url):
    """read(), once the host's answer is final. On Windows Firefox takes HEVC as
    supported until its GPU process has reported its codecs
    (RemoteMediaManagerChild::Supports), a few hundred ms into a session, so
    "supported" counts there once it has held for 10 s. "Unsupported" is a report.
    A host whose GPU process reported later than that would be read wrong. The page
    has no signal of the report, and about:support's codec list has none either: it
    merges every process's, and reads "HEVC NONE" with no GPU process at all."""
    got = read(page, url)
    deadline = time.monotonic() + 10
    while (sys.platform == "win32" and time.monotonic() < deadline
           and any(got[scope][codec]["decodingInfo"][0] for scope in ("window", "worker") for codec in HEVC)):
        page.wait_for_timeout(250)
        got = read(page, url)
    return got


def measure(url, config, states):
    """One launch, one context per state (None: unset), all open together, each
    read twice so a later context's setter cannot have moved an earlier one."""
    from camoufox.sync_api import Camoufox

    kwargs = launch_kwargs(os=HOST_OS, i_know_what_im_doing=True)
    if config is not None:
        kwargs["config"] = config
    with Camoufox(**kwargs) as browser:
        pages = {}
        for state in states:
            context = browser.new_context()
            if state:
                context.add_init_script(
                    f'if (typeof window.setHevcSupport === "function") window.setHevcSupport("{state}");')
            else:
                # A context that never calls it keeps the setter on every document. An init
                # script shares the DOM with the page, not its globals.
                context.add_init_script(
                    "const kind = typeof window.setHevcSupport; document.addEventListener("
                    "'DOMContentLoaded', () => { document.documentElement.dataset.hevcSetter = kind; });")
            pages[state] = context.new_page()
        first = {state: (read_settled if config is None or state == "real" else read)(page, url)
                 for state, page in pages.items()}
        return first, {state: read(page, url) for state, page in pages.items()}


def main():
    httpd, url = serve()
    failures = []
    try:
        real = measure(url, None, [None])[0][None]
        print(f"  the host's answer, the reference for \"real\": {({s: real[s][HEVC[0]] for s in ('window', 'worker')})}")
        for launch_hevc in (True, False):
            label = f"launch claims {'yes' if launch_hevc else 'no'}"
            first, again = measure(url, claim(launch_hevc), [None, "yes", "no", "real"])
            check(failures, f"{label}: the browser offers setHevcSupport", first[None]["setter"], "function")
            for state, got in first.items():
                print(f"  {label}, context {state or 'unset'}:")
                check(failures, f"{label}, context {state}: unchanged by the other contexts", again[state], got)
                for scope in ("window", "worker"):
                    for codec in HEVC:
                        if state == "real":
                            want = real[scope][codec]
                        else:
                            want = answers(launch_hevc if state is None else state == "yes")
                            want = {k: v for k, v in want.items() if k in got[scope][codec]}
                        check(failures, f"{label}, context {state}, {scope}, {codec.split(chr(34))[1][:4]}",
                              got[scope][codec], want)
                    check(failures, f"{label}, context {state}, {scope}, control",
                          got[scope][CONTROL], real[scope][CONTROL])
    finally:
        httpd.shutdown()

    # Vacuity: an arm that reads nothing compares nothing.
    for scope, keys in (("window", {"decodingInfo", "isTypeSupported", "canPlayType"}),
                        ("worker", {"decodingInfo"})):
        check(failures, f"{scope} reads what it should", keys <= set(real[scope][HEVC[0]]), True)
    for scope in ("window", "worker"):
        for site, value in real[scope][CONTROL].items():
            supported = {"decodingInfo": lambda v: v[0], "canPlayType": lambda v: v == "probably"}.get(site, bool)
            check(failures, f"the control codec is supported: {scope} {site}", supported(value), True)

    print()
    if failures:
        print(f"FAIL: {len(failures)} checks")
        for failure in failures:
            print("  -", failure)
        return 1
    print("PASS: each context answers HEVC by its own state, and an unset one by the launch's.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
