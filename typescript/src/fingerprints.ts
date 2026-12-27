/**
 * The identity layer: fpgen fingerprints and real presets turned into a
 * Camoufox config, the per-identity draws (fonts, voices, media devices, GPU)
 * and the geometry / arch corrections applied on top of both.
 *
 * TypeScript twin of python/src/camoufox/fingerprints.py. Every seeded draw is
 * bit-for-bit the Python one -- `random.Random(seed)` is the python-random package, and
 * identitySalt() hashes the same orjson bytes -- so one config and salt
 * present one identity whichever launcher built it. Unseeded Python draws
 * (`random.randint`, `random.choice`) go through python-random's
 * module-level functions, the twin of Python's module-level generator.
 */
import { createHash, randomBytes } from "node:crypto";
import * as fs from "node:fs";
import * as path from "node:path";
import { generate, type TraceResult, trace } from "fpgen-js";
import * as random from "python-random";
import {
	BROWSER_CHROME_HEIGHT,
	coresFitCpu,
	coresFitOs,
	fitCoreCount,
	hardwareCpu,
	intelMacConditions,
	refuseEmptyIdentity,
	targetOsFromPlatform,
} from "./coherence.js";

export { targetOsFromPlatform };

import {
	supported as cpuAffinitySupported,
	hostCoreCount,
} from "./cpu_affinity.js";
import { InvalidPropertyType } from "./exceptions.js";
import { validateIP, validIPv4 } from "./ip.js";
import { normalizeLocale } from "./locales.js";
import { LAUNCHER_CONSTANTS, LOCAL_DATA, loadDataFile } from "./paths.js";
import {
	comparePyStr,
	crc32,
	isPlainObject,
	isPyError,
	isPyInt,
	KeyError,
	num,
	orjsonDumps,
	PyFloat,
	pyRepr,
	pyStr,
	pySum,
	pySumFloats,
	pyTruthy,
	ValueError,
} from "./pycompat.js";
import {
	FallbackWarning,
	LeakWarning,
	loadWarnings,
	warn,
} from "./warnings.js";
import {
	drawOsForCpu,
	sampleWebglForScreen,
	type TargetOS,
	webglForGpu,
} from "./webgl.js";

export type { TargetOS } from "./webgl.js";

type Config = Record<string, any>;

export const SUPPORTED_OS = ["linux", "macos", "windows"] as const;
export type SupportedOS = (typeof SUPPORTED_OS)[number];

let timezones: Set<string> | undefined;

/**
 * Throws unless ICU, which the browser resolves `timezone` with, knows the zone:
 * a name in its list, spelled exactly, or a GMT offset. A browser given any
 * other crashes without naming the value.
 */
export function validateTimezone(zone: unknown): void {
	timezones ??= new Set(
		loadDataFile<{ zones: string[] }>("timezones.json").zones,
	);
	if (
		typeof zone === "string" &&
		(timezones.has(zone) ||
			/^GMT[+-]([01]?[0-9]|2[0-3])(:?[0-5][0-9])?$/i.test(zone))
	)
		return;
	throw new InvalidPropertyType(
		`Invalid timezone ${pyRepr(zone)}: expected an IANA name, spelled exactly, such as 'Europe/Paris' or 'UTC'.`,
	);
}

/** The fpgen -> Camoufox config mapping. */
export const FPGEN_DATA: Readonly<Record<string, Record<string, string>>> =
	loadDataFile("fpgen.yml");
// fpgen's OS names, from Camoufox's.
export const FPGEN_OS: Readonly<Record<string, string>> = {
	lin: "Linux",
	linux: "Linux",
	mac: "macOS",
	macos: "macOS",
	win: "Windows",
	windows: "Windows",
};

/** Python dict.get(key, default): the default only when the key is absent. */
function get(config: Config, key: string, dflt: any = undefined): any {
	return Object.hasOwn(config, key) ? config[key] : dflt;
}

function isNone(value: unknown): boolean {
	return value === null || value === undefined;
}

// ---------------------------------------------------------------------------
// Screen
// ---------------------------------------------------------------------------

export interface ScreenBounds {
	minWidth?: number | null;
	maxWidth?: number | null;
	minHeight?: number | null;
	maxHeight?: number | null;
}

/**
 * A bound on the screen a generated fingerprint may claim (the twin of the
 * Python dataclass that replaced browserforge's Screen). When no recorded
 * screen fits it, the bound is dropped.
 */
export class Screen {
	minWidth: number | null;
	maxWidth: number | null;
	minHeight: number | null;
	maxHeight: number | null;

	constructor({
		minWidth = null,
		maxWidth = null,
		minHeight = null,
		maxHeight = null,
	}: ScreenBounds = {}) {
		this.minWidth = minWidth;
		this.maxWidth = maxWidth;
		this.minHeight = minHeight;
		this.maxHeight = maxHeight;
	}

	/**
	 * The bound, as one fpgen condition on the screen node: fpgen keeps one
	 * condition per node, so a second predicate on a field of the screen would
	 * replace the first (#677).
	 */
	asConditions(): { screen?: (screen: any) => boolean } {
		const axes = (
			[
				["width", this.minWidth, this.maxWidth],
				["height", this.minHeight, this.maxHeight],
			] as const
		).filter(([, lo, hi]) => lo !== null || hi !== null);
		if (!axes.length) return {};
		const within = (v: unknown, lo: number | null, hi: number | null) =>
			typeof v === "number" &&
			Number.isInteger(v) &&
			(lo === null || v >= lo) &&
			(hi === null || v <= hi);
		return {
			screen: (s) => axes.every(([key, lo, hi]) => within(s?.[key], lo, hi)),
		};
	}

	/** dataclasses.asdict(), with the Python field names (for identitySalt). */
	toPyDict(): Record<string, number | null> {
		return {
			min_width: this.minWidth,
			max_width: this.maxWidth,
			min_height: this.minHeight,
			max_height: this.maxHeight,
		};
	}
}

// ---------------------------------------------------------------------------
// Presets
// ---------------------------------------------------------------------------

export interface Preset {
	navigator?: Record<string, any>;
	screen?: Record<string, any>;
	webgl?: Record<string, any>;
	timezone?: string;
	fonts?: string[];
	speechVoices?: Array<string | VoiceObject>;
	[key: string]: any;
}

export interface PresetBundle {
	presets?: Partial<Record<SupportedOS, Preset[]>>;
	[key: string]: any;
}

export const PRESETS_FILE = path.join(LOCAL_DATA, "fingerprint-presets.json");
export const PRESETS_V150_FILE = path.join(
	LOCAL_DATA,
	"fingerprint-presets-v150.json",
);
/** Firefox major version at which the v150 preset bundle becomes preferred. */
export const PRESETS_V150_MIN_FF = 149;
const PRESETS_CACHE = new Map<string, PresetBundle>();

// ---------------------------------------------------------------------------
// Fonts
// ---------------------------------------------------------------------------

// CreepJS OS marker fonts used for OS detection (see fingerprints.py).
export const MACOS_MARKER_FONTS: readonly string[] =
	LAUNCHER_CONSTANTS.markerFonts.mac;
export const LINUX_MARKER_FONTS: readonly string[] =
	LAUNCHER_CONSTANTS.markerFonts.lin;
export const WINDOWS_MARKER_FONTS: readonly string[] =
	LAUNCHER_CONSTANTS.markerFonts.win;

/** Add any missing marker fonts to the font list (in place). */
function ensureMarkerFonts(fonts: string[], markers: readonly string[]): void {
	const existing = new Set(fonts);
	for (const m of markers) {
		if (!existing.has(m)) fonts.push(m);
	}
}

let osFontsCache: Record<string, string[]> | null = null;

/** The full OS font lists (fonts.json). */
export function loadOsFonts(): Record<string, string[]> {
	osFontsCache ??= loadDataFile<Record<string, string[]>>("fonts.json");
	return osFontsCache;
}

// The OS BASE font sets that must always be reported: every family a real
// machine of that OS ships by default, intersected with fonts.json (see
// fingerprints.py for the sources). essential-fonts.json is the file
// pythonlib reads, so the two launchers cannot disagree on them.
const ESSENTIAL_FONTS = loadDataFile<Record<"win" | "mac" | "lin", string[]>>(
	"essential-fonts.json",
);
export const ESSENTIAL_FONTS_MACOS: readonly string[] = ESSENTIAL_FONTS.mac;
export const ESSENTIAL_FONTS_WINDOWS: readonly string[] = ESSENTIAL_FONTS.win;
export const ESSENTIAL_FONTS_LINUX: readonly string[] = ESSENTIAL_FONTS.lin;

/**
 * Fonts only a Windows 11 base has: a Windows identity whose font list
 * contains them presents Windows 11, and the rest of the identity must agree.
 */
export const WINDOWS_11_MARKER_FONTS: ReadonlySet<string> = new Set(
	LAUNCHER_CONSTANTS.windows11MarkerFonts,
);

/**
 * The entropy that makes identitySeed() belong to ONE identity.
 *
 * Pass whatever the caller pinned the identity with -- an fpgen fingerprint,
 * a preset, the caller's own config -- for a salt that is stable across
 * launches of that identity; pass nothing for a fresh, random one. The salt
 * is the first 8 bytes (big-endian) of the SHA-256 of the orjson
 * serialization with sorted keys, exactly as Python computes it, so a pinned
 * identity draws the same fonts, voices, GPU and noise seeds in both
 * launchers. (Integral floats and integers above 2**53 only hash like
 * Python's when they arrive as PyFloat / bigint -- see pycompat.parsePyJson.)
 */
export function identitySalt(pinned?: unknown): bigint {
	if (pinned === null || pinned === undefined) {
		return randomBytes(8).readBigUInt64BE(0);
	}
	const blob = Buffer.from(orjsonDumps(pinned), "utf-8");
	return createHash("sha256").update(blob).digest().readBigUInt64BE(0);
}

/** The browser's version in a UA: "rv:158.0" and "Firefox/158.0". */
const UA_VERSION = /(rv:|Firefox\/)[0-9][0-9.]*/g;

/**
 * The UA with the browser's version taken out, for identitySeed(). A saved
 * identity on a newer browser claims the new engine version and nothing else
 * changes, so the seed must not move with it (Python: versionless_ua).
 */
export function versionlessUa(userAgent: string): string {
	return userAgent.replace(UA_VERSION, "$1");
}

/**
 * pyStr() of a presented number, an integral float spelled as its integer:
 * the browser presents 1920.0 and 1920 alike (Python: _seed_str).
 */
function seedStr(value: unknown): string {
	const n = value instanceof PyFloat ? value.value : value;
	return Number.isInteger(n) ? BigInt(n as number).toString() : pyStr(value);
}

/**
 * A seed for the per-identity draws: a pure function of the presented
 * identity (UA without its version, platform, screen, cores) and its salt --
 * zlib.crc32 of the values' Python str() joined by "|", an integral float
 * spelled as its integer.
 */
export function identitySeed(
	config: Config,
	salt: number | bigint = 0,
): number {
	const parts = [
		versionlessUa(pyStr(get(config, "navigator.userAgent", ""))),
		pyStr(get(config, "navigator.platform", "")),
		seedStr(get(config, "screen.width", "")),
		seedStr(get(config, "screen.height", "")),
		seedStr(get(config, "navigator.hardwareConcurrency", "")),
		// not the GPU: it is sampled after the font draw in launchOptions
		pyStr(salt),
	];
	return crc32(parts.join("|"));
}

/**
 * audio:seed is gone: the browser renders audio as stock Firefox does. A
 * caller's seed is dropped with a warning rather than sent to a browser that
 * would noise with it (a released one) or ignore it (this one).
 */
export function dropAudioSeed(config: Record<string, unknown>): void {
	if ("audio:seed" in config) {
		delete config["audio:seed"];
		warn(loadWarnings().audio_seed_removed, "FutureWarning");
	}
}

