"""#443 probe: when does the CSP violation report of context-http-user-agent reach the server?

    python3 e2e/probes/csp_report.py (--binary BIN | --zip ZIP) [--launches 50] [--deadline 20] [--guard-runs 50]

Runs the guard's scenario (patches/context-http-user-agent.py: a SharedWorker, a Worker, a
keepalive fetch, then an <img> that violates `img-src 'none'; report-uri /csp-report`) in a
fresh browser per launch, and waits for the report up to --deadline seconds (the guard waits
10). Per launch it prints, in ms from the server's first sight of /page:

  - the server's arrival time of every path, and the report's Content-Type;
  - the page's own marks, written to data-m-* attributes of <html> (the isolated-world
    evaluate reads the DOM, not the page's globals): the shared worker's reply, the
    dedicated worker's reply, the keepalive promise settling, the <img> appended, the
    `securitypolicyviolation` event, the <img>'s error event, an exception.

The verdict names which of these held: the page never appended the <img>, the violation never
fired, it fired and no report arrived within the deadline, or the report arrived late (> 10 s).
Page marks use Date.now() and the server time.time(); both are this host's clock, but the
page's clock may be coarsened by the browser, so a mark is good to about its precision, not
better. The launches alternate the guard's own launch ("default") with one that leaves uBlock
Origin out ("no-ubo"); uBO holds page requests until its filter lists compile. A last launch
sends the page with no CSP header: its violation mark and report must both be absent, or the
instrument reads "absent" wrongly and the run is invalid (exit 2).
Then it runs the guard itself --guard-runs times and counts the passes.
MOZ_LOG=CSPContext,nsHttp,RequestContext goes to $E2E_MOZ_LOG when set (e2e.yml's `mozlog`
input); logs of launches that got the report in time are removed, except the first two.

    gh workflow run e2e.yml --repo <fork> -f run_id=<build> -f probe=csp_report.py -f mozlog=true
"""

import argparse
import http.server
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
sys.path.insert(0, str(HERE))
from other_names_stall import unpack  # noqa: E402

from camoufox import DefaultAddons  # noqa: E402
from camoufox.sync_api import Camoufox  # noqa: E402

PAGE = b"""<!doctype html><body><p>x</p><script>
const mark = (k, v) => {
  const a = 'data-m-' + k;
  if (!document.documentElement.hasAttribute(a)) document.documentElement.setAttribute(a, Date.now() + (v ? ' ' + v : ''));
};
document.addEventListener('securitypolicyviolation', e => mark('violation', e.effectiveDirective + ' ' + e.blockedURI));
mark('start');
(async () => {
  try {
    const sw = new SharedWorker('/shared.js');
    await new Promise(r => { sw.port.onmessage = r; });
    mark('shared');
    const w = new Worker('/dedicated.js');
    await new Promise(r => { w.onmessage = r; });
    mark('dedicated');
    await fetch('/keepalive', {method: 'POST', body: 'x', keepalive: true});
    mark('keepalive');
    const img = document.createElement('img');
    img.src = '/blocked.png';  // img-src 'none': a CSP violation report
    img.onerror = () => mark('imgerror');
    document.body.appendChild(img);
    mark('img');
  } catch (e) {
    mark('exception', String(e));
  }
})();
</script></body>"""
WORKER = {
    "/shared.js": b"onconnect = e => { fetch('/from-shared').then(() => e.ports[0].postMessage(1)); };",
    "/dedicated.js": b"fetch('/from-dedicated').then(() => postMessage(1));",
}
CSP = "img-src 'none'; report-uri /csp-report"
CONTEXT_UA = "Mozilla/5.0 (X11; Linux x86_64; rv:158.0) Gecko/20100101 Firefox/158.0"
PATHS = ("/page", "/shared.js", "/from-shared", "/dedicated.js", "/from-dedicated", "/keepalive", "/csp-report")
GUARD = HERE.parents[1] / "browser" / "tests" / "playwright" / "patches" / "context-http-user-agent.py"
GUARD_WAIT = 10.0
MARKS = "Object.fromEntries([...document.documentElement.attributes].filter(a => a.name.startsWith('data-m-')).map(a => [a.name.slice(7), a.value]))"


class Server(http.server.BaseHTTPRequestHandler):
    arrivals: dict = {}  # path -> (time.time(), user agent, content type)
    with_csp = True

    def log_message(self, *args):
        pass

    def _note(self):
        Server.arrivals.setdefault(self.path.split("?")[0], (time.time(), self.headers.get("User-Agent"), self.headers.get("Content-Type")))

    def do_GET(self):
        self._note()
        if self.path.startswith("/page"):
            body, ctype = PAGE, "text/html"
        elif self.path in WORKER:
            body, ctype = WORKER[self.path], "text/javascript"
        else:
            body, ctype = b"ok", "text/plain"
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        if self.path.startswith("/page") and Server.with_csp:
            self.send_header("Content-Security-Policy", CSP)
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        self._note()
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        self.send_response(204)
        self.end_headers()


