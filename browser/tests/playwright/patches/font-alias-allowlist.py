r"""
A family the identity's font list leaves out stays missing on Linux, alias or not (#790).

The bundled fontconfig/linux/fonts.conf aliases names as Ubuntu does (Century -> C059,
MS Gothic -> Noto Sans Mono CJK JP), and Gecko follows them. The font
list was asked about the family fontconfig substituted, not the one the page named,
so every alias of a listed family rendered, and a page saw a font the identity does
not claim. font-substitutes-gate.patch asks about the named family first.

21 names are answered for a context that claims Windows, such as "MS Shell Dlg 2", the font
of buttons and fields, and "Arial CE" (#897). They are registry substitutions there, not
families, so no font list holds them, and stock Windows Firefox answers them for a page too.

More are let through for one that claims Linux. Seven are the generics fontconfig aliases,
when a page quotes them ("monospace"): stock Firefox 162.0.2 in an Ubuntu 24.04 container
draws each as the bare generic, and the other generics' names not at all. The rest are the
aliases no OS's lists name (ITC Bookman), which it draws too. Both still need a family the
list names.

Arms:
  - a Linux launch that lists the aliases renders them (the probe can see them), and
    draws each CJK alias as the family it names;
  - a context of that launch, and the default context (id 0, where the context's own
    list is not asked) of a second launch, that list only the targets do not, but do
    render the ones no OS lists, unless the target is missing too;
  - the browser's own window, in that second launch, still follows the aliases;
  - a context of a Linux launch, drawn for Linux too, draws every font it claims: it has
    the launch's list, because the browser loads no other family;
  - a Windows launch draws a button in Tahoma, and not in the default font;
  - each name Windows substitutes draws there as its substitute, and as no local() font;
  - a macOS context and a Linux one of that launch, whose lists hold substitutes, are refused them;
  - quoted generics: the seven draw as the bare generic for a Linux launch and a short list,
    and no other does; a Windows and a macOS claim draw none, nor sans, mono and sans serif
    without quotes, which only Linux has. A Linux context of a Windows launch reads that
    launch's fonts.conf, which gives monospace and cursive to Windows families, so those two
    are not judged there (docs/fonts-gating.md). A page's own web font of such a name still draws.

Linux only: no other platform's build asks fontconfig.

    python browser/tests/playwright/patches/font-alias-allowlist.py
"""

import asyncio
import json
import sys
import tempfile
import xml.etree.ElementTree as ET
from importlib.resources import files
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import (  # noqa: E402
    Marionette, check, free_port, launch_kwargs, marionette_args, marionette_env, resolve_binary)

GENERICS = {"serif", "sans-serif", "sans serif", "sans", "monospace", "mono", "cursive", "fantasy",
            "system-ui", "emoji", "math"}
DIALOG_FONT = "MS Shell Dlg 2"
# What stock Firefox 159 draws on Windows Server 2022 and 2025 and on Windows 11 for each name of
# their FontSubstitutes registry key that no recorded font list holds.
SUBSTITUTES = {
    "Arabic Transparent": "Arial", "Helv": "Microsoft Sans Serif", "MS Shell Dlg": "Microsoft Sans Serif",
    DIALOG_FONT: "Tahoma", "Tahoma Armenian": "Tahoma", "Tms Rmn": "Times New Roman",
    **{f"{family} {charset}": family for family in ("Arial", "Courier New", "Times New Roman")
       for charset in ("Baltic", "CE", "CYR", "Greek", "TUR")}}
# In the same key, but its substitute is no family: stock draws nothing for it.
NO_SUBSTITUTE = "Arabic Transparent Bold"
# Quoted name -> the bare generic stock Firefox on Ubuntu draws it as.
QUOTED = {"serif": "serif", "sans-serif": "sans-serif", "sans serif": "sans-serif", "sans": "sans-serif",
          "monospace": "monospace", "mono": "monospace", "cursive": "cursive"}
UNQUOTED_ONLY = ["fantasy", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded",
                 "emoji", "math", "fangsong"]
# Names Firefox itself turns into a generic on Linux only, quoted or not.
LINUX_NAMES = ["mono", "sans", "sans serif"]

