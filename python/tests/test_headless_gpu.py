"""
headless=True on Linux draws on the host's GPU (#799): the launch names a render
node in CAMOU_HEADLESS_RENDER_NODE, and the identity's GPU probe runs with it.

The cards are read from fake /sys and /dev trees. Mirrors
typescript/tests/headless-gpu.test.ts.
"""

import sys
import warnings
from unittest import mock

import pytest

from camoufox import gpudisplay, utils
from camoufox._warnings import LeakWarning
from camoufox.exceptions import AmbiguousGpuSelection, GpuNotFound, NoGpuFound

pytestmark = pytest.mark.skipif(sys.platform == 'win32', reason='a PCI address is no Windows file name')

NODE = 'CAMOU_HEADLESS_RENDER_NODE'
X11 = {'DISPLAY': ':0'}
# (PCI address, vendor, driver, render node, boot_vga: None where the kernel has no such file)
NVIDIA = ('0000:01:00.0', '0x10de', 'nvidia', 'renderD129', '0')
AMD = ('0000:6f:00.0', '0x1002', 'amdgpu', 'renderD128', '1')
COMPUTE = ('0000:81:00.0', '0x10de', 'nvidia', 'renderD130', None)


@pytest.fixture
def launch(monkeypatch, tmp_path):
    """launch(cards, env, ...) is the environment the browser and the GPU probe get."""
    monkeypatch.delenv('CAMOUFOX_GPU', raising=False)
    monkeypatch.setattr(utils, '_host_os_key', lambda: 'lin')
    monkeypatch.setattr(utils, 'installed_verstr', lambda: '150.0.2')
    monkeypatch.setattr(utils, 'launch_path', lambda **kw: '/nonexistent/camoufox')
    enumerate_gpus = gpudisplay.enumerate_gpus
    monkeypatch.setattr(gpudisplay, 'enumerate_gpus', lambda: enumerate_gpus(tmp_path))

    def run(cards, env, headless=True, **options):
        (tmp_path / 'dev/dri').mkdir(parents=True)
        for pci, vendor, driver, node, boot in cards:
            device = tmp_path / 'sys/devices/pci0000:00' / pci
            device.mkdir(parents=True)
            (device / 'vendor').write_text(vendor + '\n')
            (device / 'device').write_text('0x1234\n')
            (device / 'uevent').write_text(f'DRIVER={driver}\n')
            if boot is not None:
                (device / 'boot_vga').write_text(boot + '\n')
            (tmp_path / 'dev/dri' / node).touch()
            (tmp_path / 'sys/class/drm' / node).mkdir(parents=True)
            (tmp_path / 'sys/class/drm' / node / 'device').symlink_to(device)
        probed = []

        def probe(executable_path, headless, env, prefs):
            probed.append(dict(env))

        kwargs = {'env': dict(env), **options}
        _, headless = utils.start_virtual_display(headless, False, kwargs)
        with mock.patch.object(utils, 'host_gpu', probe):
            launched = utils.launch_options(headless=headless, os='linux', i_know_what_im_doing=True, **kwargs)['env']
        shown = [{k: v for k, v in e.items() if k in (NODE, *X11)} for e in (launched, *probed)]
        assert len(shown) == 2 and shown[0] == shown[1], 'the probe ran with another environment'
        return shown[0]

    return run


@pytest.mark.parametrize('cards, env, expected', [
    # The only GPU, whether the host booted on it or not.
    ([AMD], {}, {NODE: '/dev/dri/renderD128'}),
    ([COMPUTE], {}, {NODE: '/dev/dri/renderD130'}),
    # The boot card of several, with a display too, which stays.
    ([NVIDIA, AMD, COMPUTE], {}, {NODE: '/dev/dri/renderD128'}),
    ([NVIDIA, AMD], X11, {**X11, NODE: '/dev/dri/renderD128'}),
    # The caller's own value wins, the empty one (software) too.
    ([NVIDIA, AMD], {NODE: '/dev/dri/renderD129'}, {NODE: '/dev/dri/renderD129'}),
    ([AMD], {NODE: ''}, {NODE: ''}),
    # No GPU: nothing changes.
    ([], {}, {}),
    ([], X11, X11),
])  # fmt: skip
def test_a_headless_launch_names_the_host_card(launch, cards, env, expected):
    with warnings.catch_warnings():
        warnings.simplefilter('error', LeakWarning)
        assert launch(cards, env) == expected


def test_several_gpus_and_no_boot_card_draw_in_software_with_a_warning(launch):
    with pytest.warns(LeakWarning, match=r'(?s)2 GPUs.*CAMOUFOX_GPU.*0000:01:00\.0 NVIDIA.*0000:81:00\.0'):
        assert launch([NVIDIA, COMPUTE], {}) == {NODE: ''}


def test_the_gpu_option_and_the_environment_name_the_card(launch, monkeypatch):
    monkeypatch.setenv('CAMOUFOX_GPU', 'amd')
    assert launch([NVIDIA, AMD], {}, gpu='01:00.0') == {NODE: '/dev/dri/renderD129'}


def test_the_environment_names_the_card(launch, monkeypatch):
    monkeypatch.setenv('CAMOUFOX_GPU', '01:00.0')
    assert launch([NVIDIA, AMD], {}) == {NODE: '/dev/dri/renderD129'}


def test_the_callers_node_wins_over_the_gpu_option(launch):
    assert launch([NVIDIA, AMD], {NODE: ''}, gpu='nvidia') == {NODE: ''}


@pytest.mark.parametrize('cards, gpu, error', [
    ([AMD], 'nvidia', GpuNotFound),
    ([NVIDIA, COMPUTE], 'nvidia', AmbiguousGpuSelection),
    ([], '0', NoGpuFound),
])
def test_a_named_card_that_is_not_there_fails_the_launch(launch, cards, gpu, error):
    with pytest.raises(error):
        launch(cards, {}, gpu=gpu)


def test_a_headful_launch_names_no_card(launch):
    assert launch([AMD], X11, headless=False) == X11


@pytest.mark.parametrize('host, headless, option', [
    ('mac', True, 'gpu'),
    ('win', True, 'gpu'),
    ('lin', False, 'gpu'),
    ('lin', 'virtual', 'gpu'),
    ('lin', True, 'require_gpu'),
])
def test_the_gpu_options_are_refused_where_they_do_nothing(monkeypatch, host, headless, option):
    monkeypatch.setattr(utils, '_host_os_key', lambda: host)
    with pytest.raises(ValueError, match=f"^{option} applies to .*headless='virtual-gpu'"):
        utils.start_virtual_display(headless, False, {option: '0'})
