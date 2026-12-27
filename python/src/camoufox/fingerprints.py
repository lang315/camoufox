import hashlib
import json
import os
import re
import secrets
import sys
import unicodedata
from dataclasses import asdict, dataclass, is_dataclass
from pathlib import Path
from random import Random, choice, randint, randrange
from typing import AbstractSet, Any, Dict, FrozenSet, List, Optional, Set, Tuple

from camoufox._warnings import WARNINGS_DATA, FallbackWarning, LeakWarning, _warn_from_caller
from camoufox.coherence import BROWSER_CHROME_HEIGHT, MIN_DESKTOP_SCREEN_WIDTH, cores_fit_cpu, cores_fit_os, fit_core_count, hardware_cpu, intel_mac_conditions, platform_to_os, refuse_empty_identity
from camoufox.ip import valid_ipv4, validate_ip
from camoufox.pkgman import LAUNCHER_CONSTANTS, load_yaml

# Load the fpgen mapping file
FPGEN_DATA = load_yaml('fpgen.yml')

# Camoufox's OS names, and the short keys the bundled data files use.
OS_KEYS = {'macos': 'mac', 'windows': 'win', 'linux': 'lin'}
OS_NAMES = {key: name for name, key in OS_KEYS.items()}


def claims_hevc(os_key: str) -> bool:
    """Whether a Firefox on this OS ('mac', 'win', 'lin') decodes HEVC."""
    return os_key in ('win', 'mac')


def oscpu_for_platform(platform: str) -> Optional[str]:
    """The navigator.oscpu Firefox reports beside a navigator.platform value."""
    if platform == 'MacIntel':
        return 'Intel Mac OS X 10.15'
    return {'windows': 'Windows NT 10.0; Win64; x64', 'linux': 'Linux x86_64'}.get(platform_to_os(platform))


# fpgen's OS names, from Camoufox's.
_FPGEN_OS = {'lin': 'Linux', 'linux': 'Linux', 'mac': 'macOS', 'macos': 'macOS',
             'win': 'Windows', 'windows': 'Windows'}

# fpgen unpacks ~7 MB of model data on first use, so the generator is built on
# demand rather than at import: `import camoufox` must stay cheap for callers
# who never generate a fingerprint (they passed their own, or a preset).
_FP_GENERATOR = None


def _generator():
    global _FP_GENERATOR
    if _FP_GENERATOR is None:
        from .fpgen_model import load_fpgen

        _FP_GENERATOR = load_fpgen().Generator()
    return _FP_GENERATOR


@dataclass
class Screen:
    """A bound on the screen a generated fingerprint may claim: the generated
    screen fits inside the given fields, or, when no recorded screen does, the
    bound is dropped."""

    min_width: Optional[int] = None
    max_width: Optional[int] = None
    min_height: Optional[int] = None
    max_height: Optional[int] = None

    def as_conditions(self) -> Dict[str, Any]:
        """The bound, as one fpgen condition on the screen node.

        fpgen keeps one condition per node, so a second predicate on a field of
        the screen would replace the first (#677).
        """
        axes = [
            (key, lo, hi)
            for key, lo, hi in (
                ('width', self.min_width, self.max_width),
                ('height', self.min_height, self.max_height),
            )
            if lo is not None or hi is not None
        ]
        if not axes:
            return {}

        def within(value: Any, lo: Optional[int], hi: Optional[int]) -> bool:
            return isinstance(value, int) and (lo is None or value >= lo) and (hi is None or value <= hi)

        return {'screen': lambda s: all(within(s.get(key), lo, hi) for key, lo, hi in axes)}

# Bundled real fingerprint presets
PRESETS_FILE = Path(__file__).parent / 'fingerprint-presets.json'
PRESETS_V150_FILE = Path(__file__).parent / 'fingerprint-presets-v150.json'
# Firefox major version at which the v150 preset bundle becomes preferred.
PRESETS_V150_MIN_FF = 149
_PRESETS_CACHE: Dict[Path, Dict] = {}

# CreepJS OS marker fonts used for OS detection, always added back after the
# draw. Every name must be in fonts.json for its OS (browser/scripts/verify-fonts.py
# checks): a marker the bundle cannot render would be a reverse leak. On Linux
# the first three are also the families browser/bundle/fontconfig/linux/fonts.conf
# resolves sans-serif / serif / monospace to, so an identity without them would
# have no face behind any CSS generic; Arimo / Cousine / Tinos stay because a
# real Ubuntu answers "present" for them via its metric aliases.
_MACOS_MARKER_FONTS: List[str] = LAUNCHER_CONSTANTS['markerFonts']['mac']
_LINUX_MARKER_FONTS: List[str] = LAUNCHER_CONSTANTS['markerFonts']['lin']
_WINDOWS_MARKER_FONTS: List[str] = LAUNCHER_CONSTANTS['markerFonts']['win']


def _ensure_marker_fonts(fonts: List[str], markers: List[str]) -> None:
    """Add any missing marker fonts to the font list (in-place)."""
    existing = set(fonts)
    for m in markers:
        if m not in existing:
            fonts.append(m)


# OS font lists loaded from fonts.json
_OS_FONTS_CACHE: Optional[Dict[str, List[str]]] = None

def _load_os_fonts() -> Dict[str, List[str]]:
    """Load the full OS font lists from fonts.json."""
    global _OS_FONTS_CACHE
    if _OS_FONTS_CACHE is not None:
        return _OS_FONTS_CACHE
    fonts_path = os.path.join(os.path.dirname(__file__), 'fonts.json')
    with open(fonts_path, 'rb') as f:
        import orjson
        _OS_FONTS_CACHE = orjson.loads(f.read())
    return _OS_FONTS_CACHE


# Each OS's base font set: every family a stock install ships, intersected with
# the bundle, so it is always reported in full and never subsetted. Regenerate
# essential-fonts.json with fonts.json (`browser/scripts/gen-fonts-json.py
# --print-bases`). On Windows it includes the GDI-substitution and Light /
# Semilight names fonts.conf rewrites unconditionally: they render, so they
# must be reported.
with open(os.path.join(os.path.dirname(__file__), 'essential-fonts.json'), 'rb') as _f:
    _ESSENTIAL = json.loads(_f.read())
_ESSENTIAL_FONTS_WINDOWS: List[str] = _ESSENTIAL['win']
_ESSENTIAL_FONTS_MACOS: List[str] = _ESSENTIAL['mac']
_ESSENTIAL_FONTS_LINUX: List[str] = _ESSENTIAL['lin']

# Fonts only a Windows 11 base has (verified on a stock Windows 11, build
# 26200.9457). Every drawn Windows identity is Windows 11 and has them; the rest
# of the identity (overlay scrollbars in utils.launch_options) must agree.
WINDOWS_11_MARKER_FONTS = frozenset(LAUNCHER_CONSTANTS['windows11MarkerFonts'])


def drop_audio_seed(config: Dict[str, Any]) -> None:
    """
    audio:seed is gone: the browser renders audio as stock Firefox does. A
    caller's seed is dropped with a warning rather than sent to a browser that
    would noise with it (a released one) or ignore it (this one).
    """
    if 'audio:seed' in config:
        del config['audio:seed']
        _warn_from_caller(WARNINGS_DATA['audio_seed_removed'], FutureWarning)


def identity_salt(pinned: Any = None) -> int:
    """The entropy that makes identity_seed() belong to ONE identity.

    The presented values identity_seed() hashes are shared by many unrelated
    launches, so unsalted, every install would draw its fonts, voices, GPU,
    media devices and noise seeds from the same short list.

    Pass whatever the caller pinned the identity with -- an fpgen fingerprint,
    a preset dict, the caller's own config -- to get a salt that
    is stable across launches of that identity (daijro/camoufox#442, #765);
    pass nothing for a fresh identity, which gets a random salt.
    """
    if pinned is None:
        return secrets.randbits(64)
    if is_dataclass(pinned) and not isinstance(pinned, type):
        pinned = asdict(pinned)
    import orjson

    blob = orjson.dumps(pinned, option=orjson.OPT_SORT_KEYS | orjson.OPT_NON_STR_KEYS, default=str)
    return int.from_bytes(hashlib.sha256(blob).digest()[:8], 'big')


# The browser's version in a UA: "rv:158.0" and "Firefox/158.0".
_UA_VERSION = re.compile(r'(rv:|Firefox/)[0-9][0-9.]*')


def versionless_ua(user_agent: str) -> str:
    """The UA with the browser's version taken out, for identity_seed().

    Launching a saved identity on a newer browser rewrites its UA to the new
    engine version and changes nothing else about the machine. Hashing the
    version moved the seed with every Firefox release, so a pinned identity
    drew other fonts, voices, a different GPU and other media devices after
    each browser upgrade -- the change #442/#765 guard against within one
    version. The OS tokens stay: they tell identities apart.
    """
    return _UA_VERSION.sub(r'\1', user_agent)


def _seed_str(value: Any) -> str:
    """str() of a presented number, an integral float spelled as its integer:
    the browser presents 1920.0 and 1920 alike."""
    if isinstance(value, float) and value.is_integer():
        value = int(value)
    return str(value)


def identity_seed(config: Dict[str, Any], salt: int = 0) -> int:
    """A seed for the per-identity draws (fonts, voices, GPU, media devices,
    noise seeds): a pure function of the presented identity and its salt.

    Two launches that present the same identity must present the same font and
    voice lists: a page that keeps cookies across launches and sees the font
    set or the voice list change under an otherwise identical device reads it
    as a spoofed browser (daijro/camoufox#442, #765, #378). The presented
    values alone are far too common to tell identities apart, so callers mix in
    identity_salt() (see there). An integral float is spelled as its integer.
    """
    import zlib
    parts = [
        versionless_ua(str(config.get('navigator.userAgent', ''))),
        str(config.get('navigator.platform', '')),
        _seed_str(config.get('screen.width', '')),
        _seed_str(config.get('screen.height', '')),
        _seed_str(config.get('navigator.hardwareConcurrency', '')),
        # not the GPU: it is sampled after the font draw in launch_options
        str(salt),
    ]
    return zlib.crc32('|'.join(parts).encode('utf-8')) & 0xFFFFFFFF


# Sets the locale's stream apart from the other draws (geoip-locale-is-seeded-by-the-identity).
_LOCALE_STREAM = 0x10CA1E


def locale_seed(config: Dict[str, Any], salt: int = 0) -> int:
    """The seed of the identity's locale draw (tribal rule geoip-locale-is-seeded-by-the-identity)."""
    return identity_seed(config, salt) ^ _LOCALE_STREAM


def _rng(seed: Optional[int]) -> Random:
    """Seeded generator for a draw, or the module-level one when unseeded."""
    return Random(seed) if seed is not None else Random()


_FONT_GROUPS_CACHE: Optional[Dict[str, List[Dict[str, Any]]]] = None


def _load_font_groups() -> Dict[str, List[Dict[str, Any]]]:
    """The addition units per OS (font-groups.json, generated from the manifest
    by browser/scripts/gen-font-groups.py). Each entry is

        {"id", "kind", "prob", "fonts", ["requiresLocale"], ["sizes"]}

    and carries its OWN real-world probability, because that is what makes a
    drawn machine plausible: Office is on ~60% of Windows boxes and the
    Pan-European supplemental pack on ~2.8%, and a draw that treated them alike
    would put a font nobody has on a third of its identities."""
    global _FONT_GROUPS_CACHE
    if _FONT_GROUPS_CACHE is None:
        path = os.path.join(os.path.dirname(__file__), 'font-groups.json')
        try:
            with open(path, 'rb') as f:
                _FONT_GROUPS_CACHE = json.loads(f.read())
        except (OSError, ValueError) as e:
            FallbackWarning.warn(
                'Reading font-groups.json', 'an OS-version base with no font additions', e
            )
            _FONT_GROUPS_CACHE = {}
    return _FONT_GROUPS_CACHE


_FONT_BASES_CACHE: Optional[Dict[str, List[Dict[str, Any]]]] = None


