r"""
Headless Camoufox composites on the GPU the launcher names, as a desktop does.

Stock Firefox headless force-disables hardware compositing and draws every
window with software WebRender, so its 2D canvases are never accelerated: a
page's canvas readback differs from the same GPU's headed Firefox (a gradient
pixel [48,69,67] where stock headed on a GNOME desktop gives [47,68,67]).
headless-gpu-webrender.patch, when the launcher names a render node
(CAMOU_HEADLESS_RENDER_NODE), keeps hardware WebRender:
the widget follows gfxVars instead of forcing software, WebRender's EGL config
asks for pbuffers (an EGL device display has no window configs), and a
headless widget gets RenderCompositorHeadlessGL, which renders into an FBO and
copies it to the widget only for a snapshot listener (Playwright screenshots
and screencast).

The check, for each GPU render node on the host: a bare -headless launch with
it named reports windowLayerManagerType "WebRender" and HW_COMPOSITING,
WEBRENDER and ACCELERATED_CANVAS2D available, with DISPLAY and WAYLAND_DISPLAY
set or not: a desktop's headless browser drew in software while its windows drew
on the GPU. A -headless launch with no node
stays on "WebRender (Software)", as stock headless does, and so does one naming
a GPU that does not open. A host with no GPU (CI's) checks only those two.

macOS and Windows need no node: a -headless launch draws as a window does there,
so it must report what stock Firefox of the same version reports with a window
(--stock <firefox binary>, else downloaded as stock-gpu-parity does). On a host
whose GPU Firefox refuses (hosted Windows) both draw in software, and the guard
proves the GPU process only, not hardware drawing. Headless also runs the GPU process (layers.gpu-process.allow-headless in camoufox.cfg),
which stock headless turns off: without it accelerated canvas and WebGPU are
off there, so a page read CPU-drawn canvas pixels and got no WebGPU adapter.

    python browser/tests/playwright/patches/headless-gpu-webrender.py
"""

import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import Marionette, free_port, marionette_args, marionette_env, resolve_binary, stock_firefox  # noqa: E402

SPEC = Path(__file__).resolve().parent / "headless-software-webgl.py"
FEATURES = ("HW_COMPOSITING", "WEBRENDER", "ACCELERATED_CANVAS2D")

# No host has this many GPUs.
NO_SUCH_NODE = "/dev/dri/renderD191"
JS = """
const done = arguments[arguments.length - 1];
const {Troubleshoot} = ChromeUtils.importESModule("resource://gre/modules/Troubleshoot.sys.mjs");
Troubleshoot.snapshot().then(s => {
  const g = s.graphics, features = {};
  for (const f of (g.featureLog && g.featureLog.features) || [])
    features[f.name] = f.status;
  done({wr: g.windowLayerManagerType, features});
});
"""


# Headless never opens a display, so these need not exist.
DISPLAY = {"DISPLAY": ":0", "WAYLAND_DISPLAY": "wayland-0"}


def graphics(binary: Path, render_node: str | None, display: dict[str, str] | None = None,
             headless: bool = True) -> dict:
    port = free_port()
    profile = tempfile.mkdtemp(prefix="headless-gpu-wr-")
    Path(profile, "user.js").write_text(f'user_pref("marionette.port", {port});\n'
                                        'user_pref("browser.shell.checkDefaultBrowser", false);\n',
                                        encoding="utf-8")
    env = {k: v for k, v in marionette_env().items()
           if k not in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "MOZ_HEADLESS", "LIBGL_ALWAYS_SOFTWARE",
                        "CAMOU_HEADLESS_RENDER_NODE")}
    env.update(display or {})
    if render_node:
        env["CAMOU_HEADLESS_RENDER_NODE"] = render_node
    proc = subprocess.Popen([str(binary), *(["-headless"] if headless else []), "-no-remote", "-profile", profile, *marionette_args(),
                             "about:blank"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                            start_new_session=True)
    try:
        m = Marionette(port)
        m.call("Marionette:SetContext", {"value": "chrome"})
        out = m.call("WebDriver:ExecuteAsyncScript", {"script": JS, "args": []}).get("value")
        m.close()
        return out
    finally:
        proc.kill()
        proc.wait()
        shutil.rmtree(profile, ignore_errors=True)


def render_nodes() -> list[str]:
    import importlib.util
    spec = importlib.util.spec_from_file_location("headless_software_webgl", SPEC)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.render_nodes()


def main() -> int:
    binary = resolve_binary()
    if sys.platform in ("darwin", "win32"):
        def seen(browser: Path, headless: bool) -> dict:
            got = graphics(browser, None, headless=headless)
            return {"compositor": got.get("wr"), **got["features"]}

        got, stock = seen(binary, True), seen(stock_firefox(), False)
        print(f"  headless:             {got}\n  stock with a window:  {stock}")
        if stock["compositor"] is None or stock.get("GPU_PROCESS") != "available":
            print("FAIL: SETUP-INVALID, stock Firefox reports no GPU process with a window on this host")
            return 1
        wrong = [k for k in sorted({*got, *stock}) if got.get(k) != stock.get(k)]
        if wrong:
            print(f"FAIL: headless reports {({k: got.get(k) for k in wrong})}, "
                  f"stock with a window {({k: stock.get(k) for k in wrong})}")
            return 1
        if stock["compositor"] == "WebRender":
            print("PASS: headless composites on the GPU, in the GPU process, as stock does with a window")
        else:
            print(f"PASS: headless runs the GPU process and draws as stock does with a window; this host's GPU is "
                  f"refused to both ({stock['WEBRENDER']}), so hardware drawing is not checked here")
        return 0
    failures = []
    seen = {}
    # What a server or VM with no GPU launches: nothing named, or a node that does not open.
    for name, node in (("no node", None), (NO_SUCH_NODE, NO_SUCH_NODE)):
        for where, display in ((name, None), (f"{name} with a display", DISPLAY)):
            got = seen[where] = graphics(binary, node, display)
            if got.get("wr") != "WebRender (Software)":
                failures.append(f"headless on {where} composites with {got.get('wr')!r}, "
                                "not software WebRender as stock headless does")
    nodes = render_nodes()
    for node in nodes:
        for where, display in ((node, None), (f"{node} with a display", DISPLAY)):
            got = seen[where] = graphics(binary, node, display)
            if got.get("wr") != "WebRender":
                failures.append(f"headless on {where} composites with {got.get('wr')!r}, not WebRender")
            for f in FEATURES:
                if got.get("features", {}).get(f) != "available":
                    failures.append(f"headless on {where}: {f} is {got.get('features', {}).get(f)!r}")
    print(json.dumps({k: {"wr": v.get("wr"), **{f: v.get("features", {}).get(f) for f in FEATURES}}
                      for k, v in seen.items()}, indent=2))
    for f in failures:
        print(f"FAIL: {f}")
    if failures:
        return 1
    if nodes:
        print("PASS: a named GPU composites headless with hardware WebRender and accelerated 2D canvas")
    else:
        print("PASS: headless composites in software; this host has no GPU to check hardware WebRender on")
    return 0


if __name__ == "__main__":
    sys.exit(main())
