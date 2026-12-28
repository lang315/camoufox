"""
Shared helpers for patch verification tests.
"""

from contextlib import asynccontextmanager


@asynccontextmanager
async def launch_camoufox(os: str = "macos", headless: bool = True):
    """
    Launch Camoufox with a random preset.

    Yields (page, fingerprint_config) — the config dict lets tests check
    what values were sent to the browser.
    """
    from camoufox.async_api import AsyncCamoufox
    from camoufox.fingerprints import generate_context_fingerprint, get_random_preset

    fp = generate_context_fingerprint(preset=get_random_preset(os=os))
    async with AsyncCamoufox(
        fingerprint_preset=fp["preset"],
        headless=headless,
        os=os,
        executable_path=str(resolve_binary()),
    ) as browser:
        context = await browser.new_context(**fp["context_options"])
        await context.add_init_script(fp["init_script"])
        page = await context.new_page()
        await page.goto("about:blank")
        yield page, fp["config"]


# --- chrome-context inspection (Marionette) on a hidden display -----------------
#
# Some guards assert browser-UI state a page cannot read (a URL-bar label, a chrome
# overlay, the graphics decision log). They drive Marionette's chrome context.
# Marionette itself shows the remote-control cue, so these always run on a PRIVATE
# Xvfb display -- never on a real screen.

import base64
import contextlib
import http.server
import importlib.util
import json
import os
import shutil
import socket
import socketserver
import subprocess
import sys
import threading
import time
from pathlib import Path
from typing import Any, Callable, Dict, Iterable, Iterator, List, Optional, Tuple


