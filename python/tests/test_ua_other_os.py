"""#753: a caller's user agent of another OS than the source's is kept, and warned about."""

import warnings

import pytest
from test_launch_geometry import host, launch

from camoufox._warnings import LeakWarning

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
