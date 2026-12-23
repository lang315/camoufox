"""
Verify C++ local-time formatting follows the claimed zone.

document.lastModified and XSLT date:date-time() format an instant as local
wall-clock time in C++, outside JS Date. timezone-spoofing.patch formats them
through ICU in the zone the context claims, with the offset ICU has for that
instant, never the host's zone or `TZ`.

Checked, with `TZ` set to a zone that is neither claimed nor UTC so that a read
of the host zone is visible:
  * document.lastModified of a loaded page (Last-Modified header) and of an
    XMLHttpRequest document, at fixed instants on both sides of a DST change,
    for Asia/Kolkata, Australia/Adelaide and America/New_York; the expected
    strings come from Python's zoneinfo
  * the lastModified of a DOMParser document (the current time) and the offset
    of XSLT date:date-time() agree with JS Date in the claimed zone
  * a context's own timezone_id, with and without a zone in the launch config:
    lastModified, XSLT and JS Date all report the context's
  * window.setTimezone over both, on the context's second page too, which applies
    timezone_id again and is no longer offered the setter
  * two contexts in one process: each reports its own zone
  * no claimed zone: the host zone, as stock
  * RFP's JSDateTimeUTC: UTC, as stock
  * a zone ICU cannot load crashes the process that formats it (with the zone in
    the launch config, the browser as it starts), never answers in the host zone

Run from any venv that has playwright:
    python browser/tests/playwright/patches/timezone-local-time.py
    python browser/tests/playwright/patches/timezone-local-time.py --binary /path/to/camoufox-bin

Which binary is tested, in order of precedence:
    --binary <path> | $CAMOUFOX_EXECUTABLE_PATH | $CAMOUFOX_BINARY | the in-tree build
"""

import asyncio
import json
import os
import sys
import tempfile
from datetime import datetime, timezone
from email.utils import format_datetime
from pathlib import Path
from typing import Any, Dict, List, Optional
from zoneinfo import ZoneInfo

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import resolve_binary  # noqa: E402

ORIGIN = "https://camoufox.test/"
HOST_ZONE = "Pacific/Auckland"  # the host's zone for these runs: never a claim below
STYLESHEET = """<xsl:stylesheet version="1.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
  xmlns:date="http://exslt.org/dates-and-times"><xsl:output method="text"/>
  <xsl:template match="/"><xsl:value-of select="date:date-time()"/></xsl:template></xsl:stylesheet>"""

# (zone, UTC instant): both sides of each zone's DST change in 2026.
INSTANTS = [
    ("Asia/Kolkata", datetime(2026, 3, 10, 7, 28, tzinfo=timezone.utc)),
    ("Australia/Adelaide", datetime(2026, 4, 4, 12, 0, tzinfo=timezone.utc)),   # ACDT +10:30
    ("Australia/Adelaide", datetime(2026, 4, 5, 20, 0, tzinfo=timezone.utc)),   # ACST +09:30
    ("America/New_York", datetime(2026, 3, 8, 6, 59, tzinfo=timezone.utc)),     # EST
    ("America/New_York", datetime(2026, 3, 8, 8, 1, tzinfo=timezone.utc)),      # EDT
]

PAGE = """<!doctype html><script>
(async () => {
  const out = {lastModified: document.lastModified};
  const xhr = await new Promise(resolve => {
    const x = new XMLHttpRequest(); x.open('GET', '/doc.xml'); x.responseType = 'document';
    x.onload = () => resolve(x.response && x.response.lastModified); x.onerror = () => resolve(null); x.send();
  });
  out.xhrLastModified = xhr;
  const before = new Date();
  out.parsedLastModified = new DOMParser().parseFromString('<p>x</p>', 'text/html').lastModified;
  const sheet = new DOMParser().parseFromString(%(sheet)s, 'application/xml');
  const proc = new XSLTProcessor(); proc.importStylesheet(sheet);
  out.xslt = proc.transformToDocument(new DOMParser().parseFromString('<a/>', 'application/xml')).documentElement.textContent;
  const after = new Date();
  const pad = n => String(n).padStart(2, '0');
  const wall = d => `${pad(d.getMonth() + 1)}/${pad(d.getDate())}/${d.getFullYear()} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  out.dateWalls = [wall(before), wall(after)];
  out.dateOffset = -after.getTimezoneOffset();
  document.documentElement.dataset.probe = JSON.stringify(out);
})();
</script>""" % {"sheet": json.dumps(STYLESHEET)}