def stock_gpu_parity():
    """The stock-gpu-parity guard as a module: it owns the stock Firefox download."""
    spec = importlib.util.spec_from_file_location(
        "stock_gpu_parity", Path(__file__).resolve().parent / "stock-gpu-parity.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def stock_firefox() -> Path:
    """Stock Firefox of the version Camoufox is built from: --stock, else the
    release stock-gpu-parity downloads and checks against Mozilla's signed
    SHA256SUMS."""
    sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
    from ci._util import read_upstream_sh
    return stock_gpu_parity().stock_firefox("--stock", read_upstream_sh()["version"])


def resolve_binary() -> Path:
    """The camoufox binary under test: `--binary <path>`, else the runner's
    CAMOUFOX_EXECUTABLE_PATH, else CAMOUFOX_BINARY, else the newest in-tree Linux
    build (never another target's objdir, which cannot execute here)."""
    if "--binary" in sys.argv:
        return Path(sys.argv[sys.argv.index("--binary") + 1]).resolve()
    for var in ("CAMOUFOX_EXECUTABLE_PATH", "CAMOUFOX_BINARY"):
        if os.environ.get(var):
            return Path(os.environ[var]).resolve()
    root = Path(__file__).resolve().parents[3]
    matches = sorted(root.glob("camoufox-*/obj-*-linux-gnu/dist/bin/camoufox-bin"))
    if not matches:
        raise SystemExit("no camoufox binary: set CAMOUFOX_EXECUTABLE_PATH")
    return matches[-1]


def launch_kwargs(**overrides: Any) -> Dict[str, Any]:
    """Camoufox() kwargs for a guard: headless, on the binary under test."""
    return {"headless": True, "executable_path": str(resolve_binary()), **overrides}


def wait_until(page: Any, ready: Callable[[], Any], timeout: float = 15) -> bool:
    """Handle a sync page's events until `ready` answers true; False when `timeout` seconds pass first."""
    deadline = time.monotonic() + timeout
    while not ready():
        if time.monotonic() > deadline:
            return False
        page.wait_for_timeout(50)
    return True


def check(failures: List[str], label: str, got: Any, want: Any) -> None:
    """Print one check and register it in `failures` when it fails; the guard
    triages the list at the end, so every arm still runs."""
    ok = got == want
    print(f"    [{'ok  ' if ok else 'FAIL'}] {label}: {got}" + ("" if ok else f" (expected {want})"))
    if not ok:
        failures.append(label)


def drawable(identities: Iterable[str]) -> List[str]:
    """The identities a guard draws on this host: all but the one the runner names in
    CAMOUFOX_GUARD_SKIP_OS, because no recorded screen of that OS fits the host's display."""
    skipped = os.environ.get("CAMOUFOX_GUARD_SKIP_OS")
    if skipped:
        print(f"{skipped}: not applicable, the runner left this identity out on this host")
    return [name for name in identities if name != skipped]


def _forbid_installed_release() -> None:
    """A guard tests the binary under test, so anything that resolves the
    installed release instead fails here. Otherwise it passes against the
    release cached on a dev box and, on a runner with none, downloads one
    through the GitHub API, where an anonymous rate limit fails it (403)."""
    try:
        from camoufox import pkgman
    except ImportError:
        return

    def camoufox_path(*_args: Any, **_kwargs: Any) -> Path:
        raise RuntimeError(
            "a guard resolved the installed Camoufox release, not the binary "
            "under test: pass executable_path (launch_kwargs) or path=")

    pkgman.camoufox_path = camoufox_path


_forbid_installed_release()


@contextlib.contextmanager
def hidden_display(screen: str = "1400x900") -> Iterator[str]:
    """A display for a headful browser for the duration of the block.

    On Linux, a private Xvfb display; the process environment points at it too.
    On a Wayland desktop an inherited WAYLAND_DISPLAY makes GTK skip the X
    display, so the browser never opens it. On macOS and Windows the host has a
    display, so the block yields "" and changes nothing.
    """
    if not sys.platform.startswith("linux"):
        yield ""
        return
    if not shutil.which("Xvfb"):
        raise SystemExit("Xvfb is required for this guard")
    # Xvfb picks a free display itself and names it on the pipe once it serves it. Picking the first
    # number without a socket and starting Xvfb there raced other jobs starting servers: the guard's
    # Xvfb lost the number and died, and the browser opened the winner's display (a 3840-wide screen
    # in a 3456x2160 guard).
    read_fd, write_fd = os.pipe()
    proc = subprocess.Popen(["Xvfb", "-displayfd", str(write_fd), "-screen", "0", f"{screen}x24", "-nolisten", "tcp"],
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, pass_fds=(write_fd,))
    os.close(write_fd)
    with os.fdopen(read_fd) as pipe:
        number = pipe.readline().strip()
    if not number.isdigit() or proc.poll() is not None:
        proc.kill()
        raise SystemExit(f"Xvfb did not start a {screen} display")
    display = f":{number}"
    saved = dict(os.environ)
    os.environ.update(DISPLAY=display, MOZ_ENABLE_WAYLAND="0", GDK_BACKEND="x11")
    os.environ.pop("WAYLAND_DISPLAY", None)
    try:
        yield display
    finally:
        os.environ.clear()
        os.environ.update(saved)
        proc.terminate()


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


# --- a local STUN server for the WebRTC guards ----------------------------------
#
# nICEr skips a loopback STUN server unless media.peerconnection.ice.loopback is
# set, so the server listens on the default-route address and the browser keeps
# the prefs it ships.

STUN_COOKIE = b"\x21\x12\xa4\x42"


def default_route_ipv4() -> str:
    """The address nICEr's default-address lookup picks. Connecting a UDP socket
    sends nothing; it only selects the source address."""
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        s.connect(("8.8.8.8", 53))
        return s.getsockname()[0]


def is_binding_request(data: bytes) -> bool:
    return data[:2] == b"\x00\x01" and data[4:8] == STUN_COOKIE


def binding_success(request: bytes, source: tuple) -> bytes:
    """RFC 5389 Binding Success Response to `request`, whose only attribute is an
    XOR-MAPPED-ADDRESS carrying the request's IPv4 source address and port."""
    ip, port = source
    xport = (port ^ 0x2112).to_bytes(2, "big")
    xaddr = bytes(a ^ b for a, b in zip(socket.inet_aton(ip), STUN_COOKIE))
    attr = b"\x00\x20\x00\x08\x00\x01" + xport + xaddr
    return b"\x01\x01" + len(attr).to_bytes(2, "big") + STUN_COOKIE + request[8:20] + attr


class Marionette:
    """Minimal Marionette client: length-prefixed JSON over TCP, chrome context."""

    def __init__(self, port: int, timeout: float = 60):
        deadline = time.time() + timeout
        while True:
            try:
                self.sock = socket.create_connection(("127.0.0.1", port), timeout=5)
                break
            except OSError:
                if time.time() > deadline:
                    raise
                time.sleep(0.5)
        self.sock.settimeout(timeout)
        self._id = 0
        self._recv()  # server hello
        self.call("WebDriver:NewSession", {"capabilities": {}})
        self.call("Marionette:SetContext", {"value": "chrome"})

    def _recv(self):
        def recv(n):
            chunk = self.sock.recv(n)
            if not chunk:  # the browser is gone; recv would return b"" forever
                raise ConnectionError("Marionette closed the connection")
            return chunk

        buf = b""
        while b":" not in buf:
            buf += recv(1)
        size, rest = buf.split(b":", 1)
        while len(rest) < int(size):
            rest += recv(int(size) - len(rest))
        return json.loads(rest)

    def call(self, command: str, params: dict):
        self._id += 1
        data = json.dumps([0, self._id, command, params]).encode()
        self.sock.sendall(str(len(data)).encode() + b":" + data)
        while True:
            msg = self._recv()
            if isinstance(msg, list) and msg[1] == self._id:
                if msg[2]:
                    raise RuntimeError(f"{command}: {msg[2]}")
                return msg[3]

    def js(self, script: str):
        """Run chrome-context JS (in the browser window) and return its JSON value."""
        return self.call("WebDriver:ExecuteScript", {"script": script, "args": []}).get("value")

    def close(self):
        with contextlib.suppress(Exception):
            self.sock.close()


def marionette_args() -> List[str]:
    return ["--marionette"]


def marionette_env() -> Dict[str, str]:
    """This process's environment plus the chrome context Marionette needs:
    Firefox 159 grants it only through MOZ_REMOTE_ALLOW_SYSTEM_ACCESS, having
    dropped the --remote-allow-system-access flag. A launch given env= gets
    nothing else, so the display hidden_display() set is carried along."""
    return {**os.environ, "MOZ_REMOTE_ALLOW_SYSTEM_ACCESS": "1"}


def kill_by_profile(profile: str) -> None:
    """End every process whose command line names `profile`, on any OS: each
    process of one browser carries its throwaway profile path."""
    import psutil

    for process in psutil.process_iter(["cmdline"]):
        if any(profile in arg for arg in process.info["cmdline"] or []):
            try:
                process.kill()
            except psutil.NoSuchProcess:
                pass


class RefusingProxy(socketserver.ThreadingMixIn, http.server.HTTPServer):
    """An HTTP proxy on this host that refuses every request and records where
    each was going, so a guard sees the traffic with no network. With
    `credentials` (username, password) it first demands Basic proxy auth and
    records only the requests that sent them."""

    daemon_threads = True

    class _Handler(http.server.BaseHTTPRequestHandler):
        def _refuse(self) -> None:
            if self.server.authorization and self.headers.get("Proxy-Authorization") != self.server.authorization:
                self.send_response(407)
                self.send_header("Proxy-Authenticate", 'Basic realm="camoufox"')
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            self.server.seen.append(self.path)
            self.send_error(502)

        do_CONNECT = do_GET = do_POST = _refuse

        def log_message(self, *args) -> None:
            pass

    def __init__(self, credentials: Optional[Tuple[str, str]] = None) -> None:
        super().__init__(("127.0.0.1", 0), self._Handler)
        self.authorization = "Basic " + base64.b64encode(":".join(credentials).encode()).decode() if credentials else None
        self.seen: List[str] = []
        threading.Thread(target=self.serve_forever, daemon=True).start()


class PushSite(socketserver.ThreadingMixIn, http.server.HTTPServer):
    """A blank page and an empty service worker on localhost, which no proxy
    carries, for a page that subscribes to push."""

    daemon_threads = True

    class _Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            worker = self.path == "/sw.js"
            self.send_response(200)
            self.send_header("Content-Type", "text/javascript" if worker else "text/html")
            self.end_headers()
            self.wfile.write(b"" if worker else b"<!doctype html>")

        def log_message(self, *args) -> None:
            pass

    def __init__(self) -> None:
        super().__init__(("127.0.0.1", 0), self._Handler)
        self.url = f"http://localhost:{self.server_address[1]}/"
        threading.Thread(target=self.serve_forever, daemon=True).start()


# The parent's push service listens only once a late startup task has started
# it, and drops a request sent before then, which never settles. A
# getSubscription() that settles shows it listening; it opens no connection.
_PUSH_READY = """async () => {
  await navigator.serviceWorker.register('/sw.js');
  const reg = await navigator.serviceWorker.ready;
  const deadline = performance.now() + 30000;
  const settled = () => Promise.race([
    reg.pushManager.getSubscription().then(() => true),
    new Promise(resolve => setTimeout(() => resolve(false), 500)),
  ]);
  while (!(await settled())) {
    if (performance.now() > deadline)
      throw new Error('the push service never answered');
  }
}"""


def wait_for_push(page) -> None:
    """Register PushSite's service worker on page and wait until the push
    service answers it."""
    page.evaluate(_PUSH_READY)


def subscribe_to_push(page) -> None:
    """Start a push subscription from page, without waiting for the server."""
    page.evaluate(
        "void navigator.serviceWorker.ready.then(r => r.pushManager.subscribe({ userVisibleOnly: true }))"
    )


# --- #896: two Linux contexts of one browser with different recorded lists -------

def ubuntu_font_lists():
    """(a recorded Linux list with "Ubuntu Sans", one without it)."""
    from camoufox.fingerprints import _load_font_lists

    lists = [entry["fonts"] for entry in _load_font_lists()["lin"]]
    return (next(f for f in lists if "Ubuntu Sans" in f),
            next(f for f in lists if "Ubuntu Sans" not in f))


def ubuntu_launch_options(binary):
    """A Linux launch that loads the families of both lists."""
    newer, older = ubuntu_font_lists()
    return dict(os="linux", headless=True, fonts=sorted(set(newer) | set(older)),
                custom_fonts_only=True, i_know_what_im_doing=True, executable_path=str(binary))


async def linux_list_context(browser, fonts):
    """A Linux context whose own font list is `fonts`."""
    from camoufox.fingerprints import generate_context_fingerprint, get_random_preset

    for attempt in range(15):
        try:
            fp = generate_context_fingerprint(preset=get_random_preset(os="linux"),
                                              config_overrides={"fonts": fonts})
            break
        except ValueError as e:
            if "WebGL" not in str(e) or attempt == 14:
                raise
    context = await browser.new_context(**fp["context_options"])
    await context.add_init_script(fp["init_script"])
    return context
