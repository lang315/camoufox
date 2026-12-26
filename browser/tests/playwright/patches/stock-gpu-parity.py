"""
Run stock Firefox of the version Camoufox is built from (browser/upstream.sh)
beside Camoufox with an identity claiming this machine, its OS and its GPU, and
diff what a page reads from WebGL and WebGPU where the browser, not the
hardware, decides it.

The launchers build WebGL from fpgen's recordings, which an older Firefox made.
Values the browser decides drift with every upgrade: an extension a backend
exposes on every device, a limit Firefox fixes itself
(webgl-browser-owned-values-follow-firefox in ci/tribal-rules.yml). To tell
them from the hardware's, stock Firefox of the release fpgen's pinned model
mostly recorded runs on the same machine too. A value the two stock releases
report differently is the browser's, and Camoufox must report the new one.
Every other value belongs to the GPU and its driver, and is not compared.

Compared: WebGL1 and WebGL2 supported extensions and getParameter values, where
the two releases differ; the order of the extensions; whether navigator.gpu
and an adapter exist, and the adapter's features and limits. Camoufox claims
the GPU stock reports, with the recorded device of that GPU nearest to stock,
so a machine with a hardware GPU fpgen never recorded fails, by the same exact match of
vendor and renderer strings as the launcher's (utils.plan_rendering, which would turn canvas
noise on there). A software renderer (llvmpipe, Microsoft Basic Render Driver) matches any
GPU in the launcher and is not gated here. One fpgen never recorded on the OS (Microsoft
Basic Render Driver on Windows) cannot be claimed, so the identity is the nearest recorded
device and its renderer string is not compared. The hosted macOS runner fails this guard: its
virtual GPU is spelled 'Apple Inc.' where fpgen has 'Apple', a runner spelling and not a
product bug (a real Apple M1 passes).

Stock Firefox is downloaded from archive.mozilla.org, checked against the
release's SHA256SUMS, whose signature gpg checks against Mozilla's release
signing key, and cached under .ci-work, on Linux, macOS (hdiutil) and Windows
(7-Zip). To use binaries of your own, pass both stock binaries.

    python browser/tests/playwright/patches/stock-gpu-parity.py
    python browser/tests/playwright/patches/stock-gpu-parity.py --stock FIREFOX --recorded-stock FIREFOX
"""

import contextlib
import hashlib
import http.server
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import threading
import urllib.parse
import urllib.request
from collections import Counter
from pathlib import Path
from typing import Any, Dict, List, Optional

import psutil

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import resolve_binary  # noqa: E402

REPO_ROOT = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(REPO_ROOT))
from ci._util import WORK_DIR, read_upstream_sh  # noqa: E402

from camoufox import webgl  # noqa: E402
from camoufox.fingerprints import _FPGEN_OS  # noqa: E402
from camoufox.fpgen_model import load_fpgen  # noqa: E402
from camoufox.host_rendering import has_canvas_placeholder, renders_on_hardware  # noqa: E402
from camoufox.utils import launch_options, resolve_verstr  # noqa: E402

ARCHIVE = "https://archive.mozilla.org/pub/firefox/releases/{version}/"
# Per host: the release file, the directory it unpacks to and the binary inside it.
STOCK_PACKAGES = {
    "Linux": ("linux-{machine}/en-US/firefox-{version}.tar.xz", "firefox", "firefox/firefox"),
    "Darwin": ("mac/en-US/Firefox {version}.dmg", "Firefox.app", "Firefox.app/Contents/MacOS/firefox"),
    "Windows": ("{windows}/en-US/Firefox Setup {version}.exe", "core", "core/firefox.exe"),
}
OS_NAMES = {"Linux": "linux", "Darwin": "macos", "Windows": "windows"}
OS_KEYS = {"linux": "lin", "macos": "mac", "windows": "win"}
CONTEXTS = {"webgl": "webGl", "webgl2": "webGl2"}
# Mozilla Software Releases' primary key, which signs every release's SHA256SUMS:
# https://blog.mozilla.org/security/2026/08/10/updated-gpg-key-for-signing-firefox-and-thunderbird-releases/
MOZILLA_RELEASE_KEY = "14F26682D0916CDD81E37B6D61B7B526D98F0353"