def _load_font_bases() -> Dict[str, List[Dict[str, Any]]]:
    """The OS-VERSION bases per OS (font-bases.json, same generator).

    One machine runs one OS version and has that version's whole default font
    set, so a base is drawn entire, by weight, and never subsetted. Windows 11's
    base happens to be Windows 10's plus a few families, but macOS 26's is not a
    superset of Sonoma's -- Apple renamed Kefa to "Kefa III", added PingFang MO
    and respelled several Noto families (measured on macOS 26.6.2, build 25G83)
    -- so they are alternatives, not a core plus extras."""
    global _FONT_BASES_CACHE
    if _FONT_BASES_CACHE is None:
        path = os.path.join(os.path.dirname(__file__), 'font-bases.json')
        try:
            with open(path, 'rb') as f:
                _FONT_BASES_CACHE = json.loads(f.read())
        except (OSError, ValueError) as e:
            FallbackWarning.warn(
                'Reading font-bases.json', 'only the always-present core fonts as its OS base', e
            )
            _FONT_BASES_CACHE = {}
    return _FONT_BASES_CACHE


def _pick_release(os_key: str, rng: Any) -> Optional[Dict[str, Any]]:
    """Draw the OS version a machine runs (a font-bases.json entry) by its
    real-world weight. It is the identity's first draw, so the font list and
    the voice list -- both drawn from the same seed -- land on the same
    version."""
    bases = _load_font_bases().get(os_key) or []
    if not bases:
        return None
    roll = rng.random()
    cumulative = 0.0
    for base in bases:
        cumulative += base.get('weight', 0.0)
        if roll < cumulative:
            return base
    return bases[-1]


def _draw_units(os_key: str, rng: Any, exclude: Set[str],
                locale: Optional[str] = None) -> List[str]:
    """The additions this machine has, each unit judged on its own probability.

    A "bundle" unit is all-or-nothing: the software either installed its fonts
    or it did not. An "alacarte" unit is a category people install piecemeal, so
    it first has to be present at all and then contributes `sizes` of its
    members -- which is what stops a draw from reporting all 32 web fonts or
    none, neither of which is what a real machine looks like.
    """
    out: List[str] = []
    for unit in _load_font_groups().get(os_key, []):
        required = unit.get('requiresLocale')
        if required and not (locale or '').lower().startswith(required.lower()):
            # e.g. the Traditional-Chinese supplemental pack is on ~90% of zh-TW
            # machines and essentially no others; claiming it on an en-US
            # identity is the kind of mismatch a WAF checks for.
            continue
        if rng.random() >= unit.get('prob', 0.0):
            continue
        members = [f for f in unit['fonts'] if f not in exclude]
        if not members:
            continue
        if unit['kind'] == 'alacarte':
            sizes = unit.get('sizes') or [{'n': len(members), 'w': 1.0}]
            roll = rng.random() * sum(s['w'] for s in sizes)
            cumulative = 0.0
            count = sizes[-1]['n']
            for size in sizes:
                cumulative += size['w']
                if roll < cumulative:
                    count = size['n']
                    break
            count = max(1, min(count, len(members)))
            members = rng.sample(members, count)
        out.extend(members)
    return out


def _host_has_variant_fonts(target_os: str) -> bool:
    """Whether the host itself ships the OS-version font variant (native identities only)."""
    if target_os != 'windows':
        return False
    import os
    fonts_dir = os.path.join(os.environ.get('WINDIR', r'C:\Windows'), 'Fonts')
    # SegUIVar.ttf is Segoe UI Variable, present on every Windows 11 install and on no Windows 10.
    return os.path.exists(os.path.join(fonts_dir, 'SegUIVar.ttf'))


def _generate_random_font_subset(
    target_os: str,
    seed: Optional[int] = None,
    native: bool = False,
    locale: Optional[str] = None,
) -> List[str]:
    """
    Generate the font list of one plausible machine of the given OS.

    A real machine is one OS-version base plus whatever software the owner
    installed, so that is how this draws: one base by weight, in full and never
    subsetted, then each addition unit independently at its own measured
    probability (font-groups.json). The marker fonts are ensured last.

    `locale` gates the units a manifest marks `requiresLocale` -- the
    Traditional-Chinese supplemental pack is on ~90% of zh-TW machines and
    almost no others, so claiming it on an en-US identity is a mismatch a WAF
    can check.

    `native`: the identity is the host's own OS (macOS / Windows), where the
    browser uses the real system fonts and not the bundle. Only the OS base
    is claimed then: an "addition" the host does not have would be listed but
    fall back when measured, which a page can see (measured 2026-09-14 on a
    stock Mac mini: Fira Code / Lato claimed, rendered as Menlo).
    """
    rng = _rng(seed)
    os_fonts_data = _load_os_fonts()
    os_key = OS_KEYS.get(target_os, 'mac')
    full_list = os_fonts_data.get(os_key, os_fonts_data.get('mac', []))

    if target_os == 'windows':
        essential = set(_ESSENTIAL_FONTS_WINDOWS)
        markers = _WINDOWS_MARKER_FONTS
    elif target_os == 'linux':
        essential = set(_ESSENTIAL_FONTS_LINUX)
        markers = _LINUX_MARKER_FONTS
    else:
        essential = set(_ESSENTIAL_FONTS_MACOS)
        markers = _MACOS_MARKER_FONTS

    if native:
        result = [f for f in full_list if f in essential]
        result.extend(sorted(f for f in essential if f not in set(full_list)))
        # A native identity may run on a Windows 10 host, which cannot render
        # the Windows 11 families the base carries.
        if target_os == 'windows' and not _host_has_variant_fonts(target_os):
            result = [f for f in result if f not in WINDOWS_11_MARKER_FONTS]
        return result

    # One machine runs one OS version, and has that version's default font set
    # in full -- so the base is drawn whole, by weight, and never subsetted.
    release = _pick_release(os_key, rng)
    base = list(release['fonts']) if release else []
    if not base:
        # No generated base data: fall back to the always-present core so a
        # draw is still coherent rather than empty.
        base = [f for f in full_list if f in essential]
    result = list(base)
    chosen = set(result)

    # _ESSENTIAL_FONTS_* is the guaranteed floor underneath whichever base was
    # drawn: the GDI-substitution names on Windows and the alias names fonts.conf
    # rewrites unconditionally have no file of their own, so they render for
    # every identity and must be reported by every identity.
    for font in full_list:
        if font in essential and font not in chosen:
            result.append(font)
            chosen.add(font)

    # Everything else is an addition, and each unit is judged on its own
    # real-world probability rather than by a flat sample: Office lands on ~60%
    # of Windows machines, the Pan-European pack on ~2.8%, msttcorefonts on
    # ~13.9% of Linux ones (all measured against the fpgen corpus). Units are
    # atomic, so a draw never produces a partial group -- a partial group is a
    # synthetic artifact no real machine shows (sundial "co-shipped families
    # not split").
    for font in _draw_units(os_key, rng, exclude=chosen, locale=locale):
        if font not in chosen:
            result.append(font)
            chosen.add(font)

    # Ensure marker fonts are present
    _ensure_marker_fonts(result, markers)

    return result


# Real Firefox speechSynthesis URI prefixes per backend.
#   macOS NSSpeechSynthesizer -> "urn:moz-tts:osx:<dotted-slug>"
#   Windows SAPI              -> "urn:moz-tts:sapi:<dotted-slug>"
#   Linux speech-dispatcher   -> "urn:moz-tts:speechd:<escaped-name>?<lang>"
#   (the browser builds the Linux URIs itself from `voices:speechd`)
_VOICE_URI_PREFIX = {
    'mac': 'urn:moz-tts:osx:',
    'win': 'urn:moz-tts:sapi:',
    'lin': 'urn:moz-tts:speechd:',
}


def _voice_uri_slug(name: str) -> str:
    """Stable dotted slug for mac/win URIs (shape-plausible, not catalog-exact)."""
    return re.sub(r'^\.|\.$', '', re.sub(r'[^a-z0-9]+', '.', name.lower()))


def _voice_uri(os_key: str, name: str, lang: str) -> str:
    """Build a voiceUri matching what real Firefox emits for the OS backend."""
    if os_key == 'lin':
        # Firefox's SpeechDispatcherService.cpp builds:
        #   "urn:moz-tts:speechd:" + NS_EscapeURL(name, OnlyNonASCII|Spaces) + "?" + lang
        # i.e. spaces -> %20 and non-ASCII bytes -> %XX, ASCII punctuation intact.
        escaped = []
        for ch in name:
            if ch == ' ':
                escaped.append('%20')
            elif ord(ch) <= 0x7F:
                escaped.append(ch)
            else:
                escaped.append(''.join(f'%{b:02X}' for b in ch.encode('utf-8')))
        return f"{_VOICE_URI_PREFIX['lin']}{''.join(escaped)}?{lang}"
    if os_key == 'win':
        # SapiService.cpp: "urn:moz-tts:sapi:" + name + "?" + lang, verbatim
        # (measured 2026-09-14 on a stock Windows 11: spaces and parentheses
        # unescaped, e.g. "...sapi:Microsoft David - English (United States)?en-US").
        return f"{_VOICE_URI_PREFIX['win']}{name}?{lang}"
    if os_key == 'mac':
        # OSXSpeechSynthesizerService: "urn:moz-tts:osx:" + AVSpeechSynthesisVoice
        # identifier. Catalogue captured from a stock macOS (voice-uris.json);
        # voices outside it follow Apple's identifier families.
        uri = _load_voice_uris().get('mac', {}).get(f'{name}|{lang}')
        if uri:
            return uri
        ascii_name = re.sub(r'[^A-Za-z0-9]', '', unicodedata.normalize('NFKD', name))
        if name in _MAC_NOVELTY_VOICES:
            # e.g. com.apple.speech.synthesis.voice.Albert / .Fred / .Victoria
            # (capitalised as the voice name; multi-word names are joined)
            return f"{_VOICE_URI_PREFIX['mac']}com.apple.speech.synthesis.voice.{ascii_name}"
        if name in _MAC_ELOQUENCE_VOICES:
            return f"{_VOICE_URI_PREFIX['mac']}com.apple.eloquence.{lang}.{ascii_name}"
        return f"{_VOICE_URI_PREFIX['mac']}com.apple.voice.compact.{lang}.{ascii_name}"
    return f"{_VOICE_URI_PREFIX.get(os_key, '')}{_voice_uri_slug(name)}"


# MacinTalk voices (the novelty voices, and Alex, which is not one but shares
# their identifier family), and the Eloquence voices.
_MAC_NOVELTY_VOICES = frozenset(LAUNCHER_CONSTANTS['macNoveltyVoices'])
_MAC_ELOQUENCE_VOICES = frozenset(LAUNCHER_CONSTANTS['macEloquenceVoices'])
_VOICE_URIS_CACHE: Optional[Dict[str, Dict[str, str]]] = None


def _load_voice_uris() -> Dict[str, Dict[str, str]]:
    """Real voiceURI per "Name|lang" as a stock browser reports it (voice-uris.json)."""
    global _VOICE_URIS_CACHE
    if _VOICE_URIS_CACHE is None:
        path = os.path.join(os.path.dirname(__file__), 'voice-uris.json')
        try:
            with open(path, 'rb') as f:
                _VOICE_URIS_CACHE = json.loads(f.read())
        except OSError:
            _VOICE_URIS_CACHE = {}
    return _VOICE_URIS_CACHE


def _load_voice_manifests() -> Dict[str, Any]:
    """The per-OS installed-voice model (voice-manifests.json): a base the OS
    always ships, Windows language packs keyed by display locale, and additions
    drawn as atomic bundles / a-la-carte voices / whole language packs."""
    global _VOICE_MANIFESTS_CACHE
    if _VOICE_MANIFESTS_CACHE is None:
        path = os.path.join(os.path.dirname(__file__), 'voice-manifests.json')
        with open(path, 'rb') as f:
            _VOICE_MANIFESTS_CACHE = json.loads(f.read())
    return _VOICE_MANIFESTS_CACHE


_VOICE_MANIFESTS_CACHE: Optional[Dict[str, Any]] = None


def _split_voice_entry(entry: str) -> Tuple[str, str, str]:
    name, lang, vtype = entry.rsplit(':', 2)
    return name, lang, vtype


def _weighted_pick(rng: Random, items: List[Dict[str, Any]], wkey: str = 'w') -> Dict[str, Any]:
    total = sum(float(i.get(wkey, 0)) for i in items)
    r = rng.random() * total
    for i in items:
        r -= float(i.get(wkey, 0))
        if r <= 0:
            return i
    return items[-1]


