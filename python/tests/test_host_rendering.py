"""The canvas renders on the host: an identity on the host's OS claims the
host's GPU, and one on another OS gets the canvas placeholder.

Run with:
    cd python && python -m pytest tests/test_host_rendering.py -v
"""

import os
import re
import subprocess
import sys
import time
import warnings
from contextlib import contextmanager
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import orjson  # noqa: E402
import pytest  # noqa: E402

from camoufox import host_rendering, sync_api, utils  # noqa: E402
from camoufox._warnings import FallbackWarning, LeakWarning  # noqa: E402
from camoufox.host_rendering import (  # noqa: E402
    BASELINE_OVERRIDES_PREF,
    CANVAS_PLACEHOLDER_TARGETS,
    FEATURE_BLOCKED_DEVICE,
    WEBGPU_BLOCKLIST_PREF,
    has_canvas_placeholder,
    host_gpu,
    set_webgpu,
)

HOST_GPU = ("AMD", "Radeon HD 3200 Graphics, or similar")
OTHER_GPU = ("NVIDIA Corporation", "GeForce GTX 980, or similar")
SOFTWARE_GPU = ("Mesa", "llvmpipe, or similar")
UNRECORDED_GPU = ("AMD", "Radeon Unrecorded, or similar")
WINDOWS_GPU = ("Google Inc. (NVIDIA)", "ANGLE (NVIDIA, NVIDIA GeForce GTX 980 Direct3D11 vs_5_0 ps_5_0), or similar")
WINDOWS_SOFTWARE_GPU = (
    "Google Inc. (Microsoft)",
    "ANGLE (Microsoft, Microsoft Basic Render Driver Direct3D11 vs_5_0 ps_5_0), or similar",
)


@contextmanager
def on_host(gpu, os_key="lin"):
    """A host whose Firefox renders on `gpu`; records every probe."""
    probes = []

    def probe(executable_path, headless, env, prefs):
        probes.append((executable_path, headless))
        return gpu

    with mock.patch.object(utils, "_host_os_key", lambda: os_key), mock.patch.object(
        utils, "host_gpu", probe
    ), mock.patch.object(utils, "has_display", lambda env: False), mock.patch.object(
        utils, "installed_verstr", lambda: "150.0.2"
    ), mock.patch.object(utils, "launch_path", lambda **kwargs: "/nonexistent/camoufox"):
        yield probes


def launch(**kwargs):
    kwargs.setdefault("i_know_what_im_doing", True)
    options = utils.launch_options(**kwargs)
    env = options["env"]
    chunks = sorted(
        (int(k.rsplit("_", 1)[1]), v) for k, v in env.items() if k.startswith("CAMOU_CONFIG_")
    )
    config = orjson.loads("".join(chunk for _, chunk in chunks))
    return options, config


def placeholder(options):
    return has_canvas_placeholder(options["firefox_user_prefs"])


def webgpu(options):
    """(navigator.gpu exposed, requestAdapter() blocked) for these launch options."""
    prefs = options["firefox_user_prefs"]
    return prefs["dom.webgpu.enabled"], prefs.get(WEBGPU_BLOCKLIST_PREF) == FEATURE_BLOCKED_DEVICE


