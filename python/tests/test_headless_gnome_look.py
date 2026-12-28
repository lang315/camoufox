"""A Linux identity on a launch with no real desktop reads Ubuntu GNOME's look (#883).

Headless Firefox answers system colours from stand-ins and a virtual display has no desktop
theme, so the launcher sets the `ui.*` prefs there. A headful launch keeps the host's theme,
and another OS's claim gets none of them. The colours are spot values from stock Firefox 159 in
a GNOME session; launcher-constants.json names the run.
"""

import pytest

from camoufox import utils

from test_launch_environment import isolated_launch_dependencies  # noqa: F401
from test_windows_identity import LIN_UA, MAC_UA, WIN_UA, launch  # noqa: F401

SPOT = {
    "ui.accentcolor": "rgb(233, 84, 32)",
    "ui.-moz_menuhover": "rgb(221, 221, 221)",
    "ui.-moz-dialog.dark": "rgb(44, 44, 44)",
    "ui.dragThresholdX": 8,
    "ui.scrollToClick": 1,
    "ui.scrollbarFadeBeginDelay": 1000,
    # Firefox's Windows default keeps content off the accent colour above.
    "widget.non-native-theme.use-theme-accent": True,
}
MODES = {
    "headless": {"headless": True},
    "virtual": {"headless": False, "virtual_display": ":99"},
    "headful": {"headless": False},
}


@pytest.mark.parametrize("host", ["lin", "win"])
@pytest.mark.parametrize("ua", [LIN_UA, WIN_UA, MAC_UA], ids=["linux", "windows", "macos"])
@pytest.mark.parametrize("mode", MODES)
def test_the_look_follows_the_claim_and_the_display(launch, monkeypatch, mode, ua, host):
    monkeypatch.setattr(utils, "_host_os_key", lambda: host)
    _, prefs = launch(ua, **MODES[mode])
    if ua == LIN_UA and mode != "headful":
        assert {p: prefs.get(p) for p in SPOT} == SPOT
    else:
        # By value: a Windows claim sets ui.scrollToClick itself, to 0.
        assert not [p for p, v in SPOT.items() if prefs.get(p) == v]


def test_caller_values_win(launch):
    _, prefs = launch(LIN_UA, headless=True, firefox_user_prefs={"ui.accentcolor": "#000000"})
    assert prefs["ui.accentcolor"] == "#000000"