/** Sets the locale's stream apart from the other draws (geoip-locale-is-seeded-by-the-identity). */
const LOCALE_STREAM = 0x10ca1e;

/** The seed of the identity's locale draw: Python's locale_seed (tribal rule geoip-locale-is-seeded-by-the-identity). */
export function localeSeed(config: Config, salt: number | bigint = 0): number {
	return (identitySeed(config, salt) ^ LOCALE_STREAM) >>> 0;
}

/** A seeded generator for a draw, or a fresh OS-seeded one when unseeded. */
function rng(seed: number | bigint | null | undefined): random.Random {
	return new random.Random(seed ?? null);
}

interface FontUnit {
	id: string;
	kind: "bundle" | "alacarte" | string;
	prob?: number;
	fonts: string[];
	requiresLocale?: string;
	sizes?: Array<{ n: number; w: number }>;
}

interface FontBase {
	id: string;
	weight?: number;
	fonts: string[];
}

let fontGroupsCache: Record<string, FontUnit[]> | null = null;

/** The addition units per OS (font-groups.json), each with its own probability. */
function loadFontGroups(): Record<string, FontUnit[]> {
	if (!fontGroupsCache) {
		try {
			fontGroupsCache =
				loadDataFile<Record<string, FontUnit[]>>("font-groups.json");
		} catch (e) {
			if (!isPyError(e, "OSError", "ValueError")) throw e;
			FallbackWarning.warn(
				"Reading font-groups.json",
				"an OS-version base with no font additions",
				e,
			);
			fontGroupsCache = {};
		}
	}
	return fontGroupsCache;
}

let fontBasesCache: Record<string, FontBase[]> | null = null;

/** The OS-version bases per OS (font-bases.json), drawn entire by weight. */
function loadFontBases(): Record<string, FontBase[]> {
	if (!fontBasesCache) {
		try {
			fontBasesCache =
				loadDataFile<Record<string, FontBase[]>>("font-bases.json");
		} catch (e) {
			if (!isPyError(e, "OSError", "ValueError")) throw e;
			FallbackWarning.warn(
				"Reading font-bases.json",
				"only the always-present core fonts as its OS base",
				e,
			);
			fontBasesCache = {};
		}
	}
	return fontBasesCache;
}

/**
 * Draw the OS version a machine runs (a font-bases.json entry) by its
 * real-world weight (`_pick_release`). It is the identity's first draw, so the
 * font list and the voice list, drawn from the same seed, land on the same
 * version.
 */
function pickRelease(osKey: string, r: random.Random): any | null {
	const bases = loadFontBases()[osKey] ?? [];
	if (!bases.length) return null;
	const roll = r.random();
	let cumulative = 0.0;
	for (const base of bases) {
		cumulative += base.weight ?? 0.0;
		if (roll < cumulative) return base;
	}
	return bases[bases.length - 1];
}

function localeMatches(
	locale: string | null | undefined,
	required: string,
): boolean {
	return (locale ?? "").toLowerCase().startsWith(required.toLowerCase());
}

/** The additions this machine has, each unit judged on its own probability. */
function drawUnits(
	osKey: string,
	r: random.Random,
	exclude: Set<string>,
	locale?: string | null,
): string[] {
	const out: string[] = [];
	for (const unit of loadFontGroups()[osKey] ?? []) {
		const required = unit.requiresLocale;
		if (required && !localeMatches(locale, required)) continue;
		if (r.random() >= (unit.prob ?? 0.0)) continue;
		let members = unit.fonts.filter((f) => !exclude.has(f));
		if (!members.length) continue;
		if (unit.kind === "alacarte") {
			const sizes = unit.sizes?.length
				? unit.sizes
				: [{ n: members.length, w: 1.0 }];
			const roll = r.random() * pySumFloats(sizes.map((s) => s.w));
			let cumulative = 0.0;
			let count = sizes[sizes.length - 1].n;
			for (const size of sizes) {
				cumulative += size.w;
				if (roll < cumulative) {
					count = size.n;
					break;
				}
			}
			count = Math.max(1, Math.min(count, members.length));
			members = r.sample(members, count);
		}
		out.push(...members);
	}
	return out;
}

/** Whether the host itself ships the OS-version font variant (native identities only). */
function hostHasVariantFonts(targetOs: string): boolean {
	if (targetOs !== "windows") return false;
	const fontsDir = path.join(process.env.WINDIR || "C:\\Windows", "Fonts");
	// SegUIVar.ttf is Segoe UI Variable: on every Windows 11 and on no Windows 10.
	return fs.existsSync(path.join(fontsDir, "SegUIVar.ttf"));
}

const OS_TO_KEY: Readonly<Record<string, TargetOS>> = {
	macos: "mac",
	windows: "win",
	linux: "lin",
};

export function osKeyOf(targetOs: string): TargetOS {
	return OS_TO_KEY[targetOs] ?? "mac";
}

/**
 * The font list of one plausible machine of the given OS
 * (`_generate_random_font_subset`): one OS-version base by weight, never
 * subsetted, then each addition unit at its own measured probability, then
 * the marker fonts.
 *
 * @param locale gates the units the manifest marks `requiresLocale`.
 * @param native the identity is the host's own OS (macOS / Windows), where the
 *   real system fonts are used: only the OS base is claimed.
 */
export function generateRandomFontSubset(
	targetOs: string,
	seed?: number | bigint | null,
	native = false,
	locale?: string | null,
): string[] {
	const r = rng(seed);
	const osFontsData = loadOsFonts();
	const osKey = osKeyOf(targetOs);
	const fullList = osFontsData[osKey] ?? osFontsData.mac ?? [];

	let essential: Set<string>;
	let markers: readonly string[];
	if (targetOs === "windows") {
		essential = new Set(ESSENTIAL_FONTS_WINDOWS);
		markers = WINDOWS_MARKER_FONTS;
	} else if (targetOs === "linux") {
		essential = new Set(ESSENTIAL_FONTS_LINUX);
		markers = LINUX_MARKER_FONTS;
	} else {
		essential = new Set(ESSENTIAL_FONTS_MACOS);
		markers = MACOS_MARKER_FONTS;
	}

	if (native) {
		let result = fullList.filter((f) => essential.has(f));
		const full = new Set(fullList);
		result.push(
			...[...essential].filter((f) => !full.has(f)).sort(comparePyStr),
		);
		// A native identity may run on a Windows 10 host, which cannot render
		// the Windows 11 families the base carries.
		if (targetOs === "windows" && !hostHasVariantFonts(targetOs)) {
			result = result.filter((f) => !WINDOWS_11_MARKER_FONTS.has(f));
		}
		return result;
	}

	const release = pickRelease(osKey, r);
	let base: string[] = release ? [...release.fonts] : [];
	if (!base.length) base = fullList.filter((f) => essential.has(f));
	const result = [...base];
	const chosen = new Set(result);

	// The guaranteed floor underneath whichever base was drawn.
	for (const font of fullList) {
		if (essential.has(font) && !chosen.has(font)) {
			result.push(font);
			chosen.add(font);
		}
	}

	// Every addition unit on its own real-world probability, atomically.
	for (const font of drawUnits(osKey, r, chosen, locale)) {
		if (!chosen.has(font)) {
			result.push(font);
			chosen.add(font);
		}
	}

	ensureMarkerFonts(result, markers);
	return result;
}

// ---------------------------------------------------------------------------
// Voices
// ---------------------------------------------------------------------------

export interface VoiceObject {
	name: string;
	lang: string;
	voiceUri: string;
	isDefault: boolean;
	isLocalService: boolean;
}

// Real Firefox speechSynthesis URI prefixes per backend.
const VOICE_URI_PREFIX: Readonly<Record<string, string>> = {
	mac: "urn:moz-tts:osx:",
	win: "urn:moz-tts:sapi:",
	lin: "urn:moz-tts:speechd:",
};

export const MAC_NOVELTY_VOICES: ReadonlySet<string> = new Set(
	LAUNCHER_CONSTANTS.macNoveltyVoices,
);
export const MAC_ELOQUENCE_VOICES: ReadonlySet<string> = new Set(
	LAUNCHER_CONSTANTS.macEloquenceVoices,
);

let voiceUrisCache: Record<string, Record<string, string>> | null = null;

/** Real voiceURI per "Name|lang" as a stock browser reports it (voice-uris.json). */
function loadVoiceUris(): Record<string, Record<string, string>> {
	if (!voiceUrisCache) {
		try {
			voiceUrisCache =
				loadDataFile<Record<string, Record<string, string>>>("voice-uris.json");
		} catch {
			voiceUrisCache = {};
		}
	}
	return voiceUrisCache;
}

let voiceManifestsCache: Record<string, any> | null = null;

/** The per-OS installed-voice model (voice-manifests.json). */
function loadVoiceManifests(): Record<string, any> {
	voiceManifestsCache ??= loadDataFile<Record<string, any>>(
		"voice-manifests.json",
	);
	return voiceManifestsCache;
}

/** Stable dotted slug for mac/win URIs (shape-plausible, not catalog-exact). */
function voiceUriSlug(name: string): string {
	return name
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, ".")
		.replace(/^\.|\.$/g, "");
}

/** A voiceUri matching what real Firefox emits for the OS backend. */
export function voiceUri(osKey: string, name: string, lang: string): string {
	if (osKey === "lin") {
		// SpeechDispatcherService.cpp: NS_EscapeURL(name, OnlyNonASCII|Spaces)
		let escaped = "";
		for (const ch of name) {
			if (ch === " ") escaped += "%20";
			else if ((ch.codePointAt(0) as number) <= 0x7f) escaped += ch;
			else {
				for (const b of Buffer.from(ch, "utf-8")) {
					escaped += `%${b.toString(16).toUpperCase().padStart(2, "0")}`;
				}
			}
		}
		return `${VOICE_URI_PREFIX.lin}${escaped}?${lang}`;
	}
	if (osKey === "win") {
		// SapiService.cpp: the name and lang, verbatim.
		return `${VOICE_URI_PREFIX.win}${name}?${lang}`;
	}
	if (osKey === "mac") {
		const uri = loadVoiceUris().mac?.[`${name}|${lang}`];
		if (uri) return uri;
		const asciiName = name.normalize("NFKD").replace(/[^A-Za-z0-9]/g, "");
		if (MAC_NOVELTY_VOICES.has(name)) {
			return `${VOICE_URI_PREFIX.mac}com.apple.speech.synthesis.voice.${asciiName}`;
		}
		if (MAC_ELOQUENCE_VOICES.has(name)) {
			return `${VOICE_URI_PREFIX.mac}com.apple.eloquence.${lang}.${asciiName}`;
		}
		return `${VOICE_URI_PREFIX.mac}com.apple.voice.compact.${lang}.${asciiName}`;
	}
	return `${VOICE_URI_PREFIX[osKey] ?? ""}${voiceUriSlug(name)}`;
}

/** "Name:lang:type" -> [name, lang, type] (str.rsplit(':', 2)). */
function splitVoiceEntry(entry: string): [string, string, string] {
	const last = entry.lastIndexOf(":");
	const langsep = last < 0 ? -1 : entry.lastIndexOf(":", last - 1);
	if (last < 0 || langsep < 0) {
		throw new ValueError(
			`not enough values to unpack (voice entry ${JSON.stringify(entry)})`,
		);
	}
	return [
		entry.slice(0, langsep),
		entry.slice(langsep + 1, last),
		entry.slice(last + 1),
	];
}

function weightedPick<T extends Record<string, any>>(
	r: random.Random,
	items: T[],
	wkey = "w",
): T {
	const total = pySumFloats(items.map((i) => Number(i[wkey] ?? 0)));
	let x = r.random() * total;
	for (const i of items) {
		x -= Number(i[wkey] ?? 0);
		if (x <= 0) return i;
	}
	return items[items.length - 1];
}

