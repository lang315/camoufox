"""
Manager for handling multiple Camoufox versions side by side
"""

import errno
import os
import secrets
import shlex
import shutil
import sys
import tempfile
import time
from contextlib import ExitStack, contextmanager, suppress
from dataclasses import dataclass
from pathlib import Path
from typing import TYPE_CHECKING, Callable, Dict, Iterator, List, Optional, Tuple, TypeVar

if TYPE_CHECKING:
    from .pkgman import AvailableVersion

if sys.platform == 'win32':
    import msvcrt
else:
    import fcntl

import orjson
import rich_click as click

from .pkgman import INSTALL_DIR, OS_NAME, Version, rprint, unzip, verify_sha256, write_atomic

BROWSERS_DIR: Path = INSTALL_DIR / "browsers"
CONFIG_FILE: Path = INSTALL_DIR / "config.json"
REPO_CACHE_FILE: Path = INSTALL_DIR / "repo_cache.json"
COMPAT_FLAG: Path = INSTALL_DIR / ".0.5_FLAG"
# goapi locks this file too (goapi/pkg/browser/config.go), and keeps to the same waits.
CACHE_LOCK_NAME = ".config.lock"

POLL_EVERY = 0.01
LOCK_WAIT = 10.0  # for a holder that is stopped; one that runs lets go in milliseconds
REFUSED_WAIT = 2.0  # for a file another process has open (Windows)
HALF_WRITTEN_WAIT = 0.25  # for a file that does not parse: older launchers write in place
# For a config.json that is not there. Windows can show none while another launch
# replaces it, for up to 62 ms in #840's runs, and TypeScript does that without the lock.
MISSING_WAIT = 0.25

T = TypeVar('T')


def remove_incompatible_data() -> None:
    """Delete a cache directory written before the versioned layout (no COMPAT_FLAG)."""
    if INSTALL_DIR.exists() and any(INSTALL_DIR.iterdir()) and not COMPAT_FLAG.exists():
        rprint("Cleaning old data...", fg="yellow")
        shutil.rmtree(INSTALL_DIR)


def while_refused(op: Callable[[], T]) -> T:
    """
    Repeat `op` while Windows refuses it because another process has the file open
    """
    deadline = time.monotonic() + REFUSED_WAIT
    while True:
        try:
            return op()
        except PermissionError:
            if OS_NAME != 'win' or time.monotonic() >= deadline:
                raise
        time.sleep(POLL_EVERY)


def _try_lock(fd: int) -> None:
    # flock, not lockf: a POSIX record lock does not exclude goapi's flock.
    if sys.platform == 'win32':
        msvcrt.locking(fd, msvcrt.LK_NBLCK, 1)
    else:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)


def _unlock(fd: int) -> None:
    if sys.platform == 'win32':
        msvcrt.locking(fd, msvcrt.LK_UNLCK, 1)
    else:
        fcntl.flock(fd, fcntl.LOCK_UN)


# What a filesystem without locks answers; EINVAL is Windows' and the BSDs'.
_NO_LOCKS = {errno.EINVAL, errno.ENOLCK, errno.ENOSYS, errno.ENOTSUP, errno.EOPNOTSUPP}


@contextmanager
def _cache_lock() -> Iterator[None]:
    """
    Hold the lock on the cache's JSON files. The OS drops it with its holder.

    Not reentrant: code that runs under it must not load a config or a repo cache.
    """
    _mark_cache()
    lock = INSTALL_DIR / CACHE_LOCK_NAME
    try:
        fd = os.open(lock, os.O_RDWR | os.O_CREAT, 0o644)
        # The umask can hide a new file from the other users of the cache. Only
        # its owner can change the mode, so an error is another user's file.
        with suppress(OSError):
            lock.chmod(0o644)
    except OSError:
        if not lock.exists():
            raise
        fd = os.open(lock, os.O_RDONLY)  # another user's: reading it is enough to lock it
    locked = False
    try:
        deadline = time.monotonic() + LOCK_WAIT
        while not locked:
            try:
                _try_lock(fd)
                locked = True
            except (BlockingIOError, PermissionError):  # held, on Unix and on Windows
                if time.monotonic() >= deadline:
                    raise TimeoutError(f"{lock}: another process holds this lock") from None
                time.sleep(POLL_EVERY)
            except OSError as e:
                if e.errno not in _NO_LOCKS:
                    raise
                rprint(
                    f"Warning: the filesystem of {INSTALL_DIR} has no file locks; "
                    "two launches at once can lose a change to config.json.",
                    fg="yellow",
                )
                break
        yield
    finally:
        if locked:
            _unlock(fd)
        os.close(fd)


