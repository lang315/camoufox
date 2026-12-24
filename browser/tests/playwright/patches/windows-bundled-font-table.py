r"""
A Linux or macOS identity on Windows takes the bundled fonts from the table (#345).

Without it every process of such an identity opens and parses 1,600 font files,
about 3 s of CPU, so a launch, a new tab and every new site wait for that. Two
checks, neither of them a timing:

  same fonts   the table's DirectWrite collection equals the one DirectWrite makes
               from the files, over every family and face (scripts/windows-font-table.cpp,
               compiled here: it needs the Visual Studio C++ tools)
  used         every process that logs a source logs `source=table`, among them
               the parent and at least one child, and a Windows identity, whose
               fonts are the host's, logs neither source

It does not see a process that builds the fonts without logging, or logs nothing
at all. So the Windows identity's half goes red when the check that the identity
claims the host's OS breaks, and not when bundled fonts load by another path.

    python browser/tests/playwright/patches/windows-bundled-font-table.py
"""

import asyncio
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import resolve_binary  # noqa: E402

SCRIPTS = Path(__file__).resolve().parents[3] / "scripts"
VSWHERE = r"%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe"
# "[Parent 1234: Main Thread]: D/fontlist CAMOU-FL bundled-fonts source=files why=..."
SOURCE = re.compile(r"\[(\w+) (\d+): [^\]]*\]: D/fontlist CAMOU-FL bundled-fonts source=(.*)")


def same_fonts(binary: Path) -> bool:
    with tempfile.TemporaryDirectory(prefix="font-table-") as tmp:
        build = Path(tmp) / "build.cmd"
        build.write_text(
            "@echo off\n"
            f'for /f "usebackq delims=" %%i in (`"{VSWHERE}" -latest -products * -property installationPath`) do '
            'call "%%i\\VC\\Auxiliary\\Build\\vcvars64.bat" >nul\n'
            f'cl /nologo /EHsc /O2 /std:c++17 /utf-8 /Fe:tool.exe "{SCRIPTS / "windows-font-table.cpp"}" dwrite.lib\n', encoding="utf-8")
        subprocess.run(["cmd", "/c", str(build)], cwd=tmp, check=True)
        return subprocess.run([str(Path(tmp) / "tool.exe"), "check", str(binary.parent / "fonts"),
                               str(binary.parent / "windows-font-table.tsv")]).returncode == 0


async def sources(binary: Path, identity: str) -> list:
    """(process kind, pid, source) of every process that built the bundled fonts."""
    from camoufox.async_api import AsyncCamoufox

    with tempfile.TemporaryDirectory(prefix="font-table-", ignore_cleanup_errors=True) as tmp:
        env = {**os.environ, "MOZ_LOG": "sync,fontlist:4", "MOZ_LOG_FILE": str(Path(tmp) / "log")}
        async with AsyncCamoufox(headless=True, os=identity, executable_path=str(binary), env=env,
                                 i_know_what_im_doing=True) as browser:
            page = await browser.new_page()
            await page.set_content("<body>fonts</body>")
            await page.evaluate("document.body.offsetWidth")
        return sorted({m for f in Path(tmp).iterdir() for m in SOURCE.findall(f.read_text(encoding="utf-8", errors="replace"))})


def main():
    binary = Path(resolve_binary())
    failures = []
    if not same_fonts(binary):
        failures.append("the table does not give the collection of the files")
    for identity in ("linux", "macos", "windows"):
        found = asyncio.run(sources(binary, identity))
        print(f"{identity}: {found}")
        if identity == "windows":
            if found:
                failures.append(f"windows: {found}, expected no bundled-font source")
            continue
        if {kind for kind, _, _ in found} != {"Parent", "Child"} or {s.strip() for _, _, s in found} != {"table"}:
            failures.append(f"{identity}: expected source=table from the parent and a content process")
    for f in failures:
        print("FAIL", f)
    print("FAIL" if failures else "PASS")
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