PAGE = b"""<!doctype html><script>
function gl(kind, constants) {
  const c = document.createElement('canvas').getContext(kind);
  if (!c) return null;
  const info = c.getExtension('WEBGL_debug_renderer_info');
  const params = {};
  for (const name of Object.getOwnPropertyNames(constants)) {
    const pname = constants[name];
    if (!/^[A-Z0-9_]+$/.test(name) || typeof pname !== 'number') continue;
    const value = c.getParameter(pname);
    if (value === null || typeof value !== 'object' || ArrayBuffer.isView(value))
      params[pname] = ArrayBuffer.isView(value) ? Array.from(value) : value;
  }
  return {gpu: info && [c.getParameter(info.UNMASKED_VENDOR_WEBGL), c.getParameter(info.UNMASKED_RENDERER_WEBGL)],
          extensions: c.getSupportedExtensions(), params};
}
(async () => {
  const out = {webgl: gl('webgl', WebGLRenderingContext), webgl2: gl('webgl2', WebGL2RenderingContext),
               webgpu: {gpu: !!navigator.gpu}};
  if (navigator.gpu) {
    // An older stock release throws where a newer one answers null (146 on macOS:
    // "WebGPU is disabled by blocklist"); either way the page must still report.
    try {
      const a = await navigator.gpu.requestAdapter();
      out.webgpu.adapter = a && {features: [...a.features].sort(),
          limits: Object.fromEntries(Object.keys(Object.getPrototypeOf(a.limits)).map(k => [k, a.limits[k]]))};
    } catch (e) {
      out.webgpu.adapterError = String(e);
    }
  }
  await fetch('/result', {method: 'POST', body: JSON.stringify(out)});
})();
</script>"""


