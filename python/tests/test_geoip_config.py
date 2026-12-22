"""Which GeoIP source is active, and when its database is refreshed."""

import os
import time
import warnings
from pathlib import Path

import pytest
from yaml import safe_dump

from camoufox import geolocation
from camoufox.exceptions import UnknownIPLocation

DEFAULT = "GeoIP AIO by daijro"
DEPRECATED = "MaxMind GeoLite2"


def _mmdb(age_days=0):
    """A MaxMind database (format 2) holding no address, built `age_days` ago."""

    def text(value):
        return bytes([0x40 | len(value)]) + value.encode()

    def uint(kind, value, size):
        head = [kind << 5 | size] if kind < 8 else [size, kind - 7]
        return bytes(head) + value.to_bytes(size, "big")

    fields = {
        "node_count": uint(6, 1, 1),
        "record_size": uint(5, 24, 1),
        "ip_version": uint(5, 4, 1),
        "binary_format_major_version": uint(5, 2, 1),
        "binary_format_minor_version": uint(5, 0, 1),
        "database_type": text("test"),
        "description": b"\xe0",
        "languages": b"\x00\x04",
        "build_epoch": uint(9, int(time.time() - age_days * 86400), 8),
    }
    tree = b"\x00\x00\x01" * 2 + bytes(16)  # one node, both records "no data"
    body = b"".join(text(k) + v for k, v in fields.items())
    return tree + b"\xab\xcd\xefMaxMind.com" + bytes([0xE0 | len(fields)]) + body


def _serves(data):
    return lambda url, buffer, **kw: buffer.write(data)


@pytest.fixture(autouse=True)
def cache(tmp_path, monkeypatch):
    monkeypatch.setattr(geolocation, "GEOIP_DIR", tmp_path)
    monkeypatch.setattr(geolocation, "MMDB_DIR", tmp_path / "mmdb")
    monkeypatch.setattr(geolocation, "GEOIP_CONFIG", tmp_path / "config.yml")
    return tmp_path


def _saved(cache, **fields):
    (cache / "config.yml").write_text(safe_dump(fields))


def test_default_is_aio():
    assert geolocation.load_geoip_config()["name"] == DEFAULT
    repos, _ = geolocation._load_geoip_repos()
    assert [r["name"] for r in repos if r.get("deprecated")] == [DEPRECATED]


def test_implicit_deprecated_source_moves_to_default(cache):
    # What every cache written before the default changed holds
    _saved(cache, name=DEPRECATED)
    assert geolocation.load_geoip_config()["name"] == DEFAULT


def test_explicit_deprecated_source_is_kept(cache):
    _saved(cache, name=DEPRECATED, explicit=True)
    assert geolocation.load_geoip_config()["name"] == DEPRECATED


def test_implicit_source_missing_from_repos_moves_to_default(cache):
    # A source renamed or removed upstream, saved before it went
    _saved(cache, name="Gone")
    config = geolocation.load_geoip_config()
    assert config["name"] == DEFAULT
    assert "urls" in config and "paths" in config


def test_explicit_source_missing_from_repos_raises_naming_it(cache):
    _saved(cache, name="Gone", explicit=True)
    with pytest.raises(ValueError, match=r"'Gone' not found. Available: .*GeoIP AIO by daijro"):
        geolocation.load_geoip_config()


def test_an_explicit_source_missing_from_repos_can_be_replaced_from_the_cli(cache, monkeypatch):
    from camoufox import __main__ as cli

    _saved(cache, name="Gone", explicit=True)
    monkeypatch.setattr(cli, "_inquirer_select", lambda choices, message: dict(choices)[DEFAULT])
    cli._select_geoip_source()
    assert geolocation.load_geoip_config()["name"] == DEFAULT


def test_the_cli_reports_an_explicit_source_missing_from_repos(cache, monkeypatch, capsys):
    from click.testing import CliRunner

    from camoufox import __main__ as cli

    _saved(cache, name="Gone", explicit=True)
    monkeypatch.setattr(cli, "GEOIP_DIR", cache)
    monkeypatch.setattr(cli, "print_tree", lambda **_: None)

    info = cli.VersionInfo()
    info.geoip()
    info.console.print(info.t)
    assert "'Gone' not found" in " ".join(capsys.readouterr().out.split())

    result = CliRunner().invoke(cli.cli, ["list"])
    assert result.exit_code == 0, result.output
    assert "'Gone' not found" in result.output


def test_save_records_explicit_choice(cache):
    config = geolocation._get_geoip_config_by_name(DEPRECATED)
    geolocation.save_geoip_config(config, explicit=True)
    assert geolocation.load_geoip_config()["name"] == DEPRECATED
    geolocation.save_geoip_config(config)
    assert geolocation.load_geoip_config()["name"] == DEFAULT


def test_refresh_keeps_an_explicit_choice(cache, monkeypatch):
    # `camoufox fetch` and the weekly refresh download without naming a source
    _saved(cache, name=DEPRECATED, explicit=True)
    monkeypatch.setattr(geolocation, "webdl", _serves(_mmdb()))
    monkeypatch.setattr(geolocation, "_build_age_days", lambda path: 1)
    geolocation.download_mmdb()
    assert geolocation.load_geoip_config()["name"] == DEPRECATED


