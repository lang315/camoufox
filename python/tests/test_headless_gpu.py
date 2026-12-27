"""
headless=True on Linux draws on the host's GPU (#799): the launch names a render
node in CAMOU_HEADLESS_RENDER_NODE, and the identity's GPU probe runs with it.

The cards are read from fake /sys and /dev trees. Mirrors
typescript/tests/headless-gpu.test.ts.
"""

import asyncio
import sys
import warnings
from unittest import mock

import pytest

from camoufox import gpudisplay, utils
from camoufox._warnings import FallbackWarning, LeakWarning
from camoufox.async_api import AsyncNewBrowser
from camoufox.exceptions import AmbiguousGpuSelection, GpuNotFound, GpuSoftwareFallback, NoGpuFound
from camoufox.host_rendering import has_canvas_placeholder
from camoufox.sync_api import NewBrowser

pytestmark = pytest.mark.skipif(sys.platform == 'win32', reason='a PCI address is no Windows file name')

NODE = 'CAMOU_HEADLESS_RENDER_NODE'
X11 = {'DISPLAY': ':0'}
# (PCI address, vendor, driver, render node, boot_vga: None where the kernel has no such file)
NVIDIA = ('0000:01:00.0', '0x10de', 'nvidia', 'renderD129', '0')
AMD = ('0000:6f:00.0', '0x1002', 'amdgpu', 'renderD128', '1')
COMPUTE = ('0000:81:00.0', '0x10de', 'nvidia', 'renderD130', None)

# What the probe reads: GPUs fpgen recorded on Linux, and one it never did.
RADEON = ('AMD', 'Radeon R9 200 Series, or similar')
INTEL = ('Intel', 'Intel(R) HD Graphics, or similar')
LLVMPIPE = ('Mesa', 'llvmpipe, or similar')
UNRECORDED = ('Red Hat', 'virgl')


@pytest.fixture
def host(monkeypatch, tmp_path):
    """host(cards, env, ...) is the launch options and the environment of each GPU probe."""
    monkeypatch.delenv('CAMOUFOX_GPU', raising=False)
    monkeypatch.setattr(utils, '_host_os_key', lambda: 'lin')
    monkeypatch.setattr(utils, 'installed_verstr', lambda: '150.0.2')
    monkeypatch.setattr(utils, 'launch_path', lambda **kw: '/nonexistent/camoufox')
    monkeypatch.setattr(utils, '_failed_cards', set(), raising=False)
    for name in ('named_render_node', 'automatic_render_node'):
        real = getattr(gpudisplay, name)
        monkeypatch.setattr(utils, name, lambda *a, real=real: real(*a, root=tmp_path))

    def run(cards, env, headless=True, closed=False, on_card=RADEON, without=LLVMPIPE, **options):
        """`closed`: this user cannot open the render nodes. `on_card` and
        `without` are what the probe reads with a render node named and with none."""
        (tmp_path / 'dev/dri').mkdir(parents=True, exist_ok=True)
        for pci, vendor, driver, node, boot in cards:
            device = tmp_path / 'sys/devices/pci0000:00' / pci
            device.mkdir(parents=True)
            (device / 'vendor').write_text(vendor + '\n')
            (device / 'device').write_text('0x1234\n')
            (device / 'uevent').write_text(f'DRIVER={driver}\n')
            if boot is not None:
                (device / 'boot_vga').write_text(boot + '\n')
            # A folder cannot be opened for writing, by root neither.
            (tmp_path / 'dev/dri' / node).mkdir() if closed else (tmp_path / 'dev/dri' / node).touch()
            (tmp_path / 'sys/class/drm' / node).mkdir(parents=True)
            (tmp_path / 'sys/class/drm' / node / 'device').symlink_to(device)
        probed = []

        def probe(executable_path, headless, env, prefs):
            probed.append(shown(env))
            gpu = on_card if env.get(NODE) else without
            if isinstance(gpu, Exception):
                raise gpu
            return gpu

        kwargs = {'env': dict(env), 'os': 'linux', 'i_know_what_im_doing': True, **options}
        _, headless = utils.start_virtual_display(headless, False, kwargs)
        with mock.patch.object(utils, 'host_gpu', probe):
            return utils.launch_options(headless=headless, **kwargs), probed

    return run


def shown(env):
    return {k: v for k, v in env.items() if k in (NODE, *X11)}


@pytest.fixture
def launch(host):
    """launch(cards, env, ...) is the environment the browser and the last GPU probe get."""

    def run(cards, env, **options):
        launched, probed = host(cards, env, **options)
        assert probed[-1] == shown(launched['env']), 'the probe ran with another environment'
        return probed[-1]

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


@pytest.mark.parametrize('env', [{}, X11])
def test_several_gpus_and_no_boot_card_name_none_with_a_warning(launch, env):
    with pytest.warns(LeakWarning, match=r'(?s)2 GPUs.*display.*CAMOUFOX_GPU.*0000:01:00\.0 NVIDIA.*0000:81:00\.0'):
        assert launch([NVIDIA, COMPUTE], env) == env


