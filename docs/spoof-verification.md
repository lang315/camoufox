# Verifying spoofing claims: the evidence behind the lessons

Moved out of `CLAUDE.md`, which keeps the nine rules under the same numbers. The
text below is a record of what was measured at the time, on the versions it names:
check a code fact against the tree before you rely on it. Known to have changed since:

- Lesson 1: only `package-macos` leaves its own OS's fonts out; `package-windows`
  and `package-linux` bundle all three sets.
- Lesson 2: `FontFaceImpl::SetStatus` no longer consults `IsFontAllowed`, and
  `FontFace::Load()` is no longer rewritten to resolve immediately: it opens an
  `AutoFontListContext` of its own, so two entry points became three.
- Lesson 3: codepoint fallback is gated now, by `font-hijacker.patch` and
  `font-list-spoofing.patch`.
- Lesson 8: the Linux conf's generics now prefer Noto and DejaVu faces. A mac list
  refuses them, and so does a win list unless it is a recorded one with those fonts
  (`python/src/camoufox/font-lists.json`).

Lessons from the #44 fonts work and after, most of which produced green CI and
a wrong conclusion. They generalise; read them before asserting that a spoof is
safe, complete, or unreachable.

**1. Never assert a safety bound you have not read the code for.**
The #44 union-whitelist approach was chosen on the claim "host fonts are deleted
at startup, so a missed read path can only leak *bundled* fonts — a tell with a
known ceiling." That ceiling does not exist. `browser/Makefile`'s package targets
deliberately bundle every OS *except* the target's own (`package-macos:
--fonts windows linux`), because the host supplies its own. And upstream
`ApplyWhitelist()` filters by font *name*, not by origin. So a whitelist
containing all three OSes' names keeps the **host's real fonts** alive on native
Windows and macOS. The claim was plausible, repeated in a PR body, a plan
document and a shipped docstring, and never checked against `browser/Makefile`.

**2. "Unreachable" is a claim about ALL paths, not the one you looked at.**
`FontFaceImpl::SetStatus` consults `IsFontAllowed` with no `AutoFontListContext`
of its own. This was dismissed as unreachable after checking only
`FontFace::Load()` — which the fork rewrites to resolve immediately, so it
genuinely is safe. But CSS `@font-face` rules reach `SetStatus` through
`FontFaceSet::InsertRuleFontFace` during style flush, which is *not* wrapped.
On the beta.31 tree exactly two entry points carry an `AutoFontListContext`:
`FontFaceSet::Load` (`layout/style/FontFaceSet.cpp:137`, scope at `:152`) and
`FontFaceSet::Check` (`:182`, scope at `:195`). `FontFaceSet::Add` (`:250`) and
`FontFaceSet::InsertRuleFontFace` (`:391`) carry none, so whatever context the
CSS-rule path answers in, it is covered by measurement and not by a scope.
Enumerate the callers before declaring a path dead; "I checked the obvious one"
is not a reachability proof.

**3. A guard only answers the question it was asked.**
The #44 guard was genuinely well built — real tripwires, verified it could go
red, 16/16 green. It still could not see either bug above, for two structural
reasons: it runs on **Linux CI**, where `browser/bundle/fontconfig/linux/fonts.conf`
excludes host fonts so the host-leak is vacuous there; and it probes by **family
name**, so it never exercises codepoint fallback (`SystemFindFontForChar` /
`GlobalFontFallback`), which no patch gates. When a spoof is host- or
platform-sensitive, a Linux-only measurement is not evidence about Windows or
macOS. State what a guard cannot see, next to what it proves.

**4. A reference is only a control if it is guaranteed to differ.**
This one cost more than the other three combined. Six times in the #44 fonts
work, and once since, an arm was scored against a reference that could equal
the value under test, and every time the result looked like a finding:

- CSS `@font-face` compared against `document.fonts` keyed by bare family name,
  while `FontFace.family` serialises *with* quotes, so every face read `error`.
- Two CJK faces were assumed to have different advances; both are full-width, so
  the widths agreed no matter which font resolved.
- A context's own `monospace`/`sans-serif` refs were used as the "nothing
  rendered" floor for U+FFFD — but those generics resolve *within* that
  context's allowed list, which covers U+FFFD, so a correct resolution read as
  tofu. Three investigations were declared invalid on that.
- A worker's font widths were compared against a main-thread baseline. Cross
  thread, and `GetDefaultGeneric` special-cases workers, so a false red would
  have printed identically to a real one.
- A `window.__x` global set by an init script was read back with
  `page.evaluate()`, which runs in an **isolated world** — the fork's own core
  feature, guarded by the first step of the same workflow. It reported "absent"
  for every context including the first of a fresh launch.
- The same instrumentation, once fixed, read the **second** init-script
  invocation. Playwright runs init scripts on every navigation and `new_page()`
  lands on `about:blank` first, so a one-shot setter is already consumed by the
  time the probe navigates. That produced, and I published, a false conclusion
  that the entire per-context mechanism had never run.
- The Composite revert (cd6b4c0) matched smoke's guard in page, viewport and
  duration, and ran Playwright 1.62 where the guard pins 1.55. Those versions
  take different Juggler recording paths (`Page.startScreencast` against
  `Browser.setVideoRecordingOptions`), so the "same axis" table compared two
  mechanisms, and main shipped empty videos for Playwright <=1.57 until #136.
  The client library's version is part of what a measurement is about.

The general form: **a cross-thread, cross-process, cross-world or cross-context
reference is not a control unless something establishes that the two sides are
comparable.** Before trusting a red or a green, state what would produce it
*wrongly* and show that did not happen. Three of the #44 six were caught only by
contradiction with a fact already known to be true — not by the result looking
wrong.

**5. The font gate fails open, by construction — for the per-context half.**
The full text and the measurements are in
[`fonts-gating.md`](fonts-gating.md#the-per-context-gate-fails-open-lesson-5).

**6. Read the state back before you name it.**
Three times in one day of the #44 work, a specific detail was asserted without
reading it: a commit sha quoted from memory that existed nowhere in the repo
(twice), a claim that a file "no longer appears" in rehearsal output that had
been truncated with `tail` before the filename lines, and a duplicate 90-minute
build dispatched because a subagent's idle notification was read as "has not
acted" instead of checking the run list. None changed a conclusion, but two went
into commit messages on a pushed branch and one wasted a build.

The cost here is asymmetric: reading back a sha, an output tail, or a run list
takes seconds, and this repo's feedback loops are 40-95 minutes. Anything that
goes into a commit message, an issue, or a PR body is a claim someone will act
on later — check it against the actual state rather than against what you
remember doing.

**7. A platform subclass can answer above the base-class gate.**
The #83 leak (one context rendering another context's allow/deny pattern) was
`gfxFcPlatformFontList::mFcSubstituteCache`: a process-global memo of family
name → resolved family, consulted in its `FindAndAddFamiliesLocked` override
(beta.31 pristine `gfxFcPlatformFontList.cpp:2437`) *before*
the call reaches the base `gfxPlatformFontList::FindAndAddFamiliesLocked` where
`CamouIsFontAllowed` sits. The recon had declared "no cache above the gate"
after reading only the base class. Whichever context populated the memo first
answered for every context after it, negatives included. Fixed on
`fix/fonts-round2` (PR #93) by keying the memo and `mGenericMappings` on the
context id and flushing both from `FontListManager::SetFontList`; since #188,
every other process flushes them from `FontListManager::OnFontListStored`. When a gate
lives in a base class, grep every platform subclass (`gfxFcPlatformFontList`,
`gfxDWriteFontList`, `gfxMacPlatformFontList`) for an early return on the same
lookup before calling the gate complete.

**8. Measure the font universe that ships, not the one the runner has.**
For two rounds the smoke guard launched with the GitHub runner's own fontconfig,
so every font measurement was taken in a universe that also held Ubuntu's host
fonts — one no Camoufox ships. Four published findings came out of that. The unidentified face
in #88, `375.70001220703125` px, and #92's monospace-on-a-proportional-face are
both DejaVu Sans, a host font; so is the U+FFFD width `49.2166` in run
34431222344. And bundled `Geneva.ttf` passed arm (b) twice: confined to the
bundle it measures exactly the absent-family reference (width 1333, pixel
checksum 2482840822) and does not render at all, so the two greens were the
wrong answer — that is #95. Setting `FONTCONFIG_FILE` the way
`python/src/camoufox/utils.py:_generate_fontconfig` does changed the premise of
four arms and one number in every table, and cost nine Phase 0 smoke runs to
re-baseline. It also introduced its own blind spot, which has to be stated with
the result: the guard pins the **Linux** conf, whose generics alias to
Tinos/Arimo/Cousine and are refused under a mac or win list, while a shipped
session picks the conf by the **spoofed** OS and gets generics its list allows.
The rule: before a font measurement is evidence, say which font universe it was
taken in, and check that it is the one the product ships.

**9. A log is not a measurement until you know which binary produced it.**
Three published claims in the #95/#97/#44 pass were each overturned by a single
readback, and all had one shape: the number was right and what it was *about* was
assumed. A checksum "moved under this patch" when the earlier run had consumed a
build of a different branch carrying two other PRs' browser code; a control that
showed the *probe* was comparable across runs was offered as if it showed the
*binaries* differed only by the patch; and an independence argument read as being
about a build without an unmerged patch that every run in fact carried.

- **Resolve every run id to its build, and that build's branch, before quoting it.**
- **Say which comparability a control establishes** — the probe's, or the
  binaries'. Lesson 4 says a reference must be guaranteed to differ; this is its
  other half: it must also be guaranteed to be about the same thing.
- **Grep the arms you did not change.** The highest-value finding in that review
  came out of logs already on disk.
- **Name the launcher too.** The same binary read a font universe of 318 under
  upstream's launcher and 319 under this fork's (#278): the fork's `utils.py`
  sets `font.name-list.*` prefs upstream lacks. A count compared across runs is
  about the binary *and* the launcher that configured it.

*Corollary, about guards.* In a long single-step guard, register a failing check
(`tripwires.append`, triaged at the end of the step) and never assert in place: an
inline assert decides that every arm below it is worth less than an early exit,
and on a control build it erases exactly the readings the control run exists to
capture. The shape recurs — check for it whenever adding a check.
