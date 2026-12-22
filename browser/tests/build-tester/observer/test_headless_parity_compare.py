"""The headless/headful comparison (headless_parity.compare), without a browser."""
import contextlib
import io
import os
import tempfile
from pathlib import Path

import headless_parity as hp


def side(surfaces=(("127.0.0.1", "screen"),), hosts=("127.0.0.1",), reason=None, config=None, env=None, prefs=None):
    return {
        "reason": reason,
        "surfaces": set(surfaces),
        "hosts": set(hosts),
        "launch": {"config": config or {}, "env": env or {}, "prefs": prefs or {}},
    }


def test_equal_sets_pass():
    assert hp.compare(side(), side())["verdict"] == "PASS"


def test_surface_seen_in_one_mode_only_fails_and_is_named():
    both = ("127.0.0.1", "screen")
    extra = ("127.0.0.1", "canvas")
    r = hp.compare(side(surfaces=[both, extra]), side(surfaces=[both]))
    assert r["verdict"] == "FAIL"
    assert r["surfaces_only_headful"] == [extra] and r["surfaces_only_headless"] == []
    r = hp.compare(side(surfaces=[both]), side(surfaces=[both, extra]))
    assert r["verdict"] == "FAIL"
    assert r["surfaces_only_headless"] == [extra]


def test_a_host_on_one_side_only_is_reported_and_passes():
    r = hp.compare(side(hosts=["a.test", "b.test"]), side(hosts=["a.test"]))
    assert r["verdict"] == "PASS"
    assert r["hosts_only_headful"] == ["b.test"] and r["hosts_only_headless"] == []


def test_a_side_that_did_not_load_is_unmeasured():
    for headful, headless in ((side(reason="did not load: Error"), side()), (side(), side(reason="did not load: Error"))):
        r = hp.compare(headful, headless)
        assert r["verdict"] == "UNMEASURED", r
        assert "did not load" in " ".join(r["reasons"])


def test_a_side_that_recorded_no_surface_is_unmeasured():
    r = hp.compare(side(), side(surfaces=[]))
    assert r["verdict"] == "UNMEASURED"
    assert r["reasons"] == ["headless: recorded no surface"]
    assert hp.compare(side(surfaces=[]), side(surfaces=[]))["verdict"] == "UNMEASURED"


def test_display_differences_are_the_launchers_own_and_are_listed():
    headful = dict(side(config={"window.outerWidth": 1000, "window.screenX": 3},
                        env={"DISPLAY": ":99", "GDK_BACKEND": "x11"}), monitor=(1920, 1080))
    headless = side(config={"window.outerWidth": 1280, "window.screenX": 0})
    r = hp.compare(headful, headless)
    assert r["verdict"] == "PASS", r
    assert r["launcher_differences"] == [
        "config:window.outerWidth", "config:window.screenX", "env:DISPLAY", "env:GDK_BACKEND",
    ]


def test_any_other_difference_is_unmeasured_and_named():
    for kind, key in (("config", "webGl:renderer"), ("config", "canvas:seed"), ("config", "fonts"),
                      ("config", "window.history.length"), ("env", "HOME"), ("prefs", "webgl.force-enabled")):
        r = hp.compare(side(**{kind: {key: 1}}), side())
        assert r["verdict"] == "UNMEASURED", (kind, key, r)
        assert r["unexplained_differences"] == [f"{kind}:{key}"]


def test_a_screen_that_differs_is_another_identity_on_any_monitor():
    for key in ("screen.width", "screen.height", "screen.availHeight"):
        headful = dict(side(config={key: 1024}), monitor=(1920, 1080))
        r = hp.compare(headful, side(config={key: 1920}))
        assert r["verdict"] == "UNMEASURED", (key, r)
        assert r["unexplained_differences"] == [f"config:{key}"] and r["launcher_differences"] == []


