"""The Python range the package claims is one it can launch on (#797)."""

import tomllib
from pathlib import Path

from packaging.specifiers import SpecifierSet


def test_python_3_15_is_not_claimed():
    """fpgen 1.3.0 cannot draw an identity on 3.15 (binascii.Error: Incomplete
    Base85 group), so every generated launch fails there."""
    with open(Path(__file__).parent.parent / "pyproject.toml", "rb") as f:
        supported = SpecifierSet(tomllib.load(f)["tool"]["poetry"]["dependencies"]["python"])
    assert "3.11.0" in supported and "3.14.9" in supported
    assert "3.15.0" not in supported
