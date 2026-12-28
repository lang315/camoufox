"""The browser renders at the identity's devicePixelRatio (#933)."""

import orjson
import pytest

from camoufox import utils
from camoufox.fingerprints import Screen, generate_fingerprint

from test_launch_environment import isolated_launch_dependencies  # noqa: F401

PREF = "layout.css.devPixelsPerPx"
WIN = {"navigator.userAgent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:158.0) Gecko/20100101 Firefox/158.0",
       "screen.width": 1382, "screen.height": 864, "window.outerWidth": 1280, "window.outerHeight": 900}


def prefs(dpr, **kwargs):
    return utils.launch_options(config={**WIN, "window.devicePixelRatio": dpr}, i_know_what_im_doing=True,
                                **{"headless": True, **kwargs})["firefox_user_prefs"]


def test_renders_at_the_claimed_scale(isolated_launch_dependencies):  # noqa: F811
    assert prefs(2.5)[PREF] == "2.5"
    assert prefs(1)[PREF] == "1"


def test_caller_pref_wins(isolated_launch_dependencies):  # noqa: F811
    assert prefs(2.5, firefox_user_prefs={PREF: "1.0"})[PREF] == "1.0"


def test_window_too_large_for_the_monitor_raises(monkeypatch, isolated_launch_dependencies):  # noqa: F811
    monkeypatch.setattr(utils, "OS_NAME", "lin")
    with pytest.raises(ValueError, match="needs 3200 pixels, but this monitor has 1920"):
        prefs(2.5, headless=False, screen=Screen(max_width=1920, max_height=1080))
    assert prefs(1.25, headless=False, screen=Screen(max_width=1920, max_height=1200))[PREF] == "1.25"


def test_window_taller_than_the_visible_frame_raises(monkeypatch, isolated_launch_dependencies):  # noqa: F811
    """macOS shrinks it and moves it to the top of the visible frame (#514)."""
    monkeypatch.setattr(utils, "OS_NAME", "lin")
    monkeypatch.setattr(utils, "has_display", lambda env: True)
    monkeypatch.setattr(utils, "visible_height", lambda: 674)
    screen = Screen(max_width=1920, max_height=768)

    def launch(outer_height):
        return utils.launch_options(
            config={**WIN, "window.devicePixelRatio": 1, "window.outerHeight": outer_height},
            i_know_what_im_doing=True, headless=False, screen=screen)

    with pytest.raises(ValueError, match="this monitor shows 674 between the menu bar and the Dock"):
        launch(723)
    launch(674)


# A drawn ratio no display reports is a browser zoom, and moves to the display's scale.
@pytest.mark.parametrize("drawn,claimed", ((1, 1), (1.55, 1.5), (2.2, 2)))
def test_drawn_window_fits_the_visible_frame(monkeypatch, drawn, claimed):
    monkeypatch.setattr(utils, "OS_NAME", "lin")
    monkeypatch.setattr(utils, "has_display", lambda env: True)
    monkeypatch.setattr(utils, "visible_height", lambda: 400)
    fingerprint = generate_fingerprint(os="linux")
    fingerprint["screen"].update(width=1920, height=1080, availWidth=1920, availHeight=1080)
    fingerprint["window"].update(outerWidth=1600, outerHeight=1000, devicePixelRatio=drawn)
    env = utils.launch_options(fingerprint=fingerprint, headless=False,
                               screen=Screen(max_width=1920, max_height=1080), i_know_what_im_doing=True)["env"]
    chunks = sorted((int(k.rsplit("_", 1)[1]), v) for k, v in env.items() if k.startswith("CAMOU_CONFIG_"))
    cfg = orjson.loads("".join(v for _, v in chunks))

    ratio = cfg.get("window.devicePixelRatio", 1)
    assert ratio == claimed
    # The tallest window of whole CSS pixels that the 400 monitor pixels hold
    assert cfg["window.outerHeight"] * ratio <= 400 < (cfg["window.outerHeight"] + 1) * ratio
