"""Diagnostic (#867): how often is a new page's first go_back() a reload, and why.

    python e2e/probes/bfcache_first_return.py --zip ZIP [--runs N]
"""
import argparse, collections, http.server, importlib.util, json, os, re, shutil, subprocess, sys, tempfile, threading, time
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
LOGS = ROOT / ".ci-work" / "bflogs"
ARMS = [(1, 20), (4, 200), (12, 300)]  # browsers at once, seconds
PAGES = 4  # each browser's new pages; fewer than the ten closes that minimize memory


def guard():
    sys.path.insert(0, str(ROOT / "browser/tests/playwright/patches"))
    spec = importlib.util.spec_from_file_location("g", ROOT / "browser/tests/playwright/patches/driven-bfcache.py")
    g = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(g)
    return g


def worker(binary, tag, seconds):
    g = guard()
    from camoufox.sync_api import Camoufox
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), g.Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    base = f"http://127.0.0.1:{server.server_address[1]}"
    end, n = time.time() + seconds, 0
    while time.time() < end:
        n += 1
        logs = LOGS / f"{tag}-{n}"
        logs.mkdir(parents=True)
        os.environ["MOZ_LOG"] = "timestamp,SHIPBFCache:5,PageCache:5,nsSHistory:5,LoadGroup:5"
        os.environ["MOZ_LOG_FILE"] = str(logs / "log")
        red = False
        try:
            with Camoufox(executable_path=binary, headless=True, os="linux") as browser:
                for i in range(PAGES):
                    page = browser.new_page()
                    page.goto(base + "/one")
                    page.wait_for_selector("html[data-worker]")
                    first = g.state(page)
                    page.goto(base + "/two")
                    page.go_back()
                    back = g.state(page)
                    ok = back["loads"] == first["loads"]
                    red |= not ok
                    print(json.dumps({"page": i, "ok": ok, "logs": logs.name}), flush=True)
        except Exception as e:
            print(json.dumps({"error": f"{type(e).__name__}: {str(e)[:200]}"}), flush=True)
        if not red and n > 1:
            shutil.rmtree(logs, ignore_errors=True)


def show(folder, limit=160):
    lines = []
    for f in sorted((LOGS / folder).iterdir()):
        for line in f.read_text(errors="replace").splitlines():
            if re.search(r"SHIPBFCache|PageCache", line) and re.search(r"127\.0\.0\.1|SHIPBFCache  ?[*+]|Evict|destroying|saving", line):
                lines.append(line[11:330])
    lines.sort()
    cut = next((i for i, x in enumerate(lines) if "* requests in the loadgroup" in x), None)
    print(f"--- {folder}: {len(lines)} lines, blocked at {cut}")
    if cut is not None:
        lines = lines[max(0, cut - 70):cut + 40]
    print("\n".join(lines[:limit]), flush=True)


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--zip")
    a.add_argument("--runs")
    a.add_argument("--worker", nargs=3)
    args = a.parse_args()
    if args.worker:
        return worker(args.worker[0], args.worker[1], float(args.worker[2]))
    sys.path[:0] = [str(HERE), str(HERE.parent)]
    from other_names_stall import unpack
    with tempfile.TemporaryDirectory(prefix="bf-") as tmp:
        binary = unpack(args.zip, Path(tmp))
        if not (binary.parent / "addons/UBO/camoufox-seed/index.json").exists():
            subprocess.run(["xvfb-run", "-a", "bash", "browser/scripts/seed-ubo.sh", str(binary.parent)], cwd=ROOT, check=True)
        reds, green = [], None
        for width, seconds in ARMS:
            procs = [subprocess.Popen([sys.executable, __file__, "--worker", str(binary), f"w{width}p{p}", str(seconds)],
                                      stdout=subprocess.PIPE, text=True, cwd=ROOT) for p in range(width)]
            rows = [json.loads(x) for p in procs for x in p.communicate()[0].splitlines() if x.startswith("{")]
            count = collections.Counter((r["page"], r["ok"]) for r in rows if "ok" in r)
            errors = collections.Counter(r["error"] for r in rows if "error" in r)
            print(f"== {width} at once: " + ", ".join(
                f"page {i}: {count[i, False]} red of {count[i, False] + count[i, True]}" for i in range(PAGES)), flush=True)
            for e, c in errors.most_common(5):
                print(f"   error x{c}: {e}")
            reds += dict.fromkeys(r["logs"] for r in rows if r.get("ok") is False)
            green = green or next((r["logs"] for r in rows if r.get("ok") and (LOGS / r["logs"]).exists()), None)
        if green:
            show(green, 70)
        for r in reds[:12]:
            show(r)
        whys = collections.Counter()
        for r in reds:
            text = "\n".join(f.read_text(errors="replace") for f in (LOGS / r).iterdir())
            whys[tuple(sorted(set(re.findall(r" \* .*|destroying an nsFrameLoader", text))))] += 1
        print("reasons seen in red browsers:", *whys.most_common(), sep="\n  ")


if __name__ == "__main__":
    raise SystemExit(main())
