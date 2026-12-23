#!/usr/bin/env python3
"""Write the zones the launchers accept for `timezone`, from the Firefox source tree.

The browser resolves a zone with the ICU data it is built with,
intl/tzdata/source/zoneinfo64.txt, so its names are the ones a launch can use.
Two of them are placeholders, not places, and are left out.

Usage, after `make dir` in browser/:
    python3 python/scripts/icu-timezones.py browser/camoufox-<version>-<release>

It writes pythonlib's timezones.json, which the npm package reads too, and goapi's copy.
"""

import json
import re
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
COPIES = ('python/src/camoufox/timezones.json', 'goapi/pkg/config/data/timezones.json')
SOURCE = 'intl/tzdata/source/zoneinfo64.txt'
PLACEHOLDERS = {'Factory', 'Etc/Unknown'}


def zones(tree: Path) -> dict:
    text = (tree / SOURCE).read_text(encoding='utf-8')
    names = re.search(r'^\s*Names\s*\{(.*?)\}', text, re.M | re.S).group(1)
    return {
        'firefox': (tree / 'config/milestone.txt').read_text(encoding='utf-8').split()[-1],
        'source': f'{SOURCE} (Names, less the placeholders Factory and Etc/Unknown)',
        'tzdata': re.search(r'TZVersion\s*\{\s*"([^"]+)"', text).group(1),
        'zones': sorted(set(re.findall(r'"([^"]+)"', names)) - PLACEHOLDERS),
    }


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    text = json.dumps(zones(Path(sys.argv[1])), indent=2) + '\n'
    for copy in COPIES:
        (REPO / copy).write_text(text, encoding='utf-8')
