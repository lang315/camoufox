#!/usr/bin/env python3
"""Regenerate the launchers' font data FROM the bundled fonts and BrowserForge's records.

Writes, beside fonts.json (python/src/camoufox/ by default):

  font-lists.json       what an identity's fonts are drawn from: the whole Firefox
                        font lists BrowserForge records per OS, with their weights
                        (`p`), that the bundle renders completely. A list is kept
                        whole or left out, never trimmed.
  fonts.json            per OS, every family an identity may report. Each MUST be
                        one the packaged browser renders under that OS's bundled
                        fontconfig, or the page is told of a font it cannot draw.
  essential-fonts.json  what an identity on its host's own macOS or Windows
                        claims: the families every version of that OS ships.

  reportable[os] = names a real machine reports           # font-lists.json, and the manifest's
                                                          # OS-version bases
                 INTERSECT what renders                   # fc-scan(the groups <os> reads),
                                                          # SCAN_FAMILIES, SHIPPED_BY_BROWSER
                 + ALIASES (rewritten by fonts.conf)      # Courier -> Courier New ...
                 + REPORTABLE_EXTRA                       # camoufox-only additions

The bundle also carries families no real machine reports (weight subfamilies such
as "Barlow Black", which DirectWrite folds into "Barlow"). Those stay renderable
and are never reported; --dump-union DIR lists them.

BrowserForge is an input of this script alone, never of a launcher:

    pip install browserforge==2.0.1    # 2.1.0 returns no font lists

Usage (build machine, after the bundle, the manifest or the BrowserForge pin changed):
    python3 scripts/gen-fonts-json.py [--bundle bundle/fonts]
                                      [--out ../python/src/camoufox/fonts.json]
                                      [--manifest scripts/data/font-manifests.json]
                                      [--dump-union DIR]

Then copy font-lists.json and essential-fonts.json to goapi/pkg/fingerprint/data/.
"""
import argparse
import importlib.metadata
import json
import os
import subprocess
import sys

from _font_bundle import font_key, read_groups, require_bundle

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PACKAGE = os.path.join(os.path.dirname(REPO), 'python', 'src', 'camoufox')
OSDIRS = {'win': 'windows', 'mac': 'macos', 'lin': 'linux'}
BROWSERFORGE = '2.0.1'
FONT_EXT = ('.ttf', '.otf', '.ttc', '.dfont')

# The family `font: caption` computes to for a Linux identity whose list has no
# "Ubuntu Sans" (font-system-fonts-css2.patch): a list without it would show a
# page a system font that measures as missing.
SYSTEM_FONT = {'lin': 'Ubuntu'}

# Aliases some OS version of the manifest lacks, so a native identity, which
# claims what every version ships, does not have them.
NOT_IN_EVERY_VERSION = {'PingFang MO', 'Script', 'Franklin Gothic'}

# Mirrors the <match target="scan"> blocks in bundle/fontconfig/{windows,macos}/fonts.conf.
SCAN_FAMILIES = {
    'win': {
        'Sitka': ['Sitka Small', 'Sitka Subheading', 'Sitka Heading', 'Sitka Display', 'Sitka Banner'],
        'Segoe UI Variable': ['Segoe UI Variable Small', 'Segoe UI Variable Text', 'Segoe UI Variable Display'],
    },
    'mac': {
        'Noto Sans Meetei Mayek': ['Noto Sans MeeteiMayek'],
        'Noto Sans New Tai Lue': ['Noto Sans NewTaiLue'],
        'Noto Sans Old Persian': ['Noto Sans OldPersian'],
        'Noto Sans Pau Cin Hau': ['Noto Sans PauCinHau'],
        'Noto Sans Warang Citi': ['Noto Sans WarangCiti'],
        'STSong': ['华文宋体'],
        'Nanum Gothic': ['NanumGothic'],
        'Nanum Myeongjo': ['NanumMyeongjo'],
        'Osaka': ['Osaka-Mono'],
    },
    'lin': {},
}

