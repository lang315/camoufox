# Humanized input lives in the driver

The browser does not humanize input. Each Juggler input command Playwright sends
becomes one event of the shape a real device gives stock Firefox
([input-dispatch.md](input-dispatch.md) has each shape per OS), and the browser adds
no paths, pacing, splitting or randomness of its own. Whatever makes input look
human (the path a cursor takes, the times between keys, how a wheel turn is
broken into strokes) is planned in the process that drives the browser and sent as
ordinary Playwright calls.

This keeps the two jobs apart. The browser's job is that one call looks like one
real event; the driver's job is that the sequence of events looks like a person.
A driver that humanizes on its own (a cursor or typing library) gets exactly the
events it sends, never a second layer of delays on top of its own.

## The engines

`humanize` is a launch option in both launchers. Each channel (`mouse`,
`keyboard`, `scroll`) runs one engine in the driver process:

```python
from camoufox.humanize import myuri, raw

humanize = {"mouse": myuri(), "scroll": raw(), "seed": 1234, "settings": {"typing": {"wpm": 70}}}
```

- `myuri()` is [myuri](https://github.com/JWriter20/Myuri)'s smart actions, fitted
  to recordings of people on each OS ([`ci/tribal-rules.yml`](../ci/tribal-rules.yml), the
  `human-*` rules). It plans for the launch identity's OS, since input behaviour
  belongs to the browser, not the context. Both packages depend on it (PyPI
  `myuri`, npm `@jwriter20/myuri`), pinned to one release so a seed plans the
  same input in Python and TypeScript.
- `myuri(part=fn)` replaces one of myuri's parts (`move`, `press`, `point`,
  `reaches`, `into_view`, `wheel`, `type`, `key`) with your function and keeps
  the rest; the README's "Replacing a part" has the call signatures. myuri is
  the one implementation of the smart actions: Camoufox adapts Playwright to
  it and adds none of its own.
- `cursory()` is another name for `myuri()`: myuri runs cursory's paths.
- `raw()` is Playwright as it is.
- `humanize=True` is `myuri()` on every channel, and a channel a dict leaves out
  is `myuri()`. `humanize=None` or `False` (the default) is `raw()` everywhere.
- `settings` are [myuri's](https://github.com/JWriter20/Myuri#settings), checked by myuri before launch. The seed
  draws one person around them for the whole browser (myuri's
  `profile_from_seed(seed, settings, os)`), so one seed types, moves and
  scrolls at one speed. A Camoufox identity points with a mouse unless
  `settings["scroll"]["device"]` says otherwise.
- Nothing about humanize reaches the browser's config. The `humanize*` keys are
  marked `removed` in `browser/settings/properties.json`.

The engine owns timing and motion: the path, the dwell before a press, the hold,
the gaps between keys, Shift's lead and trail, and how a scroll is split into
wheel notches. The browser owns the shape of each event (deltaMode, wheelDelta,
coalescing, fractional coordinates), which a driver cannot set
([`humanize-timing-is-the-engine-and-shape-is-the-browser`](../ci/tribal-rules.yml)).

The engines wrap Playwright's input methods on the client
(`python/src/camoufox/_humanize_playwright.py` and its TypeScript counterpart).
Each page gets one `myuri.Actions`, whose host sends every event through
Playwright's own input methods. A `raw()` channel's parts are Playwright's: its
move is one event and its scroll into view is Playwright's. User code never runs
in the browser. The browser guard is `browser/tests/playwright/patches/humanize.py`.

A humanized click is myuri's, not Playwright's. myuri wheels the element into
view, waiting for each scroll to land, chooses a point in the element's visible
part, moves there and waits its dwell, then presses where the cursor is, held for
its drawn hold. Playwright's click would move again first, and the browser counts
that move against the next press's click count
([Click count](input-dispatch.md#click-count)). Before pressing, myuri checks in
the page's isolated world that the point reaches the element: nothing covers it,
and the element is enabled. A press that would miss is aimed again elsewhere, on
Playwright's retry schedule until the call's timeout. It then raises Playwright's
`TimeoutError`, naming what covers the point. `trial=True` and `force=True` work
as they do in Playwright: a trial click goes to Playwright alone, and a forced
click skips the check.

For an element in a frame, myuri asks the host for the frame elements around it
(`frames()`): it wheels the window that can show the element, and the point must
reach the frame on the page as well as the element in the frame. So a click is a
`TimeoutError` when something of the page lies over the frame at that point, such as
a sticky header, and when no wheel can bring the element into view, such as one past
the edge of a frame with `scrolling="no"`. Playwright's own scroll (`raw()`, or
`humanize` off) reaches the second one from script, which no person can do. The
click before a `fill` is left out when the field's middle is covered or cut off, in
a frame as in the page, and the field is filled without it.

myuri's page functions take some frames for covered or cut off that show whole: one
in a closed shadow root, one that a transform or `zoom` resizes, and one in a box
whose `overflow` does not clip it. For these the host names no frames, and the click
goes by the element's own window alone. If such a frame really is covered or cut off,
the click can press what lies there instead. If it is outside the page's viewport,
scroll the page to it first: the click does not, and is a `TimeoutError`.

## Seeds

`seed` (an integer in [0, 2^32)) seeds one stream for the browser, which every
page and part draws from, so two pages never replay the same draws. It is
myuri's `make_rng`, which draws the same numbers in Python and TypeScript;
`browser/tests/humanize/sequence.json` pins the input one seeded scenario plays,
and both launchers are tested against it. Without a seed, each launch draws a
random one.

goapi's Go port of myuri (`goapi/pkg/myuri`) pins its planners to myuri 5.1.6 by
golden traces recorded from the JS library, and draws its seed's person with myuri's profile
function from `Humanize.Settings`, a map with myuri's TypeScript names. `sequence.json` needs caller-replaced
parts, `fill`, `position=` and `trial=`, which goapi has none of, so a second
scenario, `browser/tests/humanize/sequence-default.json`, plays myuri's own parts
on every channel with their waits on a virtual clock, and Python, TypeScript and
goapi are all tested against it. Its numbers are compared to 1e-9 relative,
because the three languages round some math differently in the last bit.

## What the browser still times

Some single commands still carry timing inside the browser, because without it
one Playwright call would produce events no keyboard can:

- **Paste.** `fill()` and `keyboard.insert_text()` send `Page.insertText`, which
  Juggler turns into Ctrl+V (Cmd+V on a Mac identity) around Firefox's own paste.
  The modifier leads V by about 60 ms, V is held about 116 ms, and the modifier
  trails by about 40 ms. Without them the shortcut would go down and up in the
  same millisecond.
- **Shift for a shifted character.** A `keyboard.press("A")` or a typed `!` holds
  Shift around the key, with the same lead and trail.
- **A refused paste.** A page that cancels the paste gets the text typed key by
  key at a person's rate, as a person types what they cannot paste.

They are for raw Playwright. An engine that holds Shift itself, as myuri does,
gets no second Shift: Juggler skips its own when a real Shift is down. These are
one command's own events, drawn in the content process from
`input/HumanDelay.js` with the figures input-dispatch.md cites; they never pace
one command against the next. Mouse moves are also sent at least 8 ms apart (a
125 Hz mouse's reports), which a driver pacing its moves at 8 ms or more never
sees.
