"""
A driven key held down repeats as the claimed OS repeats it.

The OS repeats the last key pressed while it is held. People's recordings on
stock 159.0 (private) and the defaults:
- Windows repeats after 500 ms, then every 31.25 ms (two ticks), and repeats
  Shift too: a person's Shift held a second sends about twenty repeat keydowns.
- macOS repeats after 500 ms, then every 83.3 ms, and never repeats a modifier.
- GNOME repeats after 500 ms, then every 30 ms (its schema defaults), and the
  XKB keymap does not repeat a modifier.
Pressing another key moves the repeat to that key. A driven key held down
sent one keydown however long it was held.

A key pressed and released at once never repeats, however long the page takes
to handle its keydown: the OS counts the delay from the press, and the release
comes before it. Juggler counted it from the command, so a keydown handler busy
for 700 ms got a repeat before the client could send the keyup (#510).

A key held on such a page repeats when the OS would have made the repeat: the
OS stamps it 500 ms after the press while the page is still busy, and the page
reads it once it is free. Juggler's timer can only fire after the keydown
returns, so each repeat it makes is stamped from its key's keydown, not from
the timer (#510).

Firefox skips a repeat the OS sent while the page was still handling the last
(BrowserChild::SkipRepeatedKeyEvent, which drops a repeat keydown stamped
before the last repeat was handled), so a busy page gets repeats on the OS's
schedule, fewer of them: stock 159.0 on Linux, its keydown handler busy for
100 ms, got one every 120 ms with the X server repeating every 40. A page busy
after a keydown, past the release, reads the first repeat the OS queued and
none of the rest. Juggler dispatches in the content process, which that skip
never sees, so it skips the same way: it sends the next repeat once the page
has read the last, at the next time the OS would make one.

The guard holds a letter, then Shift, then a letter and another over it, then
presses a letter whose keydown keeps the page busy and holds another, then
holds a letter whose keydown is busy for 100 ms each time, under each
identity, and checks the repeat keydowns, their delay and interval, and the
text the repeats type. Another letter's keydown queues 1.5 s of work, so the
page is busy for the whole hold.

Juggler counts a hold from the keydown's return to the keyup's arrival: the
client's hold plus a hop each way. On a hosted Windows runner the Linux
identity's `f` read 21 repeats in eight launches and 22 in one, where 20 fit
1100 ms (#518). So the most repeats a hold may read are those of the time from
sending the press to sending the release, which carries the press's round trip.

The parent's main thread stalls once soon after a fresh profile loads its first
page, 1.7 to 2.3 s on a hosted Windows runner, as stock Firefox does (#518,
#519). A key held through it reads one repeat: Juggler's repeat timer cannot
fire, and the release comes next. The guard holds its keys once the parent's
round trips have stayed quick for 2 s, and measures the repeats, not the runner.

    python browser/tests/playwright/patches/driven-key-repeat.py
"""

import statistics
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import drawable, hidden_display, resolve_binary  # noqa: E402

BUSY = 100
PAGE = """<!doctype html><html><body><input id="field"><script>
  const seen = [];
  for (const type of ['keydown', 'keyup'])
    addEventListener(type, (e) => {
      // Its stamp, when the page got it, and when the page was done with it.
      const read = [type, e.key, e.repeat, e.timeStamp, performance.now()];
      seen.push(read);
      if (type === 'keydown' && !e.repeat && 'de'.includes(e.key))
        for (const end = performance.now() + 700; performance.now() < end;);
      if (type === 'keydown' && !e.repeat && e.key === 'f')
        setTimeout(() => { for (const end = performance.now() + 1500; performance.now() < end;); });
      if (type === 'keydown' && e.key === 'g')
        for (const end = performance.now() + BUSY; performance.now() < end;);
      read.push(performance.now());
      document.body.dataset.seen = JSON.stringify(seen);
    }, true);
</script></body></html>""".replace("BUSY;", f"{BUSY};")
# Delay and interval in ms, and whether a modifier repeats.
REPEAT = {"windows": (500, 31.25, True), "macos": (500, 1000 / 12, False), "linux": (500, 30, False)}
HOLD = 1100
# Long enough for several gaps of the busy key at macOS's interval.
LONG_HOLD = 2200
# How far a busy page's gaps may sit from a whole number of intervals: each
# repeat is stamped when the OS would have made it.
SLOT_SLACK = 5