class TestHostOs:
    def test_a_drawn_identity_claims_the_host_gpu_without_noise(self):
        with on_host(HOST_GPU) as probes:
            options, config = launch(os="linux")

        assert (config["webGl:vendor"], config["webGl:renderer"]) == HOST_GPU
        assert not placeholder(options)
        assert probes == [("/nonexistent/camoufox", False)]

    def test_a_software_host_claims_its_renderer_without_noise(self):
        with on_host(SOFTWARE_GPU):
            options, config = launch(os="linux")

        assert (config["webGl:vendor"], config["webGl:renderer"]) == SOFTWARE_GPU
        assert not placeholder(options)

    def test_a_host_gpu_fpgen_never_recorded_is_not_claimed_and_the_canvas_is_covered(self):
        with on_host(UNRECORDED_GPU), warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            options, config = launch(os="linux", i_know_what_im_doing=False)

        assert (config["webGl:vendor"], config["webGl:renderer"]) != UNRECORDED_GPU
        assert placeholder(options)
        assert any(issubclass(w.category, LeakWarning) and "canvas_noise=False" in str(w.message) for w in caught)

    def test_an_unrecorded_host_gpu_stays_uncovered_on_request(self):
        with on_host(UNRECORDED_GPU):
            options, _ = launch(os="linux", canvas_noise=False)

        assert not placeholder(options)

    @pytest.mark.parametrize(
        "named",
        [
            {"webgl_config": OTHER_GPU},
            {"config": {"webGl:vendor": OTHER_GPU[0], "webGl:renderer": OTHER_GPU[1]}},
            {"fingerprint_preset": {
                "navigator": {
                    "platform": "Linux x86_64",
                    "userAgent": "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0",
                },
                "webgl": {"unmaskedVendor": OTHER_GPU[0], "unmaskedRenderer": OTHER_GPU[1]},
            }},
        ],
        ids=["webgl_config", "config", "preset"],
    )
    # An NVIDIA GPU: a preset's AMD iGPU is dropped beside some core counts.
    def test_naming_the_hosts_own_gpu_claims_it_without_noise(self, named):
        with on_host(OTHER_GPU), warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            options, config = launch(os="linux", i_know_what_im_doing=False, **named)
            identity = utils.host_identity(options, None)

        assert (config["webGl:vendor"], config["webGl:renderer"]) == OTHER_GPU
        assert not placeholder(options)
        assert not [w for w in caught if "canvas_noise=False" in str(w.message)]
        assert identity == ("lin", OTHER_GPU)

    def test_contexts_of_a_launch_naming_the_hosts_gpu_refuse_another(self):
        with on_host(HOST_GPU):
            options, _ = launch(os="linux", webgl_config=HOST_GPU)
            browser = SimpleNamespace(_camoufox_host_identity=utils.host_identity(options, None))

        with pytest.raises(ValueError, match="canvas_noise=True"):
            utils.context_identity(browser, None, {
                "navigator": {"platform": "Linux x86_64"},
                "webgl": {"unmaskedVendor": OTHER_GPU[0], "unmaskedRenderer": OTHER_GPU[1]},
            })

    def test_a_named_gpu_with_no_webgl_on_the_host_covers_the_canvas(self):
        with on_host(None):
            options, _ = launch(os="linux", webgl_config=HOST_GPU)

        assert placeholder(options)

    def test_a_failed_probe_covers_a_named_gpu_and_says_so(self):
        def failing(*args):
            raise RuntimeError("Host GPU probe failed")

        with on_host(HOST_GPU), mock.patch.object(utils, "host_gpu", failing), warnings.catch_warnings(
            record=True
        ) as caught:
            warnings.simplefilter("always")
            options, _ = launch(os="linux", webgl_config=HOST_GPU)

        assert placeholder(options)
        assert any(issubclass(w.category, FallbackWarning) for w in caught)

    def test_two_different_names_are_not_the_hosts_gpu(self):
        # The config's names are the ones claimed, over webgl_config's device.
        with on_host(HOST_GPU):
            options, _ = launch(
                os="linux", webgl_config=OTHER_GPU,
                config={"webGl:vendor": HOST_GPU[0], "webGl:renderer": HOST_GPU[1]},
            )

        assert placeholder(options)

    def test_a_pinned_gpu_that_is_not_the_hosts_covers_the_canvas(self):
        with on_host(HOST_GPU) as probes:
            options, config = launch(os="linux", webgl_config=OTHER_GPU)

        assert (config["webGl:vendor"], config["webGl:renderer"]) == OTHER_GPU
        assert placeholder(options)
        assert probes == [("/nonexistent/camoufox", False)]

    def test_a_named_gpu_in_the_config_covers_the_canvas(self):
        with on_host(HOST_GPU) as probes:
            options, config = launch(
                os="linux", config={"webGl:vendor": OTHER_GPU[0], "webGl:renderer": OTHER_GPU[1]}
            )

        assert (config["webGl:vendor"], config["webGl:renderer"]) == OTHER_GPU
        assert placeholder(options)
        assert probes == [("/nonexistent/camoufox", False)]

    def test_a_pinned_gpu_stays_uncovered_on_request(self):
        with on_host(HOST_GPU):
            options, _ = launch(os="linux", webgl_config=OTHER_GPU, canvas_noise=False)

        assert not placeholder(options)

    def test_noise_on_request_needs_no_probe(self):
        with on_host(HOST_GPU) as probes:
            options, _ = launch(os="linux", canvas_noise=True)

        assert placeholder(options)
        assert probes == []


