"""goapi's headless="virtual-gpu" against pythonlib's gpudisplay (#593).

GPU enumeration, selection, a headless launch's card (#799), the Xorg config, the setup script, the errors a
host without a usable GPU or Xorg raises, the Firefox prefs the display turns on
and the DRM usage test are data. The cases run through pythonlib over fake sysfs
trees and are committed as vectors that goapi's own test replays on the same
trees. Starting Xorg and proving the browser rendered on the card need a GPU
host and are not in the vectors.
"""

import json
import os
import tempfile
import warnings
from pathlib import Path
from unittest import mock

from ci._util import REPO_ROOT

COPY = "goapi/testdata/gpu-display-vectors.json"

NVIDIA, AMD, INTEL = "0x10de", "0x1002", "0x8086"


def _device(pci, vendor, device, driver, render, card=None, nvidia_minor=None, boot_vga=None):
    return {"pci": pci, "vendor": vendor, "device": device, "driver": driver,
            "render": render, "card": card, "nvidia_minor": nvidia_minor, "boot_vga": boot_vga}


# What the kernel shows. A virtual device has a render node but no PCI address
# (not a GPU the display can bind), and render nodes are numbered in load order,
# not in PCI order.
HOSTS = {
    "no GPU": [],
    "no PCI address": [_device("virtio0", "0x1af4", "0x1050", "virtio-pci", "renderD128", "card0")],
    "one AMD": [_device("0000:03:00.0", AMD, "0x744c", "amdgpu", "renderD128", "card1")],
    "one NVIDIA": [_device("0000:01:00.0", NVIDIA, "0x2204", "nvidia", "renderD128", "card0", 0)],
    "NVIDIA without a minor": [_device("0000:01:00.0", NVIDIA, "0x2204", "nvidia", "renderD128", "card0")],
    "render node only": [_device("0000:00:02.0", INTEL, "0x9a49", "i915", "renderD129")],
    "three": [
        _device("0000:03:00.0", AMD, "0x744c", "amdgpu", "renderD128", "card1"),
        _device("0000:01:00.0", NVIDIA, "0x2204", "nvidia", "renderD130", "card0", 1, boot_vga="0"),
        _device("0000:00:02.0", INTEL, "0x9a49", "i915", "renderD129", "card2", boot_vga="1"),
    ],
    "two NVIDIA": [
        _device("0000:01:00.0", NVIDIA, "0x2204", "nvidia", "renderD128", "card0", 0),
        _device("0000:02:00.0", NVIDIA, "0x2204", "nvidia", "renderD129", "card1", 1),
    ],
}

SELECTORS = [None, "", "  ", "0", "1", "2", "3", "007", "99999999999999999999", "renderD128", "RENDERD129",
             "/dev/dri/renderD130", "card0", "/dev/dri/card2", "nvidia", "NVIDIA", "amd", "Intel", "10de",
             "10de:2204", "0x10de:0x2204", "1002:744c", "0000:01:00.0", "01:00", "00", "0000:", "0x1002",
             "nonexistent", "gpu 0"]
ENV_SELECTORS = [None, "", "amd", "1", "nonexistent"]

SCREENS = [None, "1280x720x24", "3840x2160x30"]


def build_host(root: Path, devices: list, closed: bool = False) -> None:
    """The sysfs, /dev and /proc tree of a host with `devices`, under root. `closed`:
    render nodes that cannot be opened for writing, by root neither (folders)."""
    (root / "sys/class/drm").mkdir(parents=True)
    (root / "dev/dri").mkdir(parents=True)
    for d in devices:
        pci = root / "sys/devices/pci0000:00" / d["pci"]
        pci.mkdir(parents=True)
        (pci / "vendor").write_text(d["vendor"] + "\n")
        (pci / "device").write_text(d["device"] + "\n")
        (pci / "uevent").write_text(f"DRIVER={d['driver']}\nPCI_SLOT_NAME={d['pci']}\n")
        if d["boot_vga"] is not None:
            (pci / "boot_vga").write_text(d["boot_vga"] + "\n")
        for node in (d["render"], d["card"]):
            if node:
                node_dir = root / "sys/class/drm" / node
                node_dir.mkdir()
                (node_dir / "device").symlink_to(pci)
        node = root / "dev/dri" / d["render"]
        node.mkdir() if closed else node.write_text("")
        if d["nvidia_minor"] is not None:
            info = root / "proc/driver/nvidia/gpus" / d["pci"]
            info.mkdir(parents=True)
            (info / "information").write_text(f"Model: GPU\nDevice Minor:  {d['nvidia_minor']}\n")


