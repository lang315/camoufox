"""
A launch with no real display renders at devicePixelRatio 1, so the identity it
draws, and each of its contexts, claims a screen recorded at 1 (#887). A MacBook's
1512x982 exists only at 2.
"""

import pytest
from camoufox.fingerprints import Screen, generate_context_fingerprint, generate_fingerprint

from camoufox.utils import attach_launch_window, launch_options
from test_launch_geometry import config_of

# Every macOS screen fpgen's model-2/2026 records for Firefox at a ratio of 1.
# 65% of the Macs it draws without the condition claim another.
MAC_AT_1 = {(2560, 1440), (1920, 1080), (3440, 1440), (3840, 2160), (1280, 800)}
DRAWS = 12


def options(**kwargs):
    # A small window, or a context claims the launch's screen because its own cannot hold it
    return launch_options(**{"os": "macos", "headless": True, "window": (1000, 700), "i_know_what_im_doing": True, **kwargs})


def screen(config):
    return config["screen.width"], config["screen.height"]


def context_screens(from_options, **kwargs):
    class Browser:
        pass

    browser = attach_launch_window(Browser(), from_options, **kwargs)
    return {
        screen(generate_context_fingerprint(os="macos", launch_window=browser._camoufox_launch_window)["config"])
        for _ in range(DRAWS)
    }


@pytest.mark.parametrize("display", [{"headless": True}, {"headless": False, "virtual_display": ":99"}])
def test_a_launch_with_no_real_display_claims_a_screen_recorded_at_1(display):
    assert {screen(config_of(options(**display))) for _ in range(DRAWS)} <= MAC_AT_1


@pytest.mark.parametrize("virtual", [False, True])
def test_its_contexts_do_too(virtual):
    assert context_screens(options(headless=not virtual), virtual_display=virtual) <= MAC_AT_1


@pytest.mark.parametrize("ratio", [
    {"firefox_user_prefs": {"layout.css.devPixelsPerPx": "2"}}, {"config": {"window.devicePixelRatio": 2}},
])
def test_a_ratio_the_caller_set_leaves_the_draw_alone(ratio, monkeypatch):
    from camoufox import utils

    asked = []
    monkeypatch.setattr(utils, "generate_fingerprint", lambda **kw: asked.append(kw) or generate_fingerprint(**kw))
    from_options = options(**ratio)
    assert not asked[0].get("unscaled")
    assert not context_screens(from_options) <= MAC_AT_1


def test_a_caller_screen_bound_comes_before_the_ratio():
    """No Mac is recorded between 1400x850 and 1600x1000 at 1, and several are at 2."""
    bound = Screen(min_width=1400, max_width=1600, min_height=850, max_height=1000)
    width, height = screen(config_of(options(screen=bound)))
    assert 1400 <= width <= 1600 and 850 <= height <= 1000


def test_a_bound_nothing_fits_keeps_the_ratio():
    for _ in range(DRAWS):
        drawn = generate_fingerprint(os="macos", screen=Screen(max_width=100, max_height=100), unscaled=True)
        assert drawn["window"]["devicePixelRatio"] == 1