def test_a_window_may_differ_only_beside_a_real_monitor():
    # A virtual display fits nothing to a monitor, so there a window difference is not the launcher's.
    r = hp.compare(side(config={"window.outerWidth": 1024}, env={"DISPLAY": ":99"}),
                   side(config={"window.outerWidth": 1920}))
    assert r["verdict"] == "UNMEASURED", r
    assert r["unexplained_differences"] == ["config:window.outerWidth"]
    assert r["launcher_differences"] == ["env:DISPLAY"]


@contextlib.contextmanager
def on_host(name):
    real = hp.host_os
    hp.host_os = lambda: name
    try:
        yield
    finally:
        hp.host_os = real


def small_screen_sides(monitor, headful_config):
    headful = dict(side(config={"screen.width": 1024, **headful_config}), monitor=monitor)
    return headful, side(config={"screen.width": 1366, "cpu:manufacturer": "a", "webGl:renderer": "a"})


def test_a_monitor_below_the_screen_floor_is_named_with_every_other_difference():
    other = {"cpu:manufacturer": "b", "webGl:renderer": "b"}
    with on_host("windows"):
        r = hp.compare(*small_screen_sides((1024, 768), other))
        assert r["verdict"] == "UNMEASURED", r
        assert len(r["reasons"]) == 1, r
        for part in ("1024x768", "1366x768", "screen size seeds",
                     "config:cpu:manufacturer, config:screen.width, config:webGl:renderer"):
            assert part in r["reasons"][0], (part, r["reasons"])
        # Not the monitor's doing: a large monitor, or a screen that is the same.
        large = hp.compare(*small_screen_sides((1920, 1080), other))
        same = hp.compare(dict(side(config={"canvas:seed": 1}), monitor=(1024, 768)), side())
        for r in (large, same):
            assert r["verdict"] == "UNMEASURED" and "screen size seeds" not in " ".join(r["reasons"]), r


def test_a_mac_has_its_own_screen_floor():
    headful, headless = small_screen_sides((1280, 800), {})
    with on_host("windows"):
        assert "1366x768" in hp.compare(headful, headless)["reasons"][0]
    with on_host("macos"):
        reason = hp.compare(headful, headless)["reasons"][0]
        assert "screen size seeds" not in reason, reason
        reason = hp.compare(dict(headful, monitor=(1024, 768)), headless)["reasons"][0]
        assert "1280x800" in reason, reason


def row(site, *ids):
    return {"key": {"site": site, "userContextId": 0}, "surfaces": {str(i): 1 for i in ids},
            "requests": [{"host": site}]}


def test_an_opaque_frames_site_is_the_same_on_every_load():
    # A sandboxed or data: frame's site is its null principal's path, a uuid new on every load.
    first, _ = hp.sets_of([row("{0f0c6f3a-0000-4000-8000-000000000001}?http://a.test", 5),
                           row("{0f0c6f3a-0000-4000-8000-000000000002}", 4)], {})
    second, _ = hp.sets_of([row("{9d1e2b4c-0000-4000-8000-000000000003}?http://a.test", 5),
                            row("{9d1e2b4c-0000-4000-8000-000000000004}", 4)], {})
    assert first == second == {("{opaque}?http://a.test", "screen"), ("{opaque}", "navigator")}, (first, second)


def readings(*sites_seen):
    """settled() on a fake clock, the observer showing sites_seen[i] at its i-th reading."""
    now, taken = [0.0], []

    def read():
        sites = sites_seen[min(len(taken), len(sites_seen) - 1)]
        taken.append(now[0])
        return [row(site, 5) for site in sites], {}

    rows, _, stable = hp.settled(read, 8, sleep=lambda s: now.__setitem__(0, now[0] + s), clock=lambda: now[0])
    return [r["key"]["site"] for r in rows], stable, taken


def test_the_observer_is_read_until_two_readings_agree():
    assert readings(["a"], ["a"]) == (["a"], True, [8, 10])
    assert readings(["a"], ["a", "b"], ["a", "b"]) == (["a", "b"], True, [8, 10, 12])


def test_an_observer_still_changing_at_the_deadline_is_not_settled():
    sites, stable, taken = readings(*[[str(i)] for i in range(100)])
    assert not stable
    assert taken[-1] == 8 + hp.DEADLINE, taken


