"""goapi's WithLocale against pythonlib's handle_locales (#615).

Each case is a locale= input and the seed its draws take. What handle_locales
writes into the config, the error it raises and how often it warns are committed
as vectors that goapi's own test replays.
"""

import json
import random
import warnings

from ci._util import REPO_ROOT

COPY = "goapi/testdata/locale-vectors.json"
SEED_COPY = "goapi/testdata/locale-seed-vectors.json"

INPUTS = [
    # What the launch scenarios and the README name.
    "fr-FR", "zh-Hans-CN", "de", "CA", "ja-JP, en", ["en-US", "fr-FR", "de", "en-US"],
    "xx-invalid-tag-!!",
    # Case decides between a territory and a language, and a tag is read in any case.
    "ca", "DE", "En", "US", "EN-us", "sr-latn-rs", "es-419",
    # Tags language_tags refuses, or reads no region from.
    "en-Latn-US", "en_US", "US-en", "en-US-US", "de-Latn-Cyrl-DE", "iw-IL", "en-BU",
    "sl-IT-nedis-nedis", "sl-IT-rozaj-biske", "en-x-toolongprivate", "en-US-x-abc", "en-US-u-ca",
    "en--US", " fr-FR ", "zh-yue-HK", "zh-Hans", "zh-min-nan", "i-klingon", "art-lojban",
    "sgn-BE-FR", "no-nyn", "qaa-US", "fr-QM", "xx", "XK", "aq", "AQ", "BV", "FO", "LA", "KE", "zz", "001", "", ",",
    # A list: each extra is resolved with no region drawn, but a territory still draws one.
    ["de", "CA"], ["CA", "de"], ["en", "ca"], ["fr-FR", "xx"], ["fr-FR", "zh-Hans"],
    ["de", "de"], "en-US,,fr", ["a, b", "fr"], "aln", "sq",
    # Python's lower() and strip() differ from Go's on these.
    "qu-\u0130", "\x1cfr-FR\x1f", "de,\x1cfr",
    # Every share of this language is zero: numpy raises on the NaN probabilities.
    "ann",
]


# What the draws of one input take, one generator each: a seed is any 32-bit value.
SEEDS = (0, 7, 12345, 4294967295)


def _random_inputs():
    """Tags assembled from subtags of every type, in and out of order."""
    pool = ["en", "de", "zh", "sr", "iw", "yue", "Latn", "Cyrl", "Hant", "US", "DE", "BU",
            "419", "rozaj", "1996", "nedis", "x", "a", "abcdefghi", "qq", ""]
    rng = random.Random(615)
    return ["-".join(rng.choice(pool) for _ in range(rng.randint(2, 4))) for _ in range(300)]


def locale_vectors() -> str:
    from camoufox import locales
    from camoufox._warnings import LeakWarning
    from camoufox.exceptions import InvalidLocale

    cases = [(i, s) for i in INPUTS for s in SEEDS]
    cases += [(i, 7) for i in _random_inputs()]
    cases += [(t.get('type'), 7) for t in locales.SELECTOR.root.findall('territory')]
    out = []
    for value, seed in cases:
        case = {"input": value, "seed": seed}
        config = {}
        with warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            try:
                locales.handle_locales(value, config, seed)
                case["config"] = config
            except InvalidLocale as exc:
                case["error"] = str(exc)
            except ValueError:  # numpy or CLDR: no data to draw from
                case["error"] = None
        case["warnings"] = sum(issubclass(w.category, LeakWarning) for w in caught)
        out.append(case)
    return json.dumps(out, sort_keys=True, ensure_ascii=False, separators=(",", ":")).replace(
        "},{\"", "},\n{\"") + "\n"


def test_goapi_locale_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == locale_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_locale_vectors import locale_vectors; "
        f"print(locale_vectors(), end='')\" > {COPY}"
    )


# The presented values identity_seed() hashes, and the salt: what a launch holds when it draws the locale.
IDENTITIES = [
    ("Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0", "Linux x86_64", 1920, 1080, 8,
     711588386372745573),
    ("Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0", "Win32", 1600, 900, 16,
     9079043640183267250),
    ("Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0", "MacIntel", 1512, 982, 8,
     15236716804755009921),
    # A salt past 2**63, and a different version of the same machine: the seed ignores the version.
    ("Mozilla/5.0 (X11; Linux x86_64; rv:158.0) Gecko/20100101 Firefox/158.0", "Linux x86_64", 2560, 1440, 12,
     18446744073709551615),
]
# XK has no region in the registry (#562): its draws carry no locale:region and add navigator.language;
# sq is a language whose draw can land on XK.
# DE loses bar and nds, KE sw and its other languages (#783); an unshipped language still draws a region.
SEED_INPUTS = ["CH", "GB", "IN", "US", "DE", "TW", "CA", "BE", "XK", "KE", "en", "de", "fr", "es", "sq", "sw"]


def locale_seed_vectors() -> str:
    """For each identity and input, the seed the launch draws the locale with and the locale it draws."""
    from camoufox import locales
    from camoufox._warnings import LeakWarning
    from camoufox.fingerprints import locale_seed

    out = []
    for ua, platform, width, height, cores, salt in IDENTITIES:
        config = {"navigator.userAgent": ua, "navigator.platform": platform, "screen.width": width,
                  "screen.height": height, "navigator.hardwareConcurrency": cores}
        seed = locale_seed(config, salt)
        for value in SEED_INPUTS:
            drawn = {}
            with warnings.catch_warnings():
                warnings.simplefilter("ignore", LeakWarning)
                locales.handle_locales(value, drawn, seed)
            out.append({"userAgent": ua, "platform": platform, "width": width, "height": height,
                        "cores": cores, "salt": str(salt), "seed": seed, "input": value, "config": drawn})
    return json.dumps(out, sort_keys=True, ensure_ascii=False, separators=(",", ":")).replace(
        "},{\"", "},\n{\"") + "\n"


def test_goapi_locale_seed_vectors_match_pythonlib():
    assert (REPO_ROOT / SEED_COPY).read_text(encoding="utf-8") == locale_seed_vectors(), (
        f"{SEED_COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_locale_vectors import locale_seed_vectors; "
        f"print(locale_seed_vectors(), end='')\" > {SEED_COPY}"
    )
