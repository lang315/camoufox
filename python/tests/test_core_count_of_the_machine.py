"""A drawn identity claims a core count its machine has (#707, #710).

An Apple Silicon Mac on an 18 or 22-core host claimed 20 or 24, more than the
host has. A pinned launch capped a Mac's draw to 22, which no Mac reports. And a
count only Intel has turned an ARM identity into an x86 one.
"""

import os
import random
import sys
import warnings
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import pytest  # noqa: E402

from camoufox import cpu_affinity, fingerprints, utils  # noqa: E402

from test_intel_mac_draw import SCALED, config_of, fits_an_intel_mac, stub_host  # noqa: E402,F401


def launch(cores, seed, pin=False, **kwargs):
    """The config of one seeded launch on a host of `cores` that can pin, and the count it pins to."""
    state = random.getstate()
    random.seed(seed)
    try:
        with mock.patch.object(fingerprints, "host_cpu_count", lambda: cores), mock.patch.object(
            fingerprints.secrets, "randbits", random.getrandbits
        ), mock.patch.object(cpu_affinity, "supported", lambda: True), mock.patch.object(
            cpu_affinity, "host_cores", lambda: list(range(cores))
        ):
            options = utils.launch_options(
                pin_cpu_cores=pin, canvas_noise=True, headless=True, i_know_what_im_doing=True, **kwargs
            )
            return config_of(options), utils.pinned_core_count(options)
    finally:
        random.setstate(state)


@pytest.mark.parametrize("host, claimed", [(18, 16), (22, 20)])
def test_an_apple_silicon_mac_claims_the_apple_count_below_the_hosts(stub_host, host, claimed):
    config, pinned_to = launch(host, 0, os="macos", cpu={"arch": "arm"})
    assert "Apple M" in config["webGl:renderer"]
    assert (config["navigator.hardwareConcurrency"], pinned_to) == (claimed, claimed)


def test_a_pinned_apple_silicon_mac_never_claims_more_than_the_host_has(stub_host):
    # Seed 77 draws more than 22 cores, which was capped to 22 and then raised to 24.
    config, pinned_to = launch(22, 77, pin=True, os="macos", cpu={"arch": "arm"})
    assert "Apple M" in config["webGl:renderer"]
    assert (config["navigator.hardwareConcurrency"], pinned_to) == (20, 20)


def test_a_pinned_x86_mac_capped_by_a_22_core_host_claims_20(stub_host):
    # In a scaled launch seed 17 draws a Mac with more than 22 cores, which failed with "No recorded mac GPU fits".
    config, pinned_to = launch(22, 17, pin=True, cpu={"arch": "x86"}, firefox_user_prefs=dict(SCALED))
    assert "Macintosh" in config["navigator.userAgent"]
    assert (config["navigator.hardwareConcurrency"], pinned_to) == (20, 20)
    assert fits_an_intel_mac(config)


@pytest.mark.parametrize("host", [10, 14, 18, 22, 28])
def test_a_core_count_only_intel_has_leaves_an_arm_identity_arm(stub_host, host):
    config, _ = launch(host, 0, os="linux", cpu={"arch": "arm"})
    assert config["navigator.hardwareConcurrency"] == host
    assert config["cpu:arch"] == "arm" and "cpu:manufacturer" not in config


K = "navigator.hardwareConcurrency"


def launch_and_warnings(**kwargs):
    """One launch on an 8-core host: its count and CPU, and what coherence warned about."""
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        config, _ = launch(8, 0, os="linux", **kwargs)
    cpu = (config[K], config.get("cpu:arch"), config.get("cpu:manufacturer"))
    return cpu, [str(w.message) for w in caught if "config sets cpu:" in str(w.message)]


@pytest.mark.parametrize("cores", [14, 22])
def test_a_callers_intel_only_count_leaves_an_arm_identity_arm(stub_host, cores):
    assert launch_and_warnings(cpu={"arch": "arm"}, config={K: cores}) == ((cores, "arm", None), [])
    assert launch_and_warnings(config={K: cores, "cpu:arch": "arm"}) == ((cores, "arm", None), [])


@pytest.mark.parametrize("cores", [14, 22])
def test_a_callers_intel_only_count_judges_an_x86_cpu_as_before(stub_host, cores):
    assert launch_and_warnings(cpu={"arch": "x86"}, config={K: cores}) == ((cores, "x86", "intel"), [])
    cpu, warned = launch_and_warnings(config={K: cores, "cpu:manufacturer": "amd"})
    assert cpu == (cores, "x86", "amd") and len(warned) == 1 and "only an Intel CPU reports" in warned[0]
    with pytest.raises(ValueError, match="only an Intel CPU reports"):
        launch_and_warnings(cpu={"manufacturer": "amd"}, config={K: cores})
