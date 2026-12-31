#!/usr/bin/env python3
"""Patch-guard gates: browser/tests/playwright/patches/*.py, one standalone guard per shipped behaviour.

Whether the patches *apply* is the build's job (browser/scripts/patch.py fails it).
These check that what they do still works in the built browser -- the most
direct evidence that a Firefox bump did not quietly neuter a patch that still
applies cleanly, which is the failure mode a compile check cannot catch.

The guards fall into three groups, each its own suite and CI job:

  spoofing    a spoofed value still reaches the page and holds together
  automation  Playwright stays invisible to the page and never deadlocks it
  parity      what a page, or the OS, can observe matches stock Firefox

Each guard is a standalone script exiting 0 or 1. Policy allows zero failures.
Every guard belongs to exactly one group (ci/tests checks this), so a new one
cannot be left out of CI.

Run:
    python3 -m ci.run_patch_guards --binary /path/to/camoufox-bin
    python3 -m ci.run_patch_guards --binary /path/to/camoufox-bin --group automation
"""

from __future__ import annotations

import argparse
import os
import sys
from pathlib import Path
from typing import Dict, List, Optional, Tuple

import psutil

from . import results as evidence
from ._util import EVIDENCE_DIR, REPO_ROOT, log, run

GUARD_DIR = REPO_ROOT / "browser" / "tests" / "playwright" / "patches"


GROUPS: Dict[str, Tuple[str, ...]] = {
    "spoofing": (
        "animation-timing",
        "audio-matches-stock",
        "baseline-protections",
        "canvas-spoofing",
        "context-app-version",
        "context-hevc",
        "context-list-every-process",
        "context-font-local-routes",
        "context-http-user-agent",
        "context-lists-across-processes",
        "context-os-system-font",
        "cpu-vendor-estimates",
        "default-font-sizes",
        "detached-window-stock-values",
        "display-scale-resolution",
        "emoji-fallback-font-faces",
        "fingerprint-setter-seal",
        "font-alias-allowlist",
        "generic-monospace-launch-mask",
        "fallback-miss-while-cmaps-load",
        "legacy-family-names-first-measure",
        "local-font-source",
        "headless-claimed-screen",
        "headless-gnome-look",
        "ipv4-only-network",
        "locale-explicit-names",
        "media-devices-coherence",
        "native-line-break",
        "navigation-preconnect-proxied",
        "offscreen-webgl2-follows-canvas",
        "spoofed-voice-speaks",
        "startup-prefs",
        "startup-size-frame-extents",
        "system-font-alias-stall",
        "system-ui-font-spoofing",
        "timezone-local-time",
        "timezone-stable",
        "touchscreen-digitizer",
        "video-frame-canvas-protection",
        "webgl-live-state",
        "webgl-renderer-pair",
        "webgl-spoofed-limit-cost",
        "webauthn-client-capabilities",
        "webrtc-context-ip",
        "webrtc-port-range",
        "worker-config-reads",
        # Beyond worker-config-reads: the worker's userAgent, and the launch-level context's worker.
        "worker-navigator-spoofing",
    ),
    "automation": (
        "about-pages-load",
        "addons-install-once",
        "closed-page-released",
        "context-process-isolation",
        "debug-logging-off",
        "download-options-legacy-interceptor",
        "driver-stack-frames",
        "extension-startup-gc",
        "fonts-ready-driver",
        "force-scope-access",
        "humanize",
        "idle-window-trim",
        "input-ack-backstop",
        "isolated-evaluate",
        "long-press-no-link-preview",
        "main-world-eval",
        "main-world-eval-globals",
        "main-world-init-script",
        "mouse-boundary-sweep",
        "near-edge-mouse-deadlock",
        "new-page-context-close",
        "noop-mousemove-deadlock",
        "occluded-window-active",
        "pointer-lock-offscreen",
        "screencast-follows-scroll",
        "screenshot-canvas-release",
        "socks5-proxy-auth",
        "tab-switch-budget",
        "tracing-frame-snapshots",
        "trusted-events",
        "ubo-lists-frozen",
        "ubo-speculative-loading",
        "viewport-fractional-scale",
        "ubo-seeded-start",
        "visible-automation-cues",
        "webdriver-bidi-tabs",
        "worker-promise-attach",
    ),
    "parity": (
        "bare-launch-host-fonts",
        "certificate-revocations",
        "claimed-names-draw",
        "contentaccessible-parity",
        "context-proxy-browser-traffic",
        "css-device-size-fractional",
        "driven-bfcache",
        "driven-click-count",
        "driven-cross-site-frames",
        "driven-drag-gtk",
        "driven-empty-error",
        "driven-evaluate-globals",
        "driven-fill-paste",
        "driven-global-order",
        "driven-input-timestamp-grid",
        "driven-key-repeat",
        "driven-move-coalescing",
        "driven-move-device-pixels",
        "driven-page-real-focus",
        "driven-right-click-order",
        "driven-wheel-notches",
        "driven-wheel-notches-macos",
        "enterprise-policies",
        "firefox-version-pin",
        "getter-cost-parity",
        "gfx-probes-packaged",
        "gnome-window-frame-headless",
        "headless-gpu-webrender",
        "headless-software-webgl",
        "home-directory-hidden",
        "juggler-initial-blank-context",
        "juggler-input-gate",
        "nimbus-without-normandy",
        "no-background-traffic",
        "playwright-window-size",
        "pointer-lock-unadjusted",
        "popup-blocker-parity",
        "popup-covered-click",
        "popup-window-size",
        "release-rollouts",
        "screenshot-leaves-page",
        "search-service-init",
        "startup-size-hold-yields",
        "stock-gpu-parity",
        "stock-parity-probes",
        "system-font-size-windows",
        "tracking-protection-lists",
        "update-url-firefox-version",
        "viewport-no-rdm",
        "virtual-display-window-visible",
        "webauthn-uvpaa-macos",
        "windows-bundled-font-table",
        "windows-crt-math",
        "windows-exe-manifest",
        "windows-keyboard",
        "windows-window-frame-headless",
    ),
}