def webgl_keys(config):
    return sorted(k for k in config if k.startswith(("webGl:", "webGl2:")))


class TestWebglOffByPref:
    """#690: webgl.disabled set to True in the caller's prefs turns WebGL off for
    the launch as block_webgl does: no probe, no device, no refused GPU name."""

    def test_the_pref_probes_and_draws_nothing(self):
        with on_host(HOST_GPU) as probes:
            options, config = launch(os="linux", firefox_user_prefs={"webgl.disabled": True})

        assert probes == []
        assert webgl_keys(config) == []
        assert options["firefox_user_prefs"]["webgl.disabled"] is True

    def test_the_pref_matches_block_webgl(self):
        with on_host(HOST_GPU):
            _, by_pref = launch(os="linux", firefox_user_prefs={"webgl.disabled": True})
            _, by_option = launch(os="linux", block_webgl=True)

        assert webgl_keys(by_pref) == webgl_keys(by_option) == []

    def test_the_pref_does_not_refuse_a_gpu_fpgen_never_recorded(self):
        with on_host(HOST_GPU):
            _, config = launch(
                os="linux",
                config={"webGl:vendor": UNRECORDED_GPU[0], "webGl:renderer": UNRECORDED_GPU[1]},
                firefox_user_prefs={"webgl.disabled": True},
            )

        assert webgl_keys(config) == ["webGl:renderer", "webGl:vendor"]

    def test_the_pref_leaves_webgl_config_unused_as_block_webgl_does(self):
        with on_host(HOST_GPU) as probes:
            by_pref, pref_config = launch(
                os="linux", webgl_config=OTHER_GPU, firefox_user_prefs={"webgl.disabled": True}
            )
            by_option, option_config = launch(os="linux", webgl_config=OTHER_GPU, block_webgl=True)

        assert probes == []
        assert webgl_keys(pref_config) == webgl_keys(option_config) == []
        assert placeholder(by_pref) == placeholder(by_option)

    def test_only_a_real_true_counts(self):
        with on_host(HOST_GPU) as probes:
            _, config = launch(os="linux", firefox_user_prefs={"webgl.disabled": "true"})

        assert probes == [("/nonexistent/camoufox", False)]
        assert (config["webGl:vendor"], config["webGl:renderer"]) == HOST_GPU


class TestAnotherOs:
    def test_the_canvas_is_covered_without_a_probe(self):
        with on_host(HOST_GPU) as probes:
            options, _ = launch(os="windows")

        assert placeholder(options)
        assert probes == []

    def test_covering_the_canvas_warns(self):
        with on_host(HOST_GPU), warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            launch(os="windows", i_know_what_im_doing=False)

        assert any(
            issubclass(w.category, LeakWarning) and "canvas_noise=False" in str(w.message) for w in caught
        )

    def test_it_can_be_turned_off(self):
        with on_host(HOST_GPU):
            options, _ = launch(os="windows", canvas_noise=False)

        assert not placeholder(options)

    def test_caller_overrides_are_kept(self):
        with on_host(HOST_GPU):
            options, _ = launch(
                os="windows", firefox_user_prefs={BASELINE_OVERRIDES_PREF: "-MaxTouchPointsCollapse"}
            )

        assert options["firefox_user_prefs"][BASELINE_OVERRIDES_PREF] == ",".join(
            ("-MaxTouchPointsCollapse", *CANVAS_PLACEHOLDER_TARGETS)
        )