SIGNATURE = """
  const ctx = document.createElementNS('http://www.w3.org/1999/xhtml', 'canvas').getContext('2d');
  const sig = font => {
    ctx.font = font;
    const m = ctx.measureText('mmmmmmmmmmlliWWWWWWWWWW');
    return [m.width, m.fontBoundingBoxAscent, m.fontBoundingBoxDescent].join();
  };"""
# A family is present when either fallback's metrics move.
PROBE = f"(fonts) => {{{SIGNATURE}" + """
  const bases = ['monospace', 'sans-serif'].map(g => [g, sig(`72px ${g}`)]);
  return fonts.filter(f => bases.some(([g, b]) => sig(`72px "${f}", ${g}`) !== b));
}"""

# The pairs whose alias does not draw as its target.
DIFFER = f"(pairs) => {{{SIGNATURE}" + """
  return pairs.filter(([a, t]) => sig(`72px "${a}", serif`) !== sig(`72px "${t}", serif`));
}"""

# The quoted names that draw a face of their own, and those that draw as the bare generic.
QUOTED_PROBE = f"([names, quoted]) => {{{SIGNATURE}" + """
  const bases = ['monospace', 'sans-serif'].map(g => [g, sig(`72px ${g}`)]);
  return {
    drawn: names.filter(n => bases.some(([g, b]) => sig(`72px "${n}", ${g}`) !== b)),
    same: Object.entries(quoted).filter(([n, g]) =>
      ['monospace', 'sans-serif'].every(f => sig(`72px "${n}", ${f}`) === sig(`72px ${g}`))).map(([n]) => n),
  };
}"""

# Bare names that draw something other than either fallback.
BARE_PROBE = f"(names) => {{{SIGNATURE}" + """
  return names.filter(n => ['monospace', 'sans-serif'].some(g => sig(`72px ${n}, ${g}`) !== sig(`72px ${g}`)));
}"""

# The names local() loads.
LOCAL = """async names => {
  const loads = n => new FontFace('probe', `local("${n}")`).load().then(() => true, () => false);
  const loaded = await Promise.all(names.map(loads));
  return names.filter((_, i) => loaded[i]);
}"""

BUTTON = """() => {
  const width = (tag, family) => {
    const el = document.createElement(tag);
    const text = document.createElement('span');
    text.textContent = 'mmmmmmmmmmlliWWWWWWWWWW';
    el.append(text);
    // One left edge for both: a width is a difference of two float edges, so it varies with the position.
    el.style.cssText = 'position: absolute; left: 0; padding: 0; border: 0; font-size: 40px';
    if (family) el.style.fontFamily = family;
    document.body.append(el);
    const got = text.getBoundingClientRect().width;
    el.remove();
    return got;
  };
  const button = document.body.appendChild(document.createElement('button'));
  return {
    platform: navigator.platform,
    family: getComputedStyle(button).fontFamily,
    button: width('button'),
    tahoma: width('div', 'Tahoma'),
    missing: width('div', '"No Such Family"'),
  };
}"""


# The names a page's own web font, cut from Tahoma, does not draw, quoted or not.
WEB_FONT = f"async (names) => {{{SIGNATURE}" + """
  for (const n of names) document.fonts.add(await new FontFace(n, 'local("Tahoma")').load());
  const tahoma = sig('72px Tahoma');
  return names.flatMap(n => [`"${n}"`, n]).filter(f =>
    ['serif', 'monospace'].some(g => sig(`72px ${f}, ${g}`) !== tahoma || sig(`72px ${g}`) === tahoma));
}"""


async def quoted_generics(failures, label, page, linux, unjudged=()):
    got = await page.evaluate(QUOTED_PROBE, [[*QUOTED, *UNQUOTED_ONLY], QUOTED])
    drawn, same = (sorted(set(got[k]) - set(unjudged)) for k in ("drawn", "same"))
    expected = sorted(set(QUOTED) - set(unjudged))
    check(failures, f"{label}: quoted generics that draw", drawn, expected if linux else [])
    if linux:
        check(failures, f"{label}: quoted generics that draw as the bare one", same, expected)
    else:
        check(failures, f"{label}: which of the bare names Linux alone has draw, next to sans-serif",
              await page.evaluate(BARE_PROBE, [*LINUX_NAMES, "sans-serif"]), ["sans-serif"])