def hold(page, key, ms):
    """Hold `key` `ms`; returns the time from sending the press to sending the release."""
    sent = time.perf_counter()
    page.keyboard.down(key)
    page.wait_for_timeout(ms)
    span = (time.perf_counter() - sent) * 1000
    page.keyboard.up(key)
    return span


def settle(page):
    """Wait out the parent's startup stall: until its round trips stay under 100 ms for 2 s."""
    start = quiet = time.perf_counter()
    while time.perf_counter() - quiet < 2:
        sent = time.perf_counter()
        page.context.cookies()
        if time.perf_counter() - sent > 0.1:
            quiet = time.perf_counter()
        if time.perf_counter() - start > 20:
            raise SystemExit("the parent did not stay responsive for 2 s within 20 s")


def probe(binary, os_name):
    from camoufox.sync_api import Camoufox

    prefs = {"privacy.reduceTimerPrecision": False}
    with Camoufox(executable_path=str(binary), headless=False, os=os_name, firefox_user_prefs=prefs,
                  i_know_what_im_doing=True) as browser:
        page = browser.new_page()
        page.set_content(PAGE)
        page.click("#field")
        settle(page)
        spans = {"a": hold(page, "a", HOLD)}
        page.keyboard.down("Shift")
        page.wait_for_timeout(HOLD)
        page.keyboard.up("Shift")
        page.keyboard.down("b")
        page.wait_for_timeout(700)
        page.keyboard.down("c")
        page.wait_for_timeout(700)
        page.keyboard.up("b")
        page.keyboard.up("c")
        page.keyboard.press("d")
        page.wait_for_timeout(100)
        page.keyboard.down("e")
        page.wait_for_timeout(HOLD)
        page.keyboard.up("e")
        spans["f"] = hold(page, "f", HOLD)
        page.wait_for_timeout(1500)
        hold(page, "g", LONG_HOLD)
        return page.evaluate("() => JSON.parse(document.body.dataset.seen || '[]')"), page.input_value("#field"), spans


def held(seen, key):
    downs = [t for type, k, _, t, *_ in seen if type == "keydown" and k == key]
    return downs[0], downs[1:]


def slots(seen, key, interval):
    """The OS's repeat slots of a hold of `key`, from its first repeat to an interval before its
    keyup: (those skipped, those unread though the page was done with the last repeat it read).

    Firefox skips a repeat stamped before the page finished handling the last one, and no other
    (BrowserChild::SkipRepeatedKeyEvent)."""
    reads = [(t, done) for type, k, repeat, t, _, done in seen if type == "keydown" and k == key and repeat]
    up = next((t for type, k, _, t, *_ in seen if type == "keyup" and k == key), None)
    if not reads or up is None:
        return [], []
    base = reads[0][0]
    done_at = {round((t - base) / interval): done for t, done in reads}
    skipped, unread, done = [], [], None
    for j in range(int((up - interval - base) / interval) + 1):
        if j in done_at:
            done = done_at[j]
        elif base + j * interval < done + SLOT_SLACK:
            skipped.append(j)
        else:
            unread.append(j)
    return skipped, unread


def timeline(seen, key):
    """Each keydown and keyup of `key`: ms after the keydown it is stamped, and how late the page got it."""
    first = held(seen, key)[0]
    return [f"{type[3:]}{'r' if repeat else ''}@{t - first:.0f}+{got - t:.0f}"
            for type, k, repeat, t, got, _ in seen if k == key]