def launch_env(zone: Optional[str]) -> Dict[str, str]:
    config: Dict[str, Any] = {"navigator.platform": "Win32"}
    if zone is not None:
        config["timezone"] = zone
    return {**os.environ, "TZ": HOST_ZONE, "CAMOU_CONFIG_1": json.dumps(config)}


async def result(page: Any) -> Dict[str, Any]:
    handle = await page.wait_for_function("() => document.documentElement.dataset.probe", timeout=30000)
    return json.loads(await handle.json_value())


async def probe(binary: Path, zone: Optional[str], instant: datetime, prefs: Optional[Dict[str, Any]] = None,
                context_zone: Optional[str] = None, set_zone: Optional[str] = None, pages: int = 1) -> Dict[str, Any]:
    """What the last of `pages` pages of one context reports."""
    from playwright.async_api import async_playwright

    last_modified = format_datetime(instant, usegmt=True)
    async with async_playwright() as p:
        browser = await p.firefox.launch(executable_path=str(binary), headless=True, env=launch_env(zone),
                                         firefox_user_prefs=prefs or {})
        try:
            context = await browser.new_context(**({"timezone_id": context_zone} if context_zone else {}))
            if set_zone:
                await context.add_init_script(
                    f"if (typeof window.setTimezone === 'function') window.setTimezone({json.dumps(set_zone)});")
            for _ in range(pages):
                page = await context.new_page()
            crashed: List[bool] = []
            page.on("crash", lambda _: crashed.append(True))

            async def serve(route: Any) -> None:
                headers = {"Last-Modified": last_modified}
                if route.request.url.endswith("/doc.xml"):
                    await route.fulfill(content_type="application/xml", headers=headers, body="<a/>")
                else:
                    await route.fulfill(content_type="text/html", headers=headers, body=PAGE)

            await page.route(ORIGIN + "**", serve)
            try:
                await page.goto(ORIGIN)
                return await result(page)
            except Exception:
                if not crashed:
                    raise
                return {"crashed": True}
        finally:
            await browser.close()


async def shared_process(binary: Path, launch_zone: str, context_zone: str, instant: datetime) -> Dict[str, Any]:
    """A context with timezone_id beside one without, on file: pages, which share a process."""
    from playwright.async_api import async_playwright

    offset = "() => -new Date().getTimezoneOffset()"
    with tempfile.TemporaryDirectory(prefix="timezone-") as folder:
        file = Path(folder) / "page.html"
        file.write_text(PAGE, encoding="utf-8")
        os.utime(file, (instant.timestamp(), instant.timestamp()))
        async with async_playwright() as p:
            browser = await p.firefox.launch(executable_path=str(binary), headless=True, env=launch_env(launch_zone))
            try:
                plain = await (await browser.new_context()).new_page()
                await plain.goto(file.as_uri())
                await result(plain)
                own = await (await browser.new_context(timezone_id=context_zone)).new_page()
                await own.goto(file.as_uri())
                out = {"own": await result(own)}
                # An open document without a zone of its own follows the process, which
                # is how this shows that there is one (docs/stealth-invariants.md).
                out["openDocumentOffset"] = await plain.evaluate(offset)
                await plain.reload()
                out["plain"] = await result(plain)
                return out
            finally:
                await browser.close()


def expected_string(instant: datetime, zone: str) -> str:
    return instant.astimezone(ZoneInfo(zone)).strftime("%m/%d/%Y %H:%M:%S")


