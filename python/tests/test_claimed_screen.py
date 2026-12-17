"""
A headful launch shrinks the claimed screen to the monitor only when the result
is a size a desktop has (#699, #700); otherwise only the window is fitted. On
Linux the monitor is measured at the caller's page scale (#706).
"""

import copy
import random

import pytest
from camoufox.fingerprints import BASELINE_TASKBAR_HEIGHT, Screen, generate_fingerprint

from camoufox import coherence, utils
from test_launch_geometry import config_of, host, launch


@pytest.fixture(autouse=True)
def linux_host(monkeypatch):
    """Only a Linux host reports the monitor at the window's scale."""
    monkeypatch.setattr(utils, "OS_NAME", "lin")
    monkeypatch.setattr(utils, "visible_height", lambda: None)


FINGERPRINTS = {name: generate_fingerprint(os=name) for name in ("windows", "macos")}


def fingerprint(os_="windows", screen=(1920, 1080), window=(1900, 1000), ratio=1, x=0):
    fp = copy.deepcopy(FINGERPRINTS[os_])
    fp["screen"].update(width=screen[0], height=screen[1], availWidth=screen[0], availHeight=screen[1] - 48)
    fp["window"].update(outerWidth=window[0], outerHeight=window[1], devicePixelRatio=ratio, screenX=x, screenY=0)
    return fp


def headful(fp, monitor=(1920, 1080), **kwargs):
    with host(Screen(max_width=monitor[0], max_height=monitor[1])):
        return launch(os=None, fingerprint=fp, headless=False, **kwargs)


def screen(config):
    return config["screen.width"], config["screen.height"]


def assert_window_on_monitor(config, width, height):
    outer_w, outer_h = config["window.outerWidth"], config["window.outerHeight"]
    assert outer_w <= min(width, config["screen.availWidth"])
    assert outer_h <= config["screen.availHeight"]
    assert outer_h <= height - BASELINE_TASKBAR_HEIGHT["win"]
    assert 0 <= config["window.screenX"] <= width - outer_w
    assert 0 <= config["window.screenY"] <= height - outer_h


def test_a_portrait_monitor_does_not_make_the_screen_portrait():
    config = headful(fingerprint(x=15), monitor=(1080, 1920))

    assert screen(config) == (1920, 1080)
    assert_window_on_monitor(config, 1080, 1920)
    assert config["window.outerWidth"] == 1080


def test_a_position_inside_the_screen_is_kept_on_the_monitor():
    config = headful(fingerprint(window=(1000, 900), x=500), monitor=(1080, 1920))

    assert config["window.screenX"] == 80


def test_a_window_the_caller_asked_for_fits_a_portrait_monitor():
    with host(Screen(max_width=1080, max_height=1920)):
        # The pref pins the scale a drawn browser zoom would otherwise move
        config = launch(headless=False, window=(1600, 900),
                        firefox_user_prefs={"layout.css.devPixelsPerPx": "1"})

    assert config["screen.width"] > config["screen.height"]
    assert config["window.outerWidth"] == 1080
    assert_window_on_monitor(config, 1080, 1920)


def test_a_ratio_of_2_does_not_halve_the_screen():
    # 1745x982 at 2.2 is a 1920x1080 screen at 2 seen through a 110% zoom
    config = headful(fingerprint("macos", screen=(1745, 982), window=(1600, 900), ratio=2.2))

    assert config["window.devicePixelRatio"] == 2
    assert screen(config) == (1920, 1080)
    assert config["window.outerWidth"] == 960
    assert config["window.outerHeight"] <= 540


@pytest.mark.parametrize("pref,drawn,want", [
    # 960x540 CSS pixels is no desktop's screen: kept
    ("2", (2560, 1440), (2560, 1440)),
    # 1536x864 is
    ("1.25", (1920, 1080), (1536, 864)),
])
def test_the_monitor_is_measured_at_the_callers_page_scale(pref, drawn, want):
    config = headful(fingerprint(screen=drawn), firefox_user_prefs={"layout.css.devPixelsPerPx": pref})

    assert screen(config) == want
    css = int(1920 / float(pref)), int(1080 / float(pref))
    assert_window_on_monitor(config, *css)


