"""goapi's WithLocale against pythonlib's handle_locales (#615).

Each case is a locale= input and the uniform draw numpy's weighted choice is
pinned to. What handle_locales writes into the config, the error it raises and
how often it warns are committed as vectors that goapi's own test replays.
"""

import json
import random
import warnings
from unittest import mock

from ci._util import REPO_ROOT

COPY = "goapi/testdata/locale-vectors.json"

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
    "sgn-BE-FR", "no-nyn", "qaa-US", "fr-QM", "xx", "XK", "aq", "AQ", "zz", "001", "", ",",
    # A list: each extra is resolved with no region drawn, but a territory still draws one.
    ["de", "CA"], ["CA", "de"], ["en", "ca"], ["fr-FR", "xx"], ["fr-FR", "zh-Hans"],
    ["de", "de"], "en-US,,fr", ["a, b", "fr"], "aln", "sq",
    # Python's lower() and strip() differ from Go's on these.
    "qu-\u0130", "\x1cfr-FR\x1f", "de,\x1cfr",
    # Every share of this language is zero: numpy raises on the NaN probabilities.
    "ann",
]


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

    cases = [(i, u) for i in INPUTS for u in (0.0, 0.5, 0.999)]
    cases += [(i, 0.5) for i in _random_inputs()]
    cases += [(t.get('type'), 0.5) for t in locales.SELECTOR.root.findall('territory')]
    out = []
    for value, uniform in cases:
        def choice(a, p=None):
            if p.sum() != p.sum():
                raise ValueError("probabilities contain NaN")
            cdf = p.cumsum()
            cdf /= cdf[-1]
            return a[int(cdf.searchsorted(uniform, side='right'))]

        case = {"input": value, "uniform": uniform}
        config = {}
        with mock.patch.object(locales.np.random, "choice", choice), warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            try:
                locales.handle_locales(value, config)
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
