#!/usr/bin/env python3
"""Conformance gate: goapi's launch plans against Python's launch goldens.

ci/golden/launch_golden.py records what Python's launch_options() returns for
each scenario; goapi's TestEmitConformancePlans writes what goapi would launch
for the same input. Every difference, by key, must be listed in
ci/conformance-diffs.yml with the issue that closes it, or the rule in
ci/tribal-rules.yml that makes it deliberate: an unlisted difference fails, and
so does a listed one that no longer occurs.

Linux only, as the goldens are: the host OS sets the chunk size and the
fontconfig Python records.

Run, with the interpreter that has pythonlib installed:
    python -m ci.run_conformance
"""

from __future__ import annotations

import argparse
import json
import sys
import tempfile
from pathlib import Path
from typing import Any, Dict, List, Optional, Set, Tuple

import yaml

from . import results as evidence
from ._util import EVIDENCE_DIR, REPO_ROOT, run

GOLDENS = REPO_ROOT / "ci" / "golden" / "launch"
DIFFS = REPO_ROOT / "ci" / "conformance-diffs.yml"
PLAYWRIGHT_ARGS = {"--headless", "-silent"}


def _by_key(prefix: str, python: Dict[str, Any], goapi: Dict[str, Any]) -> Tuple[Set[str], int]:
    keys = set(python) | set(goapi)
    differ = {f"{prefix}:{k}" for k in keys if k not in python or k not in goapi or python[k] != goapi[k]}
    return differ, len(keys) - len(differ)


def _camoufox_exception(name: str) -> bool:
    from camoufox import exceptions

    cls = getattr(exceptions, name, None)
    return isinstance(cls, type) and issubclass(cls, BaseException) and cls.__module__ == exceptions.__name__


def compare(golden: Dict[str, Any], plan: Dict[str, Any]) -> Tuple[Set[str], int]:
    """The keys on which goapi's plan differs from Python's golden, and how
    many it matches. An input goapi cannot express is its own difference, and
    nothing else of that scenario is compared. An error matches when it is the
    exception Python raised."""
    if plan.get("unmapped"):
        return set(plan["unmapped"]), 0
    if ("error" in golden) != bool(plan.get("error")):
        return {"error"}, 0
    if "error" in golden:
        # Only camoufox.exceptions' classes are named exceptions a caller can tell apart; a
        # builtin such as ValueError has no goapi counterpart, so both sides failing is the check.
        # goapi's types refuse some calls at compile time, so they carry no Python type either.
        if _camoufox_exception(golden["error"]["type"]) and plan.get("error_type", "") not in (
                "refused", golden["error"]["type"]):
            return {"error:type"}, 0
        return set(), 1
    result = golden["result"]
    options = result["options"]
    differ: Set[str] = set()
    same = 0
    for prefix, python, goapi in (
        ("config", json.loads(result["config_blob_js"]), plan.get("config") or {}),
        ("pref", options.get("firefox_user_prefs") or {}, plan.get("prefs") or {}),
        ("env", result["env"], plan.get("env") or {}),
    ):
        d, s = _by_key(prefix, python, goapi)
        differ |= d
        same += s
    for key, python, goapi in (
        # Playwright passes its own --headless and -silent; goapi, which starts
        # the browser itself, lists them with the caller's arguments.
        ("args", options.get("args") or [], [a for a in plan.get("args") or [] if a not in PLAYWRIGHT_ARGS]),
        # Only leak warnings: Python's others are Playwright's minimum build, which
        # goapi does not drive, a bundled addon the build lacks (#589), and the
        # dropped audio:seed, which a scenario's config cannot hand goapi (no field).
        ("warnings", sum(w["category"] == "LeakWarning" for w in golden["warnings"]), plan.get("warnings", 0)),
        ("fontconfig", result.get("fontconfig"), plan.get("fontconfig")),
    ):
        if python == goapi:
            same += 1
        else:
            differ.add(key)
    return differ, same