@pytest.mark.parametrize("monitor,want", [
    # Narrower than 1024, then square, each with the other condition met
    ((1023, 1000), (1920, 1080)),
    ((1080, 1080), (1920, 1080)),
    ((1024, 1023), (1024, 1023)),
])
def test_the_shape_that_keeps_the_screen(monitor, want):
    assert screen(headful(fingerprint(), monitor=monitor)) == want


def test_a_callers_screen_bound_shrinks_the_claim_to_any_shape():
    with host(None):
        config = launch(os=None, fingerprint=fingerprint(), headless=False,
                        screen=Screen(max_width=1080, max_height=1920))

    assert screen(config) == (1080, 1080)


# Each pref with the scale Gecko renders it at
@pytest.mark.parametrize("pref,scale", [("1.09091", 60 / 55), ("1.66667", 60 / 36), ("2.66667", 60 / 22)])
@pytest.mark.parametrize("monitor", [(1080, 1920), (1366, 768), (3840, 2160)])
def test_a_drawn_window_never_fails_the_launch_at_a_fractional_scale(monitor, pref, scale):
    fp = fingerprint(screen=(3840, 2160), window=(3840, 2112))
    config = headful(fp, monitor=monitor, firefox_user_prefs={"layout.css.devPixelsPerPx": pref})

    assert config["window.outerWidth"] * scale <= monitor[0]
    assert config["window.outerHeight"] * scale <= monitor[1]


@pytest.mark.parametrize("host_os,os_name,drawn,size,pref,monitor,filled", [
    ("lin", "windows", 1.09091, (1760, 990), "1.09091", (1920, 1080), False),
    ("lin", "windows", 1.09091, (1760, 990), "2.66667", (1920, 1080), False),
    ("lin", "macos", 2.2, (1745, 982), "2.66667", (1920, 1080), False),
    ("lin", "macos", 2.2, (1745, 982), "1.25", (1920, 1080), False),
    ("lin", "windows", 1.09091, (1760, 990), "1.09091", (1080, 1920), False),
    # No outer size recorded: the launcher fills the window
    ("lin", "windows", 1.09091, (1760, 990), "1.09091", (1920, 1080), True),
    # Windows and macOS report the monitor already scaled
    ("win", "windows", 1.09091, (1760, 990), "1.09091", (1366, 768), False),
    ("mac", "macos", 2.2, (1745, 982), "2.66667", (1366, 768), False),
])
def test_a_pref_no_display_mode_offers_leaves_the_ratio_to_the_browser(
        monkeypatch, host_os, os_name, drawn, size, pref, monitor, filled):
    """#725: coherence moved the ratio to a display mode after the window was fitted."""
    monkeypatch.setattr(utils, "OS_NAME", host_os)
    fp = fingerprint(os_name, screen=size, window=(size[0], size[1] - 48), ratio=drawn)
    if filled:
        del fp["window"]["outerWidth"], fp["window"]["outerHeight"]
    prefs = {"layout.css.devPixelsPerPx": pref}

    config = headful(fp, monitor=monitor, firefox_user_prefs=prefs)

    assert "window.devicePixelRatio" not in config
    assert prefs == {"layout.css.devPixelsPerPx": pref}
    scale = {"1.09091": 60 / 55, "2.66667": 60 / 22, "1.25": 1.25}[pref] if host_os == "lin" else 1
    for axis, position, cap in (("Width", "X", monitor[0]), ("Height", "Y", monitor[1])):
        start, size_ = config[f"window.screen{position}"], config[f"window.outer{axis}"]
        assert start >= 0
        assert (start + size_) * scale <= cap


def test_a_headless_launch_leaves_the_ratio_to_the_browser_too():
    fp = fingerprint(screen=(1760, 990), window=(1760, 942), ratio=1.09091)

    with host(None):
        config = launch(os=None, fingerprint=fp, headless=True,
                        firefox_user_prefs={"layout.css.devPixelsPerPx": "1.09091"})

    assert "window.devicePixelRatio" not in config
    assert screen(config) == (1760, 990)


