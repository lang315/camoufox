"""Two launches in one process that write the same file do not share a temporary one (#797)."""

import os
import threading

from camoufox import pkgman


def test_two_threads_do_not_share_the_temporary_file(tmp_path, monkeypatch):
    # AsyncCamoufox builds launch options in a thread pool, so two launches can
    # refresh the GeoIP database at once.
    dest = tmp_path / "geoip.mmdb"
    replace, raced = os.replace, []

    def racing_replace(source, target):
        if not raced:
            raced.append(True)
            other = threading.Thread(target=pkgman.write_atomic, args=(dest, b"other"))
            other.start()
            other.join()
        replace(source, target)

    monkeypatch.setattr(pkgman.os, "replace", racing_replace)
    pkgman.write_atomic(dest, b"first")
    assert dest.read_bytes() == b"first"
    assert list(tmp_path.iterdir()) == [dest]