def check(found: Dict[str, Set[str]], compared: Set[str],
          listed: List[Dict[str, Any]]) -> Tuple[List[str], List[str]]:
    """Unlisted differences ("scenario: key") and stale or malformed entries.

    An entry that names scenarios covers those, and each must still differ. One
    that names none covers every compared scenario, and must still differ in
    each: once some match, it has to name the rest. An entry names the issue
    that closes the difference, or the tribal rule that keeps it."""
    problems: List[str] = []
    for i, entry in enumerate(listed):
        if not isinstance(entry.get("key"), str) or not (
                isinstance(entry.get("issue"), int) or isinstance(entry.get("rule"), str)):
            problems.append(f"entry {i}: needs a key and an issue number or a rule: {entry}")
        unknown = set(entry.get("scenarios") or []) - set(found)
        if unknown:
            problems.append(f"entry {entry.get('key')}: no such scenario {sorted(unknown)}")
    unlisted = []
    for name, keys in sorted(found.items()):
        for key in sorted(keys):
            if not any(e.get("key") == key and (not e.get("scenarios") or name in e["scenarios"]) for e in listed):
                unlisted.append(f"{name}: {key}")
    for entry in listed:
        covered = entry.get("scenarios") or sorted(compared)
        gone = [s for s in covered if s in found and entry.get("key") not in found[s]]
        if gone:
            owner = f"#{entry['issue']}" if "issue" in entry else f"rule {entry.get('rule')}"
            problems.append(f"stale: {entry['key']} ({owner}) no longer differs in {gone}")
    return unlisted, problems


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--evidence-dir", type=Path, default=EVIDENCE_DIR)
    args = parser.parse_args(argv)

    result = evidence.GateResult(gate="conformance")
    if sys.platform != "linux":
        result.note("the launch goldens are recorded on Linux; run this gate there")
        result.finish(evidence.ERROR).save(args.evidence_dir)
        return 1
    record = run([sys.executable, str(GOLDENS.parent / "launch_golden.py")], cwd=REPO_ROOT, timeout=900)
    if not record.ok:
        print(record.stdout + record.stderr, flush=True)
        result.note("launch_golden.py failed; there are no goldens to compare")
        result.finish(evidence.ERROR).save(args.evidence_dir)
        return 1

    host = json.loads((GOLDENS / "host.json").read_text(encoding="utf-8"))
    with tempfile.TemporaryDirectory(prefix="camoufox-conformance-") as scratch:
        plans = Path(scratch) / "plans"
        plans.mkdir()
        home = Path(scratch) / "home"
        proc = run(
            ["go", "test", "-count=1", "-run", "^TestEmitConformancePlans$", "."],
            cwd=REPO_ROOT / "goapi", timeout=600,
            env={"CAMOUFOX_CONFORMANCE_GOLDENS": str(GOLDENS), "CAMOUFOX_CONFORMANCE_OUT": str(plans),
                 "HOME": str(home), "XDG_CACHE_HOME": str(home / ".cache"),
                 "CAMOUFOX_NO_GENERIC_PREFS": "", "WINDIR": ""},
        )
        print(proc.stdout + proc.stderr, flush=True)
        found: Dict[str, Set[str]] = {}
        compared: Set[str] = set()
        for name in host["scenarios"]:
            plan_file = plans / f"{name}.json"
            if not plan_file.exists():
                result.note(f"goapi wrote no plan for {name}; the emitter did not run")
                result.finish(evidence.ERROR).save(args.evidence_dir)
                return 1
            golden = json.loads((GOLDENS / f"scenario-{name}.json").read_text(encoding="utf-8"))
            plan = json.loads(plan_file.read_text(encoding="utf-8"))
            found[name], same = compare(golden, plan)
            if not plan.get("unmapped") and "error" not in golden and not plan.get("error"):
                compared.add(name)
            result.metrics[name] = {"matched": same, "differ": sorted(found[name])}

    listed = yaml.safe_load(DIFFS.read_text(encoding="utf-8")) or []
    unlisted, problems = check(found, compared, listed)
    for line in unlisted:
        result.note(f"unlisted difference: {line}")
    for line in problems:
        result.note(line)
    matched = sum(result.metrics[name]["matched"] for name in compared)
    result.note(f"{len(compared)} of {len(found)} scenarios compared, {matched} keys matched; "
                f"{len(unlisted)} unlisted differences, {len(problems)} problems in {DIFFS.name}")
    result.record("every difference is listed", evidence.FAIL if unlisted else evidence.PASS)
    result.record(f"{DIFFS.name} is current", evidence.FAIL if problems else evidence.PASS)
    status = evidence.FAIL if unlisted or problems or not matched else evidence.PASS
    result.finish(status).save(args.evidence_dir)
    return 0 if status == evidence.PASS else 1


if __name__ == "__main__":
    sys.exit(main())
