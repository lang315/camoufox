import xml.etree.ElementTree as ET  # nosec
from dataclasses import dataclass
from random import Random
from typing import Any, Dict, Iterable, List, Optional, Set, Tuple, Union

import numpy as np
import orjson
from language_tags import tags

from camoufox.pkgman import LOCAL_DATA
from camoufox._warnings import LeakWarning

from .exceptions import InvalidLocale, UnknownLanguage, UnknownTerritory

"""
Data structures for locale and geolocation info
"""


@dataclass
class Locale:
    """
    Stores locale, region, and script information.
    """

    language: str
    region: Optional[str] = None
    script: Optional[str] = None

    @property
    def as_string(self) -> str:
        if self.region:
            return f"{self.language}-{self.region}"
        return self.language

    def as_config(self) -> Dict[str, str]:
        """
        Converts the locale to a intl config dictionary.

        A locale with no region reaches the browser through navigator.language
        (tribal rule region-the-registry-lacks-gives-a-region-less-locale).
        """
        data = {'locale:language': self.language}
        if self.region:
            data['locale:region'] = self.region
        else:
            data['navigator.language'] = self.language
        if self.script:
            data['locale:script'] = self.script
        return data


@dataclass(frozen=True)
class Geolocation:
    """
    Stores geolocation information.
    """

    locale: Optional[Locale]
    longitude: float
    latitude: float
    timezone: str
    accuracy: Optional[float] = None
    territory: Optional[str] = None

    def as_config(self) -> Dict[str, Any]:
        """
        Converts the geolocation to a config dictionary.
        """
        data = {
            'geolocation:longitude': self.longitude,
            'geolocation:latitude': self.latitude,
            'timezone': self.timezone,
            **(self.locale.as_config() if self.locale else {}),
        }
        if self.accuracy:
            data['geolocation:accuracy'] = self.accuracy
        return data


"""
Helpers to validate and normalize locales
"""


def verify_locale(loc: str) -> None:
    """
    Verifies that a locale is valid.
    Takes either language-region or language.
    """
    if tags.check(loc):
        return
    raise InvalidLocale.invalid_input(loc)


def normalize_locale(locale: str) -> Locale:
    """
    Normalizes and validates a locale code.
    """
    verify_locale(locale)

    # Parse the locale
    parser = tags.tag(locale)
    if not parser.region:
        raise InvalidLocale.invalid_input(locale)

    record = parser.language.data['record']

    # Return a formatted locale object
    return Locale(
        language=record['Subtag'],
        region=parser.region.data['record']['Subtag'],
        script=record.get('Suppress-Script'),
    )


def locale_in_region(language: str, region: str) -> Locale:
    """
    The locale of `language` in `region`, for a language and region CLDR names.
    A region the registry lacks (Kosovo's XK, a user-assigned ISO 3166 code) gives the
    language alone, as a browser built for it reports it (#562). A language the
    registry refuses is still InvalidLocale.
    """
    language = language.replace('_', '-')
    if tags.region(region):
        return normalize_locale(f"{language}-{region}")
    verify_locale(language)
    record = tags.tag(language).language.data['record']
    return Locale(language=record['Subtag'], script=record.get('Suppress-Script'))


def handle_locale(locale: str, ignore_region: bool = False, seed: Optional[int] = None) -> Locale:
    """
    Handles a locale input, normalizing it if necessary. A territory or a bare
    language draws its locale from `seed` (see StatisticalLocaleSelector).
    """
    # If the user passed in `language-region` or `language-script-region`, normalize it.
    if len(locale) > 3:
        return normalize_locale(locale)

    # Case: user passed in `region` and needs a full locale
    try:
        return SELECTOR.from_region(locale, seed)
    except UnknownTerritory:
        # A territory none of whose languages Firefox ships is a valid input with no draw.
        if SELECTOR.knows_territory(locale):
            raise

    # Case: user passed in `language`, and doesn't care about the region
    if ignore_region:
        verify_locale(locale)
        return Locale(language=locale)

    # Case: user passed in `language` and wants a region
    try:
        language = SELECTOR.from_language(locale, seed)
    except UnknownLanguage:
        pass
    else:
        LeakWarning.warn('no_region')
        return language

    # Locale is not in a valid format.
    raise InvalidLocale.invalid_input(locale)


def handle_locales(
    locales: Union[str, List[str]], config: Dict[str, Any], seed: Optional[int] = None
) -> None:
    """
    Handles a list of locales. Every draw takes the same `seed`, each from a
    generator of its own.
    """
    if isinstance(locales, str):
        locales = [loc.strip() for loc in locales.split(',')]

    # First, handle the first locale. This will be used for the intl api.
    intl_locale = handle_locale(locales[0], seed=seed)
    # One unit: a language with no default script, or no region, must not keep an older one.
    for key in ('locale:script', 'locale:region'):
        config.pop(key, None)
    intl_config = intl_locale.as_config()
    # A navigator.language the caller set keeps answering, as it does for a locale with a region.
    if 'navigator.language' in intl_config:
        config.setdefault('navigator.language', intl_config.pop('navigator.language'))
    config.update(intl_config)

    if len(locales) < 2:
        return

    # If additional locales were passed, validate them.
    # Note: in this case, we do not need the region.
    config['locale:all'] = _join_unique(
        handle_locale(locale, ignore_region=True, seed=seed).as_string for locale in locales
    )