def _environ(name, value):
    env = dict(os.environ)
    env.pop(name, None)
    if value is not None:
        env[name] = value
    return mock.patch.dict(os.environ, env, clear=True)


def _gpu_json(gpu) -> dict:
    return {"pci_address": gpu.pci_address, "render_node": gpu.render_node, "card_node": gpu.card_node,
            "vendor_id": gpu.vendor_id, "device_id": gpu.device_id, "kernel_driver": gpu.kernel_driver,
            "nvidia_node": gpu.nvidia_node, "boot_vga": gpu.boot_vga, "drm_nodes": gpu.drm_nodes, "vendor": gpu.vendor,
            "bus_id": gpu.bus_id, "xorg_driver": gpu.xorg_driver, "text": str(gpu)}


def _outcome(call) -> dict:
    from camoufox.exceptions import GpuDisplayError

    try:
        return {"gpu": call().pci_address}
    except GpuDisplayError as exc:
        return {"error": type(exc).__name__, "message": str(exc)}


def _headless(call) -> dict:
    """The render node of a headless launch, and its warning."""
    from camoufox.exceptions import GpuDisplayError

    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        try:
            result = {"node": call()}
        except GpuDisplayError as exc:
            result = {"error": type(exc).__name__, "message": str(exc)}
    return {**result, "warnings": [str(w.message) for w in caught]}


def _raised(call) -> dict:
    from camoufox.exceptions import GpuDisplayError

    try:
        call()
    except GpuDisplayError as exc:
        return {"error": type(exc).__name__, "message": str(exc)}
    raise AssertionError("pythonlib raised nothing")


# Both exist on every host that can generate these: pythonlib reads the
# environment and euid of the process.
def _as(euid: int):
    return mock.patch("camoufox.gpudisplay.os.geteuid", lambda: euid)