def _read_json(path: Path, missing_wait: float = 0, recheck: bool = False) -> Dict:
    """
    The JSON object in `path`, or an empty dict when the file is missing or
    holds something else. A file that cannot be read raises: taken for empty,
    it would drop the user's choice. With `recheck`, for a caller without the
    lock, a missing file is looked for again under it.
    """
    start = time.monotonic()
    while True:
        wait = HALF_WRITTEN_WAIT
        try:
            data = orjson.loads(while_refused(path.read_bytes))
            return data if isinstance(data, dict) else {}
        except FileNotFoundError:
            # Windows shows no file for a moment while another launch replaces it.
            if recheck and (INSTALL_DIR / CACHE_LOCK_NAME).exists():
                recheck = False
                with ExitStack() as lock:
                    try:
                        lock.enter_context(_cache_lock())
                    except TimeoutError:
                        raise
                    except OSError:
                        pass  # not for this user: "not found" stands
                    else:
                        return _read_json(path, missing_wait)
            # Without the flag no launcher has written here: a first launch waits for nothing.
            if OS_NAME != 'win' or not COMPAT_FLAG.exists():
                return {}
            wait = missing_wait
        except orjson.JSONDecodeError:
            pass
        if time.monotonic() - start >= wait:
            return {}
        time.sleep(POLL_EVERY)


def _write_json(path: Path, data: Dict) -> None:
    """
    Replace `path` in one step. The caller holds the cache's lock
    """
    content = orjson.dumps(data, option=orjson.OPT_INDENT_2)
    # The umask can hide a new file from the other users of the cache.
    while_refused(lambda: write_atomic(path, content, mode=0o644))


def _mark_cache() -> None:
    """
    Write the compatibility flag. Without it, the next launch deletes a cache
    that holds anything, so it goes in before anything else
    """
    INSTALL_DIR.mkdir(parents=True, exist_ok=True)
    if not COMPAT_FLAG.exists():
        COMPAT_FLAG.touch()


def load_config() -> Dict:
    """
    Load user config from disk, or return empty dict
    """
    return _read_json(CONFIG_FILE, MISSING_WAIT, recheck=True)


def update_config(edit: Callable[[Dict], Optional[bool]]) -> None:
    """
    Load the user config, change it with `edit` and save it, as one step that no
    other Python or goapi process can come between. Nothing is saved when `edit`
    returns False. It runs under the lock: no download, no prompt, no other load.
    """
    with _cache_lock():
        config = _read_json(CONFIG_FILE, MISSING_WAIT)
        if edit(config) is not False:
            _write_json(CONFIG_FILE, config)


def get_default_channel() -> str:
    """
    Get the default repo's stable channel string (like official/stable)
    """
    from .pkgman import RepoConfig

    return f"{RepoConfig.get_default_name().lower()}/stable"


def load_repo_cache() -> Dict:
    """
    Load cached repo data from disk
    """
    # Every launch reads it and most caches have none, so a missing one is no
    # wait, and no lock either: a stopped holder would fail the launch.
    return _read_json(REPO_CACHE_FILE)


def save_repo_cache(cache: Dict) -> None:
    """
    Save repo cache to disk
    """
    with _cache_lock():
        _write_json(REPO_CACHE_FILE, cache)


