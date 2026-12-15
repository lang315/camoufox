"""A context claims the core count its browser's launch reports (#717).

Every context of a browser runs on the same cores, and a page measures them. A
context claimed the count its own identity drew instead.
"""

import asyncio
import os
import re
import sys
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import pytest  # noqa: E402

from camoufox import async_api, cpu_affinity, fingerprints, sync_api, utils  # noqa: E402

from test_intel_mac_draw import stub_host  # noqa: E402,F401

ARM, INTEL = 3, 1  # general.cpu_identity: utils.cpu_identity_pref
K = "navigator.hardwareConcurrency"
DRAWS = 20
APPLE_PRESET = {
    "navigator": {"platform": "MacIntel", "hardwareConcurrency": 24},
    "screen": {"width": 1920, "height": 1080},
    "webgl": {"unmaskedVendor": "Apple", "unmaskedRenderer": "Apple M1, or similar"},
}
INTEL_MAC_PRESET = {
    **APPLE_PRESET,
    "webgl": {"unmaskedVendor": "Intel Inc.", "unmaskedRenderer": "Intel(R) HD Graphics 400, or similar"},
}
AMD_APU_PRESET = {
    "navigator": {"platform": "Win32", "hardwareConcurrency": 8},
    "screen": {"width": 1920, "height": 1080},
    "webgl": {"unmaskedVendor": "Google Inc. (AMD)", "unmaskedRenderer": "ANGLE (AMD, Radeon HD 3200 Graphics Direct3D11 vs_5_0 ps_5_0), or similar"},
}


def launch_on(host, **kwargs):
    """The launch options of a launch on a host of `host` cores."""
    with mock.patch.object(fingerprints, "host_cpu_count", lambda: host):
        return utils.launch_options(canvas_noise=True, headless=True, i_know_what_im_doing=True, **kwargs)


def browser_of(from_options, cpu_identity=None):
    """The browser NewBrowser makes of those options, with no process behind it."""
    if cpu_identity:
        from_options["firefox_user_prefs"]["general.cpu_identity"] = cpu_identity
    playwright = mock.MagicMock()
    playwright.firefox.launch.return_value.version = "159.0"
    # The mock's driver pid reads as 1: never pin it.
    with mock.patch.object(cpu_affinity, "supported", lambda: False):
        return sync_api.NewBrowser(playwright, from_options=from_options)


def claimed(script):
    """The count a page of the context gets."""
    return int(re.search(r"setNavigatorHardwareConcurrency\((\d+)\)", script).group(1))


def counts(browser, draws=DRAWS, **kwargs):
    seen = set()
    for _ in range(draws):
        context = sync_api.NewContext(browser, **kwargs)
        seen.add(claimed(context.add_init_script.call_args[0][0]))
    return seen


@pytest.mark.parametrize("os_", ["windows", "linux", "macos"])
def test_every_context_claims_the_launchs_count(stub_host, os_):
    browser = browser_of(launch_on(12, os=os_))
    assert counts(browser, os=os_) == {12}


def test_a_count_the_caller_set_is_the_launchs(stub_host):
    browser = browser_of(launch_on(16, os="windows", config={K: 6}))
    assert counts(browser, os="windows") == {6}


@pytest.mark.parametrize(
    "host, cpu_identity, claim",
    [(22, ARM, 20), (22, INTEL, 20), (4, ARM, 8), (4, INTEL, 4)],
)
def test_a_mac_context_takes_the_count_its_mac_has(stub_host, host, cpu_identity, claim):
    # The launch is Linux, whose count is the host's own.
    browser = browser_of(launch_on(host, os="linux"), cpu_identity)
    assert counts(browser, os="macos") == {claim}


@pytest.mark.parametrize(
    "preset, cpu_identity, host, claim",
    [(APPLE_PRESET, ARM, 12, 12), (APPLE_PRESET, ARM, 22, 20), (APPLE_PRESET, ARM, 6, 8),
     (INTEL_MAC_PRESET, INTEL, 22, 16),
     # An AMD iGPU beside a count only Intel reports: the next count machines ship with.
     (AMD_APU_PRESET, INTEL, 18, 16), (AMD_APU_PRESET, INTEL, 22, 20)],
)
def test_a_presets_count_is_replaced(stub_host, preset, cpu_identity, host, claim):
    browser = browser_of(launch_on(host, os="linux"), cpu_identity)
    assert counts(browser, draws=1, preset=preset) == {claim}


def test_the_callers_override_is_kept(stub_host):
    for preset in (None, APPLE_PRESET):
        fp = fingerprints.generate_context_fingerprint(
            preset=preset, os="macos", config_overrides={K: 14}, launch_cores=8
        )
        assert claimed(fp["init_script"]) == fp["config"][K] == 14


def test_an_async_context_claims_the_launchs_count(stub_host):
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
    assert {claimed(call[0][0]) for call in context.add_init_script.call_args_list} == {12}


def test_a_browser_camoufox_did_not_launch_keeps_the_drawn_count(stub_host):
    browser = mock.MagicMock()
    browser.version = "159.0"
    assert len(counts(browser, draws=60, os="windows")) > 1