def gpu_display_vectors() -> str:
    from camoufox import gpudisplay

    hosts = []
    for name, devices in HOSTS.items():
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            build_host(root, devices)
            gpus = gpudisplay.enumerate_gpus(root)
        selections = []
        for selector in SELECTORS:
            with _environ(gpudisplay.GPU_ENV_VAR, None):
                selections.append({"selector": selector, "env": None,
                                   **_outcome(lambda: gpudisplay.select_gpu(selector, gpus))})
        for env in ENV_SELECTORS:
            with _environ(gpudisplay.GPU_ENV_VAR, env):
                selections.append({"selector": None, "env": env,
                                   **_outcome(lambda: gpudisplay.select_gpu(None, gpus))})
        headless = []
        for closed in (False, True):
            with tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                build_host(root, devices, closed)
                named = []
                for env in ENV_SELECTORS:
                    with _environ(gpudisplay.GPU_ENV_VAR, env):
                        named.append({"env": env, **_headless(lambda: gpudisplay.named_render_node(None, root))})
                headless.append({"closed": closed, "named": named,
                                 "automatic": _headless(lambda: gpudisplay.automatic_render_node(root))})
        hosts.append({"name": name, "devices": devices, "gpus": [_gpu_json(g) for g in gpus],
                      "selections": selections, "headless": headless})

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        build_host(root, HOSTS["three"] + [_device("0000:04:00.0", NVIDIA, "0x1c82", "nvidia", "renderD131", "card3", 3)])
        every = gpudisplay.enumerate_gpus(root)
    configs = []
    for gpu in every:
        for screen in SCREENS:
            configs.append({"pci_address": gpu.pci_address, "screen": screen,
                            "config": gpudisplay.xorg_config(gpu, screen) if screen else gpudisplay.xorg_config(gpu)})
    scripts = []
    for gpu in every:
        for euid in (1000, 0):
            with _as(euid):
                scripts.append({"pci_address": gpu.pci_address, "root": euid == 0,
                                "command": gpudisplay.setup_command(gpu),
                                "script": gpudisplay.setup_script(gpu)})

    errors = {}
    gpu = every[0]
    for euid in (1000, 0):
        who = "root" if euid == 0 else "user"
        with _as(euid), mock.patch.object(gpudisplay, "which", lambda name: None):
            errors[f"no Xorg as {who}"] = _raised(lambda: gpudisplay.GpuDisplay(gpu).xorg_path)
    with _as(1000), mock.patch("pathlib.Path.is_file", lambda self: False):
        errors["no config as user"] = _raised(gpudisplay.GpuDisplay(gpu)._command)

    # What a start that failed, a browser in software and a VT switch say. A
    # display on :3, and the fixes the machine needs when it needs any.
    problems = ["no setuid Xorg.wrap (/usr/lib/xorg/Xorg.wrap or /usr/libexec/Xorg.wrap)",
                "/etc/X11/Xwrapper.config has allowed_users=console, needs allowed_users=anybody"]
    exited = "Xorg exited (3) right after starting. See /var/log/Xorg.3.log."

    def display_on_3():
        display = gpudisplay.GpuDisplay(gpu)
        display._display = 3
        return display

    def returned(exc):
        return {"error": type(exc).__name__, "message": str(exc)}

    with mock.patch.object(gpudisplay, "setup_problems", lambda: problems):
        with _as(1000):
            errors["a start that failed as a user, Xorg.wrap not set up"] = returned(display_on_3()._error(exited))
        with _as(0):
            errors["a start that failed as root"] = returned(display_on_3()._error(exited))
    with mock.patch.object(gpudisplay, "setup_problems", lambda: []), _as(1000):
        errors["a start that failed as a user, Xorg.wrap set up"] = returned(display_on_3()._error(exited))
    errors["a browser in software"] = _raised(lambda: display_on_3().check_gpu(False))

    for outcome, reads in (("put back", ["tty2", "tty1"]), ("not put back", ["tty2", "tty2"])):
        display = display_on_3()
        display._vt = "tty1"
        display.kill = mock.Mock()
        with mock.patch.object(gpudisplay, "_read", side_effect=reads), \
                mock.patch.object(gpudisplay, "_session_on_vt", lambda number: None), \
                mock.patch.object(gpudisplay.subprocess, "run"):
            errors[f"a VT switch, {outcome}"] = _raised(display._vt_taken)

    fdinfo = [
        "pos:\t0\ndrm-driver:\tamdgpu\ndrm-engine-gfx:\t1234 ns\n",
        "drm-engine-gfx:\t0 ns\ndrm-engine-compute:\t0 ns\n",
        "drm-engine-render:\t0 ns\ndrm-engine-video-enhance:\t5 ns\n",
        "drm-cycles-rcs:\t77\ndrm-total-cycles-rcs:\t9000\n",
        "drm-cycles-rcs:\t0\ndrm-total-cycles-rcs:\t9000\n",
        "drm-total-cycles-rcs:\t9000\n",
        "drm-engine-gfx:\t12 ns\r\n",
        " drm-engine-gfx:\t12 ns\n",
        "drm-engine-gfx: 12 ms\n",
        "drm-engine-gfx:\t0012 ns\n",
        "drm-engine-gfx:\t\n",
        "",
    ]
    vectors = {
        "hosts": hosts,
        "configs": configs,
        "scripts": scripts,
        "errors": errors,
        "problems": problems,
        "prefs": gpudisplay.GPU_PREFS,
        "fdinfo": [{"text": text, "drew": gpudisplay.drew_on_gpu(text)} for text in fdinfo],
        "env_var": gpudisplay.GPU_ENV_VAR,
        "default_screen": gpudisplay.GPU_SCREEN,
        "server_flags": list(gpudisplay.SERVER_FLAGS),
        "wait_s": gpudisplay.GPU_WAIT_S,
        "wait_env_var": gpudisplay.GPU_WAIT_ENV_VAR,
        "probe_page": gpudisplay.PROBE_PAGE,
    }
    return json.dumps(vectors, indent=1, sort_keys=True) + "\n"


def test_goapi_gpu_display_vectors_match_pythonlib():
    assert (REPO_ROOT / COPY).read_text(encoding="utf-8") == gpu_display_vectors(), (
        f"{COPY} differs from pythonlib; regenerate it: python3 -c "
        f"\"from ci.tests.test_goapi_gpu_display_vectors import gpu_display_vectors; "
        f"print(gpu_display_vectors(), end='')\" > {COPY}"
    )