def latest_per_build(versions: List[Dict]) -> List[Dict]:
    """
    Keep one cache dict per version-build, the newest by created_at
    """
    best: Dict[str, Dict] = {}
    for v in versions:
        key = f"{v['version']}-{v['build']}"
        cur = best.get(key)
        if cur is None or (v.get('created_at') or "") > (cur.get('created_at') or ""):
            best[key] = v
    return sorted(
        best.values(),
        key=lambda v: (v['version'], v.get('created_at') or ""),
        reverse=True,
    )


def get_repo_name(github_repo: str) -> str:
    """
    Get display name for a repo from repos.yml, lowercased
    """
    from .pkgman import RepoConfig

    for repo in RepoConfig.load_repos():
        if github_repo in repo.repos:
            return repo.name.lower()
    return github_repo.split('/')[0].lower()


@dataclass
class InstalledVersion:
    """
    Information about an installed Camoufox version
    """

    repo_name: str
    version: Version
    path: Path
    is_active: bool = False
    is_prerelease: bool = False
    asset_id: Optional[int] = None
    asset_size: Optional[int] = None
    asset_updated_at: Optional[str] = None
    sha256: Optional[str] = None
    created_at: Optional[str] = None

    @property
    def relative_path(self) -> str:
        """
        Path relative to INSTALL_DIR like browsers/jwriter20/150.0.2-beta.25-8020db3b
        """
        return f"browsers/{self.repo_name}/{self.path.name}"

    @property
    def channel_path(self) -> str:
        """
        Channel display string (like official/stable/134.0.2-beta.20)
        """
        ctype = "prerelease" if self.is_prerelease else "stable"
        return f"{self.repo_name}/{ctype}/{self.version.full_string}"

    def get_changes(self, available: 'AvailableVersion') -> List[str]:
        """
        Compare with an available version and return change indicators
        """
        changes: List[str] = []
        if self.is_prerelease and not available.is_prerelease:
            changes.append("prerelease -> stable")
        elif not self.is_prerelease and available.is_prerelease:
            changes.append("stable -> prerelease")

        if self.asset_updated_at and available.asset_updated_at:
            if self.asset_updated_at != available.asset_updated_at:
                changes.append("asset updated")
        elif self.asset_size and available.asset_size:
            if self.asset_size != available.asset_size:
                changes.append("asset updated")

        return changes


def version_folder_name(version: str, build: str, sha8: str = "") -> str:
    """
    Install folder name with an optional sha8 suffix
    """
    base = f"{version}-{build}"
    return f"{base}-{sha8}" if sha8 else base


def _match_install(
    full: str, sha256: Optional[str], by_folder: Dict[str, 'InstalledVersion'], count: int
) -> Optional['InstalledVersion']:
    """
    Get the installed folder for a catalog item
    Falls back to version-build/ (without the sha8) for backwards compatibility
    """
    sha8 = (sha256 or "")[:8]
    if sha8:
        exact = by_folder.get(f"{full}-{sha8}")
        if exact is not None:
            return exact
    legacy = by_folder.get(full)
    if legacy is None:
        return None
    if legacy.sha256:
        return legacy if legacy.sha256 == sha256 else None
    return legacy if count <= 1 else None


def find_install(
    version_build: str, sha256: Optional[str], installed: List['InstalledVersion'], count: int = 1
) -> Optional['InstalledVersion']:
    """
    Installed version for a single version-build and sha, legacy folder allowed
    """
    return _match_install(version_build, sha256, {iv.path.name: iv for iv in installed}, count)


def find_installed_by_build(
    build: str, repo_name: Optional[str] = None
) -> Optional[InstalledVersion]:
    """
    Find an installed version by its build string
    """
    for v in list_installed():
        if v.version.build == build:
            if repo_name is None or v.repo_name == repo_name:
                return v
    return None