def launch(binary: Path, addons: list, env: dict, deadline: float, with_csp: bool = True) -> dict:
    """One fresh browser, as the guard launches it. Returns the arrivals and marks of the run."""
    Server.arrivals = {}
    Server.with_csp = with_csp
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Server)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{server.server_address[1]}/page"
    try:
        with Camoufox(executable_path=str(binary), headless=True, os="windows", canvas_noise=True,
                      i_know_what_im_doing=True, exclude_addons=addons, env=env) as browser:
            context = browser.new_context(user_agent=CONTEXT_UA)
            context.add_init_script(
                f'if (typeof window.setNavigatorUserAgent === "function") window.setNavigatorUserAgent({json.dumps(CONTEXT_UA)});')
            page = context.new_page()
            t_goto = time.time()
            page.goto(url)
            t_loaded = time.time()
            end = t_loaded + deadline
            while time.time() < end and not all(p in Server.arrivals for p in PATHS):
                time.sleep(0.1)
            marks = page.evaluate(MARKS)
            context.close()
    finally:
        server.shutdown()
    return {"arrivals": dict(Server.arrivals), "marks": marks, "t_goto": t_goto, "t_loaded": t_loaded}


def verdict(run: dict) -> str:
    marks, arrivals = run["marks"], run["arrivals"]
    if "exception" in marks:
        return "page-exception"
    if "img" not in marks:
        return "img-never-appended"
    if "violation" not in marks:
        return "violation-never-fired"
    if "/csp-report" not in arrivals:
        return "report-never-arrived"
    if arrivals["/csp-report"][0] - arrivals["/page"][0] > GUARD_WAIT:
        return "report-late"
    return "ok"


def show(i: int, arm: str, run: dict, v: str) -> None:
    base = run["arrivals"].get("/page", (run["t_goto"],))[0]
    server = {p: round((t - base) * 1000) for p, (t, _, _) in run["arrivals"].items()}
    page = {k: round(int(val.split()[0]) - base * 1000) for k, val in run["marks"].items() if val.split()[0].isdigit()}
    report = run["arrivals"].get("/csp-report")
    print(f"launch {i} {arm}: {v}\n  server ms: {server}\n  page ms:   {page}"
          f"\n  report Content-Type: {report[2] if report else None}; goto returned at {round((run['t_loaded'] - base) * 1000)} ms",
          flush=True)


def main() -> int:
    a = argparse.ArgumentParser()
    src = a.add_mutually_exclusive_group(required=True)
    src.add_argument("--binary")
    src.add_argument("--zip")
    a.add_argument("--launches", type=int, default=50)
    a.add_argument("--deadline", type=float, default=20.0)
    a.add_argument("--guard-runs", type=int, default=50)
    a.add_argument("--runs", type=int, default=0, help="accepted and ignored: e2e.yml passes it to every probe")
    args = a.parse_args()
    logs = os.environ.get("E2E_MOZ_LOG")
    with tempfile.TemporaryDirectory(prefix="csp-probe-") as tmp:
        binary = unpack(args.zip, Path(tmp)) if args.zip else Path(args.binary)
        counts: dict = {}
        for i in range(args.launches):
            arm, addons = ("default", []) if i % 2 == 0 else ("no-ubo", [DefaultAddons.UBO])
            env = dict(os.environ)
            if logs:
                Path(logs).mkdir(parents=True, exist_ok=True)
                env.update(MOZ_LOG="timestamp,CSPContext:5,nsHttp:3,RequestContext:5", MOZ_LOG_FILE=f"{logs}/csp-{i}-{arm}.log")
            run = launch(binary, addons, env, args.deadline)
            v = verdict(run)
            counts[(arm, v)] = counts.get((arm, v), 0) + 1
            show(i, arm, run, v)
            if logs and v == "ok" and i >= 2:
                for f in Path(logs).glob(f"csp-{i}-{arm}.log*"):
                    f.unlink()
        passed = 0
        for i in range(args.guard_runs):
            done = subprocess.run([sys.executable, str(GUARD), "--binary", str(binary)], capture_output=True, text=True)
            passed += done.returncode == 0
            if done.returncode:
                print(f"guard run {i} failed:\n{done.stdout}{done.stderr}", flush=True)
        print(f"guard: {passed} of {args.guard_runs} runs passed")
        print("control: the page without a CSP header", flush=True)
        # Without uBO, which would hold the page past this wait: the control must reach the <img>.
        run = launch(binary, [DefaultAddons.UBO], dict(os.environ), 5.0, with_csp=False)
        control_ok = "img" in run["marks"] and "violation" not in run["marks"] and "/csp-report" not in run["arrivals"]
        show(-1, "control", run, "control-ok" if control_ok else "CONTROL-INVALID")
    for (arm, v), n in sorted(counts.items()):
        print(f"{arm:8s} {v:24s} {n}")
    misses = sum(n for (_, v), n in counts.items() if v != "ok")
    print(f"{misses} of {args.launches} launches did not deliver the report within {GUARD_WAIT:.0f} s"
          + ("" if misses else f" (95% upper bound on the rate: {3 / args.launches:.1%})"))
    if not control_ok:
        print("INVALID: with no CSP header the page still showed a violation or a report")
        return 2
    return int(passed != args.guard_runs)


if __name__ == "__main__":
    raise SystemExit(main())