def test_deprecated_source_warns():
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        geolocation.warn_if_deprecated(geolocation._get_geoip_config_by_name(DEPRECATED))
        geolocation.warn_if_deprecated(geolocation._get_geoip_config_by_name(DEFAULT))
    assert [w.category for w in caught] == [FutureWarning]
    assert DEFAULT in str(caught[0].message)


def _database(cache, checked_days_ago):
    config = geolocation.load_geoip_config()
    path = geolocation.get_mmdb_path("ipv4", config)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b"")
    stamp = time.time() - checked_days_ago * 86400
    os.utime(path, (stamp, stamp))
    return config


@pytest.mark.parametrize(
    "checked, built, stale",
    [
        (0.5, 400, False),  # checked today: wait, even for an old build
        (2, 3, False),  # this week's build
        (2, 9, True),  # a release has been missed
        (40, 3, False),  # an old file holding a new build is not stale
        (2, None, True),  # unreadable database
    ],
)
def test_needs_update_reads_the_build_date(cache, monkeypatch, checked, built, stale):
    config = _database(cache, checked)
    monkeypatch.setattr(geolocation, "_build_age_days", lambda path: built)
    assert geolocation.needs_update(config) is stale


def test_missing_database_needs_update():
    assert geolocation.needs_update() is True


@pytest.mark.skipif(os.name == "nt", reason="POSIX mode bits stand in for the Windows ACL")
def test_the_database_takes_its_directory_permissions_not_the_staging_files(cache, monkeypatch):
    # The archive is unpacked in a private temporary directory. Since Python
    # 3.13 that directory is owner-only on Windows, and a file moved out of it
    # keeps that ACL, so another account or elevation level could not read the
    # database. An owner-only staged file reproduces that here.
    database = _mmdb()

    def unzip(zip_file, extract_path, **kw):
        fd = os.open(os.path.join(extract_path, "geoip.mmdb"), os.O_WRONLY | os.O_CREAT, 0o600)
        os.write(fd, database)
        os.close(fd)

    monkeypatch.setattr(geolocation, "webdl", lambda url, buffer, **kw: buffer.write(b"zip"))
    monkeypatch.setattr(geolocation, "unzip", unzip)
    monkeypatch.setattr(geolocation, "_build_age_days", lambda path: 1)
    geolocation.download_mmdb()

    mmdb = geolocation.get_mmdb_path("ipv4")
    umask = os.umask(0)
    os.umask(umask)
    assert mmdb.read_bytes() == database
    assert mmdb.stat().st_mode & 0o777 == 0o666 & ~umask
    assert not list(mmdb.parent.glob(".*.tmp"))


def _stale_database(data):
    """The default source's database holding `data`, due for a refresh."""
    config = geolocation.load_geoip_config()
    path = geolocation.get_mmdb_path("ipv4", config)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data)
    os.utime(path, (time.time() - 2 * 86400,) * 2)
    return config, path


def _offline(*args, **kwargs):
    raise ConnectionError("source unavailable")


def test_a_failed_refresh_keeps_the_local_database_and_says_how_old_it_is(monkeypatch):
    database = _mmdb(age_days=20)
    config, path = _stale_database(database)
    monkeypatch.setattr(geolocation, "webdl", _offline)

    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        # The lookup reached the local database, which holds no address
        with pytest.raises(UnknownIPLocation):
            geolocation.get_geolocation("203.0.113.7")

    assert [w.category for w in caught] == [RuntimeWarning]
    message = str(caught[0].message)
    assert "source unavailable" in message and "built 20 days ago" in message
    assert path.read_bytes() == database
    # The source is tried again in a day, not by every launch
    assert geolocation.needs_update(config) is False


@pytest.mark.parametrize("local", [None, b"half a database"], ids=["none", "unreadable"])
def test_a_failed_download_with_no_usable_database_raises(monkeypatch, local):
    if local is not None:
        _stale_database(local)
    monkeypatch.setattr(geolocation, "webdl", _offline)
    with pytest.raises(ConnectionError, match="source unavailable"):
        geolocation.get_geolocation("203.0.113.7")


@pytest.mark.parametrize("source", [DEFAULT, DEPRECATED], ids=["zipped", "bare"])
@pytest.mark.parametrize(
    "served",
    [b"<html>Service unavailable</html>", _mmdb()[:30]],
    ids=["not a database", "truncated"],
)
def test_a_bad_download_never_replaces_the_database(cache, monkeypatch, served, source):
    def unzip(zip_file, extract_path, **kw):
        zip_file.seek(0)
        (Path(extract_path) / "geoip.mmdb").write_bytes(zip_file.read())

    _saved(cache, name=source, explicit=True)
    database = _mmdb(age_days=20)
    _, path = _stale_database(database)
    monkeypatch.setattr(geolocation, "webdl", _serves(served))
    monkeypatch.setattr(geolocation, "unzip", unzip)
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        with pytest.raises(UnknownIPLocation):
            geolocation.get_geolocation("203.0.113.7")
    assert path.read_bytes() == database
    # A source the user chose is deprecated here, and warns of that too
    assert [w.category for w in caught if w.category is not FutureWarning] == [RuntimeWarning]
    assert not list(path.parent.glob(".*.tmp"))