def _join_unique(seq: Iterable[str]) -> str:
    """
    Joins a sequence of strings without duplicates
    """
    seen: Set[str] = set()
    return ', '.join(x for x in seq if not (x in seen or seen.add(x)))


"""
Gets a random language based on the territory code.
"""


def get_unicode_info() -> ET.Element:
    """
    Fetches supplemental data from the territoryInfo.xml file.
    Source: https://raw.githubusercontent.com/unicode-org/cldr/master/common/supplemental/supplementalData.xml
    """
    with open(LOCAL_DATA / 'territoryInfo.xml', 'rb') as f:
        data = ET.XML(f.read())
    assert data is not None, 'Failed to load territoryInfo.xml'
    return data


SHIPPED_LOCALES: Dict[str, Any] = orjson.loads((LOCAL_DATA / 'shipped-locales.json').read_bytes())
# The base languages of the locales Firefox ships a build for, which CLDR's zh_Hant and Firefox's pt-BR both reduce to.
SHIPPED_LANGUAGES = frozenset(loc.split('-')[0] for loc in SHIPPED_LOCALES['locales'])


def _as_float(element: ET.Element, attr: str) -> float:
    """
    Converts an attribute to a float.
    """
    return float(element.get(attr, 0))


class StatisticalLocaleSelector:
    """
    Selects a random locale based on statistical data.
    Takes either a territory code or a language code, and generates a Locale object.
    """

    def __init__(self):
        self.root = get_unicode_info()

    def knows_territory(self, iso_code: str) -> bool:
        return self.root.find(f"territory[@type='{iso_code}']") is not None

    def _load_territory_data(self, iso_code: str) -> Tuple[np.ndarray, np.ndarray]:
        """
        Calculates a random language based on the territory code,
        based on the probability that a person speaks the language in the territory.
        """
        territory = self.root.find(f"territory[@type='{iso_code}']")
        if territory is None:
            raise UnknownTerritory(f"Unknown territory: {iso_code}")

        lang_populations = territory.findall('languagePopulation')
        if not lang_populations:
            raise ValueError(f"No language data found for region: {iso_code}")
        # A browser claims a language only if Firefox ships a build for it (#783).
        lang_populations = [lang for lang in lang_populations if lang.get('type', '').split('_')[0] in SHIPPED_LANGUAGES]
        if not lang_populations:
            raise UnknownTerritory(f"No language of {iso_code} has a Firefox build.")

        languages = np.array([lang.get('type') for lang in lang_populations])
        percentages = np.array([_as_float(lang, 'populationPercent') for lang in lang_populations])

        return self.normalize_probabilities(languages, percentages)

    def _load_language_data(self, language: str) -> Tuple[np.ndarray, np.ndarray]:
        """
        Calculates a random region for a language
        based on the total speakers of the language in that region.
        """
        territories = self.root.findall(f'.//territory/languagePopulation[@type="{language}"]/..')
        if not territories:
            raise UnknownLanguage(f"No region data found for language: {language}")

        regions = []
        percentages = []

        for terr in territories:
            region = terr.get('type')
            if region is None:
                continue  # Skip if region is not found

            lang_pop = terr.find(f'languagePopulation[@type="{language}"]')
            if lang_pop is None:
                continue  # This shouldn't happen due to our XPath, but just in case

            regions.append(region)
            percentages.append(
                _as_float(lang_pop, 'populationPercent')
                * _as_float(terr, 'literacyPercent')
                / 10_000
                * _as_float(terr, 'population')
            )

        if not regions:
            raise ValueError(f"No valid region data found for language: {language}")

        return self.normalize_probabilities(np.array(regions), np.array(percentages))

    def normalize_probabilities(
        self, languages: np.ndarray, freq: np.ndarray
    ) -> Tuple[np.ndarray, np.ndarray]:
        """
        Normalize probabilities.
        """
        total = np.sum(freq)
        return languages, freq / total

    @staticmethod
    def _choose(items: np.ndarray, probabilities: np.ndarray, seed: Optional[int]) -> str:
        """
        One item, drawn by weight from a generator seeded with `seed` (an
        unseeded one when None). goapi and the TypeScript port draw the same
        item for the same seed.
        """
        if not np.isfinite(probabilities).all():  # as numpy's choice raised, for a language whose shares are all zero
            raise ValueError('probabilities contain NaN')
        return Random(seed).choices(items.tolist(), weights=probabilities.tolist())[0]

    def from_region(self, region: str, seed: Optional[int] = None) -> Locale:
        """
        Get a locale based on the territory ISO code, its language drawn by
        population share. The same `seed` draws the same language; None draws
        a new one each time.
        Returns as a Locale object.
        """
        languages, probabilities = self._load_territory_data(region)
        return self.territory_locale(self._choose(languages, probabilities, seed), region)

    @staticmethod
    def territory_locale(language: str, region: str) -> Locale:
        """
        The locale from_region gives for one of a territory's languages.
        python/scripts/goapi-territory-locales.py tabulates it for goapi.
        """
        return locale_in_region(language, region)

    def from_language(self, language: str, seed: Optional[int] = None) -> Locale:
        """
        Get a locale based on the language, its region drawn by speaker share.
        The same `seed` draws the same region; None draws a new one each time.
        Returns as a Locale object.
        """
        regions, probabilities = self._load_language_data(language)
        region = self._choose(regions, probabilities, seed)
        return locale_in_region(language, region)


SELECTOR = StatisticalLocaleSelector()
