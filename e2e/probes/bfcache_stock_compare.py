"""Diagnostic (#867): the same leave-and-return in stock Firefox and Camoufox, under the same load.

The page is left by the driver (the parent process starts the load) or by itself
(the content process does). /two answers after 0 to 12 ms.
"""
import argparse, collections, http.server, importlib.util, json, os, random, statistics, subprocess, sys, tempfile, threading, time
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
GUARDS = ROOT / "browser/tests/playwright/patches"
SECONDS, EACH = 300, 2
sys.path[:0] = [str(GUARDS), str(HERE), str(HERE.parent)]


def load(name):
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), GUARDS / f"{name}.py")
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


def loop(tag, goto, js, back, base, delay):
    def until(expr):
        end = time.time() + 20
        while time.time() < end:
            try:
                if js(expr):
                    return
            except Exception:
                pass
            time.sleep(0.003)
        raise TimeoutError(expr)
    end = time.time() + SECONDS
    while time.time() < end:
        goto(base + "/one")
        until("document.documentElement.dataset.worker === 'runs'")
        first = js("document.documentElement.dataset.loads")
        if tag.endswith("driver"):
            goto(base + "/two")
        else:
            js("void setTimeout(() => { location.href = '/two' }, 0)")
        until("document.title === 'two' && document.readyState === 'complete'")
        back()
        until("document.title === 'one' && !!document.documentElement.dataset.loads")
        print(json.dumps([tag, js("document.documentElement.dataset.loads") == first, delay[0]]), flush=True)


def worker(tag, binary):
    g, delay = load("driven-bfcache"), [0]

    class Handler(g.Handler):
        def do_GET(self):
            if self.path == "/two":
                delay[0] = random.uniform(0, 12)
                time.sleep(delay[0] / 1000)
            super().do_GET()
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    base = f"http://127.0.0.1:{server.server_address[1]}"
    if tag.startswith("camoufox"):
        from camoufox.sync_api import Camoufox
        with Camoufox(executable_path=binary, headless=True, os="linux") as browser:
            page = browser.new_page()
            loop(tag, page.goto, page.evaluate, page.go_back, base, delay)
        return
    import socket
    from helpers import Marionette, marionette_args, marionette_env
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as tmp:
        (Path(tmp) / "user.js").write_text(f'user_pref("marionette.port", {port});\n')
        proc = subprocess.Popen([binary, "--headless", "--no-remote", "--profile", tmp, *marionette_args(), "about:blank"],
                                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, env=marionette_env())
        try:
            m = Marionette(port)
            print("#", m.js("return Services.appinfo.name + ' ' + Services.appinfo.version"), flush=True)
            m.call("Marionette:SetContext", {"value": "content"})
            loop(tag, lambda url: m.call("WebDriver:Navigate", {"url": url}),
                 lambda e: m.call("WebDriver:ExecuteScript", {"script": "return " + e, "args": []})["value"],
                 lambda: m.call("WebDriver:Back", {}), base, delay)
        finally:
            proc.kill()
            proc.wait()


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--zip")
    a.add_argument("--runs")
    a.add_argument("--worker", nargs=2)
    args = a.parse_args()
    if args.worker:
        return worker(*args.worker)
    from other_names_stall import unpack
    with tempfile.TemporaryDirectory(prefix="bf-") as tmp:
        binary = unpack(args.zip, Path(tmp))
        os.environ["CAMOUFOX_BINARY"] = str(binary)
        stock = load("search-service-init").stock_firefox()
        tags = [f"{b}-{w}" for b in ("stock", "camoufox") for w in ("driver", "page")]
        procs = [subprocess.Popen([sys.executable, __file__, "--worker", t, str(stock if t.startswith("stock") else binary)],
                                  stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, cwd=ROOT)
                 for t in tags for _ in range(EACH)]
        outs = [""] * len(procs)
        threads = [threading.Thread(target=lambda i=i, p=p: outs.__setitem__(i, p.communicate()[0])) for i, p in enumerate(procs)]
        [t.start() for t in threads]
        [t.join() for t in threads]
        rows = []
        for p, o in zip(procs, outs):
            rows += [json.loads(x) for x in o.splitlines() if x.startswith("[\"")]
            other = [x for x in o.splitlines() if not x.startswith("[\"")]
            print(p.args[3], "exit", p.returncode, *other[-6:], sep="\n   ")
        for t in tags:
            mine = [r for r in rows if r[0] == t]
            red = [r[2] for r in mine if not r[1]]
            print(f"== {t}: {len(red)} reloaded of {len(mine)}; answer delay ms when reloaded: {[round(x, 1) for x in sorted(red)][:60]}")


if __name__ == "__main__":
    raise SystemExit(main())
