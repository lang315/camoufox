"""goapi's port of fpgen's draw against fpgen itself (#587).

fpgen samples its Bayesian network with Python's `random.random()`, and goapi
ports both the sampler and CPython's Mersenne Twister (`goapi/internal/pyrandom`),
so for one seed and one set of conditions the two must draw the same
fingerprint. These cases run through the pinned fpgen model, and the results
are committed as vectors that goapi's own test replays: a change on one side
and not the other fails here or there.

A vector records what the sampler chose, each node's lookup index into the
model's values, and a digest of the values' text read from values.dat, rather
than the decoded fingerprint, which runs to 400 KB. A targeted draw, which is
small, keeps its decoded value; the first full draw's decoded fingerprint is
kept gzipped beside the vectors.

A condition is written declaratively, so goapi builds the same predicate from
it: `{"in": [...]}` is a value among those (fpgen hands a predicate the
casefolded value, so "macOS" never matches), `{"min": a, "max": b}` an integer
range, `{"pairs_not_in": [[w, h], ...]}` a screen whose size is none of those.
"""

import gzip
import hashlib
import json
import random
import sys

from ci._util import REPO_ROOT

COPY = "goapi/testdata/fpgen-vectors.json"
FINGERPRINT_COPY = "goapi/testdata/fpgen-fingerprint.json.gz"
MODEL_COPY = "goapi/internal/fpgen/data"
PIN = "python/src/camoufox/fpgen-model.json"

FIREFOX = {"browser": "Firefox"}


def _predicate(spec):
    if "in" in spec:
        allowed = spec["in"]
        return lambda v: v in allowed
    if "pairs_not_in" in spec:
        pairs = {tuple(p) for p in spec["pairs_not_in"]}
        return lambda s: (s.get("width"), s.get("height")) not in pairs
    lo, hi = spec.get("min"), spec.get("max")
    return lambda v: isinstance(v, int) and (lo is None or v >= lo) and (hi is None or v <= hi)


def _conditions(spec):
    return {k: _predicate(v) if isinstance(v, dict) else v for k, v in spec.items()}


def _intel_mac():
    from camoufox.coherence import APPLE_SILICON_PANELS, INTEL_MAC_DGPU_CORES

    return {
        "screen": {"pairs_not_in": sorted(map(list, APPLE_SILICON_PANELS))},
        "navigator.hardwareConcurrency": {"in": sorted(INTEL_MAC_DGPU_CORES)},
    }


def _generate_cases():
    cases = [
        (1, {}, None),
        (2, {"os": "Windows"}, None),
        (3, {"os": "macOS"}, None),
        (4, {"os": "Linux"}, None),
        (5, {"os": {"in": ["macos", "linux"]}}, None),
        (6, {"os": "Windows", "screen.width": {"max": 1920}, "screen.height": {"max": 1080}}, None),
        (7, {"os": "Linux", "screen.width": {"min": 1280, "max": 1600}}, None),
        (8, {"os": "macOS", **_intel_mac()}, None),
        (9, {"os": {"in": ["macOS", "Windows"]}}, "os"),
        # One target only: fpgen samples several in the order of a set of
        # strings, which Python's per-process hash seed decides.
        (10, {"os": "Linux"}, "screen"),
        (11, {"os": "Plan9"}, None),
        (12, {"os": "Windows", "screen.width": {"max": 100}}, None),
    ]
    for seed in range(13, 21):
        cases.append((seed, {"os": ("Windows", "macOS", "Linux")[seed % 3]}, None))
    cases += [
        # Both bounds name the screen node, and the later replaces the earlier
        # (#463): the screen drawn is tall, whatever its width.
        (21, {"os": "Windows", "screen.width": {"max": 1920}, "screen.height": {"min": 1440}}, None),
        (22, {"os": "macOS", "navigator.platform": "Win32"}, None),
        # webgl.draw_os_for_cpu's shape: the target is in the evidence.
        (23, {"os": {"in": ["macos", "linux"]}}, "os"),
        (24, {"os": "Windows", "screen.width": 1920}, None),
    ]
    return cases


def _generate(seed, spec, target):
    from camoufox.fpgen_model import load_fpgen

    fpgen = load_fpgen()
    network = fpgen.utils.NETWORK
    samples = []

    def spy(name):
        draw = getattr(type(network), name)

        def record(*args):
            sample = draw(network, *args)
            samples.append(sample)
            return dict(sample)

        return record

    state = random.getstate()
    random.seed(seed)
    case = {"seed": seed, "conditions": spec}
    if target is not None:
        case["target"] = target
    network.generate_consistent_sample = spy("generate_consistent_sample")
    network.generate_certain_nodes = spy("generate_certain_nodes")
    try:
        kwargs = {"target": target} if target is not None else {}
        fingerprint = fpgen.Generator().generate(**FIREFOX, **_conditions(spec), **kwargs)
        case["sample"] = samples[-1]
        if target is not None:
            case["fingerprint"] = fingerprint
        else:
            texts = fpgen.unpacker.lookup_value_list(list(case["sample"].values()))
            case["values_sha256"] = hashlib.sha256("\0".join(texts).encode()).hexdigest()
    except (fpgen.exceptions.InvalidConstraints, fpgen.exceptions.RestrictiveConstraints) as exc:
        case["error"] = type(exc).__name__
        # A predicate's message names the function's address, which differs per run.
        if not any(isinstance(v, dict) for v in spec.values()):
            case["message"] = str(exc)
    finally:
        del network.generate_consistent_sample, network.generate_certain_nodes
        random.setstate(state)
    return case


