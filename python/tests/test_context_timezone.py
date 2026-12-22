"""
A context has one zone, in its options and in its init script; the caller's or
the proxy exit's wins over the preset's (#803).
"""

from unittest import mock

import pytest
from camoufox.fingerprints import generate_context_fingerprint

from camoufox import ip
from test_proxy_geo import EXIT, _new_context, _Response

PRESET = {
    "navigator": {
        "userAgent": "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0",
        "platform": "Linux x86_64",
    },
    "timezone": "UTC",
}


def assert_zone(options, script, zone):
    assert options["timezone_id"] == zone
    assert f'setTimezone("{zone}")' in script


@pytest.mark.parametrize(
    "kwargs, zone",
    [
        ({}, "UTC"),
        ({"timezone": "Europe/Paris"}, "Europe/Paris"),
        ({"config_overrides": {"timezone": "Asia/Tokyo"}}, "Asia/Tokyo"),
    ],
    ids=["preset", "argument", "override"],
)
def test_one_zone_reaches_both_places(kwargs, zone):
    context = generate_context_fingerprint(preset=PRESET, **kwargs)
    assert_zone(context["context_options"], context["init_script"], zone)


@pytest.mark.parametrize("api", ["sync", "async"])
def test_the_callers_timezone_id_beats_the_presets_zone(api):
    options, context = _new_context(api, None, preset=PRESET, timezone_id="Europe/Paris")
    assert_zone(options, context.add_init_script.call_args.args[0], "Europe/Paris")


@pytest.mark.parametrize("api", ["sync", "async"])
def test_the_exits_zone_beats_the_presets_zone(api):
    with mock.patch.object(ip.requests, "get", return_value=_Response(EXIT)):
        options, context = _new_context(api, {"server": "http://proxy.example.com:8080"}, preset=PRESET)
    assert_zone(options, context.add_init_script.call_args.args[0], "Europe/Paris")
