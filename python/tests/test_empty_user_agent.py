"""#746: no browser reports an empty user agent, so a launch refuses one the caller set."""

import warnings

import pytest
from test_launch_geometry import host, launch

from camoufox._warnings import LeakWarning
from camoufox.fingerprints import generate_context_fingerprint, get_random_preset

MESSAGE = "navigator.userAgent must be a user agent string, not ''"
EMPTY = {"navigator.userAgent": ""}


@pytest.mark.parametrize("preset", [None, True])
def test_a_launch_refuses_an_empty_user_agent(preset):
    with host(None), pytest.raises(ValueError) as refused:
        launch(fingerprint_preset=preset, config=dict(EMPTY))
    assert str(refused.value) == MESSAGE


def test_a_context_override_refuses_an_empty_user_agent():
    with pytest.raises(ValueError) as refused:
        generate_context_fingerprint(os="linux", config_overrides=dict(EMPTY))
    assert str(refused.value) == MESSAGE


def test_an_empty_user_agent_is_refused_before_any_leak_warning():
    with warnings.catch_warnings(record=True) as seen, host(None):
        warnings.simplefilter("always")
        with pytest.raises(ValueError):
            launch(config=dict(EMPTY), i_know_what_im_doing=False)
    assert [str(w.message) for w in seen if w.category is LeakWarning] == []


def preset_with_empty_user_agent():
    preset = get_random_preset(os="windows")
    return {**preset, "navigator": {**preset["navigator"], "userAgent": ""}}


def test_a_launch_refuses_a_preset_with_an_empty_user_agent():
    with host(None), pytest.raises(ValueError) as refused:
        launch(fingerprint_preset=preset_with_empty_user_agent())
    assert str(refused.value) == MESSAGE


def test_a_context_refuses_a_preset_with_an_empty_user_agent():
    with pytest.raises(ValueError) as refused:
        generate_context_fingerprint(preset=preset_with_empty_user_agent())
    assert str(refused.value) == MESSAGE