def list_installed(config: Optional[Dict] = None) -> List[InstalledVersion]:
    """
    Scan browsers/ for installed versions, sorted by repo then version descending
    `config` is the loaded user config, for a caller that holds it
    """
    installed: List[InstalledVersion] = []
    if config is None:
        config = load_config()
    active = config.get('active_version')

    if not BROWSERS_DIR.exists():
        return installed

    for repo_dir in BROWSERS_DIR.iterdir():
        if not repo_dir.is_dir() or repo_dir.name.startswith('.'):
            continue

        for version_dir in repo_dir.iterdir():
            if not version_dir.is_dir():
                continue

            version_json = version_dir / 'version.json'
            if not version_json.exists():
                continue

            try:
                ver = Version.from_path(version_dir)
                with open(version_json, 'rb') as f:
                    version_data = orjson.loads(f.read())
                rel_path = f"browsers/{repo_dir.name}/{version_dir.name}"
                installed.append(
                    InstalledVersion(
                        repo_name=repo_dir.name,
                        version=ver,
                        path=version_dir,
                        is_active=(rel_path == active),
                        is_prerelease=version_data.get('prerelease', False),
                        asset_id=version_data.get('asset_id'),
                        asset_size=version_data.get('asset_size'),
                        asset_updated_at=version_data.get('asset_updated_at'),
                        sha256=version_data.get('sha256'),
                        created_at=version_data.get('created_at'),
                    )
                )
            except (FileNotFoundError, orjson.JSONDecodeError):
                continue

    installed.sort(key=lambda x: (x.repo_name, x.version), reverse=True)

    from .browser_pin import effective_pin, matches

    pin = effective_pin(config)
    if pin:
        # Under the pin a launch runs the paired build, whatever active_version names.
        paired = next(
            (i for i in installed
             if matches(pin, i.repo_name, i.version.version or '', i.version.build)),
            None,
        )
        for inst in installed:
            inst.is_active = inst is paired
    return installed


def get_active_path() -> Optional[Path]:
    """
    Get path to active version, or None if no version is active
    """
    path, record = _choose_active(load_config())
    if record:
        # Decided again on the config the record goes into: the user may have
        # chosen another build since. No record, no lock, so a cache the user
        # cannot write still launches.
        def choose_again(config: Dict) -> bool:
            nonlocal path
            path, record = _choose_active(config)
            return record

        update_config(choose_again)
    return path


def _choose_active(config: Dict) -> Tuple[Optional[Path], bool]:
    """
    The install a launch runs, and whether config['active_version'] was changed to it
    """
    # A released library launches the build it was released with, whatever
    # happens to be marked active, unless the user explicitly chose otherwise.
    # It records nothing: upstream's package shares the folder and launches
    # whatever active_version names.
    from .browser_pin import effective_pin

    if effective_pin(config):
        return next((i.path for i in list_installed(config) if i.is_active), None), False

    active = config.get('active_version')
    if active:
        path = INSTALL_DIR / active
        if path.exists() and (path / 'version.json').exists():
            return path, False

    # Only auto-select if user didnt set a channel or pin
    if not config.get('channel') and not config.get('pinned'):
        installed = list_installed(config)
        if installed:
            config['active_version'] = installed[0].relative_path
            return installed[0].path, True

    return None, False


def set_active(relative_path: str) -> None:
    """
    Record an install as the active version, unless the release's pin decides
    """
    from .browser_pin import effective_pin

    def activate(config: Dict) -> bool:
        if effective_pin(config):
            return False
        config['active_version'] = relative_path
        return True

    update_config(activate)


def find_installed_version(specifier: str) -> Optional[Path]:
    """
    Find an installed version by path, build, full version, or repo/build
    """
    installed = list_installed()
    if not installed:
        return None

    specifier_lower = specifier.lower()

    for v in installed:
        if v.relative_path == specifier or v.relative_path == f"browsers/{specifier}":
            return v.path
        if f"browsers/{v.repo_name}/{v.version.full_string}".endswith(specifier):
            return v.path
        if f"{v.repo_name}/{v.version.build}".lower() == specifier_lower:
            return v.path
        if v.version.build.lower() == specifier_lower:
            return v.path
        if v.version.full_string.lower() == specifier_lower:
            return v.path
        if v.version.version and v.version.version.lower() == specifier_lower:
            return v.path

    return None


