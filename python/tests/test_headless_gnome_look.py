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


# #898: a Windows identity on a Linux host has the same two displays without a
# desktop. The colours are spot values from stock Firefox 159 on Windows 11;
# launcher-constants.json names the runs.
WINDOWS_11 = {
    "ui.highlight": "rgb(0, 120, 212)",
    "ui.selecteditem": "rgb(0, 120, 212)",
    "ui.-moz_menuhover": "rgba(0, 0, 0, 0.118)",
    "ui.-moz_menuhover.dark": "rgba(255, 255, 255, 0.118)",
    "ui.-moz-dialog.dark": "rgb(35, 34, 43)",
    # NS_SAME_AS_FOREGROUND_COLOR, which a page reads as currentcolor.
    "ui.highlighttext.dark": "rgba(2, 0, 0, 0)",
    "ui.dragThresholdX": 3,
    "ui.dragThresholdY": 3,
    "ui.scrollbarFadeBeginDelay": 2500,
    "widget.non-native-theme.use-theme-accent": False,
}
WINDOWS_10 = {
    **WINDOWS_11,
    "ui.highlight": "rgb(0, 120, 215)",
    "ui.selecteditem": "rgb(0, 120, 215)",
    "ui.-moz_menuhover": "rgb(224, 224, 230)",
    "ui.-moz_menuhover.dark": "rgb(82, 82, 94)",
}
# Segoe Fluent Icons is one of windows11MarkerFonts.
WINDOWS_FONTS = {"11": (["Arial", "Segoe Fluent Icons"], WINDOWS_11), "10": (["Arial"], WINDOWS_10)}


@pytest.mark.parametrize("version", WINDOWS_FONTS)
@pytest.mark.parametrize("host", ["lin", "win"])
@pytest.mark.parametrize("mode", MODES)
def test_the_windows_look_is_set_on_a_linux_host_without_a_desktop(launch, monkeypatch, mode, host, version):
    monkeypatch.setattr(utils, "_host_os_key", lambda: host)
    fonts, look = WINDOWS_FONTS[version]
    _, prefs = launch(WIN_UA, config={"fonts": fonts}, **MODES[mode])
    if host == "lin" and mode != "headful":
        assert {p: prefs.get(p) for p in look} == look
    else:
        assert not set(look) & set(prefs)


def test_caller_values_win_over_the_windows_look(launch):
    _, prefs = launch(WIN_UA, headless=True, firefox_user_prefs={"ui.highlight": "#000000"})
    assert prefs["ui.highlight"] == "#000000"