# Guards that need Linux tooling the guard itself cannot supply elsewhere:
# A guard is Linux-only when its subject is: ipv4-only-network builds a
# network namespace (unshare, ip), the two WebGL guards start headless="virtual"
# (Xvfb), occluded-window-active is X11 window occlusion, pointer-lock-offscreen
# is nsWindowX11.cpp (GTK/X11 only), windows-keyboard drives GTK with xdotool,
# virtual-display-window-visible is the virtual display (Xvfb, Linux only),
# driven-drag-gtk is a GTK drag session, headless-software-webgl is Mesa's
# EGL rasterizer, css-device-size-fractional needs two Xvfb displays of fixed
# sizes (a hosted Windows monitor is 1024 px wide), startup-size-frame-extents
# plays an X11 window manager setting _NET_FRAME_EXTENTS, emoji-fallback-font-faces
# counts the mapped font files in /proc/<pid>/maps, headless-claimed-screen runs half
# its arms on the virtual display, home-directory-hidden is about ~/.mozilla, the
# legacy home Firefox looks for on Linux, and gnome-window-frame-headless is the GTK
# build's headless widget; font-alias-allowlist reads what fontconfig substitutes.
# A guard that needs Xvfb only for a display is not here: it runs on the host's
# display elsewhere. On any other platform the runner does not run a Linux-only
# guard and counts it apart from the passes; on Linux a missing prerequisite
# still fails. The set lives here, not in each guard, so the runner can decide
# without starting the script and the list is read in one place beside GROUPS.
LINUX_ONLY = frozenset({
    "ipv4-only-network", "webgl-live-state", "webgl-renderer-pair",
    "occluded-window-active", "pointer-lock-offscreen",
    "virtual-display-window-visible", "driven-drag-gtk", "headless-software-webgl",
    "css-device-size-fractional", "startup-size-frame-extents",
    "emoji-fallback-font-faces", "headless-claimed-screen", "home-directory-hidden",
    "gnome-window-frame-headless", "font-alias-allowlist",
})