def _trace(target, os_name, pins):
    """fpgen.trace as webgl.py calls it, with nodes pinned to lookup indices."""
    from camoufox.fpgen_model import load_fpgen

    fpgen = load_fpgen()
    network = fpgen.utils.NETWORK
    distributions = []

    def record(*args, **kwargs):
        distribution = type(network).trace(network, *args, **kwargs)
        distributions.append(distribution)
        return distribution

    network.trace = record
    try:
        results = fpgen.trace(
            target=target, browser="Firefox", os=os_name, __evidence__={node: {index} for node, index in pins}
        )
    finally:
        del network.trace
    # _pull_target's distribution, sorted by probability as it sorts its results.
    ranked = sorted(distributions[-1].items(), key=lambda pair: pair[1], reverse=True)
    assert [p for _, p in ranked] == [r.probability for r in results]
    return {
        "target": target,
        "os": os_name,
        "pins": [[node, index] for node, index in pins],
        "results": [[index, probability] for index, probability in ranked],
    }


def _trace_cases():
    cases = []
    for os_name in ("Windows", "macOS", "Linux"):
        gpus = _trace("gpu", os_name, [])
        gpu = gpus["results"][0][0]
        webgl = _trace("webgl", os_name, [("gpu", gpu)])
        webgl2 = _trace("webgl2", os_name, [("gpu", gpu), ("webgl", webgl["results"][0][0])])
        cases += [gpus, webgl, webgl2]
    # The only traces whose beam outgrows BEAM_WIDTH, each with a tie at the
    # cutoff, so they hold the port to heapq.nlargest's stable order.
    cases += [_trace("window", "Linux", []), _trace("windowComponents", "Linux", [])]
    return cases


def _base85(generate):
    """fpgen's lookup index -> position in values.json, for every index the draws chose."""
    from camoufox.fpgen_model import load_fpgen

    to_int = load_fpgen().unpacker.base85_to_int
    indices = sorted({index for case in generate for index in case.get("sample", {}).values()}, key=lambda i: (len(i), i))
    return [[index, to_int(index)] for index in indices]


# Python 3.12+ sums floats with Neumaier compensation; fpgen renormalizes with sum().
SUMS = [
    [0.1] * 10,
    [1e16, 1.0, -1e16],
    [1.0, 1e100, 1.0, -1e100],
    [0.3, 0.2, 0.1, 0.4, 1e-17, -0.5],
    [1 / 3, 1 / 7, 1 / 11, 1 / 13, 2 / 3, 6 / 7],
]


def _require_compensated_sum():
    # fpgen renormalizes with sum(), which compensates from Python 3.12 on;
    # vectors from an older Python would not be what the launcher draws.
    assert sys.version_info >= (3, 12), "generate the fpgen vectors with Python 3.12 or later"


def fpgen_fingerprint() -> str:
    """The first full draw's decoded fingerprint, which the vectors only digest."""
    from camoufox.fpgen_model import load_fpgen

    _require_compensated_sum()
    seed, spec, _ = _generate_cases()[0]
    state = random.getstate()
    random.seed(seed)
    try:
        fingerprint = load_fpgen().Generator().generate(**FIREFOX, **_conditions(spec))
    finally:
        random.setstate(state)
    return json.dumps(fingerprint, ensure_ascii=False, sort_keys=True) + "\n"


def fpgen_vectors() -> str:
    _require_compensated_sum()
    generate = [_generate(*case) for case in _generate_cases()]
    vectors = {
        "generate": generate,
        "trace": _trace_cases(),
        "base85": _base85(generate),
        "sum": [{"terms": terms, "total": sum(terms)} for terms in SUMS],
    }
    return json.dumps(vectors, ensure_ascii=False, indent=1) + "\n"


def test_goapi_fpgen_vectors_match_fpgen():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == fpgen_vectors(), (
        f"{COPY} differs from fpgen; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_fpgen_vectors import fpgen_vectors; print(fpgen_vectors(), end='')\" > {COPY}"
    )


def test_goapi_fpgen_fingerprint_matches_fpgen():
    with gzip.open(REPO_ROOT / FINGERPRINT_COPY, "rt", encoding="utf-8") as f:
        assert f.read() == fpgen_fingerprint(), (
            f"{FINGERPRINT_COPY} differs from fpgen; regenerate it: python3 -c "
            f"\"import gzip; from ci.tests.test_goapi_fpgen_vectors import fpgen_fingerprint; "
            f"open('{FINGERPRINT_COPY}', 'wb').write(gzip.compress(fpgen_fingerprint().encode(), mtime=0))\""
        )


def test_goapi_embeds_the_pinned_fpgen_model():
    """goapi embeds fpgen's model files; they must be the ones Python pins."""
    pin = json.loads((REPO_ROOT / PIN).read_text(encoding="utf-8"))
    copy = REPO_ROOT / MODEL_COPY
    assert (copy / "fpgen-model.json").read_bytes() == (REPO_ROOT / PIN).read_bytes(), (
        f"{MODEL_COPY}/fpgen-model.json differs from {PIN}: copy it, and the model files it names"
    )
    for name, digest in pin["file_sha256"].items():
        assert hashlib.sha256((copy / name).read_bytes()).hexdigest() == digest, (
            f"{MODEL_COPY}/{name} is not the pinned file; take it from the release {pin['url']}"
        )
