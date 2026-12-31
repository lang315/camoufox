"""A Windows identity on another host behaves as stock Windows Firefox does.

What was measured on stock Firefox on Windows against this build on a Linux
host claiming Windows: the math (browser/tests/ucrt-math), the keyboard (the
windows-keyboard guard), the scrollbar width, and four behaviour prefs
(middlemouse.paste, general.autoScroll, eat_space_to_next_word and the
fullscreen transition, the spot checks below). The other behaviour prefs are
Firefox 158's Windows defaults, read from all.js, firefox.js and
StaticPrefList.yaml, not measured. On a Windows host the build already behaves
that way, and a macOS or Linux identity is left as it is.
"""

import pytest

from camoufox import utils

from test_launch_environment import isolated_launch_dependencies  # noqa: F401

WIN_UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:158.0) Gecko/20100101 Firefox/158.0"
MAC_UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:158.0) Gecko/20100101 Firefox/158.0"
LIN_UA = "Mozilla/5.0 (X11; Linux x86_64; rv:158.0) Gecko/20100101 Firefox/158.0"


@pytest.fixture
def launch(monkeypatch, isolated_launch_dependencies):  # noqa: F811
    """launch_options on a Linux host; returns (config, prefs)."""
    monkeypatch.setattr(utils, "_host_os_key", lambda: "lin")
    seen = {}

    def capture(config, *args, **kwargs):
        seen["config"] = dict(config)
        return {}

    monkeypatch.setattr(utils, "get_env_vars", capture)

    def run(ua, **kwargs):
        config = {"navigator.userAgent": ua, **kwargs.pop("config", {})}
        prefs = utils.launch_options(config=config, i_know_what_im_doing=True, **kwargs)["firefox_user_prefs"]
        return seen["config"], prefs

    return run


def test_windows_identity_gets_windows_crt_math(launch):
    _, prefs = launch(WIN_UA)
    assert prefs["javascript.options.use_ucrt_math"] is True


@pytest.mark.parametrize("ua", [MAC_UA, LIN_UA])
def test_other_identities_keep_host_math(launch, ua):
    _, prefs = launch(ua)
    assert "javascript.options.use_ucrt_math" not in prefs


def test_windows_identity_on_windows_host_is_left_alone(launch, monkeypatch):
    monkeypatch.setattr(utils, "_host_os_key", lambda: "win")
    _, prefs = launch(WIN_UA)
    assert "javascript.options.use_ucrt_math" not in prefs


def test_caller_values_win(launch):
    _, prefs = launch(WIN_UA, firefox_user_prefs={"javascript.options.use_ucrt_math": False})
    assert prefs["javascript.options.use_ucrt_math"] is False


def test_windows_identity_gets_windows_keyboard(launch):
    config, _ = launch(WIN_UA)
    assert config["input:windowsKeyboard"] is True


@pytest.mark.parametrize("ua", [MAC_UA, LIN_UA])
def test_other_identities_keep_host_keyboard(launch, ua):
    config, _ = launch(ua)
    assert "input:windowsKeyboard" not in config


def test_windows_keyboard_on_windows_host_is_left_alone(launch, monkeypatch):
    monkeypatch.setattr(utils, "_host_os_key", lambda: "win")
    config, _ = launch(WIN_UA)
    assert "input:windowsKeyboard" not in config


def test_caller_keyboard_wins(launch):
    config, _ = launch(WIN_UA, config={"input:windowsKeyboard": False})
    assert config["input:windowsKeyboard"] is False


def test_windows_identity_gets_windows_behaviour(launch):
    _, prefs = launch(WIN_UA)
    for pref, value in utils.WINDOWS_BEHAVIOUR_PREFS.items():
        assert prefs[pref] == value
    # Spot checks against stock Firefox on Windows, so an edit to the table
    # cannot quietly agree with itself.
    assert prefs["middlemouse.paste"] is False
    assert prefs["general.autoScroll"] is True
    assert prefs["layout.word_select.eat_space_to_next_word"] is True
    assert prefs["full-screen-api.transition-duration.enter"] == "200 200"


def test_windows_identity_leaves_eme_off(launch):
    # Windows Firefox has PlayReady behind EME; a Linux build cannot, so EME on
    # would claim key systems it does not deliver. The build's default stands.
    _, prefs = launch(WIN_UA)
    assert "media.eme.enabled" not in prefs


@pytest.mark.parametrize("ua", [MAC_UA, LIN_UA])
def test_other_identities_keep_host_behaviour(launch, ua):
    _, prefs = launch(ua)
    assert not set(utils.WINDOWS_BEHAVIOUR_PREFS) & set(prefs)