# Mirrors the alias block in bundle/fontconfig/windows/fonts.conf: names with no
# file of their own that fonts.conf rewrites to a bundled target. The target
# MUST be bundled.
ALIASES = {
    'win': {
        'Courier': 'Courier New',
        'Helvetica': 'Arial',
        'MS Sans Serif': 'Microsoft Sans Serif',
        'Small Fonts': 'Arial',
        'MS Serif': 'Times New Roman',
        'Roman': 'Times New Roman',
        'Times': 'Times New Roman',
        'Calibri Light': 'Calibri',
        'Candara Light': 'Candara',
        'Corbel Light': 'Corbel',
        'Leelawadee UI Semilight': 'Leelawadee UI',
        'Nirmala Text Semilight': 'Nirmala UI',
        'Nirmala UI Semilight': 'Nirmala UI',
        'Script': 'Segoe Script',
        'Franklin Gothic': 'Franklin Gothic Medium',
    },
    # macOS registers each weight of these TTCs as its own family, which
    # fontconfig and fc-scan do not, so they are listed here, reported by each
    # OS version that has the base family; bundle/fontconfig/macos/fonts.conf
    # rewrites each to its base family.
    'mac': {
        'American Typewriter Semibold': 'American Typewriter',
        'Apple SD Gothic Neo ExtraBold': 'Apple SD Gothic Neo',
        'Futura Bold': 'Futura',
        'InaiMathi Bold': 'InaiMathi',
        'Kohinoor Devanagari Medium': 'Kohinoor Devanagari',
        'Noto Sans Canadian Aboriginal Regular': 'Noto Sans Canadian Aboriginal',
        'STIX Two Math Regular': 'STIX Two Math',
        'STIX Two Text Regular': 'STIX Two Text',
        'PingFang MO': 'PingFang HK',
        'GB18030 Bitmap': 'STSong',
    },
    # The same block is copied into the linux conf, where one rewrite is live
    # ("Noto Sans Canadian Aboriginal Regular"). A real Ubuntu does not report
    # that name, so it stays unreported there; scripts/verify-fonts.py warns.
    # Metric-compatible aliases every stock Linux fontconfig ships
    # (30-metric-aliases.conf, copied into bundle/fontconfig/linux/fonts.conf):
    # a page asking for Arial gets Liberation Sans at Arial's exact metrics, so
    # a real Ubuntu Firefox "has" these names. Targets are all bundled.
    'lin': {
        'Arial': 'Liberation Sans',
        'Arial Narrow': 'Liberation Sans Narrow',
        'Helvetica': 'Nimbus Sans',
        'Helvetica Narrow': 'Nimbus Sans Narrow',
        'Times': 'Nimbus Roman',
        'Times New Roman': 'Liberation Serif',
        'Courier': 'Nimbus Mono PS',
        'Courier New': 'Liberation Mono',
        'Calibri': 'Carlito',
        'Cambria': 'Caladea',
        'Palatino': 'P052',
        'Palatino Linotype': 'P052',
        'Bookman Old Style': 'URW Bookman',
        'Century Schoolbook': 'C059',
        'Symbol': 'Standard Symbols PS',
        'Nimbus Sans L': 'Nimbus Sans',
        'Nimbus Roman No9 L': 'Nimbus Roman',
        'Nimbus Mono L': 'Nimbus Mono PS',
        'Standard Symbols L': 'Standard Symbols PS',
        'Dingbats': 'D050000L',
        # The facts are from Ubuntu's language-selector-common 0.225.
        'MS Gothic': 'Noto Sans Mono CJK JP',
        'ＭＳ ゴシック': 'Noto Sans Mono CJK JP',
        'MS PGothic': 'Noto Sans CJK JP',
        'ＭＳ Ｐゴシック': 'Noto Sans CJK JP',
        'MS UI Gothic': 'Noto Sans CJK JP',
        'Meiryo UI': 'Noto Sans CJK JP',
        'Microsoft YaHei': 'Noto Sans CJK SC',
        '微软雅黑': 'Noto Sans CJK SC',
    },
}

# Families the BROWSER ships (dist/bin/fonts/TwemojiMozilla.ttf, staged by the
# Firefox build into the same fonts/ dir the bundled fontconfig scans), so an
# fc-scan over bundle/fonts cannot see them. The manifest lists it for win only
# (it is in the Windows base, measured); lin keeps camoufox's long-standing
# CreepJS marker.
SHIPPED_BY_BROWSER = {'win': ['Twemoji Mozilla'], 'mac': [], 'lin': ['Twemoji Mozilla']}

# Reportable names that are NOT in the manifest for that OS. Each entry is a
# deliberate camoufox deviation and must be renderable (checked below).
REPORTABLE_EXTRA = {
    'win': [],
    'mac': [],
    # Firefox exposes its bundled Twemoji Mozilla to content on Linux; it has
    # been reported on Linux since the font draw was introduced.
    'lin': ['Twemoji Mozilla'],
}


def bundle_dirs_for(bundle, os_key):
    """The group directories this OS renders from."""
    _, read_by = read_groups(bundle)
    return [os.path.join(bundle, g) for g in read_by[os_key]]