# Guards that do not run on one platform for a reason of that platform, counted
# apart from the passes with the reason in the log. windows-keyboard compares a
# Windows identity with Windows' keyboard, which a Windows host has natively, and
# on a macOS host runs its caret arm alone (the rest is GTK); driven-wheel-notches-macos
# needs a macOS identity, and no recorded Mac screen fits a hosted Windows (1366x768) or
# macOS (1280x720) display: the identity's screen would be capped to it (#677).
# ubo-seeded-start needs the filter-list selfie that a Linux build generates; it is added
# to a Windows or macOS package at release, after these guards, and extension-startup-gc
# measures the garbage that reading it leaves. timezone-local-time sets the host's zone
# through TZ, which Windows' C runtime does not read as an IANA name, and
# download-options-legacy-interceptor speaks Juggler over inherited descriptors 3 and 4.
_NO_MACOS_ON = {
    "darwin": "a hosted macOS display, 1280x720, fits no recorded Mac screen, so an identity's screen is capped to it",
    "win32": "no recorded Mac screen fits a hosted Windows display, so the identity's screen would be capped to it",
}
_NO_SEED = "a build of this OS has no uBlock Origin selfie until the release adds the one a Linux build generated"

_WINDOWS_FONTS = "only a Windows browser builds its bundled fonts from the table"

NOT_ON = {
    "linux": {
        "windows-bundled-font-table": _WINDOWS_FONTS,
    },
    "darwin": {
        "windows-bundled-font-table": _WINDOWS_FONTS,
        "system-font-alias-stall":
            "its count reads the host's font universe, and its ratio alone cannot go red on this host",
        "driven-wheel-notches-macos": _NO_MACOS_ON["darwin"],
        "ubo-seeded-start": _NO_SEED,
        "extension-startup-gc": _NO_SEED,
        "headless-gnome-look": "macOS is not measured (#883)",
    },
    "win32": {
        "windows-keyboard": "a Windows host has the Windows keyboard natively, so there is nothing to compare",
        "driven-wheel-notches-macos": _NO_MACOS_ON["win32"],
        "ubo-seeded-start": _NO_SEED,
        "extension-startup-gc": _NO_SEED,
        "download-options-legacy-interceptor": "it wires Juggler's pipe with fcntl, which Windows does not have",
        "timezone-local-time": "it sets the host's zone through TZ, which Windows does not read as an IANA name",
    },
}


def not_applicable_reason(stem: str, platform: str) -> Optional[str]:
    """Why a guard does not run on `platform`, or None when it does."""
    if stem in LINUX_ONLY and not platform.startswith("linux"):
        return "it is Linux-only by subject"
    return NOT_ON.get(platform, {}).get(stem)


# These guards draw a macOS identity beside others. Where no recorded Mac screen fits the
# display, the guard is told to leave that one out and runs the rest (#517).
DRAWS_MACOS = frozenset({"driven-click-count", "driven-input-timestamp-grid", "driven-key-repeat",
                         "driven-move-device-pixels", "driven-right-click-order"})


def skipped_identity(stem: str, platform: str) -> Optional[str]:
    """The identity a guard leaves out on `platform` (CAMOUFOX_GUARD_SKIP_OS), or None."""
    return "macos" if stem in DRAWS_MACOS and platform in _NO_MACOS_ON else None


def guard_env(binary: Path) -> Dict[str, str]:
    """What a guard runs with, on top of this process's environment."""
    return {
        "CAMOUFOX_EXECUTABLE_PATH": str(binary),
        # The guards drive the browser through the Python package, which resolves
        # the binary from this variable rather than a packaged install.
        "PYTHONPATH": os.pathsep.join(
            filter(None, [str(REPO_ROOT / "python" / "src"), os.environ.get("PYTHONPATH", "")])
        ),
        # A Windows runner's stdout is cp1252, so a guard that prints a font name
        # like Heiti-간체 crashed before its FAIL lines; escapes read in any locale.
        "PYTHONIOENCODING": "ascii:backslashreplace",
    }


def gate_name(group: Optional[str]) -> str:
    """patch_guards for the whole set, patch_guards_<group> for one group."""
    return f"patch_guards_{group}" if group else "patch_guards"


def guards() -> List[Path]:
    """Every guard script. helpers.py is a library, not a guard."""
    return sorted(p for p in GUARD_DIR.glob("*.py") if p.name != "helpers.py")


