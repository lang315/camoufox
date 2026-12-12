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
normalizes against. A territory from_region cannot draw for (no languages,
weights that sum to zero, or no language that normalizes, as Kosovo's) is left
out, so goapi refuses it as Python does.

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

from camoufox.exceptions import InvalidLocale
from camoufox.locales import SELECTOR, Locale, normalize_locale


def territory_locales() -> dict:
    table = {}
    for territory in sorted(t.get('type') for t in SELECTOR.root.findall('territory')):
        try:
            languages, probabilities = SELECTOR._load_territory_data(territory)
        except ValueError:  # no languages: from_region raises the same
            continue
        drawable, failing = [], []
        for language, probability in zip(languages, probabilities):
            if not probability > 0:  # never drawn; NaN when every weight is zero
                continue
            try:
                locale = SELECTOR.territory_locale(str(language), territory)
            except InvalidLocale:
                failing.append(str(language))
                continue
            drawable.append({
                'language': locale.language,
                'script': locale.script or '',
                'region': locale.region,
                'weight': float(probability),
            })
        if failing and drawable:
            # from_region fails here only on some draws, which one table cannot express.
            raise SystemExit(f'{territory}: from_region fails for {failing} and draws the rest')
        if drawable:
            table[territory] = drawable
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
            try:
                locale = normalize_locale(f'{code}-{region}')
            except InvalidLocale:  # from_language raises it on this draw
                locale = Locale(language='', region=str(region))
            entries.append({
                'language': locale.language,
                'script': locale.script or '',
                'region': locale.region,
                'weight': float(probability),
            })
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
