# Synthesized input dispatch

Every synthesized mouse and wheel event in the parent process goes through
`browser/additions/juggler/input/MouseDispatch.js`.
`browser/scripts/check-input-dispatch.py` fails the build if anything else
dispatches input or does browser-relative coordinate arithmetic, and it runs on
every pull request.

## The invariant

> A synthesized input event whose ack we await must reach the content
> renderer — and when it does not, we must stop waiting.

## Why it is worth a module and a lint

Four deadlocks shipped between 2026-04 and 2026-09, all the same failure:

| Date | Commit | Trigger |
|---|---|---|
| 2026-06-04 | `9270618` | `x == width` / `y == height` — the far edges |
| 2026-07-18 | `541ffca` | trajectory points, which bypassed the endpoint's guard (#225, #677) |
| 2026-07-24 | `16e5a13` | a zero-displacement move |
| 2026-09-03 | `014cc65` | `y == 0` — the near edge (#751, #752) |

Each was fixed by adding one more coordinate guard at one more call site. That
does not converge, for two reasons.

**The trigger set is not enumerable.** Whether relative `y == 0` reaches the
renderer is decided by `Math.round(boundingBox.top) < boundingBox.top` — a
rounding accident in the fractional height of browser chrome, which varies with
the *spoofed OS*: windows `51.4` → `51` deadlocks, macos `53.1` → `53`
deadlocks, linux `56.5` → `57` is fine. No review catches that, and no
hand-written list of coordinates contains it. The widget hit-tests whole
*device* pixels, so the chrome's scale is the other half of the accident
(#451): text at 105% (`ui.textScaleFactor`, applied as full zoom) gives the
chrome 57 app units per device pixel, and a top at 84.95 CSS px is device
89.42 while the snapped CSS 85 is device 89.47, row 89, still chrome. The snap
is therefore taken in device pixels, from the chrome's app units per device
pixel (`MouseDispatch._devicePixelsIn`).

**Every miss costs the whole process.** `activateAndRun()`
(`TargetRegistry.js`) serializes input on a promise chain shared by every tab in
the process. It swallows errors to keep the chain running, but it cannot swallow
a callback that never returns. One unbounded `await` for an ack that will never
arrive wedges every later input event, in every tab, permanently — at 0% CPU,
with nothing in flight and no diagnostic.

`#677` is why review is not enough: restoring the (since removed) in-browser trajectory meant
writing a bounds check, and the one written was a copy of the pre-`#225` form,
reintroducing a fixed deadlock one day before it was re-fixed.

## How it is enforced

**One chokepoint.** `MouseDispatch` owns the relative→absolute conversion (with
the boundary snap), the in-viewport predicate, and the ack wait. Callers pass
relative coordinates and never see a bounding box.

**A fresh rect.** The browser rect is measured *after* the last `await` before
the dispatch (`apz-repaints-flushed`), never before it. The chrome can change
height during that wait — measured 2026-09-14: the nav-bar grew from 40 to
41 px about a second after startup when the (then forced) built-in theme was
applied — and a rect taken before it put a relative `y == 0` one row above the
content: the event reached the renderer as an exit event at client `y == -1`,
produced no ack, and the page saw no mousemove (~1 in 25 runs of
`near-edge-mouse-deadlock.py`). Both dispatch sites (`Page.dispatchMouseEvent`,
`Page.dispatchWheelEvent`) measure synchronously before dispatching.
`MouseDispatch.sendAcked()` measures again before every event it sends, so each
event goes out against where the browser is then.
Measured 2026-10-31: in a window too small for the chrome plus the viewport
(a 1366x768 screen draw), Juggler's `.browserStack` scrolled the browser on a
wheel turn, and a move that kept its starting rect landed 13-84 px off. The stack
is `overflow: hidden` since, so only Juggler's own `scrollRectIntoViewIfNeeded`
scrolls it.

**Where the event went.** The parent hands an event at a point inside an open
popup (the date picker, a permission doorhanger) to that popup, as an OS click
there lands on it, and the renderer never sees it. `sendAcked()` reads the node
the parent dispatched the event to, through one system-group capture listener
per chrome window that records it during the synchronous
`jugglerSendMouseEvent`. It waits for an ack only when that node is the
browser, since the parent forwards an event to the renderer only from there
(`EventStateManager::PostHandleEvent`). Any other node returns at once. An
event the parent dispatched to nothing during the send is waited for, under the
deadline, as one sent to the browser: while the chrome document suppresses event
handling, the parent drops a move and delays a press or a release until handling
resumes (`PresShell::EventHandler::MaybeDiscardOrDelayMouseEvent`), and a delayed
one can still reach the renderer. The node is read, not predicted from the popups' rects
(#480): the parent hit-tests a popup frame's layout rect, while
`getOuterScreenRect()` reads its widget's bounds, which lag. Right after
`showPicker()`, the date picker was `open` with a 0x0 outer rect in 13 of 99
headless Linux launches, and the first move into it waited out the deadline.

**Bounded waits.** `sendAcked()` waits at most `kAckDeadlineMs` (5s) and then
drops the event with a warning naming the type, coordinate and browser rect. The
deadline is sized above the slowest *legitimate* ack, not near the typical one:
acks are p99 1ms on an idle page, but they are delivered from the content main
thread and inherit any block on it — a 3s synchronous script delayed one by
2849ms. One command holds at most one such wait per event it sends, and the
browser sends no events a command did not ask for. A zero-displacement move
produces no `eMouseMove`, so it is never acked; `Page.dispatchMouseEvent` does
not send one (`noop-mousemove-deadlock.py`, [Device pixels](#device-pixels)).
`apz-repaints-flushed` waits at most `kAckDeadlineMs` too: a flush sent to a
GPU process that dies never comes back, and stalled every such dispatch until
the backstop. So does the drag path's `juggler-drag-finalized`, per input
event: an answer a busy page gives later still decides the next event, so the
drag drops, and mouseup ends the wait. `activateAndRun()` bounds the whole
slot, tab switch included, at 30s, a backstop for the waits still unbounded in
it (`TabSwitchDone`, the drag path's `dragover` and cross-process sends). A
slot that expires before its tab switch completes fails its command with "Tab
switch did not complete within 30000ms"; the chain advances either way.

**The static check.** `browser/scripts/check-input-dispatch.py`, wired into the
`static` job of `.github/workflows/tests.yml`. Two exemptions, both
content-process: `PageAgent.js` (drag events, already content-relative, no ack)
and `FrameTree.js` (the ack *producer*).

**Boundary coverage.**
`browser/tests/playwright/patches/mouse-boundary-sweep.py` sweeps the whole
viewport ring across every spoofed OS, asserting each
point is acked *and observed by the page*. Hand-picked coordinate lists are what
let each of the four bugs through: the far-edge test probed only the far edges,
and the in-browser trajectory test (both removed with the trajectory) pinned
`os="linux"` — the one fingerprint immune to `#751`.
`browser/tests/playwright/patches/input-ack-backstop.py` covers the bounded waits
themselves: a late renderer ack, and a drag whose page answers late.

## Focus

A driven page stays focused and active, deliberately not stock. Upstream
Playwright's Juggler set `docShell.overrideHasFocus` and `forceActiveState` on
every top-level document so parallel pages behave as if each is in front;
Camoufox keeps that for the product (`content/main.js`). Stock gives a page
behind another window `hasFocus()` false, a window `blur`, and a hidden,
throttled state behind a foreground tab. The difference is page-visible
(`ci/tribal-rules.yml`, `driven-pages-stay-focused`).
Keyboard input therefore does not raise the page first; `Page.bringToFront`
still does that when a caller asks.

## The input gate

Firefox's content process drops user input that reaches a document before its
input gate opens: `dom.input_events.security.minTimeElapsedInMS` (100 ms) after
`readyState` became `"loading"`, then `minNumTicks` refresh ticks
(`PresShell::CanHandleUserInputEvents`). Juggler's mouse and key events are
synthesized for tests, which the gate exempts, so they reached a page earlier
than any person's could; its wheel is not exempt, so a wheel straight after
`goto` lost notches. Every input command now waits for the gate once per
document (`PageHandler._awaitUserInputGate`). Guard: `juggler-input-gate.py`.

## Move coalescing

A real mouse reports moves faster than the refresh driver ticks. The content
process queues them (`CoalescedMouseData`) and, at the next tick, dispatches
one `pointermove`/`mousemove` that carries the queued moves in
`getCoalescedEvents()`. A `pointerrawupdate` is dispatched for each move as it
arrives. Juggler's moves used to skip that queue, so each one reached the page
by itself: one `pointermove` per move, a coalesced list of length 1, and as
many `pointermove`s as `pointerrawupdate`s.

`juggler-input-hit-test.patch` sends the events through the compositor, as the
widget sends a real one. Its hit test marks each event with the process of the
frame under the pointer, which a cross-site iframe has of its own. Before it,
every event went to the page's process, where the iframe element took the
clicks meant for what is in the frame. The compositor keeps an event it uses
itself (dragging a scrollbar); `jugglerSendMouseEvent` then returns id 0, and
there is no ack to wait for.

`input-coalescing-parity.patch` queues juggler moves the way real ones are
queued, and `BrowserChild::RecvRealMouseMoveEvent` acks each one with
`mousequeued <id>` when the renderer has it. A move returns at that ack
(`MouseDispatch.sendQueuedMove`). Sends are spaced at least 8 ms apart, the
reports of a 125 Hz mouse, the common rate. The clock starts when the move is
sent, not when its ack returns: the next move cannot start until this one
returns, so counting the ack into the gap stretched a 125 Hz path out to about
one move per frame. A path given as steps
(`page.mouse.move(x, y, steps=n)`, which Playwright sends as n moves) then
reaches the page as a real mouse's motion does. Measured with a 125 Hz XTest
sweep on Xvfb against stock 158.0.1: one
`pointermove` per frame carrying 2 to 4 moves, and a `pointerrawupdate` for
every move.

The 8 ms spacing holds on every OS only because a move waits for nothing
else. `Page.dispatchMouseEvent` flushes APZ's repaint requests before a press,
a release or a wheel (`flushApzRepaints()`, then `apz-repaints-flushed`), so what
follows a scroll sees its result. On Linux that flush ends in 0.1 ms. On a
hosted Windows or macOS runner it ends at the parent's next paint, 13.9 ms and
14.4 ms (median), whether or not anything scrolled, and a move that waited for
it was sent one refresh tick after the last: 15.9 ms apart against a 15.6 ms
tick, 16.9 ms against 16.7, so nothing queued behind it and the page saw a
`pointermove` per move with a coalesced list of length 1 (#429). A move that
did not scroll the browser element therefore skips the call, not only the
wait: a flush requested and not awaited leaves its notification for the next
waiter. A move that did scroll it (its rect moved across
`scrollRectIntoViewIfNeeded`) still flushes. The upstream Playwright
patch added the flush at both sites with the comment "Make sure compositor is
flushed after scrolling" and no other reason (microsoft/playwright 92b1b160,
#29623). No case was found where a stale APZ offset breaks a move or a click
without it, and the cases tried (a wheel or a page's own smooth scroll, then a
click at a point or on an element) behave on all three OSes as they do on Linux
with the flush. That is parity, not a proof of safety.

The queue is flushed once per frame on every OS, so how many moves a
`pointermove` carries is the pointer's report rate over the display's refresh
rate. A 100 Hz mouse on a 100 Hz display, or an 8 ms trackpad on a 120 Hz one,
gives one `pointermove` per report with a coalesced list of length 1; a
high-rate mouse on a 60 Hz display gives a median of 8. The frame rate is the
host's, so the page sees the host display's ratio whatever the identity's OS.

The coalesced move reaches the page at the refresh tick and is acked as
`mousemove <id>`, with the id of the newest move it carries. Any command of the
page other than another move waits for that ack first (`PageHandler
.beforeDispatch`, called by the protocol session). So whatever a caller does
after `page.mouse.move()` returns sees the move, whether that is an evaluate, a
click or a key. A move with a button held also waits for it before returning,
because the page decides at that tick whether the move starts a drag.

Both waits are bounded by `kAckDeadlineMs`. A page that blocks its main thread
past the deadline only ends the wait; the move stays queued and still reaches
the page. `browser/tests/playwright/patches/driven-move-coalescing.py` checks
the page's counts.

## Device pixels

Playwright floors every Firefox mouse coordinate to a whole CSS pixel before
sending it, so a driver cannot ask for a sub-pixel point. A Windows mouse at a
display scale above 1 moves in device pixels. PointerEvents report the point as
a fractional `clientX` (78% of moves at 2.5, in a recording on stock 159.0).
A step that stays inside one CSS pixel reaches the page as a `mousemove` with
no movement (10.7%). At scale 1 neither happens, and Windows never repeats a
position. A macOS mouse reports whole CSS pixels at scale 2, and repeats them:
19% of its `pointermove`s and `mousemove`s are at the position before, with no
movement.

So under a Windows identity, `PageHandler._placeMove` puts each move on one of
the device pixels inside the CSS pixel asked for
(`MouseDispatch.devicePointsIn`). A move to the pixel the pointer is already
in goes to another device pixel there, or is dropped when the pixel holds only
one. A press or release in that pixel lands where the pointer is. The content
area starts on the device pixel nearest its CSS origin, so the points are
counted from there. A macOS identity sends every move, a repeat of the
position included; a Linux identity drops a move to the pixel the pointer is on.
Both keep the whole pixels Playwright sends.
`browser/tests/playwright/patches/driven-move-device-pixels.py` checks the
Windows and macOS shapes.

## Timestamps

Windows stamps an input message with its tick count (`GetMessageTime`): whole
milliseconds that advance 15.625 ms at a time. In recordings on stock 159.0,
every gap between `pointermove`s, `keydown`s and mouse `wheel` events is a run
of those ticks (15, 16, 31, 32, 47 ms and so on), from a mouse and a touchpad
alike, and coalesced moves that arrive within one tick share its stamp. macOS
stamps input at high resolution. On Windows only a precision touchpad's scroll
is off the grid, because Firefox makes those `wheel` events itself, once per
frame.

`input-timestamp-tick.patch` stamps the events juggler synthesizes with
`MaskConfig::InputTimeStamp()`: mouse (`nsContentUtils::SynthesizeMouseEvent`),
wheel (`nsDOMWindowUtils::SendWheelEvent`) and keys
(`TextInputProcessor::PrepareKeyboardEventToDispatch`). Under a Windows launch
that is the latest tick, read off `steady_clock`, which every process shares,
so mouse events from the parent process and keys from the content process fall
on one grid. Under any other launch it is the current time, as before. A key
repeat Juggler makes is the exception: it is stamped when the OS would have
made it ("Key repeat" below). Events a
page creates itself (`new Event()`) keep their high-resolution stamp, as they
do on Windows. `browser/tests/playwright/patches/driven-input-timestamp-grid.py`
checks both.

## Click count

The OS decides a press's click count (`detail`), so juggler counts driven
presses as the claimed OS would and ignores the `clickCount` the client sends.
The mouseup and the click take their press's count.

- **Windows.** Firefox (`nsWindow.cpp`) counts up a press on the same button
  within 500 ms of the last press, unless the pointer has moved 4 device pixels
  from the last release; such a move resets the count. Windows sends its own
  double click for a press within 500 ms and 1 device pixel of the last single
  press, which sets the count to 2. Quick presses in place count
  1, 2, 3, 2, 3, ...
- **macOS.** `NSEvent.clickCount`: within 500 ms and 3 points of the last
  press, without bound.
- **GTK.** 1, 2, 3 and then 1 again, within GTK's default 400 ms and 5 pixels.

Juggler counts a press when it dispatches it, so the time it counts from is the
time the page reads in `timeStamp`. It used to count before the dispatch's wait
for the compositor, so a long wait could give the page a count that disagreed
with its gap from the last press. The OS counts a press by when it came, not by
when the client meant to send it. Juggler is the OS here, so a press that
reaches it late, after the parent stalls, starts the count again (#519).

`browser/tests/playwright/patches/driven-click-count.py` checks each, against
the gaps between the presses' `timeStamp`s.

## Key repeat

The OS repeats a held key, and only the last key pressed. Juggler repeats a
held driven key with the claimed OS's delay and interval, as keydowns with
`repeat` set; pressing another key moves the repeat to it, and releasing the
key stops it. A repeat the client sends for the held key is dispatched as sent
and does not restart the browser's. A repeat that comes due while the page is
still handling the last is skipped, as Firefox skips an OS repeat that arrives
while the page is busy (`BrowserChild::SkipRepeatedKeyEvent`): a busy page gets
the next repeat on the OS's schedule, never a burst of the ones it missed.

The delay starts when the page has handled the keydown, not when the command
arrives. A client sends the keyup only after the keydown returns, so a delay
counted from the command fired a repeat whenever the page took longer than the
delay to handle the press. A person's quick press on a busy page then typed its
character twice (#510).

After that, Juggler sends a repeat once the page has read the last, at the
next time the OS would make one. Firefox's skip drops a repeat stamped before
the last repeat was handled, so a page busy from before the first repeat until
after the release reads the first repeat the OS queued and none of the rest.
Juggler dispatches in the content process, which that skip never sees, so it
skips the same way itself. From #518 to the 41ca0e4f upstream sync, Juggler
sent each repeat on time instead, and such a page read every repeat of the
hold.

Juggler's repeats run on the parent's main thread, so a stall there stops
them. An OS would keep queuing repeats. A hosted Windows runner stalls the
parent for 1.7 to 2.3 s soon after a fresh profile loads its first page, and
Playwright's own Firefox stalls the same way. A key held through that stall
reads one repeat. The parent cannot date a release that arrives after the
stall, so it cannot make up the missing repeats without guessing how many there
were. Juggler counts a hold from the keydown's return to the keyup's arrival.
That is the client's hold plus one hop each way, so a hold can read one repeat
more than the client's wait implies.

The OS makes repeats on its own clock, so a page that reads `timeStamp` sees
the delay and the interval exactly, however late the page gets them. Juggler's
timer fires late on a loaded machine, so each repeat carries the time the OS
would have made it instead: its key's keydown plus the delay and the
intervals. Juggler passes that offset to `ChromeUtils.camouStampKeyRepeat`
just before it dispatches the repeat. `TextInputProcessor` adds it to the
keydown's time, which `MaskConfig::KeyTimeStamp` keeps per physical key until
its keyup. Under a Windows launch the sum goes on the tick grid, so a repeat
lands a whole number of ticks after its keydown. The OS delivers key events in
the order it stamps them, so a repeat whose time would come after now, or
before a key event already stamped (a Windows Shift repeat that fires late,
after another key's press), is stamped when it is dispatched. So is a repeat
the client sends.

| OS | Delay | Interval | Modifiers |
|---|---|---|---|
| Windows | 500 ms | 31.25 ms | repeat |
| macOS | 500 ms | 83.3 ms | do not repeat |
| Linux | 500 ms | 30 ms | do not repeat |

The Linux values are GNOME's defaults, and its XKB keymap marks the modifiers
as not repeating. `browser/tests/playwright/patches/driven-key-repeat.py`
checks each.

## Drags

On GTK a drag's motion fires `drag` at the source and then `dragover` at the
target (`nsDragSession::DispatchMotionEvents`). The `drag` has `buttons` 0.
The `dragover` GTK sends before a drop is not a motion, so it has no `drag`.
Juggler sends `drag` ahead of each motion's `dragover`.
`drag-source-events.patch` adds the `"drag"` type to `jugglerSendMouseEvent`,
which fires it at the drag session's source. The `pointercancel` that ends the
pointer stream at `dragstart` carries one coalesced event, the move that
started the drag, now that the move reaches the page coalesced.
`browser/tests/playwright/patches/driven-drag-gtk.py` compares the stream
with stock's.

## Wheel notches

A mouse wheel turns in notches. On Linux (GTK, X11) stock 158.0.1 gives a notch
`deltaMode` 1, `deltaY` 6, `wheelDeltaY` -120, a `DOMMouseScroll` with
`detail` 3 and a `MozMousePixelScroll` of three lines, and scrolls 120 px
(measured with XTest button 5). On Windows, stock 159.0 has the same shape
(measured with `SendInput` at a device pixel ratio of 2.5, 45 runs identical):
`deltaMode` 1, `deltaY` 6, `wheelDeltaY` -120, `detail` 3, no acceleration. Its
pixels differ only because line height does, so three native lines need no
per-OS constant. A line is a whole number of device pixels, so its CSS height
follows the devicePixelRatio: for a 14px DejaVu Sans line, 17 px at 1, 17.6 at
1.25, 16.67 at 1.5 and 16.43 at 1.7647, the same in stock 159.0 on Linux and in
this browser; `MozMousePixelScroll` reports three lines of that height rounded
to whole pixels. macOS differs: with a person turning a notched USB mouse on
stock 159.0, a slow notch is `deltaMode` 1, `deltaY` 1, `wheelDeltaY` -48,
`detail` 1 and a `MozMousePixelScroll` of 16, and the OS accelerates a faster
turn into single events of more lines.

**One call is one event.** `Page.dispatchWheelEvent` (`mouse.wheel(dx, dy)`)
sends exactly one wheel event and returns; the browser does not split a call
into notches, space them or move the cursor for it. The driver decides how a
turn is broken up, by sending one call per event it wants, at its own times.

- **Linux and Windows identities.** Each axis maps to notches: 100 px is one
  notch, rounded to the nearest, at least one on an axis that moves. The event
  carries three lines per notch and is flagged as native ticks
  (`wheel-native-ticks.patch`), so Gecko applies the same system scroll speed and
  gives `wheelDeltaY` -120 per notch. `mouse.wheel(0, 300)` is one event of
  three notches: `deltaY` 18, `wheelDeltaY` -360, `detail` 9, 360 px. That is a
  shape stock produces: `WinMouseScrollHandler` turns a `WM_MOUSEWHEEL` of
  N x 120 into one event of N ticks (a fast spin the OS batched, or a wheel
  driver that sends multiples), and GTK turns a smooth-scroll delta of N into
  one event of N notches. Most notched mice on stock drivers send one notch an
  event, so a driver imitating one sends one call per 100 px.
- **macOS identities.** The call is one event of `round(px / 16)` lines, at
  least one, without the native-tick flag; the launcher turns
  `mousewheel.system_scroll_override.enabled` off, as stock has it on macOS. In
  the one macOS recording of a person's notched mouse
  (`human-input-recordings/mac-mini`, a Keychron M6, 1666 wheel events), every
  event is a single line-mode event of 1 to 13 lines, `wheelDeltaY` -48 a line;
  a turn starts at one line an event and climbs.

The page scrolls a whole number of notches or lines, not the exact pixels asked
for, and `mouse.wheel(0, 0)` sends nothing. There is no recording of a notched
mouse on Linux or Windows here; the Windows recordings (`win-i9-intel`,
`win-i9-intel-dpr1`) and the MacBook one are touchpads, which scroll in pixels
(`deltaMode` 0), a shape `mouse.wheel` does not produce.
`browser/tests/playwright/patches/driven-wheel-notches.py` checks the Linux and Windows shape,
and `driven-wheel-notches-macos.py` the macOS one.

## Pasted text

Playwright's `fill()` and `keyboard.insert_text()` send `Page.insertText`. A
person enters a whole string by pasting it, so Juggler pastes: the paste
shortcut goes down (Ctrl+V, or Cmd+V when the page's `navigator.platform` is
a Mac), Firefox's own paste runs with the text (`nsIEditor.pasteTransferable`:
a trusted `paste` event whose `clipboardData` holds the text as `text/plain`,
then `beforeinput` and `input` with `insertFromPaste`), and the shortcut comes
up. The shortcut's `keypress`, where Firefox would paste from the system
clipboard, is cancelled in the system group; content never receives a
`keypress` for a shortcut, so that is not observable. The text never goes
through the system clipboard. The modifier leads V by about 60 ms and trails
it by about 40 ms, as Shift does a key, and V is held 116.25 ms (SD 23.88;
Dhakal et al., "Observations on Typing from 136 Million Keystrokes", CHI 2018; the
untruncated draw's parameters, the 50 ms floor makes the realized mean 116.45 ms).
Each of these delays is a normal draw from `input/HumanDelay.js`
(`normalDelay(mean, sd, min, max)`) with the figures its caller cites. They are the paste's own events, one command's
worth; the browser never paces one command against another (docs/humanize.md). A draw outside its bounds is drawn
again (at most 100 times, then an error), so the bounds cut the distribution and put no mass on themselves (#467);
the cited mean is the untruncated distribution's.

A page that cancels the paste, or the shortcut's `keydown`, and leaves the field
as it was gets the text typed instead, as a person types what they cannot paste:
key by key on a US keyboard, 238.66 ms press to press (SD 111.60, the same study: the
untruncated draw's parameters; the 80 ms floor, ours, makes the realized mean 256.2 ms,
where a clamp gave about 242.6).
A character with no US key arrives as an input method commits it. Typing stops
with an error if the focus leaves the field, and a read-only field takes nothing,
without error. A page that writes the pasted text in later than the shortcut's
release (about 160 ms) has it typed as well. A page that
handled the paste itself keeps what it wrote, and `fill()` fails only if the keys
change nothing either. Nothing focused that takes text gets the shortcut and no
paste. Playwright documents `insert_text()` as sending no key events; here it
sends the shortcut's.

A person clicks a field before pasting into it, while Playwright's `fill()`
focuses it from script: the page would get `focus` with no pointer or mouse
event before it. The Python launcher clicks a text field that does not have
focus before the fill (`camoufox/driver_defaults.py`), and so does the TypeScript
launcher (`driver_defaults.ts`). The click is Playwright's own, so the mouse moves
there and presses through the OS-path dispatch. A field that has focus is pasted
into as it is. Fields `fill()` sets without pasting (date, color, range and the
like) are not clicked, and neither is a field another element covers, which a
person could not click either: `fill()` works on it as Playwright's does.
`fill()` still selects the field's text with `select()` first.
`browser/tests/playwright/patches/driven-fill-paste.py` checks the events.

## Screenshots

Unless told `caret: "initial"`, Playwright hides the text caret for a
screenshot: from its utility world it sets `caret-color: transparent
!important` in the style attribute of every input, textarea and
contenteditable element, and puts the old value back after the capture. The
page can see all of it. A MutationObserver gets a `style` mutation for each
element, twice per screenshot. `getComputedStyle` reads the transparent caret
while the capture runs. Every element that had no inline style is left with an
empty `style=""` attribute.

Juggler captures with `drawSnapshot`, which never paints the caret, so hiding
it changes no pixel. The launchers therefore default screenshots of pages they
launched to `caret: "initial"`. Page, element and locator screenshots all get
it. Python wraps the client's `Page.screenshot` and `ElementHandle.screenshot`
(`camoufox/driver_defaults.py`). TypeScript fills the option in where the client
sends the request (`attachDriverDefaults` in `driver_defaults.ts`). Each checks that
the page belongs to a Camoufox launch, so other browsers in the same process
keep Playwright's behaviour. A caller who passes `caret` gets what they ask
for, and `caret: "hide"` writes the page's style attributes as before. A
client that connects through `launch_server` is not a launcher, so it should
pass `caret: "initial"` itself. The `@playwright/test` `toHaveScreenshot`
assertion passes `caret: "hide"` explicitly, so it also hides the caret.

The guard `screenshot-leaves-page` takes page, element and locator screenshots
with a focused caret. It checks that the page observes no change and is left
with no new attribute, and that each capture is byte-identical to one taken
with `caret: "hide"`.

## The page's globals

A window defines a WebIDL interface's name on itself the first time anything
needs the interface, so `Object.getOwnPropertyNames(window)` lists the
interfaces in the order they were first used, followed by the unused ones.
A driver's work used to show up in that list. Wrapping the page's nodes for
an isolated world, a locator's reads and an `evaluate` all create interfaces
in the page's window, and creating one defined its name there:
HTMLDivElement, CSSStyleDeclaration, DOMRect, MutationObserver, AbortSignal
and some 30 others moved up the list of a page that had never used them.

`isolated-world-global-order.patch` creates an interface Juggler needs
without defining its name, and marks it and its prototype in the window's
`ProtoAndIfaceCache`. The window keeps listing it as unused. The page defines
it, with its legacy aliases and factory functions in creation order, when it
first uses it, as stock does:

- by name (`WebIDLGlobalNameHash::DefineIfEnabled`);
- by creating an object of it or of an interface that inherits from it
  (`GetPerInterfaceObjectHandle`);
- by getting an object Juggler had already wrapped, such as an input a
  browser actor reads on focus (`MaybeDefineForCachedReflector`). The check
  costs one array read per cached reflector handed out
  (`DoGetOrCreateDOMReflector`): a count, per interface prototype, of the
  windows holding it created for Juggler and not yet defined, so a
  reflector of any other interface costs what it does in stock. An object the page creates is
  checked against its own interface's mark the same way.

An Xray of a window first resolves a name on the window itself (the
generated `ResolveOwnPropertyViaResolve`), which defines it there. For
Juggler that resolve now only creates the interface, and the Xray resolve
that follows hands it over: Playwright's utility script reads `AbortSignal`
this way.

Juggler is the caller when the innermost script is one of its
`resource://gre/modules/juggler/` modules, described from the module's own
realm because the page's principal does not see system frames, or runs in a
sandbox one of them created. A callback hides the caller; its incumbent global
decides then, so a listener in one of Juggler's isolated worlds (Playwright's
hit target check) is Juggler's, and a page's or a browser actor's is not. The
entry global is no guide: Juggler's actor messages enter the page's window.

`browser/tests/playwright/patches/driven-evaluate-globals.py` lists a page's
globals after driver work and after only the input that work causes (a click
on a field and a key, which Firefox's own actors wrap in the page's window as
they do for a person's input), and compares the two.