function weightedSample<T>(
	r: random.Random,
	items: T[],
	k: number,
	weight: (x: T) => number,
): T[] {
	const pool = [...items];
	const out: T[] = [];
	while (pool.length && out.length < k) {
		const total = pySumFloats(pool.map(weight));
		let x = r.random() * total;
		let picked = false;
		for (const item of pool) {
			x -= weight(item);
			if (x <= 0) {
				out.push(item);
				pool.splice(pool.indexOf(item), 1);
				picked = true;
				break;
			}
		}
		if (!picked) out.push(pool.pop() as T);
	}
	return out;
}

function resolveDisplayPack(
	packs: Record<string, any>,
	fallback: string,
	locale?: string | null,
): string {
	const keys = Object.keys(packs);
	if (locale) {
		if (Object.hasOwn(packs, locale)) return locale;
		const lang = locale.split("-")[0].toLowerCase();
		for (const key of keys) {
			if (key.split("-")[0].toLowerCase() === lang) return key;
		}
	}
	return Object.hasOwn(packs, fallback) ? fallback : keys[0];
}

function codePointGreater(a: string, b: string): boolean {
	return comparePyStr(a, b) > 0;
}

/** A Linux identity's speech-dispatcher voices (`voices:speechd`). */
export interface SpeechdGrid {
	languages: Array<[string, string]>;
	variants: string[];
}

/**
 * The speech-dispatcher voice grid of the Ubuntu release the identity runs
 * (`_speechd_grid`).
 */
function speechdGrid(seed?: number | bigint | null): SpeechdGrid {
	const release = pickRelease("lin", rng(seed));
	const releases = loadVoiceManifests().lin.releases;
	return release
		? releases[release.id].speechd
		: (Object.values(releases)[0] as any).speechd;
}

/**
 * (name, lang) per voice in speech-dispatcher's order (`_speechd_voices`):
 * each language alone, then with every variant.
 */
export function speechdVoices(grid: SpeechdGrid): Array<[string, string]> {
	return grid.languages.flatMap(([name, lang]) => [
		[name, lang] as [string, string],
		...grid.variants.map((v) => [`${name}+${v}`, lang] as [string, string]),
	]);
}

/**
 * The identity's voices as the config keys the browser reads
 * (`draw_voice_config`): `voices` on macOS and Windows, `voices:speechd` on
 * Linux, whose ~15000 voices only fit in the environment as their grid.
 */
export function drawVoiceConfig(
	targetOs: string,
	locale?: string | null,
	seed?: number | bigint | null,
): Record<string, any> {
	if (osKeyOf(targetOs) === "lin")
		return { "voices:speechd": speechdGrid(seed) };
	return { voices: generateRandomVoiceSubset(targetOs, locale, seed) };
}

/**
 * The speech voice list for the given OS as MaskConfig voice objects
 * (`_generate_random_voice_subset`), following the measured per-OS model in
 * voice-manifests.json. Seeded by the identity so it always reports the same
 * list. macOS marks its system voice default; Windows and Linux mark none.
 */
export function generateRandomVoiceSubset(
	targetOs: string,
	locale?: string | null,
	seed?: number | bigint | null,
): VoiceObject[] {
	const r = rng(seed);
	const osKey = osKeyOf(targetOs);
	if (osKey === "lin") {
		return speechdVoices(speechdGrid(seed)).map(([name, lang]) => ({
			name,
			lang,
			voiceUri: voiceUri("lin", name, lang),
			isDefault: false,
			// SpeechDispatcherService registers voices as local only when one
			// is named "default"; espeak-ng has none.
			isLocalService: false,
		}));
	}
	const manifests = loadVoiceManifests();
	const manifest = pyTruthy(manifests[osKey])
		? manifests[osKey]
		: manifests.mac;
	if (manifest === undefined) throw new KeyError("'mac'");

	const out: string[] = [];
	const seen = new Set<string>();
	const add = (entries: string[] | null | undefined) => {
		for (const e of entries ?? []) {
			if (!seen.has(e)) {
				seen.add(e);
				out.push(e);
			}
		}
	};

	const legacy: string[] = [];
	const packs: Record<string, any> = pyTruthy(manifest.langPacks)
		? manifest.langPacks
		: {};

	const takePack = (pack: Record<string, any>) => {
		add(pack.oneCore);
		if (
			pyTruthy(pack.desktop) &&
			r.random() < Number(pyTruthy(pack.desktopProb) ? pack.desktopProb : 0)
		) {
			for (const e of pack.desktop as string[]) {
				if (!legacy.includes(e)) legacy.push(e);
			}
		}
	};

	add(manifest.base);
	const chosen = new Set<string>();
	if (Object.keys(packs).length) {
		const key = resolveDisplayPack(
			packs,
			pyTruthy(manifest.fallbackLocale) ? manifest.fallbackLocale : "en-US",
			locale,
		);
		chosen.add(key);
		takePack(packs[key]);
	}

	for (const addition of manifest.additions ?? []) {
		if (pyTruthy(addition.deferred)) continue;
		const req = addition.requiresLocale;
		if (pyTruthy(req) && !localeMatches(locale, req)) continue;
		if (r.random() >= Number(pyTruthy(addition.prob) ? addition.prob : 0))
			continue;
		const kind = addition.kind;
		if (kind === "bundle") {
			add(addition.voices);
		} else if (kind === "alacarte") {
			const sizes = pyTruthy(addition.sizes)
				? addition.sizes
				: [{ n: 1, w: 1 }];
			const k = Math.trunc(Number(weightedPick(r, sizes).n));
			for (const e of weightedSample<string>(
				r,
				addition.voices ?? [],
				k,
				() => 1.0,
			)) {
				if (!seen.has(e)) {
					seen.add(e);
					// a downloaded voice sits in its alphabetical place
					const el = e.toLowerCase();
					let idx = out.findIndex((v) => codePointGreater(v.toLowerCase(), el));
					if (idx < 0) idx = out.length;
					out.splice(idx, 0, e);
				}
			}
		} else if (kind === "groups" && Object.keys(packs).length) {
			const eligible = ((addition.groups ?? []) as string[]).filter(
				(g) => Object.hasOwn(packs, g) && !chosen.has(g),
			);
			if (!eligible.length) continue;
			const k = pyTruthy(addition.sizes)
				? Math.trunc(Number(weightedPick(r, addition.sizes).n))
				: eligible.length;
			const weight = (g: string) =>
				Number(pyTruthy(packs[g].weight) ? packs[g].weight : 0.01);
			for (const g of weightedSample(r, eligible, k, weight)) {
				chosen.add(g);
				takePack(packs[g]);
			}
		}
	}

	const selected = [...out, ...legacy].map(splitVoiceEntry);
	const voices = selected.map(([name, lang, vtype]) => ({
		name,
		lang,
		voiceUri: voiceUri(osKey, name, lang),
		isDefault: false,
		isLocalService: vtype === "local",
	}));
	const systemVoice = manifest.systemVoice?.default;
	const def = voices.find((v) => v.name === systemVoice);
	if (def) def.isDefault = true;
	return voices;
}

/**
 * Coerce a preset's `speechVoices` into MaskConfig voice objects: presets
 * store "Name:lang:type" strings, which MaskConfig drops. Objects pass through.
 */
export function normalizePresetVoices(
	voices: Array<string | VoiceObject>,
	targetOs: string,
): VoiceObject[] {
	const osKey = osKeyOf(targetOs);
	const result: VoiceObject[] = [];
	for (const entry of voices) {
		if (entry !== null && typeof entry === "object") {
			result.push(entry);
			continue;
		}
		const last = entry.lastIndexOf(":");
		if (last < 0) continue;
		const vtype = entry.slice(last + 1);
		const before = entry.slice(0, last);
		const langsep = before.lastIndexOf(":");
		if (langsep < 0) continue;
		const lang = before.slice(langsep + 1);
		const name = before.slice(0, langsep);
		if (!name || !lang) continue;
		result.push({
			name,
			lang,
			voiceUri: voiceUri(osKey, name, lang),
			isDefault: false,
			isLocalService: vtype === "local",
		});
	}
	if (result.length && !result.some((v) => v.isDefault))
		result[0].isDefault = true;
	return result;
}

// ---------------------------------------------------------------------------
// Hardware concurrency and navigator arch
// ---------------------------------------------------------------------------

/**
 * Logical CPUs this process may run on (affinity aware), as they were before
 * any launch pinned it: see cpu_affinity.hostCoreCount().
 */
export function hostCpuCount(): number | null {
	return hostCoreCount() || null;
}

/**
 * Core counts real desktop machines ship with, from the recorded fingerprint
 * corpus. 2 is excluded: no Apple Silicon part has 2 cores, and 85% of macOS
 * identities draw an Apple GPU (see fingerprints.py).
 */
export const PLAUSIBLE_CORE_COUNTS: readonly number[] =
	LAUNCHER_CONSTANTS.plausibleCoreCounts;

export interface HostCpu {
	/** Logical CPUs of the host (default: hostCpuCount()). */
	cpuCount?: number | null;
	/** Whether the host can pin processes to cores (default: cpu_affinity.supported()). */
	canPinHost?: boolean;
}

/** `n` snapped DOWN into PLAUSIBLE_CORE_COUNTS; the floor is the table's even on a 1-3 core host. */
function snapCoreCount(n: number): number {
	const allowed = PLAUSIBLE_CORE_COUNTS.filter((c) => c <= n);
	return allowed.length
		? allowed[allowed.length - 1]
		: PLAUSIBLE_CORE_COUNTS[0];
}

/**
 * The navigator.hardwareConcurrency this launch reports whatever it draws, or
 * null when the drawn count stays: fixHardwareConcurrency, asked before the draw.
 */
export function reportedCoreCount(
	config: Config,
	userSet: boolean,
	pinCpuCores: boolean,
	host: HostCpu = {},
): unknown {
	if (userSet) return config["navigator.hardwareConcurrency"];
	const n = "cpuCount" in host ? host.cpuCount : hostCpuCount();
	const pinned = pinCpuCores && (host.canPinHost ?? cpuAffinitySupported());
	return !n || pinned ? null : snapCoreCount(Math.trunc(n));
}

/**
 * Warns when an Apple Silicon Mac claims more cores than a page can measure
 * here: it has 8 at the least, whatever the host (#711). `gpuDrawn`: nothing
 * named or claimed the identity's GPU, so an x86 cpu can still be asked for.
 */
export function warnAppleSiliconOverHost(
	config: Config,
	targetOs: string,
	callerKeys: ReadonlySet<string>,
	gpuDrawn: boolean,
	usable: number | null,
	iKnowWhatImDoing?: boolean,
): void {
	const claimed = config["navigator.hardwareConcurrency"];
	if (
		targetOs !== "mac" ||
		config["cpu:arch"] !== "arm" ||
		callerKeys.has("navigator.hardwareConcurrency") ||
		!usable ||
		!isPyInt(claimed) ||
		Number(claimed) <= usable
	)
		return;
	// Below the table's floor an x86 identity claims more than the host has too.
	const hint =
		gpuDrawn && usable >= PLAUSIBLE_CORE_COUNTS[0]
			? ` ${loadWarnings().apple_silicon_cores_x86}`
			: "";
	LeakWarning.warn("apple_silicon_cores", iKnowWhatImDoing, {
		claimed,
		usable,
		hint,
	});
}

/**
 * Where navigator.hardwareConcurrency came from and what changes it, for a
 * refusal that names the count. Mirrors fixHardwareConcurrency.
 *
 * @param canPinHost overrides cpu_affinity.supported() (tests).
 */
export function coreCountNote(
	userSet: boolean,
	pinCpuCores: boolean,
	canPinHost: boolean = cpuAffinitySupported(),
	machine = "an AMD CPU",
	other = "pass an Intel cpu",
): string {
	if (userSet) {
		return `You set that count; set one ${machine} reports, or ${other}.`;
	}
	let fix: string;
	if (!canPinHost) {
		fix = `This host cannot pin the browser to fewer cores, so ${other} (or none)`;
	} else if (pinCpuCores) {
		return `pin_cpu_cores kept the count this identity drew; ${other} (or none).`;
	} else {
		fix = `Pass pin_cpu_cores=True to draw a count and pin the browser to it, or ${other} (or none)`;
	}
	return (
		"That is this host's logical core count: a page times parallel workers and measures it, " +
		`so the launcher reports no other. ${fix}, or run on a host whose count ${machine} reports.`
	);
}

