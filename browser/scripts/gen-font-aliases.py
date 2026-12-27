#!/usr/bin/env python3
"""Generate browser/additions/camoucfg/FontAliasesLinux.hpp (#325).

fontconfig answers a Linux identity's named lookups through the aliases in
browser/bundle/fontconfig/linux/fonts.conf: Helvetica becomes Nimbus Sans,
Arial becomes Arimo and then Liberation Sans. DirectWrite and CoreText have no
fontconfig, so a Linux claim on a Windows or macOS host would draw the flat
package's Apple and Microsoft faces for those names instead. The header is the
conf's answer, written down once, for the browser to apply.

The chain for a name is read the way gfxFcPlatformFontList::FindAndAddFamiliesLocked
reads it: FcConfigSubstitute on the pattern [name, sentinel], every family
before the sentinel (gfxFcPlatformFontList.cpp:2564-2608 at
FIREFOX_158_0_1_RELEASE). Only names that no Linux face carries are listed: those
the Linux fonts.json pool can report, and those marked `unlisted`, which no font
list names although stock Firefox on Ubuntu draws them (#790). Each target must be
a family the Linux groups ship.

The same header also carries the chain of each CSS generic (serif, sans-serif,
monospace, cursive) for a Latin page (#333). gfxFcPlatformFontList::FindGenericFamilies
asks FcFontSort for a pattern of [generic, scalable, lang] and keeps the first
max_generic_substitutions families it can find (gfxFcPlatformFontList.cpp:2791-2896
at FIREFOX_158_0_1_RELEASE), so a Linux claim on any host walks the same list. The Latin chains keep the first three
faces, then the Liberation family of the generic, for a recorded font list with none of the three. For the lang groups in LANG_GROUPS (#389, #395) the header carries the faces in FcFontSort
order, LANG_DEPTH of them, because the browser takes the first one an identity's list
admits and a group's leading faces (Cascadia Code, Kozuka Mincho Pr6N) are not all in
every list. The other lang groups keep the Latin chain.

Needs a Linux machine with fontconfig and a staged bundle (fonts/ and
fontconfig/linux/ beside camoufox-bin):

    python3 browser/scripts/gen-font-aliases.py --bin-dir dist/bin
    python3 browser/scripts/gen-font-aliases.py --bin-dir dist/bin --check

--check compares the header with what the bundle produces and exits non-zero
on any difference.
"""

import argparse
import difflib
import importlib.util
import json
import os
import re
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
HEADER = REPO / "browser" / "additions" / "camoucfg" / "FontAliasesLinux.hpp"
SENTINEL = "zzcamousentinel"
GENERICS = ("serif", "sans-serif", "monospace", "cursive")
# gfx.font_rendering.fontconfig.max_generic_substitutions in modules/libpref/init/StaticPrefList.yaml
# at FIREFOX_158_0_1_RELEASE.
GENERIC_LIMIT = 3
# What a generic draws in for a recorded font list with none of its first faces: each of those lists has
# all three Liberation families, which the browser still asks the list about.
LIBERATION = {"serif": "liberation serif", "sans-serif": "liberation sans", "monospace": "liberation mono"}
# The lang groups whose generics fontconfig answers differently from the Latin ones (#389, #395), each
# with the `lang` the browser hands fontconfig for it: gfxFcPlatformFontList::GetSampleLangForGroup at
# FIREFOX_158_0_1_RELEASE gives the MozLangGroups language for an x-* group and the group's own name for
# any other. A page language reaches its group through nsLanguageAtomService (its likely script), so
# `vi`, `tr` and `ru` are x-western and x-cyrillic and keep the Latin chain, and x-math is left out: it is
# asked for the `math` family, which is not one of the four generics measured here. A group not listed
# keeps the Latin chain.
LANG_GROUPS = {
    "ja": "ja", "ko": "ko", "zh-cn": "zh-cn", "zh-tw": "zh-tw", "zh-hk": "zh-hk", "ar": "ar",
    "he": "he", "th": "th",
    "x-devanagari": "hi", "x-tamil": "ta", "x-armn": "hy", "x-beng": "bn", "x-cans": "iu", "x-ethi": "am",
    "x-geor": "ka", "x-gujr": "gu", "x-guru": "pa", "x-khmr": "km", "x-knda": "kn", "x-mlym": "ml",
    "x-orya": "or", "x-sinh": "si", "x-telu": "te", "x-tibt": "bo",
}
# Faces kept per group. The browser takes the first one its gates admit, so a short list would let an identity
# whose mask lacks the leading faces fall to the Latin rows while the conf names more.
LANG_DEPTH = 12

_spec = importlib.util.spec_from_file_location("verify_fonts", HERE / "verify-fonts.py")
verify_fonts = importlib.util.module_from_spec(_spec)
sys.path.insert(0, str(HERE))
_spec.loader.exec_module(verify_fonts)
font_key = verify_fonts.font_key


