"""A context of its launch's own OS takes the launch's font list (#790).

The launch's list decides which families load, for every context. A context that
drew another recorded list claimed families the browser could not draw.
"""

import asyncio
import json
import os
import re
import sys
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import pytest  # noqa: E402

from camoufox import async_api, fingerprints, sync_api, utils  # noqa: E402

from test_context_core_count import APPLE_PRESET, ARM, browser_of, launch_on  # noqa: E402
from test_intel_mac_draw import stub_host  # noqa: E402,F401

DRAWS = 8


def sent(script, setter):
    """The argument a page of the context hands `setter`."""
    return json.loads(re.search(rf'w\.{setter}\(("(?:[^"\\]|\\.)*")\)', script).group(1))


def contexts(browser, setter="setFontList", draws=DRAWS, **kwargs):
    seen = set()
    for _ in range(draws):
        context = sync_api.NewContext(browser, **kwargs)
        seen.add(sent(context.add_init_script.call_args[0][0], setter))
    return seen


def fonts_of(from_options):
    return ",".join(utils._launch_config(from_options)["fonts"])


@pytest.mark.parametrize("os_", ["windows", "linux", "macos"])
def test_a_context_of_the_launchs_os_takes_its_fonts(stub_host, os_):
    from_options = launch_on(12, os=os_)
    assert contexts(browser_of(from_options), os=os_) == {fonts_of(from_options)}


def test_a_linux_contexts_voices_follow_the_same_list(stub_host):
    # The two Ubuntu releases a launch's list can name speak with different voices.
    grids = json.dumps({"speechd": {"languages": [["Of the launch", "en"]], "variants": ["none"]}}, separators=(",", ":"))
    from_options = launch_on(12, os="linux")
    config = {**utils._launch_config(from_options), "voices:speechd": json.loads(grids)["speechd"]}
    with mock.patch.object(utils, "_launch_config", lambda _: config):
        browser = browser_of(from_options)
    assert contexts(browser, "setSpeechVoices", os="linux") == {grids}


def test_the_callers_own_launch_fonts_reach_the_context(stub_host):
    from_options = launch_on(12, os="windows", fonts=["Arial", "Tahoma"], custom_fonts_only=True)
    assert contexts(browser_of(from_options), os="windows") == {"Arial,Tahoma"}


def test_a_context_of_another_os_draws_its_own(stub_host):
    from_options = launch_on(12, os="windows")
    seen = contexts(browser_of(from_options), draws=30, os="linux")
    assert fonts_of(from_options) not in seen and len(seen) > 1


def test_the_callers_override_is_kept(stub_host):
    record = {"navigator.platform": "Win32", "fonts": ["Tahoma"]}
    fp = fingerprints.generate_context_fingerprint(
        os="windows", config_overrides={"fonts": ["Arial"]}, launch_fonts=record
    )
    assert sent(fp["init_script"], "setFontList") == "Arial"


def test_a_preset_of_the_launchs_os_takes_its_fonts(stub_host):
    # The launcher draws a preset's list, so it is no more the caller's than a drawn identity's.
    from_options = launch_on(12, os="macos")
    assert contexts(browser_of(from_options, ARM), preset=APPLE_PRESET) == {fonts_of(from_options)}


def test_a_preset_of_another_os_keeps_its_draw(stub_host):
    from_options = launch_on(12, os="linux")
    assert len(contexts(browser_of(from_options, ARM), draws=30, preset=APPLE_PRESET)) > 1


def test_a_presets_own_fonts_stay_when_the_draw_fails(stub_host):
    from_options = launch_on(12, os="macos")
    browser = browser_of(from_options, ARM)
    with mock.patch.object(fingerprints, "_generate_random_font_subset", side_effect=OSError("no lists")):
        assert contexts(browser, draws=1, preset={**APPLE_PRESET, "fonts": ["Menlo"]}) == {"Menlo"}


def test_an_async_context_takes_the_launchs_fonts(stub_host):
    from_options = launch_on(12, os="windows")
    playwright = mock.MagicMock()
    browser = mock.MagicMock()
    browser.version = "159.0"
    context = mock.AsyncMock()
    browser.new_context = mock.AsyncMock(return_value=context)
    playwright.firefox.launch = mock.AsyncMock(return_value=browser)

    async def run():
        launched = await async_api.AsyncNewBrowser(playwright, from_options=from_options)
        for _ in range(DRAWS):
            await async_api.AsyncNewContext(launched, os="windows")

    asyncio.run(run())
    assert {sent(c[0][0], "setFontList") for c in context.add_init_script.call_args_list} == {fonts_of(from_options)}


def test_a_browser_camoufox_did_not_launch_keeps_the_draw(stub_host):
    browser = mock.MagicMock()
    browser.version = "159.0"
    assert len(contexts(browser, draws=30, os="windows")) > 1