class TestWebGpu:
    """navigator.gpu where Firefox on the claimed device has it; the host's
    adapter only behind the host's own GPU, otherwise null as when blocklisted."""

    def test_the_host_gpu_on_windows_keeps_its_adapter(self):
        with on_host(WINDOWS_GPU, "win"):
            options, config = launch(os="windows")

        assert (config["webGl:vendor"], config["webGl:renderer"]) == WINDOWS_GPU
        assert webgpu(options) == (True, False)

    def test_software_rendering_on_windows_has_no_adapter(self):
        with on_host(WINDOWS_SOFTWARE_GPU, "win"):
            options, _ = launch(os="windows")

        assert webgpu(options) == (True, True)

    def test_windows_on_another_host_has_no_adapter(self):
        with on_host(HOST_GPU):
            options, _ = launch(os="windows")

        assert webgpu(options) == (True, True)

    def test_a_pinned_gpu_has_no_adapter(self):
        with on_host(WINDOWS_GPU, "win"):
            options, _ = launch(os="windows", webgl_config=WINDOWS_SOFTWARE_GPU)

        assert webgpu(options) == (True, True)

    def test_caller_prefs_are_kept(self):
        with on_host(HOST_GPU):
            options, _ = launch(os="linux", firefox_user_prefs={"dom.webgpu.enabled": True})

        assert webgpu(options) == (True, False)

    def test_a_caller_pref_set_to_none_is_kept(self):
        prefs = {"dom.webgpu.enabled": True, WEBGPU_BLOCKLIST_PREF: None}
        set_webgpu(prefs, "win", WINDOWS_GPU, None)

        assert prefs[WEBGPU_BLOCKLIST_PREF] is None

    def test_linux_has_no_navigator_gpu(self):
        with on_host(HOST_GPU):
            options, _ = launch(os="linux")

        assert webgpu(options) == (False, False)

    @pytest.mark.parametrize(
        "gpu, exposed",
        [(("Apple", "Apple M1, or similar"), True), (("Intel Inc.", "Intel(R) HD Graphics, or similar"), False)],
    )
    def test_macos_has_navigator_gpu_on_apple_silicon_only(self, gpu, exposed):
        with on_host(HOST_GPU):
            options, _ = launch(os="macos", webgl_config=gpu)

        assert webgpu(options) == (exposed, exposed)


def test_the_probe_ignores_what_the_launcher_adds_to_the_environment():
    """host_identity probes with the launch's env and prefs, which carry
    CAMOU_*, FONTCONFIG_FILE and prefs that choose no device; that must hit
    launch_options' cached probe."""
    from camoufox import host_rendering

    with mock.patch.object(host_rendering, "_host_gpu", return_value=HOST_GPU) as probe:
        host_gpu("/bin/camoufox", True, {"DISPLAY": ":0"}, {})
        host_gpu(
            "/bin/camoufox", True, {"DISPLAY": ":0", "CAMOU_CONFIG_1": "{}", "FONTCONFIG_FILE": "/x"},
            {"webgl.force-enabled": True},
        )

    assert probe.call_args_list[0] == probe.call_args_list[1]


def test_the_probe_keeps_the_render_node_a_caller_names():
    """The browser draws a headless page on CAMOU_HEADLESS_RENDER_NODE, so a probe
    without it read llvmpipe and the identity claimed the wrong GPU (#788)."""
    with mock.patch.object(host_rendering, "_host_gpu", return_value=HOST_GPU) as probe:
        host_gpu("/bin/camoufox", True, {"CAMOU_CONFIG_1": "{}", "CAMOU_HEADLESS_RENDER_NODE": "/dev/dri/renderD128"}, {})

    assert probe.call_args.args[2] == (("CAMOU_HEADLESS_RENDER_NODE", "/dev/dri/renderD128"),)


def test_a_per_launch_log_file_does_not_run_another_probe():
    """A caller that logs each launch to its own file (MOZ_LOG_FILE) chooses no
    device; every launch used to run its own probe browser (#497)."""
    with mock.patch.object(host_rendering, "_host_gpu", return_value=HOST_GPU) as probe:
        for launch_number in range(2):
            host_gpu(
                "/bin/camoufox", True,
                {"DISPLAY": ":0", "MOZ_LOG": "nsHttp:3", "MOZ_LOG_FILE": f"/logs/{launch_number}.txt"}, {},
            )

    assert probe.call_args_list[0] == probe.call_args_list[1]
    assert probe.call_args_list[0].args[2] == (("DISPLAY", ":0"),)