@pytest.mark.parametrize('env', [{}, X11])
def test_a_card_this_user_cannot_open_is_not_chosen(launch, env):
    assert launch([AMD], env, closed=True) == env


# The automatic choice never makes a launch worse than one that names no card:
# (what the probe reads on the card, what it reads without, the launch's options)
WORSE = {
    'an ARM CPU beside an x86 GPU': (INTEL, LLVMPIPE, {'cpu': {'arch': 'arm'}}),
    'an AMD CPU beside an Intel GPU': (
        INTEL, LLVMPIPE, {'cpu': {'manufacturer': 'amd'}, 'config': {'navigator.hardwareConcurrency': 8}},
    ),
    'a GPU fpgen never recorded': (UNRECORDED, LLVMPIPE, {}),
    'one never recorded, canvas_noise=False': (UNRECORDED, LLVMPIPE, {'canvas_noise': False}),
    'a pinned llvmpipe': (RADEON, LLVMPIPE, {'webgl_config': LLVMPIPE}),
    'a node EGL has no device for': (LLVMPIPE, RADEON, {}),
    'no WebGL on the card': (None, LLVMPIPE, {}),
}


@pytest.mark.parametrize('case', WORSE)
def test_a_card_that_would_make_the_launch_worse_is_not_named(launch, host, case):
    on_card, without, options = WORSE[case]
    launched, probed = host([AMD], X11, on_card=on_card, without=without, **options)
    assert probed == [{**X11, NODE: '/dev/dri/renderD128'}, X11]
    assert shown(launched['env']) == X11
    assert not has_canvas_placeholder(launched['firefox_user_prefs'])
    config = utils._launch_config(launched)
    assert (config['webGl:vendor'], config['webGl:renderer']) == without


def test_a_probe_that_fails_on_the_card_does_not_fail_the_launch(launch):
    with pytest.warns(FallbackWarning, match='renderD128'):
        assert launch([AMD], X11, on_card=TimeoutError('no answer')) == X11


@pytest.mark.parametrize('options', [{}, {'webgl_config': RADEON}])
def test_a_card_whose_probe_failed_is_not_probed_again(host, options):
    failure = {'on_card': TimeoutError('no answer'), **options}
    with pytest.warns(FallbackWarning, match='no answer') as caught:
        _, first = host([AMD], X11, **failure)
    # Of the launch as it is, not of a canvas placeholder it may not have.
    texts = [str(w.message) for w in caught if w.category is FallbackWarning]
    assert len(texts) == 1 and 'names no GPU' in texts[0]
    with warnings.catch_warnings():
        warnings.simplefilter('error', FallbackWarning)
        launched, second = host([], X11, **failure)
    assert (first, second) == ([{**X11, NODE: '/dev/dri/renderD128'}, X11], [X11])
    assert shown(launched['env']) == X11


@pytest.mark.parametrize('by', ['gpu=', 'CAMOUFOX_GPU', NODE])
@pytest.mark.parametrize('pinned', [{}, {'webgl_config': RADEON}])
def test_a_named_card_that_draws_in_software_warns(launch, monkeypatch, by, pinned):
    node = '/dev/dri/renderD128'
    if by == 'CAMOUFOX_GPU':
        monkeypatch.setenv(by, 'amd')
    with pytest.warns(LeakWarning, match='renderD128.*llvmpipe') as caught:
        assert launch([AMD], {NODE: node} if by == NODE else {}, on_card=LLVMPIPE,
                      **({'gpu': 'amd'} if by == 'gpu=' else {}), **pinned) == {NODE: node}
    assert len([w for w in caught if 'renderD128' in str(w.message)]) == 1


@pytest.mark.parametrize('env, on_card', [({}, LLVMPIPE), ({NODE: ''}, LLVMPIPE), ({NODE: '/dev/dri/renderD128'}, RADEON)])
def test_software_nobody_asked_a_card_for_does_not_warn(launch, env, on_card):
    with warnings.catch_warnings():
        warnings.simplefilter('error', LeakWarning)
        launch([AMD], env, on_card=on_card)


def test_the_claimed_gpu_is_the_cards(host):
    launched, probed = host([AMD], X11)
    assert probed == [{**X11, NODE: '/dev/dri/renderD128'}]
    assert not has_canvas_placeholder(launched['firefox_user_prefs'])
    assert utils._launch_config(launched)['webGl:renderer'] == RADEON[1]


@pytest.mark.parametrize('named', [LLVMPIPE, RADEON])
@pytest.mark.parametrize('by', ['webgl_config', 'config'])
def test_a_gpu_named_over_an_uncovered_canvas_does_not_get_the_card(host, named, by):
    options = {'webgl_config': named} if by == 'webgl_config' else {
        'config': {'webGl:vendor': named[0], 'webGl:renderer': named[1]}}
    launched, probed = host([AMD], X11, canvas_noise=False, **options)
    assert (shown(launched['env']), probed) == (X11, [])


