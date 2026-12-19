"""#628: the locale geoip draws belongs to the identity, as its fonts and voices do.

from_region drew its language with an unseeded numpy choice, so one saved
identity behind one Swiss IP claimed de, gsw, en or fr on successive launches.
"""

import maxminddb
import numpy as np
import pytest

from camoufox import fingerprints as fp
from camoufox import geolocation, locales, utils
from camoufox.exceptions import InvalidLocale, UnknownTerritory
from camoufox.ip import ExitGeo

from test_identity_salt import launch

IP = "203.0.113.7"
PATHS = {
    "iso_code": "country.iso_code",
    "longitude": "location.longitude",
    "latitude": "location.latitude",
    "timezone": "location.time_zone",
}


def fake_geoip(tmp_path, monkeypatch, country, time_zone, longitude, latitude):
    """An exit IP in `country`, answered by a database that holds one record."""
    database = tmp_path / "geo.mmdb"
    database.write_bytes(b"")
    record = {
        "country": {"iso_code": country},
        "location": {"longitude": longitude, "latitude": latitude, "time_zone": time_zone},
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


@pytest.fixture
def swiss_ip(tmp_path, monkeypatch):
    """An exit IP in Switzerland, which has four languages."""
    fake_geoip(tmp_path, monkeypatch, "CH", "Europe/Zurich", 8.54, 47.37)


@pytest.fixture
def kosovo_ip(tmp_path, monkeypatch):
    """An exit IP in Kosovo, a territory the language-tags registry has no region for."""
    fake_geoip(tmp_path, monkeypatch, "XK", "Europe/Belgrade", 21.1655, 42.6629)


@pytest.fixture
def german_ip(tmp_path, monkeypatch):
    """An exit IP in Germany, whose CLDR languages include bar and nds (#783)."""
    fake_geoip(tmp_path, monkeypatch, "DE", "Europe/Berlin", 13.4, 52.52)


@pytest.fixture
def faroese_ip(tmp_path, monkeypatch):
    """An exit IP in the Faroe Islands, whose one language Firefox ships no build for (#783)."""
    fake_geoip(tmp_path, monkeypatch, "FO", "Atlantic/Faroe", -6.77, 62.01)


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


def test_a_geoip_launch_in_germany_claims_a_language_firefox_ships_a_build_for(german_ip):
    languages = {language_of(launch(geoip=IP)) for _ in range(80)}
    assert "de" in languages
    assert not {"bar", "nds"} & languages


def test_a_geoip_launch_in_a_territory_with_no_shipped_language_fails(faroese_ip):
    with pytest.raises(UnknownTerritory, match="No language of FO has a Firefox build") as raised:
        launch(geoip=IP)
    for way_out in ("locale=", "geolocation:latitude", "geoip=False"):
        assert way_out in str(raised.value)


def test_the_ways_out_of_that_failure_are_the_ones_the_error_names(faroese_ip):
    position = {"geolocation:latitude": 62.0, "geolocation:longitude": -6.8}
    # An explicit geoip looks the exit up whatever the config holds.
    with pytest.raises(UnknownTerritory):
        launch(geoip=IP, config=dict(position))
    # An unset geoip behind a proxy skips the lookup when the config places the launch.
    proxy = {"server": "http://proxy.example:8080"}
    assert launch(proxy=proxy, config=dict(position))["geolocation:latitude"] == 62.0
    launch(geoip=False)
    # A locale of the caller's skips the territory draw (#784).
    assert launch(geoip=IP, locale="fr-FR")["locale:language"] == "fr"


CALLER_LOCALES = {
    "locale=": ({"locale": "fr-FR"}, "locale:language", "fr"),
    "locale:language": ({"config": {"locale:language": "fr"}}, "locale:language", "fr"),
    "navigator.language": ({"config": {"navigator.language": "fr-FR"}}, "navigator.language", "fr-FR"),
    "headers.Accept-Language": (
        {"config": {"headers.Accept-Language": "fr-FR"}},
        "headers.Accept-Language",
        "fr-FR",
    ),
}


@pytest.mark.parametrize("form", CALLER_LOCALES)
def test_a_callers_locale_gets_a_launch_past_an_exit_with_no_shipped_language(faroese_ip, form):
    # #784: the draw ran before the caller's locale was read, and raised for FO whatever it held.
    kwargs, key, value = CALLER_LOCALES[form]
    config = launch(fingerprint=fp.generate_fingerprint(os="linux"), geoip=IP, **kwargs)
    assert config[key] == value
    assert config["timezone"] == "Atlantic/Faroe"
    assert (config["geolocation:latitude"], config["geolocation:longitude"]) == (62.01, -6.77)
    assert config["webrtc:ipv4"] == IP


def test_a_bare_territory_with_no_shipped_language_still_raises_as_the_callers_locale(faroese_ip):
    with pytest.raises(UnknownTerritory, match="^No language of FO has a Firefox build.$"):
        launch(geoip=IP, locale="FO")


# canvas:seed is drawn at random for every launch on a host that noises its canvas.
GEO_KEYS = (
    "canvas:seed",
    "timezone",
    "geolocation:latitude",
    "geolocation:longitude",
    "webrtc:ipv4",
    "network:ipv4Only",
)


def test_skipping_the_draw_moves_no_other_draw(faroese_ip):
    # The draw has its own seed stream (locale_seed), so a launch that skips it is the launch
    # without geoip plus the exit's position, key for key.
    fingerprint = fp.generate_fingerprint(os="linux")
    placed = launch(fingerprint=fingerprint, geoip=IP, locale="fr-FR")
    plain = launch(fingerprint=fingerprint, locale="fr-FR")
    assert {k: v for k, v in placed.items() if k not in GEO_KEYS} == {
        k: v for k, v in plain.items() if k not in GEO_KEYS
    }
    assert placed["timezone"] == "Atlantic/Faroe" and "timezone" not in plain


def test_a_callers_locale_decides_the_launch_whatever_territory_the_exit_is_in(swiss_ip):
    # Control: an exit that has a locale to draw gives the caller's locale the same way.
    config = launch(fingerprint=fp.generate_fingerprint(os="linux"), geoip=IP, locale="fr-FR")
    assert (config["locale:language"], config["locale:region"]) == ("fr", "FR")
    assert config["timezone"] == "Europe/Zurich"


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


def test_a_geoip_launch_in_kosovo_claims_its_language_with_no_region(kosovo_ip):
    # #562: the registry has no XK, so a language-region tag never normalized.
    config = launch(fingerprint=fp.generate_fingerprint(os="linux"), geoip=IP)
    assert config["locale:language"] in {"sq", "sr"}
    assert "locale:region" not in config
    # The browser builds its Intl and Accept-Language locale from navigator.language
    # when there is no region (locale-spoofing.patch, CamoufoxWindow.sys.mjs).
    assert config["navigator.language"] == config["locale:language"]


def test_a_geoip_launch_in_kosovo_keeps_a_navigator_language_the_caller_set(kosovo_ip):
    config = launch(
        fingerprint=fp.generate_fingerprint(os="linux"), geoip=IP, config={"navigator.language": "de-DE"}
    )
    assert config["navigator.language"] == "de-DE"
    assert "locale:language" not in config


def test_the_locale_of_kosovo_follows_the_territory_info_weights():
    shares = {}
    for seed in range(4000):
        locale = locales.SELECTOR.from_region("XK", seed)
        assert locale.region is None
        shares[locale.language] = shares.get(locale.language, 0) + 1
    # territoryInfo.xml: sq 92, aln 74, sr 5, sr_Latn 5 (percent of the population). Firefox ships
    # no Albanian-Gheg build (#783), so the draw is sq 92 against sr 10.
    assert set(shares) == {"sq", "sr"}
    assert 0.88 < shares["sq"] / 4000 < 0.92


def draws(territory, seeds=range(2000)):
    return {locales.SELECTOR.from_region(territory, seed).language for seed in seeds}


def test_a_territory_draws_only_languages_firefox_ships_a_build_for():
    # #783: DE lost bar and nds, KE lost sw (Swahili) and kept en; the draw is renormalised.
    de, ke = draws("DE"), draws("KE")
    assert not {"bar", "nds"} & de and {"de", "en"} <= de
    assert "en" in ke and ke <= {"en", "ar", "pa", "gu"}


def test_the_shipped_languages_match_on_the_base_language():
    # CLDR's zh_Hant and sr_Latn are zh and sr; Firefox's pt-BR and hi-IN are pt and hi.
    assert {"zh", "pt", "hi", "sr"} <= locales.SHIPPED_LANGUAGES
    assert "yue" not in locales.SHIPPED_LANGUAGES
    assert locales.SELECTOR.from_region("TW", 1).language == "zh"


def test_a_territory_with_no_shipped_language_is_unknown():
    for territory in ("AQ", "BV"):  # CLDR gives them the language und
        with pytest.raises(UnknownTerritory):
            locales.SELECTOR.from_region(territory)


def test_an_explicit_territory_with_no_shipped_language_says_so():
    # FO is a region: the error is not "must be either a region, language, ...".
    for territory in ("FO", "AQ"):
        with pytest.raises(UnknownTerritory, match=f"^No language of {territory} has a Firefox build.$"):
            locales.handle_locale(territory, seed=1)
    with pytest.raises(InvalidLocale, match="Must be either a region"):
        locales.handle_locale("QQ", seed=1)


def test_a_context_placed_at_an_exit_with_no_shipped_language_names_the_way_out():
    geo = ExitGeo(ip="203.0.113.7", country="FO", timezone="Atlantic/Faroe", latitude=62.01, longitude=-6.77)
    with pytest.raises(UnknownTerritory, match="No language of FO has a Firefox build. Pass locale to NewContext."):
        utils.place_at_exit(geo, None, None, {})
    kwargs = {"locale": "fo-FO"}
    utils.place_at_exit(geo, None, None, kwargs)
    assert kwargs["locale"] == "fo-FO"


def test_from_language_still_draws_a_language_firefox_ships_no_build_for():
    # The caller chose the language.
    assert locales.SELECTOR.from_language("sw", 1).language == "sw"


def test_a_region_the_registry_lacks_keeps_the_language_script():
    # sq's Suppress-Script, as normalize_locale reads it for sq-AL.
    assert locales.SELECTOR.territory_locale("sq", "XK").script == locales.normalize_locale("sq-AL").script
    assert locales.SELECTOR.territory_locale("sr_Latn", "XK") == locales.Locale(language="sr")


def test_a_language_the_registry_refuses_is_still_an_error():
    with pytest.raises(InvalidLocale):
        locales.SELECTOR.territory_locale("xx", "XK")
    with pytest.raises(InvalidLocale):
        locales.SELECTOR.territory_locale("xx", "AL")


def test_a_locale_with_no_region_is_spoken_by_the_browser_through_navigator_language():
    assert locales.Locale(language="sq", script="Latn").as_config() == {
        "locale:language": "sq",
        "locale:script": "Latn",
        "navigator.language": "sq",
    }


def test_a_locale_drawn_after_a_kosovo_geoip_leaves_nothing_of_it(kosovo_ip):
    config = launch(fingerprint=fp.generate_fingerprint(os="linux"), geoip=IP, locale="fr-FR")
    assert (config["locale:language"], config["locale:region"]) == ("fr", "FR")
    assert "navigator.language" not in config


def test_a_region_less_locale_replaces_a_region_the_caller_set():
    config = {"locale:region": "FR"}
    locales.handle_locales("XK", config, seed=1)
    assert "locale:region" not in config
    assert config["navigator.language"] == config["locale:language"]


def test_a_callers_navigator_language_survives_a_locale_whatever_it_equals(kosovo_ip):
    # The key is the caller's whatever its value: it equals locale:language here, so a launcher
    # that decided where a navigator.language came from by comparing values would clear it.
    own = {"navigator.language": "sq", "locale:language": "sq"}
    for kwargs in ({"locale": "fr-FR"}, {"locale": "XK"}, {"geoip": IP}):
        config = launch(fingerprint=fp.generate_fingerprint(os="linux"), config=dict(own), **kwargs)
        assert config["navigator.language"] == "sq", kwargs


def test_a_context_placed_at_a_kosovo_exit_claims_its_language_with_no_region():
    geo = ExitGeo(ip="203.0.113.7", country="XK", timezone="Europe/Belgrade", latitude=42.6629, longitude=21.1655)
    kwargs = {}
    utils.place_at_exit(geo, None, None, kwargs)
    assert kwargs["locale"] in {"sq", "sr"}
    # Playwright's locale is what a context's navigator.language and Accept-Language answer from.
    options = utils.new_context_options(
        fp.generate_context_fingerprint(os="linux", ff_version="150"), kwargs, None, None
    )
    assert options["locale"] == kwargs["locale"]


def test_a_callers_navigator_language_beats_the_carrier_of_a_region_less_locale():
    config = {"navigator.language": "de-DE"}
    locales.handle_locales("XK", config, seed=1)
    assert config["navigator.language"] == "de-DE"
