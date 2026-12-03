"""DIAGNOSTIC (#454), revert before the PR: is the first new window's cost upstream?

    python3 e2e/probes/stock_newwindow_454.py [--runs 30]

Stock Firefox of the version Camoufox is built from (helpers.stock_firefox, which downloads it once
and checks Mozilla's signature), fresh profile per launch, driven over WebDriver BiDi. Each launch
times three browsingContext.create calls of type window. Two arms, alternating launch by launch so
run order cannot favour one: B has no MOZ_STARTUP_CACHE, A points it at a warm, read-only file
that an earlier stock launch wrote. The file's size, mtime, sha256 and read-only bit are read
before the first launch and after the last; A is void if they differ.
The BiDi call is not the Juggler stamp, so compare A with B, not with Camoufox.
"""

import argparse
import base64
import hashlib
import json
import os
import socket
import statistics
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "browser/tests/playwright/patches"))
import helpers  # noqa: E402


class Ws:
    """Just enough RFC 6455 for one BiDi session on 127.0.0.1."""

    def __init__(self, port: int, path: str) -> None:
        self.sock = socket.create_connection(("127.0.0.1", port), timeout=60)
        self.rd = self.sock.makefile("rb")
        key = base64.b64encode(os.urandom(16)).decode()
        self.sock.sendall((f"GET {path} HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\nUpgrade: websocket\r\n"
                           f"Connection: Upgrade\r\nSec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\n\r\n").encode())
        status = self.rd.readline().decode()
        if " 101 " not in status:
            raise SystemExit(f"websocket handshake refused: {status!r}")
        while self.rd.readline() not in (b"\r\n", b""):
            pass

    def _frame(self, opcode: int, payload: bytes) -> None:
        mask = os.urandom(4)
        n = len(payload)
        head = bytes([0x80 | opcode]) + (bytes([0x80 | n]) if n < 126 else bytes([0x80 | 126]) + n.to_bytes(2, "big"))
        self.sock.sendall(head + mask + bytes(b ^ mask[i % 4] for i, b in enumerate(payload)))

    def send(self, text: str) -> None:
        self._frame(1, text.encode())

    def recv(self) -> str:
        text = b""
        while True:
            b0, b1 = self.rd.read(2)
            n = b1 & 0x7F
            if n == 126:
                n = int.from_bytes(self.rd.read(2), "big")
            elif n == 127:
                n = int.from_bytes(self.rd.read(8), "big")
            payload = self.rd.read(n)
            opcode = b0 & 0xF
            if opcode == 8:
                raise SystemExit("websocket closed by the browser")
            if opcode == 9:
                self._frame(10, payload)
            elif opcode in (0, 1):
                text += payload
                if b0 & 0x80:
                    return text.decode()


class BidiError(Exception):
    pass


class Bidi:
    def __init__(self, port: int) -> None:
        self.ws, self.n = Ws(port, "/session"), 0
        self.call("session.new", {"capabilities": {}})

    def call(self, method: str, params: dict) -> dict:
        self.n += 1
        self.ws.send(json.dumps({"id": self.n, "method": method, "params": params}))
        while True:
            msg = json.loads(self.ws.recv())
            if msg.get("id") == self.n:
                if msg.get("type") == "error":
                    raise BidiError(method, msg)
                return msg["result"]

    def create_window(self):
        """Seconds a window took, and how often the startup tab's context was discarded under the call.

        The first call can land while the startup tab is swapping its browsing context ("no such frame"),
        so it is sent again at once and the clock keeps running: the time is the caller's wait."""
        t0, retries = time.perf_counter(), 0
        while True:
            try:
                self.call("browsingContext.create", {"type": "window"})
                return time.perf_counter() - t0, retries
            except BidiError as e:
                if e.args[1].get("error") != "no such frame" or time.perf_counter() - t0 > 60:
                    raise SystemExit(f"{e.args[0]}: {e.args[1]}")
                retries += 1
                time.sleep(0.05)


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def launch(binary: Path, cache: str, log: Path):
    """One stock launch on a fresh profile; returns (proc, profile, port, started_at)."""
    profile = tempfile.mkdtemp(prefix="stock-newwindow-")
    Path(profile, "user.js").write_text('user_pref("app.update.enabled", false);\n', encoding="utf-8")
    env = dict(os.environ)
    env.pop("MOZ_STARTUP_CACHE", None)
    if cache:
        env["MOZ_STARTUP_CACHE"] = cache
    port = free_port()
    started = time.perf_counter()
    proc = subprocess.Popen(
        [str(binary), "-headless", "-no-remote", "-profile", profile, "--remote-debugging-port", str(port), "about:blank"],
        env=env, stdout=subprocess.DEVNULL, stderr=log.open("wb"))
    deadline = time.time() + 90
    while "WebDriver BiDi listening" not in log.read_text(errors="replace"):
        if proc.poll() is not None or time.time() > deadline:
            raise SystemExit(f"no BiDi endpoint: {log.read_text(errors='replace')[-600:]}")
        time.sleep(0.05)
    return proc, profile, port, started