@pytest.mark.parametrize("os_name,drawn,size,pref", [
    ("windows", 1.09091, (1760, 990), "1.25"),
    ("macos", 2.2, (1745, 982), "2"),
])
def test_a_pref_that_is_a_display_mode_is_claimed(os_name, drawn, size, pref):
    fp = fingerprint(os_name, screen=size, window=(size[0], size[1] - 48), ratio=drawn)

    config = headful(fp, firefox_user_prefs={"layout.css.devPixelsPerPx": pref})

    assert config["window.devicePixelRatio"] == float(pref)


@pytest.mark.parametrize("os_name", ["windows", "macos", "linux"])
def test_a_portrait_monitor_does_not_bound_the_draw(os_name):
    """Each seed claims the screen it claims with no monitor at all."""
    # Nothing recorded fits 1080 wide; a bound of 1440 wide would be kept
    monitors = [None, Screen(max_width=1080, max_height=1920), Screen(max_width=1440, max_height=2560)]
    for seed in range(20):
        claimed = []
        for monitor in monitors:
            random.seed(seed)
            with host(monitor):
                claimed.append(screen(launch(os=os_name, headless=False)))
        assert claimed[1:] == claimed[:1] * 2, seed


# Each screen is wider than its monitor and short enough to stay landscape when cut
@pytest.mark.parametrize("monitor, drawn", [
    ((1080, 1920), (1366, 768)), ((1440, 2560), (1920, 1080)), ((1200, 1200), (1366, 768)),
])
def test_a_portrait_monitor_shrinks_no_screen(monitor, drawn):
    config = headful(fingerprint(screen=drawn, window=(1300, 700)), monitor=monitor)

    assert screen(config) == drawn
    assert_window_on_monitor(config, *monitor)


def test_a_dock_that_leaves_less_than_a_kept_screen(monkeypatch):
    """macOS's visible frame (#514) still bounds the window's height."""
    monkeypatch.setattr(utils, "OS_NAME", "mac")
    monkeypatch.setattr(utils, "visible_height", lambda: 600)

    config = headful(fingerprint("macos", window=(1700, 1000)), monitor=(1000, 900))

    assert screen(config) == (1920, 1080)
    assert (config["window.outerWidth"], config["window.outerHeight"]) == (1000, 600)


def test_a_monitor_shorter_than_the_taskbar_leaves_no_negative_window():
    config = headful(fingerprint(window=(1300, 700)), monitor=(1000, 40))

    assert config["window.outerHeight"] == 40


@pytest.mark.parametrize("ratio,want", [
    # Their six-digit prefs round to 36 and 55 app units, the ratios themselves (#749)
    (5 / 3, (1152, 648)),
    (12 / 11, (1760, 990)),
])
def test_the_screen_is_cut_at_the_scale_the_browser_renders_at(monkeypatch, ratio, want):
    # No display mode offers these, so the ratio is reached by repairing a zoomed one
    monkeypatch.setitem(coherence.DISPLAY_MODES, "win", (ratio,))
    with host(None):
        config = launch(os=None, fingerprint=fingerprint(screen=(3840, 2160), window=(600, 400), ratio=ratio * 1.1),
                        headless=False, screen=Screen(max_width=1920, max_height=1080))

    assert config["window.devicePixelRatio"] == ratio
    assert screen(config) == want


@pytest.mark.parametrize("pref,monitor,want", [
    # 60 app units per CSS pixel / 2.66667 rounds to 22, so it renders at 60/22
    ("2.66667", (3840, 2160), (1408, 792)),
    # Gecko divides as float32: 60 / 4.8 rounds to 12 there and to 13 in float64
    ("4.8", (7680, 4320), (1536, 864)),
])
def test_the_window_is_fitted_at_the_scale_gecko_rounds_the_pref_to(pref, monitor, want):
    fp = fingerprint(screen=(3840, 2160), window=(3840, 2112))
    config = headful(fp, monitor=monitor, firefox_user_prefs={"layout.css.devPixelsPerPx": pref})

    assert screen(config) == want