class Probe(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.server.requested = True
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(PAGE)

    def do_POST(self):
        self.server.result = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        self.send_response(204)
        self.end_headers()
        self.server.done.set()

    def log_message(self, *args):
        pass


def probe(binary: Path, env: Dict[str, str], timeout: float = 120) -> Dict[str, Any]:
    """Load the probe page in `binary` with a throwaway profile. Stock Firefox
    has no Juggler, so no browser here is driven by Playwright."""
    server = http.server.HTTPServer(("127.0.0.1", 0), Probe)
    server.done, server.result, server.requested = threading.Event(), None, False
    threading.Thread(target=server.serve_forever, daemon=True).start()
    profile = tempfile.mkdtemp(prefix="stock-gpu-parity-")
    # The launchers force WebGL on for every identity, so stock gets it too.
    # Stock Firefox updates itself in place, which would change the version the
    # download was verified as and exit the first launch to apply it.
    Path(profile, "user.js").write_text(
        'user_pref("webgl.force-enabled", true);\nuser_pref("app.update.enabled", false);\n', encoding="utf-8")
    url = f"http://127.0.0.1:{server.server_address[1]}/"
    log = Path(profile, "output.log")  # stop_browser deletes it with the profile
    with log.open("wb") as out:
        proc = subprocess.Popen(
            [str(binary), "-headless", "-no-remote", "-profile", profile, url],
            env=env, stdout=out, stderr=subprocess.STDOUT,
        )
    try:
        if not server.done.wait(timeout):
            page = "page requested" if server.requested else "page never requested"
            raise SystemExit(f"{binary} did not report within {timeout}s ({silent_end(proc.poll(), log)}, {page})")
        return server.result
    finally:
        stop_browser(proc, profile)
        server.shutdown()


def silent_end(status: Optional[int], log: Path) -> str:
    """How a launch that reported nothing ended, by its `poll()` status. Prints the end of
    its output, because nothing else says why it was silent (#384)."""
    output = log.read_text(encoding="utf-8", errors="replace")
    print(f"browser output ({len(output)} bytes, last 3000):\n{output[-3000:]}")
    return "still running" if status is None else f"exit status {status}"


def stop_browser(proc: subprocess.Popen, profile: str) -> None:
    """End `proc` and every process of its browser, wait until all are gone, then delete its profile."""
    # Every process of this browser carries the throwaway profile path. The kill is
    # asynchronous, and on Windows a file stays locked while any process that
    # inherited its handle lives, so waiting for `proc` alone is not enough (#452).
    tree = {}
    with contextlib.suppress(psutil.NoSuchProcess):
        tree.update((c.pid, c) for c in psutil.Process(proc.pid).children(recursive=True))
    for other in psutil.process_iter(["cmdline"]):
        if profile in " ".join(other.info["cmdline"] or ()):
            tree[other.pid] = other
    tree.pop(os.getpid(), None)
    for victim in tree.values():
        with contextlib.suppress(psutil.NoSuchProcess):
            victim.kill()
    proc.kill()
    proc.wait()
    _, alive = psutil.wait_procs(tree.values(), timeout=30)
    if alive:
        raise SystemExit(f"still running 30s after kill: {[p.pid for p in alive]}")
    shutil.rmtree(profile, ignore_errors=True)


def ini_version(binary: Path) -> str:
    return resolve_verstr(binary).split("-")[0]


def recorded_version(host_os: str) -> str:
    """The Firefox release fpgen's pinned model mostly recorded on this OS."""
    majors: Counter = Counter()
    for result in load_fpgen().trace(target="navigator.userAgent", browser="Firefox", os=_FPGEN_OS[host_os]):
        if match := re.search(r"Firefox/(\d+)", str(result.value)):
            majors[match.group(1)] += result.probability
    return f"{majors.most_common(1)[0][0]}.0"


def stock_firefox(flag: str, version: str) -> Path:
    """The stock binary passed with `flag`, or the release downloaded once."""
    if flag in sys.argv:
        binary = Path(sys.argv[sys.argv.index(flag) + 1]).resolve()
    else:
        binary = download_stock(version)
    if ini_version(binary) != version:
        raise SystemExit(f"{binary} is Firefox {ini_version(binary)}, not {version}")
    return binary


# Stock Firefox updates itself in place: the app.update.* prefs no longer stop
# it, so a cached 158.0.1 that a guard launched became 159.0 within minutes
# (2026-10-31, .ci-work/stock-firefox/158.0.1 read 159.0 two minutes after its
# download). Only the enterprise policy does.
NO_UPDATE_POLICY = {"policies": {"DisableAppUpdate": True}}


def pin_stock(binary: Path) -> None:
    """Keep the downloaded release at its version: no app update, ever."""
    root = binary.parent.parent / "Resources" if platform.system() == "Darwin" else binary.parent
    policies = root / "distribution" / "policies.json"
    policies.parent.mkdir(exist_ok=True)
    policies.write_text(json.dumps(NO_UPDATE_POLICY), encoding="utf-8")


def download_stock(version: str) -> Path:
    package, unpacked, inside = STOCK_PACKAGES[platform.system()]
    machine = platform.machine()
    package = package.format(
        machine=machine, version=version,
        windows="win64-aarch64" if machine.lower() in ("arm64", "aarch64") else "win64")
    binary = WORK_DIR / "stock-firefox" / version / machine / inside
    if binary.exists():
        if ini_version(binary) == version:
            pin_stock(binary)
            return binary
        # A cache that updated itself is not the release: fetch it again.
        stale = binary.parent.with_name(f"firefox.stale-{os.getpid()}")
        binary.parent.rename(stale)
        shutil.rmtree(stale, ignore_errors=True)
    base = ARCHIVE.format(version=version)
    sums = {name: digest for digest, name in (line.split("  ", 1) for line in signed_sums(base).splitlines())}
    if package not in sums:
        raise SystemExit(f"{base}SHA256SUMS lists no {package}")
    root = WORK_DIR / "stock-firefox" / version / machine
    root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        archive = Path(tmp, Path(package).name)
        digest = hashlib.sha256()
        url = base + urllib.parse.quote(package)
        with urllib.request.urlopen(url, timeout=300) as resp, archive.open("wb") as out:  # noqa: S310
            while chunk := resp.read(1 << 20):
                digest.update(chunk)
                out.write(chunk)
        if digest.hexdigest() != sums[package]:
            raise SystemExit(f"{package}: SHA-256 {digest.hexdigest()} is not the release's {sums[package]}")
        unpack(archive, Path(tmp))
        # Renamed into place last, so an interrupted run leaves nothing cached.
        Path(tmp, unpacked).rename(root / unpacked)
    pin_stock(binary)
    return binary


def unpack(archive: Path, into: Path) -> None:
    """Unpack a verified release file: a tarball, a disk image or the Windows installer."""
    if archive.suffix == ".xz":
        with tarfile.open(archive) as tar:
            tar.extractall(into, filter="data")
    elif archive.suffix == ".dmg":
        mount = into / "mount"
        mount.mkdir()
        subprocess.run(["hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", str(mount), str(archive)],
                       check=True, capture_output=True)
        try:
            subprocess.run(["ditto", str(mount / "Firefox.app"), str(into / "Firefox.app")], check=True)
        finally:
            subprocess.run(["hdiutil", "detach", str(mount)], check=True, capture_output=True)
    else:  # The installer is a 7-Zip archive whose core/ directory is the browser.
        seven_zip = shutil.which("7z") or shutil.which("7zz") or shutil.which("7za")
        if not seven_zip:
            raise SystemExit("7z is required to unpack stock Firefox's Windows installer; install 7-Zip")
        subprocess.run([seven_zip, "x", "-y", f"-o{into}", str(archive), "core"], check=True, capture_output=True)


def signed_sums(base: str) -> str:
    """The release's SHA256SUMS, once gpg finds it signed by Mozilla's release
    key. The KEY file beside it is trusted only through the pinned fingerprint."""
    gpg = shutil.which("gpg")
    if not gpg:
        raise SystemExit("gpg is required to verify stock Firefox's SHA256SUMS; install GnuPG")
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp, "gnupg")
        home.mkdir(mode=0o700)
        for name in ("KEY", "SHA256SUMS", "SHA256SUMS.asc"):
            with urllib.request.urlopen(base + name, timeout=60) as resp:  # noqa: S310
                Path(tmp, name).write_bytes(resp.read())
        # Paths are relative to tmp: the gpg on a Windows runner is Git's msys build,
        # which prefixes the working directory to an absolute Windows path and then
        # cannot open the keyring (measured on a runner, #338).
        subprocess.run(
            [gpg, "--homedir", "gnupg", "--batch", "--quiet", "--import", "KEY"],
            check=True, capture_output=True, cwd=tmp,
        )
        verify = subprocess.run(
            [gpg, "--homedir", "gnupg", "--batch", "--status-fd", "1", "--verify", "SHA256SUMS.asc", "SHA256SUMS"],
            capture_output=True, text=True, cwd=tmp,
        )
        # VALIDSIG ends with the primary key of whichever subkey signed.
        signers = [line.split()[-1] for line in verify.stdout.splitlines() if line.startswith("[GNUPG:] VALIDSIG ")]
        if verify.returncode or signers != [MOZILLA_RELEASE_KEY]:
            raise SystemExit(f"{base}SHA256SUMS is not signed by Mozilla's release key:\n{verify.stdout}{verify.stderr}")
        return Path(tmp, "SHA256SUMS").read_text(encoding="utf-8")


