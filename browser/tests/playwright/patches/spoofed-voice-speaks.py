"""
Verify speechSynthesis.speak() on a spoofed voice behaves like a real voice.

A spoofed voice has no speech engine behind it. voice-spoofing.patch used to fire
an `error` event for it unless `voices:fakeCompletion` was set, and even then it
fired `start` and `end` in the same instant. A real voice never errors on a plain
utterance, and its `end` arrives after the text has been spoken. Both were tells.

The host's own speech backend must not matter either. On a Linux host where
speech-dispatcher cannot start, Firefox broadcasts a voices error, and every
page used to error its queued utterances. A spoofed Windows identity's voices
do not depend on the host's daemon, so the guard runs with it unreachable.

What PASS means:
    * the page sees spoofed voices at all (so the check is not vacuous);
    * speaking six words (22 characters) on one fires `start`, then `end`, and
      no `error`; a Windows identity's voice fires a `sentence` boundary and a
      `word` boundary at each word's start in between, as SAPI does
      (windows/SapiService.cpp; stock Firefox 158 on Windows 11 fires `boundary`
      for a one-word utterance). A Mac identity's
      fires `word` boundaries only, as AVSpeechSynthesizer does, its older
      voices with the punctuation apart. A Linux identity's fires none, as
      speech-dispatcher's;
    * `end` comes no sooner than the text takes to say at that voice's pace, less
      a margin: the old tell was `end` in the same tick as `start`;
    * the time between two events by their `elapsedTime` is the time the page
      saw pass between them, as a real voice's is (#494).

There is no upper bound on when `end` comes. The parent's main thread runs the
timer (a delayed runnable in nsSynthVoiceRegistry::SpeakImpl), so a busy
runner delays `end`. Stock Firefox's `end` is delayed the same way: every
engine's `end` reaches the page through SpeechTaskParent::DispatchEndImpl's
SendOnEnd, an actor under PContent, on the parent's main thread. A ceiling
measured the runner, not the browser (#370). What a stall must not do is leave
`elapsedTime` at the nominal time while the page saw twice that: stock's (SAPI's) is the
time since the utterance started, taken when `end` is dispatched. For the same
reason every time here is a lower bound: a late timer only makes an event later.

`elapsedTime` is read in the parent and the page's span in the page, so the two
differ by how much longer `end` took than `start` to reach the page's listener.
Each hop waits on the page's event loop, which the probe watches (`lag`), and
on IPC transit, which the page cannot see. The check allows the page's lag,
plus HOPS_MS, twice the largest difference measured between the page's span
and the parent's own interval:
    * Windows, build 44055836267 (main b074a8ce), e2e run 44084344153, job
      134043585700: 59 utterances, -3 to +1ms, except the first after each
      launch, +13 to +25ms;
    * the same build, e2e run 44089875316, job 134062178121: 24 utterances,
      with and without uBlock Origin, -1 to +1ms, except the first after each
      launch, +21 to +49ms;
    * macOS arm64, fork.3, local: 60 utterances, -1.1 to +1.7ms.
The parent's interval there was read from MOZ_LOG
(SpeechSynthesis:5,timestamp,sync): SpeakImpl's log line, which comes just
before the stamp this patch takes ahead of Init and DispatchStart, and
SpeakNext's, which DispatchEnd logs just after the runnable reads the time.
Each pair is the same task on the parent's main thread with no wait between
them, so the gap is assumed small next to the hops.

The same Windows run measured how late the parent's timer runs: 0-3ms, except
on the first utterance after each launch, 56ms to 14.5s late (a 16.5s interval
at most, against the timer's 2s). The probe waits WAIT_MS for `end`, twice that
16.5s, and a wait that expires is its own failure, not the elapsedTime check's.

    python browser/tests/playwright/patches/spoofed-voice-speaks.py
"""

import asyncio
import os
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import resolve_binary  # noqa: E402

TEXT = "aaa bbb cc dd eee ffff"  # 22 chars at 12.5 chars/s = 1.76s; words at 0,4,8,11,14,18
FLOOR_MS = 1500
HOPS_MS = 100
WAIT_MS = 33000
PROBE = """async ([text, uri, wait]) => {
  const p0 = performance.now();
  let voices = speechSynthesis.getVoices();
  if (!voices.length) {
    await new Promise(r => { speechSynthesis.onvoiceschanged = r; setTimeout(r, 3000); });
    voices = speechSynthesis.getVoices();
  }
  const loaded = Math.round(performance.now() - p0);
  if (!voices.length) return {voices: 0};
  const u = new SpeechSynthesisUtterance(text);
  u.voice = uri ? voices.find(v => v.voiceURI.startsWith(uri)) : voices[0];
  if (!u.voice) return {voices: voices.length, events: [], missing: uri};
  const events = [];
  let last = performance.now(), lag = 0;
  const beat = setInterval(() => {
    const now = performance.now();
    lag = Math.max(lag, Math.round(now - last - 50));
    last = now;
  }, 50);
  const t0 = performance.now();
  const done = new Promise(resolve => {
    for (const type of ['start', 'end', 'error', 'boundary']) {
      u.addEventListener(type, e => {
        events.push([type === 'boundary' ? `${e.name}@${e.charIndex}+${e.charLength}` : type,
                     Math.round(performance.now() - t0), e.elapsedTime]);
        if (type === 'end' || type === 'error') resolve();
      });
    }
    setTimeout(resolve, wait);
  });
  speechSynthesis.speak(u);
  const speakCall = Math.round(performance.now() - t0);
  await done;
  clearInterval(beat);
  return {voices: voices.length, loaded, speakCall, lag, events};
}"""


