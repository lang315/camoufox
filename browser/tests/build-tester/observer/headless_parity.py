"""Does a page's code read other fingerprint surfaces, or contact other hosts, headless
than headful? Two loads launched as the Python launcher launches them, one drawn
identity, CAMOU_OBSERVE=1, the records read back over Marionette. See docs/observer/README.md.

    python headless_parity.py [--binary BIN]                  # the local page
    python headless_parity.py --live URL --out FILE.json      # one load per side

Exit codes: 0 PASS, 1 FAIL, 3 UNMEASURED.
"""
import argparse
import copy
import json
import os
import random
import re
import secrets
import socket
import sys
import time
from pathlib import Path

import harness

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[3]
EXIT = {"PASS": 0, "FAIL": 1, "UNMEASURED": 3}
SETTLE = 8  # seconds: the page's scripts, the observer's 500 ms drain and its IPC

# What the launcher itself changes between the display modes: the display it draws
# on and, beside a real monitor only, the screen and window it fits to it. The
# identity (fingerprint, seeds, GPU, fonts) must not differ.
_DISPLAY_DIFFERENCES = re.compile(r"^env:(DISPLAY|GDK_BACKEND|WAYLAND_DISPLAY|MOZ_ENABLE_WAYLAND)$")
_GEOMETRY_DIFFERENCES = re.compile(
    r"^config:(screen\.(width|height|availWidth|availHeight|availLeft|availTop)"
    r"|window\.(outerWidth|outerHeight|innerWidth|innerHeight|screenX|screenY))$"
)
# What the screen size seeds (identity_seed): these follow a screen that differs.
_SCREEN_SEEDED = re.compile(r"^(config:(fonts|voices|mediaDevices:.+|webGl2?:.+)|prefs:webgl\.enable-webgl2)$")
# What the readout adds to the shipped launch; every output lists it.
ADDED_TO_THE_SHIPPED_LAUNCH = [
    "env CAMOU_OBSERVE=1",
    "one identity drawn with generate_fingerprint() and passed as fingerprint= to both sides",
    "the global random seeded alike before both launches (canvas seed, window position)",
    "args --marionette and env MOZ_REMOTE_ALLOW_SYSTEM_ACCESS=1: Marionette listens beside Juggler",
    "prefs marionette.port and remote.prefs.recommended=false, so Marionette changes no other pref",
    "a Marionette session opened after the page settled, to read the observer",
]


def _differences(headful, headless):
    """Names (kind:key) whose values differ between two launches."""
    names = []
    for kind in ("config", "env", "prefs", "options"):
        a, b = headful["launch"].get(kind, {}), headless["launch"].get(kind, {})
        missing = object()
        names += [f"{kind}:{k}" for k in sorted(set(a) | set(b)) if a.get(k, missing) != b.get(k, missing)]
    return names


def screen_floor():
    """The smallest screen the launcher draws for the host's OS."""
    from camoufox.fingerprints import MAC_SCREEN_FLOOR, MODERN_SCREEN_FLOOR

    return MAC_SCREEN_FLOOR if host_os() == "macos" else MODERN_SCREEN_FLOOR


def _small_monitor(monitor, differences, unexplained):
    """The reason when the headful monitor made the launcher draw two identities, else None."""
    if not (monitor and unexplained and all(_SCREEN_SEEDED.match(d) for d in unexplained)
            and {"config:screen.width", "config:screen.height"} & set(differences)):
        return None
    floor = screen_floor()
    if all(size >= least for size, least in zip(monitor, floor)):
        return None
    return ("the headful monitor is {}x{}, below the launcher's screen floor of {}x{}: headful, the screen is "
            "cut to the monitor, and the screen size seeds what differs ({}). Use a monitor of at least the "
            "floor.".format(*monitor, *floor, ", ".join(unexplained)))


