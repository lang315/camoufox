"""A second first launch leaves the first one's download alone (#860)."""

import io
import zipfile

import pytest

from camoufox import multiversion, pkgman
from camoufox.exceptions import CamoufoxNotInstalled


class Fetcher:
    github_repo, version, build, verstr = "example/camoufox", "156.0.1", "beta.33", "156.0.1-beta.33"
    url, is_prerelease, _selected_version = "https://example.invalid/x.zip", False, None

    @staticmethod
    def download_file(file, url):
        [folder] = (multiversion.BROWSERS_DIR / "example").iterdir()
        multiversion.remove_incompatible_data()  # what every launch does first
        assert folder.is_dir()
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, "w") as z:
            z.writestr("camoufox-bin", "x")
        file.write(archive.getvalue())
        file.flush()


def test_a_second_launch_during_the_first_install_keeps_it():
    assert not pkgman.INSTALL_DIR.exists()
    assert multiversion.install_versioned(Fetcher())
    assert (multiversion.get_active_path() / "camoufox-bin").read_text() == "x"


def test_an_install_that_was_cut_off_is_installed_again():
    folder = multiversion.BROWSERS_DIR / "example" / "156.0.1-beta.33"
    folder.mkdir(parents=True)
    (folder / "camoufox-bin").write_text("half")
    multiversion.COMPAT_FLAG.touch()
    with pytest.raises(CamoufoxNotInstalled):
        pkgman.camoufox_path(download_if_missing=False)
    assert multiversion.install_versioned(Fetcher())
    assert (multiversion.get_active_path() / "camoufox-bin").read_text() == "x"


def test_a_cache_from_before_the_versioned_layout_is_still_deleted():
    pkgman.INSTALL_DIR.mkdir(parents=True)
    (pkgman.INSTALL_DIR / "version.json").write_text("{}")
    multiversion.remove_incompatible_data()
    assert not pkgman.INSTALL_DIR.exists()
