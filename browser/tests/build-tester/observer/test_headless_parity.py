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
    from camoufox.fingerprints import MODERN_SCREEN_FLOOR
    from camoufox.utils import get_screen_cons

    screen = get_screen_cons(False) if sys.platform == "darwin" else None
    return screen and (screen.max_width < MODERN_SCREEN_FLOOR[0] or screen.max_height < MODERN_SCREEN_FLOOR[1])


def check(title, verdict, url_headful, url_headless, settle=hp.SETTLE):
    result, headful, headless = hp.run(url_headful, url_headless, binary=harness.default_binary(), settle=settle)
    print(f"--- {title}")
    print(json.dumps(hp.report(result, headful, headless), indent=2))
    for name, record in (("headful", headful), ("headless", headless)):
        print(name, "rows:", [(r["key"]["site"], sorted(r["surfaces"]), len(r["requests"])) for r in record["rows"]])
    assert result["verdict"] == verdict, (title, result)
    print("PASS:", title)
    return result


def main():
    with harness.serve(HERE) as port:
        page = f"http://127.0.0.1:{port}/headless_parity.html"
        if below_the_screen_floor():
            result = check("a monitor below the screen floor", "UNMEASURED", page, page)
            assert len(result["reasons"]) == 1 and "screen size seeds" in result["reasons"][0], result
            print("No comparison is possible on this monitor: the other scenarios were not run.")
            return
        check("the same page in both modes", "PASS", page, page)
        result = check("canvas read headful only", "FAIL", page + "?extra=canvas", page)
        assert result["surfaces_only_headful"] == [("127.0.0.1", "canvas")], result
        assert result["surfaces_only_headless"] == [], result
        result = check("a page that reads nothing", "UNMEASURED", page + "?read=none", page + "?read=none")
        assert result["reasons"] == ["headful: recorded no surface", "headless: recorded no surface"], result
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        closed = f"http://127.0.0.1:{s.getsockname()[1]}/"
    result = check("a page that does not load", "UNMEASURED", closed, closed, settle=0)
    assert all("did not load" in r for r in result["reasons"]) and len(result["reasons"]) == 2, result


main()
