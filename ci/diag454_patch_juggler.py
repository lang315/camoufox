"""DIAGNOSTIC (#454), reverted before the pull request: stamp the steps of Juggler's newPage.

Rewrites TargetRegistry.js inside the browser's omni.ja (or the loose file when the package has one)
so each step of Browser.newPage prints "[454] <step> <epoch ms>" to the browser's output.
Usage: diag454_patch_juggler.py <path to the browser binary>
"""
import sys
import zipfile
from pathlib import Path

STEP = "dump(`[454] %s ${Date.now()}\\n`);"

# Threads of the parent that used 50 ms of CPU, or 100 million cycles, between newPage's start and
# the new window's DOMContentLoaded, from ChromeUtils.requestProcInfo() (ThreadInfoDictionary:
# tid, name, cpuTime in ns, cpuCycleCount; Firefox 159 ChromeUtils.webidl). Windows times tick at 16 ms.
CPU_SAMPLE = (
    "const s454 = this._snap454, t454 = Date.now();"
    " Promise.all([s454.p, ChromeUtils.requestProcInfo()]).then(([a, b]) => {"
    " const prev = new Map(a.threads.map(t => [t.tid, t]));"
    " const rows = b.threads.map(t => ({name: t.name, tid: t.tid,"
    " ms: (t.cpuTime - (prev.get(t.tid)?.cpuTime ?? 0)) / 1e6,"
    " cycles: t.cpuCycleCount - (prev.get(t.tid)?.cpuCycleCount ?? 0)}))"
    ".filter(r => r.ms >= 50 || r.cycles >= 1e8).sort((x, y) => y.ms - x.ms).slice(0, 6);"
    " dump(`[454] cpu wall ${t454 - s454.t} ms, process ${(b.cpuTime - a.cpuTime) / 1e6} ms,"
    " cycles ${b.cpuCycleCount - a.cpuCycleCount}, threads ${JSON.stringify(rows)} ${Date.now()}\\n`); })"
    ".catch(e => dump(`[454] procinfo error ${e} ${Date.now()}\\n`));"
)

EDITS = [
    (
        "  async newPage({browserContextId}) {\n    const result = globalNewPageChain.then(() => this._newPageInternal({browserContextId}));",
        "  async newPage({browserContextId}) {\n    " + STEP % "newPage entry" + "\n"
        "    const result = globalNewPageChain.then(() => { " + STEP % "chain resolved" + " this._snap454 = {t: Date.now(), p: ChromeUtils.requestProcInfo()}; return this._newPageInternal({browserContextId}); });\n"
        "    const timer454 = Cc[\"@mozilla.org/timer;1\"].createInstance(Ci.nsITimer);\n"
        "    let last454 = Date.now();\n"
        "    timer454.initWithCallback(() => { const now = Date.now(); if (now - last454 > 500) dump(`[454] parent tick gap ${now - last454} ms ending ${now}\\n`); last454 = now; }, 100, Ci.nsITimer.TYPE_REPEATING_SLACK);\n"
        "    const observer454 = {observe(subject, topic) { " + STEP % "window watcher ${topic}" + " }};\n"
        "    Services.ww.registerNotification(observer454);\n"
        "    const stop454 = () => { timer454.cancel(); Services.ww.unregisterNotification(observer454); };\n"
        "    result.then(stop454, stop454);",
    ),
    (
        "    const window = Services.ww.openWindow(null, AppConstants.BROWSER_CHROME_URL, '_blank', features, args);\n    await waitForWindowReady(window);\n",
        "    " + STEP % "openWindow call" + "\n"
        "    const window = Services.ww.openWindow(null, AppConstants.BROWSER_CHROME_URL, '_blank', features, args);\n"
        "    " + STEP % "openWindow returned" + "\n"
        "    window.addEventListener('load', () => { " + STEP % "window load" + " }, {once: true});\n"
        "    window.addEventListener('MozBeforeInitialXULLayout', () => { " + STEP % "MozBeforeInitialXULLayout" + " }, {once: true});\n"
        "    window.addEventListener('DOMContentLoaded', () => { " + STEP % "window DOMContentLoaded" + " " + CPU_SAMPLE + " }, {once: true});\n"
        "    await waitForWindowReady(window);\n"
        "    " + STEP % "window ready" + "\n",
    ),
    (
        "    browser.focus();\n    if (browserContext.crossProcessCookie.settings.timezoneId) {",
        "    " + STEP % "target present" + "\n"
        "    browser.focus();\n    if (browserContext.crossProcessCookie.settings.timezoneId) {",
    ),
    (
        "    return target.id();\n  }\n\n  targets() {",
        "    " + STEP % "newPage return" + "\n    return target.id();\n  }\n\n  targets() {",
    ),
    (
        "    this._targetId = helper.generateId();\n    this._registry = registry;",
        "    this._targetId = helper.generateId();\n    " + STEP % "PageTarget constructor" + "\n    this._registry = registry;",
    ),
    (
        "    this._registry.emit(TargetRegistry.Events.TargetCreated, this);\n  }\n\n  async activateAndRun",
        "    " + STEP % "PageTarget TargetCreated emit" + "\n"
        "    this._registry.emit(TargetRegistry.Events.TargetCreated, this);\n  }\n\n  async activateAndRun",
    ),
    (
        "    await window.delayedStartupPromise;\n  } else {",
        "    await window.delayedStartupPromise;\n    " + STEP % "delayed startup promise resolved" + "\n  } else {",
    ),
    (
        "          Services.obs.removeObserver(observer, aTopic);\n          resolve();",
        "          Services.obs.removeObserver(observer, aTopic);\n          " + STEP % "delayed startup observer fired" + "\n          resolve();",
    ),
]


def patched(text: str) -> str:
    for old, new in EDITS:
        if text.count(old) != 1:
            raise SystemExit(f"anchor not unique ({text.count(old)}): {old!r}")
        text = text.replace(old, new)
    return text


def patch(root: Path) -> None:
    for loose in root.rglob("TargetRegistry.js"):
        print(f"patching {loose}", flush=True)
        loose.write_text(patched(loose.read_text()))
        return
    for omni in root.rglob("omni.ja"):
        with zipfile.ZipFile(omni) as z:
            members = [n for n in z.namelist() if n.endswith("juggler/TargetRegistry.js")]
            if not members:
                continue
            entries = [(i, z.read(i.filename)) for i in z.infolist()]
        print(f"patching {members[0]} in {omni}", flush=True)
        tmp = omni.with_suffix(".new")
        with zipfile.ZipFile(tmp, "w", zipfile.ZIP_DEFLATED) as out:
            for info, data in entries:
                if info.filename == members[0]:
                    data = patched(data.decode()).encode()
                out.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)
        tmp.replace(omni)
        return
    raise SystemExit(f"no TargetRegistry.js under {root}, loose or in an omni.ja")


if __name__ == "__main__":
    patch(Path(sys.argv[1]).resolve().parent)
