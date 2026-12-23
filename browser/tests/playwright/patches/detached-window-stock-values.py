"""
A window whose iframe was removed answers what stock's does, not the identity's.

A removed iframe's window has no pres context, no widget and no browsing context.
Stock Firefox then answers devicePixelRatio 1, navigator.maxTouchPoints 0 and
screen.colorDepth 24, whatever the screen (measured on Windows at 250 %, on Linux,
and on a Mac with a 30-bit screen), and screen.orientation's type and angle throw.
Camoufox answered the identity's values there (fingerprint-injection.patch,
zz-stock-cost-parity.patch, screen-orientation-spoofing.patch), so a page that kept
a removed frame's window read a value no stock browser gives.

The page runs its own script in Camoufox and in stock Firefox of the same version
(--stock <firefox binary>, else downloaded as stock-gpu-parity does), and the two
must agree on the removed frame. The identity's orientation is one no desktop
monitor reports, so a value of the identity's cannot pass for stock's.

    python browser/tests/playwright/patches/detached-window-stock-values.py
"""

import importlib
import sys
import threading
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import launch_kwargs, stock_firefox, wait_until  # noqa: E402

getter_cost = importlib.import_module("getter-cost-parity")

# A touchscreen identity: stock's baseline fingerprinting protection reports
# more than one touch point as 5 (nsRFPService::CollapseMaxTouchPoints), and the
# launcher claims what the browser reports (follow_baseline_protection), so 5
# is the only multi-touch value an identity can answer.
CONFIG = {"window.devicePixelRatio": 2.5, "navigator.maxTouchPoints": 5, "screen.colorDepth": 30, "screen.pixelDepth": 30,
          "screen:orientation": "portrait-secondary", "screen:orientationAngle": 180}
PAGE = b"""<!doctype html><meta charset=utf-8><body><script>
const f = document.createElement('iframe');
document.body.appendChild(f);
const w = f.contentWindow, orientation = w.screen.orientation;
const tried = (get) => { try { return get(); } catch (e) { return 'throws ' + e.name; } };
const read = () => ({
  devicePixelRatio: w.devicePixelRatio, maxTouchPoints: w.navigator.maxTouchPoints,
  colorDepth: w.screen.colorDepth, pixelDepth: w.screen.pixelDepth,
  orientationType: tried(() => orientation.type), orientationAngle: tried(() => orientation.angle),
});
const attached = read();
f.remove();
fetch('/result', {method: 'POST', body: JSON.stringify({attached, detached: read()})});
</script></body>"""


class Handler(getter_cost.Handler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(PAGE)


def camoufox_reading(url, server):
    from camoufox.sync_api import Camoufox

    server.results = []
    with Camoufox(**launch_kwargs(os="windows", config=CONFIG, i_know_what_im_doing=True)) as browser:
        page = browser.new_page()
        page.goto(url)
        wait_until(page, lambda: server.results, timeout=60)
    return server.results[0] if server.results else None


def main() -> int:
    server = getter_cost.Server(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{server.server_address[1]}/"
    try:
        stock, why = getter_cost.stock_launch(stock_firefox(), url, server)
        got = camoufox_reading(url, server)
    finally:
        server.shutdown()
    print(f"  stock:    {stock}\n  camoufox: {got}")
    if stock is None or got is None:
        print(f"FAIL: SETUP-INVALID, a browser never reported (stock: {why or 'reported'})")
        return 1
    if list(got["attached"].values()) != list(CONFIG.values()):
        print("FAIL: an attached frame does not answer the identity's values, so nothing was tested")
        return 1
    if stock["attached"]["orientationType"] not in ("landscape-primary", "portrait-primary"):
        print("FAIL: SETUP-INVALID, stock's attached frame answers no desktop orientation")
        return 1
    wrong = {k: v for k, v in got["detached"].items() if v != stock["detached"][k]}
    if wrong:
        print(f"FAIL: a removed frame's window answers {wrong}, stock's {({k: stock['detached'][k] for k in wrong})}")
        return 1
    print("PASS: a removed frame's window answers what stock's does")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
