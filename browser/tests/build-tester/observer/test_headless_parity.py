"""headless_parity against the browser under test: the same page passes, a surface read
headful only fails and is named, a page that does not load or reads nothing is UNMEASURED.
Which side reads more is set by the URL's query, never guessed from the display mode.
"""
import json
import socket

import harness
import headless_parity as hp

HERE = hp.HERE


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