def scan_families(directories):
    """({family}, {family with Latin text}) fontconfig publishes from the directories.

    The bundle stores each face once, in a directory named for the set of OSes
    that use it (bundle/fonts/groups.json), so an OS's renderable set is the
    union of the groups its letter appears in -- not one per-OS directory.
    """
    files = []
    for d in directories:
        if not os.path.isdir(d):
            sys.exit(f'bundle dir missing: {d}')
        for dp, _dn, fn in os.walk(d):
            for f in fn:
                if f.lower().endswith(FONT_EXT):
                    files.append(os.path.join(dp, f))
    if not files:
        sys.exit(f'no font files under {directories} (is the bundle restored?)')
    families, text = set(), set()
    # fc-scan takes many files at once; chunk to keep argv bounded.
    for i in range(0, len(files), 200):
        out = subprocess.run(
            ['fc-scan', '--format', '%{family}\t%{lang}\n', *files[i:i + 200]],
            capture_output=True, text=True, check=True,
        ).stdout
        for line in out.splitlines():
            names, _, langs = line.partition('\t')
            names = {name.strip() for name in names.split(',')} - {''}
            families |= names
            if 'en' in langs.split('|'):
                text |= names
    return families, text


def load_manifest(args):
    with open(args.manifest, encoding='utf-8') as fh:
        return json.load(fh)


def manifest_names(man, os_key):
    return {name for base in man[os_key]['bases'].values() for name in base['fonts']}


def recorded_lists(os_key):
    """[(font list, weight)]: the Firefox font lists BrowserForge records on this OS.

    A drawn Linux identity is Ubuntu's Firefox (ci/tribal-rules.yml,
    drawn-linux-identity-is-ubuntus-firefox), so Linux lists are weighted as the
    Ubuntu user agents have them.
    """
    if importlib.metadata.version('browserforge') != BROWSERFORGE:
        sys.exit(f'pip install browserforge=={BROWSERFORGE}')
    from browserforge import Generator

    model = Generator()
    where = {'browser': 'firefox', 'os': OSDIRS[os_key]}
    if os_key != 'lin':
        return [(tuple(sorted(fonts)), p) for fonts, p in model.trace('fonts', **where)]
    weights = {}
    agents = [(ua, p) for ua, p in model.trace('userAgent', **where) if 'Ubuntu' in ua]
    total = sum(p for _, p in agents)
    for ua, share in agents:
        for fonts, p in model.trace('fonts', conditions={'userAgent': ua}, **where):
            fonts = tuple(sorted(fonts))
            weights[fonts] = weights.get(fonts, 0) + p * share / total
    return list(weights.items())


