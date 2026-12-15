"""ci/run_conformance.py's comparison and its list of known differences (#579)."""

import json

import yaml

from ci._util import REPO_ROOT
from ci.run_conformance import DIFFS, check, compare

TRIBAL = REPO_ROOT / "ci" / "tribal-rules.yml"


def golden(config=None, prefs=None, env=None, args=None, warnings=0):
    return {"warnings": [{"category": "LeakWarning"}] * warnings, "result": {
        "config_blob_js": json.dumps(config or {}),
        "options": {"firefox_user_prefs": prefs or {}, "args": args or []},
        "env": env or {},
    }}


def test_an_equal_plan_matches_every_key():
    g = golden(config={"screen.width": 1920}, prefs={"a": 1}, env={"HOME": "<HOME>"})
    plan = {"config": {"screen.width": 1920.0}, "prefs": {"a": 1}, "env": {"HOME": "<HOME>"}, "warnings": 0}
    assert compare(g, plan) == (set(), 6)  # 3 keys, args, the warning count and fontconfig


def test_a_changed_missing_or_extra_key_differs():
    g = golden(config={"screen.width": 1920, "fonts": ["Arial"]}, prefs={"a": 1})
    plan = {"config": {"screen.width": 1280, "extra": True}, "prefs": {"a": 1}, "warnings": 0}
    differ, same = compare(g, plan)
    assert differ == {"config:screen.width", "config:fonts", "config:extra"}
    assert same == 4


def test_the_arguments_playwright_adds_are_not_a_difference():
    assert compare(golden(args=["--foo"]), {"args": ["--headless", "-silent", "--foo"], "warnings": 0})[0] == set()
    assert compare(golden(args=["--foo"]), {"args": ["-silent"], "warnings": 0})[0] == {"args"}


def test_only_leak_warnings_are_counted():
    g = golden(warnings=1)
    g["warnings"].append({"category": "UserWarning"})
    assert compare(g, {"warnings": 1})[0] == set()
    assert compare(g, {"warnings": 2})[0] == {"warnings"}


def test_the_runtime_fontconfig_is_compared():
    g = golden()
    g["result"]["fontconfig"] = {"path": "<CACHE>/fontconfig/fonts-<HASH>.conf", "content": "<dir>a</dir>"}
    plan = {"warnings": 0, "fontconfig": {"path": "<CACHE>/fontconfig/fonts-<HASH>.conf", "content": "<dir>b</dir>"}}
    assert compare(g, plan)[0] == {"fontconfig"}
    plan["fontconfig"]["content"] = "<dir>a</dir>"
    assert compare(g, plan)[0] == set()


def test_an_unexpressible_input_is_compared_no_further():
    assert compare(golden(config={"a": 1}), {"unmapped": ["kwarg:locale"]}) == ({"kwarg:locale"}, 0)


def test_an_error_on_one_side_only_differs():
    assert compare({"error": {"type": "InvalidOS"}}, {"config": {}}) == ({"error"}, 0)
    assert compare(golden(), {"error": "camoufox: no"}) == ({"error"}, 0)
    assert compare({"error": {"type": "InvalidOS"}}, {"error": "camoufox: bad OS", "error_type": "InvalidOS"}) == (set(), 1)


def test_an_error_of_another_type_differs():
    python = {"error": {"type": "InvalidOS"}}
    assert compare(python, {"error": "camoufox: no", "error_type": "InvalidIP"}) == ({"error:type"}, 0)
    assert compare(python, {"error": "camoufox: no"}) == ({"error:type"}, 0)


def test_a_builtin_exception_is_not_compared_by_type():
    # ValueError is no class of camoufox.exceptions: a caller cannot tell it apart by type either.
    python = {"error": {"type": "ValueError"}}
    assert compare(python, {"error": "camoufox: no"}) == (set(), 1)
    assert compare(python, {"error": "camoufox: no", "error_type": "InvalidIP"}) == (set(), 1)


def test_a_call_goapis_types_refuse_matches_any_error_type():
    assert compare({"error": {"type": "InvalidOS"}}, {"error": "goapi's types refuse os", "error_type": "refused"}) == (set(), 1)


def test_an_unlisted_difference_is_reported():
    unlisted, problems = check({"a": {"config:x"}, "b": set()}, {"a", "b"}, [])
    assert unlisted == ["a: config:x"] and problems == []


def test_an_entry_covers_only_its_scenarios():
    listed = [{"key": "config:x", "issue": 1, "scenarios": ["a"]}]
    assert check({"a": {"config:x"}, "b": {"config:x"}}, {"a", "b"}, listed) == (["b: config:x"], [])


def test_an_entry_that_no_longer_differs_is_stale():
    listed = [{"key": "config:x", "issue": 1, "scenarios": ["a", "b"]}, {"key": "config:y", "issue": 2}]
    unlisted, problems = check({"a": {"config:x", "config:y"}, "b": set(), "c": set()}, {"a", "b", "c"}, listed)
    assert unlisted == []
    assert problems == ["stale: config:x (#1) no longer differs in ['b']",
                        "stale: config:y (#2) no longer differs in ['b', 'c']"]


def test_an_entry_without_scenarios_covers_only_the_compared_ones():
    # u could not be compared (an input goapi lacks), so it neither needs nor breaks the entry.
    assert check({"a": {"config:y"}, "u": {"kwarg:locale"}}, {"a"},
                 [{"key": "config:y", "issue": 2}, {"key": "kwarg:locale", "issue": 3, "scenarios": ["u"]}]) == ([], [])


def test_an_entry_needs_an_issue_and_a_real_scenario():
    _, problems = check({"a": {"config:x"}}, {"a"}, [{"key": "config:x", "scenarios": ["a", "zz"]}])
    assert problems[0].startswith("entry 0: needs a key and an issue number or a rule")
    assert problems[1] == "entry config:x: no such scenario ['zz']"


def test_an_entry_may_name_a_rule_instead_of_an_issue():
    listed = [{"key": "special:x", "rule": "some-rule", "scenarios": ["a"]}]
    assert check({"a": {"special:x"}}, {"a"}, listed) == ([], [])
    _, problems = check({"a": set()}, {"a"}, listed)
    assert problems == ["stale: special:x (rule some-rule) no longer differs in ['a']"]


def test_every_listed_difference_names_its_issue_or_rule():
    rules = {r["id"] for r in yaml.safe_load(TRIBAL.read_text(encoding="utf-8"))["rules"]}
    for entry in yaml.safe_load(DIFFS.read_text(encoding="utf-8")):
        assert set(entry) <= {"key", "issue", "rule", "scenarios"}, entry
        assert ("issue" in entry) != ("rule" in entry), f"name an issue or a rule, not both: {entry}"
        if "issue" in entry:
            assert isinstance(entry["issue"], int) and entry["issue"] > 0, entry
        else:
            assert entry["rule"] in rules, f"no tribal rule {entry['rule']!r}: {entry}"