async def speak(claimed, text=TEXT, uri=None):
    from camoufox.async_api import AsyncCamoufox

    # An unreachable speech-dispatcher socket: the host backend fails to start,
    # as it does on a machine without the daemon.
    env = {**os.environ, "SPEECHD_ADDRESS": "unix_socket:/nonexistent/speechd.sock"}
    async with AsyncCamoufox(headless=True, os=claimed, env=env, i_know_what_im_doing=True,
                             executable_path=str(resolve_binary())) as browser:
        page = await browser.new_page()
        await page.goto("about:blank")
        return await page.evaluate(PROBE, [text, uri, WAIT_MS])


WINDOWS_BOUNDARIES = ["sentence@0+22", "word@0+3", "word@4+3", "word@8+2", "word@11+2", "word@14+3", "word@18+4"]
# Stock Firefox 158 on Windows 11 (Microsoft David, rate 1): sentences end at . ! ?, a word's
# charLength leaves out trailing punctuation, and "3.14" is four spoken words at one index.
STOCK_TEXT = "don't stop-now, 3.14 ok. Fine"
STOCK_BOUNDARIES = ["sentence@0+24", "word@0+5", "word@6+8", "word@16+4", "word@16+4", "word@16+4", "word@16+4",
                    "word@21+2", "sentence@25+4", "word@25+4"]
# Stock Firefox 159 on Windows 11 (2026-12-14): a sentence ends after its closing quote or bracket, a word starts
# after the opening one, and the period of a title or an abbreviation is part of the word.
WINDOWS_CASES = {
    'He said "done." Next one.': ["sentence@0+15", "word@0+2", "word@3+4", "word@9+4",
                                  "sentence@16+9", "word@16+4", "word@21+3"],
    "It is (really.) Next one.": ["sentence@0+15", "word@0+2", "word@3+2", "word@7+6",
                                  "sentence@16+9", "word@16+4", "word@21+3"],
    "\u201cDone.\u201d Next one.": ["sentence@0+7", "word@1+4", "sentence@8+9", "word@8+4", "word@13+3"],
    "Dr. Smith is in. Next one.": ["sentence@0+16", "word@0+3", "word@4+5", "word@10+2", "word@13+2",
                                   "sentence@17+9", "word@17+4", "word@22+3"],
    "See Jan. Now go.": ["sentence@0+8", "word@0+3", "word@4+4", "sentence@9+7", "word@9+3", "word@13+2"],
    "See Inc. Now go.": ["sentence@0+8", "word@0+3", "word@4+3", "sentence@9+7", "word@9+3", "word@13+2"],
    "See Inc. now go.": ["sentence@0+16", "word@0+3", "word@4+4", "word@9+3", "word@13+2"],
    "I saw the Dr.": ["sentence@0+13", "word@0+1", "word@2+3", "word@6+3", "word@10+2"],
    "The U.S. Now go.": ["sentence@0+8", "word@0+3", "word@4+4", "sentence@9+7", "word@9+3", "word@13+2"],
}
# The word after a pause and the least time from speak() to it: a comma counts inside its quotes too, and a
# closing parenthesis's pause takes its place. On the same Firefox the pauses are 0.85 s and 0.75 s from the word
# before; at SpeakLikeSapi's pace the word starts at 1.51 s and 1.86 s, and without its pause 0.3 s and 0.5 s sooner.
WINDOWS_PAUSES = {'He said "hello," then left.': ("word@17+4", 1450), "See (one,) two three.": ("word@11+3", 1800)}
# Stock Firefox 159 on a Mac mini (macOS 26, rate 1): Samantha, and Fred of the older voices. No "sentence";
# `end` carries the last boundary's charIndex.
MAC_TEXT = 'Hello world. This is a test, stop-now, "quoted" (paren) 3.14 and 1,234 costs $5.50! Really?'
MAC_BOUNDARIES = ["word@0+5", "word@6+6", "word@13+4", "word@18+2", "word@21+1", "word@23+5", "word@29+9",
                  "word@39+8", "word@48+7", "word@56+4", "word@61+3", "word@65+5", "word@71+5", "word@77+6",
                  "word@84+7"]
