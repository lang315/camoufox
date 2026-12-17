"""#753: a caller's user agent of another OS than the source's is kept, and warned about."""

import warnings

import pytest
from test_launch_geometry import host, launch

from camoufox._warnings import LeakWarning
from camoufox.fingerprints import generate_fingerprint

MAC_UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0"
WIN_UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0"
CONTRADICTION = "LEAK: config sets navigator.userAgent, which no real machine presents"


@pytest.mark.parametrize("source", [{"fingerprint_preset": True, "os": "windows"}, {"os": "windows"}])
def test_a_user_agent_of_another_os_is_warned_about(source):
    with warnings.catch_warnings(record=True) as seen, host(None):
        warnings.simplefilter("always")
        launch(config={"navigator.userAgent": MAC_UA}, i_know_what_im_doing=True, **source)
    assert [w for w in seen if w.category is LeakWarning and str(w.message).startswith(CONTRADICTION)]


# The browser reads voices:speechd before voices, so a key the Linux preset left
# behind would give a Windows identity Linux voices.
def test_a_linux_preset_under_a_windows_user_agent_sends_no_speechd_voices():
    with warnings.catch_warnings(), host(None):
        warnings.simplefilter("ignore")
        config = launch(fingerprint_preset=True, os="linux", config={"navigator.userAgent": WIN_UA})
    assert "voices:speechd" not in config and config["voices"]


def test_a_user_agent_of_another_os_draws_that_os_and_keeps_the_presets_navigator():
    with warnings.catch_warnings(), host(None):
        warnings.simplefilter("ignore")
        config = launch(fingerprint_preset=True, os="windows", config={"navigator.userAgent": MAC_UA})
    assert "Helvetica Neue" in config["fonts"] and config["navigator.platform"] == "Win32"
    assert config["navigator.appVersion"] == "5.0 (Windows)"
    assert config["voices"][0]["voiceUri"].startswith("urn:moz-tts:osx:")


def test_a_voice_list_the_caller_set_survives_the_redraw():
    mine = [{"lang": "en-US", "name": "Mine", "voiceUri": "urn:mine", "isDefault": True, "isLocalService": True}]
    with warnings.catch_warnings(), host(None):
        warnings.simplefilter("ignore")
        config = launch(fingerprint_preset=True, os="windows", config={"voices": mine})
    assert config["voices"] == mine and "voices:speechd" not in config


def test_a_fingerprint_under_a_user_agent_of_another_os_draws_that_os_and_warns():
    fingerprint = generate_fingerprint(os="windows")
    with warnings.catch_warnings(record=True) as seen, host(None):
        warnings.simplefilter("always")
        config = launch(fingerprint=fingerprint, config={"navigator.userAgent": MAC_UA})
    assert "Helvetica Neue" in config["fonts"] and config["navigator.platform"] == "Win32"
    assert [w for w in seen if w.category is LeakWarning and str(w.message).startswith(CONTRADICTION)]
