import json
import math
import os
import platform
import re
import shutil
import sys
from functools import lru_cache, wraps
from os import environ, fspath
from os.path import realpath
from pathlib import Path
from pprint import pprint
from typing import AbstractSet, Any, Callable, Dict, FrozenSet, List, Literal, Optional, Set, Tuple, Union

import numpy as np
import orjson
from platformdirs import user_cache_dir
from typing_extensions import TypeAlias
from ua_parser import user_agent_parser

from . import driver_defaults
from .addons import DefaultAddons, add_default_addons, confirm_paths
from .display import has_display, largest_display, visible_height
from .exceptions import (
    InvalidOS,
    InvalidPropertyType,
    NonFirefoxFingerprint,
    NotWritableError,
    UnknownIPLocation,
    UnknownTerritory,
)
from .fingerprints import Screen, platform_to_os, from_fpgen, from_preset, generate_fingerprint, get_random_preset, _generate_random_font_subset, draw_voice_config, fix_navigator_arch, fix_hardware_concurrency, core_count_note, reported_core_count, set_cpu_default, identity_salt, drop_audio_seed, identity_seed, locale_seed, follow_baseline_protection, present_ubuntu_firefox, fill_window_size, BASELINE_TASKBAR_HEIGHT, clamp_screen_to_display, clamp_window_dimensions, clamp_window_position, raise_screen_to_modern_floor, resample_screen_for_dpr1, set_media_devices_defaults, WINDOWS_11_MARKER_FONTS, OS_KEYS, OS_NAMES, warn_apple_silicon_over_host, claims_hevc, window_frame
from . import coherence
from .coherence import determine_ua_os
from .geolocation import get_geolocation
from .humanize import HumanizeSetting, normalize as normalize_humanize
from .ip import ExitGeo, Proxy, proxy_auth_env, proxy_auth_init_script, public_ip, public_ipv6, socks5_auth, valid_ipv4, valid_ipv6
from .locales import SELECTOR, Geolocation, handle_locales
import warnings
from random import Random, randint

from .pkgman import (
    INSTALL_DIR,
    LAUNCHER_CONSTANTS,
    OS_MAP,
    OS_NAME,
    Version,
    build_file,
    effective_version_min,
    ensure_browser_profile_dir,
    get_path,
    installed_verstr,
    launch_path,
    selected_launch_path,
    warn_if_package_outdated,
)
from .gpudisplay import (
    GPU_ENV_VAR,
    GPU_PREFS,
    GpuDisplay,
    async_prove_gpu,
    automatic_render_node,
    named_render_node,
    prove_gpu,
    select_gpu,
)
from .virtdisplay import VirtualDisplay
from ._warnings import WARNINGS_DATA, FallbackWarning, LeakWarning, _warn_from_caller
from .host_rendering import (
    RENDER_NODE_ENV,
    Gpu,
    add_canvas_placeholder,
    has_canvas_placeholder,
    host_gpu,
    renders_on_hardware,
    set_webgpu,
)
from .webgl import firefox_gpus, sample_webgl_for_screen, webgl_for_gpu

ListOrString: TypeAlias = Union[Tuple[str, ...], List[str], str]

# Camoufox preferences to cache previous pages and requests
CACHE_PREFS: Dict[str, Any] = LAUNCHER_CONSTANTS['cachePrefs']

# Prefs whose default differs between Firefox's Windows and Linux builds (all.js,
# firefox.js and StaticPrefList.yaml, checked on 158) and that a page or the
# user can observe, set to the Windows default:
#   - eat_space_to_next_word: double-click selects the trailing space too.
#   - general.autoScroll, middlemouse.*: middle click autoscrolls. Linux instead pastes the
#     X11 primary selection, firing a paste event no Windows browser sends.
#   - full-screen-api.transition-duration.*: GTK builds have no transition.
#   - ui.scrollToClick, slider.snapMultiplier, click_and_hold_track: a track
#     click pages rather than jumps (GTK otherwise reads the desktop setting),
#     a thumb dragged far off snaps back, and holding on the track stops at
#     the pointer.
# Windows-only machinery (DirectComposition, ClearType, WMF) does nothing in a
# Linux build and is left out, as is media.eme.enabled: Windows has PlayReady
# behind EME, which a Linux build cannot supply.
WINDOWS_BEHAVIOUR_PREFS: Dict[str, Any] = LAUNCHER_CONSTANTS['windowsBehaviourPrefs']

# Ubuntu GNOME's look, for a Linux identity on a launch with no real desktop.
GNOME_LOOK_PREFS: Dict[str, Any] = LAUNCHER_CONSTANTS['gnomeLook']['prefs']
WINDOWS_LOOK: Dict[str, Any] = LAUNCHER_CONSTANTS['windowsLook']
FONT_SIZE_PREFS: Dict[str, Dict[str, int]] = LAUNCHER_CONSTANTS['fontSizes']['prefs']


def desktop_look(target_os: str, host_os: str, windows_11: bool) -> Dict[str, Any]:
    """The ui.* prefs of the claimed desktop, for a launch that has none of its own.
    A Windows host answers a Windows claim itself, headless too."""
    if target_os == 'lin':
        return GNOME_LOOK_PREFS
    if target_os == 'win' and host_os == 'lin':
        return {**WINDOWS_LOOK['prefs'], **({} if windows_11 else WINDOWS_LOOK['windows10Prefs'])}
    return {}


def _physical_scale(config: Dict[str, Any], prefs: Optional[Dict[str, Any]] = None) -> float:
    """Monitor pixels per CSS pixel of the window at the scale it renders at.

    Linux reports the monitor in pixels at scale 1. On Windows and macOS the
    host's own scaling is already in the bounds and is not known here, so 1.
    """
    if OS_NAME != 'lin':
        return 1.0
    scale = _caller_scale(prefs or {})
    if scale is not None:
        return scale
    # Without a caller's pref, launch_options writes the claimed ratio as one
    return coherence.rendered_scale(float(_dpr_pref(config.get('window.devicePixelRatio') or 1)))


def _caller_scale(prefs: Dict[str, Any]) -> Optional[float]:
    """The scale a caller's layout.css.devPixelsPerPx renders at; None for the system's."""
    pref = float(prefs.get('layout.css.devPixelsPerPx') or -1)  # -1 is Firefox's "the system's"
    return coherence.rendered_scale(pref) if pref > 0 else None


def _renders_unscaled(no_display: bool, config: Dict[str, Any], prefs: Dict[str, Any]) -> bool:
    """Whether the page sees devicePixelRatio 1 whatever the host: no real display
    scales the launch, and neither its config nor its prefs name another ratio."""
    return no_display and (_caller_scale(prefs) or config.get('window.devicePixelRatio') or 1) == 1


def _check_scale_pref(prefs: Dict[str, Any]) -> None:
    """Leave a caller's layout.css.devPixelsPerPx absent or a positive number as a string (#750).

    Firefox reads <= 0 and '' as the system's scale, which is no pref: it is
    dropped, so the launcher writes the ratio it claims. A float pref is a
    string, and camoufox.cfg quits the browser on a number.
    """
    name = 'layout.css.devPixelsPerPx'
    if name not in prefs:
        return
    value = prefs[name]
    refused = ValueError(f'{name} must be a finite number written as a string, such as "1.25", not {value!r}')
    if not isinstance(value, str) or not re.fullmatch(r'([+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?)?', value):
        raise refused
    # Read off the digits: 1e-400 is positive and parses to 0
    positive = re.match(r'\+?[0.]*[1-9]', value)
    try:
        scale = coherence.f32(float(value or 0))
        # A positive pref too small to render: Gecko's app units per device
        # pixel, 60 / the pref, is no float32 (1e-40), or the pref is 0 (1e-50)
        renders = not positive or (scale > 0 and math.isfinite(coherence.f32(60 / scale)))
    except OverflowError:  # struct raises or returns inf, by format and version
        raise refused from None
    if not renders or not math.isfinite(scale):
        raise refused
    if scale <= 0:
        del prefs[name]


def _dpr_pref(ratio: Any) -> str:
    """The layout.css.devPixelsPerPx that launch_options writes for a ratio."""
    return f'{float(ratio):g}'


def _host_os_key() -> Optional[str]:
    """The host OS in fonts.json / target_os terms ('mac', 'win', 'lin')."""
    return {'Darwin': 'mac', 'Windows': 'win', 'Linux': 'lin'}.get(platform.system())


# navigator.storage.estimate().quota is not a constant: Gecko derives it from
# the disk. GetTemporaryStorageLimit() (dom/quota/ActorsParent.cpp) takes
# nsIFile::GetDiskCapacity() of the storage directory and halves it, then
# QuotaManager::GetGroupLimitForLimit() reports min(that / 5, 10 GiB) to the
# page -- so any disk of 100 GB or more reads back as exactly 10 GiB, and a
# smaller one as its own capacity / 10.
_QUOTA_FIXED_LIMIT_PREF = 'dom.quotaManager.temporaryStorage.fixedLimit'
# The pref is a signed 32-bit int in KB. Any value above 50 GiB already reports
# the 10 GiB group cap, so clamping a multi-terabyte disk changes nothing a page
# can see.
_INT32_MAX = 2**31 - 1