def _remove_abandoned_work() -> None:
    """Remove the work folders of installs that were killed."""
    for work in BROWSERS_DIR.glob('.fetch-*'):
        with suppress(OSError):
            if time.time() - work.stat().st_mtime > 86400:  # a younger one can be a live install
                shutil.rmtree(work, ignore_errors=True)


def _move_into_place(tree: Path, target: Path, replace: bool) -> None:
    """
    Rename the unpacked `tree` to `target`. An install another process finished
    there stays, unless `replace`. What is moved aside goes beside `tree`
    """
    old = tree.with_name('old')
    complete = target / 'version.json'
    if target.exists():
        if complete.exists() and not replace:
            return
        with suppress(FileNotFoundError):  # another process moved it first
            while_refused(lambda: os.rename(target, old))
        if not replace and (old / 'version.json').exists():  # finished since we looked
            tree = old
    try:
        target.parent.mkdir(parents=True, exist_ok=True)
        while_refused(lambda: os.rename(tree, target))
    except OSError:
        if complete.exists():  # another process was faster
            return
        if old.exists():
            while_refused(lambda: os.rename(old, target))
        raise


def install_versioned(fetcher, replace: bool = False) -> bool:
    """
    Install to browsers/{repo_name}/{version}-{build}-{sha8}, suffix omitted when no sha
    """
    repo_name = get_repo_name(fetcher.github_repo)
    if fetcher._selected_version and fetcher._selected_version.sha256:
        sha8 = fetcher._selected_version.sha8
    else:
        sha8 = getattr(fetcher, "installed_sha8", "")
    version_folder = version_folder_name(fetcher.version, fetcher.build, sha8)
    install_path = BROWSERS_DIR / repo_name / version_folder

    if install_path.exists() and (install_path / 'version.json').exists():
        if not replace:
            installed_v = find_installed_by_build(fetcher.build, repo_name)
            change_msg = ""
            if installed_v and fetcher._selected_version:
                changes = installed_v.get_changes(fetcher._selected_version)
                if changes:
                    change_msg = f" ({', '.join(changes)})"

            rprint(f"Version v{fetcher.verstr} already installed{change_msg}.", fg="yellow")
            if change_msg:
                rprint("Use --replace to update with the new release.", fg="yellow")
            else:
                rprint("Use --replace to reinstall.", fg="yellow")
            if not load_config().get('active_version'):

                from .browser_pin import effective_pin

                def activate(config: Dict) -> bool:
                    if config.get('active_version') or effective_pin(config):
                        return False
                    config['active_version'] = f"browsers/{repo_name}/{version_folder}"
                    return True

                update_config(activate)
            return False
        rprint(f"Replacing: {install_path}", fg="yellow")

    _mark_cache()
    _remove_abandoned_work()
    # Unpacked beside the target, so that only a whole install is ever at it. Not
    # mkdtemp: on Windows its private ACL would follow the files to the target.
    work = BROWSERS_DIR / f".fetch-{secrets.token_hex(8)}"
    tree = work / 'tree'
    try:
        work.mkdir(parents=True)

        with tempfile.NamedTemporaryFile() as temp_file:
            fetcher.download_file(temp_file, fetcher.url)

            expected_sha = (
                fetcher._selected_version.sha256
                if fetcher._selected_version
                else getattr(fetcher, "installed_sha256", None)
            )
            verify_sha256(temp_file, expected_sha, desc=f"Camoufox v{fetcher.verstr}")

            rprint(f'Extracting Camoufox: {install_path}')
            tree.mkdir(parents=True)
            unzip(temp_file, str(tree))

            if fetcher._selected_version:
                metadata = fetcher._selected_version.to_metadata()
            else:
                metadata = {
                    'version': fetcher.version,
                    'build': fetcher.build,
                    'prerelease': fetcher.is_prerelease,
                    'sha256': getattr(fetcher, "installed_sha256", None),
                    'created_at': getattr(fetcher, "installed_created_at", None),
                    'interface': getattr(fetcher, "installed_interface", 1),
                }
            with open(tree / 'version.json', 'wb') as f:
                f.write(orjson.dumps(metadata))

        if OS_NAME != 'win':
            os.system(f'chmod -R 755 {shlex.quote(str(tree))}')  # nosec

        _move_into_place(tree, install_path, replace)
        set_active(f"browsers/{repo_name}/{version_folder}")

        rprint(f'\nCamoufox v{fetcher.verstr} installed.', fg="green")
        rprint(f'Path: {install_path}', fg="green")
        return True

    except Exception as e:
        rprint(f"Error: {e}", fg="red")
        raise

    finally:
        # An old install that could not be put back stays in the work folder.
        if install_path.exists() or not (work / 'old').exists():
            shutil.rmtree(work, ignore_errors=True)