def expected_offset(zone: str, at: datetime) -> str:
    minutes = int(at.astimezone(ZoneInfo(zone)).utcoffset().total_seconds() // 60)
    sign = "-" if minutes < 0 else "+"
    return f"{sign}{abs(minutes) // 60:02d}:{abs(minutes) % 60:02d}"


def offset_minutes(zone: str) -> int:
    return int(datetime.now(timezone.utc).astimezone(ZoneInfo(zone)).utcoffset().total_seconds() // 60)


def check(failures: List[str], label: str, got: Any, want: Any) -> None:
    ok = got == want
    print(f"    [{'ok  ' if ok else 'FAIL'}] {label}: {got}" + ("" if ok else f" (expected {want})"))
    if not ok:
        failures.append(label)


def check_live(failures: List[str], label: str, got: Dict[str, Any], zone: str) -> None:
    """The current-time reads agree with JS Date in the same zone."""
    now = datetime.now(timezone.utc)
    parsed = got["parsedLastModified"]
    check(failures, f"{label} DOMParser lastModified is a wall clock of that minute",
          parsed[:16] in got["dateWalls"], True)
    check(failures, f"{label} XSLT date-time() offset", got["xslt"][-6:], expected_offset(zone, now))
    check(failures, f"{label} XSLT offset equals JS Date's", got["dateOffset"], offset_minutes(zone))


def check_zone(failures: List[str], label: str, got: Dict[str, Any], zone: str, instant: datetime) -> None:
    check(failures, f"{label} document.lastModified", got.get("lastModified"), expected_string(instant, zone))
    if got.get("lastModified"):
        check_live(failures, label, got, zone)


async def main() -> int:
    binary = resolve_binary()
    print(f"Binary: {binary}")
    failures: List[str] = []
    other = datetime(2026, 1, 15, 12, 0, tzinfo=timezone.utc)

    for zone, instant in INSTANTS:
        print(f"\n=== {zone} at {instant.isoformat()} (host zone {HOST_ZONE}) ===")
        got = await probe(binary, zone, instant)
        want = expected_string(instant, zone)
        check(failures, "document.lastModified", got.get("lastModified"), want)
        check(failures, "XMLHttpRequest document lastModified", got.get("xhrLastModified"), want)
        if got.get("lastModified"):
            check_live(failures, zone, got, zone)

    launch, own, late = "Asia/Kolkata", "America/New_York", "Australia/Adelaide"
    print(f"\n=== a context's timezone_id {own} ===")
    for claimed in (launch, None):
        got = await probe(binary, claimed, other, context_zone=own)
        check_zone(failures, f"launch zone {claimed}:", got, own, other)

    print(f"\n=== window.setTimezone({late}) over timezone_id {own} and the launch's {launch} ===")
    for pages in (1, 2):
        got = await probe(binary, launch, other, context_zone=own, set_zone=late, pages=pages)
        check_zone(failures, f"page {pages}:", got, late, other)

    print(f"\n=== timezone_id {own} beside a context with the launch's {launch}, in one process ===")
    shared = await shared_process(binary, launch, own, other)
    check(failures, "the two contexts share a process", shared["openDocumentOffset"], offset_minutes(own))
    check_zone(failures, "with timezone_id:", shared["own"], own, other)
    check_zone(failures, "without:", shared["plain"], launch, other)

    print("\n=== no claimed zone: the host zone, as stock ===")
    got = await probe(binary, None, other)
    check(failures, "document.lastModified", got.get("lastModified"), expected_string(other, HOST_ZONE))
    check(failures, "XSLT offset", got["xslt"][-6:], expected_offset(HOST_ZONE, datetime.now(timezone.utc)))

    print("\n=== JSDateTimeUTC: UTC, as stock ===")
    prefs = {"privacy.fingerprintingProtection": True, "privacy.fingerprintingProtection.overrides": "+JSDateTimeUTC"}
    got = await probe(binary, "Asia/Kolkata", other, prefs)
    check(failures, "document.lastModified", got.get("lastModified"), expected_string(other, "UTC"))
    check(failures, "XSLT offset", got["xslt"][-6:], "+00:00")

    print("\n=== a zone ICU cannot load is loud ===")
    try:
        got = await probe(binary, "Mars/Olympus_Mons", other)
    except Exception as error:
        # The browser's own documents can format a time before a page opens.
        if "Invalid timezone id: Mars/Olympus_Mons" not in str(error):
            raise
        got = {"crashed": True}
    check(failures, "the process crashes, no probe result", got, {"crashed": True})

    print()
    if failures:
        print(f"FAIL: {len(failures)} check(s): {', '.join(failures)}")
        return 1
    print("PASS: lastModified and XSLT date-time() follow the claimed zone at every instant.")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