/**
 * navigator.hardwareConcurrency = the host's parallelism, snapped DOWN into
 * PLAUSIBLE_CORE_COUNTS -- or the fingerprint's own value (snapped, capped by
 * the host) when the browser can be pinned to that many cores.
 *
 * @param canPin false when nothing will pin the browser (launchServer, or
 *   launchOptions used directly); undefined/null: whatever the host supports.
 * @param host overrides for the host probes (tests).
 */
export function fixHardwareConcurrency(
	config: Config,
	canPin?: boolean | null,
	host: HostCpu = {},
	targetOs?: string,
): void {
	const n = "cpuCount" in host ? host.cpuCount : hostCpuCount();
	if (!n) return;
	const pinnable =
		(host.canPinHost ?? cpuAffinitySupported()) && canPin !== false;

	const cap = Math.trunc(n);
	let drawn = config["navigator.hardwareConcurrency"];
	if (typeof drawn === "boolean") drawn = Number(drawn); // a Python bool is an int
	if (
		pinnable &&
		typeof drawn === "number" &&
		Number.isInteger(drawn) &&
		drawn >= 1
	) {
		const target = Math.min(drawn, cap);
		// A count only Intel reports is no count for a CPU the caller named that is not Intel.
		const arch = config["cpu:arch"];
		const maker = config["cpu:manufacturer"];
		// Nor is one no Mac reports a count for a Mac.
		const allowed = PLAUSIBLE_CORE_COUNTS.filter(
			(c) =>
				c <= target && coresFitCpu(c, arch, maker) && coresFitOs(c, targetOs),
		);
		config["navigator.hardwareConcurrency"] = allowed.length
			? allowed[allowed.length - 1]
			: PLAUSIBLE_CORE_COUNTS[0];
		return;
	}
	config["navigator.hardwareConcurrency"] = snapCoreCount(cap);
}

/** Force navigator.platform AND navigator.oscpu to match the UA's arch (Linux). */
export function fixNavigatorArch(config: Config, targetOs: string): void {
	if (targetOs !== "lin") return;
	const ua = config["navigator.userAgent"];
	if (!pyTruthy(ua)) return;
	let target = "";
	if (ua.includes("Linux x86_64")) target = "Linux x86_64";
	else if (ua.includes("Linux i686")) target = "Linux i686";
	if (!target) return;
	if (config["navigator.platform"] !== target)
		config["navigator.platform"] = target;
	if (config["navigator.oscpu"] !== target) config["navigator.oscpu"] = target;
}

// ---------------------------------------------------------------------------
// Screen / window geometry
// ---------------------------------------------------------------------------

// What Firefox's baseline fingerprinting protection, on by default, reports in
// place of the device's values (RFPTargetsDefaultBaseline.inc), and the browser
// applies it to the spoofed ones for the claimed OS: the available screen is
// the whole screen less a fixed taskbar (nsRFPService::GetSpoofedScreenAvailSize),
// and more than one touch point reads as 5 (CollapseMaxTouchPoints).
export const BASELINE_TASKBAR_HEIGHT: Record<string, number> =
	LAUNCHER_CONSTANTS.baselineTaskbarHeight;
export const BASELINE_MULTI_TOUCH_POINTS: number =
	LAUNCHER_CONSTANTS.baselineMultiTouchPoints;

/**
 * Claim the available screen and touch points the browser will report.
 * clampWindowDimensions then fits the window inside that screen.
 */
export function followBaselineProtection(
	config: Config,
	targetOs: string,
): void {
	const width = config["screen.width"];
	const height = config["screen.height"];
	if (pyTruthy(width) && pyTruthy(height)) {
		config["screen.availWidth"] = width;
		config["screen.availHeight"] = Math.max(
			1,
			num(height) - BASELINE_TASKBAR_HEIGHT[targetOs],
		);
	}
	if (num(config["navigator.maxTouchPoints"] ?? 0) > 1) {
		config["navigator.maxTouchPoints"] = BASELINE_MULTI_TOUCH_POINTS;
	}
}

/**
 * Give a missing window.outer* the available screen the browser will report, no
 * larger than max*: a preset records no window, so it would open at
 * browser-init.patch's 1280x1040 on any screen (#671). keepViewport leaves an
 * axis unset when it cannot hold window.inner* plus the chrome, so no launch is
 * refused over a size nobody set.
 */
export function fillWindowSize(
	config: Config,
	targetOs: string,
	maxWidth?: number,
	maxHeight?: number,
	keepViewport = false,
): void {
	for (const [axis, taken, chrome, cap] of [
		["Width", 0, 0, maxWidth],
		[
			"Height",
			BASELINE_TASKBAR_HEIGHT[targetOs],
			BROWSER_CHROME_HEIGHT,
			maxHeight,
		],
	] as const) {
		if ((config[`window.outer${axis}`] ?? null) !== null) continue;
		const screen = config[`screen.${axis.toLowerCase()}`];
		// A caller's screen.* can be smaller than the recorded screen.avail*
		const bounds = [
			config[`screen.avail${axis}`],
			pyTruthy(screen) ? Math.max(1, num(screen) - taken) : null,
		]
			.filter(pyTruthy)
			.map(num);
		if (!bounds.length) continue;
		const size = Math.min(...bounds, cap || Infinity);
		const inner = keepViewport && config[`window.inner${axis}`];
		if (!(inner && num(inner) + chrome > size)) {
			config[`window.outer${axis}`] = size;
		}
	}
}

/**
 * Enforce inner <= outer <= avail <= screen on both axes, and outer <=
 * maxOuter* (what the monitor and its visible frame hold, #514).
 */
export function clampWindowDimensions(
	config: Config,
	maxOuterHeight?: number,
	maxOuterWidth?: number,
): void {
	for (const axis of ["Width", "Height"]) {
		const screen = config[`screen.${axis.toLowerCase()}`];
		const avail = config[`screen.avail${axis}`];
		const outer = config[`window.outer${axis}`];
		const inner = config[`window.inner${axis}`];

		// avail must not exceed screen
		if (pyTruthy(screen) && pyTruthy(avail) && num(avail) > num(screen)) {
			config[`screen.avail${axis}`] = screen;
		}
		const availClamped = get(config, `screen.avail${axis}`, screen);

		// outer must not exceed avail (or screen if avail is unknown)
		let outerCap = !isNone(availClamped) ? availClamped : screen;
		const limit = axis === "Height" ? maxOuterHeight : maxOuterWidth;
		if (limit) {
			outerCap = pyTruthy(outerCap) ? Math.min(num(outerCap), limit) : limit;
		}
		if (pyTruthy(outer) && pyTruthy(outerCap) && num(outer) > num(outerCap)) {
			const chrome = pyTruthy(inner) ? Math.max(0, num(outer) - num(inner)) : 0;
			config[`window.outer${axis}`] = outerCap;
			if (pyTruthy(inner))
				config[`window.inner${axis}`] = Math.max(1, num(outerCap) - chrome);
		}

		// inner must not exceed outer
		const outerClamped = get(config, `window.outer${axis}`, outer);
		const innerNow = config[`window.inner${axis}`];
		if (
			pyTruthy(innerNow) &&
			pyTruthy(outerClamped) &&
			num(innerNow) > num(outerClamped)
		) {
			config[`window.inner${axis}`] = outerClamped;
		}
	}
}

/**
 * Shrink screen.width/height down to the bounds of the real display, keeping
 * the taskbar delta. With measured bounds (the monitor, not a caller's screen)
 * the screen is left alone on a portrait or square monitor, and where shrinking
 * would leave it too narrow for a desktop (#699, #700). A landscape screen cut
 * on a landscape monitor stays landscape. Run clampWindowDimensions afterwards.
 */
export function clampScreenToDisplay(
	config: Config,
	maxWidth: number | null | undefined,
	maxHeight: number | null | undefined,
	measured = false,
): void {
	const caps = [
		["width", maxWidth],
		["height", maxHeight],
	] as const;
	if (measured) {
		if (maxWidth && maxHeight && maxHeight >= maxWidth) return;
		const width = num(config["screen.width"] ?? 0);
		if (
			width &&
			Math.min(width, maxWidth || width) <
				LAUNCHER_CONSTANTS.minDesktopScreenWidth
		)
			return;
	}
	for (const [axis, cap] of caps) {
		const screen = config[`screen.${axis}`];
		if (!(pyTruthy(screen) && pyTruthy(cap)) || num(screen) <= (cap as number))
			continue;
		const availKey =
			axis === "width" ? "screen.availWidth" : "screen.availHeight";
		const avail = config[availKey];
		config[`screen.${axis}`] = cap;
		if (pyTruthy(avail)) {
			config[availKey] = Math.max(
				1,
				(cap as number) - Math.max(0, num(screen) - num(avail)),
			);
		}
	}
}

/**
 * Keep the window box inside the screen: 0 <= screenX/Y <= screen - outer, and
 * inside the monitor's max*: CamoufoxWindow.sys.mjs moves the real window there.
 */
export function clampWindowPosition(
	config: Config,
	maxWidth?: number,
	maxHeight?: number,
): void {
	for (const [axis, posKey, cap] of [
		["Width", "window.screenX", maxWidth],
		["Height", "window.screenY", maxHeight],
	] as const) {
		const claimed = config[`screen.${axis.toLowerCase()}`];
		const screen =
			pyTruthy(claimed) && cap ? Math.min(num(claimed), cap) : claimed;
		const outer = config[`window.outer${axis}`];
		const pos = config[posKey];
		if (isNone(pos) || !(pyTruthy(screen) && pyTruthy(outer))) continue;
		config[posKey] = Math.max(0, Math.min(num(pos), num(screen) - num(outer)));
	}
}

/** The smallest screen mainstream hardware still ships. */
export const MODERN_SCREEN_FLOOR: readonly [number, number] = [1366, 768];
// A Mac has no 1366-wide panel. 1280x800 is the smallest screen fpgen records
// for Firefox on macOS, with 1280x832 and 1296x810 above it.
export const MAC_SCREEN_FLOOR: readonly [number, number] = [1280, 800];

/**
 * Lift netbook-era screen geometry to the modern floor, keeping the
 * screen-to-avail gaps. Call BEFORE clampScreenToDisplay.
 */
export function raiseScreenToModernFloor(
	config: Config,
	targetOs: string,
): void {
	const mac = targetOs === "mac";
	const [minW, minH] = mac ? MAC_SCREEN_FLOOR : MODERN_SCREEN_FLOOR;
	const sw = config["screen.width"];
	const sh = config["screen.height"];
	if (!(pyTruthy(sw) && pyTruthy(sh)) || (num(sw) >= minW && num(sh) >= minH))
		return;

	const aw = config["screen.availWidth"];
	const ah = config["screen.availHeight"];
	const gapW = pyTruthy(aw) ? num(sw) - num(aw) : null;
	const gapH = pyTruthy(ah) ? num(sh) - num(ah) : null;

	// A Mac takes the recorded screen whole: lifting one axis alone makes a size
	// no Mac reports.
	const newW = mac ? minW : Math.max(num(sw), minW);
	const newH = mac ? minH : Math.max(num(sh), minH);
	config["screen.width"] = newW;
	config["screen.height"] = newH;
	if (gapW !== null)
		config["screen.availWidth"] = Math.max(1, newW - Math.max(0, gapW));
	if (gapH !== null)
		config["screen.availHeight"] = Math.max(1, newH - Math.max(0, gapH));
}

// ---------------------------------------------------------------------------
// Media devices
// ---------------------------------------------------------------------------

