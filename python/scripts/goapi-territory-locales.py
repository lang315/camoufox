#!/usr/bin/env python3
"""Print goapi's locale tables.

territories (the default): for each territory, the locales
locales.SELECTOR.from_region can draw there, with their probabilities.
languages: for each language of three letters or fewer, the locales
from_language can draw.
tags: what the installed language-tags registry says of each subtag, which
goapi validates a locale= tag with (#615).

goapi draws a geoip locale from the territory table (#551) rather than porting
from_region with territoryInfo.xml and the language-tags registry it
normalizes against. A territory from_region cannot draw for (no languages, or
weights that sum to zero) is left out, so goapi refuses it as Python does. One
with no language Firefox ships a build for (#783) has an empty list, so goapi
tells it from a code that is no territory, as from_region does. A region
the registry lacks (Kosovo's XK, #562) has entries with an empty region, as from_region
gives the language alone.

Usage:
    python3 python/scripts/goapi-territory-locales.py > goapi/pkg/fingerprint/data/territory-locales.json
    python3 python/scripts/goapi-territory-locales.py languages > goapi/pkg/fingerprint/data/language-locales.json
    python3 python/scripts/goapi-territory-locales.py tags > goapi/pkg/fingerprint/data/language-tags.json

ci/tests/test_goapi_territory_locales.py checks the committed files against
this output.
"""

import json
import sys

from language_tags import data

from camoufox.exceptions import InvalidLocale, UnknownTerritory
from camoufox.locales import SELECTOR, locale_in_region


def entry(tag: str, probability: float, normalize) -> dict:
    """A table entry: the locale drawn, or the tag the draw raises InvalidLocale for."""
    try:
        locale = normalize()
    except InvalidLocale:
        return {'invalid': tag, 'weight': float(probability)}
    return {
        'language': locale.language,
        'script': locale.script or '',
        'region': locale.region or '',
        'weight': float(probability),
    }


def territory_locales() -> dict:
    table = {}
    for territory in sorted(t.get('type') for t in SELECTOR.root.findall('territory')):
        try:
            languages, probabilities = SELECTOR._load_territory_data(territory)
        except UnknownTerritory:  # no language Firefox ships (#783)
            table[territory] = []
            continue
        except ValueError:  # no language data: from_region raises the same
            continue
        entries = []
        for language, probability in zip(languages, probabilities):
            if not probability > 0:  # never drawn; NaN when every weight is zero
                continue
            tag = f"{str(language).replace('_', '-')}-{territory}"
            entries.append(entry(tag, probability, lambda: SELECTOR.territory_locale(str(language), territory)))
        if entries:
            table[territory] = entries
    return table


def language_locales() -> dict:
    codes = sorted({p.get('type') for p in SELECTOR.root.iter('languagePopulation')})
    table = {}
    for code in codes:
        if len(code) > 3:  # handle_locale normalizes a longer input instead
            continue
        regions, probabilities = SELECTOR._load_language_data(code)
        entries = []
        for region, probability in zip(regions, probabilities):
            if not probability > 0:
                continue
            tag = f'{code}-{region}'
            entries.append(entry(tag, probability, lambda: locale_in_region(code, region)))
        if entries:
            table[code] = entries
    return table


def language_tags_registry() -> dict:
    index, registry = data.get('index'), data.get('registry')
    table = {kind: {} for kind in ('language', 'extlang', 'script', 'region', 'variant', 'tag')}
    for code, types in index.items():
        for kind, i in types.items():
            record = registry[i]
            entry = {}
            if 'Deprecated' in record:
                entry['deprecated'] = True
            if kind in ('grandfathered', 'redundant'):
                if kind == 'grandfathered':
                    entry['grandfathered'] = True
                elif 'grandfathered' in types:
                    continue
                table['tag'][code] = entry
                continue
            # goapi rebuilds the record's case from the code (region upper, language lower).
            assert record['Subtag'].lower() == code, record
            if 'Suppress-Script' in record:
                entry['script'] = record['Suppress-Script']
            table[kind][code] = entry
    return table


TABLES = {'territories': territory_locales, 'languages': language_locales, 'tags': language_tags_registry}

if __name__ == '__main__':
    name = sys.argv[1] if len(sys.argv) > 1 else 'territories'
    indent = None if name == 'tags' else 1
    sys.stdout.write(json.dumps(TABLES[name](), indent=indent, sort_keys=True,
                                separators=(',', ':') if indent is None else None) + '\n')