def flatten(output: Dict[str, Any]) -> Dict[str, Any]:
    """One value per supported extension and per getParameter answer."""
    flat: Dict[str, Any] = {}
    for context in CONTEXTS:
        webgl_output = output.get(context) or {"extensions": [], "params": {}}
        flat.update({f"{context} {extension}": True for extension in webgl_output["extensions"]})
        flat.update({f"{context} {pname}": value for pname, value in webgl_output["params"].items()})
    return flat


def nearest_device(target_os: str, gpu: List[str], stock: Dict[str, Any]) -> Dict[str, Any]:
    """The device fpgen recorded behind this GPU that stock agrees with most,
    as the launchers configure it: a fixed choice where a draw would vary.

    A software renderer fpgen never recorded on this OS (Microsoft Basic Render
    Driver on Windows) has no devices of its own; the launcher draws one from the OS."""
    gpus = [tuple(gpu)] if tuple(gpu) in webgl.firefox_gpus(target_os) else sorted(webgl.firefox_gpus(target_os))
    devices = [device for recorded in gpus for device in webgl.recorded_devices(target_os, *recorded)]

    def disagreements(device: Dict[str, Any]) -> int:
        recorded = flatten({
            context: {"extensions": device[f"{prefix}:supportedExtensions"], "params": device[f"{prefix}:parameters"]}
            for context, prefix in CONTEXTS.items()
            if f"{prefix}:parameters" in device
        })
        # A value stock reports and the device lacks counts too: a device without WebGL2
        # records fewer values and would otherwise look closest to a stock that has it.
        return sum(stock.get(key) != recorded.get(key) for key in stock.keys() | recorded.keys())

    return min(devices, key=disagreements)