let mediaDevicesCache: Record<string, any> | null = null;

/** Per-OS catalogue of common sound cards / headsets / displays / cameras. */
function loadMediaDevices(): Record<string, any> {
	mediaDevicesCache ??= loadDataFile<Record<string, any>>("media-devices.json");
	return mediaDevicesCache;
}

function weightedChoice<T extends Record<string, any>>(
	r: random.Random,
	items: T[],
): T {
	const w = (item: T) => (Object.hasOwn(item, "w") ? item.w : 1);
	const total = Number(pySum(items.map(w)));
	let x = r.random() * total;
	for (const item of items) {
		x -= w(item);
		if (x < 0) return item;
	}
	return items[items.length - 1];
}

// Share of machines with no microphone at all, and with a built-in camera.
const MEDIA_P_NO_MIC: Readonly<Record<string, number>> = {
	win: 0.08,
	mac: 0.0,
	lin: 0.2,
};
const MEDIA_P_BUILTIN_CAM: Readonly<Record<string, number>> = {
	win: 0.78,
	mac: 0.0,
	lin: 0.45,
};

/**
 * Draw one machine's media devices for `osKey` ('win'|'mac'|'lin'): the
 * mediaDevices:* config keys, counts plus aligned label and group lists.
 */
export function drawMediaDevices(
	osKey: string,
	seed: number | bigint | null | undefined,
): Config {
	const r = rng(seed);
	const catalogue = loadMediaDevices();
	const cat = pyTruthy(catalogue[osKey]) ? catalogue[osKey] : catalogue.win;
	const mics: Array<[string, string]> = [];
	const outs: Array<[string, string]> = [];
	const cams: Array<[string, string]> = [];
	let counter = 0;
	const group = () => {
		counter += 1;
		return `hw-${counter}`;
	};
	const add = (item: Record<string, any>, grp: string) => {
		for (const m of item.mics ?? []) mics.push([m, grp]);
		for (const o of item.outs ?? []) outs.push([o, grp]);
		if (pyTruthy(item.cam)) cams.push([item.cam, group()]);
	};

	// 1. the machine's own sound card (+ built-in camera on macOS models)
	const card = weightedChoice(r, cat.cards);
	const noMic = r.random() < (MEDIA_P_NO_MIC[osKey] ?? 0.0);
	const cardGrp = group();
	add(noMic ? { ...card, mics: [] } : card, cardGrp);
	// 2. a built-in laptop camera (Windows/Linux); rare on a mic-less tower
	const pCam = MEDIA_P_BUILTIN_CAM[osKey] ?? 0.0;
	if (r.random() < (noMic ? pCam * 0.3 : pCam)) {
		const builtin = (cat.cameras as any[]).filter((c) => !pyTruthy(c.mic));
		if (builtin.length) cams.push([weightedChoice(r, builtin).cam, group()]);
	}
	// 3. a headset / USB microphone
	if (r.random() < (cat.p_headset ?? 0.0))
		add(weightedChoice(r, cat.headsets), group());
	// 4. display audio (HDMI/DP)
	if (r.random() < (cat.p_display ?? 0.0))
		add(weightedChoice(r, cat.displays), group());
	// 5. an external webcam, usually with its own microphone
	if (r.random() < (cat.p_extra_camera ?? 0.0)) {
		const withMic = (cat.cameras as any[]).filter((c) => pyTruthy(c.mic));
		const external = withMic.length ? withMic : cat.cameras;
		const cam = weightedChoice(r, external);
		const grp = group();
		cams.push([cam.cam, grp]);
		if (pyTruthy(cam.mic)) mics.push([cam.mic, grp]);
	}
	// 6. PulseAudio exposes a monitor source per output as a capture device
	if (pyTruthy(cat.monitor_sources)) {
		for (const [label, grp] of [...outs])
			mics.push([`Monitor of ${label}`, grp]);
	}

	return {
		"mediaDevices:enabled": true,
		"mediaDevices:micros": mics.length,
		"mediaDevices:webcams": cams.length,
		"mediaDevices:speakers": outs.length,
		"mediaDevices:microphoneLabels": mics.map(([m]) => m),
		"mediaDevices:microphoneGroups": mics.map(([, g]) => g),
		"mediaDevices:webcamLabels": cams.map(([c]) => c),
		"mediaDevices:webcamGroups": cams.map(([, g]) => g),
		"mediaDevices:speakerLabels": outs.map(([o]) => o),
		"mediaDevices:speakerGroups": outs.map(([, g]) => g),
	};
}

/**
 * Give the identity a plausible set of media devices, drawn from the common
 * desktop population for its OS and seeded by the identity. Nothing is drawn
 * when the caller already set any mediaDevices: key.
 */
export function setMediaDevicesDefaults(
	config: Config,
	salt: number | bigint = 0,
): void {
	if (Object.keys(config).some((k) => k.startsWith("mediaDevices:"))) return;
	const plat = pyStr(get(config, "navigator.platform", ""));
	const osKey = plat.startsWith("Win")
		? "win"
		: plat.startsWith("Mac")
			? "mac"
			: "lin";
	Object.assign(config, drawMediaDevices(osKey, identitySeed(config, salt)));
}

/**
 * Intel's share of the x86 desktop CPUs running Firefox (Firefox Public Data
 * Report, week of 2026-11-02: Intel 76.86%, AMD 17.61%); fingerprints.py.
 */
export const X86_INTEL_SHARE: number = LAUNCHER_CONSTANTS.x86IntelShare;

/**
 * Fill in the identity's CPU (cpu:arch, cpu:manufacturer), as
 * fingerprints.set_cpu_default does. The GPU decides what it can (an Apple
 * GPU is an Apple ARM CPU, an Intel iGPU or Intel Mac an Intel one, a Radeon
 * iGPU an AMD one), then a core count only Intel ships; any other x86
 * identity's vendor is drawn at Firefox's own x86 split, seeded by the
 * identity. An ARM identity whose GPU names no single SoC maker keeps its
 * manufacturer unset: every ARM64 CPU computes alike. Run after the GPU and
 * navigator.hardwareConcurrency are final. Keys the caller set are kept.
 */
/** The CPU architecture the identity claims: its cpu:arch, else the one its GPU or core count implies, else x86. */
export function claimedCpuArch(config: Config, targetOs: string): string {
	return (
		(pyTruthy(config["cpu:arch"]) ? config["cpu:arch"] : null) ||
		hardwareCpu(config, targetOs)[0] ||
		"x86"
	);
}

function cpuMismatch(cpuArch: string, why: string): ValueError {
	return new ValueError(
		`This browser computes as an ${cpuArch} CPU (its launch's general.cpu_identity), so its contexts ` +
			`must claim one, and ${why}. Launch a separate browser for an identity with another CPU.`,
	);
}

export function setCpuDefault(
	config: Config,
	targetOs: string,
	salt: number | bigint = 0,
): void {
	let maker: string | null = hardwareCpu(config, targetOs)[1];
	const arch = claimedCpuArch(config, targetOs);
	if (!("cpu:arch" in config)) config["cpu:arch"] = arch;
	if ("cpu:manufacturer" in config || arch !== config["cpu:arch"]) return;
	if (!maker && arch === "x86") {
		const draw = rng((identitySeed(config, salt) ^ 0xc9d0) >>> 0).random();
		maker = draw < X86_INTEL_SHARE ? "intel" : "amd";
	}
	if (maker) config["cpu:manufacturer"] = maker;
}

// ---------------------------------------------------------------------------
// WebGL <-> screen coherence (#729)
// ---------------------------------------------------------------------------

/** Software rasterizers: never preferred, never screen-constrained. */
const SOFTWARE_RENDERERS: readonly string[] = [
	"llvmpipe",
	"Microsoft Basic Render Driver",
	"SwiftShader",
	"Generic Renderer",
];

/** Gecko renderer buckets that are discrete GPUs (no netbook shipped one). */
const DISCRETE_GPU_BUCKETS: ReadonlySet<string> = new Set([
	"GeForce 8800 GTX",
	"GeForce GTX 480",
	"GeForce GTX 980",
	"Radeon R9 200 Series",
]);

/** Netbook panels topped out at 1024x600; an area, not a per-axis floor. */
const NETBOOK_MAX_PIXELS = 1024 * 600;

const ANGLE_D3D_RE = /^ANGLE \([^,]*, (.*?) Direct3D.*\)$/s;
const ANGLE_VULKAN_RE = /^ANGLE \((.*)\) on Vulkan$/s;
const PCIE_SSE2_RE = /^(.*)\/PCIe?\/SSE2$/s;

/** Reduce a reported renderer to Gecko's sanitized device bucket. */
export function rendererBucket(renderer: string): string {
	let core = renderer.endsWith(", or similar")
		? renderer.slice(0, -", or similar".length)
		: renderer;
	let match = ANGLE_D3D_RE.exec(core) ?? ANGLE_VULKAN_RE.exec(core);
	if (match) core = match[1];
	match = PCIE_SSE2_RE.exec(core);
	if (match) core = match[1];
	return core.startsWith("NVIDIA ") ? core.slice("NVIDIA ".length) : core;
}

/** Whether `renderer` is a software rasterizer rather than real hardware. */
export function isSoftwareRenderer(
	renderer: string | null | undefined,
): boolean {
	return (
		!!renderer && SOFTWARE_RENDERERS.some((name) => renderer.includes(name))
	);
}

/** Whether `renderer` is a GPU that plausibly drives a `width` x `height` screen. */
export function gpuScreenIsPlausible(
	renderer: string | null | undefined,
	width: number | null | undefined,
	height: number | null | undefined,
): boolean {
	if (!renderer || !width || !height) return true;
	if (isSoftwareRenderer(renderer)) return true;
	if (!DISCRETE_GPU_BUCKETS.has(rendererBucket(renderer))) return true;
	return width * height > NETBOOK_MAX_PIXELS;
}

// ---------------------------------------------------------------------------
// Presets
// ---------------------------------------------------------------------------

/** The bundled-presets file for a Firefox version (v150 bundle from 149 up). */
export function selectPresetsFile(ffVersion?: string | number | null): string {
	let major = 0;
	if (ffVersion) {
		const parsed = Number.parseInt(
			String(ffVersion).split(".", 1)[0].trim(),
			10,
		);
		major = /^\s*[+-]?\d+\s*$/.test(String(ffVersion).split(".", 1)[0])
			? parsed
			: 0;
	}
	if (major >= PRESETS_V150_MIN_FF && fs.existsSync(PRESETS_V150_FILE))
		return PRESETS_V150_FILE;
	return PRESETS_FILE;
}

/** Load the bundled fingerprint presets. */
export function loadPresets(
	ffVersion?: string | number | null,
): PresetBundle | null {
	const file = selectPresetsFile(ffVersion);
	const cached = PRESETS_CACHE.get(file);
	if (cached) return cached;
	if (!fs.existsSync(file)) return null;
	const bundle = JSON.parse(fs.readFileSync(file, "utf-8")) as PresetBundle;
	PRESETS_CACHE.set(file, bundle);
	return bundle;
}

const OS_TO_PRESET_KEY: Readonly<Record<string, string>> = {
	windows: "windows",
	macos: "macos",
	linux: "linux",
	win: "windows",
	mac: "macos",
	lin: "linux",
};

/**
 * A preset's screen is CSS pixels for the ratio it was recorded at, and headless
 * reports 1: 1280x720 recorded at 1.5 would read as a size no device ships at 1.
 * Swaps in one of the bundle's own screens recorded at 1 (Python:
 * resample_screen_for_dpr1); only the size, the available screen follows later.
 */
