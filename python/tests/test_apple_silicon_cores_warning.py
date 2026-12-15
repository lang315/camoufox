"""A launch warns when its Apple Silicon Mac claims more cores than the host has (#711).

No Apple Silicon Mac has fewer than 8, so on a smaller host the identity keeps
claiming 8 and a page that times parallel workers measures the host's count.
"""

import os
import sys
import warnings
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import pytest  # noqa: E402

from camoufox import fingerprints, utils  # noqa: E402

from test_intel_mac_draw import config_of, stub_host  # noqa: E402,F401

K = "navigator.hardwareConcurrency"
ARM_MAC = {"os": "macos", "cpu": {"arch": "arm"}}
APPLE_GPU = ("Apple", "Apple M1, or similar")
HINT = "cpu={'arch': 'x86'}"


def launch(host, **kwargs):
    """A launch on a host of `host` usable cores: its config and its #711 warnings."""
    kwargs.setdefault("canvas_noise", True)
    with mock.patch.object(fingerprints, "host_cpu_count", lambda: host), warnings.catch_warnings(
        record=True
    ) as caught:
        warnings.simplefilter("always")
        config = config_of(utils.launch_options(headless=True, **kwargs))
    return config, [str(w.message) for w in caught if "Apple Silicon" in str(w.message)]


@pytest.mark.parametrize("host", [4, 7])
def test_more_cores_than_the_host_has_warns(stub_host, host):
    config, warned = launch(host, **ARM_MAC)
    assert config[K] == 8
    assert len(warned) == 1
    assert "claims 8 cores" in warned[0] and f"has {host} usable" in warned[0]
    assert HINT in warned[0] and "i_know_what_im_doing" in warned[0]
    # The launch it suggests works and claims no more than the host has.
    x86, warned = launch(host, os="macos", cpu={"arch": "x86"})
    assert x86[K] <= host and not warned


@pytest.mark.parametrize("host", [8, 16])
def test_a_count_the_host_has_does_not_warn(stub_host, host):
    assert launch(host, **ARM_MAC)[1] == []


def test_a_host_below_every_count_gets_no_x86_hint(stub_host):
    # The launcher claims 4 at the least, so an Intel Mac would not fit either.
    warned = launch(2, **ARM_MAC)[1]
    assert len(warned) == 1 and HINT not in warned[0]


def test_an_apple_gpu_the_caller_named_gets_no_x86_hint(stub_host):
    warned = launch(4, webgl_config=APPLE_GPU, i_know_what_im_doing=False, **ARM_MAC)[1]
    assert len(warned) == 1 and HINT not in warned[0]


def test_a_renderer_the_caller_named_alone_gets_no_x86_hint(stub_host):
    named = {"config": {"webGl:renderer": APPLE_GPU[1]}, "os": "macos"}
    warned = launch(4, cpu={"arch": "arm"}, **named)[1]
    assert len(warned) == 1 and HINT not in warned[0]
    with pytest.raises(ValueError, match="CPU x86 beside"):
        launch(4, cpu={"arch": "x86"}, **named)


def test_an_apple_silicon_host_gets_no_x86_hint(stub_host):
    with mock.patch.object(utils, "_host_os_key", lambda: "mac"), mock.patch.object(
        utils, "host_gpu", lambda *a: APPLE_GPU
    ):
        config, warned = launch(4, os="macos", canvas_noise=None)
        assert config["webGl:renderer"] == APPLE_GPU[1]
        assert len(warned) == 1 and HINT not in warned[0]
        # Which is why: the launch claims the host's GPU, and no x86 CPU sits beside it.
        with pytest.raises(ValueError, match="CPU x86 beside"):
            launch(4, os="macos", cpu={"arch": "x86"}, canvas_noise=None)


@pytest.mark.parametrize(
    "kwargs",
    [
        {"config": {K: 8}, **ARM_MAC},  # the caller's own count has its own warning
        {"i_know_what_im_doing": True, **ARM_MAC},
        {"os": "macos", "cpu": {"arch": "x86"}},
        {"os": "linux", "cpu": {"arch": "arm"}},
    ],
    ids=["caller-count", "i-know", "intel-mac", "arm-linux"],
)
def test_no_warning(stub_host, kwargs):
    assert launch(4, **kwargs)[1] == []