def test_exit_codes():
    assert hp.EXIT == {"PASS": 0, "FAIL": 1, "UNMEASURED": 3}


def test_each_side_launches_from_the_identity_as_drawn():
    # A launch writes into the fingerprint it is given, and the launcher salts its draws
    # with that dict: a shared one gives the second side other media devices and GPU.
    seen = []

    def launch(url, headless, fingerprint, *args, **kwargs):
        seen.append(dict(fingerprint["screen"]))
        fingerprint["screen"]["width"] = 1
        return side()

    real = hp.draw_identity, hp.measure
    hp.draw_identity, hp.measure = lambda: {"screen": {"width": 1920}}, launch
    try:
        hp.run("a", "b")
    finally:
        hp.draw_identity, hp.measure = real
    assert seen == [{"width": 1920}, {"width": 1920}], seen


def test_an_add_ons_own_reads_are_left_out_and_a_web_host_that_looks_alike_is_not():
    # An extension page's origin is drawn per profile; the browser says which hosts are add-ons.
    uuid = "44cb01cd-6d5f-4bc4-9be1-a0fd0c47b041"
    surfaces, hosts = hp.sets_of([row("a.test", 5), row(uuid, 4)], {uuid: "addon@test"})
    assert surfaces == {("a.test", "screen")}
    assert hosts == {"a.test", uuid}
    surfaces, _ = hp.sets_of([row("a.test", 5), row(uuid, 4)], {})
    assert (uuid, "navigator") in surfaces


def refused(argv, ci=""):
    def launched(*args, **kwargs):
        raise AssertionError(f"a refused command line reached a launch: {argv}")

    before, real_run = os.environ.get("CI"), hp.run
    hp.run = launched
    os.environ["CI"] = ci
    err = io.StringIO()
    try:
        with contextlib.redirect_stderr(err):
            hp.main(argv)
    except SystemExit as e:
        assert e.code == 2, e.code
        return err.getvalue()
    finally:
        hp.run = real_run
        if before is None:
            del os.environ["CI"]
        else:
            os.environ["CI"] = before
    raise AssertionError(f"not refused: {argv}")


def test_a_live_url_needs_a_file_outside_the_repository_and_never_runs_in_ci():
    outside = os.path.abspath(os.path.join(hp.REPO, "..", "parity.json"))
    assert "does not run in CI" in refused(["--live", "https://example.test/", "--out", outside], ci="true")
    assert "--out" in refused(["--live", "https://example.test/"])
    assert "--out" in refused(["--live", "https://example.test/", "--out", str(hp.HERE / "parity.json")])


def test_live_standard_output_holds_the_verdict_and_counts_only():
    record = dict(side(surfaces=[("secret.test", "screen")], hosts=["secret.test"]), addons={})
    real_run, before = hp.run, os.environ.get("CI")
    hp.run = lambda *args, **kwargs: (hp.compare(record, record), record, record)
    os.environ["CI"] = ""
    out = io.StringIO()
    try:
        with tempfile.TemporaryDirectory() as tmp, contextlib.redirect_stdout(out):
            code = hp.main(["--live", "https://secret.test/?q=1", "--out", os.path.join(tmp, "p.json")])
            written = Path(tmp, "p.json").read_text()
    finally:
        hp.run = real_run
        if before is None:
            del os.environ["CI"]
        else:
            os.environ["CI"] = before
    assert code == 0
    assert out.getvalue().startswith('PASS {"reasons": 0, ') and out.getvalue().count("\n") == 1, out.getvalue()
    assert "secret" not in out.getvalue() and "secret.test" in written


def test_an_out_file_that_cannot_be_written_is_refused_before_any_load():
    with tempfile.TemporaryDirectory() as tmp:
        missing = os.path.join(tmp, "nowhere", "p.json")
        assert "cannot write --out" in refused(["--live", "https://example.test/", "--out", missing])


if __name__ == "__main__":
    for name, test in list(globals().items()):
        if name.startswith("test_"):
            test()
            print("PASS:", name)