def aliases(reportable):
    """(alias, target) for each alias whose name and target the launcher can report."""
    conf = resolve_binary().parent / "fontconfig" / "linux" / "fonts.conf"
    out = set()
    for alias in ET.parse(conf).getroot().iter("alias"):
        name = alias.findtext("family", "").strip()
        target = alias.findtext("accept/family", "").strip()
        if name.lower() not in GENERICS and target in reportable and (
                alias.get("binding") == "same" or name in reportable):
            out.add((name, target))
    return sorted(out)


async def linux_context(browser, fonts):
    """A page of a Linux context whose own list is `fonts`."""
    from camoufox.fingerprints import generate_context_fingerprint

    identity = generate_context_fingerprint(os="linux", config_overrides={"fonts": fonts})
    context = await browser.new_context(**identity["context_options"])
    await context.add_init_script(identity["init_script"])
    return await context.new_page()


async def linux_arms(failures):
    from camoufox.async_api import AsyncCamoufox

    fonts = json.loads(files("camoufox").joinpath("fonts.json").read_text(encoding="utf-8"))
    reportable = set(fonts["lin"])
    found = aliases(reportable)
    names = {name for name, _ in found}
    listed_somewhere = {name.lower() for pool in fonts.values() for name in pool}
    unlisted = {name for name in names if name.lower() not in listed_somewhere}
    cjk = [[name, target] for name, target in found if "CJK" in target]
    targets = sorted({target for _, target in found} - names)
    targets_only = sorted(reportable - names)
    print(f"  {len(names)} aliases of {len(targets)} listed families, {len(cjk)} of them CJK ones, "
          f"{len(unlisted)} in no OS's lists")
    check(failures, "CJK aliases", len(cjk), 8)

    async def probe(label, page, aliases_listed):
        await page.goto("about:blank")
        seen = set(await page.evaluate(PROBE, sorted(names)))
        check(failures, f"{label}: the families the aliases name", sorted(set(targets) - set(
            await page.evaluate(PROBE, targets))), [])
        if aliases_listed:
            check(failures, f"{label}: at least 10 listed aliases render", len(seen) >= 10, True)
            check(failures, f"{label}: CJK aliases that do not draw as their family",
                  await page.evaluate(DIFFER, cjk), [])
        else:
            check(failures, f"{label}: aliases some OS lists that render", sorted(seen - unlisted), [])
            check(failures, f"{label}: aliases no OS lists that do not", sorted(unlisted - seen), [])
        await quoted_generics(failures, label, page, linux=True)

    def in_browser_window(port):
        session = Marionette(port)
        try:
            return session.js(f"return ({PROBE})({json.dumps(sorted(names))});")
        finally:
            session.close()

    async with AsyncCamoufox(**launch_kwargs(os="linux", fonts=sorted(reportable | names), custom_fonts_only=True,
                                             i_know_what_im_doing=True)) as browser:
        await probe("a launch that lists the aliases", await browser.new_page(), True)
        await probe("a context that does not", await linux_context(browser, targets_only), False)
        page = await linux_context(browser, [f for f in targets_only if f != "URW Bookman"])
        check(failures, "a context without URW Bookman: which of its alias and URW Gothic's render",
              await page.evaluate(PROBE, ["ITC Bookman", "ITC Avant Garde Gothic"]), ["ITC Avant Garde Gothic"])

    port = free_port()
    with tempfile.TemporaryDirectory(prefix="font-alias-", ignore_cleanup_errors=True) as profile:
        async with AsyncCamoufox(**launch_kwargs(
            os="linux", fonts=targets_only, custom_fonts_only=True, i_know_what_im_doing=True,
            persistent_context=True, user_data_dir=profile, args=marionette_args(), env=marionette_env(),
            firefox_user_prefs={"marionette.port": port},
        )) as context:
            await probe("the default context of a launch that does not", await context.new_page(), False)
            seen = await asyncio.to_thread(in_browser_window, port)
            check(failures, "that launch's own window: at least 10 aliases render", len(seen) >= 10, True)


