"""The upstream merge keeps the fork's name and upstream's real history."""

import subprocess

import pytest

from ci import upstream_sync


@pytest.fixture
def repo(tmp_path, monkeypatch):
    for who in ("AUTHOR", "COMMITTER"):
        monkeypatch.setenv(f"GIT_{who}_NAME", "t")
        monkeypatch.setenv(f"GIT_{who}_EMAIL", "t@example.com")
    git(tmp_path, "init", "-q", "-b", "main")
    commit(tmp_path, {"camoufox.cfg": "name = Camoufox\nfast = no\nsafe = no\n", "logo.bin": b"camoufox\0"})
    git(tmp_path, "branch", "upstream")
    return tmp_path


def git(repo, *args):
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True).stdout.strip()


def commit(repo, files, remove=()):
    for path in remove:
        (repo / path).unlink()
    for path, content in files.items():
        (repo / path).parent.mkdir(parents=True, exist_ok=True)
        (repo / path).write_bytes(content if isinstance(content, bytes) else content.encode())
    git(repo, "add", "-A")
    git(repo, "commit", "-qm", "change")
    return git(repo, "rev-parse", "HEAD")


def upstream_renames(repo):
    git(repo, "checkout", "-q", "upstream")
    sha = commit(
        repo,
        {
            "camoucat.cfg": "name = Camoucat\nfast = yes\nsafe = no\n",
            "logo.bin": b"camoucat\0",
            "packages/camoucat/a": "camoucat",
            "packages/camoufox/a": "camoufox",
        },
        remove=["camoufox.cfg"],
    )
    git(repo, "checkout", "-q", "main")
    return sha


def test_the_rename_is_undone_and_the_change_under_it_is_kept(repo):
    theirs = upstream_renames(repo)
    ours = commit(repo, {"camoufox.cfg": "name = Camoufox\nfast = no\nsafe = no\nfork = yes\n"})

    assert upstream_sync.merge(repo, theirs) == []
    git(repo, "commit", "-qm", "merge")

    assert git(repo, "show", "HEAD:camoufox.cfg").splitlines() == [
        "name = Camoufox", "fast = yes", "safe = no", "fork = yes"
    ]
    assert git(repo, "ls-files").splitlines() == ["camoufox.cfg", "logo.bin"]
    assert (repo / "logo.bin").read_bytes() == b"camoucat\0", "a binary file is not text to rewrite"
    assert git(repo, "log", "-1", "--format=%P").split() == [ours, theirs]


def test_a_merge_base_past_the_rename_is_rewritten_too(repo):
    """The second sync: without the base rewrite, the fork's name conflicts with upstream's edit beside it."""
    upstream_sync.merge(repo, upstream_renames(repo))
    git(repo, "commit", "-qm", "merge")
    git(repo, "checkout", "-q", "upstream")
    theirs = commit(repo, {"camoucat.cfg": "name = Camoucat\nfast = yes\nsafe = yes\n"})
    git(repo, "checkout", "-q", "main")

    assert upstream_sync.merge(repo, theirs) == []
    assert (repo / "camoufox.cfg").read_text() == "name = Camoufox\nfast = yes\nsafe = yes\n"


def test_a_conflict_is_reported_and_left_to_resolve(repo):
    theirs = upstream_renames(repo)
    commit(repo, {"camoufox.cfg": "name = Camoufox\nfast = maybe\nsafe = no\n"})

    assert upstream_sync.merge(repo, theirs) == ["camoufox.cfg"]
    assert "<<<<<<<" in (repo / "camoufox.cfg").read_text()


def test_a_tree_with_a_file_under_both_names_is_refused(repo):
    both = commit(repo, {"camoucat.cfg": "another file"})
    with pytest.raises(SystemExit):
        upstream_sync.rewritten_commit(repo, both)
