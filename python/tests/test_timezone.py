"""
A zone ICU cannot load crashes the browser without naming the value, so the
launcher refuses it before launch.

Run with:
    cd python && python -m pytest tests/test_timezone.py -v
"""

import pytest
from conftest import SETTINGS

from camoufox.exceptions import InvalidPropertyType
from camoufox.fingerprints import from_preset, generate_context_fingerprint, get_random_preset
from camoufox.utils import validate_config

# validate_config reads properties.json from beside the executable.
EXECUTABLE = SETTINGS / 'camoufox'

BAD = ['Mars/Olympus_Mons', 'europe/paris', 'GMT+24', '']
GOOD = ['Europe/Paris', 'UTC', 'GMT+5:30', 'gmt-03']


@pytest.mark.parametrize('zone', BAD)
def test_launch_config_refuses_a_zone_icu_cannot_load(zone):
    with pytest.raises(InvalidPropertyType) as error:
        validate_config({'timezone': zone}, path=EXECUTABLE)
    assert str(error.value) == (
        f"Invalid timezone {zone!r}: expected an IANA name, spelled exactly, "
        "such as 'Europe/Paris' or 'UTC'."
    )


@pytest.mark.parametrize('zone', GOOD)
def test_launch_config_takes_a_known_zone(zone):
    validate_config({'timezone': zone}, path=EXECUTABLE)


def _by_argument(zone):
    return generate_context_fingerprint(os='linux', timezone=zone)


def _by_override(zone):
    return generate_context_fingerprint(os='linux', config_overrides={'timezone': zone})


def _by_preset(zone):
    return generate_context_fingerprint(preset={**get_random_preset(os='linux'), 'timezone': zone})


@pytest.mark.parametrize('context', [_by_argument, _by_override, _by_preset])
@pytest.mark.parametrize('zone', ['Mars/Olympus_Mons', 'europe/paris'])
def test_a_context_refuses_a_zone_icu_cannot_load(context, zone):
    with pytest.raises(InvalidPropertyType, match=f"Invalid timezone '{zone}'"):
        context(zone)


@pytest.mark.parametrize('context', [_by_argument, _by_override, _by_preset])
@pytest.mark.parametrize('zone', ['Europe/Paris', 'UTC', 'GMT+5:30'])
def test_a_context_takes_a_known_zone(context, zone):
    fingerprint = context(zone)
    assert fingerprint['context_options']['timezone_id'] == zone
    assert f'w.setTimezone("{zone}")' in fingerprint['init_script']


@pytest.mark.parametrize('kwargs', [{'timezone': 'Europe/Paris'}, {'config_overrides': {'timezone': 'Europe/Paris'}}])
def test_a_presets_unknown_zone_does_not_matter_once_replaced(kwargs):
    preset = {**get_random_preset(os='linux'), 'timezone': 'Mars/Olympus_Mons'}
    fingerprint = generate_context_fingerprint(preset=preset, **kwargs)
    assert fingerprint['context_options']['timezone_id'] == 'Europe/Paris'
    assert 'Mars/Olympus_Mons' not in fingerprint['init_script']


@pytest.mark.parametrize('context', [_by_argument, _by_override, _by_preset])
def test_an_empty_zone_in_a_context_claims_none(context):
    """The browser would crash on it, so it must not reach the browser."""
    fingerprint = context('')
    assert 'timezone_id' not in fingerprint['context_options']
    assert 'w.setTimezone(' not in fingerprint['init_script']


def test_an_empty_zone_in_a_launch_preset_claims_none():
    assert 'timezone' not in from_preset({**get_random_preset(os='linux'), 'timezone': ''})