def _weighted_sample(rng: Random, items: List[Any], k: int, weight) -> List[Any]:
    pool = list(items)
    out: List[Any] = []
    while pool and len(out) < k:
        total = sum(weight(x) for x in pool)
        r = rng.random() * total
        for x in pool:
            r -= weight(x)
            if r <= 0:
                out.append(x)
                pool.remove(x)
                break
        else:
            out.append(pool.pop())
    return out


def _resolve_display_pack(packs: Dict[str, Any], fallback: str, locale: Optional[str]) -> str:
    if locale:
        if locale in packs:
            return locale
        lang = locale.split('-')[0].lower()
        for key in packs:
            if key.split('-')[0].lower() == lang:
                return key
    return fallback if fallback in packs else next(iter(packs))


def _speechd_grid(seed: Optional[int]) -> Dict[str, Any]:
    """The speech-dispatcher voice grid of the Ubuntu release the identity runs
    (voice-manifests.json, measured per release): its espeak-ng languages and
    the variants each comes in."""
    release = _pick_release('lin', _rng(seed))
    releases = _load_voice_manifests()['lin']['releases']
    return releases[release['id']]['speechd'] if release else next(iter(releases.values()))['speechd']


def _speechd_voices(grid: Dict[str, Any]) -> List[Tuple[str, str]]:
    """(name, lang) per voice in speech-dispatcher's order: each language alone,
    then with every variant ("Afrikaans", "Afrikaans+Adam", ...). The browser
    expands `voices:speechd` the same way (MaskConfig::MSpeechdVoices)."""
    return [
        (name if variant is None else f'{name}+{variant}', lang)
        for name, lang in grid['languages']
        for variant in [None, *grid['variants']]
    ]


def draw_voice_config(
    target_os: str, locale: Optional[str] = None, seed: Optional[int] = None) -> Dict[str, Any]:
    """The identity's voices as the config keys the browser reads: `voices`
    on macOS and Windows, `voices:speechd` on Linux, whose ~15000 voices only
    fit in the environment as their language x variant grid."""
    if OS_KEYS.get(target_os) == 'lin':
        return {'voices:speechd': _speechd_grid(seed)}
    return {'voices': _generate_random_voice_subset(target_os, locale, seed)}


def _generate_random_voice_subset(
    target_os: str, locale: Optional[str] = None, seed: Optional[int] = None) -> List[Dict[str, Any]]:
    """Generate the speech voice list for the given OS as MaskConfig objects.

    Returns a list of {lang, name, voiceUri, isDefault, isLocalService} dicts,
    the shape MaskConfig::MVoices() requires (it silently drops any entry
    missing a field, so raw name strings would register nothing).

    Without this override, Firefox registers the HOST machine's
    speech-dispatcher / SAPI / NSSpeech voices, leaking the OS the wrapper
    actually runs on. The list follows a measured model of what a stock
    machine exposes (voice-manifests.json):
      Windows: the display language's OneCore pack (en-US: David/Mark/Zira),
               its legacy "Desktop" tokens, and occasionally extra packs;
      macOS:   the compact + Eloquence base (184 voices) plus rare downloads;
      Linux:   speech-dispatcher's espeak-ng grid for the identity's Ubuntu
               release (13362 or 14805 voices), the same release its fonts
               are drawn for.
    Seeded by the identity so the same identity always reports the same list.
    """
    rng = _rng(seed)
    os_key = OS_KEYS.get(target_os, 'mac')
    if os_key == 'lin':
        return [
            {
                'name': name,
                'lang': lang,
                'voiceUri': _voice_uri('lin', name, lang),
                'isDefault': False,
                # SpeechDispatcherService registers voices as local only when
                # one is named "default"; espeak-ng has none.
                'isLocalService': False,
            }
            for name, lang in _speechd_voices(_speechd_grid(seed))
        ]
    manifest = _load_voice_manifests().get(os_key) or _load_voice_manifests()['mac']

    out: List[str] = []
    seen = set()

    def add(entries):
        for e in entries or []:
            if e not in seen:
                seen.add(e)
                out.append(e)

    legacy: List[str] = []
    packs = manifest.get('langPacks') or {}

    def take_pack(pack):
        add(pack.get('oneCore'))
        if pack.get('desktop') and rng.random() < float(pack.get('desktopProb') or 0):
            for e in pack['desktop']:
                if e not in legacy:
                    legacy.append(e)

    add(manifest.get('base'))
    chosen = set()
    if packs:
        key = _resolve_display_pack(packs, manifest.get('fallbackLocale') or 'en-US', locale)
        chosen.add(key)
        take_pack(packs[key])

    for addition in manifest.get('additions', []):
        if addition.get('deferred'):
            continue
        req = addition.get('requiresLocale')
        if req and not (locale or '').lower().startswith(req.lower()):
            continue
        if rng.random() >= float(addition.get('prob') or 0):
            continue
        kind = addition.get('kind')
        if kind == 'bundle':
            add(addition.get('voices'))
        elif kind == 'alacarte':
            sizes = addition.get('sizes') or [{'n': 1, 'w': 1}]
            k = int(_weighted_pick(rng, sizes)['n'])
            for e in _weighted_sample(rng, addition.get('voices') or [], k, lambda x: 1.0):
                if e not in seen:
                    seen.add(e)
                    # a downloaded voice sits in its alphabetical place
                    idx = next((i for i, v in enumerate(out) if v.lower() > e.lower()), len(out))
                    out.insert(idx, e)
        elif kind == 'groups' and packs:
            eligible = [g for g in addition.get('groups') or [] if g in packs and g not in chosen]
            if not eligible:
                continue
            k = int(_weighted_pick(rng, addition['sizes'])['n']) if addition.get('sizes') else len(eligible)
            for g in _weighted_sample(rng, eligible, k, lambda g: float(packs[g].get('weight') or 0.01)):
                chosen.add(g)
                take_pack(packs[g])

    selected = [_split_voice_entry(e) for e in out + legacy]
    if not selected:
        return []

    voices: List[Dict[str, Any]] = [
        {
            'name': name,
            'lang': lang,
            'voiceUri': _voice_uri(os_key, name, lang),
            'isDefault': False,
            'isLocalService': vtype == 'local',
        }
        for (name, lang, vtype) in selected
    ]

    # macOS marks its system voice default (Samantha on an English system:
    # stock Firefox 152 on macOS 14, 15, 26 and 27, measured 2026-10-26).
    # Other system languages are unmeasured; they keep Samantha, since Firefox
    # always marks one voice on macOS. Windows (SAPI) and Linux mark none.
    system_voice = (manifest.get('systemVoice') or {}).get('default')
    for voice in voices:
        if voice['name'] == system_voice:
            voice['isDefault'] = True
            break
    return voices


def _normalize_preset_voices(
    voices: Any, target_os: str
) -> List[Dict[str, Any]]:
    """Coerce a preset's `speechVoices` into MaskConfig voice objects.

    Presets historically store voices as "Name:lang:type" strings, which the
    C++ MaskConfig::MVoices() silently drops (it needs full objects). Convert
    them; pass through entries that are already objects.
    """
    os_key = OS_KEYS.get(target_os, 'mac')
    result: List[Dict[str, Any]] = []
    for entry in voices:
        if isinstance(entry, dict):
            result.append(entry)
            continue
        last = entry.rfind(':')
        if last < 0:
            continue
        vtype = entry[last + 1:]
        before = entry[:last]
        langsep = before.rfind(':')
        if langsep < 0:
            continue
        lang = before[langsep + 1:]
        name = before[:langsep]
        if not name or not lang:
            continue
        result.append(
            {
                'name': name,
                'lang': lang,
                'voiceUri': _voice_uri(os_key, name, lang),
                'isDefault': False,
                'isLocalService': vtype == 'local',
            }
        )
    if result and not any(v['isDefault'] for v in result):
        result[0]['isDefault'] = True
    return result


def host_cpu_count() -> Optional[int]:
    """Logical CPUs this process may actually run on (cgroup/affinity aware)."""
    try:
        return len(os.sched_getaffinity(0)) or None  # type: ignore[attr-defined]
    except (AttributeError, OSError):
        return os.cpu_count()


# Core counts real desktop machines ship with, from the recorded presets. 2 is
# excluded although the scraped corpus has it: no Apple Silicon part has fewer
# than 8 cores, so 2 beside the common "Apple M1" renderer is a machine that
# does not exist. A host outside the table is snapped into it.
PLAUSIBLE_CORE_COUNTS = tuple(LAUNCHER_CONSTANTS['plausibleCoreCounts'])


def _snap_core_count(n: int) -> int:
    """`n` snapped DOWN into PLAUSIBLE_CORE_COUNTS; the floor is the table's even on a 1-3 core host."""
    return max((c for c in PLAUSIBLE_CORE_COUNTS if c <= n), default=PLAUSIBLE_CORE_COUNTS[0])


def reported_core_count(config: Dict[str, Any], user_set: bool, pin_cpu_cores: bool) -> Optional[int]:
    """The navigator.hardwareConcurrency this launch reports whatever it draws, or
    None when the drawn count stays: fix_hardware_concurrency, asked before the draw."""
    if user_set:
        return config.get('navigator.hardwareConcurrency')
    from .cpu_affinity import supported

    n = host_cpu_count()
    return None if not n or (pin_cpu_cores and supported()) else _snap_core_count(n)


def fix_hardware_concurrency(
    config: Dict[str, Any], can_pin: Optional[bool] = None, target_os: Optional[str] = None
) -> None:
    """navigator.hardwareConcurrency = the host's parallelism, snapped DOWN
    into PLAUSIBLE_CORE_COUNTS.

    A drawn value that differs from the machine the browser runs on is
    measurable from a page: timing N parallel workers reveals how many cores
    are really usable, and both "more usable than reported" and "fewer usable
    than reported" are flagged by WebCPU-style checks (sundial "CPU: reported
    vs measured cores"; daijro/camoufox#442 for the drift across launches).
    So the drawn value is discarded, not clamped: min(drawn, host) still lets
    a draw of 2 be measured as 16.

    Stock Firefox 152 reports the true count in a normal window (capped by
    dom.maxHardwareConcurrency = 128; measured 2026-09-14: 16-thread Linux and
    Windows hosts -> 16, a 10-core Mac mini -> 10). Its 8/4 tiering
    (RFPTarget NavigatorHWConcurrencyTiered: >= 8 -> 8, else 4) applies only
    with fingerprinting protection on, i.e. private windows and ETP strict,
    and resistFingerprinting hardcodes 4 (8 on macOS) -- neither is a normal
    window's behaviour, so nothing is rounded here beyond the table snap.
    The two tails (host > 20 or < 4) are the residual where reported and
    measurable can disagree; closing them needs CPU affinity pinning, not a
    launcher value. A caller that sets navigator.hardwareConcurrency
    themselves is left alone (see the _user_set_navigator guard).
    """
    n = host_cpu_count()
    if not n:
        return
    # The fingerprint's own value survives when the browser can be pinned to
    # that many cores (cpu_affinity: Linux, Windows): reported and measurable
    # then agree by construction, and the identity keeps its diversity. A draw
    # the host cannot honour (more cores than it has), a host that cannot pin
    # (macOS), or pin_cpu_cores left off -- the default since 2026-09-17 --
    # falls back to the snapped host count, which is equally coherent.
    from .cpu_affinity import supported as _can_pin

    # can_pin=False: the caller launches the browser itself and nothing will
    # pin it (launch_server, launch_options used directly), so a kept draw
    # would be measured as the host count. None: whatever the host supports.
    pinnable = _can_pin() and can_pin is not False

    cap = int(n)
    drawn = config.get('navigator.hardwareConcurrency')
    if pinnable and isinstance(drawn, int) and drawn >= 1:
        # The draw is kept for diversity, snapped down into the table and capped
        # by the host so pinning can honour it.
        target = min(drawn, cap)
        # A count only Intel reports is no count for a CPU the caller named that is not Intel.
        arch, maker = config.get('cpu:arch'), config.get('cpu:manufacturer')
        # Nor is one no Mac reports a count for a Mac.
        allowed = [
            c for c in PLAUSIBLE_CORE_COUNTS
            if c <= target and cores_fit_cpu(c, arch, maker) and cores_fit_os(c, target_os)
        ]
        # The floor is the table's even on a 1-3 core host: reporting the host's
        # own 1, 2 or 3 would contradict the drawn GPU (see the table above).
        config['navigator.hardwareConcurrency'] = (
            allowed[-1] if allowed else PLAUSIBLE_CORE_COUNTS[0]
        )
        return
    config['navigator.hardwareConcurrency'] = _snap_core_count(cap)