def quota_limit_kb(total_bytes: int) -> int:
    """The value of the fixedLimit pref for a disk of this capacity: half of it, in KB."""
    return min(total_bytes // 2 // 1024, _INT32_MAX)


def _stock_profile_disk_capacity_kb() -> Optional[int]:
    """Half the capacity of the disk a stock Firefox profile would live on, in KB.

    That is the number Gecko's own GetTemporaryStorageLimit() would compute on
    this machine, and it is what `dom.quotaManager.temporaryStorage.fixedLimit`
    takes. Capacity is always a multiple of the filesystem block size, so the
    KB conversion is exact rather than a rounding of it.

    The disk a stock profile lives on, not the one Playwright's throwaway
    profile lands on: on a host whose temp directory is a tmpfs, that profile
    sits on a RAM-sized volume no real Firefox profile would (measured here:
    3 189 253 734 from a 29.7 GiB /tmp, where the same machine's own Firefox
    reports 10 737 418 240).
    """
    home = Path.home()
    if OS_NAME == 'win':
        appdata = os.environ.get('APPDATA')
        candidates = [Path(appdata) / 'Mozilla' if appdata else home, home]
    elif OS_NAME == 'mac':
        candidates = [home / 'Library' / 'Application Support' / 'Firefox', home]
    else:
        candidates = [home / '.mozilla', home]

    for candidate in candidates:
        # The directory only exists if Firefox has ever run here; walk up to
        # the first path that does, which is on the same filesystem anyway.
        probe = candidate
        while not probe.exists() and probe != probe.parent:
            probe = probe.parent
        try:
            total = shutil.disk_usage(probe).total
        except OSError:
            continue
        if total > 0:
            return quota_limit_kb(total)
    return None


_HEVC_CODECS = ('hvc1', 'hev1')
_MEDIA_CODEC_KEYS = ('mediaCapabilities:canPlayType', 'mediaCapabilities:decodingInfo')


class _LaunchEnv(dict):
    """launch_options()'s env, and the host OS NewContext tells its contexts' HEVC answer against.

    Only a launch whose caller set no codec keys names it. A shallow copy of the
    options keeps this object; an env the caller built has none (#739)."""

    hevc_host: Optional[str] = None


def set_host_hiding_keys(config: Dict[str, Any], target_os: str, host_os: Optional[str]) -> bool:
    """Keys that stop the browser answering from this machine where the identity should answer.

    Without them the display's colour gamut and HDR, the screen's orientation and,
    for an identity of another OS, the decoders settle what a page reads (#612).
    A key the caller set is kept. Returns whether the codec keys are the launcher's
    to decide, which they are not once the caller set one.
    """
    set_into(config, 'cssMedia:colorGamut', 'srgb')
    set_into(config, 'cssMedia:dynamicRange', 'standard')
    width, height = config.get('screen.width'), config.get('screen.height')
    portrait = bool(width and height and height > width)
    set_into(config, 'screen:orientation', 'portrait-primary' if portrait else 'landscape-primary')
    set_into(config, 'screen:orientationAngle', 0)
    # HEVC is what separates the decoders a Windows or macOS Firefox has from a
    # Linux one's. On the host's own OS the real decoder answers, so a claim could
    # only be wrong there.
    owns_codecs = not any(key in config for key in _MEDIA_CODEC_KEYS)
    if target_os != host_os and owns_codecs:
        hevc = claims_hevc(target_os)
        config['mediaCapabilities:canPlayType'] = {c: 'probably' if hevc else '' for c in _HEVC_CODECS}
        config['mediaCapabilities:decodingInfo'] = {
            c: {'supported': hevc, 'smooth': hevc, 'powerEfficient': hevc} for c in _HEVC_CODECS
        }
    return owns_codecs


def _generate_fontconfig(
    fontconfig_path: str, path: Optional[Path] = None, os_dir: Optional[str] = None
) -> str:
    """
    Generates a runtime fontconfig that resolves bundled font paths absolutely.
    The bundled fonts.conf uses prefix="cwd" relative paths which break when
    Playwright's working directory differs from the browser install directory.
    Writes a patched copy to the platform cache dir (deterministic, only
    regenerated when content changes). This must not live inside the versioned
    browser bundle: the bundle is commonly baked into an image as root and run
    as a non-root user, so it is read-only at launch time.
    """
    import hashlib

    # Beside the caller's own binary when they supplied one; see get_env_vars.
    fonts_dir = str(path.parent / "fonts") if path else get_path("fonts")

    # Which directories this identity's OS may see.
    #
    # fontconfig scans <dir> RECURSIVELY, so the parent must never be named: it
    # would make every other OS's files reachable by the renderer -- hidden by
    # the allowlist for direct lookups, but still candidates for glyph fallback
    # (an emoji or CJK glyph from Segoe UI Emoji / PingFang on a machine
    # claiming Linux).
    #
    # The bundle stores each face ONCE, in a directory named for the set of
    # OSes that use it (L, M, W, LM, LW, MW, LMW) -- see
    # browser/bundle/fonts/groups.json. Storing per-OS instead meant 41% of the
    # bundle was byte-identical copies. An OS reads the four groups its letter
    # appears in, so nothing has to be hidden after the fact: a face Windows
    # must not see is simply not in a group Windows reads.
    scan_dirs = []
    groups_path = os.path.join(fonts_dir, "groups.json")
    os_key = OS_KEYS.get(os_dir or '')
    if os_key and os.path.exists(groups_path):
        # A damaged groups.json raises: the fallback below would widen the scan to
        # every OS's fonts (#186). Only an absent one means a legacy bundle.
        with open(groups_path, 'rb') as fh:
            read_by = json.loads(fh.read()).get('readBy', {}).get(os_key, [])
        scan_dirs = [
            os.path.join(fonts_dir, g)
            for g in read_by
            if os.path.isdir(os.path.join(fonts_dir, g))
        ]
    if not scan_dirs:
        # Older bundles ship fonts/<os>/ with each OS's set duplicated in full.
        if os_dir and os.path.isdir(os.path.join(fonts_dir, os_dir)):
            scan_dirs = [os.path.join(fonts_dir, os_dir)]
        else:
            # Naming the parent would put every OS's faces on the search path (#331).
            raise FileNotFoundError(
                f"No font directory for os {os_dir!r} in {fonts_dir}: groups.json is absent or none of "
                f"its readBy directories exist, and there is no {os_dir}/ directory. "
                f"The Camoufox bundle is incomplete."
            )

    fonts_conf_src = os.path.join(fontconfig_path, "fonts.conf")

    with open(fonts_conf_src, encoding='utf-8') as f:
        conf_content = f.read()

    conf_content = conf_content.replace(
        '<dir prefix="cwd">fonts</dir>',
        "\n\t".join(f'<dir>{d}</dir>' for d in scan_dirs),
    )
    # The cache is keyed by font directory and holds what the conf's scan rules made of it, so
    # the OSes that share a directory must not share a cache (#914).
    conf_content = conf_content.replace(
        '<cachedir prefix="xdg">fontconfig</cachedir>',
        f'<cachedir prefix="xdg">fontconfig/{os_dir}</cachedir>',
    )

    # INSTALL_DIR is platformdirs' user_cache_dir("camoufox"); see pkgman.
    cache_dir = str(INSTALL_DIR / 'fontconfig')
    os.makedirs(cache_dir, exist_ok=True)

    content_hash = hashlib.sha256(conf_content.encode()).hexdigest()[:12]
    runtime_conf = os.path.join(cache_dir, f'fonts-{content_hash}.conf')
    if not os.path.exists(runtime_conf):
        with open(runtime_conf, 'w', encoding='utf-8') as f:
            f.write(conf_content)

    return runtime_conf


def _check_writable_dirs(env: Optional[Dict[str, Union[str, float, bool]]] = None) -> None:
    """
    Pre-flight check: raises NotWritableError if HOME or the platform cache
    dir (platformdirs.user_cache_dir("camoufox")) is not writable.

    Camoufox needs to write to both at launch (glxtest, fontconfig, profile
    creation). On a read-only filesystem, the browser subprocess silently
    hangs for ~180s instead of failing; this catches it before spawning.
    See: https://github.com/daijro/camoufox/issues/572
    """
    home = str((env or environ).get('HOME') or os.path.expanduser('~'))
    cache_dir = user_cache_dir("camoufox")

    for label, target in (('HOME', home), ('cache directory', cache_dir)):
        existing = target
        while not os.path.exists(existing):
            parent = os.path.dirname(existing)
            if parent == existing:
                break
            existing = parent
        if not os.access(existing, os.W_OK):
            raise NotWritableError(
                f"Camoufox needs write access to the {label} ('{target}'), but "
                f"'{existing}' is not writable. Launching would otherwise hang for "
                "several minutes instead of failing clearly. Make the directory "
                "writable, or set the HOME environment variable to a writable "
                "directory before launching."
            )


def warn_if_executable_predates_playwright(path: Optional[Path]) -> None:
    """Warn when a caller's own binary is older than their Playwright needs.

    A managed install below the floor is simply upgraded (pkgman resolves it),
    but `executable_path` deliberately bypasses that -- the caller supplied the
    binary, so we neither replace it nor download another. That leaves the one
    pairing nothing checks: an old build driven by Playwright >= 1.61, which
    sends viewport fields the older Juggler schema rejects.

    This warns rather than raises, because the pairing is not always fatal.
    Camoufox defaults to no_viewport when it spoofs window dimensions
    (sync_api), and Playwright then never sends Browser.setDefaultViewport --
    so the default path works on an old build. It breaks only when a viewport
    is set explicitly, and then the error is a bare "Protocol error
    (Browser.setDefaultViewport)" with nothing pointing at the real cause.
    Refusing to launch would break setups that currently work.

    The version comes from the bundle's own application.ini (what packages
    ship), falling back to version.json (what an unpackaged objdir build with a
    managed-style layout might carry). A build with neither tells us nothing,
    so it is left alone.
    """
    if path is None:
        return
    # Packages ship application.ini but no version.json, so for every real
    # executable_path the version.json read below raised FileNotFoundError and
    # this function silently returned -- it had never fired for anyone (#102).
    installed = _bundle_version(path)
    if installed is None:
        try:
            installed = Version.from_path(Path(path).parent)
        except (FileNotFoundError, KeyError, ValueError):
            return

    required = effective_version_min()
    if installed >= required:
        return

    warnings.warn(
        f"The Camoufox build at {path} is {installed.build}, but Playwright "
        f"{_resolved_playwright_version_str()} needs at least {required.build}. "
        "Contexts created with an explicit viewport will fail with "
        '"Protocol error (Browser.setDefaultViewport)". Update the build, or pin '
        "playwright<1.61.",
        RuntimeWarning,
        stacklevel=3,
    )


def _bundle_version(path: Optional[Path]) -> Optional[Version]:
    """The build at `path` as a Version, on the axis Version compares, from the
    `[App] Version=` of its own application.ini (pkgman.build_file).

    Version.__lt__/__eq__ compare `sorted_rel`, which is derived from the BUILD
    TAG (`beta.31`) -- not the Firefox version. PLAYWRIGHT_BROWSER_FLOORS is
    keyed the same way (`beta.30`). `Version=` carries both halves as
    `<firefox>-<build>`; this splits them so the result can stand in for
    Version.from_path() where a package has no version.json (#102).

    Returns None -- never raises, since it feeds a warning -- on no path, no
    readable file, or a value with no `-<build>` half: a version with no build
    tag cannot be placed on the floor axis, and guessing one would produce a
    confident wrong answer.
    """
    if path is None:
        return None
    try:
        version, sep, build = resolve_verstr(path).partition("-")
    except (OSError, ValueError):
        return None
    if not sep or not build:
        return None
    try:
        return Version(build=build, version=version)
    except (ValueError, IndexError):
        # Version.__post_init__ indexes each dot-separated build token; an
        # empty token ("beta.") raises IndexError. Never-raises contract.
        return None


def _resolved_playwright_version_str() -> str:
    from importlib.metadata import version

    try:
        return version('playwright')
    except Exception:
        return 'the installed version'


def get_pref_env_vars(prefs: Dict[str, Any]) -> Dict[str, str]:
    """
    Pass the launcher's Firefox prefs to browser/settings/camoufox.cfg, which applies them
    at STARTUP (CAMOU_PREFS_1..N, chunked like CAMOU_CONFIG).

    Playwright's non-persistent launch writes no user.js: firefox_user_prefs only
    reach the browser at runtime, through juggler's Browser.enable, after startup.
    Anything Gecko reads during startup therefore raced or never applied -- e.g.
    intl.locale.requested lost the race against the parent's pre-created
    dom.properties string bundles on Windows (fr-FR validation messages English
    in 3 of 4 launches), and mirror-once prefs such as
    gfx.bundled-fonts.activate were ignored outright.
    """
    if not prefs:
        return {}
    # ASCII only: on Windows autoconfig's getenv() reads the environment through
    # the ANSI code page, which would mangle a raw UTF-8 pref value (\u escapes
    # survive it and JSON.parse restores them).
    data = json.dumps(prefs, ensure_ascii=True, separators=(',', ':'))
    chunk_size = 2047 if OS_NAME == 'win' else 32767
    return {
        f"CAMOU_PREFS_{(i // chunk_size) + 1}": data[i : i + chunk_size]
        for i in range(0, len(data), chunk_size)
    }


def get_env_vars(
    config_map: Dict[str, str],
    user_agent_os: str,
    path: Optional[Path] = None,
) -> Dict[str, Union[str, float, bool]]:
    """
    Gets a dictionary of environment variables for Camoufox.

    `path` is the caller's own executable, when they supplied one. The bundled
    fontconfig is read from beside that binary rather than from the managed
    install, the same way _load_properties() already treats properties.json:
    a caller running their own build should not be resolved against, or made
    to download, a different one.
    """
    env_vars: Dict[str, Union[str, float, bool]] = {}
    try:
        config_str = orjson.dumps(config_map).decode('utf-8')
    except orjson.JSONEncodeError as e:
        raise InvalidPropertyType(f"The config cannot be serialized to JSON: {e}") from e

    # Split the config into chunks
    chunk_size = 2047 if OS_NAME == 'win' else 32767
    for i in range(0, len(config_str), chunk_size):
        env_vars[f"CAMOU_CONFIG_{(i // chunk_size) + 1}"] = config_str[i : i + chunk_size]

    if OS_NAME == 'lin':
        # https://github.com/coryking/camoufox/commit/f21eeb2850a74cc104fb57e17e0a2fa27b7a2a28
        # Thanks @coryking
        # The fontconfig directories are named for the OS ('linux'), not its key ('lin').
        os_dir = OS_NAMES.get(user_agent_os, user_agent_os)

        # v150+ uses "fontconfig/"; older bundles shipped "fontconfigs/".
        def _bundle_path(*parts: str) -> str:
            if path:
                return str(path.parent.joinpath(*parts))
            return get_path(os.path.join(*parts))

        fontconfig_path = _bundle_path("fontconfig", os_dir)
        if not os.path.exists(os.path.join(fontconfig_path, "fonts.conf")):
            fontconfig_path = _bundle_path("fontconfigs", os_dir)

        if not os.path.exists(os.path.join(fontconfig_path, "fonts.conf")):
            raise FileNotFoundError(
                f"fonts.conf not found in {fontconfig_path}; the Camoufox bundle is incomplete."
            )

        env_vars['FONTCONFIG_FILE'] = _generate_fontconfig(fontconfig_path, path=path, os_dir=os_dir)

    return env_vars


def _load_properties(path: Optional[Path] = None) -> Dict[str, Dict[str, str]]:
    """
    Loads the properties.json file: property -> its entry. An entry with a
    "removed" field is a key the browser no longer reads; it stays declared so
    that older libraries, which reject undeclared keys, still launch.
    """
    prop_file = build_file(path, "properties.json") if path else get_path("properties.json")
    with open(prop_file, "rb") as f:
        prop_dict = orjson.loads(f.read())

    return {prop['property']: prop for prop in prop_dict}


def validate_config(config_map: Dict[str, str], path: Optional[Path] = None) -> None:
    """
    Validates the config map.
    """
    properties = _load_properties(path=path)

    for key, value in config_map.items():
        entry = properties.get(key)
        if not entry:
            if key == 'voices:speechd':
                LeakWarning.warn('voices_unread')
            print(f'Skipping unknown patch {key}')
            continue  # Not supported by this browser version: reported, then skipped
        if 'removed' in entry:
            print(f'Skipping {key}: removed in {entry["removed"]}, it has no effect')
            continue
        expected_type = entry['type']

        if not validate_type(value, expected_type):
            raise InvalidPropertyType(
                f"Invalid type for property {key}. Expected {expected_type}, got {type(value).__name__}"
            )

        if key == 'timezone':
            validate_timezone(value)
        if key == 'voices':
            validate_voices(value)
        if key == 'voices:speechd':
            validate_speechd_voices(value)


def validate_type(value: Any, expected_type: str) -> bool:
    """
    Validates the type of the value.
    """
    if expected_type == "str":
        return isinstance(value, str)
    elif expected_type == "int":
        return isinstance(value, int) or (isinstance(value, float) and value.is_integer())
    elif expected_type == "uint":
        return (
            isinstance(value, int) or (isinstance(value, float) and value.is_integer())
        ) and value >= 0
    elif expected_type == "double":
        return isinstance(value, (float, int))
    elif expected_type == "bool":
        return isinstance(value, bool)
    elif expected_type == "array":
        return isinstance(value, list)
    elif expected_type == "dict":
        return isinstance(value, dict)
    else:
        return False


@lru_cache(maxsize=None)
def _timezones() -> FrozenSet[str]:
    path = Path(__file__).parent / 'timezones.json'
    return frozenset(json.loads(path.read_text(encoding='utf-8'))['zones'])


def validate_timezone(zone: Any) -> None:
    """
    Raises unless ICU, which the browser resolves `timezone` with, knows the
    zone: a name in its list, spelled exactly, or a GMT offset. A browser given
    any other crashes without naming the value.
    """
    if isinstance(zone, str) and (
        zone in _timezones()
        or re.fullmatch(r'GMT[+-]([01]?[0-9]|2[0-3])(:?[0-5][0-9])?', zone, re.I)
    ):
        return
    raise InvalidPropertyType(
        f"Invalid timezone {zone!r}: expected an IANA name, spelled exactly, such as 'Europe/Paris' or 'UTC'."
    )


# The five fields MaskConfig::MVoices() requires of every `voices` entry. It
# skips anything missing one of them, so a bare "Name:lang:type" string or a
# half-filled object registers nothing -- and a voice list that registers
# nothing leaves the host's native voices exposed. Reject the bad shape here,
# before launch, instead of letting it degrade silently in the browser (#731).
VOICE_FIELDS: Tuple[str, ...] = ('lang', 'name', 'voiceUri', 'isDefault', 'isLocalService')


def validate_voices(voices: Any) -> None:
    """
    Validates that every `voices` entry is a complete voice object.
    """
    if not isinstance(voices, list):
        raise InvalidPropertyType(
            f"Invalid type for property voices. Expected array, got {type(voices).__name__}"
        )

    for index, voice in enumerate(voices):
        if not isinstance(voice, dict):
            raise InvalidPropertyType(
                f"Invalid voices[{index}]: expected an object with "
                f"{{{', '.join(VOICE_FIELDS)}}}, got {type(voice).__name__} "
                f"({voice!r}). Camoufox needs full voice objects, not names."
            )
        missing = [field for field in VOICE_FIELDS if field not in voice]
        if missing:
            raise InvalidPropertyType(
                f"Invalid voices[{index}]: missing {', '.join(missing)}. "
                f"Every voice needs {{{', '.join(VOICE_FIELDS)}}}."
            )


def validate_speechd_voices(grid: Any) -> None:
    """
    Validates a `voices:speechd` grid: {"languages": [[name, lang], ...],
    "variants": [name, ...]}, the shape MaskConfig::MSpeechdVoices() expands.
    """
    languages = grid.get('languages') if isinstance(grid, dict) else None
    variants = grid.get('variants') if isinstance(grid, dict) else None
    if not (
        isinstance(languages, list)
        and all(
            isinstance(entry, list) and len(entry) == 2 and all(isinstance(x, str) for x in entry)
            for entry in languages
        )
        and isinstance(variants, list)
        and all(isinstance(v, str) for v in variants)
    ):
        raise InvalidPropertyType(
            'Invalid voices:speechd: expected {"languages": [[name, lang], ...], "variants": [name, ...]}'
        )


def get_target_os(config: Dict[str, Any]) -> Literal['mac', 'win', 'lin']:
    """
    Gets the OS from the config if the user agent is set,
    otherwise returns the OS of the current system.
    """
    if config.get("navigator.userAgent"):
        return determine_ua_os(config["navigator.userAgent"])
    return OS_NAME


def get_screen_cons(headless: Optional[bool] = None) -> Optional[Screen]:
    """
    Determines a sane viewport size for Camoufox if being ran in headful mode.

    Bounds are CSS pixels, the unit Firefox lays its windows out in -- see
    camoufox.display for why that differs from the monitor's physical size.
    """
    if headless is True:
        return None  # Skip if headless
    display = largest_display()
    if display is None:
        return None  # Skip if the display can't be probed
    return Screen(max_width=display.width, max_height=display.height)


def update_fonts(config: Dict[str, Any], target_os: str) -> None:
    """
    Updates the fonts for the target OS.
    """
    with open(os.path.join(os.path.dirname(__file__), "fonts.json"), "rb") as f:
        fonts = orjson.loads(f.read())[target_os]

    # Merge with existing fonts
    if 'fonts' in config:
        config['fonts'] = np.unique(fonts + config['fonts']).tolist()
    else:
        config['fonts'] = fonts


def check_custom_fingerprint(fingerprint: Dict[str, Any]) -> None:
    """
    Asserts that the passed fingerprint is a valid Firefox fingerprint,
    and warns the user that passing their own fingerprint is not recommended.
    """
    # Check what the browser is
    user_agent = (fingerprint.get('navigator') or {}).get('userAgent') or ''
    browser_name = user_agent_parser.ParseUserAgent(user_agent).get('family', 'Non-Firefox')
    if browser_name != 'Firefox':
        raise NonFirefoxFingerprint(
            f'"{browser_name}" fingerprints are not supported in Camoufox. '
            'Using fingerprints from a browser other than Firefox WILL lead to detection. '
            'If this is intentional, pass `i_know_what_im_doing=True`.'
        )

    LeakWarning.warn('custom_fingerprint', False)


def cpu_identity_pref(config: Dict[str, Any]) -> int:
    """general.cpu_identity for the identity's CPU: 0 compute as the host, 1
    Intel x86, 2 AMD x86, 3 ARM64 (every ARM64 CPU computes alike)."""
    arch, maker = config.get('cpu:arch'), config.get('cpu:manufacturer')
    table = LAUNCHER_CONSTANTS['cpuIdentityPref']
    if arch == 'arm':
        return table['arm']
    return table.get(f'x86/{maker}', 0) if arch in ('x86', None) else 0


def attach_cpu_identity(browser: Any, from_options: Dict[str, Any]) -> None:
    """Record the launch's general.cpu_identity and core count: every context of
    the browser computes as that CPU, on those cores."""
    browser._camoufox_cpu_identity = from_options.get('firefox_user_prefs', {}).get('general.cpu_identity')
    browser._camoufox_launch_cores = _launch_config(from_options).get('navigator.hardwareConcurrency')


def launch_core_count(browser: Any) -> Optional[int]:
    """The navigator.hardwareConcurrency `browser`'s launch reports, or None: a
    browser the launcher did not start."""
    return vars(browser).get('_camoufox_launch_cores')


def launch_cpu_arch(browser: Any) -> Optional[str]:
    """The CPU architecture `browser` computes as, from its launch's general.cpu_identity,
    or None: a browser the launcher did not start, or one that computes as the host (0)."""
    pref = vars(browser).get('_camoufox_cpu_identity')
    return next((key.split('/')[0] for key, value in LAUNCHER_CONSTANTS['cpuIdentityPref'].items()
                 if pref and value == pref), None)


def attach_hevc_host(browser: Any, from_options: Dict[str, Any]) -> None:
    """Record the host OS for NewContext, whose contexts are each told their own
    HEVC answer; None where the launch's codec keys are not the launcher's (#739)."""
    browser._camoufox_hevc_host = getattr(from_options.get('env'), 'hevc_host', None)


def launch_hevc_host(browser: Any) -> Optional[str]:
    """attach_hevc_host's record, or None: a browser the launcher did not start."""
    return vars(browser).get('_camoufox_hevc_host')


def vpx_realtime_only(config: Dict[str, Any], target_os: str) -> bool:
    """media.libvpx.realtime_only: Firefox builds libvpx realtime-only for
    Windows and Linux on ARM64 (not macOS), which changes the WebCodecs VP8/VP9
    encoders' output and rejects quality-mode VP8 outright."""
    return config.get('cpu:arch') == 'arm' and target_os in ('win', 'lin')


_CPU_OS_NAMES = {'windows': 'win', 'macos': 'mac', 'linux': 'lin'}


def _os_for_cpu(
    cpu: Any, os: Optional[ListOrString], cores: Any = None, cores_note: str = ''
) -> ListOrString:
    """The OSes a machine with this CPU can run, among those asked for.

    Raises ValueError when the CPU is malformed or none of them can. With no
    OS asked for, only OSes with a GPU fpgen recorded beside such a CPU are
    drawn: an ARM identity is a Mac, or Linux rendering with llvmpipe, until
    Windows-on-ARM or Linux-on-ARM GPUs are recorded. `cores` is the count the
    identity reports whatever it draws (reported_core_count): an x86 Mac is one of
    Intel's, so a count none of those has rules macOS out, with `cores_note`.
    """
    asked = [os] if isinstance(os, str) else list(os or _CPU_OS_NAMES)
    check_valid_os(asked)
    errors, fits = [], []
    for name in asked:
        try:
            resolved = coherence.resolve_cpu(cpu, _CPU_OS_NAMES[name])
        except ValueError as exc:
            errors.append(str(exc))
            continue
        if (
            name == 'macos' and resolved.get('cpu:arch') == 'x86'
            and isinstance(cores, int) and cores not in coherence.INTEL_MAC_DGPU_CORES
        ):
            errors.append(f'no Intel Mac reports {cores} logical cores. {cores_note}')
            continue
        if os is None and not any(
            coherence.gpu_fits_cpu(r, _CPU_OS_NAMES[name], resolved.get('cpu:arch'), resolved.get('cpu:manufacturer'))
            for _, r in firefox_gpus(_CPU_OS_NAMES[name])
        ):
            errors.append(f'fpgen has recorded no {name} GPU beside that CPU')
            continue
        fits.append(name)
    if not fits:
        raise ValueError(f'cpu={cpu!r}: ' + '; '.join(dict.fromkeys(errors)))
    return fits[0] if len(fits) == 1 else fits


def check_valid_os(os: ListOrString) -> None:
    """
    Checks if the target OS is valid.
    """
    if not isinstance(os, str):
        for os_name in os:
            check_valid_os(os_name)
        return
    # Assert that the OS is lowercase
    if not os.islower():
        raise InvalidOS(f"OS values must be lowercase: '{os}'")
    # Assert that the OS is supported by Camoufox
    if os not in ('windows', 'macos', 'linux'):
        raise InvalidOS(f"Camoufox does not support the OS: '{os}'")


def merge_into(target: Dict[str, Any], source: Dict[str, Any]) -> None:
    """
    Merges new keys/values from the source dictionary into the target dictionary.
    Given that the key does not exist in the target dictionary.
    """
    for key, value in source.items():
        if key not in target:
            target[key] = value


def set_into(target: Dict[str, Any], key: str, value: Any) -> None:
    """
    Sets a new key/value into the target dictionary.
    Given that the key does not exist in the target dictionary.
    """
    if key not in target:
        target[key] = value


def is_domain_set(
    config: Dict[str, Any],
    *properties: str,
) -> bool:
    """
    Checks if a domain is set in the config.
    """
    for prop in properties:
        # If the . prefix exists, check if the domain is a prefix of any key in the config
        if prop[-1] in ('.', ':'):
            if any(key.startswith(prop) for key in config):
                return True
        # Otherwise, check if the domain is a direct key in the config
        else:
            if prop in config:
                return True
    return False


def _keeps_ipv6(
    geolocation: Geolocation, geoip_db: Optional[str], i_know_what_im_doing: bool
) -> bool:
    """Whether this host has a public IPv6 address that geolocates where the
    IPv4 identity does (same timezone and country). Warns when it has one that
    does not. Only the place matters, so no locale is drawn for it (#784)."""
    ipv6 = public_ipv6()
    if ipv6 is None:
        return False
    try:
        elsewhere = get_geolocation(ipv6, geoip_db=geoip_db, draw_locale=False)
    except UnknownIPLocation:
        elsewhere = None
    if (
        elsewhere
        and elsewhere.timezone == geolocation.timezone
        and elsewhere.territory == geolocation.territory
    ):
        return True
    LeakWarning.warn('ipv6_elsewhere', i_know_what_im_doing)
    return False


def warn_kept_incoherent(violations: List[coherence.Violation]) -> None:
    """
    Warns for each coherence violation the launch left in place because the
    caller set the values involved. Camoufox does not overwrite what the caller
    passed, but an identity no real machine presents is detectable, and a
    caller that records its identities needs to know that it holds one (#956).
    """
    for violation in violations:
        if violation.kept:
            _warn_from_caller(
                WARNINGS_DATA['caller_value_incoherent'].format(keys=', '.join(violation.kept), detail=violation.detail),
                LeakWarning,
            )


def warn_other_firefox(config: Dict[str, Any], caller_keys: AbstractSet[str], executable_path: Optional[Path]) -> None:
    """
    Warns when a user agent the caller set names another Firefox than the one
    that runs: every feature a page tests for says which one does. Not a
    coherence rule: ff_version rewrites the drawn user agent on purpose, so only
    the caller's own keys are read (#885).
    """
    claimed = {
        key: match[1]
        for key in ('navigator.userAgent', 'headers.User-Agent')
        if key in caller_keys and (match := re.search(r'Firefox/(\d+)', str(config[key])))
    }
    if not claimed:
        return
    try:
        running = resolve_verstr(executable_path).split('.', 1)[0]
    except (OSError, ValueError):
        return  # ff_version launches a build whose version cannot be read
    other = {key: major for key, major in claimed.items() if major != running}
    if other:
        detail = (f'the user agent claims Firefox {", ".join(sorted(set(other.values())))}, '
                  f'and the browser that runs is Firefox {running}')
        warn_kept_incoherent([coherence.Violation('firefox-version', detail, tuple(other))])


def warn_manual_config(config: Dict[str, Any]) -> None:
    """
    Warns the user if they are manually setting properties that Camoufox already sets internally.
    """
    # Manual locale setting
    if is_domain_set(
        config, 'navigator.language', 'headers.Accept-Language', 'locale:'
    ):
        LeakWarning.warn('locale', False)
    # Manual geolocation and timezone setting
    if is_domain_set(config, 'geolocation:', 'timezone'):
        LeakWarning.warn('geolocation', False)
    # Manual User-Agent setting
    if is_domain_set(config, 'headers.User-Agent'):
        LeakWarning.warn('header-ua', False)
    # Manual navigator setting
    if is_domain_set(config, 'navigator.'):
        LeakWarning.warn('navigator', False)
    # Touchscreen digitizer spoofing. Called out separately from the blanket
    # navigator warning because the knock-on effects reach past navigator into
    # CSS pointer media queries and the TouchEvent interfaces.
    if is_domain_set(config, 'navigator.maxTouchPoints'):
        LeakWarning.warn('max_touch_points', False)
    if config.get('instantAnimations'):
        LeakWarning.warn('instant_animations', False)
    # Manual screen/window setting
    if is_domain_set(config, 'screen.', 'window.', 'document.body.'):
        LeakWarning.warn('viewport', False)


# #162 (B): each spoofed OS's generics (monospace, serif, sans-serif). Without
# them, generics resolve through the HOST's font.name-list.* prefs (Menlo on a
# mac host, Consolas on a Windows host), which the launch font mask refuses, so
# monospace fell to the first allowed family: Arial or Arimo. Every family is
# in that OS's fonts.json (tests/test_generic_font_prefs.py). Kept identical to
# goapi's genericFamilies (goapi/fontconfig.go). Linux has no entry: its generics
# are the chains in browser/additions/camoucfg/FontAliasesLinux.hpp (#333).
# ponytail: x-western and x-unicode only; other lang groups keep the host
# default until the browser-side fix (W1) lands.
GENERIC_FONT_FAMILIES = {
    'win': ('Consolas, Courier New', 'Times New Roman', 'Arial'),
    'mac': ('Menlo, Courier New', 'Times', 'Helvetica'),
}


def generic_font_prefs(target_os: str) -> Dict[str, str]:
    families = GENERIC_FONT_FAMILIES.get(target_os)
    if not families:
        return {}
    prefs = {}
    for lang in ('x-western', 'x-unicode'):
        for generic, value in zip(('monospace', 'serif', 'sans-serif'), families):
            prefs[f'font.name-list.{generic}.{lang}'] = value
    return prefs


def saved_pref(profile_dir: Optional[str], pref: str) -> Any:
    """The value a persistent profile's prefs.js holds for pref, if any."""
    if not profile_dir:
        return None
    try:
        with open(os.path.join(profile_dir, 'prefs.js'), encoding='utf-8') as f:
            text = f.read()
    except OSError:
        return None
    m = re.search(r'user_pref\("' + re.escape(pref) + r'",\s*(.+?)\);', text)
    if not m:
        return None
    try:
        return json.loads(m.group(1))
    except ValueError:
        return m.group(1)


def set_toggle_pref(prefs: Dict[str, Any], pref: str, on: bool, stock: Any, toggled: Any,
                    profile_dir: Optional[str]) -> None:
    """Write a toggle only when on, or to clear a persistent non-stock value."""
    if on:
        prefs.setdefault(pref, toggled)
        return
    saved = saved_pref(profile_dir, pref)
    if saved is not None and saved != stock:
        prefs.setdefault(pref, stock)


_WINDOW_DIM_KEYS = (
    'window.outerWidth',
    'window.outerHeight',
    'window.innerWidth',
    'window.innerHeight',
)


def _camou_config_blob(from_options: Optional[Dict[str, Any]]) -> str:
    """The CAMOU_CONFIG_<n> env chunks of a launch_options() dict, joined in index order."""
    env = (from_options or {}).get('env') or {}
    chunks = [(int(k.rsplit('_', 1)[1]), v) for k, v in env.items() if k.startswith('CAMOU_CONFIG_')]
    return ''.join(v for _, v in sorted(chunks))


def launch_os(from_options: Dict[str, Any]) -> str:
    """The OS ('macos', 'windows' or 'linux') of the identity these launch
    options claim, the host's when they claim no user agent."""
    blob = _camou_config_blob(from_options)
    return OS_NAMES[get_target_os(orjson.loads(blob) if blob else {})]


def pinned_core_count(from_options: Dict[str, Any]) -> Optional[int]:
    """The core count the browser must be pinned to for these launch options,
    or None: the identity's navigator.hardwareConcurrency when this host can
    honour it (see cpu_affinity), so a page measuring parallelism sees the
    reported number."""
    from .cpu_affinity import host_cores, supported

    blob = _camou_config_blob(from_options)
    if not blob or not supported():
        return None
    try:
        value = orjson.loads(blob).get('navigator.hardwareConcurrency')
    except (orjson.JSONDecodeError, AttributeError):
        return None
    cores = host_cores()
    if isinstance(value, int) and cores and 1 <= value < len(cores):
        return value
    return None


def driver_pid(playwright: Any) -> Optional[int]:
    """PID of the Playwright driver that will spawn the browser (its children
    inherit the CPU affinity we set on it)."""
    try:
        impl = getattr(playwright, '_impl_obj', playwright)
        return int(impl._connection._transport._proc.pid)
    except Exception:
        return None


def spoofs_window_dimensions(from_options: Dict[str, Any]) -> bool:
    """
    Whether the CAMOU_CONFIG in a set of launch options spoofs any window
    dimension. The config is chunked across CAMOU_CONFIG_<n> env vars, so
    reassemble it in index order before looking.
    """
    blob = _camou_config_blob(from_options)
    return any(key in blob for key in _WINDOW_DIM_KEYS)


# Playwright emulates four media features on every context it creates, whether
# or not the caller asked: `colorScheme` defaults to "light" and reducedMotion /
# forcedColors / contrast to their no-preference values. That is an override, not
# a passthrough -- the page then reports it whatever the host is set to, so a
# desktop in dark mode still reads `(prefers-color-scheme: light)`, where stock
# Firefox on that machine reads dark (measured 2026-09-18, headed on a private
# Xvfb with GTK_THEME=Adwaita:dark: stock dark, camoufox light, camoufox with
# these defaults dark). "no-override" is Playwright's own opt-out: it sends no
# emulation at all and the browser answers from the host.
STOCK_MEDIA_DEFAULTS = {
    'color_scheme': 'no-override',
    'reduced_motion': 'no-override',
    'forced_colors': 'no-override',
    'contrast': 'no-override',
}


def _launch_config(from_options: Optional[Dict[str, Any]]) -> Dict[str, Any]:
    """The CAMOU_CONFIG a launch_options() dict carries ({} when it has none).

    Raises orjson.JSONDecodeError on a corrupt config rather than reporting it as absent.
    """
    return orjson.loads(_camou_config_blob(from_options) or '{}')


def attach_launch_fonts(target: Any, from_options: Optional[Dict[str, Any]]) -> Any:
    """
    Record the launch-level font list on the browser, with the OS it is
    of: NewContext gives it to a context of that OS (#790),
    and warns when another context asks for fonts it excluded.

    The launch font list becomes a process-wide whitelist: gfxPlatformFontList's
    constructor writes it to font.system.whitelist, and ApplyWhitelist() then
    DELETES every other family from mFontFamilies. A per-context setFontList()
    can only narrow what is left, so a family the launch config dropped can
    never be added back by a context (#44).
    """
    cfg = _launch_config(from_options)
    if cfg.get('fonts'):
        try:
            target._camoufox_launch_fonts = {k: cfg.get(k) for k in ('navigator.platform', 'fonts')}
        except AttributeError:
            pass  # a Playwright object that does not accept attributes
    return target


def starts_maximized(cfg: Dict[str, Any]) -> bool:
    """CamoufoxWindow.sys.mjs's fillsClaimedScreen for a headless Linux claim, which
    then has no shadow around it: change both."""
    outer_w, outer_h = cfg.get('window.outerWidth') or 0, cfg.get('window.outerHeight') or 0
    avail_w = cfg.get('screen.availWidth') or cfg.get('screen.width')
    avail_h = cfg.get('screen.availHeight') or cfg.get('screen.height')
    inner_w = cfg.get('window.innerWidth')
    return bool(
        avail_w and avail_h
        and (not inner_w or inner_w == outer_w) and not cfg.get('window.innerHeight')
        and outer_w >= avail_w and outer_h >= 0.9 * avail_h
    )


def launch_fonts(browser: Any) -> Optional[Dict[str, Any]]:
    """attach_launch_fonts' record, or None: a browser the launcher did not start,
    or one launched with no font list."""
    return vars(browser).get('_camoufox_launch_fonts')


def attach_launch_window(
    target: Any, from_options: Optional[Dict[str, Any]], virtual_display: bool = False
) -> Any:
    """Record the launch window and screen on the browser for NewContext (#164).

    The launch window is process-wide (browser-init.patch resizes the real window
    once), so every context shares it; a context can only claim a viewport inside
    it and a screen that holds it. 1280x1040 is browser-init.patch's default when
    the config sets no outer size.
    """
    cfg = _launch_config(from_options)
    platform = cfg.get('navigator.platform')
    claimed = OS_KEYS[platform_to_os(platform)] if platform else OS_MAP[sys.platform]
    options = from_options or {}
    headless = bool(options.get('headless'))
    frame = window_frame(claimed, headless, virtual_display, starts_maximized(cfg))
    try:
        target._camoufox_launch_window = {
            'frame': frame,
            'outer': (cfg.get('window.outerWidth') or 1280, cfg.get('window.outerHeight') or 1040),
            'inner': (cfg.get('window.innerWidth'), cfg.get('window.innerHeight')),
            'screen': (cfg.get('screen.width'), cfg.get('screen.height')),
            'unscaled': _renders_unscaled(headless or virtual_display, cfg, options.get('firefox_user_prefs') or {}),
        }
    except AttributeError:
        pass  # a Playwright object that does not accept attributes
    return target


def warn_fonts_excluded_by_launch(browser: Any, context_fonts: Optional[List[str]]) -> None:
    """Warn when a context's fonts cannot appear because the launch whitelist dropped them."""
    record = launch_fonts(browser)
    if not record or not context_fonts:
        return
    missing = sorted(set(context_fonts) - set(record['fonts']))
    if not missing:
        return
    shown = ', '.join(missing[:5]) + (f", and {len(missing) - 5} more" if len(missing) > 5 else '')
    warnings.warn(
        f"{len(missing)} of this context's fonts cannot be rendered because the "
        f"browser was launched with a different font set: {shown}. "
        "The launch-level font list becomes a process-wide whitelist and every "
        "other family is dropped from the font list entirely, so a per-context "
        "setFontList() can only narrow it, never restore a family (#44). "
        "Launch one browser per OS, or pass the same os= at launch, if the "
        "context's fonts matter.",
        UserWarning,
        stacklevel=3,
    )


def _wrap_context_factories(target: Any, adjust: Any) -> Any:
    """Run `adjust(kwargs)` before every new_page()/new_context() call on `target`."""
    for name in ('new_page', 'new_context'):
        original = getattr(target, name, None)
        if original is None:
            continue

        def wrap(original: Any) -> Any:
            @wraps(original)
            def wrapper(*args: Any, **kwargs: Any) -> Any:
                adjust(kwargs)
                # Works for both sync and async: async returns the coroutine
                # unawaited, and the caller awaits it as usual.
                return original(*args, **kwargs)

            return wrapper

        setattr(target, name, wrap(original))
    return target


def attach_stock_media_defaults(target: Any) -> Any:
    """Default new_page()/new_context() to the host's own media features.

    Explicit color_scheme= / reduced_motion= / forced_colors= / contrast= from
    the caller always wins; this only replaces Playwright's silent defaults.
    """

    def adjust(kwargs: Dict[str, Any]) -> None:
        for option, value in STOCK_MEDIA_DEFAULTS.items():
            kwargs.setdefault(option, value)

    return _wrap_context_factories(target, adjust)


def attach_desktop_only_warning(target: Any) -> Any:
    """Warn when new_page()/new_context() asks for is_mobile: Camoufox only has
    desktop identities, and Juggler ignores the option (TargetRegistry.js)."""

    def adjust(kwargs: Dict[str, Any]) -> None:
        if kwargs.get('is_mobile'):
            LeakWarning.warn('is_mobile')

    return _wrap_context_factories(target, adjust)


def attach_no_viewport_default(target: Any) -> Any:
    """
    Default new_page()/new_context() to no_viewport=True.

    Playwright applies a 1280x720 viewport by default, which makes Juggler ask
    the content window to become 1280x720 (TargetRegistry.updateViewportSize).
    When Camoufox is pinning the window to a spoofed size, that request can
    never be satisfied, and awaitViewportDimensions has no timeout -- so the
    second new_page() hangs forever (daijro/camoufox#666).

    With no_viewport, Juggler measures the window instead of resizing it, so the
    handshake resolves immediately and the page reports the spoofed dimensions
    exactly. Explicit viewport=/no_viewport= from the caller always wins.
    """

    def adjust(kwargs: Dict[str, Any]) -> None:
        if 'viewport' not in kwargs and 'no_viewport' not in kwargs:
            kwargs['no_viewport'] = True

    return _wrap_context_factories(target, adjust)


def persistent_context_options(from_options: Dict[str, Any], no_viewport_default: bool) -> Dict[str, Any]:
    """Launch options for launch_persistent_context(). The launch itself creates
    the context, so the defaults new_context() would get go into the options."""
    if no_viewport_default and not ('viewport' in from_options or 'no_viewport' in from_options):
        from_options = {**from_options, 'no_viewport': True}
    return {
        **{k: v for k, v in STOCK_MEDIA_DEFAULTS.items() if k not in from_options},
        **from_options,
    }


def attach_socks5_auth(target: Any) -> Any:
    """
    Let new_context()/new_page() of `target` take a SOCKS5 proxy with a username
    and password.

    Playwright refuses one ("Browser does not support socks5 proxy
    authentication"). The context is made with the proxy alone, and an init
    script hands Juggler the credentials before new_context() returns
    (socks5_auth, proxy_auth_init_script). The wrapper sits on Playwright's
    own Browser object, under both the sync and the async API, where
    new_page() makes its context too.
    """
    impl = getattr(target, '_impl_obj', target)
    original = getattr(impl, 'new_context', None)
    if original is None or getattr(original, '_camoufox_socks5_auth', False):
        return target

    @wraps(original)
    async def new_context(*args: Any, **kwargs: Any) -> Any:
        kwargs['proxy'], auth = socks5_auth(kwargs.get('proxy'))
        context = await original(*args, **kwargs)
        if auth:
            await context.add_init_script(script=proxy_auth_init_script(auth))
        return context

    new_context._camoufox_socks5_auth = True  # type: ignore[attr-defined]
    impl.new_context = new_context
    return target


def attach_context_defaults(browser: Any, no_viewport_default: bool) -> None:
    """Give every new_page()/new_context() of `browser` Camoufox's defaults."""
    attach_socks5_auth(browser)
    if no_viewport_default:
        attach_no_viewport_default(browser)
    attach_stock_media_defaults(browser)
    attach_desktop_only_warning(browser)
    driver_defaults.mark(browser)


# The (browser, render node) pairs whose GPU probe failed in this process. A
# driver that hangs would otherwise hold every launch for the probe's whole bound.
_failed_cards: Set[Tuple[str, str]] = set()


def plan_rendering(
    target_os: str,
    canvas_noise: Optional[bool],
    named_gpus: AbstractSet[Gpu],
    webgl_disabled: bool,
    probe: Callable[[], Optional[Gpu]],
) -> Tuple[bool, Optional[Gpu]]:
    """Whether the canvas is covered, and the host GPU the identity claims.

    The canvas renders on the host, so the identity claims what Firefox reports
    there when it can: on the host's OS, a GPU or software renderer fpgen has
    recorded there, with no GPU named or (canvas_noise=None) only that one
    named. With WebGL off no GPU is claimed. Any other identity contradicts the
    pixels, so the canvas is covered unless the caller chose canvas_noise=False.
    """
    if canvas_noise:
        return True, None
    if target_os == _host_os_key():
        if not named_gpus:
            host = None if webgl_disabled else probe()
            if host is None:
                return False, None
            if host in firefox_gpus(target_os):
                return False, host
        elif canvas_noise is None and not webgl_disabled and len(named_gpus) == 1:
            (named,) = named_gpus
            if named in firefox_gpus(target_os):
                try:
                    host = probe()
                except Exception as e:
                    FallbackWarning.warn("Probing the host's GPU", 'the canvas placeholder', e)
                    host = None
                if host == named:
                    return False, host
    return canvas_noise is None, None


def webgl_pref_off(prefs: Dict[str, Any]) -> bool:
    """Whether the caller's prefs turn WebGL off: only a real True does, as in goapi (#690)."""
    return prefs.get('webgl.disabled') is True


def host_identity(from_options: Dict[str, Any], canvas_noise: Optional[bool]) -> Optional[Tuple[str, Optional[Gpu]]]:
    """For a launch without the canvas placeholder, the machine its contexts must
    claim: the host's OS, and the host GPU it claims (plan_rendering). Only for
    the default canvas_noise=None; a caller who chose it, or built the options,
    keeps their contexts as they ask. Read before the launch, so a failed probe
    leaves no browser behind."""
    prefs = from_options.get('firefox_user_prefs', {})
    if canvas_noise is not None or has_canvas_placeholder(prefs):
        return None
    # Without the placeholder, the launch claimed the host's OS, and either no
    # named GPU or the host's own: the probe answers for both.
    host_os = _host_os_key()
    covered, gpu = plan_rendering(
        host_os, None, set(), webgl_pref_off(prefs),
        lambda: host_gpu(from_options['executable_path'], from_options['headless'], from_options['env'], prefs),
    )
    return None if covered else (host_os, gpu)


def context_identity(
    browser: Any, os: Optional[str], preset: Optional[Dict[str, Any]]
) -> Tuple[Optional[str], Optional[Tuple[str, str]]]:
    """The OS and GPU a new context on `browser` claims (None: drawn).

    On a browser without the canvas placeholder they are the host's, since the
    canvas renders there; asking for anything else raises.
    """
    host_identity = vars(browser).get('_camoufox_host_identity')
    if host_identity is None:
        return os, None
    host_os, gpu = host_identity
    host_name = OS_NAMES[host_os]
    preset_os = platform_to_os(preset.get('navigator', {}).get('platform', '')) if preset else None
    preset_gpu = preset.get('webgl', {}) if preset else {}
    if (
        (os or host_name) != host_name
        or (preset_os or host_name) != host_name
        or (gpu and preset and (preset_gpu.get('unmaskedVendor'), preset_gpu.get('unmaskedRenderer')) != gpu)
    ):
        raise ValueError(
            f'This browser renders its canvas as this {host_name} machine, so its contexts claim it'
            f'{" and its GPU " + repr(gpu) if gpu else ""}. Launch it with canvas_noise=True to give '
            'a context another OS or GPU.'
        )
    return host_name, gpu


def attach_canvas_cover(browser: Any, from_options: Dict[str, Any]) -> None:
    """Record whether the launch prefs carry the canvas placeholder, the pref
    launch_options() writes when plan_rendering covers the canvas."""
    browser._camoufox_canvas_covered = has_canvas_placeholder(from_options.get('firefox_user_prefs', {}))


def context_canvas_seed(browser: Any) -> bool:
    """Whether a new context on `browser` seeds the fork's canvas noise: only
    where the launch left the canvas uncovered. Playwright keeps no launch
    options, so a browser NewBrowser did not launch (firefox.launch(), connect())
    has no record and is seeded: on a covered one the placeholder answers every
    read before the perturb, while skipping would drop the noise of an
    uncovered one."""
    return not vars(browser).get('_camoufox_canvas_covered', False)


def needs_exit_geo(
    webrtc_ip: Optional[str],
    geolocation: Optional[Dict[str, float]],
    context_kwargs: Dict[str, Any],
) -> bool:
    """Whether a context behind a proxy needs to look up where it exits."""
    return not (
        webrtc_ip
        and geolocation
        and 'timezone_id' in context_kwargs
        and 'locale' in context_kwargs
    )


def place_at_exit(
    geo: ExitGeo,
    webrtc_ip: Optional[str],
    geolocation: Optional[Dict[str, float]],
    context_kwargs: Dict[str, Any],
) -> Tuple[str, Dict[str, float]]:
    """Place a proxied context at the exit, keeping caller-provided values."""
    context_kwargs.setdefault('timezone_id', geo.timezone)
    if 'locale' not in context_kwargs:
        try:
            context_kwargs['locale'] = SELECTOR.from_region(geo.country).as_string
        except UnknownTerritory as e:
            raise UnknownTerritory(f"{e} Pass locale to NewContext.") from e
    return (
        webrtc_ip or geo.ip,
        geolocation or {'latitude': geo.latitude, 'longitude': geo.longitude},
    )


def new_context_options(
    fingerprint: Dict[str, Any],
    context_kwargs: Dict[str, Any],
    proxy: Optional[Dict[str, str]],
    geolocation: Optional[Dict[str, float]],
) -> Dict[str, Any]:
    """new_context() options for a generate_context_fingerprint() identity; the
    caller's own options win."""
    opts: Dict[str, Any] = {**fingerprint['context_options'], **context_kwargs}
    if context_kwargs.get('no_viewport'):
        # An explicit no_viewport beats the fingerprint's viewport, and Playwright rejects
        # deviceScaleFactor with a null viewport.
        for k in ('viewport', 'device_scale_factor'):
            if k not in context_kwargs:
                opts.pop(k, None)
    if proxy:
        opts['proxy'] = proxy
    if geolocation:
        opts['geolocation'] = geolocation
        opts.setdefault('permissions', ['geolocation'])
    return opts


def start_virtual_display(
    headless: Any, debug: Optional[bool], kwargs: Dict[str, Any], from_options: Optional[Dict[str, Any]] = None
) -> Tuple[Optional[VirtualDisplay], Any]:
    """Start the display headless='virtual' or 'virtual-gpu' asks for, or name
    the card `gpu` selects to a headless=True launch on Linux.

    Pops the display's own options from `kwargs` and points the launch at the
    display. Returns the display, or None, and the headless value to launch with.
    """
    gpu = kwargs.pop('gpu', None)
    require_gpu = kwargs.pop('require_gpu', None)
    if headless == 'virtual-gpu':
        display: VirtualDisplay = GpuDisplay(
            select_gpu(gpu), debug=bool(debug), require_gpu=require_gpu is not False
        )
        kwargs['firefox_user_prefs'] = {**GPU_PREFS, **(kwargs.get('firefox_user_prefs') or {})}
    elif require_gpu is not None:
        raise ValueError("require_gpu applies to headless='virtual-gpu' only")
    elif gpu is not None:
        if headless is not True or _host_os_key() != 'lin':
            raise ValueError("gpu applies to headless=True on Linux and headless='virtual-gpu' only")
        if from_options:
            raise ValueError(
                f'gpu does nothing with from_options: set {GPU_ENV_VAR} where launch_options() builds them'
            )
        env = environ if kwargs.get('env') is None else kwargs['env']
        node = named_render_node(gpu)
        if env.get(RENDER_NODE_ENV, node) != node:
            raise ValueError(
                f'gpu={gpu!r} is {node}, but the environment has {RENDER_NODE_ENV}={env[RENDER_NODE_ENV]!r}. '
                'Pass one of them.'
            )
        kwargs['env'] = {**env, RENDER_NODE_ENV: node}
        return None, headless
    elif headless == 'virtual':
        display = VirtualDisplay(debug=debug)
    else:
        return None, headless
    kwargs['virtual_display'] = display.get()
    return display, False


async def async_attach_vd(
    browser: Any, virtual_display: Optional[VirtualDisplay] = None
) -> Any:  # type: ignore
    """
    Attaches the virtual display to the async browser cleanup, and on a GPU
    display checks the browser renders on the GPU.
    """
    if not virtual_display:  # Skip if no virtual display is provided
        return browser

    _close = browser.close

    async def new_close(*args: Any, **kwargs: Any):
        try:
            await _close(*args, **kwargs)
        finally:
            virtual_display.kill()

    browser.close = new_close

    if isinstance(virtual_display, GpuDisplay):
        try:
            await async_prove_gpu(browser, virtual_display)
        except BaseException:
            await browser.close()
            raise

    return browser


def sync_attach_vd(
    browser: Any, virtual_display: Optional[VirtualDisplay] = None
) -> Any:  # type: ignore
    """
    Attaches the virtual display to the sync browser cleanup, and on a GPU
    display checks the browser renders on the GPU.
    """
    if not virtual_display:  # Skip if no virtual display is provided
        return browser

    _close = browser.close

    def new_close(*args: Any, **kwargs: Any):
        try:
            _close(*args, **kwargs)
        finally:
            virtual_display.kill()

    browser.close = new_close

    if isinstance(virtual_display, GpuDisplay):
        try:
            prove_gpu(browser, virtual_display)
        except BaseException:
            browser.close()
            raise

    return browser


def resolve_verstr(executable_path: Optional[Path] = None) -> str:
    """The Firefox version of the build about to launch: the named executable's
    own application.ini, or the installed release. A named executable without
    one raises, since claiming another build's version would leak in the UA."""
    if not executable_path:
        return installed_verstr()
    ini = build_file(executable_path, 'application.ini')
    for line in ini.read_text(encoding='utf-8').splitlines():
        if line.startswith('Version='):
            return line.split('=', 1)[1].strip()
    raise ValueError(f'{ini} names no Version')


def launch_options(
    *,
    config: Optional[Dict[str, Any]] = None,
    os: Optional[ListOrString] = None,
    block_images: Optional[bool] = None,
    block_webrtc: Optional[bool] = None,
    block_webgl: Optional[bool] = None,
    disable_coop: Optional[bool] = None,
    webgl_config: Optional[Tuple[str, str]] = None,
    cpu: Optional[Dict[str, str]] = None,
    geoip: Optional[Union[str, bool]] = None,
    geoip_db: Optional[str] = None,
    humanize: HumanizeSetting = None,
    locale: Optional[Union[str, List[str]]] = None,
    addons: Optional[List[str]] = None,
    fonts: Optional[List[str]] = None,
    custom_fonts_only: Optional[bool] = None,
    ublock: Optional[bool] = None,
    exclude_addons: Optional[List[Union[DefaultAddons, str]]] = None,
    screen: Optional[Screen] = None,
    window: Optional[Tuple[int, int]] = None,
    fingerprint: Optional[Dict[str, Any]] = None,
    fingerprint_preset: Optional[Union[bool, Dict[str, Any]]] = None,
    ff_version: Optional[int] = None,
    headless: Optional[bool] = None,
    main_world_eval: Optional[bool] = None,
    allow_addon_new_tab: Optional[bool] = None,
    executable_path: Optional[Union[str, Path]] = None,
    browser: Optional[str] = None,
    firefox_user_prefs: Optional[Dict[str, Any]] = None,
    proxy: Optional[Dict[str, str]] = None,
    enable_cache: Optional[bool] = None,
    args: Optional[List[str]] = None,
    env: Optional[Dict[str, Union[str, float, bool]]] = None,
    i_know_what_im_doing: Optional[bool] = None,
    debug: Optional[bool] = None,
    virtual_display: Optional[str] = None,
    pin_cpu_cores: Optional[bool] = None,
    canvas_noise: Optional[bool] = None,
    **launch_options: Dict[str, Any],
) -> Dict[str, Any]:
    """
    Launches a new browser instance for Camoufox.
    Accepts all Playwright Firefox launch options, along with the following:

    Parameters:
        config (Optional[Dict[str, Any]]):
            Camoufox properties to use. (read https://github.com/daijro/camoufox/blob/main/README.md)
        os (Optional[ListOrString]):
            Operating system to use for the fingerprint generation.
            Can be "windows", "macos", "linux", or a list to randomly choose from.
            Default: ["windows", "macos", "linux"]
        block_images (Optional[bool]):
            Whether to block all images.
        block_webrtc (Optional[bool]):
            Whether to block WebRTC entirely.
        block_webgl (Optional[bool]):
            Whether to block WebGL. To prevent leaks, only use this for special cases.
            `webgl.disabled: True` in `firefox_user_prefs` turns WebGL off for the launch the same way,
            without the warning.
        disable_coop (Optional[bool]):
            Disables the Cross-Origin-Opener-Policy, allowing elements in cross-origin iframes,
            such as the Turnstile checkbox, to be clicked.
        geoip (Optional[Union[str, bool]]):
            Calculate longitude, latitude, timezone, country, & locale based on the IP address.
            Pass the target IP address to use, or `True` to find the IP address automatically.
            Unset, it is `True` with a proxy whose server does not contain "localhost", unless
            `config` sets geolocation:latitude and geolocation:longitude. A failed lookup raises.
        geoip_db (Optional[str]):
            Name of the GeoIP database to use (e.g., "GeoIP AIO by daijro").
            If not specified, uses the one chosen with `camoufox set --geoip`, or the default.
        humanize (Optional[Union[bool, dict]]):
            Driver-side humanization. True is `myuri()` on every channel; a dict takes
            `myuri()` or `raw()` from `camoufox.humanize` per channel (an omitted channel is
            `myuri()`), e.g. `{"mouse": myuri(move=my_move), "scroll": raw(), "seed": 1234}`;
            `myuri(**parts)` replaces parts of myuri's with your functions.
            The browser never humanizes input itself; each Playwright call is one event.
        locale (Optional[Union[str, List[str]]]):
            Locale(s) to use in Camoufox. The first listed locale will be used for the Intl API.
        addons (Optional[List[str]]):
            List of Firefox addons to use.
        fonts (Optional[List[str]]):
            Font families to claim in addition to the identity's drawn list for the target `os`
            (or to `config['fonts']`, when set). A family the list holds is not repeated.
        custom_fonts_only (Optional[bool]):
            If enabled, claim `fonts` alone, and do not pass OS-specific system fonts to Camoufox.
        ublock (Optional[bool]):
            Load the uBlock Origin the browser bundles. Off by default: stock Firefox has no ad
            blocker, and a page can see one.
        exclude_addons (Optional[List[Union[DefaultAddons, str]]]):
            Bundled addons that `ublock` does not load, by camoufox.DefaultAddons member or name
            ("UBO"). No effect without `ublock`.
        screen (Optional[Screen]):
            Constrains the screen dimensions of the generated fingerprint.
            Takes a camoufox.fingerprints.Screen instance.
        window (Optional[Tuple[int, int]]):
            Set a fixed window size instead of generating a random one
        fingerprint (Optional[Fingerprint]):
            Use a custom fpgen fingerprint. Note: Not all values will be implemented.
            If not provided, a random fingerprint will be generated based on the provided
            `os` & `screen` constraints.
        fingerprint_preset (Optional[Union[bool, Dict[str, Any]]]):
            Opt into using real fingerprint presets instead of fpgen.
            Pass `True` to use a random bundled preset, or pass a preset dict directly.
            By default (None), fpgen generates a unique fingerprint.
        ff_version (Optional[int]):
            Firefox version to use. Defaults to the current Camoufox version.
            To prevent leaks, only use this for special cases.
        headless (Optional[bool]):
            Whether to run the browser in headless mode. Defaults to False.
            Note: If you are running linux, passing headless='virtual' to Camoufox, AsyncCamoufox
            or launch_server will use Xvfb, and headless='virtual-gpu' a headless Xorg
            server bound to one GPU.
        main_world_eval (Optional[bool]):
            Whether to enable running scripts in the main world.
            To use this, prepend "mw:" to the script: page.evaluate("mw:" + script).
        allow_addon_new_tab (Optional[bool]):
            Whether to allow addon open new tabs. Defaults to False.
        executable_path (Optional[Union[str, Path]]):
            Custom Camoufox browser executable path.
        browser (Optional[str]):
            Select a specific installed browser version. Can be:
            - Repo/build like "official/beta.20"
            - Build alone like "beta.20"
            - Full version like "134.0.2-beta.20"
            The build must be installed; it is never downloaded.
            If not specified, uses the paired build. Raises ValueError with
            executable_path or CAMOUFOX_EXECUTABLE_PATH.
        firefox_user_prefs (Optional[Dict[str, Any]]):
            Firefox user preferences to set.
        proxy (Optional[Dict[str, str]]):
            Proxy to use for the browser.
            Note: With a proxy, geoip is on by default, and a request is sent through the proxy to find its exit IP.
        enable_cache (Optional[bool]):
            Cache previous pages, requests, etc (uses more memory).
        args (Optional[List[str]]):
            Arguments to pass to the browser.
        env (Optional[Dict[str, Union[str, float, bool]]]):
            Environment variables to set.
        debug (Optional[bool]):
            Prints the config being sent to Camoufox.
        virtual_display (Optional[str]):
            Virtual display number. Ex: ':99'. This is handled by Camoufox, AsyncCamoufox and launch_server.
        pin_cpu_cores (Optional[bool]):
            Pin the browser to navigator.hardwareConcurrency cores
            (Linux/Windows) so the fingerprint's own core count can be kept:
            a page timing N parallel workers then measures the number it was
            told. OFF by default -- it costs real CPU and serializes concurrent
            launches. Without it the host's own (snapped) count is reported,
            which is equally coherent, just less diverse.
        webgl_config (Optional[Tuple[str, str]]):
            Use a specific WebGL vendor/renderer pair. Passed as a tuple of (vendor, renderer).
            The pair must be one fpgen has recorded from Firefox on `os`
            (camoufox.webgl.firefox_gpus); any other raises ValueError.
        cpu (Optional[Dict[str, str]]):
            The CPU the identity computes as: {'arch': 'x86' or 'arm',
            'manufacturer': ...}, either key optional (a manufacturer implies
            its arch). Firefox never reports it, but canvas pixels, Web Audio
            samples, encoded Opus, relaxed-SIMD wasm and NaN signs differ
            between x86-64 and ARM64, and canvas and Opus between Intel and AMD;
            the browser computes them as the claimed CPU does. Manufacturers per
            OS: macos x86 intel, arm apple; windows x86 intel or amd, arm
            qualcomm; linux x86 intel or amd, arm apple, qualcomm, broadcom,
            nvidia, ampere, rockchip, mediatek, amlogic or allwinner. A pair no
            machine on the OS has (an AMD Mac, an Apple x86 CPU), or one the
            GPU contradicts (an Apple GPU on x86, an Intel iGPU on AMD), raises
            ValueError. Without `os`, the OS is drawn among those with a
            recorded GPU for the CPU. By default the CPU follows the GPU (Apple
            GPU: Apple ARM; Intel iGPU or Intel Mac: Intel; Radeon iGPU: AMD)
            and a core count only Intel ships (which never makes an ARM CPU
            x86), otherwise x86 drawn 81% Intel, as among Firefox's x86 users.
        canvas_noise (Optional[bool]):
            Replace canvas and WebGL readback with random data, as
            privacy.resistFingerprinting does in LibreWolf, Tor Browser and
            Mullvad Browser. Stock Firefox does not, so it warns. By default
            (None) the identity on the host's OS claims the GPU the host
            renders with, uncovered; it is on whenever the identity claims
            another OS or another GPU (webgl_config, a preset's, or a host GPU
            fpgen never recorded), whose canvas would otherwise show the host.
        **launch_options (Dict[str, Any]):
            Additional Firefox launch options.
    """
    ensure_browser_profile_dir(env)
    # A read-only HOME / cache dir makes the browser hang for ~180s instead of
    # failing (#572); fail here, with a message.
    _check_writable_dirs(env)

    # The launch fills these in, so it works on copies: a caller's mapping
    # reused for a second launch would otherwise carry the first identity's
    # values in, as if the caller had set them.
    config = dict(config or {})
    addons = list(addons or [])
    args = list(args or [])
    firefox_user_prefs = dict(firefox_user_prefs or {})
    _check_scale_pref(firefox_user_prefs)

    # Set default values for optional arguments
    if headless is None:
        headless = False
    if custom_fonts_only is None:
        custom_fonts_only = False
    if i_know_what_im_doing is None:
        i_know_what_im_doing = False
    # Keep per-launch overrides isolated from the process environment and from
    # mappings supplied by callers. In particular, DISPLAY must not outlive the
    # virtual display that owns it.
    env = dict(environ) if env is None else dict(env)
    # CAMOUFOX_EXECUTABLE_PATH points every launch at a specific build without
    # threading the path through each call site; the CI runners set it for the
    # browser/tests/playwright/patches guards, which construct AsyncCamoufox directly.
    _env_executable = environ.get('CAMOUFOX_EXECUTABLE_PATH', '').strip()
    if browser:
        if executable_path or _env_executable:
            raise ValueError(
                f'browser={browser!r} selects an installed build, but '
                f'{"executable_path" if executable_path else "CAMOUFOX_EXECUTABLE_PATH"} '
                'names a binary too. Pass one of them.'
            )
        # A selected build is launched like a caller's own binary: its files
        # are read from beside it, and the paired build is neither used nor fetched.
        executable_path = selected_launch_path(browser)
    elif executable_path is None and _env_executable:
        executable_path = _env_executable
    if executable_path is not None:
        # The macOS app finds libxul from the path it is started with and exits
        # with "Couldn't load XPCOM." for a ".." or a symlink (#378). Everything
        # below, the GPU probe and Playwright included, gets the real path.
        executable_path = Path(realpath(fspath(executable_path)))

    # Handle virtual display
    if virtual_display:
        env['DISPLAY'] = virtual_display
        # Virtual display uses Xvfb (X11). If the host session forces Wayland via env vars,
        # GTK/Firefox may try Wayland and ignore DISPLAY, breaking Xvfb usage.
        env['GDK_BACKEND'] = 'x11'
        env.pop('WAYLAND_DISPLAY', None)
        env["MOZ_ENABLE_WAYLAND"] = "0"

    # The card a headless browser on Linux draws on. An automatic choice waits for
    # the rendering plan below, which can refuse it.
    automatic_node = None
    if headless and _host_os_key() == 'lin' and RENDER_NODE_ENV not in env:
        if environ.get(GPU_ENV_VAR, '').strip():
            env[RENDER_NODE_ENV] = named_render_node()
        else:
            automatic_node = automatic_render_node()

    coherence.refuse_empty_identity(config)
    # Warn the user for manual config settings
    if not i_know_what_im_doing:
        warn_manual_config(config)
    _user_set_navigator = is_domain_set(config, 'navigator.')
    if cpu is not None:
        # A caller's fingerprint or preset dict brings its own OS, whatever `os` draws.
        source = fingerprint is not None or (isinstance(fingerprint_preset, dict) and bool(fingerprint_preset))
        os = _os_for_cpu(
            cpu, os, None if source else reported_core_count(config, _user_set_navigator, bool(pin_cpu_cores)),
            core_count_note(_user_set_navigator, bool(pin_cpu_cores), 'an Intel Mac', 'pass another os'),
        )
    _caller_keys = frozenset(config)

    # Snapshot which domains the USER set before fingerprint generation fills in
    # the rest. The post-generation fix-ups below must
    # only touch generated values, never override what the user passed.
    _user_set_arch = is_domain_set(config, 'navigator.platform', 'navigator.oscpu')
    _user_set_screen_window = is_domain_set(config, 'screen.', 'window.')
    _user_set_media_devices = is_domain_set(config, 'mediaDevices:')
    _user_set_fonts = is_domain_set(config, 'fonts')
    _user_set_voices = is_domain_set(config, 'voices', 'voices:speechd')
    _user_set_dnt = 'navigator.doNotTrack' in config
    _user_set_gpc = 'navigator.globalPrivacyControl' in config
    _user_set_accept_encoding = 'headers.Accept-Encoding' in config
    drop_audio_seed(config)

    # The salt that makes every seeded draw belong to this identity (see
    # fingerprints.identity_salt): stable when the caller pinned the identity
    # -- a Fingerprint, a preset dict, or their own config naming the UA --
    # and fresh otherwise.
    if fingerprint is not None:
        _identity_salt = identity_salt(fingerprint)
    elif isinstance(fingerprint_preset, dict):
        _identity_salt = identity_salt(fingerprint_preset)
    elif 'navigator.userAgent' in config:
        _identity_salt = identity_salt(dict(config))
    else:
        _identity_salt = identity_salt()

    # Assert the target OS is valid
    if os:
        check_valid_os(os)

    # webgl_config requires OS to be set
    elif webgl_config:
        raise ValueError('OS must be set when using webgl_config')

    # Resolve the binary that will launch before reading its version:
    # launch_path() downloads the browser when none is installed, and the
    # identity has to match the Firefox that actually runs.
    browser_binary = str(executable_path) if executable_path else launch_path()
    warn_if_package_outdated()

    # uBlock Origin is the copy that build bundles, beside its binary
    if ublock:
        add_default_addons(addons, exclude_addons, browser_binary)

    # Confirm all addon paths are valid
    if addons:
        confirm_paths(addons)
        config['addons'] = addons

    # Get the Firefox version
    if ff_version:
        ff_version_str = str(ff_version)
        LeakWarning.warn('ff_version', i_know_what_im_doing)
    else:
        ff_version_str = resolve_verstr(executable_path).split('.', 1)[0]

    # Generate a fingerprint
    _passed_fingerprint = fingerprint is not None
    _used_preset = False
    # The dpr a preset's screen dimensions are CSS pixels FOR; from_preset drops it.
    _source_dpr: Optional[float] = None
    if fingerprint is not None:
        # User passed a custom fingerprint
        if not i_know_what_im_doing:
            check_custom_fingerprint(fingerprint)
    elif fingerprint_preset:
        # User opted into real fingerprint presets
        if isinstance(fingerprint_preset, dict):
            preset = fingerprint_preset
        else:
            preset = get_random_preset(os=os, ff_version=ff_version_str)
        if preset:
            merge_into(config, from_preset(preset, ff_version_str, salt=_identity_salt))
            _used_preset = True
            _source_dpr = preset.get('screen', {}).get('devicePixelRatio')

    # Bound the geometry to the real display. The generator drops the bound when
    # nothing fits it, so it is re-applied after generation as well.
    # `headless` and "is there a display to probe" are separate questions: passing
    # `headless or has_display(env)` made a headful run on a real display look like a
    # headless one to get_screen_cons(), which then skipped the bound entirely.
    # A self-spawned Xvfb is not a monitor: its (degenerate) size must not bound
    # the identity (#242).
    screen_cons = screen or (
        get_screen_cons(headless) if has_display(env) and not virtual_display else None
    )
    host_visible_height = (
        visible_height() if headless is False and has_display(env) and not virtual_display else None
    )

    if not _used_preset and fingerprint is None:
        # Default: synthetic generation via fpgen (infinite unique fingerprints)
        # `os` is one OS or several. resolve_cpu(cpu, 'mac') raises for a CPU no Mac has, so
        # ask only while macOS is still a candidate.
        intel_mac = cpu is not None and 'macos' in os and coherence.resolve_cpu(cpu, 'mac').get('cpu:arch') == 'x86'
        # A measured portrait or square monitor shrinks nothing (#700), so it
        # bounds no draw either: the draw would be held to screens that fit it
        portrait = screen is None and screen_cons and screen_cons.max_height >= screen_cons.max_width
        fingerprint = generate_fingerprint(
            screen=None if portrait else screen_cons, window=window, os=os, intel_mac=intel_mac,
            unscaled=_renders_unscaled(bool(headless or virtual_display), config, firefox_user_prefs),
        )

    if not _used_preset and fingerprint is not None:
        # Inject the generated fingerprint into the config
        merge_into(
            config,
            from_fpgen(fingerprint, ff_version_str),
        )

    target_os = get_target_os(config)
    if cpu is not None:
        config.update(coherence.resolve_cpu(cpu, target_os))

    # fpgen.yml leaves devicePixelRatio unmapped, so the page reports the
    # rendering scale while the screen keeps fpgen's CSS sizes. A drawn ratio
    # no display offers is a browser zoom that shrank those sizes (1760x990 at
    # 1.0909 is a 1920x1080 monitor at 110%): it moves to the display's scale
    # with the geometry rescaled, so the screen is the display it was recorded
    # on. Here, before the display clamp and the available area are derived
    # from it. The scale a caller's layout.css.devPixelsPerPx renders at is
    # what the page sees, so the ratio moves to that instead: otherwise the page reports
    # one devicePixelRatio and matches another in matchMedia('(resolution)').
    # One no display mode offers is not claimed: the browser reports its own.
    if not _used_preset and isinstance(fingerprint, dict) and not _user_set_screen_window:
        drawn_dpr = (fingerprint.get('window') or {}).get('devicePixelRatio')
        if 'window.devicePixelRatio' not in config and coherence.is_zoomed_ratio(drawn_dpr, target_os):
            caller_scale = _caller_scale(firefox_user_prefs)
            config['window.devicePixelRatio'] = drawn_dpr
            coherence.repair_device_pixel_ratio(config, target_os, caller_scale)

    # A preset whose screen is a phone viewport is not a real desktop device;
    # the floor is normally skipped for presets, on the assumption that a preset
    # IS a real machine, which 736x414 disproves.
    if not _user_set_screen_window and coherence.screen_is_implausible(config):
        coherence.repair_screen_orientation(config)
        raise_screen_to_modern_floor(config, target_os)

    # Correct fingerprint inconsistencies that leak as headless /
    # impossible-geometry tells, unless the user is driving these themselves.
    if not _user_set_arch:
        fix_navigator_arch(config, target_os)
    if not _user_set_navigator:
        fix_hardware_concurrency(config, can_pin=bool(pin_cpu_cores), target_os=target_os)
    # The monitor in CSS pixels at the scale the fit check below reads, so a
    # filled window cannot fail it. Read only when there is a bound to convert:
    # a headless launch never parses the pref.
    def css(pixels):
        if not pixels:
            return pixels
        ratio = _dpr_pref(config.get('window.devicePixelRatio') or 1)
        scale = _physical_scale(config, {'layout.css.devPixelsPerPx': ratio, **firefox_user_prefs})
        size = int(pixels / scale)
        # The float product can pass the monitor: int(1430 / 1.1) * 1.1 > 1430
        return size - (size * scale > pixels)

    display_width = display_height = None
    if headless is False and not virtual_display and screen_cons:
        display_width, display_height = css(screen_cons.max_width), css(screen_cons.max_height)

    if not _user_set_screen_window:
        # Lift netbook-era geometry to something current hardware reports,
        # before the display clamp below so a smaller real monitor still wins
        # where its size is one a desktop has (#729, #700). Synthetic draws
        # only: a preset is a real device, internally consistent by
        # construction, and two of the bundled v150 presets genuinely report
        # sub-netbook screens (736x414, 960x540).
        # Rewriting those to 1366x768 would break the very coherence #729 is
        # about, and _user_set_screen_window is read before the preset merges
        # in, so it does not cover this.
        if not _used_preset:
            raise_screen_to_modern_floor(config, target_os)
        # Headless has no display, so Firefox reports dpr=1 whatever dpr the
        # preset's screen was recorded for. Swap in a screen real devices report
        # AT dpr=1 (306e66b). Before the clamps below, which only shrink.
        if headless and screen is None:
            resample_screen_for_dpr1(
                config, target_os, _source_dpr, ff_version_str,
                rng=Random(identity_seed(config, _identity_salt)),
            )
        # Headful on a real monitor only: the claimed screen follows the monitor
        # the window is drawn on. headless has no window to overflow, and
        # headless='virtual' reaches here as headless=False (see async_api) with
        # a 1x1 Xvfb (virtdisplay.py) that is not a real screen.
        if headless is False and not virtual_display and screen_cons:
            fit = _physical_scale(config, firefox_user_prefs)
            clamp_screen_to_display(config, screen_cons.max_width and int(screen_cons.max_width / fit),
                                    screen_cons.max_height and int(screen_cons.max_height / fit),
                                    measured=screen is None)
    # Beside a caller's screen or window the drawn values are fitted all the same,
    # and every value the caller set, window= included, is put back before the
    # next step reads it.
    keys = set(_caller_keys)
    if window and not _used_preset and not _passed_fingerprint:
        keys |= {'window.outerWidth', 'window.outerHeight'}
    kept = {key: config[key] for key in keys if key in config} if _user_set_screen_window else {}
    follow_baseline_protection(config, target_os)
    config.update(kept)
    # The screen the clamp left can be larger than the monitor, so the
    # window is fitted to the monitor itself.
    # A monitor no taller than the taskbar is the bound itself, as in goapi
    taken = BASELINE_TASKBAR_HEIGHT[target_os]
    # A caller's own geometry is bounded by the whole monitor.
    below_taskbar = display_height and (
        display_height - taken if display_height > taken and not _user_set_screen_window else display_height
    )
    max_outer_height = min((h for h in (css(host_visible_height), below_taskbar) if h), default=None)
    fill_window_size(
        config, target_os, display_width, max_outer_height if _user_set_screen_window else below_taskbar,
        keep_viewport=_user_set_screen_window,
    )
    if _user_set_screen_window:
        # The monitor refuses, never shrinks, a size set beside a caller's (#671).
        clamp_window_dimensions(config)
    else:
        clamp_window_dimensions(config, max_outer_height, display_width)
    clamp_window_position(config, display_width, display_height)
    config.update(kept)

    # Deliberately NOT setting window.history.length. It used to be pinned to a
    # random 1-5 because browser.sessionhistory.max_entries=0 left the real
    # session history empty, so the honest value was 0 -- an impossible number,
    # since the HTML spec guarantees a browsing context always keeps its current
    # entry. browser/settings/camoufox.cfg now runs Firefox's stock max_entries, so the
    # real value starts at 1 and grows with each navigation.
    #
    # Pinning it on top of that is strictly worse than leaving it alone: the
    # value would no longer move across navigations, and a fresh tab would claim
    # a depth of, say, 4 while history.back() -- which reads the real session
    # history -- does nothing. Any page can check that pair. The property stays
    # in properties.json for callers who want to override it by hand.

    owns_codecs = set_host_hiding_keys(config, target_os, _host_os_key())

    if custom_fonts_only:
        firefox_user_prefs['gfx.bundled-fonts.activate'] = 0
        if fonts:
            LeakWarning.warn('custom_fonts_only', i_know_what_im_doing)
        else:
            raise ValueError('No custom fonts were passed, but `custom_fonts_only` is enabled.')
    elif not _user_set_fonts or not config.get('fonts'):
        # Draw the font subset HERE, after every identity fix-up above, so the
        # seed sees the final UA/screen/cores/GPU: the same presented identity
        # always gets the same font list (#442/#765). A draw the fingerprint
        # generator made earlier from a partial config is replaced.
        os_name = OS_NAMES.get(target_os, 'macos')
        try:
            config['fonts'] = _generate_random_font_subset(
                os_name,
                seed=identity_seed(config, _identity_salt),
                # host's own OS on macOS/Windows: the real system fonts are used
                # (font-hijacker.patch keeps the bundle inactive), so only the
                # families every version of the OS ships are claimed
                native=(target_os in ('mac', 'win') and _host_os_key() == target_os),
            )
        except (OSError, ValueError) as e:
            FallbackWarning.warn(
                'Drawing the font list', f"every font fonts.json lists for {target_os}", e,
                config.get('navigator.userAgent'),
            )
            update_fonts(config, target_os)

    # `fonts` adds to the identity's list (the draw, or the caller's own config);
    # custom_fonts_only claims the caller's alone.
    if fonts:
        config['fonts'] = fonts if custom_fonts_only else list(
            dict.fromkeys([*(config.get('fonts') or []), *fonts]))

    # CAMOUFOX_NO_GENERIC_PREFS=1 is a test hook: it lets the browser-side #162
    # fix be measured without these prefs hiding it.
    if environ.get('CAMOUFOX_NO_GENERIC_PREFS') != '1':
        for key, value in generic_font_prefs(target_os).items():
            firefox_user_prefs.setdefault(key, value)

    # Draw the identity's media devices (counts + OS-style labels/groups from
    # media-devices.json, seeded by the identity) unless the caller set any
    # mediaDevices: key. An empty enumerateDevices() list is a headless tell;
    # a wrong label after a grant is a spoof tell.
    if not _user_set_media_devices:
        set_media_devices_defaults(config, _identity_salt)

    # Scrollbars: a stock Firefox on a GNOME/KDE desktop and on macOS draws
    # overlay scrollbars (no layout gutter, scrollbar-width "auto"). On Windows it
    # follows the OS: Windows 11's default ("Always show scrollbars" off) is
    # overlay -- stock 152.0.4 on a Win11 laptop measures 0 px -- while Windows 10
    # draws classic 17 px ones. Headless Firefox reports the classic kind, and
    # upstream Playwright hid them outright, which a page can read back. Pin the
    # look-and-feel to the claimed OS so headless == headed == stock, and for
    # Windows to the version the identity's font draw presents
    # (WINDOWS_11_MARKER_FONTS): Win11 fonts with classic scrollbars
    # is a pair no real machine produces.
    windows_11 = False
    if target_os == 'win':
        presented_fonts = config.get('fonts') or []
        windows_11 = not presented_fonts or any(
            font in presented_fonts for font in WINDOWS_11_MARKER_FONTS
        )
        firefox_user_prefs.setdefault('ui.useOverlayScrollbars', 1 if windows_11 else 0)
    else:
        firefox_user_prefs.setdefault('ui.useOverlayScrollbars', 1)

    # Headless Firefox answers system colors from stand-ins, and a virtual display
    # has no desktop theme. A ui.* pref comes before both, so it would also replace
    # a real desktop's own theme: only where the launch has none.
    if headless or virtual_display:
        for pref, value in desktop_look(target_os, _host_os_key(), windows_11).items():
            firefox_user_prefs.setdefault(pref, value)

    # Stock doubles a wheel's lines on Windows and Linux and never on macOS, and
    # a page reads the result in deltaY (docs/input-dispatch.md).
    firefox_user_prefs.setdefault('mousewheel.system_scroll_override.enabled', target_os != 'mac')

    # Only macOS's build has -moz-osx-font-smoothing (and -webkit-font-smoothing),
    # and a page sees which properties a style declaration has.
    firefox_user_prefs.setdefault('layout.css.osx-font-smoothing.enabled', target_os == 'mac')

    # A build's default monospace and Thai minimum sizes are its platform's.
    for pref, value in FONT_SIZE_PREFS[target_os].items():
        firefox_user_prefs.setdefault(pref, value)

    # A Windows identity on another host: answers that come from the host
    # build's platform code are set to what stock Windows Firefox gives. A
    # Windows host already gives them, so nothing is set there.
    if target_os == 'win' and _host_os_key() != 'win':
        # Math.sin/cos/tan/pow: the last bit differs between glibc (or
        # fdlibm) and the Windows CRT, so one call identifies the host OS.
        # windows-crt-math.patch computes them as the CRT does, and its
        # guard compares them with stock Firefox on Windows.
        firefox_user_prefs.setdefault('javascript.options.use_ucrt_math', True)

        # Keyboard: Windows' shortcut tables instead of GTK's text bindings
        # (Ctrl+Up/Down to line start/end, Alt+Backspace undo, Shift+Delete
        # with no selection deletes), AltGr as keyCode 18 rather than 225,
        # and Ctrl+Backspace/Delete in rich text deleting a word from a
        # selection's start (windows-keyboard.patch).
        config.setdefault('input:windowsKeyboard', True)

        for pref, value in WINDOWS_BEHAVIOUR_PREFS.items():
            firefox_user_prefs.setdefault(pref, value)

        # The scrollbars pinned above are drawn by the host build's theme: on
        # a Linux host a Windows 10 identity's classic scrollbars measured
        # 12 px (GTK's) where stock Firefox on Windows draws 17. Draw Windows'
        # own (widget.non-native-theme.scrollbar.style: 4 Windows 10, 5
        # Windows 11), 17 px: only Windows' build reads a system metric.
        overlay = firefox_user_prefs.get('ui.useOverlayScrollbars')
        firefox_user_prefs.setdefault('widget.non-native-theme.scrollbar.style', 5 if overlay else 4)

    # Per-character font fallback, synchronous for a linux identity and for any
    # identity of another OS than the host's. Gecko's GlobalFontFallback walks
    # the shared font list for a family whose charmap covers the character; in a
    # content process with async fallback on it hits the
    # `!family.IsFullyInitialized()` branch, schedules a cmap load and SKIPS the
    # family, so the first measurement of a character only one bundled family
    # provides returns the primary family's .notdef. Linux takes that path for
    # every fallback (gfxPlatformGtk::UseCmapsDuringSystemFallback is true), so
    # the font-hijacker fix that restored this on macOS cannot reach it here.
    # Measured 2026-09-15, 32px canvas `serif`, U+0870: .notdef 19.0 with async
    # on, a real glyph (9.25) with it off; stock Firefox resolves it.
    # A mac identity on a mac host must NOT get this: it uses the platform
    # (CoreText) fallback, where
    # forcing the synchronous scan changed the face picked for U+1E9E in Futura
    # (21.733 stock -> 27.267) -- measured on a stock Mac mini, 1/14 families
    # regressed. A foreign identity has the host's own fallback masked, so the
    # skip reaches every codepoint: on a mac host a windows identity's first
    # context drew U+1F603, U+2603 and U+4E2D as hexboxes for 1-10 s (#165).
    # A native mac or win identity keeps stock's async default.
    if target_os == 'lin' or target_os != _host_os_key():
        firefox_user_prefs.setdefault('gfx.font_rendering.fallback.async', False)

    # Storage quota, from the host's own disk. A page reads the group limit
    # through navigator.storage.estimate().quota; see
    # _stock_profile_disk_capacity_kb for how Gecko derives it. Playwright's
    # profile is a throwaway directory under the system temp dir, which on a
    # tmpfs /tmp is a RAM-sized volume, so leaving Gecko to measure it reports a
    # disk this machine does not have. Pinning the limit instead -- camoufox.cfg
    # used to set 50 GiB, which is exactly nsRFPService::GetSpoofedStorageLimit()
    # -- reports 10 GiB on every host, including hosts whose real disk is far
    # smaller and whose stock Firefox therefore reports capacity / 10.
    _quota_limit_kb = _stock_profile_disk_capacity_kb()
    if _quota_limit_kb:
        firefox_user_prefs.setdefault(_QUOTA_FIXED_LIMIT_PREF, _quota_limit_kb)

    # Bundled fonts: on macOS and Windows the package's font bundle is
    # registered on top of the system fonts, and a bundled face of a family
    # the system also has (Papyrus, Helvetica, ...) wins the lookup with
    # metrics that differ from the real one (measured 2026-09-14 on a stock
    # Mac mini: bundled Papyrus 224.3 px vs the system's 247.3 px). When the
    # identity is the host's own OS the real system fonts ARE the right ones.
    # `gfx.bundled-fonts.activate` cannot do it from here (a `once` pref the
    # font list reads before profile prefs apply), so font-hijacker.patch
    # skips the activation itself whenever navigator.platform is the host's;
    # the font draw above claims only what the OS ships in that case (`native`).

    # navigator.doNotTrack and navigator.globalPrivacyControl are pref-backed: the
    # getters, the worker getters and the DNT / Sec-GPC headers all read the same
    # pref, so they are applied as prefs (daijro/camoufox#760). Stock Firefox 152
    # reports "unspecified" and false, so a generated value is dropped unless the
    # caller set it.
    #
    # screen.colorDepth is left as drawn: real macOS reports 30 and Windows /
    # Linux 24, and the CSS `color` feature follows the spoofed depth
    # (screen-spoofing.patch), so pinning it would only misreport macOS.

    if not _user_set_dnt:
        config.pop('navigator.doNotTrack', None)
    if not _user_set_gpc:
        config.pop('navigator.globalPrivacyControl', None)
    dnt = config.get('navigator.doNotTrack')
    firefox_user_prefs['privacy.donottrackheader.enabled'] = dnt is not None and str(dnt) == '1'
    gpc = config.get('navigator.globalPrivacyControl')
    firefox_user_prefs['privacy.globalprivacycontrol.enabled'] = bool(gpc) if gpc is not None else False

    # Accept-Encoding: stock Firefox advertises "gzip, deflate, br, zstd" over
    # https and only "gzip, deflate" over http; a forced header value is sent
    # on both (measured 2026-09-14: br/zstd on a plain-http echo). Firefox's
    # own value is already what the identity claims, so the generated header
    # is dropped unless the caller set it.
    if not _user_set_accept_encoding:
        config.pop('headers.Accept-Encoding', None)

    # A proxied launch is placed at its exit unless the caller turned geoip off,
    # placed it themselves or proxies through this machine: otherwise the
    # timezone and locale are this machine's, which a site compares with the
    # exit (#586, ci/tribal-rules.yml).
    if (
        geoip is None
        and proxy
        and 'localhost' not in proxy.get('server', '')
        and not ('geolocation:latitude' in config and 'geolocation:longitude' in config)
    ):
        geoip = True

    # Set geolocation
    if geoip:
        # A position is a pair: filled from the exit, one coordinate alone names
        # a place that is neither the caller's nor the exit's (#793).
        position = ('geolocation:latitude', 'geolocation:longitude')
        given = [key for key in position if key in config]
        if len(given) == 1:
            missing = next(key for key in position if key not in config)
            raise InvalidPropertyType(
                f'config sets {given[0]} without {missing}, and geoip runs. '
                f'Set both, or drop {given[0]}.'
            )
        if geoip is True:
            # Find the user's IP address
            if proxy:
                geoip = public_ip(Proxy(**proxy).as_string())
            else:
                geoip = public_ip()

        # Spoof WebRTC if not blocked
        if not block_webrtc:
            if valid_ipv4(geoip):
                set_into(config, 'webrtc:ipv4', geoip)
            elif valid_ipv6(geoip):
                set_into(config, 'webrtc:ipv6', geoip)

        # The locale is one unit: a caller who set any of it gets none of geoip's, so the
        # territory draw is skipped, and a territory with no locale data fails nothing (#784).
        # A locale= is drawn once, after this: geoip adds no locale of its own to replace.
        own_locale = bool(locale) or is_domain_set(
            config, 'navigator.language', 'headers.Accept-Language', 'locale:'
        )
        try:
            geolocation = get_geolocation(
                geoip,
                geoip_db=geoip_db,
                seed=locale_seed(config, _identity_salt),
                draw_locale=not own_locale,
            )
        except UnknownTerritory as e:
            # Only an unset geoip skips the lookup for a position in config (#783).
            raise UnknownTerritory(
                f"{e} Pass locale=, or leave geoip unset and set geolocation:latitude and "
                "geolocation:longitude in config, or pass geoip=False."
            ) from e
        for key, value in geolocation.as_config().items():
            # The caller's position replaces geoip's whole, accuracy included.
            if given and key.startswith('geolocation:'):
                continue
            if key == 'timezone':
                config.setdefault(key, value)
            else:
                config[key] = value

        # Without a proxy, a site that has an IPv6 address sees this host's,
        # not the IPv4 address the identity was drawn from. Keep IPv6 only when
        # it places the host where the identity does; otherwise the browser
        # behaves as on an IPv4-only network.
        if not proxy and valid_ipv4(geoip) and not _keeps_ipv6(
            geolocation, geoip_db, i_know_what_im_doing
        ):
            config['network:ipv4Only'] = True

    # A page that receives a position without a prompt must also see
    # permissions.query({name: 'geolocation'}) report "granted" -- that is
    # what a real Firefox with a stored site grant does. The C++ auto-grant
    # alone delivers the fix while the Permissions API still says "prompt",
    # which is an incoherence a page can test (daijro/camoufox#769). The
    # allow-by-default pref is the same state a user creates by choosing
    # "Always allow", so both APIs agree without any per-site permission.
    if 'geolocation:latitude' in config and 'geolocation:longitude' in config:
        firefox_user_prefs.setdefault('permissions.default.geo', 1)

    # Raise a warning when a proxy is being used without spoofing geolocation.
    # This is a very bad idea; the warning cannot be ignored with i_know_what_im_doing.
    elif (
        proxy
        and 'localhost' not in proxy.get('server', '')
        and not is_domain_set(config, 'geolocation')
    ):
        LeakWarning.warn('proxy_without_geoip')

    # Set locale
    if locale:
        handle_locales(locale, config, seed=locale_seed(config, _identity_salt))

    # Select the browser's UI locale to match the Intl locale. Every
    # package bakes in Firefox's language packs as packaged locales
    # (browser/scripts/inject-locales.py); without this pref the browser stays en-US, so
    # a spoofed fr-FR localizes Intl/number/date formatting while
    # input.validationMessage and XML parse errors stay English -- a mix no real
    # Firefox produces (a Mozilla fr build localizes both). Gecko negotiates the
    # value against the packaged locales exactly as a localized build does
    # (fr-FR -> fr, pt-BR -> pt-BR), falling back to en-US. Always set: an EMPTY
    # value would follow the host OS locale now that more than en-US is packaged.
    if config.get('locale:language'):
        requested = '-'.join(
            part
            for part in (
                config['locale:language'],
                config.get('locale:script'),
                config.get('locale:region'),
            )
            if part
        )
    else:
        requested = 'en-US'
    firefox_user_prefs.setdefault('intl.locale.requested', requested)

    # Stock learns its home region from a network lookup this launch turns off,
    # and writes it here. Without it the search service offers the region-less
    # engine list (a German identity lacked Ecosia and Startpage) and the DoH
    # rollout, which decides by region, never decides at all.
    if config.get('locale:region'):
        firefox_user_prefs.setdefault('browser.search.region', config['locale:region'])

    # Spoof the speech-synthesis voice list.
    #
    # This has to fail CLOSED. Firefox registers the host's speech-dispatcher /
    # SAPI / NSSpeech voices unless something stops it, and nsSynthVoiceRegistry
    # only stops it when Camoufox owns the list. Leaving `voices` unset -- which
    # the old `except Exception: pass` did on any generation failure -- exposed
    # every native voice on the box (14805 espeak-ng entries on a stock Linux
    # install) under a fingerprint claiming macOS or Windows: it both leaks the
    # real host OS and contradicts the rest of the profile (#731).
    #
    # Drawn after the locale is resolved (locale= or geoip): the Windows voice
    # list is the display language's pack, so an fr-FR identity has French
    # voices, not the en-US ones.
    if not _user_set_voices or ('voices' not in config and 'voices:speechd' not in config):
        # A preset's voices are its platform's, maybe not this OS's, and the
        # browser reads voices:speechd before voices.
        config.pop('voices', None)
        config.pop('voices:speechd', None)
        os_name_v = OS_NAMES.get(target_os, 'macos')
        voice_locale = config.get('navigator.language')
        if config.get('locale:language'):
            voice_locale = '-'.join(
                part for part in (config['locale:language'], config.get('locale:region')) if part
            )
        try:
            config.update(draw_voice_config(
                os_name_v, voice_locale, seed=identity_seed(config, _identity_salt)
            ))
        except (OSError, ValueError, KeyError) as e:
            # An empty list still blocks the host's voices (see below), so a
            # generation failure degrades to "no voices" rather than "all of
            # the host's".
            FallbackWarning.warn(
                'Drawing the speech voices', 'no speech voices', e, config.get('navigator.userAgent')
            )
            config['voices'] = []

    # Pin the block explicitly instead of relying on a non-empty list to imply
    # it, so an empty list -- or one whose entries the browser rejects as
    # malformed -- cannot fall through to the host's native voices. set_into
    # leaves an explicit caller value alone.
    set_into(config, 'voices:blockIfNotDefined', True)

    # humanize runs in the driver (camoufox._humanize_playwright): checked here,
    # and nothing of it reaches the browser's config.
    normalize_humanize(humanize)

    # Enable the main world context creation
    if main_world_eval:
        set_into(config, 'allowMainWorld', True)

    # Allow addon open new tabs
    if allow_addon_new_tab:
        set_into(config, 'allowAddonNewtab', True)

    # Fresh profiles get a toggle's pref only when on. A persistent profile
    # may need the stock value written once to clear an earlier toggled value.
    if block_images:
        LeakWarning.warn('block_images', i_know_what_im_doing)
    if disable_coop:
        LeakWarning.warn('disable_coop', i_know_what_im_doing)
    for on, pref, stock, toggled in (
        (block_images, 'permissions.default.image', 1, 2),
        (block_webrtc, 'media.peerconnection.enabled', True, False),
        (disable_coop, 'browser.tabs.remote.useCrossOriginOpenerPolicy', True, False),
    ):
        set_toggle_pref(firefox_user_prefs, pref, bool(on), stock, toggled, launch_options.get('user_data_dir'))
    # A persistent context takes its context options here.
    if launch_options.get('is_mobile'):
        LeakWarning.warn('is_mobile', i_know_what_im_doing)

    # Drop values the source supplied that this identity cannot keep, before the
    # WebGL pool below defers to them (a preset's own GPU pair wins over
    # sampling). Here, not earlier, because the check reads the core count and
    # the screen, which the host core count and the display clamp replace.
    warn_kept_incoherent(coherence.drop_incoherent_source_values(config, target_os, _caller_keys))

    # block_webgl, or the caller's own pref: either turns WebGL off for the plan.
    webgl_off = bool(block_webgl) or webgl_pref_off(firefox_user_prefs)
    # The names the caller or a preset gave. merge_into keeps the config's over
    # webgl_config's device, so both must be the host's.
    device = tuple(webgl_config) if webgl_config else (None, None)
    claimed = (config.get('webGl:vendor', device[0]), config.get('webGl:renderer', device[1]))
    named_gpus = {pair for pair in (device, claimed) if all(pair)}

    def plan(env: Dict[str, Any], automatic: bool = False) -> Tuple[bool, Optional[Gpu], List[Optional[Gpu]]]:
        """plan_rendering in this environment, and what the probe read if it was asked."""
        probed: List[Optional[Gpu]] = []

        def probe() -> Optional[Gpu]:
            probed.append(None)
            try:
                probed[0] = host_gpu(browser_binary, headless, env, firefox_user_prefs)
            except Exception as e:
                if not automatic:
                    raise
                _failed_cards.add((browser_binary, automatic_node))
                FallbackWarning.warn(f"Probing the host's GPU on {automatic_node}", 'a launch that names no GPU', e)
            return probed[0]

        return (*plan_rendering(target_os, canvas_noise, named_gpus, webgl_off, probe), probed)

    # A card nobody named never makes the claims worse than naming none does. It is
    # kept when the probe on it reads a GPU the identity can claim, or, unprobed,
    # when nothing claimed can contradict its pixels
    # (`headless-linux-draws-on-the-boot-card` in ci/tribal-rules.yml).
    kept = False
    if automatic_node and (browser_binary, automatic_node) not in _failed_cards:
        cover_canvas, host, probed = plan({**env, RENDER_NODE_ENV: automatic_node}, automatic=True)
        if probed:
            kept = renders_on_hardware(host) and not coherence.cpu_conflict(
                {**config, 'webGl:renderer': host[1]}, target_os
            )
        else:
            kept = cover_canvas or webgl_off or not named_gpus
    if kept:
        env[RENDER_NODE_ENV] = automatic_node
    else:
        cover_canvas, host, probed = plan(env)
    if env.get(RENDER_NODE_ENV) and probed and probed[0] and not renders_on_hardware(probed[0]):
        LeakWarning.warn('headless_gpu_draws_in_software', node=env[RENDER_NODE_ENV], renderer=probed[0][1])
    if cover_canvas:
        add_canvas_placeholder(firefox_user_prefs)
        LeakWarning.warn('canvas_noise', i_know_what_im_doing)
    else:
        # The fork's canvas noise (canvas-spoofing.patch), drawn per launch so two
        # launches on one host render different canvases. Only where the placeholder
        # does not cover the canvas: without a seed the patch is inert.
        set_into(config, 'canvas:seed', randint(1, 4_294_967_295))  # nosec

    gpu_drawn = not (webgl_config or config.get('webGl:renderer') or host)
    if webgl_off:
        firefox_user_prefs['webgl.disabled'] = True
        if block_webgl:
            LeakWarning.warn('block_webgl', i_know_what_im_doing)
    else:
        # A pair the caller named, or the preset's own GPU, keeps its name and
        # gets that device's recorded parameters. webgl_for_gpu raises for a GPU
        # fpgen has never seen: the caller asked for something that does not exist.
        if webgl_config:
            webgl_fp = webgl_for_gpu(target_os, *webgl_config, seed=identity_seed(config, _identity_salt))
        elif config.get('webGl:vendor') and config.get('webGl:renderer'):
            webgl_fp = webgl_for_gpu(
                target_os, config['webGl:vendor'], config['webGl:renderer'],
                seed=identity_seed(config, _identity_salt),
            )
        elif host:
            # Claim the GPU the canvas really renders on.
            webgl_fp = webgl_for_gpu(target_os, *host, seed=identity_seed(config, _identity_salt))
        else:
            # Synthetic path: keep the GPU coherent with the screen fpgen
            # already picked. Sampling the two independently yields pairs no
            # real machine ships -- a discrete desktop GPU behind a 1024x600
            # panel -- which consistency checks read as masking (#729).
            webgl_fp = sample_webgl_for_screen(
                target_os, config.get('screen.width'), config.get('screen.height'),
                seed=identity_seed(config, _identity_salt),
                cores=config.get('navigator.hardwareConcurrency'),
                cpu=config,
            )
        enable_webgl2 = webgl_fp.pop('webGl2Enabled')

        # Merge the WebGL fingerprint into the config
        merge_into(config, webgl_fp)
        # Set the WebGL preferences
        merge_into(
            firefox_user_prefs,
            {
                'webgl.enable-webgl2': enable_webgl2,
                'webgl.force-enabled': True,
            },
        )

    # The CPU follows the GPU, so it is drawn once the GPU is final. A CPU the
    # caller named that the GPU contradicts (a preset's, webgl_config's, the
    # host's) is no machine at all.
    if cpu is not None:
        _conflict = coherence.cpu_conflict(config, target_os, core_count_note(_user_set_navigator, bool(pin_cpu_cores)))
        if _conflict:
            raise ValueError(f'cpu={cpu!r}: {_conflict}')
    set_cpu_default(config, target_os, _identity_salt)

    # Every identity passes the whole-identity checks, whatever built it: a
    # generated fingerprint, a bundled preset, or a config the caller wrote.
    # The pools are sampled independently -- navigator and screen from the
    # generator, GPU from fpgen's WebGL records, fonts and voices from their own
    # catalogues -- so a machine that never existed can be assembled from parts
    # that are each fine on their own. See coherence.py.
    _incoherent = coherence.apply(config, target_os, _caller_keys)
    warn_kept_incoherent(_incoherent)
    warn_other_firefox(config, _caller_keys, executable_path)
    warn_apple_silicon_over_host(config, target_os, _caller_keys, gpu_drawn, i_know_what_im_doing)
    if _incoherent and debug:
        for _violation in _incoherent:
            print(f'Incoherent identity ({_violation.rule}): {_violation.detail}')

    # The browser computes canvas, audio, Opus, wasm and NaNs as the claimed
    # CPU does (cpu-identity.patch). A build without the patch ignores the pref
    # and computes as the host does.
    _cpu_pref = cpu_identity_pref(config)
    if _cpu_pref:
        firefox_user_prefs.setdefault('general.cpu_identity', _cpu_pref)
    if vpx_realtime_only(config, target_os):
        firefox_user_prefs.setdefault('media.libvpx.realtime_only', True)

    # Render at the claimed display scale, so (resolution) and the CSS geometry
    # agree with devicePixelRatio as on the real machine (#933). That includes 1:
    # on a HiDPI host the host's own scale would otherwise reach (resolution).
    if config.get('window.devicePixelRatio'):
        firefox_user_prefs.setdefault('layout.css.devPixelsPerPx', _dpr_pref(config['window.devicePixelRatio']))
    if headless is False and not virtual_display and screen_cons:
        fit = _physical_scale(config, firefox_user_prefs)
        for axis, cap in (('Width', screen_cons.max_width), ('Height', screen_cons.max_height)):
            size = config.get(f'window.outer{axis}')
            if axis == 'Height' and host_visible_height and (not cap or host_visible_height < cap):
                if size and size * fit > host_visible_height:
                    raise ValueError(
                        f'window.outerHeight {size} at display scale {fit:g} needs {size * fit:g} pixels, '
                        f'but this monitor shows {host_visible_height} between the menu bar and the Dock. '
                        'Pass a smaller screen and window, or run headless.'
                    )
            elif cap and size and size * fit > cap:
                raise ValueError(
                    f'window.outer{axis} {size} at display scale {fit:g} needs {size * fit:g} pixels, '
                    f'but this monitor has {cap}. Pass a smaller screen and window, or run headless.'
                )

    set_webgpu(firefox_user_prefs, target_os, (config.get('webGl:vendor'), config.get('webGl:renderer')), host)

    # Cache previous pages, requests, etc (uses more memory)
    if enable_cache:
        merge_into(firefox_user_prefs, CACHE_PREFS)

    # Only the user agent this launch drew: a caller's, a preset's and a saved
    # fingerprint's stay theirs. After every seeded draw.
    if not (_used_preset or _passed_fingerprint or 'navigator.userAgent' in _caller_keys):
        kept_app_version = config.get('navigator.appVersion') if 'navigator.appVersion' in _caller_keys else None
        present_ubuntu_firefox(config)
        if kept_app_version is not None:
            config['navigator.appVersion'] = kept_app_version

    # Print the config if debug is enabled
    if debug:
        print('[DEBUG] Config:')
        pprint(config)

    # Validate the config
    warn_if_executable_predates_playwright(executable_path)
    validate_config(config, path=executable_path)

    # A SOCKS5 proxy's credentials go to Juggler, not through Playwright, which
    # refuses them (socks5_auth).
    proxy, proxy_auth = socks5_auth(proxy)

    # Prepare environment variables to pass to Camoufox
    env_vars = _LaunchEnv({
        **get_env_vars(config, target_os, path=executable_path),
        **get_pref_env_vars(firefox_user_prefs),
        **(proxy_auth_env(proxy_auth) if proxy_auth else {}),
        **env,
    })
    env_vars.hevc_host = _host_os_key() if owns_codecs else None
    result = {
        "executable_path": browser_binary,
        "args": args,
        "env": env_vars,
        "firefox_user_prefs": firefox_user_prefs,
        "headless": headless,
        **(launch_options if launch_options is not None else {}),
    }
    # Only include proxy if it's not None (Playwright 1.55+ validates this)
    # https://github.com/coryking/camoufox/commit/1336e8e509e8c12a896a09d9ee51f131f739f106
    # Thanks @coryking
    if proxy is not None:
        result["proxy"] = proxy

    return result
