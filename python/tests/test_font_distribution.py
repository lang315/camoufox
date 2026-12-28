"""A drawn identity's fonts are one whole list recorded from Firefox (#790).

The draw used to put a list together from an OS version's fonts and independent
additions, and no recorded device reports such a list: 0 of 500 draws per OS.
"""

import json
import math
import os
from collections import Counter

import pytest

from camoufox.fingerprints import OS_KEYS, _load_voice_manifests
from camoufox.fingerprints import _generate_random_font_subset as draw
from camoufox.fingerprints import _speechd_grid

DATA = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), 'src', 'camoufox')
N = 1500


def _load(name):
    with open(os.path.join(DATA, name), encoding='utf-8') as fh:
        return json.load(fh)


LISTS = _load('font-lists.json')


@pytest.fixture(scope='module')
def samples():
    return {name: [tuple(draw(name, seed=i)) for i in range(N)] for name in OS_KEYS}


@pytest.mark.parametrize('os_name', sorted(OS_KEYS))
def test_every_draw_is_a_recorded_list_unchanged(os_name, samples):
    recorded = {tuple(entry['fonts']) for entry in LISTS[OS_KEYS[os_name]]}
    assert [i for i, fonts in enumerate(samples[os_name]) if fonts not in recorded] == []


@pytest.mark.parametrize('os_name', sorted(OS_KEYS))
def test_each_list_is_drawn_at_its_recorded_weight(os_name, samples):
    seen = Counter(samples[os_name])
    for entry in LISTS[OS_KEYS[os_name]]:
        p = entry['p']
        slack = 5 * math.sqrt(p * (1 - p) / N) + 1 / N
        assert abs(seen[tuple(entry['fonts'])] / N - p) <= slack, (p, entry['fonts'][:3])


def test_linux_voices_are_the_release_the_drawn_list_shows(samples):
    release_of = {tuple(entry['fonts']): entry['release'] for entry in LISTS['lin']}
    releases = _load_voice_manifests()['lin']['releases']
    drawn = set()
    for seed, fonts in enumerate(samples['linux']):
        drawn.add(release_of[fonts])
        assert _speechd_grid(seed) == releases[release_of[fonts]]['speechd'], seed
    assert drawn == set(releases)


def test_a_caller_cannot_change_the_recorded_list():
    draw('windows', seed=1).append('My Font')
    assert 'My Font' not in draw('windows', seed=1)


@pytest.mark.parametrize('os_name', sorted(OS_KEYS))
def test_an_identity_draws_the_same_list_every_time(os_name, samples):
    """A page that keeps cookies and sees the list change has caught the browser out (daijro/camoufox#442, #765)."""
    assert [tuple(draw(os_name, seed=i)) for i in range(50)] == samples[os_name][:50]