def main() -> int:
    version = read_upstream_sh()["version"]
    host_os = OS_NAMES[platform.system()]
    target_os = OS_KEYS[host_os]
    camoufox = Path(sys.argv[sys.argv.index("--binary") + 1]).resolve() if "--binary" in sys.argv else resolve_binary()
    if ini_version(camoufox) != version:
        raise SystemExit(f"{camoufox} is Firefox {ini_version(camoufox)}; browser/upstream.sh pins {version}")
    stock = stock_firefox("--stock", version)
    recorded = stock_firefox("--recorded-stock", recorded_version(host_os))
    print(f"Camoufox: {camoufox}\nStock:    {stock}\nRecorded: {recorded}")

    stock_out = probe(stock, dict(os.environ))
    recorded_out = probe(recorded, dict(os.environ))
    gpu = (stock_out["webgl"] or {}).get("gpu")
    # The launcher's own test (utils.plan_rendering): a software renderer matches any GPU, a
    # hardware one must be a recorded GPU or the launch turns canvas noise on.
    if not gpu or (renders_on_hardware(tuple(gpu)) and tuple(gpu) not in webgl.firefox_gpus(target_os)):
        print(f"FAIL: host GPU {gpu} was never recorded by fpgen for {host_os}: this guard needs a recorded GPU.")
        print(f"      Recorded for {host_os}: {sorted(map(tuple, webgl.firefox_gpus(target_os)))}")
        return 1
    stock_flat = flatten(stock_out)
    # Without webGl:vendor/renderer the launcher claims the host's own GPU or
    # software renderer, through the path a real launch takes, and keeps the
    # device's tables.
    device = nearest_device(target_os, gpu, stock_flat)
    claims_host = tuple(gpu) in webgl.firefox_gpus(target_os)
    # A software renderer fpgen never recorded cannot be claimed (webgl_for_gpu refuses it), so the
    # device's pair is named, and the launcher covers the canvas for a named GPU.
    tables = {
        k: v for k, v in device.items()
        if k.startswith(("webGl:", "webGl2:")) and not k.endswith(("vendor", "renderer"))
    }
    named = () if claims_host else ("webGl:vendor", "webGl:renderer")
    pinned = {**tables, **{k: v for k, v in device.items() if k in named}}
    options = launch_options(
        os=host_os, headless=True, executable_path=str(camoufox), config=pinned, i_know_what_im_doing=True
    )
    camoufox_out = probe(camoufox, {k: str(v) for k, v in options["env"].items()})

    failures: List[str] = []
    camoufox_gpu = (camoufox_out["webgl"] or {}).get("gpu")
    if claims_host:
        if camoufox_gpu != gpu:
            print(f"    [FAIL] Camoufox claims {camoufox_gpu}, not {gpu}")
            failures.append("claimed GPU")
    else:
        # Reading back the pair just pinned would prove nothing, and naming a GPU covers the canvas by itself
        # (plan_rendering skips the host for a named one), so `options` cannot say what the launcher decides
        # here. A launch with the tables alone, which is what a real launch on this host is, can: it probes
        # the host and covers the canvas for a renderer fpgen never recorded.
        print(f"    claimed GPU: not measured, host renderer {gpu[1]} is not recorded for {target_os}; "
              "vendor/renderer pinned to the device pair")
        real = launch_options(
            os=host_os, headless=True, executable_path=str(camoufox), config=tables, i_know_what_im_doing=True
        )
        if not has_canvas_placeholder(real["firefox_user_prefs"]):
            print("    [FAIL] the launcher left the canvas uncovered for an unrecorded host renderer")
            failures.append("canvas cover")
    recorded_flat, camoufox_flat = flatten(recorded_out), flatten(camoufox_out)
    for key in sorted(set(stock_flat) | set(recorded_flat)):
        new, old, got = stock_flat.get(key), recorded_flat.get(key), camoufox_flat.get(key)
        if new != old and not (not claims_host and key.endswith(" 7937")):
            print(f"    [{'ok  ' if got == new else 'FAIL'}] {key}: stock {new}, recorded release {old}, Camoufox {got}")
            if got != new:
                failures.append(key)
    for context in CONTEXTS:
        stock_exts = (stock_out[context] or {}).get("extensions", [])
        camoufox_exts = (camoufox_out[context] or {}).get("extensions", [])
        if [e for e in stock_exts if e in camoufox_exts] != [e for e in camoufox_exts if e in stock_exts]:
            print(f"    [FAIL] {context} extension order: stock {stock_exts}, Camoufox {camoufox_exts}")
            failures.append(f"{context} extension order")
    if stock_out["webgpu"] != camoufox_out["webgpu"]:
        print(f"    [FAIL] WebGPU: stock {stock_out['webgpu']}, Camoufox {camoufox_out['webgpu']}")
        failures.append("WebGPU")

    print()
    if failures:
        print(f"FAIL: {len(failures)} browser-owned difference(s) from stock Firefox {version}: {', '.join(failures)}")
        return 1
    print(f"PASS: WebGL and WebGPU follow stock Firefox {version} on {gpu[1]}.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