def test_windows_behaviour_on_windows_host_is_left_alone(launch, monkeypatch):
    monkeypatch.setattr(utils, "_host_os_key", lambda: "win")
    _, prefs = launch(WIN_UA)
    assert not set(utils.WINDOWS_BEHAVIOUR_PREFS) & set(prefs)


def test_caller_behaviour_wins(launch):
    _, prefs = launch(WIN_UA, firefox_user_prefs={"middlemouse.paste": True})
    assert prefs["middlemouse.paste"] is True


@pytest.mark.parametrize("ua, enabled", [(WIN_UA, True), (LIN_UA, True), (MAC_UA, False)])
def test_wheel_override_follows_the_identity(launch, ua, enabled):
    _, prefs = launch(ua)
    assert prefs["mousewheel.system_scroll_override.enabled"] is enabled


# Only macOS's build has -moz-osx-font-smoothing, so the pref is set both ways on every host (#884).
@pytest.mark.parametrize("host", ["lin", "win", "mac"])
@pytest.mark.parametrize("ua, enabled", [(WIN_UA, False), (LIN_UA, False), (MAC_UA, True)])
def test_osx_font_smoothing_follows_the_identity(launch, monkeypatch, host, ua, enabled):
    monkeypatch.setattr(utils, "_host_os_key", lambda: host)
    _, prefs = launch(ua)
    assert prefs["layout.css.osx-font-smoothing.enabled"] is enabled


def test_caller_osx_font_smoothing_wins(launch):
    _, prefs = launch(WIN_UA, firefox_user_prefs={"layout.css.osx-font-smoothing.enabled": True})
    assert prefs["layout.css.osx-font-smoothing.enabled"] is True


# all.js sets these by build platform, so the pref is set for every claim on every host (#899).
SIZE_LANGS = ["x-western", "x-cyrillic", "x-unicode", "el", "ar", "he"]


def font_sizes(monospace, th_minimum):
    prefs = {f"font.size.monospace.{lang}": monospace for lang in SIZE_LANGS}
    return {**prefs, "font.minimum-size.th": th_minimum}


@pytest.mark.parametrize("host", ["lin", "win", "mac"])
@pytest.mark.parametrize(
    "ua, sizes", [(WIN_UA, (13, 10)), (LIN_UA, (12, 13)), (MAC_UA, (13, 10))], ids=["windows", "linux", "macos"]
)
def test_default_font_sizes_follow_the_identity(launch, monkeypatch, host, ua, sizes):
    monkeypatch.setattr(utils, "_host_os_key", lambda: host)
    _, prefs = launch(ua)
    assert {p: prefs.get(p) for p in font_sizes(*sizes)} == font_sizes(*sizes)


def test_caller_font_size_wins(launch):
    _, prefs = launch(WIN_UA, firefox_user_prefs={"font.size.monospace.x-western": 20})
    assert prefs["font.size.monospace.x-western"] == 20


# Scrollbars are drawn by the host build's theme: GTK's are 12 px where stock
# Windows measures 17 (classic, ui.useOverlayScrollbars 0), so a Windows 10
# identity on a Linux host showed a 12 px gutter.
SCROLLBAR_STYLE = "widget.non-native-theme.scrollbar.style"


@pytest.mark.parametrize(
    "overlay, style",
    [pytest.param(0, 4, id="windows-10-classic"), pytest.param(1, 5, id="windows-11-overlay")],
)
def test_windows_identity_draws_windows_scrollbars(launch, overlay, style):
    _, prefs = launch(WIN_UA, firefox_user_prefs={"ui.useOverlayScrollbars": overlay})
    assert prefs[SCROLLBAR_STYLE] == style


@pytest.mark.parametrize("ua", [MAC_UA, LIN_UA])
def test_other_identities_keep_host_scrollbars(launch, ua):
    _, prefs = launch(ua)
    assert SCROLLBAR_STYLE not in prefs


def test_scrollbars_on_a_windows_host_are_left_alone(launch, monkeypatch):
    monkeypatch.setattr(utils, "_host_os_key", lambda: "win")
    _, prefs = launch(WIN_UA)
    assert SCROLLBAR_STYLE not in prefs


def test_caller_scrollbar_style_wins(launch):
    _, prefs = launch(WIN_UA, firefox_user_prefs={SCROLLBAR_STYLE: 2})
    assert prefs[SCROLLBAR_STYLE] == 2


ISOLATION = "fission.webContentIsolationStrategy"


@pytest.mark.parametrize("ua", [WIN_UA, MAC_UA, LIN_UA])
@pytest.mark.parametrize("host", ["win", "lin", "mac"])
def test_every_launch_keeps_firefox_site_isolation(launch, monkeypatch, host, ua):
    # Another OS's identity on a Windows host lost it before #345.
    monkeypatch.setattr(utils, "_host_os_key", lambda: host)
    _, prefs = launch(ua)
    assert ISOLATION not in prefs
