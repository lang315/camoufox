"""geoip=True must not override an explicit user timezone or locale (#589), and
a caller's locale replaces language, region and script as one unit (#557). The
merge is inline in launch_options()."""

from types import SimpleNamespace

import pytest

from camoufox import utils

GEO = {
    'timezone': 'America/Chicago',
    'locale:language': 'en',
    'locale:region': 'US',
    'locale:script': 'Latn',
    'geolocation:latitude': 33.4,
    'geolocation:longitude': -112.0,
}


def _launch(monkeypatch, config, prefs=None, **kwargs):
    monkeypatch.setattr(utils, 'public_ipv6', lambda: None)
    monkeypatch.setattr(
        utils, 'get_geolocation', lambda *a, **k: SimpleNamespace(as_config=lambda: dict(GEO))
    )
    opts = utils.launch_options(
        config=config, geoip='203.0.113.7', os='linux', headless=True, i_know_what_im_doing=True,
        **kwargs,
    )
    if prefs is not None:
        prefs.update(opts['firefox_user_prefs'])
    env = opts['env']
    chunks = sorted((int(k.rsplit('_', 1)[1]), v) for k, v in env.items() if k.startswith('CAMOU_CONFIG_'))
    import orjson

    return orjson.loads(''.join(v for _, v in chunks))


def test_geoip_respects_user_timezone_and_locale_override(monkeypatch):
    cfg = _launch(monkeypatch, {'timezone': 'America/Phoenix', 'locale:language': 'es'})

    assert cfg['timezone'] == 'America/Phoenix'   # user wins (#589)
    assert cfg['locale:language'] == 'es'         # user wins (#589)
    assert 'locale:region' not in cfg             # the locale is one unit (#557)
    assert 'locale:script' not in cfg
    assert cfg['geolocation:latitude'] == 33.4    # non-override key: always from geoip
    assert cfg['geolocation:longitude'] == -112.0


def test_geoip_fills_timezone_when_user_unset(monkeypatch):
    cfg = _launch(monkeypatch, {})
    assert cfg['timezone'] == 'America/Chicago'
    assert cfg['locale:region'] == 'US'


def test_geoip_overwrites_non_override_keys_even_if_present(monkeypatch):
    cfg = _launch(monkeypatch, {'geolocation:latitude': 0.0})
    assert cfg['geolocation:latitude'] == 33.4


@pytest.mark.parametrize(
    'config, kwargs, script, requested',
    [
        ({}, {'locale': 'zh-TW'}, None, 'zh-TW'),
        ({}, {'locale': 'es-MX'}, 'Latn', 'es-Latn-MX'),
        ({'locale:language': 'fr', 'locale:region': 'FR'}, {}, None, 'fr-FR'),
    ],
)
def test_callers_locale_replaces_geoips_as_one_unit(monkeypatch, config, kwargs, script, requested):
    prefs = {}
    cfg = _launch(monkeypatch, config, prefs, **kwargs)
    assert cfg.get('locale:script') == script
    assert prefs['intl.locale.requested'] == requested
