"""The digest of the built browser, checked by every job that downloads it (#712).

    python3 ci/dist_digest.py record    # where camoufox-dist.tar.zst was packed
    python3 ci/dist_digest.py check     # right after download-artifact

actions/download-artifact@v4 can report success for a download that stopped half
way (docs/bug-fixes.md, #712), so the digest travels inside the artifact and is
checked here. Nothing is downloaded again: ci/tribal-rules.yml.
"""

import hashlib
import sys
from pathlib import Path

DIST = Path("camoufox-dist.tar.zst")
SIDECAR = Path(f"{DIST}.sha256")


def measure() -> tuple[str, int]:
    if not DIST.exists():
        return "none", 0
    with DIST.open("rb") as blob:
        return hashlib.file_digest(blob, "sha256").hexdigest(), DIST.stat().st_size


def main(command: str) -> int:
    digest, size = measure()
    if command == "record":
        SIDECAR.write_text(digest + "\n", encoding="utf-8")
        print(f"{DIST}: {size} bytes, sha256 {digest}")
        return 0
    recorded = SIDECAR.read_text(encoding="utf-8").strip() if SIDECAR.exists() else "none"
    if digest != recorded:
        print(f"::error::{DIST} is not what the build packed: got {size} bytes, sha256 {digest}, "
              f"recorded sha256 {recorded}. The download was incomplete or altered.")
        return 1
    print(f"{DIST}: {size} bytes, sha256 {digest}, as recorded")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
