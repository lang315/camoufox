"""Config keys that keep the host's display and decoders out of an identity (#612).

The browser answers each of these from the machine when the key is absent: the
monitor's colour gamut and HDR (css-media-spoofing.patch), the screen's
orientation (screen-orientation-spoofing.patch), and the decoders that settle
canPlayType() and decodingInfo() (media-codec-spoofing.patch).
"""

import pytest

from camoufox import utils

from test_launch_environment import isolated_launch_dependencies  # noqa: F401

UA = {
    "win": "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:158.0) Gecko/20100101 Firefox/158.0",
    "mac": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:158.0) Gecko/20100101 Firefox/158.0",
    "lin": "Mozilla/5.0 (X11; Linux x86_64; rv:158.0) Gecko/20100101 Firefox/158.0",
}
HEVC = ("hvc1", "hev1")
CODEC_KEYS = ("mediaCapabilities:canPlayType", "mediaCapabilities:decodingInfo")


@pytest.fixture
def launch(monkeypatch, isolated_launch_dependencies):  # noqa: F811
    """launch_options on a host of the given OS; returns the CAMOU_CONFIG it launched."""
    seen = {}
    monkeypatch.setattr(utils, "get_env_vars", lambda config, *args, **kwargs: seen.update(config) or {})

    def run(identity, host, **config):
        monkeypatch.setattr(utils, "_host_os_key", lambda: host)
        utils.launch_options(
            config={"navigator.userAgent": UA[identity], **config}, i_know_what_im_doing=True, headless=True
        )
        return dict(seen)

    return run


@pytest.mark.parametrize("identity", ["win", "mac", "lin"])
def test_gamut_and_dynamic_range_are_the_standard_monitor(launch, identity):
    config = launch(identity, "lin")
    assert config["cssMedia:colorGamut"] == "srgb"
    assert config["cssMedia:dynamicRange"] == "standard"


def test_a_caller_gamut_is_kept(launch):
    config = launch("win", "lin", **{"cssMedia:colorGamut": "p3", "cssMedia:dynamicRange": "high"})
    assert config["cssMedia:colorGamut"] == "p3"
    assert config["cssMedia:dynamicRange"] == "high"


def test_a_landscape_screen_is_landscape_primary_at_angle_zero(launch):
    config = launch("win", "lin", **{"screen.width": 1920, "screen.height": 1080})
    assert config["screen:orientation"] == "landscape-primary"
    assert config["screen:orientationAngle"] == 0


@pytest.mark.parametrize("size,want", [((1080, 1920), "portrait-primary"), ((1080, 1080), "landscape-primary")])
def test_orientation_is_derived_from_the_screen(size, want):
    config = {"screen.width": size[0], "screen.height": size[1]}
    utils.set_host_hiding_keys(config, "win", "lin")
    assert config["screen:orientation"] == want


def test_a_caller_orientation_is_kept(launch):
    config = launch("win", "lin", **{"screen:orientation": "landscape-secondary", "screen:orientationAngle": 180})
    assert config["screen:orientation"] == "landscape-secondary"
    assert config["screen:orientationAngle"] == 180


@pytest.mark.parametrize("identity,host,hevc", [
    ("win", "lin", "probably"), ("mac", "lin", "probably"),
    ("lin", "mac", ""), ("lin", "win", ""), ("win", "mac", "probably"), ("mac", "win", "probably"),
])
def test_an_identity_of_another_os_claims_that_os_decoders(launch, identity, host, hevc):
    config = launch(identity, host)
    assert {c: config[CODEC_KEYS[0]][c] for c in HEVC} == {c: hevc for c in HEVC}
    supported = {c: config[CODEC_KEYS[1]][c]["supported"] for c in HEVC}
    assert supported == {c: bool(hevc) for c in HEVC}
    if hevc:
        assert config[CODEC_KEYS[1]]["hvc1"] == {"supported": True, "smooth": True, "powerEfficient": True}
    else:
        assert config[CODEC_KEYS[1]]["hvc1"] == {"supported": False, "smooth": False, "powerEfficient": False}


@pytest.mark.parametrize("identity", ["win", "mac", "lin"])
def test_an_identity_of_the_hosts_os_keeps_the_hosts_decoders(launch, identity):
    config = launch(identity, identity)
    assert not any(key in config for key in CODEC_KEYS)


def test_caller_codecs_are_kept(launch):
    own = {"mediaCapabilities:canPlayType": {"av01": "probably"}}
    config = launch("win", "lin", **own)
    assert config["mediaCapabilities:canPlayType"] == {"av01": "probably"}
    assert "mediaCapabilities:decodingInfo" not in config
