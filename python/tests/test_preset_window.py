"""
A preset records no window size, so launch_options() fills window.outer* from
the available screen the identity will report (#671). Without it the browser
opens at browser-init.patch's 1280x1040 on any screen.
"""

import copy

import orjson
import pytest
from camoufox.fingerprints import Screen

from camoufox import utils
from test_launch_geometry import host, launch

PRESETS = orjson.loads(
    (utils.Path(utils.__file__).parent / "fingerprint-presets-v150.json").read_bytes()
)["presets"]
# Recorded at devicePixelRatio 1, so headed and headless claim the same screen
SMALL = PRESETS["windows"][4]  # 1366x768
# Recorded at 1.5, so headless swaps in a screen real devices report at 1
SCALED = PRESETS["windows"][7]  # 1280x720


@pytest.fixture(autouse=True)
def linux_host(monkeypatch):
    """The display checks read the host OS and its visible frame."""
    monkeypatch.setattr(utils, "OS_NAME", "lin")
    monkeypatch.setattr(utils, "visible_height", lambda: None)


def outer(config):
    return config.get("window.outerWidth"), config.get("window.outerHeight")


def screen(config):
    return config["screen.width"], config["screen.height"]


def preset_launch(preset=SMALL, display=None, headless=True, **kwargs):
    with host(display):
        return launch(fingerprint_preset=preset, headless=headless, **kwargs)


class TestPresetWindow:
    @pytest.mark.parametrize("headless", [True, False])
    def test_the_window_is_the_available_screen(self, headless):
        # 1366x768 less the Windows taskbar, not the browser's 1280x1040
        assert outer(preset_launch(headless=headless)) == (1366, 720)

    def test_a_small_display_bounds_it(self):
        config = preset_launch(display=Screen(max_width=1280, max_height=720), headless=False)

        assert outer(config) == (1280, 672)

    def test_a_scaled_preset_headed(self):
        assert outer(preset_launch(SCALED, headless=False)) == (1280, 672)

    def test_a_scaled_preset_headless_fills_from_the_screen_it_claims(self):
        config = preset_launch(SCALED)

        assert outer(config) == (config["screen.availWidth"], config["screen.availHeight"])

    def test_a_callers_page_scale_bounds_the_filled_window(self):
        config = preset_launch(
            display=Screen(max_width=1920, max_height=1080), headless=False,
            firefox_user_prefs={"layout.css.devPixelsPerPx": "2"},
        )

        # Only the window: the screen is the preset's, as without the pref
        assert screen(config) == (1366, 768)
        assert outer(config) == (960, 492)

    def test_a_callers_page_scale_bounds_a_drawn_screen(self):
        fingerprint = utils.generate_fingerprint(os="windows")
        # A window the 1100x700 CSS monitor holds, on a screen it does not. The
        # ratio is pinned: a drawn browser zoom moves to the pref's scale.
        fingerprint["window"].update(outerWidth=1000, outerHeight=600, devicePixelRatio=1)
        fingerprint["screen"].update(width=1920, height=1080, availWidth=1920, availHeight=1032)

        def drawn(**kwargs):
            with host(Screen(max_width=2200, max_height=1400)):
                return launch(fingerprint=copy.deepcopy(fingerprint), headless=False, **kwargs)

        plain = drawn()
        scaled = drawn(firefox_user_prefs={"layout.css.devPixelsPerPx": "2"})

        assert (screen(plain), screen(scaled)) == ((1920, 1080), (1100, 700))

    def test_a_bad_page_scale_fails_a_headed_launch(self):
        with pytest.raises(ValueError, match="could not convert"):
            preset_launch(display=Screen(max_width=1920, max_height=1080), headless=False,
                          firefox_user_prefs={"layout.css.devPixelsPerPx": "abc"})

    def test_a_bad_page_scale_does_not_fail_a_headless_launch(self):
        # No monitor bounds a headless window, so nothing reads the pref
        config = preset_launch(firefox_user_prefs={"layout.css.devPixelsPerPx": "abc"})

        assert outer(config) == (1366, 720)

    def test_a_fingerprint_with_no_outer_size(self):
        with host(None):
            fingerprint = utils.generate_fingerprint(os="windows")
            fingerprint = copy.deepcopy(fingerprint)
            del fingerprint["window"]["outerWidth"], fingerprint["window"]["outerHeight"]
            fingerprint["window"]["screenX"] = 40
            config = launch(fingerprint=fingerprint, headless=True)

        assert outer(config) == (config["screen.availWidth"], config["screen.availHeight"])
        # A window as wide as the screen has no room to sit 40 px in
        assert config["window.screenX"] == 0