def compare(headful, headless):
    """The verdict on two side records: {"reason": str|None, "surfaces": {(site, name)},
    "hosts": {host}, "launch": {"config": {}, "env": {}, "prefs": {}, "options": {}}} and, on a
    headful side drawn on a real monitor, "monitor": (width, height)."""
    reasons = []
    for name, record in (("headful", headful), ("headless", headless)):
        if record["reason"]:
            reasons.append(f"{name}: {record['reason']}")
        elif not record["surfaces"]:
            reasons.append(f"{name}: recorded no surface")
    differences = _differences(headful, headless)
    fitted = bool(headful.get("monitor"))
    unexplained = [d for d in differences if not (
        _DISPLAY_DIFFERENCES.match(d) or fitted and _GEOMETRY_DIFFERENCES.match(d))]
    cause = _small_monitor(headful.get("monitor"), differences, unexplained)
    if cause:
        reasons.append(cause)
    elif unexplained:
        reasons.append("launched with differences beyond the display mode: " + ", ".join(unexplained))
    only = {
        "surfaces_only_headful": sorted(headful["surfaces"] - headless["surfaces"]),
        "surfaces_only_headless": sorted(headless["surfaces"] - headful["surfaces"]),
        "hosts_only_headful": sorted(headful["hosts"] - headless["hosts"]),
        "hosts_only_headless": sorted(headless["hosts"] - headful["hosts"]),
    }
    if reasons:
        verdict = "UNMEASURED"
    elif only["surfaces_only_headful"] or only["surfaces_only_headless"]:
        verdict = "FAIL"
    else:
        verdict = "PASS"
    return {
        "verdict": verdict,
        "reasons": reasons,
        **only,
        "launcher_differences": [d for d in differences if d not in unexplained],
        "unexplained_differences": unexplained,
    }


def host_os():
    return {"win32": "windows", "darwin": "macos"}.get(sys.platform, "linux")


def headful_mode():
    """What the headful side passes as headless=."""
    return "virtual" if host_os() == "linux" else False


def draw_identity():
    """One fingerprint of the host's OS, bounded to the monitor as a headful launch bounds it."""
    from camoufox.fingerprints import generate_fingerprint
    from camoufox.utils import get_screen_cons

    screen = get_screen_cons(False) if headful_mode() is False else None
    if screen and screen.max_height >= screen.max_width:
        screen = None  # a portrait monitor bounds no draw (launch_options)
    return generate_fingerprint(screen=screen, os=host_os())


def _record_launch(opts):
    env = opts.get("env", {})
    chunks = sorted((int(k.rsplit("_", 1)[1]), v) for k, v in env.items() if k.startswith("CAMOU_CONFIG_"))
    return {
        "config": json.loads("".join(v for _, v in chunks) or "{}"),
        "env": {k: v for k, v in env.items() if not k.startswith(("CAMOU_CONFIG_", "CAMOU_PREFS_"))},
        # The port is free-picked per side.
        "prefs": {k: v for k, v in opts.get("firefox_user_prefs", {}).items() if k != "marionette.port"},
        "options": {k: v for k, v in opts.items() if k not in ("env", "firefox_user_prefs", "headless")},
    }


def sets_of(rows, addons):
    """compare()'s surfaces and hosts from the observer's rows. An add-on's own pages are
    not the page's code, and their origin differs per profile: `addons` ({host: add-on id})
    are left out of the surfaces. Their requests stay, reported like any host."""
    surfaces = {(row["key"]["site"], harness.SURFACE_NAMES.get(int(k), k))
                for row in rows if row["key"]["site"] not in addons for k in row["surfaces"]}
    return surfaces, {r["host"] for row in rows for r in row["requests"]}


_ADDONS_JS = ("return Object.fromEntries(arguments[0]"
              ".map(h => [h, WebExtensionPolicy.getByHostname(h)?.id]).filter(([, id]) => id));")


def _free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def _read_observer(port):
    """The Collector's rows and which of their sites are add-ons, from chrome context. about:observer loads in the parent
    process, which Juggler cannot drive."""
    from marionette_driver.marionette import Marionette

    marionette = Marionette(host="127.0.0.1", port=port)
    marionette.start_session()
    try:
        with marionette.using_context("chrome"):
            raw = marionette.execute_script(harness.SNAPSHOT_JS)
            if raw.startswith("ERR:"):
                raise RuntimeError(raw)
            rows = json.loads(raw)
            addons = marionette.execute_script(_ADDONS_JS, script_args=[[r["key"]["site"] for r in rows]])
    finally:
        marionette.delete_session()
    return rows, addons