def fake_browser(tmp_path, body):
    """A `firefox` that runs the Python `body`, whatever arguments Playwright passes it."""
    script = tmp_path / "firefox"
    if sys.platform != "win32":
        script.write_text(f"#!{sys.executable}\n{body}")
        script.chmod(0o755)
        return script
    # Windows starts a program, not a script: the launcher pip makes for console
    # scripts. It takes a script whose first line names `python`, not `python.exe`.
    from pip._vendor.distlib.scripts import ScriptMaker

    script.write_text(f"#!python\n{body}")
    maker = ScriptMaker(str(tmp_path), str(tmp_path / "bin"))
    maker.executable = sys.executable
    os.mkdir(maker.target_dir)
    (made,) = maker.make(script.name)
    assert made.endswith(".exe"), made
    return Path(made)


@pytest.mark.parametrize(
    "platform, names_x",
    [("linux", True), ("win32", False), ("darwin", False)],
)
def test_a_timed_out_probe_names_a_display_only_where_there_is_one(tmp_path, monkeypatch, platform, names_x):
    browser = fake_browser(tmp_path, "import time\ntime.sleep(600)\n")
    monkeypatch.setattr(host_rendering, "HOST_GPU_PROBE_TIMEOUT_S", 2)
    monkeypatch.setattr(host_rendering.sys, "platform", platform)
    host_rendering._host_gpu.cache_clear()
    try:
        with pytest.raises(TimeoutError) as raised:
            host_gpu(str(browser), True, {}, {})
    finally:
        host_rendering._host_gpu.cache_clear()

    assert ("X connections" in str(raised.value)) == names_x
    assert "WebGL probe" in str(raised.value)


def test_a_timed_out_host_gpu_probe_takes_its_browser_down(tmp_path, monkeypatch):
    """A display that accepts connections but never answers the X handshake
    leaves Firefox hung. The launch fails, naming the display, and the hung
    browser does not outlive the probe."""
    pid_file = tmp_path / "browser.pid"
    browser = fake_browser(
        tmp_path,
        "import os, pathlib, time\n"
        f"pathlib.Path({str(pid_file)!r}).write_text(str(os.getpid()))\n"
        "time.sleep(600)\n",
    )
    monkeypatch.setattr(host_rendering, "HOST_GPU_PROBE_TIMEOUT_S", 5)
    host_rendering._host_gpu.cache_clear()
    try:
        with pytest.raises(TimeoutError, match=r"timed out after 5 s .*\(DISPLAY=:99\)"):
            host_gpu(str(browser), True, {"DISPLAY": ":99"}, {})
    finally:
        host_rendering._host_gpu.cache_clear()
    pid = int(pid_file.read_text())
    # The Playwright driver stops the browser once the probe's pipe closes.
    deadline = time.monotonic() + 10
    while process_is_running(pid):
        assert time.monotonic() < deadline, f"the probe's browser (pid {pid}) is still running"
        time.sleep(0.1)


def process_is_running(pid):
    if sys.platform == "win32":  # os.kill(pid, 0) sends CTRL_C_EVENT there
        listed = subprocess.run(["tasklist", "/FI", f"PID eq {pid}", "/NH"], capture_output=True, check=True)
        return str(pid).encode() in listed.stdout.split()
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    return True


def test_the_host_gpu_probe_reports_why_the_browser_did_not_start():
    host_rendering._host_gpu.cache_clear()
    try:
        failed = r"(?s)Host GPU probe failed while launching /nonexistent/firefox.*Failed to launch"
        with pytest.raises(RuntimeError, match=failed):
            host_gpu("/nonexistent/firefox", True, {}, {})
    finally:
        host_rendering._host_gpu.cache_clear()


def browser_on_host(gpu):
    browser = mock.MagicMock()
    browser.version = "150.0.2"
    browser._camoufox_host_identity = ("lin", gpu)
    return browser


def renderer_of(context):
    script = context.add_init_script.call_args.args[0]
    return re.search(r'setWebGLRenderer\("([^"]+)"\)', script).group(1)


