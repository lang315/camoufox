# Host parity: a Windows identity on a Linux host

The Linux build is meant to pass for Firefox on the OS it claims. Measured
against stock Firefox on Windows 10, Windows 11 and Linux, some answers still came from
the host. This lists each one, what a page reads, and how it is closed.

| Tell (before) | What the page read | Fix | Where |
|---|---|---|---|
| Math from the host's libm | `Math.sin/cos/tan/pow` differ from Windows 11 in the last bit (beta.40 against stock Firefox 158 on Windows 11 25H2: sin 345, cos 458, tan 753 of 33,386 inputs, about 1% of a million random ones; pow 10 of 27,249 and 398 of a million random) | the algorithms the Windows CRT uses (`javascript.options.use_ucrt_math`): for pow, Arm's optimized-routines pow (128-entry log table, 256-entry exp table, FMA in the log step), which Windows 11 24H2 and later ship; for sin/cos/tan, Cody-Waite and Payne-Hanek reduction with AMD LibM's kernels, and the CRT's NaN for an infinite argument. Tables generated from their definitions (`browser/scripts/gen-ucrt-math-tables.py`); checked bit for bit against outputs recorded from `ucrtbase.dll` (`browser/tests/ucrt-math/`) and from Windows Firefox | `windows-crt-math.patch`, launcher |
| GTK keyboard | Ctrl+Up in `<textarea>` moved up a line (Windows: line start); Alt+Backspace no undo; Shift+Delete with nothing selected did nothing; Ctrl+/ selected all; AltGr `keyCode` 225 (Windows: 18); Ctrl+Backspace on a rich-text selection deleted only the selection | `input:windowsKeyboard`: Windows' shortcut tables replace GTK's text bindings (native and the ones synthesized events get), AltGr reports Alt, Windows' caret style in HTML editors. Launch-wide; set it `false` to keep Linux behaviour. The tables, text bindings and AltGr are GTK code, so on a macOS host only the caret style changes | `windows-keyboard.patch`, launcher |
| Linux behaviour defaults | middle click pastes the primary selection, double-click selects no trailing space, instant fullscreen, GTK scrollbar clicks | Windows' defaults (`windowsBehaviourPrefs` in `launcher-constants.json`). Measured on stock Windows: `middlemouse.paste`, `general.autoScroll`, `eat_space_to_next_word`, the fullscreen transition. From Firefox 158's `all.js`, `firefox.js` and `StaticPrefList.yaml` only: `middlemouse.scrollbarPosition`, `ui.scrollToClick`, `slider.snapMultiplier`, `click_and_hold_track` | launcher |
| System colours and mouse behaviour with no desktop | headless or on a virtual display, `Highlight` was 51,153,255 or GTK's blue and `-moz-dialog` grey or GTK's (stock Windows 11: 0,120,212 and white); a drag started after 5 or 9 px (Windows: 4); headless, a click on the scrollbar track did nothing | `windowsLook` in `launcher-constants.json`, Windows 11 or 10 by the identity's fonts; a headful launch keeps the host's theme | launcher |
| Scrollbars from the host theme | a Windows 10 identity's classic scrollbars 12 px (GTK's); stock Windows 17 px | Windows' non-native scrollbars (`widget.non-native-theme.scrollbar.style` 4 or 5, following `ui.useOverlayScrollbars`) at Windows' size | launcher |
| Native line endings from the build | `new Blob(["a\nb"], {endings: "native"}).size` was 3 on the Linux build claiming Windows (stock Windows 159: 4, i.e. `"a\r\nb"`); `Selection.toString()` across `<p>x</p><p>y</p>` gave `"x\n\ny"` where Windows gives `"x\r\n\r\ny"` | both answered from the presented OS by `MaskConfig::NativeLineBreakIsCRLF()` instead of `#ifdef XP_WIN` / `NS_ULINEBREAK`; a Linux build claiming Windows reports CRLF, and a Windows build claiming macOS or Linux reports LF | `native-line-break.patch` |
| WebAuthn capabilities from the build | `PublicKeyCredential.getClientCapabilities()` answered `extension:largeBlob`, `hybridTransport`, `passkeyPlatformAuthenticator` and `userVerifyingPlatformAuthenticator` as false on a Linux build claiming Windows or macOS, where stock on those OSes answers true, and `extension:credentialProtectionPolicy` and `extension:enforceCredentialProtectionPolicy` as true on it claiming macOS, where stock answers false (daijro/camoufox#1124) | those six answered from the OS the page's context presents (`NavigatorManager::GetSpoofedOS()`) instead of the build's, and as the build does when no identity is presented; the other 11 keys unchanged | `webauthn-client-capabilities.patch` |

These apply only when the identity claims Windows and the host is not Windows;
on a Windows host the build already behaves this way. Every default yields to a
value the caller sets. Native line endings and the WebAuthn capabilities are
the exceptions in that they are answered from the presented OS in both
directions: a macOS or Linux identity reports LF even on a Windows host, and
its six capability keys are its own OS's on any build.

They are the browser's, not a context's: prefs and launch config set from the
OS the browser was launched with. On a browser launched as Windows, a context
created with `NewContext(os="macos")` still has Windows' math, keyboard,
behaviour and native line endings; on a browser launched as Linux, a Windows
context has Linux's. The WebAuthn capabilities differ: they follow each
context's own presented OS, so a Linux context on a Windows-launched browser
answers the six keys as Linux does, beside its own `navigator.platform`.
`NewContext` does not refuse that, because a launch without `os` draws its OS
from fpgen's mix, and a refusal would then come and go with the draw. Launch
with the `os` whose behaviour the contexts need, or one browser per OS.

**Font smoothing follows the launch in every direction.** Firefox has
`-moz-osx-font-smoothing` (and its `-webkit-font-smoothing` alias) on macOS
builds alone. The launchers set `layout.css.osx-font-smoothing.enabled` from the
claimed OS on every host, so a `macos` identity has it on Linux and Windows and
no other identity has it on a Mac (#884). It too is the browser's: a context of
another OS keeps the launch's answer.

**Default font sizes follow the launch in every direction.** A Linux build draws
monospace text at 12px for `x-western`, `x-cyrillic`, `x-unicode`, `el`, `ar` and
`he` where Windows and macOS builds draw 13px, and Thai text no smaller than 13px
where they stop at 10px. The launchers set those prefs from the claimed OS on
every host (#899). They too are the browser's: a context of another OS reads the
launch's sizes.

## Narrowed, not closed: the sign of a NaN made at run time

A NaN that the CPU makes, rather than one the engine writes as a constant, has the sign
that CPU gives it: x86-64 returns `0xfff8...` (the "real indefinite"), arm64 `0x7ff8...`.
Stock Windows Firefox runs on x86-64, so a Windows identity on an arm64 host
read `0x7ff8...` where Windows reads `0xfff8...`. A page sees it by storing the number
in a `Float64Array` and reading the same buffer through a `Uint32Array`. #381 holds the
first measurements and the design notes. It was measured on Apple silicon only; Linux arm64
(also a build target) uses the same instruction set and was not measured.

Since the CPU emulation (`cpu-vendor-estimates.patch`, upstream #1034), a Windows identity
claims an Intel or AMD CPU (`general.cpu_identity` 1 or 2), and the JIT and the
interpreter make x86's negative NaN. `%` is the exception: Windows Firefox's `fmod` is
the CRT's, which makes the positive NaN, so with `use_ucrt_math` on `NumberMod` returns
it (`windows-crt-math.patch`, #453).

**What was measured** (the probe is a list of expressions with run-time operands, read
interpreted and after a 30,000-iteration loop; high 16 bits of each result):

- macOS arm64 app of `main` (build run 41542471998, commit `1935b4a6`), launched through
  the Python launcher with `os="windows"` (`use_ucrt_math` on). Against stock Windows
  Firefox, 9 of 25 expressions match: `Math.sin/cos/tan(Infinity)` and
  `Math.pow(-8, 1/3)` (windows-crt-math), `x % 0`, `Infinity % 2`, `parseFloat("x")`,
  `Number("x")` and a literal `NaN`. The other 16 read `7ff8` where Windows reads
  `fff8`: `Math.sqrt` of a negative, `0 / 0`, `Infinity - Infinity`, `Infinity * 0`,
  `Math.log`, `log2`, `log10`, `log1p`, `acos`, `asin`, `acosh`, `atanh`, and
  `Math.pow(-2, ±0.5)`. The `%` rows and the controls are canonical NaNs by
  construction, so they agree on every host. `Math.pow(-2, ±0.5)` was fixed after this
  build by #317 (#382): the square-root shortcut now leaves a negative base to `ucrt_pow`.
- macOS arm64 app of this sync (build run 43456661774, head `403757cd`), launched through
  the Python launcher with `os="windows"`, once with the default CPU draw and once with
  `cpu={"manufacturer": "intel"}` (Intel/AMD `cpu_identity`); both read the same. The
  probe was a local scratch probe, not #381's, and was not run on stock Windows: the stock
  values compared here are the ones below, measured with #381's probe. `Infinity - Infinity`,
  `Infinity * 0`, `Math.log`, `log2`, `log10`, `log1p`, `acos`, `asin`, `acosh`, `atanh` and
  `Math.pow(-2, ±0.5)` read `fff8` interpreted and after the loop, and `0 / 0` reads `7ff8`
  interpreted and `fff8` after the loop, as stock Windows does. Two rows looked left (#453).
- macOS arm64 app of `main` (build run 44886770321, head `b3f08dbc`), `os="windows"`, three
  launches, #381's page read in the page's own script as on stock. `Math.sqrt(-1)` reads
  `fff8` interpreted and after the loop in all three, as stock 159.0 does; the scratch
  probe's hot `7ff8` recurs (2 of 3 launches) but stock 158.0.1 also read it in 1 of 3, so
  it is not a mismatch. `Infinity % 2` reads `fff8` interpreted, hot and as an interpreted
  literal, where stock 159.0, stock 158.0.1 in all three launches and the native x86
  Windows build read `7ff8`: a mismatch #1034 made, since `NumberMod` gave `fmod`'s NaN the
  sign of an invalid SSE operation. A Windows identity on a Linux x86 host read `fff8` too,
  from glibc's `fmod` (Tests run 45574357349). `windows-crt-math.patch` returns the positive
  NaN there, and the `windows-crt-math` guard reads the row cold and hot.
- macOS arm64 app of the #453 fix (build run 45577534661, head `769adc35`), `os="windows"`,
  three launches, #381's page. `Infinity % 2` reads `7ff8` interpreted, hot and as a literal
  both ways, in all three, as stock does. `Math.sqrt(-1)` after the loop read `7ff8` in 2 of
  3 launches on this page, so its variance does not depend on the probe.
- Stock Firefox 158.0.1 on a GitHub-hosted Windows x64 runner (run 41649632064, image
  `win25-vs2026 20261030.294.1`, three launches), and 159.0 (run 41640652457).

**Stock Windows is not one value.** An interpreted `0 / 0` reads `7ff8` and the same
expression after the loop reads `fff8`. In one of three 158.0.1 launches `Math.sqrt(-1)`
read `7ff8` after the loop, where the other two launches and 159.0 read `fff8`; the cause
was not found. With literal operands the optimizer folds, and 158.0.1 read `7ff8` for
`Infinity - Infinity` and `Infinity * 0` after the loop in all three launches where
159.0 read `fff8`. Camoufox's literal reads after the loop vary between launches too
(`Math.log(-1)`, `Math.pow(-2, -0.5)` and `Infinity * 0` read `fff8` in some of three and
`7ff8` in the others, build run 44886770321). A fix would aim at a set of values Windows
shows, not one.

**Why no chokepoint.** In a release build every path that writes a double to memory
stores its bits as they are: `js::SupportDifferentialTesting()` is `return false` outside
a DEBUG build (`js/src/util/DifferentialTesting.h:14-21`), and the `CanonicalizeNaN` calls
at the `DataView` and typed-array stores sit behind it (`js/src/builtin/DataViewObject.cpp:577-581`,
`js/src/jit/CacheIRCompiler.cpp:7716-7725`). A double becomes a canonical `7ff8` only when it
is boxed with `Value::setDouble` (`js/public/Value.h:584-588`); the interpreter's arithmetic
uses `setNumberAssumeCanonicalNaN`, which keeps the sign (`js/public/Value.h:725-732`,
`js/src/vm/Interpreter-inl.h:700`, `:716`, `:732`). The sign is therefore decided by how the
number was made: `NumberDiv` returns the canonical NaN for a zero divisor with a zero or
NaN dividend (`js/src/util/PortableMath.h:18-31`), `NumberMod` for any zero divisor
(`:33-37`), and the JIT divides in hardware (`js/src/jit/CacheIRCompiler.cpp:3392-3407`,
`js/src/jit/x86-shared/CodeGenerator-x86-shared.cpp:1809-1810`), which is why interpreted
and hot `0 / 0` differ. By the time a number reaches a store, which operation made it is
gone. Rewriting every NaN at a store would make a literal `NaN` and `Math.sqrt(-1)` read
alike, which Windows does not.

**The direction considered, and why it was not taken.** Return `fff8` where x86 does: when
an operation's result is NaN and neither operand is, in the interpreter's arithmetic, the
`Math` results, the arm64 JIT's double operations and the optimizer's constant folding, only
for a Windows identity on an arm64 host. It would also reproduce the `0 / 0` split. It
needs a patch to the JIT back end, which is carried across every Firefox upgrade, and it
would not reach WebAssembly or SIMD, float32 (x86's default is `0xffc00000`, arm64's
`0x7fc00000`), NaNs made inside Gecko's native code (Web Audio, WebGL), or the NaN a
NaN operand propagates (x86 and arm64 pick different operands). Its cost in speed was not
measured. The limit was documented instead; upstream's CPU emulation (#1034) later took
this direction for the JIT and the interpreter, keyed on the claimed CPU rather than on the
identity's OS (see above).

**Windows on ARM.** fpgen draws no Windows-on-ARM identity: in 3,000 draws with
`os="windows"` no GPU, platform or `oscpu` value named Adreno, Qualcomm, Snapdragon,
arm64 or aarch64. A real Windows-on-ARM host is a Windows host, so the launcher's
Windows-identity-on-another-host settings (`python/src/camoufox/utils.py:1589`) do not
apply to it.

## AltGr: what is left

On Windows, AltGr is Ctrl+Alt to the OS. Pressing it sends a ControlLeft
`WM_KEYDOWN` before the AltRight one (Firefox's `widget/windows/KeyboardLayout.cpp`
says so), so stock Firefox on Windows fires a `keydown` with `code`
`ControlLeft`, `key` `Control` and `ctrlKey` true, then one with `code`
`AltRight`, `key` `AltGraph` and `keyCode` 18. While AltGr is down on a layout
that has it, Firefox's `ModifierKeyState` sets only the AltGraph modifier, so
the AltGraph events and the characters typed with it carry `ctrlKey` and
`altKey` false, as they do here. (Chromium on Windows reports them true; Firefox
does not.)

This build fires the AltRight event with Windows' `keyCode` (18) but not the
ControlLeft events before and after it. Adding them means dispatching extra key
events from GTK's `KeymapWrapper`, which `GetDOMKeyCodeFromKeyPairs` cannot do,
and their order on release (ControlLeft before or after AltRight) has to be
recorded on Windows first. So a page that listens for the ControlLeft keydown
around AltGr can still tell. Pages see this only from a keyboard layout with
AltGr; a US layout has none.

## Reference data for the math

Both references were recorded on Windows; neither can be produced on Linux.
They come from one machine: Windows 11 25H2 (build 26200.9711) on an Intel
i9-11900H, which has FMA3, so the CRT takes its FMA3 paths.

- `browser/tests/ucrt-math/expected.u64.xz` is what `ucrtbase.dll`
  10.0.26100.9711 returns for every input in `inputs.py`, written by
  `record.py` with its provenance in `provenance.json`. It depends only on the
  CRT, not on Firefox.
- `browser/tests/playwright/patches/assets/windows-crt-math.json` is what stock
  Firefox 158.0 (the release build from archive.mozilla.org) returned on that
  machine for a sample of those inputs, cold, JIT-hot and constant-folded,
  written by `record_firefox.py`. The three paths agreed on every input;
  `check.py` checks that the sample is the one `record_firefox.py` draws and
  that each result there that comes from the CRT equals `expected.u64.xz`'s.

Every other `Math` function (exp, log and their variants, the inverse and
hyperbolic trig functions, cbrt, sqrt, atan2, hypot) uses fdlibm on Windows as
it does here; on 200,000 random inputs each, and on all three paths, they
matched stock Windows Firefox 158 bit for bit without any change.

Windows 10 and Windows 11 before 24H2 ship an older `ucrtbase.dll` (10.0.22621
and earlier) whose pow is AMD LibM's, not Arm's. Its results differ from the
24H2 pow in about 0.2% of the inputs in `inputs.py` (52 of 27,249). This build
returns the 24H2 results, so against a Windows 10 identity those pow results
are the newer Windows'. sin, cos and tan are the same in both.

Re-record on the pinned Firefox version when an update touches SpiderMonkey's
sin, cos, tan or `ecmaPow`, the JIT's paths to them, or constant folding, and
on a new Windows build when its `ucrtbase.dll` changes.

## CPU vendor: the estimate instructions in Skia and libopus

Unlike the rows above, this one is about the CPU, not the OS, and applies on
every host OS. Skia's raster pipeline uses RCPPS and RSQRTPS, x86's
reciprocal and reciprocal-square-root estimates, for the non-separable and
dodge/burn blend modes, perspective and matrix inversion. Both are specified
only to a relative error of 1.5 * 2^-12, and Intel and AMD meet that with
different tables, so a canvas drawn with those operations reads back
differently on the two vendors.

Measured over all 2^32 inputs (`browser/tests/cpu-estimates/`): an Intel Core
i7-12700H (Linux) and an i9-11900H (Windows 11) give the same bits; a Ryzen 7
9850X3D (Zen 5) and a Threadripper 7970X (Zen 4), both Linux, give the same
bits; Intel and AMD differ. Intel's rcp depends on the top 11 mantissa bits and
its rsqrt on the top 10, AMD's on 12 for both.

Stock Firefox 159.0, a 96x64 canvas with a gradient over a gradient, hashed
from `getImageData`: on the i9-11900H (Windows) and the Ryzen 9850X3D (Linux),
`source-over`, `multiply`, `screen` and `soft-light` agree, while `color-dodge`,
`color-burn`, `hue`, `saturation`, `color` and `luminosity` differ. The guard
`browser/tests/playwright/patches/cpu-vendor-estimates.py` carries this probe
and both vendors' values.

libopus's PVQ search (`celt/x86/vq_sse2.c`, the encoder) uses the same two
instructions, so an Opus stream encoded by the page also names the vendor:
WebCodecs' `AudioEncoder` (Opus, 64 kbit/s, mono, one second of a fixed
signal) gives one byte stream on the i7-12700H and the i9-11900H and another on
the Ryzen 9850X3D and the Threadripper 7970X (Firefox 158). MediaRecorder and
WebRTC encode with the same code. Decoding does not use the estimates.

`cpu-vendor-estimates.patch` adds `general.cpu_identity` (0 host, 1 Intel,
2 AMD, 3 ARM64). When it names the other x86 vendor, the two Skia functions compute
the estimate from the recorded table (`SkCpuEstimates.h`,
`SkCpuEstimateTables.h`, generated by `browser/scripts/gen-cpu-estimate-tables.py`)
lane by lane instead of with the instruction. libopus is linked into
libgkcodecs, which cannot read prefs, so Gecko hands it the same table
(`opus_mozilla_set_cpu_estimates`, `media/libopus/include/opus_cpu_estimates.h`)
just before it creates an encoder, in `OpusTrackEncoder` (MediaRecorder),
`FFmpegAudioEncoder` (WebCodecs) and WebRTC's `opus_interface.cc`. The emulation gives the other
vendor's bits for every input, special values included; `check.py` proves it
against the native instruction on the host's vendor and against the recorded
hashes for the other. When it names the host's
vendor, or is 0, Skia runs unchanged.

The launcher sets the pref from `cpu:arch` and `cpu:manufacturer`, which the
`cpu` option sets and the identity otherwise draws: ARM for an Apple GPU,
Intel for an Intel iGPU or any x86 Mac, AMD for a
Radeon APU's graphics, Intel for a hardwareConcurrency of 10, 14, 18, 22 or 28
(no AMD CPU reports those; Intel's hybrids do, e.g. the Core Ultra 5 125H's
18; a count never makes an ARM `cpu` x86), and otherwise 81.4% Intel, the Intel share among x86
CPUs in Firefox's hardware report (data.firefox.com, week of 2026-11-02:
Intel 76.86%, AMD 17.61%, Apple 5.04%). The report has no per-OS split;
Steam's survey puts AMD far higher, so the share is a choice, kept in
`launcher-constants.json` as `x86IntelShare`.

An AMD `cpu` on a host with one of the Intel-only counts is refused, not drawn: the
count is the host's, which a page measures with parallel workers, so a lower one
would contradict the machine (#498). With `pin_cpu_cores` the browser is pinned to the count
it reports, so the draw skips the Intel-only counts for an AMD `cpu` (#506).

On an Apple M4, stock Firefox 159 gives other values than x86-64 for every
Web Audio node, every canvas composite operation (source-over included, not
only the estimate-based ones), drawImage, filters and paths, the Opus and VP9
streams, the default NaN's sign bit (ARM's is positive), and 9 of 11
WebAssembly relaxed SIMD operations, under macOS and under Linux alike; Math,
DOMMatrix and layout agree with x86 on the same OS. With
`general.cpu_identity` 3 an x86-64 build computes what Firefox's aarch64 build
computes:

- Skia runs its NEON raster pipeline and blend kernels, executed lane for lane
  in C++ (`SkOpts_neonemu.cpp`, `SkNeonEmu.h`, `SkArmEstimates.h`).
- Web Audio mixes with the NEON engine (`AudioNodeEngineNeonEmu.cpp`), and its
  FFT runs ffvpx's aarch64 transform codelets (`tx_float_neonemu.c`).
- libopus runs its aarch64 CELT kernels and NEON inverse MDCT
  (`celt_neonemu.c`, `celt_tx_neonemu.c`), for encoding and decoding.
- The JIT and the interpreter make positive NaNs, and wasm relaxed SIMD gives
  ARMv8's lanes (`JS::SetEmulateArm64`).
- libvpx is built realtime-only for Linux and Windows arm64 (not macOS), which
  gives VP9 another bitstream and rejects VP8 with lookahead.
  `media.libvpx.realtime_only` makes that a runtime switch; the launcher sets
  it for an ARM Windows or Linux identity. libvpx's NEON code is otherwise
  bit-exact with x86.

The two translated ARM sources are generated from Firefox's aarch64 assembly by
`browser/scripts/a64toc.py`. The guard `cpu-vendor-estimates` runs the CPU probe
(`browser/tests/cpu-probe/`) with an ARM identity and compares every key on
which stock x86-64 and ARM64 Linux differ.

With `general.cpu_identity` 1 or 2, an aarch64 build computes what the
x86-64 build computes on an AVX2 and FMA core of that vendor:

- The x86 code paths are compiled for aarch64 against
  `third_party/simde/x86emu`, which stands in for `<immintrin.h>`: SIMDe's
  SSE, AVX2 and FMA intrinsics, with x86's negative default NaN, its NaN
  operand order and its out-of-range conversions (`x86emu.h`). Skia runs its
  SSE2, SSSE3 and AVX2 raster pipeline and blend kernels
  (`SkOpts_X86EmuTarget.h`, the `*_x86emu.cpp` files), with the vendor's
  estimate tables as on x86-64.
- Web Audio mixes as its SSE4.2 engine does, on NEON registers with the
  product rounded before each add (`AudioNodeEngineX86Emu.cpp`); the speex
  resampler runs its SSE path, and libopus its SSE CELT float kernels
  (`celt_x86emu.c`).
- ffvpx's FFT runs its x86-64 AVX2 and FMA3 assembly, translated to C
  (`tx_float_x86emu.c`) by `browser/scripts/x86toc.py`.
- The JIT and the interpreter make x86's negative default NaN (Math
  functions and constant folding included), and wasm relaxed SIMD gives the
  lanes SpiderMonkey's x64 backend gives (`JS::SetEmulateX86`).

What this does not cover:

- WebGL. Shaders run on the host's GPU or llvmpipe; an ARM identity on Linux
  claims llvmpipe, since no Linux ARM GPU is recorded yet.
- hardwareConcurrency and other CPU-shaped values do not yet follow the vendor.
