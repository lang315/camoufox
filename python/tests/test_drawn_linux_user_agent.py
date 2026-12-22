"""
A drawn Linux identity presents Ubuntu's Firefox, whose fonts and voices it has
(#800); a user agent from the caller, a preset or a saved fingerprint is kept.
"""

import json

import pytest
from camoufox.fingerprints import generate_context_fingerprint, generate_fingerprint

from test_launch_geometry import host, launch

UBUNTU = "(X11; Ubuntu; Linux x86_64; rv:"
MOZILLA = "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0"


def launched(**kwargs):
    kwargs.setdefault("os", "linux")
    with host(None):
        return launch(headless=True, **kwargs)


def saved_fingerprint():
    fp = generate_fingerprint(os="linux")
    fp["navigator"] = {**fp["navigator"], "userAgent": MOZILLA}
    return fp


def test_a_drawn_launch_is_ubuntus_firefox():
    # Recorded Ubuntu Firefox 146 in fpgen's data: these three values.
    config = launched()

    assert UBUNTU in config["navigator.userAgent"]
    assert config["navigator.appVersion"] == "5.0 (X11; Ubuntu)"
    assert config["navigator.oscpu"] == "Linux x86_64"
    assert config["navigator.platform"] == "Linux x86_64"


def test_a_drawn_context_is_ubuntus_firefox():
    context = generate_context_fingerprint(os="linux")

    ua = context["context_options"]["user_agent"]
    assert UBUNTU in ua
    assert f"setNavigatorUserAgent({json.dumps(ua)})" in context["init_script"]
    assert 'setNavigatorAppVersion("5.0 (X11; Ubuntu)")' in context["init_script"]


@pytest.mark.parametrize("os_name", ["windows", "macos"])
def test_a_drawn_identity_of_another_os_has_no_distro(os_name):
    assert "Ubuntu" not in launched(os=os_name)["navigator.userAgent"]


@pytest.mark.parametrize(
    "source",
    [
        lambda: {"config": {"navigator.userAgent": MOZILLA}},
        lambda: {"fingerprint_preset": {"navigator": {"userAgent": MOZILLA, "platform": "Linux x86_64"}}},
        lambda: {"fingerprint": saved_fingerprint()},
    ],
    ids=["caller", "preset", "saved fingerprint"],
)
def test_a_user_agent_the_launch_did_not_draw_is_kept(source):
    assert "Ubuntu" not in launched(**source())["navigator.userAgent"]


@pytest.mark.parametrize(
    "source",
    [
        {"preset": {"navigator": {"userAgent": MOZILLA, "platform": "Linux x86_64"}}},
        {"config_overrides": {"navigator.userAgent": MOZILLA}},
    ],
    ids=["preset", "override"],
)
def test_a_user_agent_the_context_did_not_draw_is_kept(source):
    assert "Ubuntu" not in generate_context_fingerprint(os="linux", **source)["context_options"]["user_agent"]


def test_a_callers_app_version_is_kept():
    config = launched(config={"navigator.appVersion": "5.0 (X11)"})

    assert config["navigator.appVersion"] == "5.0 (X11)"