def ubuntu_release(fonts, bases):
    """The Ubuntu release a Linux list's voices come from: the newest one whose own
    families the list has, else the oldest."""
    names = list(bases)
    for i in range(len(names) - 1, 0, -1):
        if set(bases[names[i]]['fonts']) - set(bases[names[i - 1]]['fonts']) <= set(fonts):
            return names[i]
    return names[0]


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--bundle', default=os.path.join(REPO, 'bundle', 'fonts'))
    ap.add_argument('--out', default=os.path.join(PACKAGE, 'fonts.json'))
    ap.add_argument('--manifest', default=os.path.join(REPO, 'scripts', 'data', 'font-manifests.json'),
                    help='per-OS font manifest (OS-version bases)')
    ap.add_argument('--dump-union', default=None, help='dir to write <os>-union.txt / <os>-unreported.txt')
    args = ap.parse_args()
    require_bundle(args.bundle)

    man = load_manifest(args)
    reported, font_lists, essential = {}, {}, {}
    for os_key in OSDIRS:
        union, text = scan_families(bundle_dirs_for(args.bundle, os_key))
        for src, added in SCAN_FAMILIES[os_key].items():
            if src in union:
                union.update(added)
        for name, target in ALIASES[os_key].items():
            if target not in union:
                sys.exit(f'{os_key}: alias {name} -> {target}: target is not bundled')
            union.add(name)
        union.update(SHIPPED_BY_BROWSER[os_key])

        # Families whose mere presence makes CreepJS-class detectors infer
        # Windows 11 (measured 2026-09-14: a Linux identity that drew Cascadia
        # was read as "Windows 11 vs UA Linux"), so they are never reported (or
        # rendered) off Windows, and a recorded list that has one is not drawn.
        if os_key in ('lin', 'mac'):
            union -= {'Cascadia Code', 'Cascadia Mono', 'Cascadia Code PL', 'Cascadia Mono PL'}
        # Gecko looks a family up without regard to case, and recorded lists hold
        # other spellings than the files ("AVENIR").
        renderable = {font_key(name) for name in union}

        # A list with no text family (the emoji font alone) has no face for any
        # CSS generic, so a page would show no text.
        lists = recorded_lists(os_key)
        # An alias without its target in the list would claim a family the browser
        # cannot draw for it. This drops 16 Linux lists (Palatino, Helvetica Narrow,
        # Calibri or Courier without the family Ubuntu draws them with).
        kept = [(fonts, p) for fonts, p in lists
                if {font_key(name) for name in fonts} <= renderable and text & set(fonts)
                and SYSTEM_FONT.get(os_key, fonts[0]) in fonts
                and all(ALIASES[os_key].get(name, name) in fonts for name in fonts)]
        total = sum(p for _, p in kept)
        font_lists[os_key] = [
            {
                'p': round(p / total, 6),
                **({'release': ubuntu_release(fonts, man['lin']['bases'])} if os_key == 'lin' else {}),
                'fonts': list(fonts),
            }
            for fonts, p in sorted(kept, key=lambda entry: (-entry[1], entry[0]))
        ]

        # An alias renders only for an identity whose list claims it
        # (font-substitutes-gate.patch), so each one is reportable.
        reportable = {name for name in manifest_names(man, os_key) if font_key(name) in renderable}
        reportable |= {name for fonts, _ in kept for name in fonts} | set(ALIASES[os_key])
        for name in REPORTABLE_EXTRA[os_key]:
            if name not in union:
                sys.exit(f'{os_key}: REPORTABLE_EXTRA {name} is not renderable')
            reportable.add(name)
        reported[os_key] = sorted(reportable)

        # What every version of the OS ships, and the aliases of those families.
        bases = [set(base['fonts']) & reportable
                 for base in man[os_key]['bases'].values() if base['fonts'] and not base.get('deferred')]
        if not bases:
            sys.exit(f'{os_key}: no OS bases in the manifest')
        common = set.intersection(*bases)
        common |= {name for name, target in ALIASES[os_key].items()
                   if target in common and name not in NOT_IN_EVERY_VERSION}
        essential[os_key] = sorted(common)

        print(f'{os_key}: {len(kept)} of {len(lists)} recorded lists kept, {total:.1%} by weight; '
              f'{len(reportable)} reportable families, {len(common)} essential', file=sys.stderr)
        absent = sorted({name for fonts, _ in lists for name in fonts if font_key(name) not in renderable})
        print(f'{os_key}: recorded families that do not render: {absent}', file=sys.stderr)
        if args.dump_union:
            os.makedirs(args.dump_union, exist_ok=True)
            for tag, data in (('union', union), ('unreported', union - reportable)):
                with open(os.path.join(args.dump_union, f'{os_key}-{tag}.txt'), 'w', encoding='utf-8') as fh:
                    fh.write('\n'.join(sorted(data)) + '\n')

    with open(args.out, 'w', encoding='utf-8') as fh:
        # Each list sorted, tab-indented and wrapped so diffs stay reviewable.
        fh.write('{\n')
        for i, os_key in enumerate(OSDIRS):
            rows, row = [], []
            for name in reported[os_key]:
                row.append(json.dumps(name, ensure_ascii=False))
                if len(', '.join(row)) > 88:
                    rows.append('\t\t' + ', '.join(row))
                    row = []
            if row:
                rows.append('\t\t' + ', '.join(row))
            fh.write(f'\t"{os_key}": [\n' + ',\n'.join(rows) + '\n\t]' + (',' if i < 2 else '') + '\n')
        fh.write('}\n')
    out_dir = os.path.dirname(os.path.abspath(args.out))
    with open(os.path.join(out_dir, 'font-lists.json'), 'w', encoding='utf-8') as fh:
        # One list per line, so a data update diffs by list.
        fh.write('{\n' + ',\n'.join(
            f'\t"{os_key}": [\n' + ',\n'.join('\t\t' + json.dumps(entry, ensure_ascii=False) for entry in entries)
            + '\n\t]' for os_key, entries in font_lists.items()) + '\n}\n')
    with open(os.path.join(out_dir, 'essential-fonts.json'), 'w', encoding='utf-8') as fh:
        fh.write('{\n' + ',\n'.join(f'  {json.dumps(k)}: {json.dumps(v, ensure_ascii=False)}'
                                    for k, v in essential.items()) + '\n}\n')
    print(f'wrote fonts.json, font-lists.json and essential-fonts.json in {out_dir}', file=sys.stderr)


if __name__ == '__main__':
    main()