async def own_os_context(failures):
    from camoufox import async_api

    lists = json.loads(files("camoufox").joinpath("font-lists.json").read_text(encoding="utf-8"))["lin"]
    # The shortest list: nearly every other one names a family it lacks.
    launched = min((entry["fonts"] for entry in lists), key=len)
    claims = []
    generate = async_api.generate_context_fingerprint

    def recorded(**kwargs):
        fp = generate(**kwargs)
        claims.append(fp["config"]["fonts"])
        return fp

    with mock.patch.object(async_api, "generate_context_fingerprint", recorded):
        async with async_api.AsyncCamoufox(**launch_kwargs(
                os="linux", config={"fonts": launched}, i_know_what_im_doing=True)) as browser:
            context = await async_api.AsyncNewContext(browser, os="linux")
            page = await context.new_page()
            await page.set_content("<!doctype html><body></body>")
            drawn = await page.evaluate(PROBE, [*claims[0], "No Such Family"])
    check(failures, "a Linux context of a Linux launch: the fonts it claims that do not draw",
          sorted(set(claims[0]) - set(drawn)), [])
    check(failures, "a font no one has draws there", "No Such Family" in drawn, False)


async def windows_arms(failures):
    from camoufox.async_api import AsyncCamoufox, AsyncNewContext

    # The commonest list of each OS, not a drawn one. A Linux context of a Windows launch draws a bare
    # generic in Noto where both lists have it, but a quoted one in what Windows' fonts.conf says.
    lists = json.loads(files("camoufox").joinpath("font-lists.json").read_text(encoding="utf-8"))
    windows, linux = lists["win"][0]["fonts"], lists["lin"][0]["fonts"]
    async with AsyncCamoufox(**launch_kwargs(os="windows", config={"fonts": windows}, canvas_noise=True,
                                             i_know_what_im_doing=True)) as browser:
        page = await browser.new_page()
        await page.set_content("<!doctype html><body></body>")
        got = await page.evaluate(BUTTON)
        print(f"  Windows launch: {got}")
        # An unquoted name's computed value escapes the lone digit.
        check(failures, "Windows: the button's family", got["family"].replace("\\32 ", "2"), DIALOG_FONT)
        check(failures, "Windows: the button's text is Tahoma's width", got["button"], got["tahoma"])
        check(failures, "Windows: Tahoma is not the default font", got["tahoma"] != got["missing"], True)
        check(failures, "Windows: the names it substitutes that draw",
              await page.evaluate(PROBE, [*SUBSTITUTES, NO_SUBSTITUTE]), list(SUBSTITUTES))
        check(failures, "Windows: those that do not draw as their substitute",
              await page.evaluate(DIFFER, list(SUBSTITUTES.items())), [])
        check(failures, "Windows: what of them and Tahoma local() loads",
              await page.evaluate(LOCAL, [*SUBSTITUTES, "Tahoma"]), ["Tahoma"])

        await quoted_generics(failures, "a Windows launch", page, linux=False)
        check(failures, "a Windows launch: Linux's names a page's web font of that name does not draw",
              await page.evaluate(WEB_FONT, LINUX_NAMES), [])
        context = await AsyncNewContext(browser, os="macos")
        page = await context.new_page()
        await page.set_content("<!doctype html><body></body>")
        await quoted_generics(failures, "a macOS context of it", page, linux=False)
        check(failures, "a macOS context of it: what of Tahoma and the names Windows substitutes draws",
              await page.evaluate(PROBE, ["Tahoma", *SUBSTITUTES]), ["Tahoma"])

        page = await linux_context(browser, linux)
        await page.set_content("<!doctype html><body></body>")
        await quoted_generics(failures, "a Linux context of it", page, linux=True, unjudged=("cursive", "monospace"))

        page = await linux_context(browser, ["Tahoma", "Arial"])
        await page.set_content("<!doctype html><body></body>")
        check(failures, "the context claims Linux", (await page.evaluate("navigator.platform")).split()[0], "Linux")
        check(failures, "Linux context: what of Tahoma and the names Windows substitutes it sees",
              await page.evaluate(PROBE, ["Tahoma", *SUBSTITUTES]), ["Tahoma"])


async def main() -> int:
    failures = []
    await linux_arms(failures)
    await own_os_context(failures)
    await windows_arms(failures)
    if failures:
        print(f"FAIL: {len(failures)} checks: {failures}")
        return 1
    print("PASS: an alias some OS lists renders only for a list that claims it, and the names Windows substitutes render on Windows")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