export function resampleScreenForDpr1(
	config: Config,
	targetOs: string,
	sourceDpr: number | null | undefined,
	ffVersion: string | number | null | undefined,
	seed: number,
): void {
	if (!sourceDpr || Math.abs(sourceDpr - 1) < 0.02) return;
	if (isNone(config["screen.width"]) || isNone(config["screen.height"])) return;
	const bundle = loadPresets(ffVersion)?.presets as
		| Record<string, Preset[]>
		| undefined;
	const pool = (bundle?.[OS_TO_PRESET_KEY[targetOs] ?? targetOs] ?? [])
		.map((p) => p.screen ?? {})
		.filter(
			(s) =>
				s.width &&
				s.devicePixelRatio &&
				Math.abs(s.devicePixelRatio - 1) < 0.02,
		);
	// No bundled screen at 1: keep the preset's rather than invent one
	if (!pool.length) return;
	const screen = rng(seed).choice(pool);
	config["screen.width"] = screen.width;
	config["screen.height"] = screen.height;
}

/**
 * A random preset for the given OS (or OSes), or null when none is bundled.
 * Draws from python-random's module-level `choice` (Python's random.choice).
 */
export function getRandomPreset(
	os?: string | readonly string[] | null,
	ffVersion?: string | number | null,
): Preset | null {
	const presets = loadPresets(ffVersion);
	if (!pyTruthy(presets)) return null;
	let osKeys: string[];
	if (os?.length) {
		const names = typeof os === "string" ? [os] : [...os];
		osKeys = names.map((o) => OS_TO_PRESET_KEY[o] ?? o);
	} else {
		osKeys = ["macos", "windows", "linux"];
	}
	const candidates: Preset[] = [];
	for (const key of osKeys) {
		candidates.push(
			...((presets?.presets as Record<string, Preset[]> | undefined)?.[key] ??
				[]),
		);
	}
	if (!candidates.length) return null;
	return random.choice(candidates);
}

// Tokens that name the machine rather than the platform.
const APP_VERSION_DROPPED: ReadonlySet<string> = new Set([
	"Win64",
	"x64",
	"Mobile",
	"Tablet",
]);

/**
 * The appVersion Firefox reports for a browser sending this user agent:
 * "5.0 (<OS tokens>)" without the architecture, the Gecko revision, or the
 * Windows build number.
 */
export function appVersionFromUserAgent(
	userAgent: string | null | undefined,
): string | null {
	const block = /^Mozilla\/5\.0 \(([^)]*)\)/.exec(userAgent ?? "");
	if (!block) return null;
	const kept: string[] = [];
	for (const token of block[1].split(";").map((part) => part.trim())) {
		if (
			token.startsWith("rv:") ||
			APP_VERSION_DROPPED.has(token) ||
			token.startsWith("Linux ") ||
			token.startsWith("Intel Mac OS X")
		) {
			continue;
		}
		kept.push(token.startsWith("Windows") ? "Windows" : token);
	}
	return kept.length ? `5.0 (${kept.join("; ")})` : null;
}

/**
 * Sets navigator.appVersion the way Firefox computes it: from the userAgent.
 * Left unset it falls through to the HOST's value; taken from fpgen it is a
 * draw of its own, and fpgen pairs some Linux user agents with "5.0 (Windows)".
 */
function setAppVersion(config: Config): void {
	const derived = appVersionFromUserAgent(config["navigator.userAgent"] ?? "");
	if (derived) config["navigator.appVersion"] = derived;
}

/**
 * A drawn Linux identity is Ubuntu's Firefox, whose fonts and voices it has
 * (ci/tribal-rules.yml drawn-linux-identity-is-ubuntus-firefox). Call it after
 * every seeded draw: identitySeed() hashes the user agent.
 */
export function presentUbuntuFirefox(config: Config): void {
	const ua = String(config["navigator.userAgent"] ?? "");
	const ubuntu = ua.replace(
		"(X11; Linux x86_64;",
		"(X11; Ubuntu; Linux x86_64;",
	);
	if (ubuntu !== ua) {
		config["navigator.userAgent"] = ubuntu;
		setAppVersion(config);
	}
}

function oscpuFromPlatform(plat: string): string | null {
	if (plat === "MacIntel") return "Intel Mac OS X 10.15";
	if (plat === "Win32") return "Windows NT 10.0; Win64; x64";
	if (plat.includes("Linux") || plat.includes("linux")) return "Linux x86_64";
	return null;
}

/**
 * Convert a real fingerprint preset to CAMOU_CONFIG format.
 *
 * `salt` (identitySalt) keys the font/voice draws; undefined draws a fresh
 * one, so two users of the same recorded device do not share its font list.
 */
export function fromPreset(
	preset: Preset,
	ffVersion?: string | number | null,
	salt?: number | bigint | null,
): Config {
	const s = isNone(salt) ? identitySalt() : (salt as number | bigint);
	const config: Config = {};

	const nav: Record<string, any> = preset.navigator ?? {};
	refuseEmptyIdentity({ "navigator.userAgent": nav.userAgent });
	if (pyTruthy(nav.userAgent)) {
		let ua: string = nav.userAgent;
		if (ffVersion) {
			ua = ua.replace(/Firefox\/\d+\.0/g, `Firefox/${ffVersion}.0`);
			ua = ua.replace(/rv:\d+\.0/g, `rv:${ffVersion}.0`);
		}
		config["navigator.userAgent"] = ua;
	}
	if (pyTruthy(nav.platform)) config["navigator.platform"] = nav.platform;
	if (pyTruthy(nav.hardwareConcurrency))
		config["navigator.hardwareConcurrency"] = nav.hardwareConcurrency;
	if (pyTruthy(nav.oscpu)) {
		config["navigator.oscpu"] = nav.oscpu;
	} else if (pyTruthy(nav.platform)) {
		const oscpu = oscpuFromPlatform(nav.platform);
		if (oscpu) config["navigator.oscpu"] = oscpu;
	}
	setAppVersion(config);
	if (Object.hasOwn(nav, "maxTouchPoints"))
		config["navigator.maxTouchPoints"] = nav.maxTouchPoints;

	const screen: Record<string, any> = preset.screen ?? {};
	if (pyTruthy(screen.width)) config["screen.width"] = screen.width;
	if (pyTruthy(screen.height)) config["screen.height"] = screen.height;
	if (pyTruthy(screen.colorDepth)) {
		config["screen.colorDepth"] = screen.colorDepth;
		config["screen.pixelDepth"] = screen.colorDepth;
	}
	if (pyTruthy(screen.availWidth))
		config["screen.availWidth"] = screen.availWidth;
	if (pyTruthy(screen.availHeight))
		config["screen.availHeight"] = screen.availHeight;

	const webgl: Record<string, any> = preset.webgl ?? {};
	if (pyTruthy(webgl.unmaskedVendor))
		config["webGl:vendor"] = webgl.unmaskedVendor;
	if (pyTruthy(webgl.unmaskedRenderer))
		config["webGl:renderer"] = webgl.unmaskedRenderer;

	if (pyTruthy(preset.timezone)) config.timezone = preset.timezone;

	const plat: string = nav.platform ?? "";
	let targetOs: string;
	if (plat === "MacIntel") targetOs = "macos";
	else if (plat === "Win32") targetOs = "windows";
	else if (plat.includes("Linux") || plat.includes("linux")) targetOs = "linux";
	else targetOs = "macos";

	const presetKey = `${pyStr(config["navigator.userAgent"])} / ${pyStr(config["webGl:renderer"])}`;
	try {
		config.fonts = generateRandomFontSubset(targetOs, identitySeed(config, s));
	} catch (e) {
		if (!isPyError(e, "OSError", "ValueError")) throw e;
		FallbackWarning.warn(
			"Drawing the font list",
			pyTruthy(preset.fonts)
				? "the preset's recorded fonts"
				: "the browser's own fonts",
			e,
			presetKey,
		);
		if (pyTruthy(preset.fonts)) {
			const fonts = [...(preset.fonts as string[])];
			ensureMarkerFonts(
				fonts,
				{
					macos: MACOS_MARKER_FONTS,
					windows: WINDOWS_MARKER_FONTS,
					linux: LINUX_MARKER_FONTS,
				}[targetOs] ?? MACOS_MARKER_FONTS,
			);
			config.fonts = fonts;
		}
	}
	try {
		Object.assign(
			config,
			drawVoiceConfig(targetOs, null, identitySeed(config, s)),
		);
	} catch (e) {
		if (!isPyError(e, "OSError", "ValueError", "KeyError")) throw e;
		FallbackWarning.warn(
			"Drawing the speech voices",
			pyTruthy(preset.speechVoices)
				? "the preset's recorded voices"
				: "the browser's own voices",
			e,
			presetKey,
		);
		if (pyTruthy(preset.speechVoices)) {
			config.voices = normalizePresetVoices(
				preset.speechVoices as Array<string | VoiceObject>,
				targetOs,
			);
		}
	}
	return config;
}

// ---------------------------------------------------------------------------
// Per-context fingerprints
// ---------------------------------------------------------------------------

export interface InitValues {
	canvasSeed?: number;
	navigatorPlatform?: string;
	navigatorOscpu?: string;
	navigatorUserAgent?: string;
	navigatorAppVersion?: string;
	hardwareConcurrency?: number;
	webglVendor?: string;
	webglRenderer?: string;
	hevcSupport?: "yes" | "no" | "real";
	screenWidth?: number;
	screenHeight?: number;
	screenColorDepth?: number;
	timezone?: string;
	fontList?: string[];
	speechVoices?: Array<string | VoiceObject> | { speechd: SpeechdGrid };
	webrtcIP?: string;
}

/**
 * The JavaScript init script that calls the per-context window.setXxx()
 * functions. Those self-destruct after their first call, so they must run
 * via addInitScript.
 */
export function buildInitScript(values: InitValues): string {
	const lines = ["(function(v) {", "  var w = window;"];

	const setters: Array<[keyof InitValues, string]> = [
		["canvasSeed", "setCanvasSeed"],
		["navigatorPlatform", "setNavigatorPlatform"],
		["navigatorOscpu", "setNavigatorOscpu"],
		["navigatorUserAgent", "setNavigatorUserAgent"],
		["navigatorAppVersion", "setNavigatorAppVersion"],
		["hardwareConcurrency", "setNavigatorHardwareConcurrency"],
		["webglVendor", "setWebGLVendor"],
		["webglRenderer", "setWebGLRenderer"],
		["hevcSupport", "setHevcSupport"],
	];
	for (const [key, fnName] of setters) {
		const val = values[key];
		if (!isNone(val)) {
			lines.push(
				`  if (typeof w.${fnName} === "function") w.${fnName}(${pyJsonDumps(val)});`,
			);
		}
	}

	// Screen dimensions (requires width + height together)
	const sw = values.screenWidth;
	const sh = values.screenHeight;
	if (pyTruthy(sw) && pyTruthy(sh)) {
		lines.push(
			`  if (typeof w.setScreenDimensions === "function") w.setScreenDimensions(${sw}, ${sh});`,
		);
		const scd = values.screenColorDepth;
		if (pyTruthy(scd)) {
			lines.push(
				`  if (typeof w.setScreenColorDepth === "function") w.setScreenColorDepth(${scd});`,
			);
		}
	}

	// Timezone -- only with an explicit value; MaskConfig handles the rest.
	const tz = values.timezone;
	if (pyTruthy(tz)) {
		lines.push(
			`  if (typeof w.setTimezone === "function") w.setTimezone(${pyJsonDumps(tz)});`,
		);
	}

	// WebRTC IP
	const ip = values.webrtcIP;
	if (pyTruthy(ip)) {
		validateIP(ip as string);
		const fnName = validIPv4(ip as string) ? "setWebRTCIPv4" : "setWebRTCIPv6";
		lines.push(
			`  if (typeof w.${fnName} === "function") w.${fnName}(${pyJsonDumps(ip)});`,
		);
	}

	// Font list (comma-separated)
	const fontList = values.fontList;
	if (fontList?.length) {
		lines.push(
			`  if (typeof w.setFontList === "function") w.setFontList(${pyJsonDumps(fontList.join(","))});`,
		);
	}

	// Speech voices: comma-separated names, or a Linux identity's
	// speech-dispatcher grid as JSON
	const voices = values.speechVoices;
	if (voices && !Array.isArray(voices)) {
		lines.push(
			`  if (typeof w.setSpeechVoices === "function") w.setSpeechVoices(${pyJsonDumps(asciiJson(voices))});`,
		);
	} else if (voices?.length) {
		const names = voices.map((v) =>
			v !== null && typeof v === "object" ? v.name : v,
		);
		lines.push(
			`  if (typeof w.setSpeechVoices === "function") w.setSpeechVoices(${pyJsonDumps(names.join(","))});`,
		);
	}

	lines.push("})();");
	return lines.join("\n");
}

