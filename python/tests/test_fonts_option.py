"""`fonts=` adds the caller's families to the identity's drawn font list (#684).

`custom_fonts_only=True` is the only way to claim the caller's fonts alone.
"""

import pytest

from camoufox import utils

UA = "Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0"
MINE = "My Font"


@pytest.fixture
def claimed(monkeypatch):
    """The launch config launch_options() hands to get_env_vars(), with the real font draw."""
    for name, value in {
        "add_default_addons": lambda *a, **k: None,
        "generate_fingerprint": lambda *a, **k: object(),
        "from_fpgen": lambda *a, **k: {},
        "get_screen_cons": lambda *a, **k: None,
        "visible_height": lambda: None,
        "draw_voice_config": lambda *a, **k: {"voices": []},
        "fix_navigator_arch": lambda *a: None,
        "follow_baseline_protection": lambda *a: None,
        "clamp_window_dimensions": lambda *a: None,
        "set_media_devices_defaults": lambda *a: None,
        "installed_verstr": lambda: "152.0.4-beta.28",
        "validate_config": lambda *a, **k: None,
        "launch_path": lambda: "/test/camoufox",
    }.items():
        monkeypatch.setattr(utils, name, value)
    seen = {}

    def get_env_vars(config, *args, **kwargs):
        seen.update(config)
        return {}

    monkeypatch.setattr(utils, "get_env_vars", get_env_vars)

    def launch(**kwargs):
        seen.clear()
        os_name = kwargs.pop("os", "linux")
        launch.options = utils.launch_options(
            config=kwargs.pop("config", {"navigator.userAgent": UA}),
            os=os_name, headless=True, geoip=False, block_webgl=True, i_know_what_im_doing=True, **kwargs,
        )
        return seen["fonts"]

    return launch


def test_fonts_adds_to_the_drawn_list(claimed):
    drawn = claimed()
    assert len(drawn) > 1
    assert claimed(fonts=[MINE]) == drawn + [MINE]


def test_a_family_the_draw_holds_is_not_listed_twice(claimed):
    drawn = claimed()
    assert claimed(fonts=[MINE, drawn[0], MINE]) == drawn + [MINE]


def test_custom_fonts_only_claims_the_callers_fonts_alone(claimed):
    assert claimed(fonts=[MINE], custom_fonts_only=True) == [MINE]


def test_config_fonts_is_a_manual_identity_key_and_skips_the_draw(claimed):
    assert claimed(config={"navigator.userAgent": UA, "fonts": ["Menlo"]}) == ["Menlo"]


def test_fonts_adds_to_the_configs_fonts(claimed):
    assert claimed(config={"navigator.userAgent": UA, "fonts": ["Menlo"]}, fonts=[MINE]) == ["Menlo", MINE]


def test_fonts_adds_after_a_failed_draw_falls_back(claimed, monkeypatch):
    def refuse(*args, **kwargs):
        raise OSError("no font data")

    monkeypatch.setattr(utils, "_generate_random_font_subset", refuse)
    with pytest.warns(utils.FallbackWarning):
        fonts = claimed(fonts=[MINE])
    assert fonts[-1] == MINE and fonts.count(MINE) == 1 and len(fonts) > 2


def test_a_drawn_windows_list_keeps_its_markers_and_so_its_scrollbars(claimed):
    # fonts= used to replace the list, which dropped the Windows 11 markers: classic scrollbars.
    ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0"
    overlay = []
    for cores in range(2, 34, 2):  # each pinned config is another identity, so another draw
        config = {"navigator.userAgent": ua, "navigator.hardwareConcurrency": cores}
        claimed(os="windows", config=dict(config))
        without = claimed.options["firefox_user_prefs"]["ui.useOverlayScrollbars"]
        claimed(os="windows", config=dict(config), fonts=[MINE])
        assert claimed.options["firefox_user_prefs"]["ui.useOverlayScrollbars"] == without, cores
        overlay.append(without)
    assert 1 in overlay, overlay  # a draw with the markers was compared
