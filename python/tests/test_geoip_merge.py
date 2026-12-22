"""geoip=True must not override an explicit user timezone or locale (#589), and
a caller's locale replaces language, region and script as one unit (#557). The
merge is inline in launch_options()."""

from types import SimpleNamespace

import pytest

from camoufox import utils
from camoufox.exceptions import InvalidPropertyType

GEO = {
    'timezone': 'America/Chicago',
    'locale:language': 'en',
    'locale:region': 'US',
    'locale:script': 'Latn',
    'geolocation:latitude': 33.4,
    'geolocation:longitude': -112.0,
    'geolocation:accuracy': 50.0,
}


def _launch(monkeypatch, config, **kwargs):
    monkeypatch.setattr(utils, 'public_ipv6', lambda: None)
    def geolocate(*a, draw_locale=True, **k):
        place = {k: v for k, v in GEO.items() if draw_locale or not k.startswith('locale:')}
        return SimpleNamespace(as_config=lambda: place, timezone=GEO['timezone'], territory='US')

    monkeypatch.setattr(utils, 'get_geolocation', geolocate)
    opts = utils.launch_options(
        config=config, geoip='203.0.113.7', os='linux', headless=True, i_know_what_im_doing=True,
        **kwargs,
    )
    env = opts['env']
    chunks = sorted((int(k.rsplit('_', 1)[1]), v) for k, v in env.items() if k.startswith('CAMOU_CONFIG_'))
    import orjson

    return orjson.loads(''.join(v for _, v in chunks)), opts['firefox_user_prefs']


def test_geoip_respects_user_timezone_and_locale_override(monkeypatch):
    cfg, _ = _launch(monkeypatch, {'timezone': 'America/Phoenix', 'locale:language': 'es'})

    assert cfg['timezone'] == 'America/Phoenix'   # user wins (#589)
    assert cfg['locale:language'] == 'es'         # user wins (#589)
    assert 'locale:region' not in cfg             # the locale is one unit (#557)
    assert 'locale:script' not in cfg
    assert cfg['geolocation:latitude'] == 33.4    # non-override key: always from geoip
    assert cfg['geolocation:longitude'] == -112.0


def test_geoip_fills_timezone_when_user_unset(monkeypatch):
    cfg, _ = _launch(monkeypatch, {})
    assert cfg['timezone'] == 'America/Chicago'
    assert cfg['locale:region'] == 'US'


def test_geoip_keeps_the_callers_coordinates(monkeypatch):
    cfg, _ = _launch(monkeypatch, {'geolocation:latitude': 0.0, 'geolocation:longitude': 10.0})

    assert (cfg['geolocation:latitude'], cfg['geolocation:longitude']) == (0.0, 10.0)  # #793
    assert 'geolocation:accuracy' not in cfg     # it describes the exit's position
    assert cfg['timezone'] == 'America/Chicago'  # the rest of geoip's stays


@pytest.mark.parametrize('key', ['geolocation:latitude', 'geolocation:longitude'])
@pytest.mark.parametrize('how', [{'geoip': True}, {'geoip': '203.0.113.7'}, {'proxy': {'server': 'http://proxy.example:8080'}}])
def test_one_coordinate_under_geoip_fails_before_any_lookup(monkeypatch, key, how):
    def lookup(*_a, **_k):
        pytest.fail('the lookup ran')

    for name in ('public_ip', 'public_ipv6', 'get_geolocation'):
        monkeypatch.setattr(utils, name, lookup)
    other = {'geolocation:latitude': 'geolocation:longitude', 'geolocation:longitude': 'geolocation:latitude'}[key]

    with pytest.raises(InvalidPropertyType, match=other):
        utils.launch_options(config={key: 1.0}, os='linux', headless=True, i_know_what_im_doing=True, **how)


def test_one_coordinate_without_geoip_launches(monkeypatch):
    opts = utils.launch_options(
        config={'geolocation:latitude': 1.0}, geoip=False, os='linux', headless=True, i_know_what_im_doing=True
    )
    assert opts['env']


@pytest.mark.parametrize(
    'config, kwargs, script, requested',
    [
        ({}, {'locale': 'zh-TW'}, None, 'zh-TW'),
        ({}, {'locale': 'es-MX'}, 'Latn', 'es-Latn-MX'),
        ({'locale:language': 'fr', 'locale:region': 'FR'}, {}, None, 'fr-FR'),
        ({'navigator.language': 'fr-FR'}, {}, None, 'en-US'),
    ],
)
def test_callers_locale_replaces_geoips_as_one_unit(monkeypatch, config, kwargs, script, requested):
    cfg, prefs = _launch(monkeypatch, config, **kwargs)
    assert cfg.get('locale:script') == script
    assert prefs['intl.locale.requested'] == requested
