"""A release asset is a browser package only when its whole name is one (#797)."""

from camoufox.pkgman import RepoConfig, release_versions


def test_a_checksum_beside_the_package_is_not_a_package():
    config = RepoConfig.get_default()
    pattern = config.build_pattern(spoof_os="lin", spoof_arch="x86_64")
    package = "camoufox-150.0.2-beta.25-lin.x86_64.zip"
    release = {
        "assets": [
            {"name": name, "browser_download_url": f"https://example.test/{name}"}
            for name in (f"{package}.sha256", package)
        ]
    }
    urls = [v.url for v in release_versions(release, config, pattern, include_incompatible=True)]
    assert urls == [f"https://example.test/{package}"]