def remove_version(path: Path) -> bool:
    """
    Remove a specific version installation
    """
    if not path.exists():
        return False

    rprint(f'Removing: {path}')
    shutil.rmtree(path)

    parent = path.parent
    if parent.exists() and parent != BROWSERS_DIR and not any(parent.iterdir()):
        parent.rmdir()
    if BROWSERS_DIR.exists() and not any(BROWSERS_DIR.iterdir()):
        BROWSERS_DIR.rmdir()

    try:
        rel_path = path.relative_to(INSTALL_DIR).as_posix()
    except ValueError:
        return True  # Path not relative to INSTALL_DIR
    # A build that is not in use changes no config, and needs no lock.
    if load_config().get('active_version') != rel_path:
        return True

    def activate_another(config: Dict) -> bool:
        if config.get('active_version') != rel_path:
            return False
        remaining = list_installed(config)
        config['active_version'] = remaining[0].relative_path if remaining else None
        return True

    update_config(activate_another)

    return True


def installed_label(iv: 'InstalledVersion') -> str:
    """
    Short tag to tell coexisting installs apart, date or sha8
    """
    from .pkgman import format_asset_date

    if iv.created_at:
        date = format_asset_date(iv.created_at)
        if date:
            return date
    sha8 = (iv.sha256 or "")[:8]
    return sha8 or ""


def print_tree(show_header: bool = True, show_paths: bool = False) -> None:
    """
    Print installed versions as a tree
    """
    installed = list_installed()

    if not installed:
        rprint("No versions installed.", fg="yellow")
        rprint("Run `camoufox fetch` to install.", fg="yellow")
        return

    if show_header:
        rprint("Installed versions:\n", fg="yellow")

    current_repo = None
    for i, v in enumerate(installed):
        is_last = (i == len(installed) - 1) or (installed[i + 1].repo_name != v.repo_name)

        if v.repo_name != current_repo:
            current_repo = v.repo_name
            click.secho(f"{current_repo}/", fg="cyan", bold=True, nl=False)
            if show_paths:
                click.secho(f" -> {BROWSERS_DIR / current_repo}", fg="bright_black")
            else:
                click.echo()

        branch = "└── " if is_last else "├── "
        color = "green" if v.is_active else None

        click.echo(f"    {branch}", nl=False)
        click.secho(f"v{v.version.full_string}", fg=color, bold=v.is_active, nl=False)
        if v.is_prerelease:
            click.secho(" (prerelease)", fg="yellow", nl=False)
        else:
            click.secho(" (stable)", fg="blue", nl=False)
        tag = installed_label(v)
        if tag:
            click.secho(f" ({tag})", fg="bright_black", nl=False)
        if v.is_active:
            click.secho(" (active)", fg="green", bold=True, nl=False)
        click.echo()