@pytest.mark.parametrize('options', [
    {'os': 'windows'}, {'os': 'windows', 'canvas_noise': False}, {'canvas_noise': True}, {'block_webgl': True},
    {'canvas_noise': True, 'webgl_config': LLVMPIPE},
    {'canvas_noise': False, 'webgl_config': LLVMPIPE, 'block_webgl': True},
])
def test_claims_that_do_not_depend_on_the_card_keep_it_unprobed(host, options):
    launched, probed = host([AMD], {}, **options)
    assert (shown(launched['env']), probed) == ({NODE: '/dev/dri/renderD128'}, [])


def test_the_gpu_option_and_the_environment_name_the_card(launch, monkeypatch):
    monkeypatch.setenv('CAMOUFOX_GPU', 'amd')
    assert launch([NVIDIA, AMD], {}, gpu='01:00.0') == {NODE: '/dev/dri/renderD129'}


def test_the_environment_names_the_card(launch, monkeypatch):
    monkeypatch.setenv('CAMOUFOX_GPU', '01:00.0')
    assert launch([NVIDIA, AMD], {}) == {NODE: '/dev/dri/renderD129'}


def test_a_named_card_is_kept_whatever_it_costs_the_identity(host, monkeypatch):
    monkeypatch.setenv('CAMOUFOX_GPU', 'amd')
    launched, probed = host([AMD], {}, on_card=UNRECORDED)
    assert probed == [{NODE: '/dev/dri/renderD128'}] == [shown(launched['env'])]
    assert has_canvas_placeholder(launched['firefox_user_prefs'])


def test_the_callers_node_wins_over_the_environments_card(launch, monkeypatch):
    monkeypatch.setenv('CAMOUFOX_GPU', 'nvidia')
    assert launch([NVIDIA, AMD], {NODE: '/dev/dri/renderD128'}) == {NODE: '/dev/dri/renderD128'}


def test_the_gpu_option_agrees_with_the_callers_node(launch):
    env = {NODE: '/dev/dri/renderD129'}
    assert launch([NVIDIA, AMD], env, gpu='nvidia') == env


@pytest.mark.parametrize('node', ['', '/dev/dri/renderD128'])
def test_the_gpu_option_against_another_node_of_the_callers_is_an_error(launch, node):
    with pytest.raises(ValueError, match=f"gpu='nvidia'.*renderD129.*{NODE}={node!r}"):
        launch([NVIDIA, AMD], {NODE: node}, gpu='nvidia')


@pytest.mark.parametrize('cards, gpu, error', [
    ([AMD], 'nvidia', GpuNotFound),
    ([NVIDIA, COMPUTE], 'nvidia', AmbiguousGpuSelection),
    ([], '0', NoGpuFound),
])
@pytest.mark.parametrize('by', ['gpu=', 'CAMOUFOX_GPU'])
def test_a_named_card_that_is_not_there_fails_the_launch(launch, monkeypatch, cards, gpu, error, by):
    if by == 'CAMOUFOX_GPU':
        monkeypatch.setenv(by, gpu)
    with pytest.raises(error):
        launch(cards, {}, **({'gpu': gpu} if by == 'gpu=' else {}))


@pytest.mark.parametrize('by', ['gpu=', 'CAMOUFOX_GPU'])
def test_a_named_card_this_user_cannot_open_fails_the_launch(launch, monkeypatch, by):
    if by == 'CAMOUFOX_GPU':
        monkeypatch.setenv(by, 'amd')
    with pytest.raises(GpuSoftwareFallback, match='cannot open /dev/dri/renderD128'):
        launch([AMD], X11, closed=True, **({'gpu': 'amd'} if by == 'gpu=' else {}))


def test_a_headful_launch_names_no_card(launch):
    assert launch([AMD], X11, headless=False) == X11


@pytest.mark.parametrize('host_os, headless, option', [
    ('mac', True, 'gpu'),
    ('win', True, 'gpu'),
    ('lin', False, 'gpu'),
    ('lin', 'virtual', 'gpu'),
    ('lin', True, 'require_gpu'),
])
def test_the_gpu_options_are_refused_where_they_do_nothing(monkeypatch, host_os, headless, option):
    monkeypatch.setattr(utils, '_host_os_key', lambda: host_os)
    with pytest.raises(ValueError, match=f"^{option} applies to .*headless='virtual-gpu'"):
        utils.start_virtual_display(headless, False, {option: '0'})


@pytest.mark.parametrize('is_async', [False, True])
def test_the_gpu_option_is_refused_with_from_options(monkeypatch, is_async):
    monkeypatch.setattr(utils, '_host_os_key', lambda: 'lin')
    options = {'headless': True, 'gpu': '0', 'from_options': {'executable_path': '/nonexistent'}}
    with pytest.raises(ValueError, match='gpu .*from_options'):
        if is_async:
            asyncio.run(AsyncNewBrowser(None, **options))
        else:
            NewBrowser(None, **options)
