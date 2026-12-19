"""Install apt packages on a CI runner, failing fast and loudly (#275).

    python3 ci/apt_install.py PACKAGE...
    python3 ci/apt_install.py --drop-third-party

It reads Ubuntu's sources alone. The hosted image lists third-party ones too,
and a 403 from packages.microsoft.com failed jobs that install nothing from it
(#712).

An apt command that gets no answer from the runner's mirror waits for as long
as the job lets it: `apt-get update -qq` once printed nothing for the hour the
job had. Each command here is bounded, and the one that ran out of time is
named. It is not retried: a stall is an environmental fault to see, not to hide.
"""

import os
import subprocess
import sys
from pathlib import Path

# Over 899 healthy runs the slowest step took 165 s; docs/bug-fixes.md (#275)
# has the distribution this was set from.
LIMIT = int(os.environ.get("APT_TIMEOUT", "600"))
# Where the hosted Ubuntu 24.04 image keeps Ubuntu's own sources.
SOURCES = os.environ.get("APT_SOURCES", "/etc/apt/sources.list.d/ubuntu.sources")


def apt(*args: str) -> int:
    only = ["-o", f"Dir::Etc::SourceList={SOURCES}", "-o", "Dir::Etc::SourceParts=/dev/null"]
    try:
        return subprocess.run(["sudo", "apt-get", *args, *only], timeout=LIMIT).returncode
    except subprocess.TimeoutExpired:
        print(f"::error::apt-get {args[0]} did not finish in {LIMIT}s", flush=True)
        return 124


def main(packages: list[str]) -> int:
    # apt reads a missing list as an empty one and reports success.
    if not Path(SOURCES).is_file():
        print(f"::error::{SOURCES} is missing: this image lists Ubuntu's sources elsewhere")
        return 1
    if packages == ["--drop-third-party"]:
        # For a tool that runs its own apt-get update and takes no apt options
        # (`playwright install --with-deps`, `llvm.sh`): it then finds Ubuntu's
        # sources alone, plus whatever it adds itself (#716). The runner is not reused.
        others = [str(f) for f in Path(SOURCES).parent.iterdir() if f != Path(SOURCES)]
        return subprocess.run(["sudo", "rm", "-f", *others]).returncode
    for args in (["update"], ["install", "-y", "--no-install-recommends", *packages]):
        code = apt(*args)
        if code:
            return code
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