def warn_apple_silicon_over_host(
    config: Dict[str, Any], target_os: str, caller_keys: AbstractSet[str], gpu_drawn: bool,
    i_know_what_im_doing: Optional[bool],
) -> None:
    """Warn when an Apple Silicon Mac claims more cores than a page can measure
    here: it has 8 at the least, whatever the host (#711). `gpu_drawn`: nothing
    named or claimed the identity's GPU, so an x86 cpu can still be asked for."""
    claimed, usable = config.get('navigator.hardwareConcurrency'), host_cpu_count()
    if (
        target_os != 'mac' or config.get('cpu:arch') != 'arm' or 'navigator.hardwareConcurrency' in caller_keys
        or not usable or not isinstance(claimed, int) or claimed <= usable
    ):
        return
    # Below the table's floor an x86 identity claims more than the host has too.
    hint = ' ' + WARNINGS_DATA['apple_silicon_cores_x86'] if gpu_drawn and usable >= PLAUSIBLE_CORE_COUNTS[0] else ''
    LeakWarning.warn('apple_silicon_cores', i_know_what_im_doing, claimed=claimed, usable=usable, hint=hint)


def core_count_note(
    user_set: bool, pin_cpu_cores: bool, machine: str = 'an AMD CPU', other: str = 'pass an Intel cpu'
) -> str:
    """Where navigator.hardwareConcurrency came from and what changes it, for a
    refusal that names the count. `machine` is what has to report it and `other`
    what else to pass. Mirrors fix_hardware_concurrency."""
    from .cpu_affinity import supported

    if user_set:
        return f'You set that count; set one {machine} reports, or {other}.'
    if not supported():
        fix = f'This host cannot pin the browser to fewer cores, so {other} (or none)'
    elif pin_cpu_cores:
        return f'pin_cpu_cores kept the count this identity drew; {other} (or none).'
    else:
        fix = f'Pass pin_cpu_cores=True to draw a count and pin the browser to it, or {other} (or none)'
    return (
        "That is this host's logical core count: a page times parallel workers and measures it, "
        f'so the launcher reports no other. {fix}, or run on a host whose count {machine} reports.'
    )


def fix_navigator_arch(config: Dict[str, Any], target_os: str) -> None:
    """Force navigator.platform AND navigator.oscpu to match the UA's arch.

    A generated Linux fingerprint can report another arch (or OS) in
    platform/oscpu than its UA does, which CreepJS cross-checks.
    """
    if target_os != 'lin':
        return
    ua = config.get('navigator.userAgent')
    if not ua:
        return
    target = ''
    if 'Linux x86_64' in ua:
        target = 'Linux x86_64'
    elif 'Linux i686' in ua:
        target = 'Linux i686'
    if not target:
        return
    if config.get('navigator.platform') != target:
        config['navigator.platform'] = target
    if config.get('navigator.oscpu') != target:
        config['navigator.oscpu'] = target


# Intel's share of the x86 desktop CPUs running Firefox: the Firefox Public Data
# Report's CPU vendor dataset for the week of 2026-11-02 counts Intel 76.86%,
# AMD 17.61%, Apple 5.04% (data.firefox.com/dashboard/hardware), so Intel is
# 76.86 / (76.86 + 17.61) of the x86 machines. The dataset has no per-OS split.
X86_INTEL_SHARE: float = LAUNCHER_CONSTANTS['x86IntelShare']


def claimed_cpu_arch(config: Dict[str, Any], target_os: str) -> str:
    """The CPU architecture the identity claims: its cpu:arch, else the one its GPU or core count implies, else x86."""
    return config.get('cpu:arch') or hardware_cpu(config, target_os)[0] or 'x86'


def cpu_mismatch(cpu_arch: str, why: str) -> ValueError:
    return ValueError(
        f'This browser computes as an {cpu_arch} CPU (its launch\'s general.cpu_identity), so its contexts '
        f'must claim one, and {why}. Launch a separate browser for an identity with another CPU.'
    )


def set_cpu_default(config: Dict[str, Any], target_os: str, salt: int = 0) -> None:
    """Fill in the identity's CPU (cpu:arch, cpu:manufacturer).

    The CPU shows in values a page computes, not in anything Firefox reports:
    canvas pixels, Web Audio samples, encoded Opus, relaxed-SIMD wasm and NaN
    signs differ between x86-64 and ARM64, and canvas and Opus between Intel's
    and AMD's RCPPS/RSQRTPS (coherence.py). The GPU decides what it can (an
    Apple GPU is an Apple ARM CPU, an Intel iGPU or Intel Mac an Intel one, a
    Radeon iGPU an AMD one), then a core count only Intel ships; any other x86
    identity's vendor is drawn at Firefox's own x86 split, seeded by the
    identity. An ARM identity whose GPU names no single SoC maker keeps its
    manufacturer unset: every ARM64 CPU computes alike. Run after the GPU and
    navigator.hardwareConcurrency are final. Keys the caller set are kept.
    """
    maker = hardware_cpu(config, target_os)[1]
    arch = claimed_cpu_arch(config, target_os)
    config.setdefault('cpu:arch', arch)
    if 'cpu:manufacturer' in config or arch != config['cpu:arch']:
        return
    if not maker and arch == 'x86':
        draw = Random(identity_seed(config, salt) ^ 0xC9D0).random()
        maker = 'intel' if draw < X86_INTEL_SHARE else 'amd'
    if maker:
        config['cpu:manufacturer'] = maker


# What Firefox's baseline fingerprinting protection, on by default, reports in
# place of the device's values (RFPTargetsDefaultBaseline.inc), and the browser
# applies it to the spoofed ones for the claimed OS: the available screen is
# the whole screen less a fixed taskbar (nsRFPService::GetSpoofedScreenAvailSize),
# and more than one touch point reads as 5 (CollapseMaxTouchPoints).
BASELINE_TASKBAR_HEIGHT: Dict[str, int] = LAUNCHER_CONSTANTS['baselineTaskbarHeight']
BASELINE_MULTI_TOUCH_POINTS: int = LAUNCHER_CONSTANTS['baselineMultiTouchPoints']


def follow_baseline_protection(config: Dict[str, Any], target_os: str) -> None:
    """Claim the available screen and touch points the browser will report.
    clamp_window_dimensions then fits the window inside that screen."""
    width, height = config.get('screen.width'), config.get('screen.height')
    if width and height:
        config['screen.availWidth'] = width
        config['screen.availHeight'] = max(1, height - BASELINE_TASKBAR_HEIGHT[target_os])
    if (config.get('navigator.maxTouchPoints') or 0) > 1:
        config['navigator.maxTouchPoints'] = BASELINE_MULTI_TOUCH_POINTS


def window_frame(
    claimed_os: str, headless: bool, virtual_display: bool, maximized: bool
) -> Tuple[int, int]:
    """(width, height) a launch's windows add around the viewport. claimed_os is the
    launch's: the widget is process-wide, so every context has it (#882)."""
    table = LAUNCHER_CONSTANTS['windowFrame']
    if headless:
        frame = table['headless']['linMaximized' if claimed_os == 'lin' and maximized else claimed_os]
    elif virtual_display:
        frame = table['virtualDisplay']
    elif sys.platform == 'win32':
        frame = table['windowsHost'][claimed_os]
    else:
        # A desktop's window manager or a macOS host decides it: not known here.
        frame = table['largest']
    return frame[0], frame[1]


def fill_window_size(
    config: Dict[str, Any], target_os: str,
    max_width: Optional[int] = None, max_height: Optional[int] = None,
    keep_viewport: bool = False,
) -> None:
    """Give a missing window.outer* the available screen the browser will report,
    no larger than max_*: a preset records no window, so it would open at
    browser-init.patch's 1280x1040 on any screen (#671). keep_viewport leaves an
    axis unset when it cannot hold window.inner* plus the chrome, so no launch is
    refused over a size nobody set."""
    for axis, taken, chrome, cap in (
        ('Width', 0, 0, max_width),
        ('Height', BASELINE_TASKBAR_HEIGHT[target_os], BROWSER_CHROME_HEIGHT, max_height),
    ):
        if config.get(f'window.outer{axis}') is not None:
            continue
        screen = config.get(f'screen.{axis.lower()}')
        # A caller's screen.* can be smaller than the recorded screen.avail*
        bounds = [b for b in (config.get(f'screen.avail{axis}'), screen and max(1, screen - taken)) if b]
        if not bounds:
            continue
        size = min(bounds + [cap] if cap else bounds)
        inner = keep_viewport and config.get(f'window.inner{axis}')
        if not (inner and inner + chrome > size):
            config[f'window.outer{axis}'] = size


_DPR1_SCREENS: Dict[Tuple[Path, str], List[Dict[str, Any]]] = {}


def _real_dpr1_screens(target_os: str, ff_version: Optional[Any] = None) -> List[Dict[str, Any]]:
    """Screen blocks from the bundled presets whose devicePixelRatio is ~1.

    These are scraped from real browsers, so they are by construction resolutions
    that real devices report AT dpr=1 -- exactly the claim we need to make.
    Deliberately not a hand-written table: it would drift from reality, and the
    data already ships.

    Keyed by the resolved presets FILE, not just the OS: the pre-v150 bundle has no
    dpr~1 entries for ANY of the three OSes (macos 0/30, windows 0/75, linux 0/18), so
    this is inert below ff 150 and caching on the OS alone would let that empty result
    poison a later ff_version's.
    """
    cache_key = (_select_presets_file(ff_version), _OS_TO_PRESET_KEY.get(target_os, target_os))
    if cache_key not in _DPR1_SCREENS:
        presets = load_presets(ff_version) or {}
        _DPR1_SCREENS[cache_key] = [
            s
            for s in (p.get('screen', {}) for p in presets.get('presets', {}).get(cache_key[1], []))
            if s.get('width')
            and s.get('devicePixelRatio')
            and abs(s['devicePixelRatio'] - 1) < 0.02
        ]
    return _DPR1_SCREENS[cache_key]


def resample_screen_for_dpr1(
    config: Dict[str, Any], target_os: str, source_dpr: Optional[float],
    ff_version: Optional[Any] = None, rng: Optional[Random] = None,
) -> None:
    """Replace a scaled-display screen with one real devices report at dpr=1.

    BrowserForge picks screen dimensions as CSS pixels *for a specific*
    devicePixelRatio -- macOS `960x540 @ dpr 2` describes a real 1920x1080 Retina
    panel. That dpr never reaches the config (there is no window.devicePixelRatio
    key), and headless Firefox reports dpr=1 because there is no display, so the
    page sees `960x540 @ dpr 1`: a size no device ships at 1x. Systematic rather
    than one bad resolution -- 84% of macOS, 48% of linux and 37% of windows
    fingerprints are sampled for dpr != 1.

    Scaling back to the physical panel (960x540@2 -> 1920x1080) was measured and
    rejected: it only moved 3/8 -> 4/8 macOS values onto real 1x resolutions,
    because it introduces the opposite implausibility (3456x2234 and 5120x2880 are
    Retina panels that only ever run at 2x). Drawing from screens observed at dpr~1
    is correct by construction instead.

    Only meaningful when the run will report dpr=1; the caller decides that.
    Only the screen size is swapped: the available screen follows the browser's
    baseline protection (follow_baseline_protection), which runs afterwards.
    Forcing window.devicePixelRatio to match instead is NOT viable -- it patches the
    JS getter while matchMedia keeps reporting the host DPI, a page-verifiable
    split-brain that is strictly worse (see browser/tests/build-tester/observer/probe_split.py).
    """
    if not source_dpr or abs(source_dpr - 1) < 0.02:
        return
    if config.get('screen.width') is None or config.get('screen.height') is None:
        return
    pool = _real_dpr1_screens(target_os, ff_version)
    if not pool:
        return  # no bundled presets: leave the config as-is rather than invent one
    # Seeded by the caller for a pinned identity, so it reproduces (identity_seed).
    screen = (rng or Random()).choice(pool)  # nosec - cosmetic variety, not a security decision
    config['screen.width'] = screen['width']
    config['screen.height'] = screen['height']


