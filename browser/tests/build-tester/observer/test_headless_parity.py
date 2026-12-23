"""headless_parity against the browser under test: the same page passes, a surface read
headful only fails and is named, a page that does not load or reads nothing is UNMEASURED.
Which side reads more is set by the URL's query, never guessed from the display mode.
"""
import json
import socket
import sys

import harness
import headless_parity as hp

HERE = hp.HERE


def below_the_screen_floor():
    """macOS only: the monitor, as measured, when it is too small for one identity on both
    sides. e2e.yml raises the Windows monitor, so there a small one fails like anywhere else."""
    from camoufox.utils import get_screen_cons

    screen = get_screen_cons(False) if sys.platform == "darwin" else None
    return bool(screen) and hp.below_floor((screen.max_width, screen.max_height))


def check(title, verdict, url_headful, url_headless, settle=hp.SETTLE):
    result, headful, headless = hp.run(url_headful, url_headless, binary=harness.default_binary(), settle=settle)
    print(f"--- {title}")
    print(json.dumps(hp.report(result, headful, headless), indent=2))
    for name, record in (("headful", headful), ("headless", headless)):
        print(name, "rows:", [(r["key"]["site"], sorted(r["surfaces"]), len(r["requests"])) for r in record["rows"]])
    assert result["verdict"] == verdict, (title, result)
    print("PASS:", title)
    return hp.report(result, headful, headless)


def main():
    small = below_the_screen_floor()
    with harness.serve(HERE) as port:
        page = f"http://127.0.0.1:{port}/headless_parity.html"
        if small:
            result = check("a monitor below the screen floor", "UNMEASURED", page, page)
            assert len(result["reasons"]) == 1 and "screen size seeds" in result["reasons"][0], result
            for name in ("the same page in both modes", "canvas read headful only"):
                # ci.run_observer records this line.
                print(f"NOT APPLICABLE: {name}: the monitor is below the launcher's screen floor")
        else:
            result = check("the same page in both modes", "PASS", page, page)
            # The sandboxed frame was read, under one name for both loads.
            assert any(site.startswith("{opaque}") for site, _ in result["surfaces_headful"]), result
            result = check("canvas read headful only", "FAIL", page + "?extra=canvas", page)
            assert result["surfaces_only_headful"] == [("127.0.0.1", "canvas")], result
            assert result["surfaces_only_headless"] == [], result
        result = check("a page that reads nothing", "UNMEASURED", page + "?read=none", page + "?read=none")
        # On a small monitor the monitor is a third reason.
        assert result["reasons"][:2] == ["headful: recorded no surface", "headless: recorded no surface"], result
        assert len(result["reasons"]) == 2 + small, result
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        closed = f"http://127.0.0.1:{s.getsockname()[1]}/"
    result = check("a page that does not load", "UNMEASURED", closed, closed, settle=0)
    assert all("did not load" in r for r in result["reasons"][:2]), result
    assert len(result["reasons"]) == 2 + small, result


main()