def one_launch(binary: Path, cache: str, log: Path):
    proc, profile, port, started = launch(binary, cache, log)
    stock = helpers.stock_gpu_parity()
    try:
        bidi = Bidi(port)
        first_at = time.perf_counter() - started
        tops = len(bidi.call("browsingContext.getTree", {})["contexts"])
        times, retries = [], 0
        for _ in range(3):
            took, again = bidi.create_window()
            times.append(took)
            retries += again
        return first_at, times, tops, retries
    finally:
        stock.stop_browser(proc, profile)


def warm_up(binary: Path, cache: Path, log: Path) -> None:
    """A stock launch that closes cleanly, so the cache is written the way a real session leaves it."""
    proc, profile, port, _ = launch(binary, str(cache), log)
    stock = helpers.stock_gpu_parity()
    try:
        bidi = Bidi(port)
        for _ in range(2):
            bidi.create_window()
        time.sleep(10)
        try:
            bidi.call("browser.close", {})
        except (SystemExit, OSError):
            pass
        proc.wait(timeout=60)
    finally:
        stock.stop_browser(proc, profile)


def state(path: Path) -> str:
    st = path.stat()
    writable = os.access(path, os.W_OK) and not getattr(st, "st_file_attributes", 0) & stat.FILE_ATTRIBUTE_READONLY
    return (f"size {st.st_size} mtime {int(st.st_mtime)} sha256 {hashlib.sha256(path.read_bytes()).hexdigest()} "
            f"read-only {not writable}")


def p95(v):
    v = sorted(v)
    return v[max(0, int(round(0.95 * len(v) + 0.5)) - 1)]


def report(name: str, runs: list) -> None:
    for i, label in enumerate(("first window", "second window", "third window")):
        v = [r[1][i] for r in runs]
        print(f"  {name} {label}: n={len(v)} median {statistics.median(v):.3f} s p95 {p95(v):.3f} max {max(v):.3f}"
              f" over500ms {sum(x > 0.5 for x in v)}")
    v = [r[0] for r in runs]
    print(f"  {name} spawn to first create: median {statistics.median(v):.3f} s p95 {p95(v):.3f} max {max(v):.3f}")
    print(f"  {name} launches whose create was sent again: {sum(bool(r[3]) for r in runs)} of {len(runs)}")
    print(f"  {name} top-level contexts at session start: {sorted(set(r[2] for r in runs))}")


def main() -> int:
    a = argparse.ArgumentParser()
    a.add_argument("--runs", type=int, default=30)
    a.add_argument("--binary")
    a.add_argument("--zip")
    args = a.parse_args()
    binary = helpers.stock_firefox()
    work = Path(tempfile.mkdtemp(prefix="stock-newwindow-work-"))
    cache = work / "startupCache.bin"
    print(f"stock: {binary}", flush=True)
    warm_up(binary, cache, work / "warm.log")
    head = cache.read_bytes()[:12]
    if not cache.stat().st_size or head != b"startupcache":
        raise SystemExit(f"warm-up left no startup cache: {cache.stat().st_size} bytes, starts {head!r}")
    os.chmod(cache, stat.S_IREAD)
    before = state(cache)
    print(f"after warm-up: {before}", flush=True)
    runs = {"A": [], "B": []}
    for i in range(args.runs):
        for arm in ("AB" if i % 2 == 0 else "BA"):
            first, times, tops, retries = one_launch(binary, str(cache) if arm == "A" else "", work / f"{arm}-{i}.log")
            runs[arm].append((first, times, tops, retries))
            print(f"run {i} arm {arm}: top-level contexts at session start {tops}, create retries {retries}, spawn to first create {first:.3f}, "
                  f"first {times[0]:.3f} second {times[1]:.3f} third {times[2]:.3f} s", flush=True)
    after = state(cache)
    print(f"after arms: {after}")
    mentions = sum("startupcache" in p.read_text(errors="replace").lower() for p in work.glob("A-*.log"))
    print(f"arm A browser logs mentioning startupcache: {mentions} of {args.runs}")
    print(f"arm A file unchanged: {before == after}")
    for arm, label in (("A", "A warm read-only cache"), ("B", "B no MOZ_STARTUP_CACHE")):
        report(label, runs[arm])
    return 0 if before == after else 1


if __name__ == "__main__":
    raise SystemExit(main())