def main() -> int:
    failures = []
    with hidden_display("1920x1080"):
        runs = {os_name: probe(resolve_binary(), os_name) for os_name in drawable(REPEAT)}
    for os_name in runs:
        delay, interval, modifiers = REPEAT[os_name]
        seen, value, spans = runs[os_name]
        # The repeats a hold of each span makes, the one at its very end included.
        most = {k: int((span - delay) / interval) + 1 for k, span in spans.items()}
        flagged = [k for type, k, repeat, *_ in seen if type == "keydown" and repeat]
        first, repeats = held(seen, "a")
        e_down, e_repeats = held(seen, "e")
        e_first = e_repeats[0] - e_down if e_repeats else float("nan")
        skipped, unread = slots(seen, "a", interval)
        if not any(type == "keyup" and k == "a" for type, k, *_ in seen):
            failures.append(f"{os_name}: 'a' held {HOLD} ms was never released: no keyup reached the page")
        print(f"{os_name}: 'a' first repeat after "
              f"{repeats[0] - first if repeats else float('nan'):.1f} ms, {len(repeats)} repeats, "
              f"{len(skipped)} skipped while the page handled a late one; "
              f"'d' {1 + len(held(seen, 'd')[1])} keydowns; 'e' on a busy page first repeat after {e_first:.1f} ms")
        if len(repeats) < 2 or unread or len(repeats) > most["a"]:
            failures.append(f"{os_name}: 'a' held {HOLD} ms repeated {len(repeats)} times, at most {most['a']} "
                            f"over {spans['a']:.0f} ms; slots unread while the page was free: {unread}; "
                            f"stamped@ms+late: {timeline(seen, 'a')}")
        else:
            # The Windows tick puts each stamp on a 15.625 ms step.
            if abs(repeats[0] - first - delay) > 17:
                failures.append(f"{os_name}: first repeat after {repeats[0] - first:.0f} ms, the OS's {delay}")
            gaps = statistics.median((b - a) / max(1, round((b - a) / interval)) for a, b in zip(repeats, repeats[1:]))
            if abs(gaps - interval) > 2:
                failures.append(f"{os_name}: repeats every {gaps:.1f} ms, the OS every {interval:.1f}")
        shift = len(held(seen, "Shift")[1])
        if bool(shift) != modifiers:
            failures.append(f"{os_name}: Shift held {HOLD} ms repeated {shift} times; "
                            f"{'it repeats' if modifiers else 'a modifier does not repeat'} there")
        b_down, b_repeats = held(seen, "b")
        c_down = held(seen, "c")[0]
        if not b_repeats or any(t > c_down for t in b_repeats) or not held(seen, "c")[1]:
            failures.append(f"{os_name}: the repeat did not move from 'b' to 'c' when 'c' was pressed")
        if held(seen, "d")[1]:
            failures.append(f"{os_name}: 'd', pressed once on a page busy 700 ms in its keydown, "
                            f"sent {1 + len(held(seen, 'd')[1])} keydowns")
        if not abs(e_first - delay) <= 17:
            failures.append(f"{os_name}: 'e', held on a page busy 700 ms in its keydown, first repeated "
                            f"{e_first:.0f} ms after its keydown, the OS {delay}")
        # The page reads the first repeat once it is free, and skips the rest,
        # which are stamped before that one was handled.
        f_down, f_repeats = held(seen, "f")
        if len(f_repeats) != 1 or abs(f_repeats[0] - f_down - delay) > 17:
            failures.append(f"{os_name}: 'f', held {HOLD} ms on a page busy after its keydown past the release, "
                            f"repeated at {[round(t - f_down) for t in f_repeats]} ms, the OS once at {delay}")
        # A page busy longer than an interval skips repeats: its gaps are more
        # than one interval, and whole numbers of them.
        g_repeats = held(seen, "g")[1]
        g_gaps = [b - a for a, b in zip(g_repeats, g_repeats[1:])]
        g_whole = [max(1, round(g / interval)) for g in g_gaps]
        if (len(g_gaps) < 3 or statistics.median(g_whole) < 2
                or max(abs(g - n * interval) for g, n in zip(g_gaps, g_whole)) > SLOT_SLACK):
            failures.append(f"{os_name}: a page busy {BUSY} ms on each keydown got 'g' repeats "
                            f"{[round(g, 1) for g in g_gaps]} ms apart, not on the OS's {interval:.1f} ms schedule")
        if any(k not in "abcShiftdefg" for k in flagged):
            failures.append(f"{os_name}: repeats of keys not held: {set(flagged)}")
        typed = "a" * (1 + len(repeats)) + "b" * (1 + len(b_repeats)) + "c" * len(held(seen, "c")[1] + [c_down]) + "d" + "e" * (1 + len(e_repeats)) + "f" * (1 + len(f_repeats)) + "g" * (1 + len(g_repeats))
        if value != typed:
            failures.append(f"{os_name}: the field holds {value!r}, the repeats typed {typed!r}")
    for failure in failures:
        print(f"FAIL: {failure}")
    if failures:
        return 1
    print("PASS: a held key repeats as each OS repeats it")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