/** Python's json.dumps(value, separators=(",", ":")) for plain JSON data. */
function asciiJson(value: unknown): string {
	return JSON.stringify(value).replace(
		/[\u007f-\uffff]/g,
		(c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, "0")}`,
	);
}

/** json.dumps() with its defaults (ASCII-escaped, ", " / ": " separators) for scalars. */
function pyJsonDumps(value: unknown): string {
	if (typeof value === "string") {
		return JSON.stringify(value).replace(
			/[\u007f-\uffff]/g,
			(c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, "0")}`,
		);
	}
	if (typeof value === "boolean") return value ? "true" : "false";
	if (isNone(value)) return "null";
	if (typeof value === "number" && !Number.isSafeInteger(value)) {
		if (Number.isNaN(value)) return "NaN";
		if (!Number.isFinite(value)) return value > 0 ? "Infinity" : "-Infinity";
		return pyStr(value);
	}
	return String(value);
}

export interface ContextFingerprint {
	init_script: string;
	context_options: Record<string, any>;
	config: Config;
	preset: Preset;
}

/** Whether a Firefox on this OS decodes HEVC. */
export function claimsHevc(osKey: TargetOS): boolean {
	return osKey === "win" || osKey === "mac";
}

/**
 * Fingerprint values for a single per-context identity: the init script plus
 * the Playwright context options (camelCase, for playwright-core).
 *
 * By default an fpgen fingerprint is generated; pass a preset to use a real
 * recorded one instead.
 *
 * @param timezone IANA timezone; takes priority over the preset's.
 * @param locale BCP-47 locale; also sets context_options.locale.
 * @param config_overrides CAMOU_CONFIG keys applied after the config is built
 *   and before the init script is rendered.
 * @param webgl_config The [vendor, renderer] a drawn identity claims, instead
 *   of drawing one.
 * @param canvas_seed Draw a canvas noise seed for setCanvasSeed(). NewContext
 *   passes false on a browser whose canvas the RFP placeholder covers.
 * @param cpu_arch The CPU architecture the browser computes as
 *   (utils.launchCpuArch). A drawn GPU is one that sits beside it; an identity
 *   that claims another throws ValueError.
 */
/**
 * [width, height] a launch's windows add around the viewport. claimedOs is the
 * launch's: the widget is process-wide, so every context has it (#882).
 */
export function windowFrame(
	claimedOs: "win" | "mac" | "lin",
	headless: boolean,
	virtualDisplay: boolean,
	maximized: boolean,
): [number, number] {
	const table = LAUNCHER_CONSTANTS.windowFrame;
	if (headless)
		return table.headless[
			claimedOs === "lin" && maximized ? "linMaximized" : claimedOs
		];
	if (virtualDisplay) return table.virtualDisplay;
	if (process.platform === "win32") return table.windowsHost[claimedOs];
	// A desktop's window manager or a macOS host decides it: not known here.
	return table.largest;
}

/** The launch window and screen NewBrowser records on a browser (#164). */
export interface LaunchWindow {
	outer: [number, number];
	inner: [number | null, number | null];
	screen: [number | null, number | null];
	/** What a window adds around the viewport; absent, the largest measured. */
	frame?: [number, number];
}

function isLaunchWindow(v: unknown): v is LaunchWindow {
	return (
		typeof v === "object" &&
		v !== null &&
		(["outer", "inner", "screen"] as const).every(
			(k) => Array.isArray((v as any)[k]) && (v as any)[k].length === 2,
		)
	);
}

export function generateContextFingerprint({
	preset,
	os,
	ff_version,
	webrtc_ip,
	timezone,
	locale,
	config_overrides,
	webgl_config,
	canvas_seed = true,
	launch_window,
	cpu_arch,
	launch_cores,
	hevc_host,
}: {
	preset?: Preset | null;
	os?: string | null;
	ff_version?: string | null;
	webrtc_ip?: string | null;
	timezone?: string | null;
	locale?: string | null;
	config_overrides?: Config | null;
	webgl_config?: [string, string] | null;
	canvas_seed?: boolean;
	/** The browser's launch window, as attachLaunchWindow records it. The window
	 * is process-wide, so the context's viewport becomes the launch inner size
	 * (or, when the launch set none, the preset viewport clamped inside the
	 * launch outer window) and its screen is made to hold the window (#164). */
	launch_window?: LaunchWindow | null;
	cpu_arch?: string | null;
	/** The browser's navigator.hardwareConcurrency (utils.launchCoreCount). The
	 * identity claims it, or the next lower count its machine has (#717). */
	launch_cores?: number | null;
	/** The host OS of a browser whose HEVC claim the launcher owns
	 * (utils.launchHevcHost). The init script then tells the context to answer
	 * HEVC as the host's decoder for that OS, and as its own OS does otherwise;
	 * unset sends nothing, so the launch's claim answers. */
	hevc_host?: TargetOS | null;
} = {}): ContextFingerprint {
	refuseEmptyIdentity(config_overrides ?? {});
	// Only a well-formed record counts; anything else is no record.
	const lw = isLaunchWindow(launch_window) ? launch_window : null;
	let config: Config;
	let nav: Record<string, any>;
	let screen: Record<string, any>;
	let webgl: Record<string, any>;
	let resolvedPreset: Preset;

	if (!isNone(preset)) {
		const p = preset as Preset;
		config = fromPreset(p, ff_version);
		nav = p.navigator ?? {};
		screen = p.screen ?? {};
		webgl = p.webgl ?? {};
		resolvedPreset = p;
	} else {
		if (!os && cpu_arch) os = drawOsForCpu(cpu_arch);
		const fp = generateFingerprint({
			os: os ?? undefined,
			intelMac: cpu_arch === "x86",
		});
		config = fromFpgen(fp, ff_version);
		// fpgen's Linux pool now and then pairs the Linux UA with a Windows
		// platform and oscpu. launchOptions() corrects that; this path did not,
		// so ~1.6% of Linux contexts said Win32 -- and, since the OS below is
		// read from the platform, drew Windows fonts and voices as well.
		if (pyStr(get(config, "navigator.userAgent", "")).includes("Linux"))
			fixNavigatorArch(config, "lin");

		// A fresh identity: every seeded draw below gets its own salt.
		const salt = identitySalt();

		const osName = targetOsFromPlatform(
			pyStr(get(config, "navigator.platform", "")),
		);

		if (!("fonts" in config)) {
			try {
				config.fonts = generateRandomFontSubset(
					osName,
					identitySeed(config, salt),
				);
			} catch (e) {
				if (!isPyError(e, "OSError", "ValueError")) throw e;
				FallbackWarning.warn(
					"Drawing the font list",
					"the browser's launch-time fonts",
					e,
					config["navigator.userAgent"],
				);
			}
		}
		if (!("voices" in config) && !("voices:speechd" in config)) {
			try {
				Object.assign(
					config,
					drawVoiceConfig(osName, null, identitySeed(config, salt)),
				);
			} catch (e) {
				if (!isPyError(e, "OSError", "ValueError", "KeyError")) throw e;
				FallbackWarning.warn(
					"Drawing the speech voices",
					"the browser's launch-time voices",
					e,
					config["navigator.userAgent"],
				);
			}
		}
		if (!("navigator.oscpu" in config)) {
			const oscpu = oscpuFromPlatform(
				pyStr(get(config, "navigator.platform", "")),
			);
			if (oscpu) config["navigator.oscpu"] = oscpu;
		}

		if (
			!pyTruthy(config["webGl:vendor"]) ||
			!pyTruthy(config["webGl:renderer"])
		) {
			const osMap: Record<string, TargetOS> = {
				macos: "mac",
				linux: "lin",
				windows: "win",
			};
			let targetOs: TargetOS | undefined = osMap[os ?? ""];
			if (!targetOs) {
				const plat = pyStr(get(config, "navigator.platform", ""));
				targetOs =
					plat === "Win32"
						? "win"
						: plat.includes("Linux") || plat.includes("linux")
							? "lin"
							: "mac";
			}
			// Same coherence treatment launchOptions applies (#729): lift netbook
			// geometry, then keep the GPU consistent with the resulting screen.
			raiseScreenToModernFloor(config, targetOs);
			// Before the draw, so the GPU is one that sits beside these cores.
			if (launch_cores)
				config["navigator.hardwareConcurrency"] = fitCoreCount(
					launch_cores,
					targetOs,
					webgl_config?.[1],
					cpu_arch,
				);
			let webglFp: ReturnType<typeof webglForGpu>;
			if (webgl_config) webglFp = webglForGpu(targetOs, ...webgl_config);
			else {
				try {
					webglFp = sampleWebglForScreen(
						targetOs,
						config["screen.width"],
						config["screen.height"],
						undefined,
						config["navigator.hardwareConcurrency"],
						cpu_arch ? { "cpu:arch": cpu_arch } : null,
					);
				} catch (e) {
					if (!cpu_arch || !isPyError(e, "ValueError")) throw e;
					throw cpuMismatch(
						cpu_arch,
						`no ${targetOs} GPU fpgen recorded can stand beside it (${(e as Error).message})`,
					);
				}
			}
			delete webglFp.webGl2Enabled;
			Object.assign(config, webglFp);
		}

		presentUbuntuFirefox(config);

		nav = {
			platform: config["navigator.platform"],
			hardwareConcurrency: config["navigator.hardwareConcurrency"],
		};
		screen = {
			width: config["screen.width"],
			height: config["screen.height"],
			colorDepth: config["screen.colorDepth"],
			devicePixelRatio: null,
		};
		webgl = {
			unmaskedVendor: config["webGl:vendor"],
			unmaskedRenderer: config["webGl:renderer"],
		};
		resolvedPreset = { navigator: nav, screen, webgl };
	}

	// Fork-only canvas noise seed (browser/patches/canvas-spoofing.patch); neither
	// source above carries one.
	if (canvas_seed && !("canvas:seed" in config))
		config["canvas:seed"] = random.randint(1, 4_294_967_295);

	// #164: the launch window is process-wide, so a context's screen must hold
	// it. When the drawn screen cannot, claim the launch's own screen, which
	// launchOptions already made hold the window.
	if (lw) {
		const [ow, oh] = lw.outer;
		const [lsw, lsh] = lw.screen;
		const sw0 = screen.width;
		const sh0 = screen.height;
		const holds =
			pyTruthy(sw0) && pyTruthy(sh0) && num(sw0) >= ow && num(sh0) >= oh;
		if (!holds && pyTruthy(lsw) && pyTruthy(lsh)) {
			screen = { ...screen, width: lsw, height: lsh };
			config["screen.width"] = lsw;
			config["screen.height"] = lsh;
		}
	}

	if (timezone) config.timezone = timezone;
	if (locale) {
		const parsed = normalizeLocale(locale);
		config["locale:language"] = parsed.language;
		config["locale:region"] = parsed.region;
		config["navigator.language"] = parsed.asString;
		if (parsed.script) config["locale:script"] = parsed.script;
	}

	// Every context runs on the browser's cores (#717). Fitted again now the GPU is
	// final: an Apple Silicon one drawn beside a count below 8 starts at 8.
	if (launch_cores)
		config["navigator.hardwareConcurrency"] = fitCoreCount(
			launch_cores,
			osKeyOf(
				targetOsFromPlatform(pyStr(get(config, "navigator.platform", ""))),
			),
			config["webGl:renderer"],
			cpu_arch,
		);

	if (config_overrides) {
		const overrides = { ...config_overrides };
		dropAudioSeed(overrides);
		Object.assign(config, overrides);
	}

	if (cpu_arch) {
		const claimed = claimedCpuArch(
			config,
			targetOsFromPlatform(pyStr(get(config, "navigator.platform", ""))),
		);
		if (claimed !== cpu_arch)
			throw cpuMismatch(cpu_arch, `this identity claims an ${claimed} CPU`);
	}

	// The one zone the init script and the context options take, a preset's included.
	if (pyTruthy(config.timezone)) validateTimezone(config.timezone);

	const initValues: InitValues = {
		canvasSeed: config["canvas:seed"],
		navigatorPlatform: nav.platform,
		navigatorOscpu: config["navigator.oscpu"],
		navigatorUserAgent: config["navigator.userAgent"],
		navigatorAppVersion: config["navigator.appVersion"],
		// The config's: a preset's own count is in it until the launch's or an override replaces it.
		hardwareConcurrency: config["navigator.hardwareConcurrency"],
		webglVendor: webgl.unmaskedVendor,
		webglRenderer: webgl.unmaskedRenderer,
		screenWidth: screen.width,
		screenHeight: screen.height,
		screenColorDepth: screen.colorDepth,
		// config's, as the context options: the argument or an override replaced
		// the preset's there.
		timezone: config.timezone,
		fontList: config.fonts,
		speechVoices:
			"voices:speechd" in config
				? { speechd: config["voices:speechd"] }
				: config.voices,
		webrtcIP: webrtc_ip || "",
	};
	if (hevc_host && nav.platform) {
		// The OS the init script states, not the `os` asked for (#739).
		const contextOs = osKeyOf(targetOsFromPlatform(pyStr(nav.platform)));
		initValues.hevcSupport =
			contextOs === hevc_host ? "real" : claimsHevc(contextOs) ? "yes" : "no";
	}
	const initScript = buildInitScript(initValues);

	const contextOptions: Record<string, any> = {};
	const ua = config["navigator.userAgent"];
	if (pyTruthy(ua)) contextOptions.userAgent = ua;
	const sw = screen.width;
	const sh = screen.height;
	if (pyTruthy(sw) && pyTruthy(sh)) {
		const [iw, ih] = lw ? lw.inner : [null, null];
		if (pyTruthy(iw) && pyTruthy(ih)) {
			// The launch window's own inner size: inner <= outer by construction.
			contextOptions.viewport = { width: iw, height: ih };
		} else if (lw) {
			// No launch inner (fpgen leaves window.inner* unmapped): the preset
			// viewport, held inside the launch outer window by
			// clampWindowDimensions' inner <= outer rule.
			const win: Config = {
				"window.outerWidth": lw.outer[0],
				"window.outerHeight": lw.outer[1],
				"window.innerWidth": sw,
				"window.innerHeight": Math.max(num(sh) - 28, 600),
			};
			clampWindowDimensions(win);
			contextOptions.viewport = {
				width: win["window.innerWidth"],
				height: win["window.innerHeight"],
			};
		} else {
			// A browser NewBrowser did not launch carries no record, so the
			// preset-sized viewport stays and #164 can still happen there.
			contextOptions.viewport = { width: sw, height: Math.max(sh - 28, 600) };
		}
		// The window is the viewport plus its frame, and no desktop shows one larger
		// than the available screen, which the browser reports by the context's OS (#882).
		const [fw, fh] = lw?.frame ?? LAUNCHER_CONSTANTS.windowFrame.largest;
		const taskbar =
			BASELINE_TASKBAR_HEIGHT[
				osKeyOf(
					targetOsFromPlatform(pyStr(get(config, "navigator.platform", ""))),
				)
			];
		const viewport = contextOptions.viewport;
		viewport.width = Math.max(1, Math.min(viewport.width, num(sw) - fw));
		viewport.height = Math.max(
			1,
			Math.min(viewport.height, num(sh) - taskbar - fh),
		);
	}
	const dpr = screen.devicePixelRatio;
	if (pyTruthy(dpr)) contextOptions.deviceScaleFactor = dpr;
	const tz = config.timezone;
	if (pyTruthy(tz)) contextOptions.timezoneId = tz;
	const navLang = config["navigator.language"];
	if (pyTruthy(navLang)) contextOptions.locale = navLang;

	return {
		init_script: initScript,
		context_options: contextOptions,
		config,
		preset: resolvedPreset,
	};
}

