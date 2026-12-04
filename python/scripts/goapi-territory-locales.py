#!/usr/bin/env python3
"""Print goapi's territory locale table: for each territory, the locales
locales.SELECTOR.from_region can draw there, with their probabilities.

goapi draws a geoip locale from this table (#551) rather than porting
from_region with territoryInfo.xml and the language-tags registry it
normalizes against. A territory from_region cannot draw for (no languages,
weights that sum to zero, or no language that normalizes, as Kosovo's) is left
out, so goapi refuses it as Python does.

Usage:
    python3 python/scripts/goapi-territory-locales.py > goapi/pkg/fingerprint/data/territory-locales.json

ci/tests/test_goapi_territory_locales.py checks the committed file against
this output.
"""

import json
import sys

from camoufox.exceptions import InvalidLocale
from camoufox.locales import SELECTOR, normalize_locale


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
                locale = normalize_locale(f"{language.replace('_', '-')}-{territory}")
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


if __name__ == '__main__':
    sys.stdout.write(json.dumps(territory_locales(), indent=1, sort_keys=True) + '\n')