def families(conf, *args):
    """Keys of the family names printed one per line by an fc-* tool."""
    out = verify_fonts.fc([*args], conf)
    return [font_key(fam.strip()) for line in out.splitlines() for fam in line.split(",") if fam.strip()]


# The generics stock Firefox on Ubuntu 24.04 draws when a page quotes them (font-family: "monospace"):
# fontconfig rewrites them like any alias, and no font list names them (#790).
QUOTED_GENERICS = ("cursive", "mono", "monospace", "sans", "sans serif", "sans-serif", "serif")


def unlisted_aliases(conf, pools):
    """The conf's aliases that no OS's pool names and that become a family the Linux pool does.

    A font list cannot say whether its machine has such a name, because the
    recorder never saw one with it. Stock Firefox on Ubuntu 22.04 and 24.04 draws each.
    """
    claimed = {font_key(n) for pool in pools.values() for n in pool}
    linux = {font_key(n) for n in pools["lin"]}
    names = {font_key(n) for n in verify_fonts.conf_alias_elements(Path(conf).read_text(encoding="utf-8"))}
    return {n for n in names - claimed - set(verify_fonts.GENERICS) if linux.intersection(substituted(conf, n))}


def substituted(conf, name):
    """The families fontconfig puts in front of the sentinel for `name`, itself included."""
    pattern = f"{verify_fonts.fc_pattern(name)},{SENTINEL}"
    chain = families(conf, "fc-pattern", "-c", "-f", "%{family}\n", pattern)
    if SENTINEL not in chain:
        raise SystemExit(f"fontconfig dropped the sentinel from {pattern!r}: {chain}")
    return chain[: chain.index(SENTINEL)]


def generic_chain(conf, generic, shipped):
    """The shipped families FcFontSort ranks for `generic` on a Latin page, as Firefox reads them."""
    pattern = f"{verify_fonts.fc_pattern(generic)}:scalable=true:lang=en"
    out = verify_fonts.fc(["fc-match", "-s", "-f", "%{family[0]}\t%{lang}\n", pattern], conf)
    ranked = {}
    for line in out.splitlines():
        family, _, langs = line.partition("\t")
        ranked.setdefault(font_key(family.strip()), langs.split("|"))
    chain = [f for f in ranked if f in shipped][:GENERIC_LIMIT]
    # FindGenericFamilies cuts the list to its first entry when no face in it carries the lang.
    if not any("en" in ranked[f] for f in chain):
        raise SystemExit(f"no {generic} face in {chain} covers en: Firefox would keep only the first")
    if generic in LIBERATION:
        if LIBERATION[generic] not in shipped:
            raise SystemExit(f"{LIBERATION[generic]} is not shipped")
        chain.append(LIBERATION[generic])
    return chain


def lang_chain(conf, generic, lang, shipped):
    """The shipped families FcFontSort ranks for `generic` on a page in `lang`, best first."""
    pattern = f"{verify_fonts.fc_pattern(generic)}:scalable=true:lang={lang}"
    out = verify_fonts.fc(["fc-match", "-s", "-f", "%{family[0]}\n", pattern], conf)
    ranked = list(dict.fromkeys(font_key(f.strip()) for f in out.splitlines()))
    return [f for f in ranked if f in shipped][:LANG_DEPTH]


def build(bin_dir):
    sys.path.insert(0, str(REPO / "python" / "src"))
    from camoufox.utils import _generate_fontconfig

    bin_dir = Path(bin_dir).resolve()
    conf = _generate_fontconfig(str(bin_dir / "fontconfig" / "linux"), path=bin_dir / "camoufox-bin", os_dir="linux")

    shipped = set(families(conf, "fc-list", "--format", "%{family}\n"))
    # Firefox's own files sit directly in fonts/ and are not on the conf's list.
    for font in sorted((bin_dir / "fonts").glob("*.[to]tf")):
        shipped.update(families(conf, "fc-scan", "--format", "%{family}\n", str(font)))
    if SENTINEL in shipped:
        raise SystemExit("the sentinel is a real family")

    pools = json.loads((REPO / "python" / "src" / "camoufox" / "fonts.json").read_text(encoding="utf-8"))
    unlisted = (unlisted_aliases(conf, pools) | set(QUOTED_GENERICS)) - shipped
    table = {}
    for name in sorted({font_key(n) for n in pools["lin"]} | unlisted):
        if name in shipped:
            continue
        chain = substituted(conf, name)
        targets = list(dict.fromkeys(f for f in chain if f in shipped))
        table[name] = targets
    keys = set(table)
    clash = sorted(t for targets in table.values() for t in targets if t in keys)
    if clash:
        raise SystemExit(f"alias targets that are alias keys themselves would re-enter the rewrite: {clash}")

    makefile = (REPO / "browser" / "Makefile").read_text(encoding="utf-8")
    for package in ("package-windows", "package-macos"):
        recipe = re.search(rf"^{package}:.*\n((?:\t.*\n)+)", makefile, re.M)
        fonts = re.search(r"--fonts ([^\\\n]+)", recipe.group(1)) if recipe else None
        if not fonts or "linux" not in fonts.group(1).split():
            raise SystemExit(f"{package} does not bundle the Linux font groups, so the alias targets would not ship")
    langs = {group: {g: lang_chain(conf, g, lang, shipped) for g in GENERICS} for group, lang in LANG_GROUPS.items()}
    return render(table, unlisted, {g: generic_chain(conf, g, shipped) for g in GENERICS}, langs)


