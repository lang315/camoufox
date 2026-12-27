"""
A caller's screen or window in `config`: the drawn values fit it, and no value
the caller set changes (#881).
"""

import copy

import pytest
from camoufox.fingerprints import BASELINE_TASKBAR_HEIGHT, Screen, generate_fingerprint

from test_launch_geometry import host, launch

SCREEN = {"screen.width": 1280, "screen.height": 800}
OSES = {"windows": "win", "macos": "mac", "linux": "lin"}
FINGERPRINTS = {name: generate_fingerprint(os=name) for name in OSES}


def drawn(os_name):
    """A machine larger than the caller's screen, its window on a second monitor."""
    fp = copy.deepcopy(FINGERPRINTS[os_name])
    fp["screen"].update(width=2560, height=1440, availWidth=2560, availHeight=1400)
    fp["window"].update(outerWidth=2576, outerHeight=1416, screenX=-8, screenY=-1088)
    return fp


def launched(os_name, config, headless):
    with host(None):
        return launch(os=None, fingerprint=drawn(os_name), config=config, headless=headless)


@pytest.mark.parametrize("headless", (True, False))
@pytest.mark.parametrize("os_name", OSES)
@pytest.mark.parametrize("extra", (
    {},
    {"screen.availHeight": 700},
    {"window.outerWidth": 2000},
    {"window.innerWidth": 1200, "window.innerHeight": 600},
), ids=("screen", "avail", "outer", "inner"))
def test_the_drawn_values_fit_a_callers_screen(os_name, extra, headless):
    caller = {**SCREEN, **extra}
    config = launched(os_name, caller, headless)

    assert {key: config[key] for key in caller} == caller
    avail_height = caller.get("screen.availHeight", 800 - BASELINE_TASKBAR_HEIGHT[OSES[os_name]])
    assert (config["screen.availWidth"], config["screen.availHeight"]) == (1280, avail_height)
    outer_width, outer_height = config["window.outerWidth"], config["window.outerHeight"]
    assert outer_width == caller.get("window.outerWidth", 1280)
    assert outer_height <= avail_height
    assert 0 <= config["window.screenX"] <= max(0, 1280 - outer_width)
    assert 0 <= config["window.screenY"] <= 800 - outer_height


@pytest.mark.parametrize("os_name", OSES)
def test_a_drawn_position_is_on_the_screen_beside_a_callers_window(os_name):
    config = launched(os_name, {"window.outerWidth": 1600, "window.outerHeight": 900}, True)

    assert (config["window.outerWidth"], config["window.outerHeight"]) == (1600, 900)
    assert config["screen.availHeight"] == 1440 - BASELINE_TASKBAR_HEIGHT[OSES[os_name]]
    assert 0 <= config["window.screenX"] <= 2560 - 1600
    assert 0 <= config["window.screenY"] <= 1440 - 900


def test_a_window_asked_for_is_kept_beside_a_callers_screen():
    with host(None):
        config = launch(config=SCREEN, window=(1600, 900), headless=True)

    assert (config["window.outerWidth"], config["window.outerHeight"]) == (1600, 900)


def test_a_monitor_smaller_than_the_callers_screen_still_launches():
    fp = drawn("windows")
    fp["window"].update(outerWidth=1000, outerHeight=600)
    with host(Screen(max_width=1280, max_height=720)):
        config = launch(os=None, fingerprint=fp, config={"screen.width": 1920, "screen.height": 1080},
                        headless=False)

    assert (config["screen.width"], config["screen.height"]) == (1920, 1080)
    assert (config["window.outerWidth"], config["window.outerHeight"]) == (1000, 600)


@pytest.mark.parametrize("os_name", OSES)
def test_a_screen_shorter_than_the_taskbar_still_launches(os_name):
    config = launched(os_name, {"screen.width": 800, "screen.height": 40}, True)

    assert config["screen.availHeight"] >= 1
