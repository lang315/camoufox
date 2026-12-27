# Frames, processes and the back/forward cache

A driven browser isolates sites and keeps pages in the bfcache, as stock Firefox
does. A page can tell when either is off, so Juggler works with both.

## One set of agents per local root

Firefox gives a cross-site iframe a process of its own. `content/main.js`
therefore starts one `FrameTree` and `PageAgent` per *local root*: the topmost
frame of each part of a page that lives in one process. A page's top frame is
one, and so is every cross-site iframe.

A frame whose document is elsewhere stays in its embedder's `FrameTree` as a
placeholder with no docShell. It keeps its frame id, which comes from its
browsing context and does not change when the frame changes process.

On the browser side each local root has a `SimpleChannel`:

- the page's own, `PageTarget.channel()`;
- one per out-of-process iframe, a `FrameHost` in `PageTarget`.

`PageHandler` merges their events into one page for the driver, and sends each
command to the process that has the execution context or the frame it names.

- A `FrameHost` is bound only once the embedder has reported its frame. The
  iframe's process holds its messages until then, so the driver never hears of
  something in a frame it does not know.
- A document's `load` reaches the driver after its frames' commits. Firefox tells
  the document that its frames have loaded by a way of its own, while a frame's
  process may still be waiting for its channel to open. `load` is therefore held
  until each frame inside has answered once on its channel (`_onEventFired`,
  `FrameHost.caughtUp`), is gone, or the document itself goes (`_releaseLoads`).
  Everything else the document's process reports goes on meanwhile. A frame's
  process that is busy, or shows a dialog, before it has answered delays `load`
  until it does.
- A frame that moves back into its embedder's process has no channel there. The
  embedder's commit for it is what ends its `FrameHost`.
- When a frame commits its next document or is removed, the frames that were in it
  go without a `Page.frameDetached` of their own (`_forgetFramesIn`). A client
  drops them itself, as Playwright and goapi do.
- Boxes are in the page's viewport. An iframe's process answers in its own, and
  each embedder maps the answer outwards (`mapQuadsFromFrame`).
- Mouse and wheel events go through Firefox's own hit test. A touch or a drag
  stays in the process that was under the pointer when it started
  (`_hostAtPoint`). Keys go to the one with the focus (`_focusedHost`).

## Pages in the bfcache

When a page goes into the bfcache its window, and its window actor, stay alive.
The agents dispose of their channel and `PageAgent` but keep the `FrameTree` and
the execution contexts (`freeze` in `content/main.js`). When the page returns
they connect again with a new channel and report the page from the start: its
frames, a committed navigation, its execution contexts and workers, and its
load events (`thaw`).

Each process does so when Firefox shows its part of the page, in no order. The
browser side therefore binds the processes of the frames as soon as the page has
reported them (`findFrameHost`), and the page's `load` waits for them as above.

Playwright takes a navigation's response from its request, and a page from the
bfcache makes none. `PageNetwork.replayDocument` tells the document's request and
response again, as if they came from the HTTP cache, so `page.go_back()` still
returns a response. Routes are not asked again: nothing is fetched.

A cached page and the one shown in its place have the same main frame id, and
can be in the same process. `FrameTree` therefore looks frames up by browsing
context, never by id alone.

Firefox refuses to cache a page with a request pending. Juggler's scripts for a
worker are kept out of the page's load group so that they are not one
(`debugger-script-load-group.patch`).

A page left by `page.goto()` is sometimes not cached, in stock Firefox too. The
parent process starts that load, and the page's process then sends two messages:
the page has a request open, and that request is the load. When the server answers
between the two, the parent takes the load for another request of the page
(#867). When the page leaves by itself, the parent starts the load on the second
message, so it knows the request.

Init scripts do not run again. The document is as it was left, and so are the
worlds the driver made in it.

Tests: `driven-cross-site-frames.py` and `driven-bfcache.py` in
`browser/tests/playwright/patches/`. The first reads which process a frame is in
from `/proc`, so only on Linux: no guard reports a shared process on Windows or
macOS.