def measure(url, headless, fingerprint, seed, binary=None, settle=SETTLE, redact=False):
    """One side: launch, load `url`, read the observer. Returns a compare() record,
    with the raw rows. `redact` keeps URLs out of a failure's reason."""
    from camoufox import sync_api
    from camoufox.utils import get_screen_cons

    record = {"reason": None, "surfaces": set(), "hosts": set(), "rows": [], "addons": {}, "launch": {}}

    def why(stage, e):
        detail = "" if redact else ": " + str(e).split("\n")[0]
        return f"{stage}: {type(e).__name__}{detail}"

    if headless is False:
        screen = get_screen_cons(False)
        if screen:
            record["monitor"] = (screen.max_width, screen.max_height)
        elif sys.platform == "win32":
            record["reason"] = "no desktop to draw a headful window on"
            return record

    launch_options = sync_api.launch_options

    def recording(**kwargs):
        opts = launch_options(**kwargs)
        record["launch"] = _record_launch(opts)
        return opts

    stage = "launch failed"
    port = _free_port()
    sync_api.launch_options = recording
    try:
        random.seed(seed)
        with sync_api.Camoufox(
            headless=headless,
            fingerprint=fingerprint,
            env={**os.environ, "CAMOU_OBSERVE": "1", "MOZ_REMOTE_ALLOW_SYSTEM_ACCESS": "1"},
            args=["--marionette"],
            firefox_user_prefs={"marionette.port": port, "remote.prefs.recommended": False},
            executable_path=binary,
        ) as browser:
            stage = "did not load"
            page = browser.new_page()
            response = page.goto(url, wait_until="load", timeout=60_000)
            if response is None or not response.ok:
                record["reason"] = f"did not load: HTTP {response.status if response else 'no response'}"
                return record
            time.sleep(settle)
            stage = "could not read the observer"
            record["rows"], record["addons"] = _read_observer(port)
    except Exception as e:  # any failure is UNMEASURED, never a pass
        record["reason"] = why(stage, e)
        return record
    finally:
        sync_api.launch_options = launch_options

    record["surfaces"], record["hosts"] = sets_of(record["rows"], record["addons"])
    return record


def run(url_headful, url_headless, binary=None, settle=SETTLE, redact=False):
    """Both sides, headful first. Returns (result, headful record, headless record)."""
    fingerprint, seed = draw_identity(), secrets.randbits(32)
    sides = [
        measure(url, mode, copy.deepcopy(fingerprint), seed, binary=binary, settle=settle, redact=redact)
        for url, mode in ((url_headful, headful_mode()), (url_headless, True))
    ]
    return (compare(*sides), *sides)


def report(result, headful, headless):
    """The details: sites, surface names, hosts and config key names. No values, no URLs."""
    return {
        **result,
        "surfaces_headful": sorted(headful["surfaces"]),
        "surfaces_headless": sorted(headless["surfaces"]),
        "hosts_headful": sorted(headful["hosts"]),
        "hosts_headless": sorted(headless["hosts"]),
        "monitor": headful.get("monitor"),
        "addons_left_out": sorted({*headful["addons"].values(), *headless["addons"].values()}),
        "added_to_the_shipped_launch": ADDED_TO_THE_SHIPPED_LAUNCH,
    }


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--binary", default=os.environ.get("CFX_BIN"), help="default: the launcher's own build")
    parser.add_argument("--live", metavar="URL", help="a real site, one load per side (never in CI)")
    parser.add_argument("--out", type=Path, help="where --live writes the details, outside this repository")
    args = parser.parse_args(argv)

    if args.live:
        if os.environ.get("CI"):
            parser.error("--live does not run in CI")
        if not args.out or args.out.resolve().is_relative_to(REPO):
            parser.error("--live needs --out naming a file outside this repository")
        result, headful, headless = run(args.live, args.live, binary=args.binary, redact=True)
        args.out.write_text(json.dumps(report(result, headful, headless), indent=2))
    else:
        with harness.serve(HERE) as port:
            url = f"http://127.0.0.1:{port}/headless_parity.html"
            result, headful, headless = run(url, url, binary=args.binary)
        print(json.dumps(report(result, headful, headless), indent=2))
    counts = {k: len(v) for k, v in result.items() if k != "verdict"}
    print(result["verdict"], json.dumps(counts))
    return EXIT[result["verdict"]]


if __name__ == "__main__":
    sys.exit(main())
