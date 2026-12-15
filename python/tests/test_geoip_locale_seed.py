"""#628: the locale geoip draws belongs to the identity, as its fonts and voices do.

from_region drew its language with an unseeded numpy choice, so one saved
identity behind one Swiss IP claimed de, gsw, en or fr on successive launches.
"""

import maxminddb
import numpy as np
import pytest

from camoufox import fingerprints as fp
from camoufox import geolocation, locales, utils

from test_identity_salt import launch

IP = "203.0.113.7"
PATHS = {
    "iso_code": "country.iso_code",
    "longitude": "location.longitude",
    "latitude": "location.latitude",
    "timezone": "location.time_zone",
}


@pytest.fixture
def swiss_ip(tmp_path, monkeypatch):
    """An exit IP in Switzerland, which has four languages."""
    database = tmp_path / "geo.mmdb"
    database.write_bytes(b"")
    record = {
        "country": {"iso_code": "CH"},
        "location": {"longitude": 8.54, "latitude": 47.37, "time_zone": "Europe/Zurich"},
    }

    class Reader:
        def __enter__(self):
            return self

        def __exit__(self, *exc):
            return False

        def get(self, ip):
            return record

    monkeypatch.setattr(geolocation, "load_geoip_config", lambda: {"name": "fake", "urls": {}, "paths": PATHS})
    monkeypatch.setattr(geolocation, "get_mmdb_path", lambda *a, **k: database)
    monkeypatch.setattr(geolocation, "needs_update", lambda config=None: False)
    monkeypatch.setattr(maxminddb, "open_database", lambda path: Reader())
    monkeypatch.setattr(utils, "public_ipv6", lambda: None)


def language_of(config):
    return config["locale:language"]


def test_a_pinned_identity_claims_one_language_at_every_launch(swiss_ip):
    fingerprint = fp.generate_fingerprint(os="linux")
    seen = set()
    for numpy_seed in range(40):
        np.random.seed(numpy_seed)
        seen.add(language_of(launch(fingerprint=fingerprint, geoip=IP)))
    assert len(seen) == 1


def test_a_pinned_identity_claims_one_language_for_a_locale_territory(swiss_ip):
    fingerprint = fp.generate_fingerprint(os="linux")
    seen = set()
    for numpy_seed in range(40):
        np.random.seed(numpy_seed)
        seen.add(language_of(launch(fingerprint=fingerprint, locale="CH")))
    assert len(seen) == 1


def test_a_bare_language_draws_the_same_region_from_one_seed():
    # Control: a seed decides the draw, so it is not constant by accident.
    regions = {locales.SELECTOR.from_language("en", seed).region for seed in range(40)}
    assert len(regions) > 1
    assert {locales.SELECTOR.from_language("en", 7).region for _ in range(20)} == {
        locales.SELECTOR.from_language("en", 7).region
    }


def test_identities_behind_one_country_claim_its_languages(swiss_ip):
    languages = {language_of(launch(geoip=IP)) for _ in range(60)}
    assert len(languages) > 1  # a fresh identity still draws by population share


def test_the_locale_draw_moves_no_other_draw(swiss_ip):
    fingerprint = fp.generate_fingerprint(os="linux")
    keys = ("fonts", "webGl:renderer")
    plain = launch(fingerprint=fingerprint)
    placed = launch(fingerprint=fingerprint, geoip=IP)
    assert {k: placed[k] for k in keys} == {k: plain[k] for k in keys}