def clamp_window_dimensions(
    config: Dict[str, Any],
    max_outer_height: Optional[int] = None,
    max_outer_width: Optional[int] = None,
) -> None:
    """Enforce inner <= outer <= avail <= screen on BOTH axes, and
    outer <= max_outer_* (what the monitor and its visible frame hold, #514).

    The browser faithfully reports whatever we inject, so a generated
    fingerprint that ships e.g. outerWidth > screen.width or innerWidth >
    outerWidth leaks as an impossible geometry. Shrink each level down to its
    container, preserving the chrome delta between outer and inner where
    possible.
    """
    for axis in ('Width', 'Height'):
        screen = config.get(f'screen.{axis.lower()}')
        avail = config.get(f'screen.avail{axis}')
        outer = config.get(f'window.outer{axis}')
        inner = config.get(f'window.inner{axis}')

        # avail must not exceed screen
        if screen and avail and avail > screen:
            config[f'screen.avail{axis}'] = screen
        avail_clamped = config.get(f'screen.avail{axis}', screen)

        # outer must not exceed avail (or screen if avail is unknown)
        outer_cap = avail_clamped if avail_clamped is not None else screen
        limit = max_outer_height if axis == 'Height' else max_outer_width
        if limit:
            outer_cap = min(outer_cap, limit) if outer_cap else limit
        if outer and outer_cap and outer > outer_cap:
            chrome = max(0, outer - inner) if inner else 0
            config[f'window.outer{axis}'] = outer_cap
            if inner:
                config[f'window.inner{axis}'] = max(1, outer_cap - chrome)

        # inner must not exceed outer
        outer_clamped = config.get(f'window.outer{axis}', outer)
        inner_now = config.get(f'window.inner{axis}')
        if inner_now and outer_clamped and inner_now > outer_clamped:
            config[f'window.inner{axis}'] = outer_clamped


def clamp_screen_to_display(
    config: Dict[str, Any],
    max_width: Optional[int],
    max_height: Optional[int],
    measured: bool = False,
) -> None:
    """Shrink screen.width/height down to the bounds of the real display.

    The Screen bound passed to generate_fingerprint() is dropped when the model
    has nothing that fits it, and a preset or a caller's fingerprint is not
    bounded at all. CamoufoxWindow.sys.mjs resizes the real chrome window to window.outerWidth/outerHeight, so an unbounded value
    renders past the edge of the monitor (daijro/camoufox#499).

    With measured bounds (the monitor, not a caller's screen=), the screen is
    left alone on a portrait or square monitor, and where shrinking would leave
    it too narrow for a desktop (#699, #700). Only the window has to fit then. A
    landscape screen cut on a landscape monitor stays landscape.

    Keeps the taskbar delta (screen - avail) intact. Callers must run
    clamp_window_dimensions afterwards to cascade the new bounds down to
    avail/outer/inner.
    """
    caps = (('width', max_width), ('height', max_height))
    if measured:
        if max_width and max_height and max_height >= max_width:
            return
        width = config.get('screen.width')
        if width and min(width, max_width or width) < MIN_DESKTOP_SCREEN_WIDTH:
            return
    for axis, cap in caps:
        screen = config.get(f'screen.{axis}')
        if not (screen and cap) or screen <= cap:
            continue
        avail_key = 'screen.availWidth' if axis == 'width' else 'screen.availHeight'
        avail = config.get(avail_key)
        config[f'screen.{axis}'] = cap
        if avail:
            config[avail_key] = max(1, cap - max(0, screen - avail))


def clamp_window_position(
    config: Dict[str, Any], max_width: Optional[int] = None, max_height: Optional[int] = None,
) -> None:
    """Keep the window box inside the screen: 0 <= screenX/Y <= screen - outer,
    and inside the monitor's max_*: CamoufoxWindow.sys.mjs moves the real
    window there.

    A generated screenX/screenY is consistent with the screen it was generated
    against, so clamp_screen_to_display invalidates it. A window
    positioned partly off its own reported screen is an impossible geometry.
    """
    for axis, pos_key, cap in (
        ('Width', 'window.screenX', max_width), ('Height', 'window.screenY', max_height),
    ):
        screen = config.get(f'screen.{axis.lower()}')
        screen = min(screen, cap) if screen and cap else screen
        outer = config.get(f'window.outer{axis}')
        pos = config.get(pos_key)
        if pos is None or not (screen and outer):
            continue
        config[pos_key] = max(0, min(pos, screen - outer))


def set_media_devices_defaults(config: Dict[str, Any], salt: int = 0) -> None:
    """Give the identity a plausible set of media devices.

    The patched media backend (media-device-spoofing.patch) enumerates and
    captures exactly the devices described by mediaDevices:{enabled, micros,
    webcams, speakers} and the aligned mediaDevices:{microphone,webcam,
    speaker}{Labels,Groups} lists, and Firefox's own pre-/post-grant exposure
    rules apply to them. Nothing is drawn when the caller already set any
    mediaDevices: key.
    """
    if any(k.startswith('mediaDevices:') for k in config):
        return
    # Before any getUserMedia grant Firefox exposes at most ONE device per
    # input kind and no audiooutput; after a grant it lists every device with
    # the OS's own labels ("Microphone Array (Realtek(R) Audio)", "MacBook Pro
    # Microphone", "Built-in Audio Analog Stereo"...). Draw a whole machine's
    # worth from the common desktop population for the claimed OS
    # (media-devices.json), seeded by the identity so the same identity
    # always reports the same devices. The browser applies the stock
    # pre-/post-grant exposure rules to this list.
    plat = str(config.get('navigator.platform', ''))
    if plat.startswith('Win'):
        os_key = 'win'
    elif plat.startswith('Mac'):
        os_key = 'mac'
    else:
        os_key = 'lin'
    config.update(draw_media_devices(os_key, identity_seed(config, salt)))


_MEDIA_DEVICES_CACHE: Optional[Dict[str, Any]] = None


def _load_media_devices() -> Dict[str, Any]:
    """Per-OS catalogue of common sound cards / headsets / display audio /
    cameras with their post-grant labels (media-devices.json)."""
    global _MEDIA_DEVICES_CACHE
    if _MEDIA_DEVICES_CACHE is None:
        path = os.path.join(os.path.dirname(__file__), 'media-devices.json')
        with open(path, 'rb') as f:
            _MEDIA_DEVICES_CACHE = json.loads(f.read())
    return _MEDIA_DEVICES_CACHE


def _weighted_choice(rng: Random, items: List[Dict[str, Any]]) -> Dict[str, Any]:
    total = float(sum(item.get('w', 1) for item in items))
    r = rng.random() * total
    for item in items:
        r -= item.get('w', 1)
        if r < 0:
            return item
    return items[-1]


# Share of machines with no microphone at all (a desktop tower with only a
# line-out) and with a built-in camera, per OS. macOS is modelled by the
# machine line itself (Mac mini / Mac Studio have neither).
_MEDIA_P_NO_MIC = {'win': 0.08, 'mac': 0.0, 'lin': 0.20}
_MEDIA_P_BUILTIN_CAM = {'win': 0.78, 'mac': 0.0, 'lin': 0.45}


def draw_media_devices(os_key: str, seed: Optional[int]) -> Dict[str, Any]:
    """Draw one machine's media devices for `os_key` ('win'|'mac'|'lin').

    Returns the mediaDevices:* config keys: counts plus aligned label and
    group lists. Devices of one piece of hardware (a sound card's microphone
    and speakers, a webcam and its microphone) share a group, as their
    groupId does on a real machine; Linux additionally lists the PulseAudio
    "Monitor of ..." source of every output as a microphone, as Firefox does.
    """
    rng = _rng(seed)
    cat = _load_media_devices().get(os_key) or _load_media_devices()['win']
    mics: List[Tuple[str, str]] = []
    outs: List[Tuple[str, str]] = []
    cams: List[Tuple[str, str]] = []
    counter = [0]

    def group() -> str:
        counter[0] += 1
        return f'hw-{counter[0]}'

    def add(item: Dict[str, Any], grp: str) -> None:
        for m in item.get('mics', []):
            mics.append((m, grp))
        for o in item.get('outs', []):
            outs.append((o, grp))
        if item.get('cam'):
            cams.append((item['cam'], group()))

    # 1. the machine's own sound card (+ built-in camera on macOS models)
    card = _weighted_choice(rng, cat['cards'])
    no_mic = rng.random() < _MEDIA_P_NO_MIC.get(os_key, 0.0)
    card_grp = group()
    if no_mic:
        add({**card, 'mics': []}, card_grp)
    else:
        add(card, card_grp)
    # 2. a built-in laptop camera (Windows/Linux); rare on a mic-less tower
    p_cam = _MEDIA_P_BUILTIN_CAM.get(os_key, 0.0)
    if rng.random() < (p_cam * 0.3 if no_mic else p_cam):
        builtin = [c for c in cat['cameras'] if not c.get('mic')]
        if builtin:
            cams.append((_weighted_choice(rng, builtin)['cam'], group()))
    # 3. a headset / USB microphone
    if rng.random() < cat.get('p_headset', 0.0):
        add(_weighted_choice(rng, cat['headsets']), group())
    # 4. display audio (HDMI/DP) -- occasionally a display with mic + camera
    if rng.random() < cat.get('p_display', 0.0):
        add(_weighted_choice(rng, cat['displays']), group())
    # 5. an external webcam, usually with its own microphone
    if rng.random() < cat.get('p_extra_camera', 0.0):
        external = [c for c in cat['cameras'] if c.get('mic')] or cat['cameras']
        cam = _weighted_choice(rng, external)
        grp = group()
        cams.append((cam['cam'], grp))
        if cam.get('mic'):
            mics.append((cam['mic'], grp))
    # 6. PulseAudio exposes a monitor source per output as a capture device
    if cat.get('monitor_sources'):
        for label, grp in list(outs):
            mics.append((f'Monitor of {label}', grp))

    return {
        'mediaDevices:enabled': True,
        'mediaDevices:micros': len(mics),
        'mediaDevices:webcams': len(cams),
        'mediaDevices:speakers': len(outs),
        'mediaDevices:microphoneLabels': [m for m, _ in mics],
        'mediaDevices:microphoneGroups': [g for _, g in mics],
        'mediaDevices:webcamLabels': [c for c, _ in cams],
        'mediaDevices:webcamGroups': [g for _, g in cams],
        'mediaDevices:speakerLabels': [o for o, _ in outs],
        'mediaDevices:speakerGroups': [g for _, g in outs],
    }


# -- WebGL <-> screen coherence (#729) ---------------------------------------
#
# The GPU is drawn apart from the screen, so a discrete GPU can land behind a
# netbook panel. Firefox reports only a sanitized device bucket
# (dom/canvas/SanitizeRenderer.cpp), not the model, so the rule below holds only
# what is true of every part behind a bucket.

# Software rasterizers. A VM or headless host reports whatever resolution the
# window manager hands it, so no screen constrains them -- and the sampler
# must never come to *prefer* them, because a software renderer is a far
# stronger "this is a bot" signal than any GPU/screen mismatch.
_SOFTWARE_RENDERERS: Tuple[str, ...] = (
    'llvmpipe',
    'Microsoft Basic Render Driver',
    'SwiftShader',
    'Generic Renderer',
)

# Discrete NVIDIA, plus the AMD R5/R7/R9/RX/Vega bucket. Every other GPU
# Firefox reports reaches down into netbook territory and gets no floor at all:
# the "Intel(R) HD Graphics" bucket swallows the GMA 3150 netbook chipset,
# "Radeon HD 3200 Graphics" is Gecko's catch-all for a bare "AMD"/"Radeon"
# (the C-50/E-350 netbook APUs included), and Apple silicon drives arbitrary
# external monitors from a Mac mini or Mac Studio.
_DISCRETE_GPU_BUCKETS: FrozenSet[str] = frozenset(
    {
        'GeForce 8800 GTX',
        'GeForce GTX 480',
        'GeForce GTX 980',
        'Radeon R9 200 Series',
    }
)

# Discrete GPUs did not ship in netbooks, and netbook panels topped out at
# 1024x600. That is the whole of the claim.
#
# It is an area rather than a width x height pair because real panels do not
# dominate one another: 1280x800 and 1366x768 are both ordinary laptop
# screens, and a per-axis floor taken from either one rejects the other. A
# 1366x768 laptop with a discrete GPU is common hardware, not a tell.
_NETBOOK_MAX_PIXELS = 1024 * 600

