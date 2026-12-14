"""A Screen bound holds on both axes, and one nothing fits is dropped (#677).

fpgen keeps one condition per node, so the height's predicate replaced the
width's. A bound no recorded screen of the OS fits raised RestrictiveConstraints
instead of being dropped.
"""

import os
import sys
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import pytest  # noqa: E402

from camoufox import coherence, fingerprints, utils  # noqa: E402
from camoufox.fingerprints import Screen, generate_fingerprint  # noqa: E402
from camoufox.fpgen_model import load_fpgen  # noqa: E402
from test_intel_mac_draw import config_of, seeded, stub_host  # noqa: E402,F401

SEEDS = range(20)


@pytest.mark.parametrize("bound", [
    Screen(max_width=1366, max_height=1080),
    Screen(min_width=1920, min_height=900),
])
def test_both_axes_bound_the_draw(bound):
    for seed in SEEDS:
        screen = seeded(seed, lambda: generate_fingerprint(os="windows", screen=bound))["screen"]
        assert (bound.min_width or 0) <= screen["width"] <= (bound.max_width or 10**9), (seed, screen)
        assert (bound.min_height or 0) <= screen["height"] <= (bound.max_height or 10**9), (seed, screen)


@pytest.mark.parametrize("os_, width, height", [
    ("macos", 1366, 768),
    ("windows", 1024, 768),
    ("linux", 1024, 768),
    (None, 1024, 768),
])
def test_a_bound_nothing_fits_is_dropped_whole(os_, width, height):
    bound = Screen(max_width=width, max_height=height)
    for seed in SEEDS:
        assert seeded(seed, lambda: generate_fingerprint(os=os_, screen=bound)) == seeded(
            seed, lambda: generate_fingerprint(os=os_)
        )


# A Windows screen fits this bound, so fpgen accepts it beside the two OSes and
# then has nothing to sample for either.
@pytest.mark.parametrize("intel_mac", [False, True])
def test_a_bound_none_of_several_oses_fits_is_dropped_whole(intel_mac):
    bound = Screen(max_width=1152, max_height=864)

    def draw(screen):
        return generate_fingerprint(os=["macos", "linux"], screen=screen, intel_mac=intel_mac)

    for seed in SEEDS:
        assert seeded(seed, lambda: draw(bound)) == seeded(seed, lambda: draw(None))


def test_an_error_the_bound_did_not_cause_reaches_the_caller():
    with pytest.raises(load_fpgen().exceptions.RestrictiveConstraints):
        generate_fingerprint(os="macos", screen=Screen(max_width=1366, max_height=768), navigator={"platform": "Win32"})


def test_a_headless_launch_honours_both_axes(stub_host):  # noqa: F811
    for seed in SEEDS:
        config = config_of(seeded(seed, lambda: utils.launch_options(
            os="windows", screen=Screen(max_width=1366, max_height=1080), headless=True, i_know_what_im_doing=True,
        )))
        assert config["screen.width"] <= 1366 and config["screen.height"] <= 1080, seed


@pytest.mark.parametrize("cores", [4, 10])
@pytest.mark.parametrize("cpu", [None, {"arch": "x86"}])
@pytest.mark.parametrize("width, height", [(1366, 768), (1280, 720)])
def test_a_headful_mac_launch_on_a_display_no_mac_screen_fits(  # noqa: F811
    stub_host, monkeypatch, cores, cpu, width, height
):
    monkeypatch.setattr(fingerprints, "host_cpu_count", lambda: cores)
    # A Linux host divides its pixels by the identity's ratio, which is not this test's subject.
    monkeypatch.setattr(utils, "_physical_scale", lambda config, prefs=None: 1.0)
    display = Screen(max_width=width, max_height=height)
    with mock.patch.object(utils, "has_display", lambda env: True), mock.patch.object(
        utils, "get_screen_cons", lambda headless: display
    ), mock.patch.object(utils, "visible_height", lambda: None):
        for seed in SEEDS:
            config = config_of(seeded(seed, lambda: utils.launch_options(
                os="macos", cpu=cpu, canvas_noise=True, headless=False, i_know_what_im_doing=True,
            )))
            assert config["screen.width"] <= width and config["screen.height"] <= height, seed
            assert config["webGl:renderer"]
            assert coherence.validate(config, "mac") == [], seed