def leftover_browsers(binary: Path) -> List[str]:
    """Processes of the browser still running after a guard, with CPU seconds.

    Guards share one runner. A browser a guard failed to close keeps its
    content processes -- and any spinning workers -- alive into every later
    guard, which then sees a slower machine than it was written for. Content
    processes run from the binary's own directory on every OS (beside it on
    Linux and Windows, inside the .app on macOS), so that directory is the
    match. psutil is already a CI requirement and reads /proc, the macOS
    process table and the Windows API alike.
    """
    root = binary.resolve().parent
    found, readable = [], 0
    for proc in psutil.process_iter():
        try:
            exe, cpu = proc.exe(), proc.cpu_times()
        except (psutil.NoSuchProcess, psutil.AccessDenied):
            continue  # gone since listed, or another user's: never ours
        readable += 1
        if exe and Path(exe).is_relative_to(root):
            found.append(f"pid {proc.pid} cpu {cpu.user + cpu.system:.1f}s")
    if not readable:
        raise RuntimeError("could not read any process's executable, so no leftover could be seen")
    return found


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument("--evidence-dir", type=Path, default=EVIDENCE_DIR)
    parser.add_argument("--timeout", type=int, default=600, help="per guard")
    parser.add_argument("--only", nargs="*", help="run only these guard names")
    parser.add_argument("--group", choices=sorted(GROUPS), help="run one group (default: all)")
    args = parser.parse_args(argv)

    from ._pytest import built_binary

    result = evidence.GateResult(gate=gate_name(args.group))
    binary = args.binary or built_binary()
    if not binary.exists():
        result.note(f"no built binary at {binary}")
        result.finish(evidence.ERROR).save(args.evidence_dir)
        return 1

    env = guard_env(binary)

    selected = [
        g for g in guards()
        if (not args.only or g.stem in args.only)
        and (not args.group or g.stem in GROUPS[args.group])
    ]
    if not selected:
        result.note("no guards found -- browser/tests/playwright/patches/ is empty or the filter matched nothing")
        result.finish(evidence.ERROR).save(args.evidence_dir)
        return 1

    failed: List[str] = []
    not_applicable: List[str] = []
    for guard in selected:
        reason = not_applicable_reason(guard.stem, sys.platform)
        if reason:
            result.record(f"patches/{guard.name}", evidence.NOT_APPLICABLE)
            not_applicable.append(guard.name)
            log(f"  - {guard.name} not applicable on {sys.platform}: {reason}")
            continue
        skipped = skipped_identity(guard.stem, sys.platform)
        if skipped:
            result.note(f"{guard.name}: its {skipped} identity not applicable on {sys.platform}")
            log(f"  - {guard.name}: its {skipped} identity not applicable on {sys.platform}: "
                f"{_NO_MACOS_ON[sys.platform]}")
        proc = run([sys.executable, str(guard)], cwd=REPO_ROOT, timeout=args.timeout,
                   env={**env, "CAMOUFOX_GUARD_SKIP_OS": skipped} if skipped else env)
        outcome = evidence.PASS if proc.ok else evidence.FAIL
        result.record(f"patches/{guard.name}", outcome)
        if not proc.ok:
            failed.append(guard.name)
            tail = proc.combined().strip().splitlines()[-6:]
            result.note(f"{guard.name} failed ({proc.code}): " + " | ".join(t.strip() for t in tail))
            # The note keeps six lines; the job log gets all of it.
            log(f"  ✗ {guard.name} output:\n{proc.combined().strip()}")
        else:
            log(f"  ✓ {guard.name}")
        leftovers = leftover_browsers(binary)
        if leftovers:
            log(f"  {guard.name} left {len(leftovers)} browser processes running: {', '.join(leftovers)}",
                level="WARN")

    ran = len(selected) - len(not_applicable)
    passed = ran - len(failed)
    result.note(f"{passed}/{ran} guards passed, {len(not_applicable)} not applicable on {sys.platform}")
    if not ran:
        result.note(f"no guard ran on {sys.platform}: every selected guard is Linux-only")
    status = evidence.PASS if ran and not failed else evidence.FAIL
    result.finish(status).save(args.evidence_dir)
    return 0 if status == evidence.PASS else 1


if __name__ == "__main__":
    sys.exit(main())