MAC_CLASSIC_BOUNDARIES = ["word@0+5", "word@6+5", "word@11+1", "word@13+4", "word@18+2", "word@21+1",
                          "word@23+4", "word@27+1", "word@29+4", "word@34+3", "word@37+1", "word@40+6",
                          "word@48+1", "word@49+5", "word@54+1", "word@56+1", "word@57+1", "word@58+1",
                          "word@59+1", "word@61+3", "word@65+1", "word@66+1", "word@67+1", "word@68+1",
                          "word@69+1", "word@71+5", "word@78+1", "word@77+1", "word@79+1", "word@80+2",
                          "word@82+1", "word@84+6", "word@90+1"]
MAC_VOICES = {"urn:moz-tts:osx:com.apple.voice.": MAC_BOUNDARIES, "urn:moz-tts:osx:com.apple.speech.synthesis.voice.": MAC_CLASSIC_BOUNDARIES}


def elapsed_time_error(got) -> str:
    """Why the events' own clock disagrees with the page's, or "". `start` has elapsedTime 0 whenever it
    comes, so a voice with boundaries is read from the first of those."""
    first = got["events"][1 if len(got["events"]) > 2 else 0]
    last = got["events"][-1]
    seen, reported = last[1] - first[1], round((last[2] - first[2]) * 1000)
    if abs(seen - reported) <= got["lag"] + HOPS_MS:
        return ""
    return (f"{first[0]} to {last[0]} is {reported}ms by elapsedTime, but the page saw {seen}ms pass (voices loaded "
            f"in {got['loaded']}ms, speak() took {got['speakCall']}ms, the page's event loop lagged up to {got['lag']}ms)")


def kinds_of(got) -> list:
    return [kind for kind, *_ in got.get("events", [])]


async def main() -> int:
    failures = []
    for claimed, between in (("windows", WINDOWS_BOUNDARIES), ("linux", [])):
        got = await speak(claimed)
        print(f"  {claimed:8} {got}")
        if not got["voices"]:
            failures.append(f"claiming {claimed}: the page sees no voices, so nothing was tested")
            continue
        kinds = kinds_of(got)
        if kinds != ["start", *between, "end"]:
            failures.append(f"claiming {claimed}: expected {['start', *between, 'end']}, got {kinds}")
            continue
        spoken = got["events"][-1][1] - got["events"][0][1]
        if spoken < FLOOR_MS:
            failures.append(f"claiming {claimed}: end came {spoken}ms after start, sooner than the text takes to say")
        if error := elapsed_time_error(got):
            failures.append(f"claiming {claimed}: {error}")
    got = await speak("windows", STOCK_TEXT)
    print(f"  windows  {got}")
    kinds = kinds_of(got)
    if kinds != ["start", *STOCK_BOUNDARIES, "end"]:
        failures.append(f"claiming windows, {STOCK_TEXT!r}: expected {['start', *STOCK_BOUNDARIES, 'end']}, got {kinds}")
    elif got["events"][0][1] < 50:
        failures.append(f"claiming windows: start came {got['events'][0][1]}ms after speak(), SAPI's comes ~100ms later")
    for text, boundaries in WINDOWS_CASES.items():
        kinds = kinds_of(await speak("windows", text))
        print(f"  windows  {text!r}: {kinds}")
        if kinds != ["start", *boundaries, "end"]:
            failures.append(f"claiming windows, {text!r}: expected {['start', *boundaries, 'end']}, got {kinds}")
    # Nothing to say: every event is due at once. A voice that schedules one 0 ms ahead loses it and all after it,
    # which a busy machine also did to ordinary text.
    for claimed, uri in (("windows", None), ("linux", None), ("macos", next(iter(MAC_VOICES)))):
        kinds = kinds_of(await speak(claimed, "", uri))
        print(f"  {claimed:8} '': {kinds}")
        if kinds != ["start", "end"]:
            failures.append(f"claiming {claimed}, empty text: expected ['start', 'end'], got {kinds}")
    for text, (word, least) in WINDOWS_PAUSES.items():
        at = {kind: ms for kind, ms, _ in (await speak("windows", text)).get("events", [])}.get(word)
        print(f"  windows  {text!r}: {word} {at} ms after speak()")
        if at is None or at < least:
            failures.append(f"claiming windows, {text!r}: {word} came {at} ms after speak(), too soon for its pause ({least} ms)")
    for uri, boundaries in MAC_VOICES.items():
        got = await speak("macos", MAC_TEXT, uri)
        print(f"  macos    {got}")
        if got.get("missing"):
            failures.append(f"claiming macos: no voice starts with {uri}, so it was not tested")
            continue
        kinds = kinds_of(got)
        if kinds != ["start", *boundaries, "end"]:
            failures.append(f"claiming macos, {uri}: expected {['start', *boundaries, 'end']}, got {kinds}")
        elif got["events"][-1][1] < 8000:  # stock: 10.7 s (Samantha), 12.8 s (Fred)
            failures.append(f"claiming macos, {uri}: end came after {got['events'][-1][1]} ms, stock's after 11-13 s")
    for failure in failures:
        print(f"  FAIL: {failure}")
    if failures:
        return 1
    print("  PASS: start, each OS's own word boundaries, then end no sooner than the text takes, no error")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