class TestCallerGeometry:
    """A screen or window key makes the geometry the caller's; only a missing
    outer axis is filled, and never past the screen the browser reports."""

    def test_a_pinned_size_is_kept(self):
        config = preset_launch(config={"window.outerWidth": 1000, "window.outerHeight": 600})

        assert outer(config) == (1000, 600)

    def test_one_pinned_axis_fills_the_other(self):
        assert outer(preset_launch(config={"window.outerWidth": 1000})) == (1000, 720)

    def test_a_narrow_screen(self):
        assert outer(preset_launch(config={"screen.width": 800})) == (800, 720)

    def test_a_short_screen(self):
        # availHeight reads 600 - 48, whatever the preset recorded
        assert outer(preset_launch(config={"screen.height": 600})) == (1366, 552)

    def test_a_smaller_available_screen(self):
        assert outer(preset_launch(config={"screen.availWidth": 900})) == (900, 720)

    @pytest.mark.parametrize("key,value,want", [
        ("window.screenX", 40, (1280, 720)),
        ("window.innerWidth", 800, (1280, 720)),
        ("window.outerHeight", 600, (1280, 600)),
    ])
    def test_a_filled_axis_stays_inside_the_monitor(self, key, value, want):
        config = preset_launch(display=Screen(max_width=1280, max_height=720), headless=False, config={key: value})

        assert outer(config) == want

    def test_a_filled_height_stays_inside_the_visible_frame(self, monkeypatch):
        monkeypatch.setattr(utils, "visible_height", lambda: 640)

        config = preset_launch(display=Screen(max_width=1920, max_height=1080), headless=False,
                               config={"window.screenX": 0})

        assert outer(config) == (1366, 640)

    # 960x540 CSS pixels; a window holds its viewport plus 86px of chrome
    @pytest.mark.parametrize("inner,want", [
        ((800, 500), (960, None)),
        ((1000, 400), (None, 540)),
        ((960, 454), (960, 540)),
        ((961, 455), (None, None)),
    ])
    def test_an_axis_that_cannot_hold_a_pinned_viewport_stays_unset(self, inner, want):
        config = preset_launch(
            display=Screen(max_width=1920, max_height=1080), headless=False,
            firefox_user_prefs={"layout.css.devPixelsPerPx": "2"},
            config={"window.innerWidth": inner[0], "window.innerHeight": inner[1]},
        )

        assert outer(config) == want

    # The fit check reads the scale Gecko renders the pref at: 8/3 is 60/22 (#749)
    @pytest.mark.parametrize("ratio,want", [
        (1.0909090909090908, (1760, 990)), (5 / 3, (1152, 648)), (8 / 3, (704, 396)),
    ])
    def test_a_ratio_the_pref_rounds_to_app_units(self, ratio, want):
        config = preset_launch(PRESETS["windows"][0], display=Screen(max_width=1920, max_height=1080),
                               headless=False, config={"window.devicePixelRatio": ratio})

        assert outer(config) == want

    # A hand-written preset can carry part of a screen
    @pytest.mark.parametrize("part,headless,want", [
        ({"width": 1600}, True, (1600, None)),
        ({"width": 1600}, False, (1600, None)),
        ({"availWidth": 1920, "availHeight": 1040}, True, (1920, 1040)),
        ({"availWidth": 1920, "availHeight": 1040}, False, (1920, 1032)),
    ])
    def test_a_partial_screen(self, part, headless, want):
        preset = {**PRESETS["windows"][0], "screen": part}

        assert outer(preset_launch(preset, display=Screen(max_width=1920, max_height=1080), headless=headless)) == want

    def test_a_filled_size_survives_the_float_product(self):
        # 2.06897 renders at 60/29, and int(1740 / (60/29)) * (60/29) passes 1740
        config = preset_launch(PRESETS["windows"][0], display=Screen(max_width=1740, max_height=1080),
                               headless=False, firefox_user_prefs={"layout.css.devPixelsPerPx": "2.06897"})

        assert outer(config)[0] == 840

    def test_a_pinned_size_that_does_not_fit_raises(self):
        with pytest.raises(ValueError, match="window.outerHeight 900 at display scale 1 needs 900 pixels"):
            preset_launch(display=Screen(max_width=1280, max_height=720), headless=False,
                          config={"window.outerHeight": 900})

    @pytest.mark.parametrize("off", [{"headless": True}, {"headless": False, "virtual_display": ":99"}])
    def test_no_monitor_bounds_a_window_nobody_sees(self, off):
        config = preset_launch(display=Screen(max_width=800, max_height=600), config={"window.screenX": 0}, **off)

        assert outer(config) == (1366, 720)

    def test_a_pinned_position_stays(self):
        config = preset_launch(config={"window.screenX": 40})

        assert (config["window.screenX"], outer(config)) == (40, (1366, 720))