# The three shapes SanitizeRenderer wraps a device bucket in.
_ANGLE_D3D_RE = re.compile(r'^ANGLE \([^,]*, (.*?) Direct3D.*\)$')
_ANGLE_VULKAN_RE = re.compile(r'^ANGLE \((.*)\) on Vulkan$')
_PCIE_SSE2_RE = re.compile(r'^(.*)/PCIe?/SSE2$')


def _renderer_bucket(renderer: str) -> str:
    """Reduce a reported renderer to Gecko's sanitized device bucket.

    "ANGLE (NVIDIA, NVIDIA GeForce GTX 980 Direct3D11 vs_5_0 ps_5_0), or
    similar" (Windows), "NVIDIA GeForce GTX 980/PCIe/SSE2" (Linux proprietary
    driver) and "GeForce GTX 980, or similar" (nouveau, which loses the vendor
    prefix) are one GPU class in three spellings. Without this they land on
    three different rules, or none.
    """
    core = renderer.removesuffix(', or similar')
    match = _ANGLE_D3D_RE.match(core) or _ANGLE_VULKAN_RE.match(core)
    if match:
        core = match.group(1)
    match = _PCIE_SSE2_RE.match(core)
    if match:
        core = match.group(1)
    # SanitizeRenderer re-adds the "NVIDIA " prefix only when the raw string
    # carried it, so one bucket arrives both with and without it.
    return core.removeprefix('NVIDIA ')


# The smallest screen mainstream hardware still ships. Netbook-era geometry is a
# tell on its own, whatever GPU sits behind it.
MODERN_SCREEN_FLOOR: Tuple[int, int] = (1366, 768)
# A Mac has no 1366-wide panel. 1280x800 is the smallest screen fpgen records for
# Firefox on macOS, with 1280x832 and 1296x810 above it.
MAC_SCREEN_FLOOR: Tuple[int, int] = (1280, 800)


def raise_screen_to_modern_floor(config: Dict[str, Any], target_os: str) -> None:
    """Lift netbook-era screen geometry to something current hardware reports.

    Panels like 1024x600 left production a decade and a half ago, so the
    screen is what has to move: no GPU choice makes that profile look current.

    Keeps the screen-to-avail gap intact; the window box is reconciled by
    clamp_window_dimensions and clamp_window_position, which run after this.
    Call BEFORE clamp_screen_to_display so a smaller real monitor
    still wins.
    """
    min_w, min_h = MAC_SCREEN_FLOOR if target_os == 'mac' else MODERN_SCREEN_FLOOR
    sw = config.get('screen.width')
    sh = config.get('screen.height')
    if not (sw and sh) or (sw >= min_w and sh >= min_h):
        return

    # Measure the gaps before mutating, or they get folded into themselves.
    aw = config.get('screen.availWidth')
    ah = config.get('screen.availHeight')
    gap_w = sw - aw if aw else None
    gap_h = sh - ah if ah else None

    # A Mac takes the recorded screen whole: lifting one axis alone makes a size
    # no Mac reports.
    new_w, new_h = (min_w, min_h) if target_os == 'mac' else (max(sw, min_w), max(sh, min_h))
    config['screen.width'] = new_w
    config['screen.height'] = new_h
    if gap_w is not None:
        config['screen.availWidth'] = max(1, new_w - max(0, gap_w))
    if gap_h is not None:
        config['screen.availHeight'] = max(1, new_h - max(0, gap_h))


def is_software_renderer(renderer: Optional[str]) -> bool:
    """Whether `renderer` is a software rasterizer rather than real hardware."""
    return bool(renderer) and any(name in renderer for name in _SOFTWARE_RENDERERS)


def gpu_screen_is_plausible(
    renderer: Optional[str], width: Optional[int], height: Optional[int]
) -> bool:
    """Whether `renderer` is a GPU that plausibly drives a `width` x `height` screen.

    Unconstrained buckets and software rasterizers pass. The set only names
    buckets whose floor holds for every part behind them, so anything absent
    from it is genuinely unconstrained rather than merely unrecognised.
    """
    if not renderer or not width or not height:
        return True
    if is_software_renderer(renderer):
        return True
    if _renderer_bucket(renderer) not in _DISCRETE_GPU_BUCKETS:
        return True
    return width * height > _NETBOOK_MAX_PIXELS


def _select_presets_file(ff_version: Optional[Any] = None) -> Path:
    """Pick the bundled-presets file appropriate for a given Firefox version.

    For Firefox >= PRESETS_V150_MIN_FF, prefer the v150 bundle (real
    fingerprints scraped from contemporary browsers); otherwise fall back to
    the original bundle.
    """
    try:
        major = int(str(ff_version).split('.', 1)[0]) if ff_version else 0
    except (ValueError, TypeError):
        major = 0
    if major >= PRESETS_V150_MIN_FF and PRESETS_V150_FILE.exists():
        return PRESETS_V150_FILE
    return PRESETS_FILE


def load_presets(ff_version: Optional[Any] = None) -> Optional[Dict]:
    """Load bundled fingerprint presets from JSON file."""
    path = _select_presets_file(ff_version)
    if path in _PRESETS_CACHE:
        return _PRESETS_CACHE[path]
    if not path.exists():
        return None
    with open(path, encoding='utf-8') as f:
        _PRESETS_CACHE[path] = json.load(f)
    return _PRESETS_CACHE[path]


# Map OS names to preset keys
_OS_TO_PRESET_KEY = {
    'windows': 'windows',
    'macos': 'macos',
    'linux': 'linux',
    'win': 'windows',
    'mac': 'macos',
    'lin': 'linux',
}


_PRESET_KEY_TO_WEBGL_OS = {'macos': 'mac', 'windows': 'win', 'linux': 'lin'}


def _webgl_samplable(preset_key: str, preset: Dict) -> bool:
    """Whether launch_options can give this preset's GPU WebGL parameters."""
    webgl = preset.get('webgl') or {}
    vendor, renderer = webgl.get('unmaskedVendor'), webgl.get('unmaskedRenderer')
    if not (vendor and renderer):
        return True  # nothing pinned; a GPU is drawn for it
    from .webgl import firefox_gpus  # webgl imports this module

    return (vendor, renderer) in firefox_gpus(_PRESET_KEY_TO_WEBGL_OS.get(preset_key, preset_key))


def get_random_preset(
    os: Optional[str] = None,
    ff_version: Optional[Any] = None,
) -> Optional[Dict]:
    """
    Get a random preset for the given OS.
    Returns None if no presets are available.
    """
    presets = load_presets(ff_version)
    if not presets:
        return None

    all_os_keys = ['macos', 'windows', 'linux']

    if os:
        # Presets are keyed by Camoufox OS name
        if isinstance(os, (list, tuple)):
            os_keys = [OS_NAMES.get(o, o) for o in os]
        else:
            os_keys = [OS_NAMES.get(os, os)]
    else:
        os_keys = all_os_keys

    # Collect all matching presets. A preset whose GPU has no recorded WebGL
    # parameters would make launch_options raise, so it is never drawn (#169).
    candidates: List[Dict] = []
    for key in os_keys:
        candidates.extend(
            p for p in presets.get('presets', {}).get(key, []) if _webgl_samplable(key, p)
        )

    if not candidates:
        return None

    return choice(candidates)  # nosec


# Tokens that name the machine rather than the platform: Firefox leaves every one
# of them out of appVersion.
_APP_VERSION_DROPPED = ('Win64', 'x64', 'Mobile', 'Tablet')


def _app_version_from_user_agent(user_agent: str) -> Optional[str]:
    """The appVersion Firefox reports for a browser sending this user agent.

    "5.0 (<OS tokens>)": the parenthesised part of the UA without the
    architecture, the Gecko revision, or the Windows build number.
    """
    block = re.match(r'Mozilla/5\.0 \(([^)]*)\)', user_agent or '')
    if not block:
        return None
    kept = []
    for token in (part.strip() for part in block.group(1).split(';')):
        if (
            token.startswith('rv:')
            or token in _APP_VERSION_DROPPED
            or token.startswith('Linux ')
            or token.startswith('Intel Mac OS X')
        ):
            continue
        kept.append('Windows' if token.startswith('Windows') else token)
    return f"5.0 ({'; '.join(kept)})" if kept else None


def _set_app_version(config: Dict[str, Any]) -> None:
    """Set navigator.appVersion the way Firefox computes it: from the userAgent.

    Left unset, appVersion falls through to the *host's* value and contradicts
    the userAgent and platform: a Linux preset on a macOS host reported
    "5.0 (Macintosh)" beside platform "Linux x86_64". Taken from fpgen, it is a
    draw of its own, and fpgen's data pairs some Linux user agents with
    "5.0 (Windows)", which only an extension rewriting one of the two produces.
    Deriving from the UA rather than the platform keeps the distro token that 20
    of the bundled Linux presets carry ("X11; Ubuntu").
    """
    derived = _app_version_from_user_agent(config.get('navigator.userAgent', ''))
    if derived:
        config['navigator.appVersion'] = derived


def present_ubuntu_firefox(config: Dict[str, Any]) -> None:
    """A drawn Linux identity is Ubuntu's Firefox, whose fonts and voices it has
    (ci/tribal-rules.yml drawn-linux-identity-is-ubuntus-firefox).

    Call it after every seeded draw: identity_seed() hashes the user agent, so
    an earlier rewrite would move them all.
    """
    ua = str(config.get('navigator.userAgent', ''))
    ubuntu = ua.replace('(X11; Linux x86_64;', '(X11; Ubuntu; Linux x86_64;', 1)
    if ubuntu != ua:
        config['navigator.userAgent'] = ubuntu
        _set_app_version(config)


def from_preset(preset: Dict, ff_version: Optional[str] = None, salt: Optional[int] = None) -> Dict[str, Any]:
    """
    Convert a real fingerprint preset to CAMOU_CONFIG format.

    `salt` (identity_salt) keys the font/voice draws; None draws a fresh one, so
    two users of the same recorded device do not also share its font list.
    """
    if salt is None:
        salt = identity_salt()
    config: Dict[str, Any] = {}

    nav = preset.get('navigator', {})
    refuse_empty_identity({'navigator.userAgent': nav.get('userAgent')})
    if nav.get('userAgent'):
        ua = nav['userAgent']
        # Replace Firefox version in UA if ff_version is provided
        if ff_version:
            ua = re.sub(r'Firefox/\d+\.0', f'Firefox/{ff_version}.0', ua)
            ua = re.sub(r'rv:\d+\.0', f'rv:{ff_version}.0', ua)
        config['navigator.userAgent'] = ua
    if nav.get('platform'):
        config['navigator.platform'] = nav['platform']
    if nav.get('hardwareConcurrency'):
        config['navigator.hardwareConcurrency'] = nav['hardwareConcurrency']
    oscpu = nav.get('oscpu') or (oscpu_for_platform(nav['platform']) if nav.get('platform') else None)
    if oscpu:
        config['navigator.oscpu'] = oscpu
    _set_app_version(config)
    if 'maxTouchPoints' in nav:
        config['navigator.maxTouchPoints'] = nav['maxTouchPoints']

    screen = preset.get('screen', {})
    if screen.get('width'):
        config['screen.width'] = screen['width']
    if screen.get('height'):
        config['screen.height'] = screen['height']
    if screen.get('colorDepth'):
        config['screen.colorDepth'] = screen['colorDepth']
        config['screen.pixelDepth'] = screen['colorDepth']
    if screen.get('availWidth'):
        config['screen.availWidth'] = screen['availWidth']
    if screen.get('availHeight'):
        config['screen.availHeight'] = screen['availHeight']

    webgl = preset.get('webgl', {})
    if webgl.get('unmaskedVendor'):
        config['webGl:vendor'] = webgl['unmaskedVendor']
    if webgl.get('unmaskedRenderer'):
        config['webGl:renderer'] = webgl['unmaskedRenderer']

    if preset.get('timezone'):
        config['timezone'] = preset['timezone']

    target_os = platform_to_os(nav.get('platform', ''))
    preset_key = f"{config.get('navigator.userAgent')} / {config.get('webGl:renderer')}"
    fonts = _draw_fonts(
        target_os, identity_seed(config, salt),
        "the preset's recorded fonts" if preset.get('fonts') else "the browser's own fonts", preset_key,
    )
    if fonts is not None:
        config['fonts'] = fonts
    elif preset.get('fonts'):
        fonts = list(preset['fonts'])
        _ensure_marker_fonts(fonts, {
            'macos': _MACOS_MARKER_FONTS,
            'windows': _WINDOWS_MARKER_FONTS,
            'linux': _LINUX_MARKER_FONTS,
        }[target_os])
        config['fonts'] = fonts
    voices = _draw_voices(
        target_os, identity_seed(config, salt),
        "the preset's recorded voices" if preset.get('speechVoices') else "the browser's own voices", preset_key,
    )
    if voices is not None:
        config.update(voices)
    elif preset.get('speechVoices'):
        config['voices'] = _normalize_preset_voices(preset['speechVoices'], target_os)

    return config