def chain_name(generic):
    return "kCamouLinux" + "".join(part.capitalize() for part in generic.split("-")) + "Chain"


def render(table, unlisted, chains, langs):
    lines = [
        "// Generated by browser/scripts/gen-font-aliases.py from browser/bundle/fontconfig/linux/fonts.conf",
        "// and the Linux font groups; do not edit. Keys and targets are font-list keys (ASCII lowercase).",
        "// Each key is a name that no Linux face carries; its targets are the Linux faces fontconfig",
        "// substitutes for it, in preference order. An unlisted one is in no font list of any OS.",
        "// The chains are the faces fontconfig ranks for each CSS generic on a Latin page; the",
        "// language chains are the same for the groups in LANG_GROUPS, which fontconfig answers differently.",
        "#pragma once",
        "",
        "namespace mozilla {",
        "",
        "struct CamouFontAlias {",
        "  const char* name;",
        "  const char* const* targets;  // nullptr-terminated",
        "  bool unlisted;  // answered for a Linux claim although no font list names it",
        "};",
        "",
        "struct CamouLangChains {",
        "  const char* lang;  // lowercase lang group of the page; nullptr ends the table",
        "  const char* const* serif;",
        "  const char* const* sansSerif;",
        "  const char* const* monospace;",
        "  const char* const* cursive;",
        "};",
        "",
    ]
    entries = []
    for i, (name, targets) in enumerate(table.items()):
        body = ", ".join(json.dumps(t) for t in targets + [None]).replace("null", "nullptr")
        lines.append(f"static const char* const kCamouAliasTargets{i}[] = {{{body}}};")
        entries.append(f"    {{{json.dumps(name)}, kCamouAliasTargets{i}, {json.dumps(name in unlisted)}}},")
    lines += ["", "static const CamouFontAlias kCamouLinuxAliases[] = {", *entries, "    {nullptr, nullptr, false}};", ""]
    for generic, chain in chains.items():
        body = ", ".join(json.dumps(f) for f in chain + [None]).replace("null", "nullptr")
        lines.append(f"static const char* const {chain_name(generic)}[] = {{{body}}};")
    shared = {}  # a list several groups and generics have in common is written once
    rows = []
    for group, by_generic in langs.items():
        names = []
        for generic in GENERICS:
            chain = tuple(by_generic[generic])
            if not chain:
                raise SystemExit(f"no face for {generic} on a {group} page")
            if chain not in shared:
                shared[chain] = f"kCamouLinuxChain{len(shared)}"
            names.append(shared[chain])
        rows.append(f"    {{{json.dumps(group)}, {', '.join(names)}}},")
    lines.append("")
    for chain, name in shared.items():
        body = ", ".join(json.dumps(f) for f in (*chain, None)).replace("null", "nullptr")
        lines.append(f"static const char* const {name}[] = {{{body}}};")
    lines += ["", "static const CamouLangChains kCamouLinuxLangChains[] = {", *rows, "    {nullptr, nullptr, nullptr, nullptr, nullptr}};"]
    lines += ["", "}  // namespace mozilla", ""]
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--bin-dir", required=True, help="a staged browser directory: fonts/, fontconfig/linux/, camoufox-bin")
    ap.add_argument("--check", action="store_true", help="compare with the committed header instead of writing it")
    ap.add_argument("--out", default=str(HEADER))
    args = ap.parse_args()
    if not sys.platform.startswith("linux"):
        raise SystemExit("run on Linux: the table is fontconfig's answer for the Linux groups")
    text = build(args.bin_dir)
    if args.check:
        have = Path(args.out).read_text(encoding="utf-8")
        if have != text:
            tmp = Path(tempfile.mkdtemp()) / "FontAliasesLinux.hpp"
            tmp.write_text(text, encoding="utf-8")
            diff = "".join(difflib.unified_diff(have.splitlines(True), text.splitlines(True), "committed", "bundle"))
            raise SystemExit(f"{args.out} differs from what the bundle produces; regenerate it (fresh copy: {tmp})\n{diff}")
        print(f"{args.out} matches the bundle ({len(text.splitlines())} lines)")
        return
    Path(args.out).write_text(text, encoding="utf-8")
    print(f"wrote {args.out}")


if __name__ == "__main__":
    main()