// ---------------------------------------------------------------------------
// fpgen fingerprints
// ---------------------------------------------------------------------------

/** Casts an fpgen fingerprint node onto Camoufox config properties. */
function castToProperties(
	camoufoxData: Config,
	castEnum: Record<string, any>,
	fpDict: Record<string, any>,
	ffVersion?: string | number | null,
): void {
	for (const [key, raw] of Object.entries(fpDict)) {
		// Ignore non-truthy values
		if (!pyTruthy(raw)) continue;
		const typeKey = castEnum[key];
		if (!pyTruthy(typeKey)) continue;
		if (isPlainObject(raw)) {
			castToProperties(camoufoxData, typeKey, raw, ffVersion);
			continue;
		}
		let data: any = raw;
		// fpgen carries header values as a list; a single string is the value.
		if (Array.isArray(data)) {
			if (data.length === 1 && typeof data[0] === "string") data = data[0];
			else continue;
		}
		if (
			typeof typeKey === "string" &&
			typeKey.startsWith("screen.") &&
			(typeof data === "boolean" ||
				(typeof data === "number" && Number.isInteger(data))) &&
			Number(data) < 0
		) {
			data = 0;
		}
		if (ffVersion && typeof data === "string") {
			data = data.replace(
				/(?<!\d)(1[0-9]{2})(\.0)(?!\d)/g,
				(_m, _v, dot) => `${ffVersion}${dot}`,
			);
		}
		camoufoxData[typeKey] = data;
	}
}

/** Sets window.screenY from the generated screenX value. */
function handleScreenXY(
	camoufoxData: Config,
	fingerprint: Record<string, any>,
): void {
	if ("window.screenY" in camoufoxData) return;
	const screen = pyTruthy(fingerprint.screen) ? fingerprint.screen : {};
	const window = pyTruthy(fingerprint.window) ? fingerprint.window : {};
	const screenX = window.screenX;
	if (!pyTruthy(screenX)) {
		camoufoxData["window.screenX"] = 0;
		camoufoxData["window.screenY"] = 0;
		return;
	}
	if (Number.isInteger(screenX) && screenX >= -50 && screenX <= 50) {
		camoufoxData["window.screenY"] = screenX;
		return;
	}
	// The generator thinks the browser is windowed. Randomly generate a screenY.
	const screenY = num(screen.availHeight || 0) - num(window.outerHeight || 0);
	if (screenY === 0) camoufoxData["window.screenY"] = 0;
	else if (screenY > 0)
		camoufoxData["window.screenY"] = random.randrange(0, screenY);
	else camoufoxData["window.screenY"] = random.randrange(screenY, 0);
}

/** Converts an fpgen fingerprint to a Camoufox config. */
export function fromFpgen(
	fingerprint: Record<string, any>,
	ffVersion?: string | number | null,
): Config {
	const camoufoxData: Config = {};
	castToProperties(camoufoxData, FPGEN_DATA, fingerprint, ffVersion);
	handleScreenXY(camoufoxData, fingerprint);
	setAppVersion(camoufoxData);
	return camoufoxData;
}

/** Sets a custom outer window size and centers it in the screen (in place). */
export function handleWindowSize(
	fp: Record<string, any>,
	outerWidth: number,
	outerHeight: number,
): void {
	fp.screen ??= {};
	fp.window ??= {};
	const screen = fp.screen;
	const window = fp.window;

	window.screenX =
		(window.screenX || 0) +
		Math.floor(((screen.width || outerWidth) - outerWidth) / 2);
	window.screenY = Math.floor(
		((screen.height || outerHeight) - outerHeight) / 2,
	);

	if (pyTruthy(window.innerWidth)) {
		window.innerWidth = Math.max(
			outerWidth - (window.outerWidth || 0) + window.innerWidth,
			0,
		);
	}
	if (pyTruthy(window.innerHeight)) {
		window.innerHeight = Math.max(
			outerHeight - (window.outerHeight || 0) + window.innerHeight,
			0,
		);
	}
	window.outerWidth = outerWidth;
	window.outerHeight = outerHeight;
}

export interface GenerateFingerprintOptions {
	/** Outer window size [width, height], applied after generation. */
	window?: readonly [number, number] | null;
	/** A bound on the generated screen (best-effort, see below). */
	screen?: Screen | null;
	/** Camoufox OS name(s): 'linux', 'macos', 'windows' (or lin/mac/win). */
	os?: string | readonly string[] | null;
	/** For an x86 CPU: a drawn Mac has an Intel Mac's screen and cores. */
	intelMac?: boolean;
	/** Any other fpgen conditions. */
	[condition: string]: any;
}

/**
 * Generates a Firefox fingerprint with fpgen (the model must be installed:
 * `await ensureModel()` from fpgen).
 *
 * `screen` bounds the generated screen; `window` overrides the outer window
 * size afterwards; `os` is Camoufox's name for the platform, or several;
 * `intelMac` gives a Mac, if one is drawn, an Intel Mac's screen and cores,
 * whose GPU fits no other (#463); anything else is passed to fpgen as a
 * condition.
 */
export function generateFingerprint({
	window,
	screen,
	os,
	intelMac,
	...conditions
}: GenerateFingerprintOptions = {}): Record<string, any> {
	if (intelMac) {
		if (os !== "macos") {
			// fpgen conditions each node on its own, so "this screen only on a
			// Mac" takes a second draw (#679).
			const drawn = generateFingerprint({ window, screen, os, ...conditions });
			if (drawn.os.toLowerCase() !== "macos") return drawn;
			os = "macos";
		}
		Object.assign(conditions, intelMacConditions());
	}
	if (os?.length) {
		const names = typeof os === "string" ? [os] : [...os];
		const resolved = names.map((n) => {
			const v = FPGEN_OS[String(n).toLowerCase()];
			if (!v) throw new Error(`Unknown OS for fingerprint generation: '${n}'`);
			return v;
		});
		// fpgen takes one value or a predicate, not a list of alternatives.
		// DIVERGENCE from Python: fpgen hands a predicate the CASEFOLDED value
		// ("linux"), so Python's `lambda v: v in set(resolved)` compares it with
		// "Linux" and never matches -- os=['linux', 'windows'] always raises
		// InvalidConstraints there. The comparison here is casefolded, so a
		// list of OSes works.
		const allowed = new Set(resolved.map((r) => r.toLowerCase()));
		conditions.os =
			resolved.length === 1
				? resolved[0]
				: (v: unknown) => allowed.has(String(v).toLowerCase());
	}
	const bound = screen?.asConditions().screen;
	if (bound) {
		const machineScreen = conditions.screen;
		// One condition per node, so the bound joins the machine's predicate.
		const fits = machineScreen
			? (s: any) => machineScreen(s) && bound(s)
			: bound;
		// The screen bound is best-effort: a display the model has nothing to fit
		// must not stop a fingerprint being generated, and clampScreenToDisplay()
		// still bounds the result afterwards. Asked before the draw: fpgen checks
		// a predicate over several OSes against none of them, and then samples
		// from nothing.
		const { screen: _, ...others } = conditions;
		const screens = trace("screen", {
			browser: "Firefox",
			...others,
		}) as TraceResult[];
		if (screens.some((result) => fits(result.value))) conditions.screen = fits;
	}
	const fingerprint: Record<string, any> = generate({
		browser: "Firefox",
		...conditions,
	});
	if (window) handleWindowSize(fingerprint, window[0], window[1]);
	return fingerprint;
}