def _draw_fonts(target_os: str, seed: int, instead: str, identity: Optional[str]) -> Optional[List[str]]:
    """The identity's font draw, or None after a FallbackWarning naming `instead`."""
    try:
        return _generate_random_font_subset(target_os, seed=seed)
    except (OSError, ValueError) as e:
        FallbackWarning.warn('Drawing the font list', instead, e, identity)
        return None


def _draw_voices(target_os: str, seed: int, instead: str, identity: Optional[str]) -> Optional[Dict[str, Any]]:
    """The identity's voice config (draw_voice_config), or None after a
    FallbackWarning naming `instead`."""
    try:
        return draw_voice_config(target_os, seed=seed)
    except (OSError, ValueError, KeyError) as e:
        FallbackWarning.warn('Drawing the speech voices', instead, e, identity)
        return None


def _build_init_script(values: Dict[str, Any]) -> str:
    """
    Builds the JavaScript init script that calls per-context window.setXxx() functions.
    These functions self-destruct after first call, so they must run via addInitScript.
    """
    import json as _json

    lines = ['(function(v) {', '  var w = window;']

    setters = [
        ('canvasSeed', 'setCanvasSeed', '{val}'),
        ('navigatorPlatform', 'setNavigatorPlatform', '{val}'),
        ('navigatorOscpu', 'setNavigatorOscpu', '{val}'),
        ('navigatorUserAgent', 'setNavigatorUserAgent', '{val}'),
        ('navigatorAppVersion', 'setNavigatorAppVersion', '{val}'),
        ('hardwareConcurrency', 'setNavigatorHardwareConcurrency', '{val}'),
        ('webglVendor', 'setWebGLVendor', '{val}'),
        ('webglRenderer', 'setWebGLRenderer', '{val}'),
        ('hevcSupport', 'setHevcSupport', '{val}'),
    ]

    for key, fn_name, _template in setters:
        val = values.get(key)
        if val is not None:
            js_val = _json.dumps(val)
            lines.append(
                f'  if (typeof w.{fn_name} === "function") w.{fn_name}({js_val});'
            )

    # Screen dimensions (requires width + height together)
    sw = values.get('screenWidth')
    sh = values.get('screenHeight')
    if sw and sh:
        lines.append(
            f'  if (typeof w.setScreenDimensions === "function") w.setScreenDimensions({sw}, {sh});'
        )
        scd = values.get('screenColorDepth')
        if scd:
            lines.append(
                f'  if (typeof w.setScreenColorDepth === "function") w.setScreenColorDepth({scd});'
            )

    # Timezone — only call setTimezone() when we have an explicit value.
    # Without this, the C++ MaskConfig fallback (from CAMOU_CONFIG set by geoip
    # in launch_options) handles timezone for both main thread and workers via
    # SetNewDocument() and TimezoneManager::GetTimezone().
    # The old fallback read system TZ and poisoned RoverfoxStorageManager,
    # preventing MaskConfig from ever being consulted.
    tz = values.get('timezone')
    if tz:
        lines.append(
            f'  if (typeof w.setTimezone === "function") w.setTimezone({_json.dumps(tz)});'
        )

    # WebRTC IP
    ip = values.get('webrtcIP')
    if ip:
        validate_ip(ip)
        fn_name = 'setWebRTCIPv4' if valid_ipv4(ip) else 'setWebRTCIPv6'
        lines.append(
            f'  if (typeof w.{fn_name} === "function") w.{fn_name}({_json.dumps(ip)});'
        )

    # Font list (comma-separated)
    font_list = values.get('fontList')
    if font_list and len(font_list) > 0:
        joined = ','.join(font_list)
        lines.append(
            f'  if (typeof w.setFontList === "function") w.setFontList({_json.dumps(joined)});'
        )

    # Speech voices: comma-separated names, or a Linux identity's
    # speech-dispatcher grid as JSON. config['voices'] holds MaskConfig voice
    # objects; extract the display name from each (tolerating a legacy list of
    # plain name strings).
    voices = values.get('speechVoices')
    if isinstance(voices, dict):
        lines.append(
            f'  if (typeof w.setSpeechVoices === "function") w.setSpeechVoices({_json.dumps(_json.dumps(voices, separators=(",", ":")))});'
        )
    elif voices and len(voices) > 0:
        names = [v['name'] if isinstance(v, dict) else v for v in voices]
        joined = ','.join(names)
        lines.append(
            f'  if (typeof w.setSpeechVoices === "function") w.setSpeechVoices({_json.dumps(joined)});'
        )

    lines.append('})();')
    return '\n'.join(lines)


def generate_context_fingerprint(
    preset: Optional[Dict] = None,
    os: Optional[str] = None,
    ff_version: Optional[str] = None,
    webrtc_ip: Optional[str] = None,
    timezone: Optional[str] = None,
    locale: Optional[str] = None,
    config_overrides: Optional[Dict[str, Any]] = None,
    webgl_config: Optional[Tuple[str, str]] = None,
    canvas_seed: bool = True,
    launch_window: Optional[Dict[str, Any]] = None,
    cpu_arch: Optional[str] = None,
    launch_cores: Optional[int] = None,
    hevc_host: Optional[str] = None,
) -> Dict[str, Any]:
    """
    Generate fingerprint values for a single per-context identity.
    Returns a dict with init_script (JS string) and context_options (Playwright options).

    By default, fpgen generates a unique synthetic fingerprint.
    Pass a preset dict to use a real fingerprint preset instead.

    Parameters:
        timezone: IANA timezone string (e.g. 'Europe/London'). When provided,
            injected into config before init_script generation. Takes priority
            over any timezone from the preset.
        locale: BCP-47 locale string (e.g. 'en-GB'). When provided, parsed via
            normalize_locale() and injected into config. Also sets
            context_options['locale'] for Playwright.
        config_overrides: Dict of CAMOU_CONFIG keys to override after config
            is built but before init_script is rendered (e.g. {'timezone': 'UTC'}).
        webgl_config: The (vendor, renderer) a drawn identity claims, instead of
            drawing one.
        canvas_seed: Draw a canvas noise seed for setCanvasSeed(). NewContext
            passes False on a browser whose canvas the RFP placeholder covers.
        launch_window: The browser's launch window, as attach_launch_window records it
            ({'outer': (w, h), 'inner': (w|None, h|None), 'screen': (w, h)}). The window is
            process-wide, so the context's viewport becomes the launch inner size (or, when
            the launch set none, the preset viewport clamped inside the launch outer window)
            and its screen is made to hold the window.
        cpu_arch: The CPU architecture the browser computes as (utils.launch_cpu_arch). A drawn
            GPU is one that sits beside it; an identity that claims another raises ValueError.
        launch_cores: The browser's navigator.hardwareConcurrency (utils.launch_core_count). The
            identity claims it, or the next lower count its machine has; None keeps its own.
        hevc_host: The host OS ('mac', 'win', 'lin') of a browser whose HEVC claim the launcher
            owns (utils.launch_hevc_host). The init script then tells the context to answer
            HEVC as the host's decoder for that OS, and as its own OS does otherwise; None
            sends nothing, so the launch's claim answers.
    """
    refuse_empty_identity(config_overrides or {})
    # Only a well-formed record counts; anything else (a mock, a half-built dict) is no record.
    if not (
        isinstance(launch_window, dict)
        and all(isinstance(launch_window.get(k), (tuple, list)) and len(launch_window[k]) == 2
                for k in ('outer', 'inner', 'screen'))
    ):
        launch_window = None
    if preset is not None:
        # Use real fingerprint preset
        config = from_preset(preset, ff_version)
        nav = preset.get('navigator', {})
        screen = preset.get('screen', {})
        webgl = preset.get('webgl', {})
    else:
        # Fall back to synthetic generation
        if os is None and cpu_arch:
            # Not at the top: camoufox.webgl imports this module.
            from .webgl import draw_os_for_cpu

            os = draw_os_for_cpu(cpu_arch)
        fp = generate_fingerprint(os=os, intel_mac=cpu_arch == 'x86')
        config = from_fpgen(fp, ff_version)
        # fpgen's Linux pool now and then pairs the Linux UA with a Windows
        # platform and oscpu. launch_options() corrects that; this path did
        # not, so ~1.6% of Linux contexts said Win32 -- and, since the OS below
        # is read from the platform, drew Windows fonts and voices as well.
        if 'Linux' in str(config.get('navigator.userAgent', '')):
            fix_navigator_arch(config, 'lin')

        # A fresh identity: every seeded draw below gets its own salt.
        _salt = identity_salt()

        os_name = platform_to_os(config.get('navigator.platform', ''))

        # fpgen.yml maps neither fonts nor voices
        if 'fonts' not in config:
            fonts = _draw_fonts(
                os_name, identity_seed(config, _salt), "the browser's launch-time fonts",
                config.get('navigator.userAgent'),
            )
            if fonts is not None:
                config['fonts'] = fonts
        if 'voices' not in config and 'voices:speechd' not in config:
            voices = _draw_voices(
                os_name, identity_seed(config, _salt), "the browser's launch-time voices",
                config.get('navigator.userAgent'),
            )
            if voices is not None:
                config.update(voices)

        if 'navigator.oscpu' not in config:
            oscpu = oscpu_for_platform(config.get('navigator.platform', ''))
            if oscpu:
                config['navigator.oscpu'] = oscpu

        # Draw the GPU and its WebGL data (fpgen.yml does not map these)
        if not config.get('webGl:vendor') or not config.get('webGl:renderer'):
            # Not at the top: camoufox.webgl imports this module.
            from .webgl import sample_webgl_for_screen, webgl_for_gpu

            _target_os = OS_KEYS.get(os or '') or OS_KEYS[platform_to_os(config.get('navigator.platform', ''))]
            # Same coherence treatment launch_options applies (#729): lift
            # netbook geometry, then keep the GPU consistent with whatever
            # screen this identity ended up with. This path has no real
            # display to reconcile against, so the floor is unconditional.
            raise_screen_to_modern_floor(config, _target_os)
            # Before the draw, so the GPU is one that sits beside these cores.
            if launch_cores:
                config['navigator.hardwareConcurrency'] = fit_core_count(
                    launch_cores, _target_os, webgl_config and webgl_config[1], cpu_arch
                )
            if webgl_config:
                webgl_fp = webgl_for_gpu(_target_os, *webgl_config)
            else:
                try:
                    webgl_fp = sample_webgl_for_screen(
                        _target_os, config.get('screen.width'), config.get('screen.height'),
                        cores=config.get('navigator.hardwareConcurrency'),
                        cpu={'cpu:arch': cpu_arch} if cpu_arch else None,
                    )
                except ValueError as exc:
                    if not cpu_arch:
                        raise
                    raise cpu_mismatch(cpu_arch, f'no {_target_os} GPU fpgen recorded can stand beside it ({exc})') from exc
            webgl_fp.pop('webGl2Enabled')
            config.update(webgl_fp)

        present_ubuntu_firefox(config)

        # Build source dicts from the fingerprint config for init_values
        nav = {
            'platform': config.get('navigator.platform'),
            'hardwareConcurrency': config.get('navigator.hardwareConcurrency'),
        }
        screen = {
            'width': config.get('screen.width'),
            'height': config.get('screen.height'),
            'colorDepth': config.get('screen.colorDepth'),
            'devicePixelRatio': None,
        }
        webgl = {
            'unmaskedVendor': config.get('webGl:vendor'),
            'unmaskedRenderer': config.get('webGl:renderer'),
        }
        preset = {'navigator': nav, 'screen': screen, 'webgl': webgl}

    # Fork-only canvas noise seed (browser/patches/canvas-spoofing.patch); neither source above carries one
    if canvas_seed:
        config.setdefault('canvas:seed', randint(1, 4_294_967_295))  # nosec

    # #164: the launch window is process-wide, so a context's screen must hold
    # it. When the drawn screen cannot, claim the launch's own screen, which
    # launch_options already made hold the window.
    if launch_window:
        ow, oh = launch_window['outer']
        sw0, sh0 = screen.get('width'), screen.get('height')
        lsw, lsh = launch_window['screen']
        if not (sw0 and sh0 and sw0 >= ow and sh0 >= oh) and lsw and lsh:
            screen = {**screen, 'width': lsw, 'height': lsh}
            config['screen.width'], config['screen.height'] = lsw, lsh

    # Inject explicit timezone/locale into config (takes priority over preset)
    if timezone:
        config['timezone'] = timezone
    if locale:
        from .locales import normalize_locale
        parsed = normalize_locale(locale)
        config['locale:language'] = parsed.language
        config['locale:region'] = parsed.region
        config['navigator.language'] = parsed.as_string
        if parsed.script:
            config['locale:script'] = parsed.script

    # Every context runs on the browser's cores (#717). Fitted again now the GPU is
    # final: an Apple Silicon one drawn beside a count below 8 starts at 8.
    if launch_cores:
        config['navigator.hardwareConcurrency'] = fit_core_count(
            launch_cores, OS_KEYS[platform_to_os(config.get('navigator.platform', ''))],
            config.get('webGl:renderer'), cpu_arch,
        )

    # Apply caller overrides before rendering init_script
    if config_overrides:
        config_overrides = dict(config_overrides)
        drop_audio_seed(config_overrides)
        config.update(config_overrides)

    if cpu_arch:
        claimed = claimed_cpu_arch(config, platform_to_os(config.get('navigator.platform', '')))
        if claimed != cpu_arch:
            raise cpu_mismatch(cpu_arch, f'this identity claims an {claimed} CPU')

    # The one zone the init script and the context options take, a preset's included.
    if config.get('timezone'):
        from .utils import validate_timezone  # utils imports this module

        validate_timezone(config['timezone'])

    # Build the values dict for the init script (works for both paths)
    init_values: Dict[str, Any] = {
        'canvasSeed': config.get('canvas:seed'),
        'navigatorPlatform': nav.get('platform'),
        'navigatorOscpu': config.get('navigator.oscpu'),
        'navigatorUserAgent': config.get('navigator.userAgent'),
        'navigatorAppVersion': config.get('navigator.appVersion'),
        # The config's: a preset's own count is in it until the launch's or an override replaces it.
        'hardwareConcurrency': config.get('navigator.hardwareConcurrency'),
        'webglVendor': webgl.get('unmaskedVendor'),
        'webglRenderer': webgl.get('unmaskedRenderer'),
        'screenWidth': screen.get('width'),
        'screenHeight': screen.get('height'),
        'screenColorDepth': screen.get('colorDepth'),
        # config's, as the context options: the argument or an override replaced the preset's there.
        'timezone': config.get('timezone'),
        'fontList': config.get('fonts'),
        'speechVoices': (
            {'speechd': config['voices:speechd']} if 'voices:speechd' in config else config.get('voices')
        ),
        'webrtcIP': webrtc_ip or '',
    }
    if hevc_host and nav.get('platform'):
        # The OS the init script states, not the `os` asked for (#739).
        context_os = OS_KEYS[platform_to_os(nav['platform'])]
        init_values['hevcSupport'] = (
            'real' if context_os == hevc_host else 'yes' if claims_hevc(context_os) else 'no'
        )

    init_script = _build_init_script(init_values)

    # Playwright context options that must be set at context creation
    context_options: Dict[str, Any] = {}
    ua = config.get('navigator.userAgent')
    if ua:
        context_options['user_agent'] = ua
    sw = screen.get('width')
    sh = screen.get('height')
    if sw and sh:
        inner = (launch_window or {}).get('inner') or (None, None)
        if all(inner):
            # The launch window's own inner size: inner <= outer by construction.
            context_options['viewport'] = {'width': inner[0], 'height': inner[1]}
        elif launch_window:
            # No launch inner (fpgen leaves window.inner* unmapped, so the default): the
            # preset viewport, held inside the launch outer window by
            # clamp_window_dimensions' inner <= outer rule.
            win = {
                'window.outerWidth': launch_window['outer'][0],
                'window.outerHeight': launch_window['outer'][1],
                'window.innerWidth': sw,
                'window.innerHeight': max(sh - 28, 600),
            }
            clamp_window_dimensions(win)
            context_options['viewport'] = {'width': win['window.innerWidth'], 'height': win['window.innerHeight']}
        else:
            # ponytail: a browser NewBrowser did not launch carries no record, so the
            # old preset-sized viewport stays and #164 can still happen there.
            context_options['viewport'] = {'width': sw, 'height': max(sh - 28, 600)}
        # The window is the viewport plus its frame, and no desktop shows one larger
        # than the available screen, which the browser reports by the context's OS (#882).
        frame = (launch_window or {}).get('frame') or LAUNCHER_CONSTANTS['windowFrame']['largest']
        taskbar = BASELINE_TASKBAR_HEIGHT[OS_KEYS[platform_to_os(config.get('navigator.platform', ''))]]
        viewport = context_options['viewport']
        viewport['width'] = max(1, min(viewport['width'], sw - frame[0]))
        viewport['height'] = max(1, min(viewport['height'], sh - taskbar - frame[1]))
    dpr = screen.get('devicePixelRatio')
    if dpr:
        context_options['device_scale_factor'] = dpr
    tz = config.get('timezone')
    if tz:
        context_options['timezone_id'] = tz
    nav_lang = config.get('navigator.language')
    if nav_lang:
        context_options['locale'] = nav_lang

    return {
        'init_script': init_script,
        'context_options': context_options,
        'config': config,
        'preset': preset,
    }


