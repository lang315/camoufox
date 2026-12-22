#!/usr/bin/env python3
"""Merge an upstream commit into the fork, with upstream's name for the browser rewritten.

Upstream renamed Camoufox to Camoucat in file names, identifiers and prose, and
the fork did not (`fork-keeps-the-camoufox-name` in ci/tribal-rules.yml). A plain
merge conflicts on every renamed line the fork also changed, and brings the new
name in silently everywhere else.

So the three-way merge runs on rewritten copies of the merge base and of
upstream's commit. Both sides are rewritten: once the merge base is past the
rename, rewriting upstream alone would turn every occurrence of the name into a
change. The result is left in the index and the worktree with upstream's real
commit as MERGE_HEAD, so `git commit` records it as the second parent and the
next sync starts from there.

`packages/` is dropped from both copies: it holds upstream's own wrapper
packages, under both names at once, and the fork has none of it
(`fork-keeps-its-launchers`).

A rewrite can turn a sentence about the rename into nonsense ("Camoufox, formerly
Camoufox"), so read the merged prose before committing.

Run, on a clean branch:
    python3 -m ci.upstream_sync <upstream-commit>
"""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Dict, List, Optional, Tuple

from ci._util import REPO_ROOT, die, log

NAMES = (("camoucat", "camoufox"), ("Camoucat", "Camoufox"), ("CamouCat", "CamouFox"), ("CAMOUCAT", "CAMOUFOX"))
LEFT_OUT = "packages/"
REGULAR_FILES = ("100644", "100755")


def rewrite(text: bytes) -> bytes:
    for theirs, ours in NAMES:
        text = text.replace(theirs.encode(), ours.encode())
    return text


def git(repo: Path, *args: str, stdin: Optional[bytes] = None, env: Optional[Dict[str, str]] = None) -> bytes:
    return subprocess.run(
        ["git", "-C", str(repo), *args], input=stdin, env=env, stdout=subprocess.PIPE, check=True
    ).stdout


def rewritten_commit(repo: Path, commit: str, parent: Optional[str] = None) -> str:
    """A commit holding `commit`'s tree with the name rewritten in paths and text files.

    It works on git's objects and never checks the tree out, so neither the end-of-line
    attributes nor a case-insensitive file system can change a byte.
    """
    entries: Dict[bytes, Tuple[str, str]] = {}
    for line in git(repo, "ls-tree", "-r", "-z", commit).split(b"\0")[:-1]:
        meta, path = line.split(b"\t", 1)
        mode, _, sha = meta.decode().split()
        if path.startswith(LEFT_OUT.encode()):
            continue
        if mode in REGULAR_FILES:
            blob = git(repo, "cat-file", "blob", sha)
            text = blob if b"\0" in blob else rewrite(blob)
            if text != blob:
                sha = git(repo, "hash-object", "-w", "--stdin", stdin=text).decode().strip()
        renamed = rewrite(path)
        if renamed in entries:
            die(f"{commit} holds {renamed.decode()} under both names; the rewrite would lose one of them")
        entries[renamed] = (mode, sha)

    index = b"".join(f"{mode} {sha}\t".encode() + path + b"\0" for path, (mode, sha) in entries.items())
    with tempfile.TemporaryDirectory() as tmp:
        env = {**os.environ, "GIT_INDEX_FILE": str(Path(tmp) / "index")}
        git(repo, "update-index", "-z", "--index-info", stdin=index, env=env)
        tree = git(repo, "write-tree", env=env).decode().strip()
    parents = ["-p", parent] if parent else []
    return git(repo, "commit-tree", tree, *parents, "-m", f"{commit} with the fork's name").decode().strip()


def merge(repo: Path, upstream: str) -> List[str]:
    """Start the merge and return the paths left in conflict."""
    if git(repo, "status", "--porcelain", "--untracked-files=no"):
        die("the worktree has uncommitted changes")
    theirs = git(repo, "rev-parse", "--verify", f"{upstream}^{{commit}}").decode().strip()
    base = git(repo, "merge-base", "HEAD", theirs).decode().strip()
    if base == theirs:
        die(f"{upstream} is already merged")

    base_copy = rewritten_commit(repo, base)
    theirs_copy = rewritten_commit(repo, theirs, parent=base_copy)
    log(f"merging {theirs} on the merge base {base}, as {theirs_copy} on {base_copy}")

    # merge-recursive exits 1 for conflicts and higher when it could not merge at all.
    result = subprocess.run(["git", "-C", str(repo), "merge-recursive", base_copy, "--", "HEAD", theirs_copy])
    if result.returncode > 1:
        die(f"git merge-recursive failed with exit code {result.returncode}")

    merge_head = git(repo, "rev-parse", "--path-format=absolute", "--git-path", "MERGE_HEAD").decode().strip()
    Path(merge_head).write_text(theirs + "\n", encoding="utf-8")
    conflicts = git(repo, "diff", "--name-only", "--diff-filter=U", "-z").decode()
    return conflicts.split("\0")[:-1]


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("upstream", help="the upstream commit to merge into the current branch")
    conflicts = merge(REPO_ROOT, parser.parse_args().upstream)
    for path in conflicts:
        log(f"conflict: {path}")
    log(f"{len(conflicts)} path(s) in conflict. Resolve them, read the merged prose, then `git commit`.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
