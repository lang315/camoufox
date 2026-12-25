r"""
A Linux or macOS identity on Windows takes the bundled fonts and their names from the tables (#345, #831).

Without it every process of such an identity opens and parses 1,600 font files,
about 3 s of CPU, so a launch, a new tab and every new site wait for that, and the
first legacy font name of a page waits over 4 s for every face to load. Two checks,
neither of them a timing:

  same fonts   the table's DirectWrite collection equals the one DirectWrite makes
               from the files, over every family and face, and the names table gives
               each face what its font does, found as the browser finds it
               (scripts/windows-font-table.cpp, compiled here: it needs the Visual
               Studio C++ tools)
  used         every process that logs a source logs `source=table`, among them
               the parent and at least one child, and a Windows identity, whose
               fonts are the host's, logs neither source. The parent, and no other
               process, logs `source=table` for the names, and after a legacy name
               was looked up no bundled face was read from its file

It does not see a process that builds the fonts without logging, or logs nothing
at all. So the Windows identity's half goes red when the check that the identity
claims the host's OS breaks, and not when bundled fonts load by another path. It does
not see whether Firefox reads a name ID that FaceNames() in windows-font-table.cpp
leaves out, because the comparison uses the same filter.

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
SOURCE = re.compile(r"\[(\w+) (\d+): [^\]]*\]: D/fontlist CAMOU-FL bundled-(fonts|names) source=(.*)")
FACE_FROM_FILE = re.compile(r"CAMOU-FL bundled-face source=file (.*)")
NAMES_READ = "InitOtherFamilyNames without deferring took"
FONTS = ["DejaVu Sans", "DejaVu Sans Condensed"]
LEGACY_LOOKUP = """() => {
  const c = document.createElement('canvas').getContext('2d');
  c.font = '72px "DejaVu Sans Condensed", monospace';
  c.measureText('HxmW0');
}"""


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
                               str(binary.parent / "windows-font-table.tsv"),
                               str(binary.parent / "windows-font-names.tsv")]).returncode == 0


async def sources(binary: Path, identity: str) -> tuple[list, list, bool]:
    """What a page's first legacy name left in the log: (process kind, pid, what, source) of every process
    that took the bundled fonts or their names, the faces read from their files, and whether the names were read."""
    from camoufox.async_api import AsyncCamoufox

    with tempfile.TemporaryDirectory(prefix="font-table-", ignore_cleanup_errors=True) as tmp:
        env = {**os.environ, "MOZ_LOG": "sync,fontlist:4,fontinit:5", "MOZ_LOG_FILE": str(Path(tmp) / "log")}
        async with AsyncCamoufox(headless=True, os=identity, executable_path=str(binary), env=env,
                                 config={"fonts": FONTS}, i_know_what_im_doing=True) as browser:
            page = await browser.new_page()
            await page.set_content("<body>fonts</body>")
            await page.evaluate("document.body.offsetWidth")
            await page.evaluate(LEGACY_LOOKUP)
        text = "\n".join(f.read_text(encoding="utf-8", errors="replace") for f in Path(tmp).iterdir())
        return sorted(set(SOURCE.findall(text))), FACE_FROM_FILE.findall(text), NAMES_READ in text


def main():
    binary = Path(resolve_binary())
    failures = []
    if not same_fonts(binary):
        failures.append("the tables do not give the collection and names of the files")
    for identity in ("linux", "macos", "windows"):
        found, from_file, names_read = asyncio.run(sources(binary, identity))
        print(f"{identity}: {found}, names read: {names_read}, faces read from files: {len(from_file)}")
        if identity == "windows":
            if found:
                failures.append(f"windows: {found}, expected no bundled-font source")
            continue
        if {(kind, what) for kind, _, what, _ in found} != {("Parent", "fonts"), ("Child", "fonts"), ("Parent", "names")} or \
                {s.strip() for *_, s in found} != {"table"}:
            failures.append(f"{identity}: expected source=table for the fonts from the parent and a content process, "
                            "and for the names from the parent alone")
        if not names_read:
            failures.append(f"{identity}: the legacy name did not make the parent read the names")
        if from_file:
            failures.append(f"{identity}: {len(from_file)} bundled faces read from their files, first: {from_file[:3]}")
    for f in failures:
        print("FAIL", f)
    print("FAIL" if failures else "PASS")
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