def _cast_to_properties(
    camoufox_data: Dict[str, Any],
    cast_enum: Dict[str, Any],
    bf_dict: Dict[str, Any],
    ff_version: Optional[str] = None,
) -> None:
    """
    Casts a generated fingerprint to Camoufox config properties.
    """
    for key, data in bf_dict.items():
        # Ignore non-truthy values
        if not data:
            continue
        # Get the associated Camoufox property
        type_key = cast_enum.get(key)
        if not type_key:
            continue
        # If the value is a dictionary, recursively recall
        if isinstance(data, dict):
            _cast_to_properties(camoufox_data, type_key, data, ff_version)
            continue
        # fpgen carries header values as a list of the values seen for that
        # header; a single one is the header itself, and the config wants the
        # string. More than one is ambiguous, so take none of them.
        if isinstance(data, list):
            if len(data) == 1 and isinstance(data[0], str):
                data = data[0]
            else:
                continue
        # Fix values that are out of bounds
        if type_key.startswith("screen.") and isinstance(data, int) and data < 0:
            data = 0
        # Replace the Firefox versions with ff_version
        if ff_version and isinstance(data, str):
            data = re.sub(r'(?<!\d)(1[0-9]{2})(\.0)(?!\d)', rf'{ff_version}\2', data)
        camoufox_data[type_key] = data


def handle_screenXY(camoufox_data: Dict[str, Any], fingerprint: Dict[str, Any]) -> None:
    """
    Helper method to set window.screenY based on the generated screenX value.
    """
    # Skip if manually provided
    if 'window.screenY' in camoufox_data:
        return
    screen = fingerprint.get('screen') or {}
    window = fingerprint.get('window') or {}
    # Default screenX to 0 if not provided
    screenX = window.get('screenX')
    if not screenX:
        camoufox_data['window.screenX'] = 0
        camoufox_data['window.screenY'] = 0
        return

    # If screenX is within [-50, 50], use the same value for screenY
    if screenX in range(-50, 51):
        camoufox_data['window.screenY'] = screenX
        return

    # The generator thinks the browser is windowed. Randomly generate a screenY.
    screenY = (screen.get('availHeight') or 0) - (window.get('outerHeight') or 0)
    if screenY == 0:
        camoufox_data['window.screenY'] = 0
    elif screenY > 0:
        camoufox_data['window.screenY'] = randrange(0, screenY)  # nosec
    else:
        camoufox_data['window.screenY'] = randrange(screenY, 0)  # nosec


def from_fpgen(fingerprint: Dict[str, Any], ff_version: Optional[str] = None) -> Dict[str, Any]:
    """
    Converts an fpgen fingerprint to a Camoufox config.
    """
    camoufox_data: Dict[str, Any] = {}
    _cast_to_properties(
        camoufox_data,
        cast_enum=FPGEN_DATA,
        bf_dict=fingerprint,
        ff_version=ff_version,
    )
    handle_screenXY(camoufox_data, fingerprint)
    _set_app_version(camoufox_data)

    return camoufox_data


def handle_window_size(fp: Dict[str, Any], outer_width: int, outer_height: int) -> None:
    """
    Helper method to set a custom outer window size, and center it in the screen
    """
    screen = fp.setdefault('screen', {})
    window = fp.setdefault('window', {})

    # Center the window on the screen
    window['screenX'] = (window.get('screenX') or 0) + (
        (screen.get('width') or outer_width) - outer_width
    ) // 2
    window['screenY'] = ((screen.get('height') or outer_height) - outer_height) // 2

    # Update inner dimensions if set
    if window.get('innerWidth'):
        window['innerWidth'] = max(
            outer_width - (window.get('outerWidth') or 0) + window['innerWidth'], 0
        )
    if window.get('innerHeight'):
        window['innerHeight'] = max(
            outer_height - (window.get('outerHeight') or 0) + window['innerHeight'], 0
        )

    # Set outer dimensions
    window['outerWidth'] = outer_width
    window['outerHeight'] = outer_height


def generate_fingerprint(
    window: Optional[Tuple[int, int]] = None,
    screen: Optional[Screen] = None,
    os: Optional[Any] = None,
    intel_mac: bool = False,
    **conditions: Any,
) -> Dict[str, Any]:
    """
    Generates a Firefox fingerprint with fpgen.

    `screen` bounds the generated screen; `window` overrides the outer window
    size afterwards. `os` is Camoufox's name for the platform ('linux', 'macos',
    'windows', or several); `intel_mac` gives a Mac, if one is drawn, an Intel
    Mac's screen and cores, whose GPU fits no other (#463); anything else is
    passed to fpgen as a condition.
    """
    if intel_mac:
        if os != 'macos':
            # fpgen conditions each node on its own, so "this screen only on a
            # Mac" takes a second draw (#679).
            fingerprint = generate_fingerprint(window, screen, os, **conditions)
            if fingerprint['os'].casefold() != 'macos':
                return fingerprint
            os = 'macos'
        conditions.update(intel_mac_conditions())
    if os:
        names = [os] if isinstance(os, str) else list(os)
        try:
            resolved = [_FPGEN_OS[str(n).lower()] for n in names]
        except KeyError as exc:
            raise ValueError(f'Unknown OS for fingerprint generation: {exc.args[0]!r}') from None
        # fpgen takes one value or a predicate, not a list of alternatives, and
        # hands a predicate the casefolded value ('macos', not 'macOS').
        allowed = {name.casefold() for name in resolved}
        conditions['os'] = resolved[0] if len(resolved) == 1 else (lambda v: v in allowed)
    bound = screen.as_conditions().get('screen') if screen is not None else None
    if bound:
        machine_screen = conditions.get('screen', lambda s: True)

        # One condition per node, so the bound joins the machine's predicate.
        def fits(s: Any) -> bool:
            return machine_screen(s) and bound(s)

        # The screen bound is best-effort: a display the model has nothing to fit
        # (a 1x1 Xvfb, a small panel) must not stop generation, and
        # clamp_screen_to_display() still bounds the result afterwards. Asked
        # before the draw: fpgen checks a predicate over several OSes against
        # none of them, and then samples from nothing.
        from .fpgen_model import load_fpgen

        others = {key: value for key, value in conditions.items() if key != 'screen'}
        screens = load_fpgen().trace(target='screen', browser='Firefox', **others)
        if any(fits(result.value) for result in screens):
            conditions['screen'] = fits
    fingerprint = _generator().generate(browser='Firefox', **conditions)

    if window:  # User-specified outer window size
        handle_window_size(fingerprint, *window)
    return fingerprint


if __name__ == "__main__":
    from pprint import pprint

    fp = generate_fingerprint()
    pprint(from_fpgen(fp))
