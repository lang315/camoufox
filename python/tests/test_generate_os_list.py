"""
#645: generate_fingerprint(os=[...]) raised InvalidConstraints for every list.
fpgen hands a predicate the casefolded value ('macos'), and the predicate
compared it with fpgen's own spelling ('macOS'), so it never matched.
"""
import random

from camoufox import fingerprints as fp_module
from camoufox.fingerprints import generate_fingerprint, platform_to_os


def test_a_list_of_oses_draws_one_of_them():
    random.seed(645)
    for _ in range(10):
        fp = generate_fingerprint(os=['linux', 'windows'])
        assert platform_to_os(fp['navigator']['platform']) in ('linux', 'windows')


def test_the_predicate_matches_the_casefolded_names_fpgen_passes(monkeypatch):
    # Checked directly, since a handful of draws can miss one of the OSes.
    seen = {}
    real = fp_module._generator()

    class Spy:
        def generate(self, **kwargs):
            seen['os'] = kwargs['os']
            return real.generate(**kwargs)

    monkeypatch.setattr(fp_module, '_generator', lambda: Spy())
    generate_fingerprint(os=['linux', 'windows'])
    predicate = seen['os']
    assert predicate('linux') and predicate('windows')
    assert not predicate('macos')
