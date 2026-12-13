"""Temporary: viewport-fractional-scale's calls in Playwright's own Firefox (#693)."""

import asyncio
import importlib.util
from importlib.metadata import version
from pathlib import Path

from playwright.async_api import async_playwright

GUARD = Path(__file__).resolve().parents[2] / "browser/tests/playwright/patches/viewport-fractional-scale.py"
spec = importlib.util.spec_from_file_location("guard", GUARD)
guard = importlib.util.module_from_spec(spec)
spec.loader.exec_module(guard)


async def main():
    async with async_playwright() as p:
        for ratio in guard.RATIOS:
            browser = await p.firefox.launch(firefox_user_prefs={"layout.css.devPixelsPerPx": str(ratio)})
            print(f"Playwright {version('playwright')}, Firefox {browser.version}, ratio {ratio}", flush=True)
            page = await browser.new_page(no_viewport=True)
            for failure in await guard.set_sizes(page, ratio):
                print(f"  {failure}", flush=True)
            await browser.close()


asyncio.run(main())