class TestContextsOfAHostBrowser:
    def test_a_context_claims_the_host_os_and_gpu(self):
        browser = browser_on_host(HOST_GPU)
        sync_api.NewContext(browser)

        script = browser.new_context.return_value.add_init_script.call_args.args[0]
        assert 'setNavigatorPlatform("Linux' in script
        assert renderer_of(browser.new_context.return_value) == HOST_GPU[1]

    def test_a_context_of_a_software_host_claims_its_renderer(self):
        browser = browser_on_host(SOFTWARE_GPU)
        sync_api.NewContext(browser)

        assert renderer_of(browser.new_context.return_value) == SOFTWARE_GPU[1]

    def test_a_host_without_webgl_leaves_the_gpu_to_the_draw(self):
        browser = browser_on_host(None)
        sync_api.NewContext(browser)

        assert "llvmpipe" not in renderer_of(browser.new_context.return_value)

    def test_another_os_raises(self):
        with pytest.raises(ValueError, match="canvas_noise=True"):
            sync_api.NewContext(browser_on_host(HOST_GPU), os="windows")

    def test_a_preset_with_another_gpu_raises(self):
        preset = {
            "navigator": {"platform": "Linux x86_64"},
            "webgl": {"unmaskedVendor": OTHER_GPU[0], "unmaskedRenderer": OTHER_GPU[1]},
        }
        with pytest.raises(ValueError, match="canvas_noise=True"):
            sync_api.NewContext(browser_on_host(HOST_GPU), preset=preset)


class TestHostIdentity:
    def attach(self, noised, canvas_noise, gpu=HOST_GPU, prefs=None):
        prefs = dict(prefs or {})
        if noised:
            prefs[BASELINE_OVERRIDES_PREF] = ",".join(CANVAS_PLACEHOLDER_TARGETS)
        options = {"executable_path": "/nonexistent/camoufox", "headless": True, "env": {}, "firefox_user_prefs": prefs}
        with mock.patch.object(utils, "_host_os_key", lambda: "lin"), mock.patch.object(
            utils, "host_gpu", lambda *args: gpu
        ):
            return utils.host_identity(options, canvas_noise)

    def test_a_browser_without_noise_records_the_host(self):
        assert self.attach(False, None) == ("lin", HOST_GPU)

    def test_a_software_host_records_its_renderer(self):
        assert self.attach(False, None, SOFTWARE_GPU) == ("lin", SOFTWARE_GPU)

    def test_an_unrecorded_host_gpu_binds_no_context(self):
        """Its launch claims a drawn GPU behind the placeholder, so its contexts
        may claim any GPU instead of one fpgen has no data for."""
        assert self.attach(False, None, UNRECORDED_GPU) is None

    def test_a_noised_browser_records_nothing(self):
        assert self.attach(True, None) is None

    def test_a_browser_with_webgl_off_by_pref_records_no_gpu(self):
        assert self.attach(False, None, prefs={"webgl.disabled": True}) == ("lin", None)

    def test_only_a_real_true_turns_webgl_off(self):
        """The launch plan reads the pref the same way (#690)."""
        assert self.attach(False, None, prefs={"webgl.disabled": "true"}) == ("lin", HOST_GPU)

    @pytest.mark.parametrize("canvas_noise", [False, True])
    def test_a_callers_explicit_choice_records_nothing(self, canvas_noise):
        assert self.attach(False, canvas_noise) is None


def test_the_probes_browser_launch_gets_the_probes_bound(monkeypatch):
    # Playwright's own launch timeout is 30 s, less than a loaded machine can
    # take to start the browser (`host-gpu-probe-timeout`).
    launched = {}

    class Firefox:
        def launch(self, **options):
            launched.update(options)
            return mock.MagicMock()

    @contextmanager
    def playwright():
        yield mock.Mock(firefox=Firefox())

    monkeypatch.setattr("playwright.sync_api.sync_playwright", playwright)
    host_rendering._read_host_gpu("/nonexistent/camoufox", True, {}, {})
    assert launched["timeout"] == host_rendering.HOST_GPU_PROBE_TIMEOUT_S * 1000
