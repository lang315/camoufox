"""Every context of a launched browser is told what to answer for HEVC (#739).

The browser reads the launch's mediaCapabilities keys for every context, so a
context whose OS differs from the launch's claimed the wrong decoders. The init
script gives each context its own state (window.setHevcSupport): the host's own
OS the real decoder, another Windows or macOS "yes", another Linux "no".
"""

import asyncio
import re

import pytest

from camoufox import utils
from camoufox.async_api import AsyncNewBrowser, AsyncNewContext
from camoufox.sync_api import NewBrowser, NewContext

from test_canvas_seed_follows_rendering_plan import (  # noqa: F401
    AsyncFakePlaywright,
    FakePlaywright,
    no_display,
)

HEVC_CALL = re.compile(r'setHevcSupport\("(\w+)"\)')
CALLER_KEYS = {"mediaCapabilities:canPlayType": {"hvc1": "maybe"}}
_DECODES = {"supported": True, "smooth": True, "powerEfficient": True}
# Exactly what the launcher itself claims for a Windows identity on a Linux host.
CALLER_KEYS_AS_THE_LAUNCHERS = {
    "mediaCapabilities:canPlayType": {"hvc1": "probably", "hev1": "probably"},
    "mediaCapabilities:decodingInfo": {"hvc1": _DECODES, "hev1": _DECODES},
}


@pytest.fixture
def host(monkeypatch):
    def on(os_key):
        monkeypatch.setattr(utils, "_host_os_key", lambda: os_key)

    return on


def launch(os, **kwargs):
    browser = NewBrowser(FakePlaywright(), os=os, headless=True, i_know_what_im_doing=True, **kwargs)
    return any_cpu(browser)


def any_cpu(browser):
    # The CPU the launch drew would refuse some OSes, whatever HEVC says.
    browser._camoufox_cpu_identity = None
    return browser


def sent(browser):
    return [HEVC_CALL.findall(script) for context in browser.contexts for script in context.scripts]


@pytest.mark.parametrize(
    "host_os, launch_os, context_os, want",
    [
        ("lin", "windows", "linux", "real"),
        ("lin", "windows", "windows", "yes"),
        ("lin", "windows", "macos", "yes"),
        ("lin", "linux", "linux", "real"),
        ("mac", "linux", "macos", "real"),
        ("mac", "linux", "windows", "yes"),
        ("mac", "windows", "linux", "no"),
        ("win", "macos", "windows", "real"),
    ],
)
def test_a_context_is_sent_its_own_hevc_state(host, host_os, launch_os, context_os, want):
    host(host_os)
    browser = launch(launch_os)
    NewContext(browser, os=context_os)
    assert sent(browser) == [[want]]


def test_a_preset_context_states_its_presets_os(host):
    host("mac")
    browser = launch("windows")
    NewContext(browser, preset={"navigator": {"platform": "Linux x86_64"}})
    assert sent(browser) == [["no"]]


@pytest.mark.parametrize(
    "launch_os, keys",
    [("windows", CALLER_KEYS), ("linux", CALLER_KEYS), ("windows", CALLER_KEYS_AS_THE_LAUNCHERS)],
)
def test_a_callers_codec_keys_are_not_overridden(host, launch_os, keys):
    host("lin")
    browser = launch(launch_os, config=dict(keys))
    NewContext(browser, os=launch_os)
    assert sent(browser) == [[]]


def test_a_preset_context_of_no_platform_is_sent_nothing(host):
    host("mac")
    browser = launch("windows")
    NewContext(browser, preset={"navigator": {}})
    assert sent(browser) == [[]]


def test_copied_launch_options_still_tell_their_contexts(host):
    host("lin")
    options = utils.launch_options(os="windows", headless=True, i_know_what_im_doing=True)
    browser = any_cpu(NewBrowser(FakePlaywright(), from_options={**options, "slow_mo": 1}))
    NewContext(browser, os="linux")
    assert sent(browser) == [["real"]]


def test_options_the_launcher_did_not_build_tell_their_contexts_nothing(host):
    host("lin")
    browser = any_cpu(NewBrowser(FakePlaywright(), from_options={"headless": True, "env": {}}))
    NewContext(browser, os="linux")
    assert sent(browser) == [[]]


def test_a_browser_launched_without_newbrowser_is_sent_nothing(host):
    host("lin")
    browser = FakePlaywright().launch(
        **utils.launch_options(os="windows", headless=True, i_know_what_im_doing=True)
    )
    NewContext(browser, os="linux")
    assert sent(browser) == [[]]


def test_the_async_api_sends_it_too(host):
    host("lin")

    async def run():
        browser = await AsyncNewBrowser(
            AsyncFakePlaywright(), os="windows", headless=True, i_know_what_im_doing=True
        )
        await AsyncNewContext(any_cpu(browser), os="linux")
        return sent(browser)

    assert asyncio.run(run()) == [["real"]]
