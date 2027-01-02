"""An x86 launch on a host whose core count no Intel Mac has draws no Mac (#697).

The launcher claims the host's count, and no Intel Mac GPU sits beside 22, so
the launch failed with "No recorded mac GPU fits a WxH screen".
"""

import os
import random
import sys
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import pytest  # noqa: E402

from camoufox import cpu_affinity, fingerprints, utils  # noqa: E402
from camoufox.fingerprints import get_random_preset  # noqa: E402

from test_intel_mac_draw import SCALED, config_of, fits_an_intel_mac, stub_host  # noqa: E402,F401


def launch(cores, os_, seed, **kwargs):
    state = random.getstate()
    random.seed(seed)
    try:
        with mock.patch.object(fingerprints, "host_cpu_count", lambda: cores):
            return config_of(utils.launch_options(
                os=os_, cpu={"arch": "x86"}, canvas_noise=True, headless=True, i_know_what_im_doing=True,
                **kwargs,
            ))
    finally:
        random.setstate(state)


# Each seed draws a Mac on a 16-core host, in a scaled launch.
@pytest.mark.parametrize("cores", [22, 23])
@pytest.mark.parametrize("os_, seed", [(None, 6), (None, 11), (["macos", "linux"], 0), (["macos", "linux"], 3)])
def test_no_mac_is_drawn_beside_a_count_no_intel_mac_has(stub_host, cores, os_, seed):
    assert "Macintosh" in launch(16, os_, seed, firefox_user_prefs=dict(SCALED))["navigator.userAgent"]
    assert "Macintosh" not in launch(cores, os_, seed, firefox_user_prefs=dict(SCALED))["navigator.userAgent"]


def test_a_source_that_fixes_the_os_is_not_judged(stub_host):
    # A preset dict's OS is its own, so `os` draws no Mac here to refuse.
    preset = get_random_preset(os="windows", ff_version="159")
    assert "Windows" in launch(22, "macos", 0, fingerprint_preset=preset)["navigator.userAgent"]


@pytest.mark.parametrize("os_", ["macos", ["macos"]])
def test_asking_for_a_mac_names_the_host_core_count(stub_host, os_):
    with pytest.raises(ValueError, match="22 logical cores.*this host"):
        launch(23, os_, 0)


def test_a_count_the_caller_set_is_the_one_judged(stub_host):
    config = launch(22, "macos", 0, config={"navigator.hardwareConcurrency": 8})
    assert config["navigator.hardwareConcurrency"] == 8
    assert fits_an_intel_mac(config)
    with pytest.raises(ValueError, match="22 logical cores.*You set"):
        launch(10, "macos", 0, config={"navigator.hardwareConcurrency": 22})


def test_another_navigator_key_keeps_the_drawn_count(stub_host):
    # fix_hardware_concurrency leaves a caller's navigator alone, so the host's count is not claimed.
    assert fits_an_intel_mac(launch(22, "macos", 0, config={"navigator.language": "en-US"}))


def test_a_pinned_launch_still_draws_a_mac(stub_host):
    with mock.patch.object(cpu_affinity, "supported", lambda: True):
        assert fits_an_intel_mac(launch(22, "macos", 0, pin_cpu_cores=True))