def test_a_drawn_zoom_moves_to_the_scale_gecko_rounds_the_pref_to():
    fp = fingerprint(screen=(3520, 1980), window=(3520, 1932), ratio=1.09091)

    with host(None):
        config = launch(os=None, fingerprint=fp, headless=True,
                        firefox_user_prefs={"layout.css.devPixelsPerPx": "2.66667"})

    # 3520 x 1.09091 device pixels, at 60/22
    assert screen(config) == (1408, 792)


@pytest.mark.parametrize("drawn,css,want", [
    # Windows at 175% renders at 60/34 (#762): a 3840x2160 monitor is 2176x1224
    (60 / 34, (2176, 1224), (2176, 1224)),
    # a preset stores the ratio truncated to 15 digits
    (1.76470588235294, (2176, 1224), (2176, 1224)),
    # fpgen also records the nominal 1.75, which renders at 60/34 as well
    (1.75, (2194, 1234), (2176, 1224)),
    # 60/35 is no display mode: a zoom, repaired to the nearest one
    (60 / 35, (2240, 1260), (2176, 1224)),
])
def test_a_windows_ratio_is_claimed_at_the_scale_the_browser_renders_at(drawn, css, want):
    fp = fingerprint(screen=(3840, 2160), window=(3840, 2112))
    fp["screen"].update(width=css[0], height=css[1], availWidth=css[0], availHeight=css[1] - 48)
    fp["window"].update(devicePixelRatio=drawn, outerWidth=css[0], outerHeight=css[1] - 48)

    with host(None):
        config = launch(os=None, fingerprint=fp, headless=True)

    # an exact 60/34 is no repair: the config leaves the ratio to the browser
    assert config.get("window.devicePixelRatio", 60 / 34) == 60 / 34
    assert screen(config) == want


def test_a_preset_ratio_never_reaches_the_config():
    # A preset stores 60/34 truncated to 15 digits; its ratio is not claimed, the browser reports its own (#762)
    from camoufox.fingerprints import load_presets

    preset = next(p for p in load_presets("150")["presets"]["windows"]
                  if p["screen"]["devicePixelRatio"] == 1.76470588235294)
    with host(None):
        config = launch(os=None, fingerprint_preset=preset, headless=False)

    assert "window.devicePixelRatio" not in config


def test_a_mac_zoom_is_still_repaired():
    fp = fingerprint(os_="macos", screen=(1200, 750), window=(1200, 702), ratio=2.4)

    with host(None):
        config = launch(os=None, fingerprint=fp, headless=True)

    assert config["window.devicePixelRatio"] == 2
    assert screen(config) == (1440, 900)


SCALE_PREF = "layout.css.devPixelsPerPx"


def options_for_pref(value):
    """A headful launch of an identity drawn at a browser zoom, with a caller's scale pref."""
    fp = fingerprint(screen=(1760, 990), window=(1760, 942), ratio=1.09091)
    with host(Screen(max_width=1920, max_height=1080)):
        return utils.launch_options(fingerprint=fp, headless=False, i_know_what_im_doing=True,
                                    firefox_user_prefs={SCALE_PREF: value})


# Firefox reads <= 0 and an empty value as the system's scale (#750)
@pytest.mark.parametrize("value", ["-1", "0", "", "-0.5"])
def test_a_pref_that_names_the_systems_scale_is_no_pref(value):
    options = options_for_pref(value)

    assert config_of(options)["window.devicePixelRatio"] == 1
    assert options["firefox_user_prefs"][SCALE_PREF] == "1"


@pytest.mark.parametrize("value", ["abc", "nan", "inf", "-inf", "1e39", "1e-40", "1e-50", "1e-400", " 2", "1_0", "0x2", 2, 2.0, 1.5, True, None])
def test_a_pref_firefox_cannot_take_as_a_scale_is_refused(value):
    with pytest.raises(ValueError, match="layout.css.devPixelsPerPx"):
        options_for_pref(value)
