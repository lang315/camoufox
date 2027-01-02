/**
 * Launch-option assembly, the twin of utils.py: launchOptions() must return what
 * launch_options() does (tests/launch-golden.test.ts). `utilsDeps` holds what the
 * Python tests monkeypatch.
 */
import { createHash } from "node:crypto";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { inspect } from "node:util";
import { ensureModel } from "fpgen-js";
import * as random from "python-random";
import { UAParser } from "ua-parser-js";
import { addDefaultAddons, confirmPaths, type DefaultAddon } from "./addons.js";
import * as coherence from "./coherence.js";
import { determineUaOs } from "./coherence.js";

export { determineUaOs };

import * as cpuAffinity from "./cpu_affinity.js";
import { hasDisplay, largestDisplay, visibleHeight } from "./display.js";
import {
	InvalidOS,
	InvalidPropertyType,
	NonFirefoxFingerprint,
	UnknownIPLocation,
	UnknownTerritory,
} from "./exceptions.js";
import {
	BASELINE_TASKBAR_HEIGHT,
	claimsHevc,
	clampScreenToDisplay,
	clampWindowDimensions,
	clampWindowPosition,
	coreCountNote,
	drawVoiceConfig,
	dropAudioSeed,
	fillWindowSize,
	fixHardwareConcurrency,
	fixNavigatorArch,
	followBaselineProtection,
	fromFpgen,
	fromPreset,
	generateFingerprint,
	generateRandomFontSubset,
	generateRandomVoiceSubset,
	getRandomPreset,
	hostCpuCount,
	identitySalt,
	identitySeed,
	loadOsFonts,
	localeSeed,
	osKeyOf,
	presentUbuntuFirefox,
	raiseScreenToModernFloor,
	reportedCoreCount,
	resampleScreenForDpr1,
	Screen,
	setCpuDefault,
	setMediaDevicesDefaults,
	targetOsFromPlatform,
	validateTimezone,
	WINDOWS_11_MARKER_FONTS,
	warnAppleSiliconOverHost,
	windowFrame,
} from "./fingerprints.js";
import { getGeolocation } from "./geolocation.js";
import {
	automaticRenderNode,
	GPU_ENV_VAR,
	GPU_PREFS,
	GpuDisplay,
	namedRenderNode,
	proveGpu,
	selectGpu,
} from "./gpudisplay.js";
import {
	addCanvasPlaceholder,
	type Gpu,
	hasCanvasPlaceholder,
	hostGpu,
	RENDER_NODE_ENV,
	rendersOnHardware,
	setWebgpu,
} from "./host_rendering.js";
import { type HumanizeSetting, normalize } from "./humanize.js";
import {
	type ExitGeo,
	type ProxyConfig,
	ProxyHelper,
	proxyAuthEnv,
	proxyAuthInitScript,
	publicIP,
	publicIPv6,
	socks5Auth,
	validIPv4,
	validIPv6,
} from "./ip.js";
import { type Geolocation, handleLocales, SELECTOR } from "./locales.js";
import { INSTALL_DIR, LAUNCHER_CONSTANTS, OS_MAP, OS_NAME } from "./paths.js";
import {
	buildFile,
	effectiveVersionMin,
	ensureBrowserProfileDir,
	ensureCamoufoxInstalled,
	getPath,
	installedVerStr,
	launchPath,
	resolvedPlaywrightVersionStr,
	selectedLaunchPath,
	Version,
	warnIfPackageOutdated,
} from "./pkgman.js";
import {
	comparePyStr,
	formatPyFloatRepr,
	isPlainObject,
	isPyError,
	orjsonDumps,
	PyFloat,
	pyRepr,
	pyStr,
	pyTruthy,
	pyTypeName,
	ValueError,
} from "./pycompat.js";
import { VirtualDisplay } from "./virtdisplay.js";
import {
	FallbackWarning,
	LeakWarning,
	loadWarnings,
	warn,
} from "./warnings.js";
import { firefoxGpus, sampleWebglForScreen, webglForGpu } from "./webgl.js";

type ListOrString = string | string[];
export function savedPref(
	profileDir: string | undefined,
	pref: string,
): unknown {
	if (!profileDir) return undefined;
	let text: string;
	try {
		text = fs.readFileSync(path.join(profileDir, "prefs.js"), "utf-8");
	} catch {
		return undefined;
	}
	const escaped = pref.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
	const m = new RegExp(`user_pref\\("${escaped}",\\s*(.+?)\\);`).exec(text);
	if (!m) return undefined;
	try {
		return JSON.parse(m[1]);
	} catch {
		return m[1];
	}
}

/** Write a toggle only when on, or to clear a persistent non-stock value. */
export function setTogglePref(
	prefs: Record<string, unknown>,
	pref: string,
	on: boolean,
	stock: unknown,
	toggled: unknown,
	profileDir: string | undefined,
): void {
	if (on) {
		prefs[pref] ??= toggled;
		return;
	}
	const saved = savedPref(profileDir, pref);
	if (saved !== undefined && saved !== stock) prefs[pref] ??= stock;
}

export type TargetOS = "mac" | "win" | "lin";
type EnvVars = Record<string, string | number | boolean>;

/** The OS names Camoufox takes, by target_os key. */
const OS_NAMES = { win: "windows", mac: "macos", lin: "linux" } as const;
export type OsName = (typeof OS_NAMES)[TargetOS];

// Camoufox preferences to cache previous pages and requests
export const CACHE_PREFS: Record<string, any> = LAUNCHER_CONSTANTS.cachePrefs;

// Prefs whose Firefox default differs between the Windows and Linux builds and
// that a page or the user can observe, at the Windows default (see
// WINDOWS_BEHAVIOUR_PREFS in the Python launcher for each one's reason).
export const WINDOWS_BEHAVIOUR_PREFS: Record<string, any> =
	LAUNCHER_CONSTANTS.windowsBehaviourPrefs;
// Ubuntu GNOME's look, for a Linux identity on a launch with no real desktop.
const GNOME_LOOK_PREFS = LAUNCHER_CONSTANTS.gnomeLook.prefs;
const WINDOWS_LOOK = LAUNCHER_CONSTANTS.windowsLook;

/** The ui.* prefs of the claimed desktop, for a launch that has none of its own.
 * A Windows host answers a Windows claim itself, headless too. */
function desktopLook(
	targetOs: string,
	hostOs: string | null,
	windows11: boolean,
): Record<string, any> {
	if (targetOs === "lin") return GNOME_LOOK_PREFS;
	if (targetOs === "win" && hostOs === "lin")
		return {
			...WINDOWS_LOOK.prefs,
			...(windows11 ? {} : WINDOWS_LOOK.windows10Prefs),
		};
	return {};
}

/** The layout.css.devPixelsPerPx that launchOptions writes for a ratio: Python's
 * `%g`, six significant digits, so 5/3 is "1.66667" and not 1.6666666666666667. Matches `%g` for 1e-4 to 1e5,
 * which every display scale is in. */
function dprPref(ratio: number): string {
	return String(Number(ratio.toPrecision(6)));
}

/** Leave a caller's layout.css.devPixelsPerPx absent or a positive number as a
 * string (#750): _check_scale_pref in the Python launcher. */
function checkScalePref(prefs: Record<string, any>): void {
	const name = "layout.css.devPixelsPerPx";
	if (!(name in prefs)) return;
	const value = prefs[name];
	const scale = Math.fround(Number(value));
	// Read off the digits: 1e-400 is positive and parses to 0
	const positive = /^\+?[0.]*[1-9]/.test(String(value));
	if (
		typeof value !== "string" ||
		!/^([+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?)?$/.test(value) ||
		!Number.isFinite(scale) ||
		// A positive pref too small to render: Gecko's app units per device pixel,
		// 60 / the pref, is no float32 (1e-40), or the pref is 0 (1e-50)
		(positive && !Number.isFinite(Math.fround(60 / scale)))
	) {
		throw new ValueError(
			`${name} must be a finite number written as a string, such as "1.25", not ${JSON.stringify(value)}`,
		);
	}
	if (scale <= 0) delete prefs[name];
}

/** Monitor pixels per CSS pixel of the window at the scale it renders at.
 * Linux reports the monitor in pixels at scale 1. On Windows and macOS the
 * host's own scaling is already in the bounds and is not known here, so 1. */
function physicalScale(
	config: Record<string, any>,
	prefs: Record<string, any> = {},
): number {
	if (utilsDeps.osName() !== "lin") return 1;
	// Without a caller's pref, launchOptions writes the claimed ratio as one
	return (
		callerScale(prefs) ??
		coherence.renderedScale(
			Number(dprPref(Number(config["window.devicePixelRatio"] || 1))),
		)
	);
}

/** Whether the page sees devicePixelRatio 1 whatever the host: no real display
 * scales the launch, and neither its config nor its prefs name another ratio. */
function rendersUnscaled(
	noDisplay: boolean,
	config: Record<string, any>,
	prefs: Record<string, any>,
): boolean {
	return (
		noDisplay &&
		Number(callerScale(prefs) || config["window.devicePixelRatio"] || 1) === 1
	);
}

/** The scale a caller's layout.css.devPixelsPerPx renders at; undefined for the system's. */
function callerScale(prefs: Record<string, any>): number | undefined {
	// -1 is Firefox's "the system's".
	const pref = Number(prefs["layout.css.devPixelsPerPx"] ?? -1);
	return pref > 0 ? coherence.renderedScale(pref) : undefined;
}

/** The host OS in fonts.json / target_os terms ('mac', 'win', 'lin'). */
function hostOsKey(): TargetOS | null {
	return (
		({ darwin: "mac", win32: "win", linux: "lin" } as Record<string, TargetOS>)[
			process.platform
		] ?? null
	);
}

const HEVC_CODECS = ["hvc1", "hev1"];
const MEDIA_CODEC_KEYS = [
	"mediaCapabilities:canPlayType",
	"mediaCapabilities:decodingInfo",
];

/** The host OS NewContext tells its contexts' HEVC answer against, keyed on
 * launchOptions()'s env: only a launch whose caller set no codec keys is in it,
 * and a shallow copy of the options keeps the object (#739). */
const hevcHosts = new WeakMap<object, TargetOS>();

/**
 * Keys that stop the browser answering from this machine where the identity
 * should answer. Without them the display's colour gamut and HDR, the screen's
 * orientation and, for an identity of another OS, the decoders settle what a
 * page reads (#612). A key the caller set is kept. Returns whether the codec
 * keys are the launcher's to decide, which they are not once the caller set one.
 */
export function setHostHidingKeys(
	config: Record<string, any>,
	targetOs: string,
	hostOs: string | null,
): boolean {
	setInto(config, "cssMedia:colorGamut", "srgb");
	setInto(config, "cssMedia:dynamicRange", "standard");
	const width = config["screen.width"];
	const height = config["screen.height"];
	const portrait = !!(width && height && height > width);
	setInto(
		config,
		"screen:orientation",
		portrait ? "portrait-primary" : "landscape-primary",
	);
	setInto(config, "screen:orientationAngle", 0);
	// HEVC is what separates the decoders a Windows or macOS Firefox has from a
	// Linux one's. On the host's own OS the real decoder answers, so a claim could
	// only be wrong there.
	const ownsCodecs = !MEDIA_CODEC_KEYS.some((key) => key in config);
	if (targetOs !== hostOs && ownsCodecs) {
		const hevc = claimsHevc(targetOs as TargetOS);
		config["mediaCapabilities:canPlayType"] = Object.fromEntries(
			HEVC_CODECS.map((c) => [c, hevc ? "probably" : ""]),
		);
		config["mediaCapabilities:decodingInfo"] = Object.fromEntries(
			HEVC_CODECS.map((c) => [
				c,
				{ supported: hevc, smooth: hevc, powerEfficient: hevc },
			]),
		);
	}
	return ownsCodecs;
}

// navigator.storage.estimate().quota is not a constant: Gecko derives it from
// the disk. GetTemporaryStorageLimit() (dom/quota/ActorsParent.cpp) takes
// nsIFile::GetDiskCapacity() of the storage directory and halves it, then
// QuotaManager::GetGroupLimitForLimit() reports min(that / 5, 10 GiB) to the
// page -- so any disk of 100 GB or more reads back as exactly 10 GiB, and a
// smaller one as its own capacity / 10.
const QUOTA_FIXED_LIMIT_PREF = "dom.quotaManager.temporaryStorage.fixedLimit";
// The pref is a signed 32-bit int in KB. Any value above 50 GiB already reports
// the 10 GiB group cap, so clamping a multi-terabyte disk changes nothing a page
// can see.
const INT32_MAX = 2 ** 31 - 1;

/** shutil.disk_usage(path).total */
function diskTotal(p: string): number {
	const st = fs.statfsSync(p);
	return st.blocks * st.bsize;
}

/**
 * Half the capacity of the disk a stock Firefox profile would live on, in KB.
 *
 * That is the number Gecko's own GetTemporaryStorageLimit() would compute on
 * this machine, and it is what `dom.quotaManager.temporaryStorage.fixedLimit`
 * takes. The disk a stock profile lives on, not the one Playwright's throwaway
 * profile lands on: on a host whose temp directory is a tmpfs, that profile
 * sits on a RAM-sized volume no real Firefox profile would.
 */
function stockProfileDiskCapacityKb(): number | null {
	const home = os.homedir();
	let candidates: string[];
	const osName = utilsDeps.osName();
	if (osName === "win") {
		const appdata = process.env.APPDATA;
		candidates = [appdata ? path.join(appdata, "Mozilla") : home, home];
	} else if (osName === "mac") {
		candidates = [
			path.join(home, "Library", "Application Support", "Firefox"),
			home,
		];
	} else {
		candidates = [path.join(home, ".mozilla"), home];
	}

	for (const candidate of candidates) {
		// The directory only exists if Firefox has ever run here; walk up to the
		// first path that does, which is on the same filesystem anyway.
		let probe = candidate;
		while (!fs.existsSync(probe) && probe !== path.dirname(probe)) {
			probe = path.dirname(probe);
		}
		let total: number;
		try {
			total = utilsDeps.diskTotal(probe);
		} catch {
			continue;
		}
		if (total > 0) {
			return Math.min(Math.floor(Math.floor(total / 2) / 1024), INT32_MAX);
		}
	}
	return null;
}

/**
 * Injection points: everything launchOptions() reaches outside this module.
 * Mirrors the names the Python tests monkeypatch on camoufox.utils.
 */
export const utilsDeps = {
	osName: (): TargetOS => OS_NAME,
	installDir: (): string => INSTALL_DIR,
	hostOsKey,
	diskTotal,
	stockProfileDiskCapacityKb,
	hasDisplay,
	largestDisplay,
	visibleHeight,
	getScreenCons: (headless?: boolean) => getScreenCons(headless),
	print: (line: string): void => {
		process.stdout.write(`${line}\n`);
	},
	ensureBrowserProfileDir,
	ensureCamoufoxInstalled,
	addDefaultAddons,
	confirmPaths,
	installedVerStr: () => installedVerStr(),
	effectiveVersionMin,
	resolvedPlaywrightVersionStr,
	getPath,
	launchPath,
	selectedLaunchPath,
	identitySalt,
	identitySeed,
	generateFingerprint: async (
		options: Parameters<typeof generateFingerprint>[0],
	): Promise<Record<string, any>> => {
		// fpgen's model is fetched on first use, like Python's.
		await ensureModel();
		return generateFingerprint(options);
	},
	fromFpgen,
	fromPreset,
	getRandomPreset,
	fixNavigatorArch,
	fixHardwareConcurrency,
	fillWindowSize,
	hostCpuCount,
	followBaselineProtection,
	clampScreenToDisplay,
	clampWindowDimensions,
	clampWindowPosition,
	raiseScreenToModernFloor,
	resampleScreenForDpr1,
	generateRandomFontSubset,
	generateRandomVoiceSubset,
	drawVoiceConfig,
	setMediaDevicesDefaults,
	hostGpu,
	selectGpu,
	namedRenderNode,
	automaticRenderNode,
	// The WebGL draws read fpgen's model, fetched on first use like Python's.
	firefoxGpus: async (targetOs: string) => {
		await ensureModel();
		return firefoxGpus(targetOs);
	},
	webglForGpu: async (...args: Parameters<typeof webglForGpu>) => {
		await ensureModel();
		return webglForGpu(...args);
	},
	sampleWebglForScreen: async (
		...args: Parameters<typeof sampleWebglForScreen>
	) => {
		await ensureModel();
		return sampleWebglForScreen(...args);
	},
	publicIp: publicIP,
	publicIpv6: publicIPv6,
	getGeolocation,
	validateConfig: (config: Record<string, any>, p?: string | null) =>
		validateConfig(config, p),
	getEnvVars: (config: Record<string, any>, uaOs: string, p?: string | null) =>
		getEnvVars(config, uaOs, p),
};

/*
 * Python-compatible serialisation helpers
 */

/**
 * json.dumps(value, ensure_ascii=True, separators=(',', ':')): compact, every
 * non-ASCII (and DEL) character \u-escaped, floats in Python's repr.
 */
export function pyJsonDumpsAscii(value: unknown): string {
	const encode = (v: unknown): string => {
		if (v === null || v === undefined) return "null";
		if (v === true) return "true";
		if (v === false) return "false";
		if (typeof v === "number") {
			if (Number.isInteger(v)) return String(v);
			if (Number.isNaN(v)) return "NaN";
			if (!Number.isFinite(v)) return v > 0 ? "Infinity" : "-Infinity";
			return formatPyFloatRepr(v);
		}
		if (typeof v === "bigint") return v.toString();
		if (v instanceof PyFloat) return formatPyFloatRepr(v.value);
		if (typeof v === "string") {
			return JSON.stringify(v).replace(
				/[\u007f-￿]/g,
				(c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, "0")}`,
			);
		}
		if (Array.isArray(v)) return `[${v.map(encode).join(",")}]`;
		return `{${Object.entries(v as Record<string, unknown>)
			.map(([k, x]) => `${encode(k)}:${encode(x)}`)
			.join(",")}}`;
	};
	return encode(value);
}

/**
 * orjson.dumps(config): compact, UTF-8, insertion order. JavaScript has one
 * number type, so the Python int/float split is carried the way pycompat
 * carries it: a safe-integer number is an int, a bigint is an int beyond
 * 2**53, a PyFloat is an integral float, and any other number is a float.
 */
export function configJson(value: unknown): string {
	return orjsonDumps(value, false);
}

/** Slice `s` into chunks of `size` code points (Python str slicing). */
function chunkCodePoints(s: string, size: number): string[] {
	// Fast path: no astral characters, so UTF-16 units == code points.
	if (!/[\ud800-\udfff]/.test(s)) {
		const out: string[] = [];
		for (let i = 0; i < s.length; i += size) out.push(s.slice(i, i + size));
		return out;
	}
	const cps = Array.from(s);
	const out: string[] = [];
	for (let i = 0; i < cps.length; i += size) {
		out.push(cps.slice(i, i + size).join(""));
	}
	return out;
}

/*
 * Environment
 */

/**
 * Generates a runtime fontconfig that resolves bundled font paths absolutely.
 * The bundled fonts.conf uses prefix="cwd" relative paths which break when
 * Playwright's working directory differs from the browser install directory.
 * Writes a patched copy to the platform cache dir (deterministic, only
 * regenerated when content changes). This must not live inside the versioned
 * browser bundle: the bundle is commonly baked into an image as root and run
 * as a non-root user, so it is read-only at launch time.
 */
function generateFontconfig(
	fontconfigPath: string,
	executablePath?: string | null,
	osDir?: string | null,
): string {
	// Beside the caller's own binary when they supplied one; see getEnvVars.
	const fontsDir = executablePath
		? path.join(path.dirname(executablePath), "fonts")
		: utilsDeps.getPath("fonts");

	// Which directories this identity's OS may see.
	//
	// fontconfig scans <dir> RECURSIVELY, so the parent must never be named: it
	// would make every other OS's files reachable by the renderer -- hidden by
	// the allowlist for direct lookups, but still candidates for glyph fallback.
	//
	// The bundle stores each face ONCE, in a directory named for the set of
	// OSes that use it (L, M, W, LM, LW, MW, LMW) -- see
	// browser/bundle/fonts/groups.json. An OS reads the groups its letter appears
	// in, so nothing has to be hidden after the fact.
	let scanDirs: string[] = [];
	const groupsPath = path.join(fontsDir, "groups.json");
	const osKey = (
		{ linux: "lin", macos: "mac", windows: "win" } as Record<string, string>
	)[osDir ?? ""];
	if (osKey && fs.existsSync(groupsPath)) {
		// A damaged groups.json throws: the fallback below would widen the scan to
		// every OS's fonts (#186). Only an absent one means a legacy bundle.
		const parsed = JSON.parse(fs.readFileSync(groupsPath, "utf-8"));
		const readBy: string[] = parsed?.readBy?.[osKey] ?? [];
		scanDirs = readBy
			.map((g) => path.join(fontsDir, g))
			.filter((d) => isDir(d));
	}
	if (!scanDirs.length) {
		// Older bundles ship fonts/<os>/ with each OS's set duplicated in full.
		if (osDir && isDir(path.join(fontsDir, osDir))) {
			scanDirs = [path.join(fontsDir, osDir)];
		} else {
			// Naming the parent would put every OS's faces on the search path (#331).
			throw new Error(
				`No font directory for os '${osDir}' in ${fontsDir}: groups.json is absent or none of its readBy directories exist, and there is no ${osDir}/ directory. The Camoufox bundle is incomplete.`,
			);
		}
	}

	const fontsConfSrc = path.join(fontconfigPath, "fonts.conf");
	let confContent = fs.readFileSync(fontsConfSrc, "utf-8");
	confContent = confContent.replace(
		'<dir prefix="cwd">fonts</dir>',
		scanDirs.map((d) => `<dir>${d}</dir>`).join("\n\t"),
	);
	// The cache is keyed by font directory and holds what the conf's scan rules made of it, so
	// the OSes that share a directory must not share a cache (#914).
	confContent = confContent.replace(
		'<cachedir prefix="xdg">fontconfig</cachedir>',
		`<cachedir prefix="xdg">fontconfig/${osDir}</cachedir>`,
	);

	// INSTALL_DIR is platformdirs' user_cache_dir("camoufox"); see paths.ts.
	const cacheDir = path.join(utilsDeps.installDir(), "fontconfig");
	fs.mkdirSync(cacheDir, { recursive: true });

	const contentHash = createHash("sha256")
		.update(confContent)
		.digest("hex")
		.slice(0, 12);
	const runtimeConf = path.join(cacheDir, `fonts-${contentHash}.conf`);
	if (!fs.existsSync(runtimeConf)) {
		fs.writeFileSync(runtimeConf, confContent);
	}
	return runtimeConf;
}

function isDir(p: string): boolean {
	try {
		return fs.statSync(p).isDirectory();
	} catch {
		return false;
	}
}

/**
 * Warn when a caller's own binary is older than their Playwright needs.
 *
 * A managed install below the floor is simply upgraded (pkgman resolves it),
 * but `executable_path` deliberately bypasses that. That leaves the one
 * pairing nothing checks: an old build driven by Playwright >= 1.61, which
 * sends viewport fields the older Juggler schema rejects. Warns rather than
 * raises: the default no-viewport path still works on an old build. A build
 * with no version.json beside it tells us nothing, so it is left alone.
 */
export function warnIfExecutablePredatesPlaywright(
	executablePath?: string | null,
): void {
	if (!executablePath) return;
	let installed: Version;
	try {
		installed = Version.fromPath(path.dirname(executablePath));
	} catch {
		return;
	}

	const required = utilsDeps.effectiveVersionMin();
	if (!installed.lessThan(required)) return;

	warn(
		`The Camoufox build at ${executablePath} is ${installed.build}, but Playwright ` +
			`${utilsDeps.resolvedPlaywrightVersionStr()} needs at least ${required.build}. ` +
			"Contexts created with an explicit viewport will fail with " +
			'"Protocol error (Browser.setDefaultViewport)". Update the build, or pin ' +
			"playwright<1.61.",
		"RuntimeWarning",
	);
}

/**
 * Pass the launcher's Firefox prefs to browser/settings/camoufox.cfg, which applies them
 * at STARTUP (CAMOU_PREFS_1..N, chunked like CAMOU_CONFIG).
 *
 * Playwright's non-persistent launch writes no user.js: firefoxUserPrefs only
 * reach the browser at runtime, through juggler's Browser.enable, after
 * startup. Anything Gecko reads during startup therefore raced or never
 * applied.
 */
export function getPrefEnvVars(
	prefs: Record<string, any>,
): Record<string, string> {
	if (!prefs || !Object.keys(prefs).length) return {};
	// ASCII only: on Windows autoconfig's getenv() reads the environment through
	// the ANSI code page, which would mangle a raw UTF-8 pref value (\u escapes
	// survive it and JSON.parse restores them).
	const data = pyJsonDumpsAscii(prefs);
	const chunkSize = utilsDeps.osName() === "win" ? 2047 : 32767;
	const out: Record<string, string> = {};
	chunkCodePoints(data, chunkSize).forEach((chunk, i) => {
		out[`CAMOU_PREFS_${i + 1}`] = chunk;
	});
	return out;
}

/**
 * Gets the environment variables for Camoufox: the chunked CAMOU_CONFIG, plus
 * the Linux fontconfig pointer.
 *
 * `executablePath` is the caller's own executable, when they supplied one. The
 * bundled fontconfig is read from beside that binary rather than from the
 * managed install, the same way loadProperties() treats properties.json.
 */
export function getEnvVars(
	configMap: Record<string, any>,
	userAgentOs: string,
	executablePath?: string | null,
): EnvVars {
	const envVars: EnvVars = {};
	const configStr = configJson(configMap);

	// Split the config into chunks
	const osName = utilsDeps.osName();
	const chunkSize = osName === "win" ? 2047 : 32767;
	chunkCodePoints(configStr, chunkSize).forEach((chunk, i) => {
		envVars[`CAMOU_CONFIG_${i + 1}`] = chunk;
	});

	if (osName === "lin") {
		// https://github.com/coryking/camoufox/commit/f21eeb2850a74cc104fb57e17e0a2fa27b7a2a28
		// Thanks @coryking
		const directoryMap: Record<string, string> = {
			lin: "linux",
			mac: "macos",
			win: "windows",
		};
		const osDir = directoryMap[userAgentOs] ?? userAgentOs;

		// v150+ uses "fontconfig/" (matching the Go launcher); older bundles
		// shipped "fontconfigs/".
		const bundlePath = (...parts: string[]): string =>
			executablePath
				? path.join(path.dirname(executablePath), ...parts)
				: utilsDeps.getPath(path.join(...parts));

		let fontconfigPath = bundlePath("fontconfig", osDir);
		if (!fs.existsSync(path.join(fontconfigPath, "fonts.conf"))) {
			fontconfigPath = bundlePath("fontconfigs", osDir);
		}

		if (!fs.existsSync(path.join(fontconfigPath, "fonts.conf"))) {
			const err = new Error(
				`fonts.conf not found in ${fontconfigPath}!  Something ain't right with your camoufox bundle.`,
			);
			err.name = "FileNotFoundError";
			throw err;
		}

		envVars.FONTCONFIG_FILE = generateFontconfig(
			fontconfigPath,
			executablePath,
			osDir,
		);
	}

	return envVars;
}

interface PropertyEntry {
	property: string;
	type: string;
	removed?: string;
}

/**
 * Loads the properties.json file: property -> its entry. An entry with a
 * "removed" field is a key the browser no longer reads; it stays declared so
 * that older libraries, which reject undeclared keys, still launch.
 */
function loadProperties(
	executablePath?: string | null,
): Record<string, PropertyEntry> {
	const propFile = executablePath
		? buildFile(executablePath, "properties.json")
		: utilsDeps.getPath("properties.json");
	const propDict: PropertyEntry[] = JSON.parse(
		fs.readFileSync(propFile, "utf-8"),
	);
	const out: Record<string, PropertyEntry> = {};
	for (const prop of propDict) out[prop.property] = prop;
	return out;
}

/**
 * Validates the config map.
 */
export function validateConfig(
	configMap: Record<string, any>,
	executablePath?: string | null,
): void {
	const properties = loadProperties(executablePath);

	for (const [key, value] of Object.entries(configMap)) {
		const entry = properties[key];
		if (!entry) {
			if (key === "voices:speechd") {
				LeakWarning.warn("voices_unread");
			}
			utilsDeps.print(`Skipping unknown patch ${key}`);
			continue; // Property not supported by this browser version; skip silently
		}
		if (entry.removed !== undefined) {
			utilsDeps.print(
				`Skipping ${key}: removed in ${entry.removed}, it has no effect`,
			);
			continue;
		}
		const expectedType = entry.type;

		if (!validateType(value, expectedType)) {
			throw new InvalidPropertyType(
				`Invalid type for property ${key}. Expected ${expectedType}, got ${pyTypeName(value)}`,
			);
		}

		if (key === "timezone") {
			validateTimezone(value);
		}
		if (key === "voices:speechd") {
			validateSpeechdVoices(value);
		}
		if (key === "voices") {
			validateVoices(value);
		}
	}
}

/**
 * Validates the type of the value. (Python's bool is an int, so a boolean
 * passes the numeric checks there, and here.)
 */
export function validateType(value: any, expectedType: string): boolean {
	if (value instanceof PyFloat) {
		// A Python float: int/uint only when it is integral (float.is_integer()).
		const v = value.value;
		if (expectedType === "double") return true;
		if (expectedType === "int") return Number.isInteger(v);
		if (expectedType === "uint") return Number.isInteger(v) && v >= 0;
		return false;
	}
	const isInt =
		typeof value === "boolean" ||
		typeof value === "bigint" ||
		(typeof value === "number" && Number.isInteger(value));
	switch (expectedType) {
		case "str":
			return typeof value === "string";
		case "int":
			return isInt;
		case "uint":
			return isInt && Number(value) >= 0;
		case "double":
			return typeof value === "number" || isInt;
		case "bool":
			return typeof value === "boolean";
		case "array":
			return Array.isArray(value);
		case "dict":
			return (
				typeof value === "object" && value !== null && !Array.isArray(value)
			);
		default:
			return false;
	}
}

// The five fields MaskConfig::MVoices() requires of every `voices` entry. It
// skips anything missing one of them, so a bare "Name:lang:type" string or a
// half-filled object registers nothing -- and a voice list that registers
// nothing leaves the host's native voices exposed (#731).
const VOICE_FIELDS = [
	"lang",
	"name",
	"voiceUri",
	"isDefault",
	"isLocalService",
] as const;

/**
 * Validates that every `voices` entry is a complete voice object.
 */
export function validateVoices(voices: any): void {
	if (!Array.isArray(voices)) {
		throw new InvalidPropertyType(
			`Invalid type for property voices. Expected array, got ${pyTypeName(voices)}`,
		);
	}
	voices.forEach((voice, index) => {
		if (typeof voice !== "object" || voice === null || Array.isArray(voice)) {
			throw new InvalidPropertyType(
				`Invalid voices[${index}]: expected an object with ` +
					`{${VOICE_FIELDS.join(", ")}}, got ${pyTypeName(voice)} ` +
					`(${pyRepr(voice)}). Camoufox needs full voice objects, not names.`,
			);
		}
		const missing = VOICE_FIELDS.filter((field) => !(field in voice));
		if (missing.length) {
			throw new InvalidPropertyType(
				`Invalid voices[${index}]: missing ${missing.join(", ")}. ` +
					`Every voice needs {${VOICE_FIELDS.join(", ")}}.`,
			);
		}
	});
}

/**
 * Validates a `voices:speechd` grid: {"languages": [[name, lang], ...],
 * "variants": [name, ...]}, the shape MaskConfig::MSpeechdVoices() expands.
 */
export function validateSpeechdVoices(grid: any): void {
	const { languages, variants } = grid ?? {};
	const ok =
		Array.isArray(languages) &&
		languages.every(
			(e: unknown) =>
				Array.isArray(e) &&
				e.length === 2 &&
				e.every((x) => typeof x === "string"),
		) &&
		Array.isArray(variants) &&
		variants.every((v: unknown) => typeof v === "string");
	if (!ok) {
		throw new InvalidPropertyType(
			'Invalid voices:speechd: expected {"languages": [[name, lang], ...], "variants": [name, ...]}',
		);
	}
}

/**
 * Gets the OS from the config if the user agent is set, otherwise returns the
 * OS of the current system.
 */
export function getTargetOs(config: Record<string, any>): TargetOS {
	if (config["navigator.userAgent"]) {
		return determineUaOs(config["navigator.userAgent"]);
	}
	return utilsDeps.osName();
}

/**
 * Determines a sane viewport size for Camoufox if being ran in headful mode.
 *
 * Bounds are CSS pixels, the unit Firefox lays its windows out in -- see
 * display.ts for why that differs from the monitor's physical size.
 */
export function getScreenCons(headless?: boolean): Screen | null {
	if (headless === true) {
		return null; // Skip if headless
	}
	const display = utilsDeps.largestDisplay();
	if (display === null) {
		return null; // Skip if the display can't be probed
	}
	return new Screen({ maxWidth: display.width, maxHeight: display.height });
}

/**
 * Updates the fonts for the target OS.
 */
function updateFonts(config: Record<string, any>, targetOs: string): void {
	const fonts = [...loadOsFonts()[targetOs]];

	// Merge with existing fonts (np.unique sorts)
	if ("fonts" in config) {
		config.fonts = [...new Set([...fonts, ...config.fonts])].sort(comparePyStr);
	} else {
		config.fonts = fonts;
	}
}

/**
 * Asserts that the passed fingerprint is a valid Firefox fingerprint, and
 * warns that passing one is not recommended.
 */
function checkCustomFingerprint(fingerprint: Record<string, any>): void {
	const userAgent = fingerprint?.navigator?.userAgent || "";
	const browserName = parseUaFamily(userAgent);
	if (browserName !== "Firefox") {
		throw new NonFirefoxFingerprint(
			`"${browserName}" fingerprints are not supported in Camoufox. ` +
				"Using fingerprints from a browser other than Firefox WILL lead to detection. " +
				"If this is intentional, pass `i_know_what_im_doing=True`.",
		);
	}

	LeakWarning.warn("custom_fingerprint", false);
}

/** ua_parser.user_agent_parser.ParseUserAgent(ua)['family']. */
function parseUaFamily(userAgent: string): string {
	const name = new UAParser(userAgent).getBrowser().name;
	if (!name) return "Other";
	// ua-parser-js and uap-core name a few browsers differently.
	const map: Record<string, string> = {
		"Mobile Firefox": "Firefox Mobile",
		"Mobile Chrome": "Chrome Mobile",
		"Mobile Safari": "Mobile Safari",
	};
	return map[name] ?? name;
}

/**
 * general.cpu_identity for the identity's CPU: 0 compute as the host, 1 Intel
 * x86, 2 AMD x86, 3 ARM64 (every ARM64 CPU computes alike).
 */
export function cpuIdentityPref(config: Record<string, any>): number {
	const arch = config["cpu:arch"] ?? null;
	const maker = config["cpu:manufacturer"] ?? null;
	const table: Record<string, number> = LAUNCHER_CONSTANTS.cpuIdentityPref;
	if (arch === "arm") return table.arm;
	if (arch !== "x86" && arch !== null) return 0;
	const key = `x86/${pyStr(maker)}`;
	return Object.hasOwn(table, key) ? table[key] : 0;
}

/**
 * media.libvpx.realtime_only: Firefox builds libvpx realtime-only for Windows
 * and Linux on ARM64 (not macOS), which changes the WebCodecs VP8/VP9 encoders'
 * output and rejects quality-mode VP8 outright.
 */
export function vpxRealtimeOnly(
	config: Record<string, any>,
	targetOs: string,
): boolean {
	return (
		config["cpu:arch"] === "arm" && (targetOs === "win" || targetOs === "lin")
	);
}

const CPU_OS_NAMES: Record<string, string> = {
	windows: "win",
	macos: "mac",
	linux: "lin",
};

/**
 * Place a proxied context at the exit, keeping caller-provided values: fills
 * `contextOptions` with the exit's timezone and locale, and returns the WebRTC
 * IP and position.
 */
export async function placeAtExit<
	G extends { latitude: number; longitude: number },
>(
	exit: ExitGeo,
	webrtcIp: string | undefined,
	position: G | undefined,
	contextOptions: Record<string, unknown>,
): Promise<[string, G | { latitude: number; longitude: number }]> {
	if (!("timezoneId" in contextOptions))
		contextOptions.timezoneId = exit.timezone;
	if (!("locale" in contextOptions)) {
		try {
			contextOptions.locale = (
				await SELECTOR.fromRegion(exit.country)
			).asString;
		} catch (e) {
			if (!(e instanceof UnknownTerritory)) throw e;
			throw new UnknownTerritory(`${e.message} Pass locale to NewContext.`);
		}
	}
	return [
		webrtcIp || exit.ip,
		position || { latitude: exit.latitude, longitude: exit.longitude },
	];
}

/**
 * The OSes a machine with this CPU can run, among those asked for, as
 * utils._os_for_cpu. Throws ValueError when the CPU is malformed or none of
 * them can. With no OS asked for, only OSes with a GPU fpgen recorded beside
 * such a CPU are drawn: an ARM identity is a Mac, or Linux rendering with
 * llvmpipe, until Windows-on-ARM or Linux-on-ARM GPUs are recorded.
 * `cores` is the count the identity reports whatever it draws
 * (reportedCoreCount): an x86 Mac is one of Intel's, so a count none of those
 * has rules macOS out, with `coresNote`.
 */
export async function osForCpu(
	cpu: unknown,
	osValue: ListOrString | null | undefined,
	cores?: unknown,
	coresNote = "",
): Promise<ListOrString> {
	const asked =
		typeof osValue === "string"
			? [osValue]
			: osValue?.length
				? [...osValue]
				: Object.keys(CPU_OS_NAMES);
	checkValidOs(asked);
	const errors: string[] = [];
	const fits: string[] = [];
	for (const name of asked) {
		let resolved: Record<string, string>;
		try {
			resolved = coherence.resolveCpu(cpu, CPU_OS_NAMES[name]);
		} catch (e) {
			if (!(e instanceof ValueError)) throw e;
			errors.push(e.message);
			continue;
		}
		// An x86 Mac is one of Intel's: a count none of those has rules it out.
		if (
			name === "macos" &&
			resolved["cpu:arch"] === "x86" &&
			Number.isInteger(cores) &&
			!coherence.INTEL_MAC_DGPU_CORES.has(cores as number)
		) {
			errors.push(`no Intel Mac reports ${cores} logical cores. ${coresNote}`);
			continue;
		}
		if (osValue === null || osValue === undefined) {
			const gpus = await utilsDeps.firefoxGpus(CPU_OS_NAMES[name]);
			if (
				!gpus.some(([, r]) =>
					coherence.gpuFitsCpu(
						r,
						CPU_OS_NAMES[name],
						resolved["cpu:arch"],
						resolved["cpu:manufacturer"],
					),
				)
			) {
				errors.push(`fpgen has recorded no ${name} GPU beside that CPU`);
				continue;
			}
		}
		fits.push(name);
	}
	if (!fits.length) {
		throw new ValueError(
			`cpu=${pyRepr(cpu)}: ${[...new Set(errors)].join("; ")}`,
		);
	}
	return fits.length === 1 ? fits[0] : fits;
}

/**
 * Checks if the target OS is valid.
 */
export function checkValidOs(osValue: ListOrString): void {
	if (typeof osValue !== "string") {
		for (const osName of osValue) checkValidOs(osName);
		return;
	}
	// Assert that the OS is lowercase (str.islower(): has a cased char, none upper)
	if (
		!(osValue !== osValue.toUpperCase() && osValue === osValue.toLowerCase())
	) {
		throw new InvalidOS(`OS values must be lowercase: '${osValue}'`);
	}
	// Assert that the OS is supported by Camoufox
	if (!["windows", "macos", "linux"].includes(osValue)) {
		throw new InvalidOS(`Camoufox does not support the OS: '${osValue}'`);
	}
}

/**
 * Merges new keys/values from the source into the target, given that the key
 * does not exist in the target.
 */
export function mergeInto(
	target: Record<string, any>,
	source: Record<string, any>,
): void {
	for (const [key, value] of Object.entries(source)) {
		if (!(key in target)) target[key] = value;
	}
}

/**
 * Sets a new key/value into the target, given that the key does not exist.
 */
export function setInto(
	target: Record<string, any>,
	key: string,
	value: any,
): void {
	if (!(key in target)) target[key] = value;
}

/**
 * Checks if a domain is set in the config.
 */
export function isDomainSet(
	config: Record<string, any>,
	...properties: string[]
): boolean {
	for (const prop of properties) {
		// If the . prefix exists, check if the domain is a prefix of any key
		if (prop.endsWith(".") || prop.endsWith(":")) {
			if (Object.keys(config).some((key) => key.startsWith(prop))) return true;
		} else if (prop in config) {
			// Otherwise, check if the domain is a direct key in the config
			return true;
		}
	}
	return false;
}

/**
 * Whether this host has a public IPv6 address that geolocates where the IPv4
 * identity does (same timezone and country). Warns when it has one that does
 * not. Only the place matters, so no locale is drawn for it (#784).
 */
async function keepsIPv6(
	geolocation: Geolocation,
	geoipDb: string | undefined,
	iKnowWhatImDoing: boolean,
): Promise<boolean> {
	const ipv6 = await utilsDeps.publicIpv6();
	if (ipv6 === null) {
		return false;
	}
	let elsewhere: Geolocation | undefined;
	try {
		elsewhere = await utilsDeps.getGeolocation(ipv6, geoipDb, undefined, false);
	} catch (error) {
		if (!(error instanceof UnknownIPLocation)) {
			throw error;
		}
	}
	if (
		elsewhere &&
		elsewhere.timezone === geolocation.timezone &&
		elsewhere.territory === geolocation.territory
	) {
		return true;
	}
	LeakWarning.warn("ipv6_elsewhere", iKnowWhatImDoing);
	return false;
}

/**
 * Warns for each coherence violation the launch left in place because the
 * caller set the values involved. Camoufox does not overwrite what the caller
 * passed, but an identity no real machine presents is detectable, and a caller
 * that records its identities needs to know that it holds one (#956).
 */
function warnKeptIncoherent(violations: coherence.Violation[]): void {
	for (const violation of violations) {
		if (!violation.kept?.length) continue;
		const keys = violation.kept.join(", ");
		warn(
			loadWarnings()
				.caller_value_incoherent.replaceAll("{keys}", keys)
				.replace("{detail}", () => violation.detail),
			"LeakWarning",
		);
	}
}

/**
 * Warns when a user agent the caller set names another Firefox than the one
 * that runs: every feature a page tests for says which one does. Not a
 * coherence rule: ff_version rewrites the drawn user agent on purpose, so only
 * the caller's own keys are read (#885).
 */
function warnOtherFirefox(
	config: Record<string, any>,
	callerKeys: ReadonlySet<string>,
	executablePath?: string | null,
): void {
	const claimed: [string, string][] = [];
	for (const key of ["navigator.userAgent", "headers.User-Agent"]) {
		const major =
			callerKeys.has(key) && /Firefox\/(\d+)/.exec(String(config[key]))?.[1];
		if (major) claimed.push([key, major]);
	}
	if (!claimed.length) return;
	let running: string;
	try {
		running = resolveVerstr(executablePath).split(".")[0];
	} catch (e) {
		// ff_version launches a build whose version cannot be read.
		if (isPyError(e, "OSError", "ValueError")) return;
		throw e;
	}
	const other = claimed.filter(([, major]) => major !== running);
	if (!other.length) return;
	const majors = [...new Set(other.map(([, major]) => major))]
		.sort()
		.join(", ");
	warnKeptIncoherent([
		{
			rule: "firefox-version",
			detail: `the user agent claims Firefox ${majors}, and the browser that runs is Firefox ${running}`,
			kept: other.map(([key]) => key),
		},
	]);
}

/**
 * Warns the user if they are manually setting properties that Camoufox already
 * sets internally.
 */
function warnManualConfig(config: Record<string, any>): void {
	// Manual locale setting
	if (
		isDomainSet(
			config,
			"navigator.language",
			"headers.Accept-Language",
			"locale:",
		)
	) {
		LeakWarning.warn("locale", false);
	}
	// Manual geolocation and timezone setting
	if (isDomainSet(config, "geolocation:", "timezone")) {
		LeakWarning.warn("geolocation", false);
	}
	// Manual User-Agent setting
	if (isDomainSet(config, "headers.User-Agent")) {
		LeakWarning.warn("header-ua", false);
	}
	// Manual navigator setting
	if (isDomainSet(config, "navigator.")) {
		LeakWarning.warn("navigator", false);
	}
	// Touchscreen digitizer spoofing. Called out separately from the blanket
	// navigator warning because the knock-on effects reach past navigator into
	// CSS pointer media queries and the TouchEvent interfaces.
	if (isDomainSet(config, "navigator.maxTouchPoints")) {
		LeakWarning.warn("max_touch_points", false);
	}
	if (pyTruthy(config.instantAnimations)) {
		LeakWarning.warn("instant_animations", false);
	}
	// Manual screen/window setting
	if (isDomainSet(config, "screen.", "window.", "document.body.")) {
		LeakWarning.warn("viewport", false);
	}
}

// #162 (B): each spoofed OS's generics (monospace, serif, sans-serif). Without
// them, generics resolve through the HOST's font.name-list.* prefs, which the
// launch font mask refuses. Kept identical to GENERIC_FONT_FAMILIES in
// python/src/camoufox/utils.py (the launch golden compares CAMOU_PREFS byte
// for byte, key order included). Linux has no entry: its generics are the chains in
// browser/additions/camoucfg/FontAliasesLinux.hpp (#333).
// ponytail: x-western and x-unicode only; other lang groups keep the host
// default until the browser-side fix (W1) lands.
export const GENERIC_FONT_FAMILIES: Record<string, [string, string, string]> = {
	win: ["Consolas, Courier New", "Times New Roman", "Arial"],
	mac: ["Menlo, Courier New", "Times", "Helvetica"],
};

export function genericFontPrefs(targetOs: string): Record<string, string> {
	const families = GENERIC_FONT_FAMILIES[targetOs];
	if (!families) return {};
	const prefs: Record<string, string> = {};
	for (const lang of ["x-western", "x-unicode"]) {
		["monospace", "serif", "sans-serif"].forEach((generic, i) => {
			prefs[`font.name-list.${generic}.${lang}`] = families[i];
		});
	}
	return prefs;
}

const WINDOW_DIM_KEYS = [
	"window.outerWidth",
	"window.outerHeight",
	"window.innerWidth",
	"window.innerHeight",
];

/** The CAMOU_CONFIG chunks of a set of launch options, reassembled in order. */
export function camouConfigBlob(fromOptions: Record<string, any>): string {
	const env: Record<string, any> = fromOptions.env ?? {};
	return Object.entries(env)
		.filter(([k]) => k.startsWith("CAMOU_CONFIG_"))
		.map(
			([k, v]) =>
				[
					Number.parseInt(k.slice(k.lastIndexOf("_") + 1), 10),
					String(v),
				] as const,
		)
		.sort((a, b) => a[0] - b[0])
		.map(([, v]) => v)
		.join("");
}

/** The OS of the identity these launch options claim, the host's when they
 * claim no user agent. */
export function launchOs(fromOptions: Record<string, any>): OsName {
	const blob = camouConfigBlob(fromOptions);
	return OS_NAMES[getTargetOs(blob ? JSON.parse(blob) : {})];
}

/**
 * The core count the browser must be pinned to for these launch options, or
 * null: the identity's navigator.hardwareConcurrency when this host can honour
 * it (see cpu_affinity), so a page measuring parallelism sees the reported
 * number.
 */
export function pinnedCoreCount(
	fromOptions: Record<string, any>,
): number | null {
	const blob = camouConfigBlob(fromOptions);
	if (!blob || !cpuAffinity.supported()) return null;
	let value: unknown;
	try {
		const parsed = JSON.parse(blob);
		value =
			parsed && typeof parsed === "object" && !Array.isArray(parsed)
				? parsed["navigator.hardwareConcurrency"]
				: undefined;
	} catch {
		return null;
	}
	// The host's count, not this process's live mask: a concurrent pinned
	// launch narrows that while its browser spawns.
	const cores = cpuAffinity.hostCoreCount();
	if (
		typeof value === "number" &&
		Number.isInteger(value) &&
		value >= 1 &&
		value < cores
	) {
		return value;
	}
	return null;
}

/**
 * PID of the process that will spawn the browser (its children inherit the
 * CPU affinity set on it). Python's driver is a separate Node process;
 * playwright-core runs in this one.
 */
export function driverPid(): number {
	return process.pid;
}

/**
 * Whether the CAMOU_CONFIG in a set of launch options spoofs any window
 * dimension. The config is chunked across CAMOU_CONFIG_<n> env vars, so
 * reassemble it in index order before looking.
 */
export function spoofsWindowDimensions(
	fromOptions: Record<string, any>,
): boolean {
	const blob = camouConfigBlob(fromOptions);
	if (!blob) return false;
	return WINDOW_DIM_KEYS.some((key) => blob.includes(key));
}

/**
 * Playwright emulates four media features on every context it creates, whether
 * or not the caller asked: `colorScheme` defaults to "light" and reducedMotion /
 * forcedColors / contrast to their no-preference values. That is an override,
 * not a passthrough -- the page then reports it whatever the host is set to. The
 * JS API's `null` (Python's "no-override") is Playwright's own opt-out: it sends
 * no emulation at all and the browser answers from the host.
 */
export const STOCK_MEDIA_DEFAULTS = {
	colorScheme: null,
	reducedMotion: null,
	forcedColors: null,
	contrast: null,
} as const;

/** Fill STOCK_MEDIA_DEFAULTS into any media option the caller left unset. */
function withStockMediaDefaults(
	opts: Record<string, any>,
): Record<string, any> {
	const out = { ...opts };
	for (const [option, value] of Object.entries(STOCK_MEDIA_DEFAULTS)) {
		if (out[option] === undefined) out[option] = value;
	}
	return out;
}

/**
 * Default newPage()/newContext() to the host's own media features.
 *
 * Explicit colorScheme / reducedMotion / forcedColors / contrast from the caller
 * always wins; this only replaces Playwright's silent defaults.
 */
export function attachStockMediaDefaults<T>(target: T): T {
	for (const name of ["newPage", "newContext"] as const) {
		const original = (target as any)[name];
		if (typeof original !== "function") continue;
		(target as any)[name] = (options?: Record<string, any>, ...rest: any[]) =>
			original.call(target, withStockMediaDefaults(options ?? {}), ...rest);
	}
	return target;
}

const CAMOUFOX_SOCKS5_AUTH = Symbol.for("camoufox.socks5Auth");

/**
 * Let newContext()/newPage() of `target` take a SOCKS5 proxy with a username
 * and password (python/src/camoufox/utils.py attach_socks5_auth).
 *
 * Playwright refuses one ("Browser does not support socks5 proxy
 * authentication"). The context is made with the proxy alone, and an init
 * script hands Juggler the credentials before newContext() resolves
 * (socks5Auth, proxyAuthInitScript). Playwright's newPage() makes its context
 * through newContext(), so it is covered too.
 */
export function attachSocks5Auth<T>(target: T): T {
	const owner = target as any;
	const original = owner?.newContext;
	if (typeof original !== "function" || original[CAMOUFOX_SOCKS5_AUTH])
		return target;
	const newContext = async (options?: Record<string, any>, ...rest: any[]) => {
		const [proxy, auth] = socks5Auth(options?.proxy);
		const context = await original.call(
			target,
			options && auth ? { ...options, proxy } : options,
			...rest,
		);
		if (auth) await context.addInitScript(proxyAuthInitScript(auth));
		return context;
	};
	(newContext as any)[CAMOUFOX_SOCKS5_AUTH] = true;
	owner.newContext = newContext;
	return target;
}

/**
 * Warn when newPage()/newContext() asks for isMobile: Camoufox only has desktop
 * identities, and Juggler ignores the option (TargetRegistry.js).
 */
export function attachDesktopOnlyWarning<T>(target: T): T {
	for (const name of ["newPage", "newContext"] as const) {
		const original = (target as any)[name];
		if (typeof original !== "function") continue;
		(target as any)[name] = (options?: Record<string, any>, ...rest: any[]) => {
			if (options?.isMobile || options?.is_mobile)
				LeakWarning.warn("is_mobile");
			return original.call(target, options, ...rest);
		};
	}
	return target;
}

/** The machine a browser's contexts must claim: its OS and, if hardware, its GPU. */
export type HostIdentity = [TargetOS | null, Gpu | null];

/** The render nodes, with the browser, whose GPU probe failed in this process. A
 * driver that hangs would otherwise hold every launch for the probe's whole bound. */
export const failedCards = new Set<string>();

/**
 * Whether the canvas is covered, and the host GPU the identity claims.
 *
 * The canvas renders on the host, so the identity claims the host's GPU when it
 * can: on the host's OS, a GPU or software renderer fpgen has recorded there,
 * with no GPU named or (canvasNoise unset) only that one named. With WebGL off
 * no GPU is claimed. Any other identity contradicts the pixels, so the canvas
 * is covered unless the caller chose canvas_noise: false.
 */
export async function planRendering(
	targetOs: string | null,
	canvasNoise: boolean | null | undefined,
	namedGpus: Gpu[],
	webglDisabled: boolean,
	probe: () => Promise<Gpu | null>,
): Promise<[boolean, Gpu | null]> {
	if (canvasNoise) return [true, null];
	if (targetOs && targetOs === utilsDeps.hostOsKey()) {
		const isRecorded = async (gpu: Gpu) =>
			(await utilsDeps.firefoxGpus(targetOs)).some(
				([vendor, renderer]) => vendor === gpu[0] && renderer === gpu[1],
			);
		const [named] = namedGpus;
		if (!named) {
			const host = webglDisabled ? null : await probe();
			if (host === null) return [false, null];
			if (await isRecorded(host)) return [false, host];
		} else if (
			canvasNoise == null &&
			!webglDisabled &&
			namedGpus.every(([v, r]) => v === named[0] && r === named[1]) &&
			(await isRecorded(named))
		) {
			let host: Gpu | null = null;
			try {
				host = await probe();
			} catch (error) {
				FallbackWarning.warn(
					"Probing the host's GPU",
					"the canvas placeholder",
					error,
				);
			}
			if (host && host[0] === named[0] && host[1] === named[1])
				return [false, host];
		}
	}
	return [canvasNoise == null, null];
}

/** Whether the caller's prefs turn WebGL off: only a real `true` does, as in goapi (#690). */
function webglPrefOff(prefs: Record<string, any>): boolean {
	return prefs["webgl.disabled"] === true;
}

/**
 * For a launch without the canvas placeholder, the machine its contexts must
 * claim: the host's OS, and the host GPU it claims (planRendering). Only for
 * the default `canvasNoise` (undefined); a caller who chose it, or built the
 * options, keeps their contexts as they ask. Read before the launch, so a
 * failed probe leaves no browser behind.
 */
export async function hostIdentity(
	fromOptions: Record<string, any>,
	canvasNoise: boolean | undefined,
): Promise<HostIdentity | null> {
	const prefs = fromOptions.firefoxUserPrefs ?? {};
	if (canvasNoise != null || hasCanvasPlaceholder(prefs)) return null;
	// Without the placeholder, the launch claimed the host's OS, and either no
	// named GPU or the host's own: the probe answers for both.
	const hostOs = utilsDeps.hostOsKey();
	const [covered, gpu] = await planRendering(
		hostOs,
		undefined,
		[],
		webglPrefOff(prefs),
		() =>
			utilsDeps.hostGpu(
				fromOptions.executablePath,
				fromOptions.headless,
				fromOptions.env,
				prefs,
			),
	);
	return covered ? null : [hostOs, gpu];
}

/**
 * The OS and GPU a new context on `browser` claims (null: drawn).
 *
 * On a browser without the canvas placeholder they are the host's, since the
 * canvas renders there; asking for anything else throws.
 */
export function contextIdentity(
	browser: any,
	os: string | undefined,
	preset: Record<string, any> | undefined,
): [string | undefined, Gpu | null] {
	const hostIdentity: [TargetOS, Gpu | null] | undefined =
		browser._camoufoxHostIdentity;
	if (!hostIdentity) return [os, null];
	const [hostOs, gpu] = hostIdentity;
	const hostName = OS_NAMES[hostOs];
	const hasPreset = pyTruthy(preset);
	const presetGpu = preset?.webgl ?? {};
	if (
		(os || hostName) !== hostName ||
		(hasPreset &&
			targetOsFromPlatform(preset?.navigator?.platform ?? "") !== hostName) ||
		(gpu &&
			hasPreset &&
			(presetGpu.unmaskedVendor !== gpu[0] ||
				presetGpu.unmaskedRenderer !== gpu[1]))
	) {
		throw new ValueError(
			`This browser renders its canvas as this ${hostName} machine, so its contexts claim it` +
				`${gpu ? ` and its GPU ${JSON.stringify(gpu)}` : ""}. Launch it with canvas_noise: true ` +
				"to give a context another OS or GPU.",
		);
	}
	return [hostName, gpu];
}

/** Record the launch's general.cpu_identity and core count: every context of
 * the browser computes as that CPU, on those cores. */
export function attachCpuIdentity(
	browser: any,
	fromOptions: Record<string, any>,
): void {
	browser._camoufoxCpuIdentity =
		fromOptions.firefoxUserPrefs?.["general.cpu_identity"];
	browser._camoufoxLaunchCores = JSON.parse(
		camouConfigBlob(fromOptions) || "{}",
	)["navigator.hardwareConcurrency"];
}

/** The navigator.hardwareConcurrency `browser`'s launch reports, or null: a
 * browser the launcher did not start. */
export function launchCoreCount(browser: any): number | null {
	return browser._camoufoxLaunchCores ?? null;
}

/** Record the launch's font list, with the OS it is of: NewContext gives it to
 * a context of that OS (#790). */
export function attachLaunchFonts(
	browser: any,
	fromOptions: Record<string, any>,
): void {
	const cfg = JSON.parse(camouConfigBlob(fromOptions) || "{}");
	if (!cfg.fonts?.length) return;
	browser._camoufoxLaunchFonts = {
		"navigator.platform": cfg["navigator.platform"],
		fonts: cfg.fonts,
	};
}

/** attachLaunchFonts' record, or null: a browser the launcher did not start, or
 * one launched with no font list. */
export function launchFonts(browser: any): Record<string, any> | null {
	return browser._camoufoxLaunchFonts ?? null;
}

/**
 * The CPU architecture `browser` computes as, from its launch's
 * general.cpu_identity, or null: a browser the launcher did not start, or one
 * that computes as the host (0).
 */
export function launchCpuArch(browser: any): string | null {
	const pref = browser._camoufoxCpuIdentity;
	if (!pref) return null;
	const table: Record<string, number> = LAUNCHER_CONSTANTS.cpuIdentityPref;
	const key = Object.keys(table).find((k) => table[k] === pref);
	return key ? key.split("/")[0] : null;
}

/** Record the host OS for NewContext, whose contexts are each told their own
 * HEVC answer; null where the launch's codec keys are not the launcher's (#739). */
export function attachHevcHost(
	browser: any,
	fromOptions: Record<string, any>,
): void {
	browser._camoufoxHevcHost = hevcHosts.get(fromOptions.env ?? {}) ?? null;
}

/** attachHevcHost's record, or null: a browser the launcher did not start. */
export function launchHevcHost(browser: any): TargetOS | null {
	return browser._camoufoxHevcHost ?? null;
}

/** Record whether the launch prefs carry the canvas placeholder, the pref
 * launchOptions() writes when planRendering covers the canvas. */
export function attachCanvasCover(
	browser: any,
	fromOptions: Record<string, any>,
): void {
	browser._camoufoxCanvasCovered = hasCanvasPlaceholder(
		fromOptions.firefoxUserPrefs ?? {},
	);
}

/**
 * CamoufoxWindow.sys.mjs's fillsClaimedScreen for a headless Linux claim, which
 * then has no shadow around it: change both.
 */
function startsMaximized(cfg: Record<string, any>): boolean {
	const outerW = cfg["window.outerWidth"] || 0;
	const outerH = cfg["window.outerHeight"] || 0;
	const availW = cfg["screen.availWidth"] || cfg["screen.width"];
	const availH = cfg["screen.availHeight"] || cfg["screen.height"];
	const innerW = cfg["window.innerWidth"];
	return Boolean(
		availW &&
			availH &&
			(!innerW || innerW === outerW) &&
			!cfg["window.innerHeight"] &&
			outerW >= availW &&
			outerH >= 0.9 * availH,
	);
}

/**
 * Record the launch window and screen on the browser for NewContext (#164).
 * The launch window is process-wide (browser-init.patch resizes the real
 * window once), so every context shares it. 1280x1040 is browser-init.patch's
 * default when the config sets no outer size.
 */
export function attachLaunchWindow(
	browser: any,
	fromOptions: Record<string, any>,
	virtualDisplay = false,
): void {
	const cfg = JSON.parse(camouConfigBlob(fromOptions) || "{}");
	const platform = cfg["navigator.platform"];
	const claimed = platform
		? osKeyOf(targetOsFromPlatform(platform))
		: OS_MAP[process.platform];
	browser._camoufoxLaunchWindow = {
		frame: windowFrame(
			claimed,
			Boolean(fromOptions.headless),
			virtualDisplay,
			startsMaximized(cfg),
		),
		outer: [
			cfg["window.outerWidth"] || 1280,
			cfg["window.outerHeight"] || 1040,
		],
		inner: [
			cfg["window.innerWidth"] ?? null,
			cfg["window.innerHeight"] ?? null,
		],
		screen: [cfg["screen.width"] ?? null, cfg["screen.height"] ?? null],
		unscaled: rendersUnscaled(
			Boolean(fromOptions.headless) || virtualDisplay,
			cfg,
			fromOptions.firefoxUserPrefs ?? {},
		),
	};
}

/**
 * Whether a new context on `browser` seeds the fork's canvas noise: only where
 * the launch left the canvas uncovered. Playwright keeps no launch options, so
 * a browser NewBrowser did not launch (firefox.launch(), connect()) has no
 * record and is seeded: on a covered one the placeholder answers every read
 * before the perturb, while skipping would drop the noise of an uncovered one.
 */
export function contextCanvasSeed(browser: any): boolean {
	return !browser._camoufoxCanvasCovered;
}

/**
 * Normalise a context-options object onto the JS API's `viewport: null`,
 * defaulting to it when the caller expressed no preference. Playwright-Python
 * takes `no_viewport=True`; a caller-supplied `noViewport` is accepted and
 * translated.
 */
export function applyNoViewport(
	opts: Record<string, any>,
): Record<string, any> {
	const out = { ...opts };
	if ("noViewport" in out) {
		const noViewport = out.noViewport;
		delete out.noViewport;
		if (noViewport && !("viewport" in out)) out.viewport = null;
		return out;
	}
	if (!("viewport" in out)) out.viewport = null;
	return out;
}

/**
 * Default newPage()/newContext() to no viewport.
 *
 * Playwright applies a 1280x720 viewport by default, which makes Juggler ask
 * the content window to become 1280x720 (TargetRegistry.updateViewportSize).
 * When Camoufox is pinning the window to a spoofed size, that request can
 * never be satisfied, and awaitViewportDimensions has no timeout -- so the
 * second newPage() hangs forever (daijro/camoufox#666). An explicit viewport
 * from the caller always wins.
 */
export function attachNoViewportDefault<T>(target: T): T {
	for (const name of ["newPage", "newContext"] as const) {
		const original = (target as any)[name];
		if (typeof original !== "function") continue;
		(target as any)[name] = (options?: Record<string, any>, ...rest: any[]) =>
			original.call(target, applyNoViewport(options ?? {}), ...rest);
	}
	return target;
}

/** The headless modes NewBrowser and launchServer accept. */
export type Headless = boolean | "virtual" | "virtual-gpu";

/** The options of the GPU a launch draws on. */
export interface GpuDisplayOptions {
	/** The GPU for headless="virtual-gpu", and for headless=true on Linux: an
	 * index, a render or card node, a PCI address, vendor:device ids or a vendor
	 * name. Defaults to $CAMOUFOX_GPU, or the host's only GPU; headless=true
	 * then takes the boot card of several. */
	gpu?: string | number;
	/** Fail the launch (the default) when the browser on the GPU display does
	 * not render on the GPU; false warns instead. */
	require_gpu?: boolean;
}

/**
 * Start the display headless="virtual" or "virtual-gpu" asks for, or name the
 * card `gpu` selects to a headless=true launch on Linux.
 *
 * Takes the display's own options out of `options` and points the launch at
 * the display. Returns the display, or null, and the headless value to launch
 * with.
 */
export async function startVirtualDisplay(
	headless: Headless | undefined,
	debug: boolean | undefined,
	options: LaunchOptions & GpuDisplayOptions,
	fromOptions?: Record<string, any>,
): Promise<[VirtualDisplay | null, boolean | undefined]> {
	const { gpu, require_gpu } = options;
	delete options.gpu;
	delete options.require_gpu;
	let display: VirtualDisplay;
	if (headless === "virtual-gpu") {
		display = new GpuDisplay(
			utilsDeps.selectGpu(gpu),
			debug ?? false,
			require_gpu !== false,
		);
		options.firefox_user_prefs = {
			...GPU_PREFS,
			...options.firefox_user_prefs,
		};
	} else if (require_gpu !== undefined) {
		throw new ValueError("require_gpu applies to headless='virtual-gpu' only");
	} else if (gpu !== undefined) {
		if (headless !== true || utilsDeps.hostOsKey() !== "lin") {
			throw new ValueError(
				"gpu applies to headless=true on Linux and headless='virtual-gpu' only",
			);
		}
		if (fromOptions && Object.keys(fromOptions).length) {
			throw new ValueError(
				`gpu does nothing with from_options: set ${GPU_ENV_VAR} where launchOptions() builds them`,
			);
		}
		const env = options.env ?? process.env;
		const node = utilsDeps.namedRenderNode(gpu);
		const set = env[RENDER_NODE_ENV];
		if (set !== undefined && set !== node) {
			throw new ValueError(
				`gpu='${gpu}' is ${node}, but the environment has ${RENDER_NODE_ENV}='${set}'. ` +
					"Pass one of them.",
			);
		}
		options.env = { ...env, [RENDER_NODE_ENV]: node } as EnvVars;
		return [null, headless];
	} else if (headless === "virtual") {
		display = new VirtualDisplay(debug ?? false);
	} else {
		return [null, headless];
	}
	options.virtual_display = await display.get();
	return [display, false];
}

/**
 * Attaches the virtual display to the browser's cleanup, and on a GPU display
 * checks the browser renders on the GPU. (Python has an async and a sync
 * variant; playwright-core has one API.)
 */
export async function attachVirtualDisplay<T>(
	browser: T,
	virtualDisplay?: VirtualDisplay | null,
): Promise<T> {
	if (!virtualDisplay) return browser; // Skip if no virtual display is provided

	const target = browser as any;
	const originalClose = target.close.bind(target);

	target.close = async (...args: any[]) => {
		try {
			return await originalClose(...args);
		} finally {
			virtualDisplay.kill();
		}
	};
	// close() never runs on an unexpected disconnect/close, so wire teardown
	// directly too; kill() is idempotent.
	target.on?.(target.contexts ? "disconnected" : "close", () =>
		virtualDisplay.kill(),
	);
	target._virtualDisplay = virtualDisplay;

	if (virtualDisplay instanceof GpuDisplay) {
		try {
			await proveGpu(target, virtualDisplay);
		} catch (error) {
			await target.close();
			throw error;
		}
	}
	return browser;
}

/**
 * The Firefox version of the build about to launch: the named executable's own
 * application.ini, or the installed release. A named executable without one
 * throws, since claiming another build's version would leak in the UA.
 */
export function resolveVerstr(executablePath?: string | null): string {
	if (!executablePath) return utilsDeps.installedVerStr();
	const ini = buildFile(executablePath, "application.ini");
	for (const line of fs.readFileSync(ini, "utf-8").split(/\r\n|\r|\n/)) {
		if (line.startsWith("Version=")) {
			return line.slice("Version=".length).trim();
		}
	}
	throw new ValueError(`${ini} names no Version`);
}

/** A bound on the screen a generated fingerprint may claim. */
type ScreenConstraint =
	| Screen
	| {
			min_width?: number;
			max_width?: number;
			min_height?: number;
			max_height?: number;
			minWidth?: number;
			maxWidth?: number;
			minHeight?: number;
			maxHeight?: number;
	  };

function toScreen(screen: ScreenConstraint): Screen {
	if (screen instanceof Screen) return screen;
	const s = screen as Record<string, number | undefined>;
	return new Screen({
		minWidth: s.minWidth ?? s.min_width,
		maxWidth: s.maxWidth ?? s.max_width,
		minHeight: s.minHeight ?? s.min_height,
		maxHeight: s.maxHeight ?? s.max_height,
	});
}

/** The camelCase keys launchOptions() returns that a snake_case option feeds. */
const CAMEL_TWINS = {
	executablePath: "executable_path",
	firefoxUserPrefs: "firefox_user_prefs",
};

export interface LaunchOptions {
	/** Camoufox properties to use.
	 * (read https://github.com/daijro/camoufox/blob/main/README.md) */
	config?: Record<string, any>;
	/** Operating system to use for the fingerprint generation. Can be
	 * "windows", "macos", "linux", or a list to randomly choose from. */
	os?: ListOrString;
	/** Whether to block all images. */
	block_images?: boolean;
	/** Whether to block WebRTC entirely. */
	block_webrtc?: boolean;
	/** Whether to block WebGL. To prevent leaks, only use this for special cases. */
	block_webgl?: boolean;
	/** Disables the Cross-Origin-Opener-Policy, allowing elements in cross-origin
	 * iframes, such as the Turnstile checkbox, to be clicked. */
	disable_coop?: boolean;
	/** Use a specific WebGL vendor/renderer pair, as [vendor, renderer]. */
	webgl_config?: [string, string];
	/** The CPU the identity computes as: { arch: "x86" or "arm", manufacturer },
	 * either key optional (a manufacturer implies its arch). Firefox never
	 * reports it, but canvas pixels, Web Audio samples, encoded Opus,
	 * relaxed-SIMD wasm and NaN signs differ between x86-64 and ARM64, and
	 * canvas and Opus between Intel and AMD; the browser computes them as the
	 * claimed CPU does. Manufacturers per OS: macos x86 intel, arm apple;
	 * windows x86 intel or amd, arm qualcomm; linux x86 intel or amd, arm
	 * apple, qualcomm, broadcom, nvidia, ampere, rockchip, mediatek, amlogic or
	 * allwinner. A pair no machine on the OS has (an AMD Mac, an Apple x86 CPU),
	 * or one the GPU contradicts (an Apple GPU on x86, an Intel iGPU on AMD),
	 * throws ValueError. Without `os`, the OS is drawn among those with a
	 * recorded GPU for the CPU. By default the CPU follows the GPU (Apple GPU:
	 * Apple ARM; Intel iGPU or Intel Mac: Intel; Radeon iGPU: AMD) and a core
	 * count only Intel ships (which never makes an ARM CPU x86), otherwise x86
	 * drawn 81% Intel, as among Firefox's x86 users. */
	cpu?: { arch?: "x86" | "arm"; manufacturer?: string };
	/** Calculate longitude, latitude, timezone, country, & locale based on the IP
	 * address. Pass the target IP address to use, or `true` to find it. Unset, it
	 * is `true` with a proxy whose server does not contain "localhost", unless
	 * `config` sets geolocation:latitude and geolocation:longitude. A failed
	 * lookup throws. */
	geoip?: string | boolean;
	/** Name of the GeoIP database to use (e.g. "GeoIP AIO by daijro"). */
	geoip_db?: string;
	/** Driver-side humanization per channel, `{ mouse, keyboard, scroll, seed }` of myuri() or raw(); `true` is myuri() on every channel, and a channel the object omits is myuri(). The browser never humanizes input itself. */
	humanize?: HumanizeSetting;
	/** Locale(s) to use. The first listed locale is used for the Intl API. */
	locale?: string | string[];
	/** List of Firefox addons to use (paths to extracted addons). */
	addons?: string[];
	/** Font families to claim in addition to the identity's drawn list (or to
	 * `config.fonts`, when set). A family the list holds is not repeated. */
	fonts?: string[];
	/** If enabled, claim `fonts` alone, and do not pass OS-specific system fonts to Camoufox. */
	custom_fonts_only?: boolean;
	/** Load the uBlock Origin the browser bundles. Off by default: stock Firefox
	 * has no ad blocker, and a page can see one. */
	ublock?: boolean;
	/** Bundled addons that `ublock` does not load. No effect without `ublock`. */
	exclude_addons?: DefaultAddon[];
	/** Constrains the screen dimensions of the generated fingerprint. */
	screen?: ScreenConstraint;
	/** Set a fixed window size instead of generating a random one. */
	window?: [number, number];
	/** Use a custom fpgen fingerprint. */
	fingerprint?: Record<string, any>;
	/** Opt into real fingerprint presets: `true` for a random bundled preset,
	 * or a preset object. */
	fingerprint_preset?: boolean | Record<string, any>;
	/** Firefox version to use. Defaults to the current Camoufox version. */
	ff_version?: number;
	/** Whether to run the browser in headless mode. Defaults to false.
	 * `true` is Firefox's own headless mode and starts no display; only
	 * `"virtual"` and `"virtual-gpu"` (Camoufox, NewBrowser and launchServer)
	 * start one. launchOptions() alone starts no display. */
	headless?: boolean;
	/** Whether to enable running scripts in the main world ("mw:" prefix). */
	main_world_eval?: boolean;
	/** Whether to allow addons to open new tabs. Defaults to false. */
	allow_addon_new_tab?: boolean;
	/** Custom Camoufox browser executable path. */
	executable_path?: string;
	/** Select a specific installed browser version ("official/beta.20",
	 * "beta.20", "134.0.2-beta.20"). Never downloaded. Defaults to the paired build. */
	browser?: string;
	/** Firefox user preferences to set. */
	firefox_user_prefs?: Record<string, any>;
	/** Proxy to use for the browser. */
	proxy?: ProxyConfig;
	/** Cache previous pages, requests, etc (uses more memory). */
	enable_cache?: boolean;
	/** Arguments to pass to the browser. */
	args?: string[];
	/** Environment variables to set. Defaults to a copy of process.env. */
	env?: EnvVars;
	/** Suppress leak warnings for options you are deliberately overriding. */
	i_know_what_im_doing?: boolean;
	/** Prints the config being sent to Camoufox. */
	debug?: boolean;
	/** Virtual display number, e.g. ":99". Handled by Camoufox, NewBrowser and launchServer. */
	virtual_display?: string;
	/** Pin the browser to navigator.hardwareConcurrency cores (Linux/Windows).
	 * OFF by default -- it costs real CPU and serializes concurrent launches. */
	pin_cpu_cores?: boolean;
	/** Replace canvas and WebGL readback with random data, as
	 * privacy.resistFingerprinting does in LibreWolf, Tor Browser and Mullvad
	 * Browser. Stock Firefox does not, so it warns. By default (undefined) the
	 * identity on the host's OS claims the GPU the host renders with, uncovered;
	 * it is on whenever the identity claims another OS or another GPU
	 * (webgl_config, a preset's, or a host GPU fpgen never recorded), whose
	 * canvas would otherwise show the host. */
	canvas_noise?: boolean | null;
	/** Additional Firefox launch options, passed straight through to Playwright. */
	[key: string]: any;
}

/**
 * Builds the Playwright Firefox launch options for Camoufox.
 *
 * Accepts all Playwright Firefox launch options, along with the Camoufox ones
 * documented on {@link LaunchOptions}.
 */
export async function launchOptions({
	config,
	os: targetOsOption,
	block_images,
	block_webrtc,
	block_webgl,
	disable_coop,
	webgl_config,
	cpu,
	geoip,
	geoip_db,
	humanize,
	locale,
	addons,
	fonts,
	custom_fonts_only,
	ublock,
	exclude_addons,
	screen,
	window,
	fingerprint,
	fingerprint_preset,
	ff_version,
	headless,
	main_world_eval,
	allow_addon_new_tab,
	executable_path,
	browser,
	firefox_user_prefs,
	proxy,
	enable_cache,
	args,
	env,
	i_know_what_im_doing,
	debug,
	virtual_display,
	pin_cpu_cores,
	canvas_noise,
	...passthrough
}: LaunchOptions = {}): Promise<Record<string, any>> {
	// The result spreads `passthrough` last, so a camelCase twin of an option
	// read here would replace the launcher's value unchecked (#759).
	for (const [key, option] of Object.entries(CAMEL_TWINS)) {
		if (Object.hasOwn(passthrough, key)) {
			throw new Error(
				`launchOptions() sets \`${key}\` itself: pass \`${option}\` instead.`,
			);
		}
	}
	utilsDeps.ensureBrowserProfileDir(env);

	// The launch fills these in, so it works on copies: a caller's object
	// reused for a second launch would otherwise carry the first identity's
	// values in, as if the caller had set them.
	config = { ...config };
	addons = [...(addons ?? [])];
	args = [...(args ?? [])];
	firefox_user_prefs = { ...firefox_user_prefs };
	checkScalePref(firefox_user_prefs);

	// Set default values for optional arguments
	headless ??= false;
	custom_fonts_only ??= false;
	i_know_what_im_doing ??= false;
	// Keep per-launch overrides isolated from the process environment and from
	// mappings supplied by callers. In particular, DISPLAY must not outlive the
	// virtual display that owns it.
	env = env == null ? ({ ...process.env } as EnvVars) : { ...env };
	// CAMOUFOX_EXECUTABLE_PATH points every launch at a specific build without
	// threading the path through each call site; the CI runners set it.
	const envExecutable = (process.env.CAMOUFOX_EXECUTABLE_PATH ?? "").trim();
	if (browser) {
		if (executable_path || envExecutable) {
			throw new ValueError(
				`browser '${browser}' selects an installed build, but ` +
					`${executable_path ? "executable_path" : "CAMOUFOX_EXECUTABLE_PATH"} ` +
					"names a binary too. Pass one of them.",
			);
		}
		// A selected build is launched like a caller's own binary: its files
		// are read from beside it, and the paired build is neither used nor fetched.
		executable_path = utilsDeps.selectedLaunchPath(browser);
	} else if (executable_path == null && envExecutable) {
		executable_path = envExecutable;
	}
	if (typeof executable_path === "string") {
		// The macOS app finds libxul from the path it is started with and exits
		// with "Couldn't load XPCOM." for a symlink (#378). A missing binary is
		// left to the read of its files below, which names the file.
		const resolved = path.resolve(executable_path);
		executable_path = fs.existsSync(resolved)
			? fs.realpathSync(resolved)
			: resolved;
	}

	// Handle virtual display
	if (virtual_display) {
		env.DISPLAY = virtual_display;
		// Virtual display uses Xvfb (X11). If the host session forces Wayland via
		// env vars, GTK/Firefox may try Wayland and ignore DISPLAY.
		env.GDK_BACKEND = "x11";
		delete env.WAYLAND_DISPLAY;
		env.MOZ_ENABLE_WAYLAND = "0";
	}

	// The card a headless browser on Linux draws on. An automatic choice waits
	// for the rendering plan below, which can refuse it.
	let automaticNode: string | null = null;
	if (
		headless &&
		utilsDeps.hostOsKey() === "lin" &&
		env[RENDER_NODE_ENV] === undefined
	) {
		if (process.env[GPU_ENV_VAR]?.trim()) {
			env[RENDER_NODE_ENV] = utilsDeps.namedRenderNode();
		} else {
			automaticNode = utilsDeps.automaticRenderNode();
		}
	}

	coherence.refuseEmptyIdentity(config);
	// Warn the user for manual config settings
	if (!i_know_what_im_doing) {
		warnManualConfig(config);
	}
	const userSetNavigator = isDomainSet(config, "navigator.");
	if (cpu !== undefined && cpu !== null) {
		const pin = Boolean(pin_cpu_cores);
		// A caller's fingerprint or preset object brings its own OS, whatever `os` draws.
		const source =
			fingerprint != null ||
			(isPlainObject(fingerprint_preset) && pyTruthy(fingerprint_preset));
		targetOsOption = await osForCpu(
			cpu,
			targetOsOption,
			source
				? null
				: reportedCoreCount(config, userSetNavigator, pin, {
						cpuCount: utilsDeps.hostCpuCount(),
					}),
			coreCountNote(
				userSetNavigator,
				pin,
				undefined,
				"an Intel Mac",
				"pass another os",
			),
		);
	}
	const callerKeys: ReadonlySet<string> = new Set(Object.keys(config));
	const passedFingerprint = fingerprint != null;

	// Snapshot which domains the USER set before fingerprint generation fills in
	// the rest. The post-generation corrections below must only touch generated
	// values, never override what the user passed.
	const userSetArch = isDomainSet(
		config,
		"navigator.platform",
		"navigator.oscpu",
	);
	const userSetScreenWindow = isDomainSet(config, "screen.", "window.");
	const userSetMediaDevices = isDomainSet(config, "mediaDevices:");
	const userSetFonts = isDomainSet(config, "fonts");
	const userSetVoices = isDomainSet(config, "voices", "voices:speechd");
	const userSetDnt = "navigator.doNotTrack" in config;
	const userSetGpc = "navigator.globalPrivacyControl" in config;
	const userSetAcceptEncoding = "headers.Accept-Encoding" in config;
	dropAudioSeed(config);

	// The salt that makes every seeded draw belong to this identity (see
	// fingerprints.identitySalt): stable when the caller pinned the identity --
	// a fingerprint, a preset object, or their own config naming the UA -- and
	// fresh otherwise.
	let salt: bigint | number;
	if (fingerprint != null) {
		salt = utilsDeps.identitySalt(fingerprint);
	} else if (isPlainObject(fingerprint_preset)) {
		salt = utilsDeps.identitySalt(fingerprint_preset);
	} else if ("navigator.userAgent" in config) {
		salt = utilsDeps.identitySalt({ ...config });
	} else {
		salt = utilsDeps.identitySalt();
	}

	// Assert the target OS is valid
	if (pyTruthy(targetOsOption)) {
		checkValidOs(targetOsOption as ListOrString);
	} else if (pyTruthy(webgl_config)) {
		// webgl_config requires OS to be set
		throw new ValueError("OS must be set when using webgl_config");
	}

	// The managed install is resolved lazily in Python (camoufox_path() may
	// download); here that download is async, so do it before any sync lookup.
	if (!executable_path) {
		await utilsDeps.ensureCamoufoxInstalled();
	}
	warnIfPackageOutdated();

	// uBlock Origin is the copy that build bundles, beside its binary
	if (ublock) {
		await utilsDeps.addDefaultAddons(
			addons,
			exclude_addons,
			executable_path ? String(executable_path) : utilsDeps.launchPath(),
		);
	}

	// Confirm all addon paths are valid
	if (addons.length) {
		utilsDeps.confirmPaths(addons);
		config.addons = addons;
	}

	// Get the Firefox version
	let ffVersionStr: string;
	if (ff_version) {
		ffVersionStr = String(ff_version);
		LeakWarning.warn("ff_version", i_know_what_im_doing);
	} else {
		ffVersionStr = resolveVerstr(executable_path).split(".")[0];
	}

	// Generate a fingerprint
	let usedPreset = false;
	let sourceDpr: number | undefined;
	if (fingerprint != null) {
		// User passed a custom fingerprint
		if (!i_know_what_im_doing) {
			checkCustomFingerprint(fingerprint);
		}
	} else if (pyTruthy(fingerprint_preset)) {
		// User opted into real fingerprint presets
		const preset = isPlainObject(fingerprint_preset)
			? fingerprint_preset
			: await utilsDeps.getRandomPreset(targetOsOption, ffVersionStr);
		if (pyTruthy(preset)) {
			mergeInto(
				config,
				await utilsDeps.fromPreset(preset as any, ffVersionStr, salt),
			);
			usedPreset = true;
			sourceDpr = (preset as any).screen?.devicePixelRatio;
		}
	}

	// Bound the geometry to the real display. The generator only honours this
	// when its pool has a match, so it is re-applied after generation as well.
	// `headless` and "is there a display to probe" are separate questions.
	const screenCons: Screen | null = screen
		? toScreen(screen)
		: utilsDeps.hasDisplay(env)
			? utilsDeps.getScreenCons(headless)
			: null;
	const hostVisibleHeight =
		headless === false && !virtual_display && utilsDeps.hasDisplay(env)
			? utilsDeps.visibleHeight()
			: null;

	if (!usedPreset && fingerprint == null) {
		// Default: synthetic generation via fpgen (infinite unique fingerprints)
		// resolveCpu(cpu, "mac") throws for a CPU no Mac has, so ask only while
		// macOS is still a candidate.
		const intelMac =
			cpu != null &&
			Boolean(targetOsOption?.includes("macos")) &&
			coherence.resolveCpu(cpu, "mac")["cpu:arch"] === "x86";
		// A measured portrait or square monitor shrinks nothing (#700), so it
		// bounds no draw either: the draw would be held to screens that fit it
		const portrait =
			!screen &&
			screenCons != null &&
			(screenCons.maxHeight as number) >= (screenCons.maxWidth as number);
		fingerprint = await utilsDeps.generateFingerprint({
			screen: (!portrait && screenCons) || undefined,
			window,
			os: targetOsOption,
			intelMac,
			unscaled: rendersUnscaled(
				Boolean(headless || virtual_display),
				config,
				firefox_user_prefs,
			),
		});
	}

	if (!usedPreset && fingerprint != null) {
		// Inject the generated fingerprint into the config
		mergeInto(config, utilsDeps.fromFpgen(fingerprint, ffVersionStr));
	}

	const targetOs = getTargetOs(config);
	if (cpu !== undefined && cpu !== null) {
		Object.assign(config, coherence.resolveCpu(cpu, targetOs));
	}

	// fpgen.yml leaves devicePixelRatio unmapped, so the page reports the
	// rendering scale while the screen keeps fpgen's CSS sizes. A drawn ratio no
	// display offers is a browser zoom that shrank those sizes (1760x990 at
	// 1.0909 is a 1920x1080 monitor at 110%): it moves to the display's scale
	// with the geometry rescaled, so the screen is the display it was recorded
	// on. Here, before the display clamp and the available area are derived
	// from it.
	if (
		!usedPreset &&
		fingerprint != null &&
		typeof fingerprint === "object" &&
		!userSetScreenWindow
	) {
		const drawnDpr = (fingerprint as Record<string, any>).window
			?.devicePixelRatio;
		if (
			!("window.devicePixelRatio" in config) &&
			coherence.isZoomedRatio(drawnDpr, targetOs)
		) {
			// The scale a caller's layout.css.devPixelsPerPx renders at is what
			// the page sees, so the ratio moves to that: otherwise the page reports one
			// devicePixelRatio and matches another in matchMedia('(resolution)').
			// One no display mode offers is not claimed: the browser reports its own.
			config["window.devicePixelRatio"] = drawnDpr;
			coherence.repairDevicePixelRatio(
				config,
				targetOs,
				callerScale(firefox_user_prefs),
			);
		}
	}

	// A preset whose screen is a phone viewport is not a real desktop device.
	if (!userSetScreenWindow && coherence.screenIsImplausible(config)) {
		coherence.repairScreenOrientation(config);
		utilsDeps.raiseScreenToModernFloor(config, targetOs);
	}

	// Correct fingerprint inconsistencies that leak as headless /
	// impossible-geometry tells, unless the user is driving these themselves.
	if (!userSetArch) utilsDeps.fixNavigatorArch(config, targetOs);
	if (!userSetNavigator)
		utilsDeps.fixHardwareConcurrency(
			config,
			Boolean(pin_cpu_cores),
			{},
			targetOs,
		);
	// The monitor in CSS pixels at the scale the fit check below reads, so a
	// filled window cannot fail it.
	const css = (pixels: number | null | undefined) => {
		if (!pixels) return undefined;
		const scale = physicalScale(config, firefox_user_prefs);
		const size = Math.trunc(pixels / scale);
		// The float product can pass the monitor: Math.trunc(1430 / 1.1) * 1.1 > 1430
		return size * scale > pixels ? size - 1 : size;
	};
	const bounds =
		headless === false && !virtual_display ? screenCons : undefined;
	const displayWidth = css(bounds?.maxWidth);
	const displayHeight = css(bounds?.maxHeight);

	if (!userSetScreenWindow) {
		// Lift netbook-era geometry to something current hardware reports,
		// before the display clamp below so a smaller real monitor still wins
		// where its size is one a desktop has (#729, #700). Synthetic draws only:
		// a preset is a real device.
		if (!usedPreset) {
			utilsDeps.raiseScreenToModernFloor(config, targetOs);
		}
		// Headless has no display, so it reports devicePixelRatio 1. Before the
		// clamps below, which only shrink.
		if (headless && !screen) {
			utilsDeps.resampleScreenForDpr1(
				config,
				targetOs,
				sourceDpr,
				ffVersionStr,
				utilsDeps.identitySeed(config, salt),
			);
		}
		// Headful on a real monitor only: the claimed screen follows the monitor
		// the window is drawn on. headless has no window to overflow, and
		// headless="virtual" reaches here as headless=false with a 1x1 Xvfb.
		if (headless === false && !virtual_display && screenCons) {
			const fit = physicalScale(config, firefox_user_prefs);
			utilsDeps.clampScreenToDisplay(
				config,
				(screenCons.maxWidth &&
					Math.trunc(screenCons.maxWidth / fit)) as number,
				(screenCons.maxHeight &&
					Math.trunc(screenCons.maxHeight / fit)) as number,
				!screen,
			);
		}
	}
	// Beside a caller's screen or window the drawn values are fitted all the same,
	// and every value the caller set, `window` included, is put back before the
	// next step reads it.
	const keys = [...callerKeys];
	if (window && !usedPreset && !passedFingerprint)
		keys.push("window.outerWidth", "window.outerHeight");
	const kept = Object.fromEntries(
		(userSetScreenWindow ? keys : [])
			.filter((key) => key in config)
			.map((key) => [key, config[key]]),
	);
	utilsDeps.followBaselineProtection(config, targetOs);
	Object.assign(config, kept);
	// The screen the clamp left can be larger than the monitor, so the window
	// is fitted to the monitor itself.
	// A monitor no taller than the taskbar is the bound itself, as in goapi.
	// A caller's own geometry is bounded by the whole monitor.
	const taken = BASELINE_TASKBAR_HEIGHT[targetOs];
	const belowTaskbar =
		displayHeight &&
		(displayHeight > taken && !userSetScreenWindow
			? displayHeight - taken
			: displayHeight);
	const outerHeights = [css(hostVisibleHeight), belowTaskbar].filter(
		(h): h is number => Boolean(h),
	);
	const maxOuterHeight = outerHeights.length
		? Math.min(...outerHeights)
		: undefined;
	utilsDeps.fillWindowSize(
		config,
		targetOs,
		displayWidth,
		userSetScreenWindow ? maxOuterHeight : belowTaskbar,
		userSetScreenWindow,
	);
	// The monitor refuses, never shrinks, a size set beside a caller's (#671).
	if (userSetScreenWindow) utilsDeps.clampWindowDimensions(config);
	else utilsDeps.clampWindowDimensions(config, maxOuterHeight, displayWidth);
	utilsDeps.clampWindowPosition(config, displayWidth, displayHeight);
	Object.assign(config, kept);

	// Deliberately NOT setting window.history.length: browser/settings/camoufox.cfg runs
	// Firefox's stock max_entries, so the real value starts at 1 and grows with
	// each navigation; pinning it would contradict history.back().

	const ownsCodecs = setHostHidingKeys(config, targetOs, utilsDeps.hostOsKey());

	if (custom_fonts_only) {
		firefox_user_prefs["gfx.bundled-fonts.activate"] = 0;
		if (fonts?.length) {
			LeakWarning.warn("custom_fonts_only", i_know_what_im_doing);
		} else {
			throw new ValueError(
				"No custom fonts were passed, but `custom_fonts_only` is enabled.",
			);
		}
	} else if (!userSetFonts || !pyTruthy(config.fonts)) {
		// Draw the font subset HERE, after every identity fix-up above, so the
		// seed sees the final UA/screen/cores/GPU: the same presented identity
		// always gets the same font list (#442/#765).
		const osName = OS_NAMES[targetOs] ?? "macos";
		try {
			config.fonts = utilsDeps.generateRandomFontSubset(
				osName,
				utilsDeps.identitySeed(config, salt),
				// host's own OS on macOS/Windows: the real system fonts are used
				// (font-hijacker.patch keeps the bundle inactive), so only the OS
				// base is claimed
				(targetOs === "mac" || targetOs === "win") &&
					utilsDeps.hostOsKey() === targetOs,
			);
		} catch (e) {
			if (!isPyError(e, "OSError", "ValueError")) throw e;
			FallbackWarning.warn(
				"Drawing the font list",
				`every font fonts.json lists for ${targetOs}`,
				e,
				config["navigator.userAgent"],
			);
			updateFonts(config, targetOs);
		}
	}

	// `fonts` adds to the identity's list (the draw, or the caller's own
	// config); custom_fonts_only claims the caller's alone.
	if (fonts?.length) {
		config.fonts = custom_fonts_only
			? fonts
			: [...new Set([...(config.fonts ?? []), ...fonts])];
	}

	// CAMOUFOX_NO_GENERIC_PREFS=1 is a test hook: it lets the browser-side #162
	// fix be measured without these prefs hiding it.
	if (process.env.CAMOUFOX_NO_GENERIC_PREFS !== "1") {
		for (const [key, value] of Object.entries(genericFontPrefs(targetOs))) {
			setInto(firefox_user_prefs, key, value);
		}
	}

	// Draw the identity's media devices unless the caller set any mediaDevices:
	// key. An empty enumerateDevices() list is a headless tell; a wrong label
	// after a grant is a spoof tell.
	if (!userSetMediaDevices) {
		await utilsDeps.setMediaDevicesDefaults(config, salt);
	}

	// Scrollbars: pin the look-and-feel to the claimed OS so headless == headed
	// == stock, and for Windows to the version the identity's font draw
	// presents (Win11 fonts with classic scrollbars is a pair no real machine
	// produces).
	let windows11 = false;
	if (targetOs === "win") {
		const presentedFonts: string[] = config.fonts || [];
		windows11 =
			!presentedFonts.length ||
			presentedFonts.some((font) => WINDOWS_11_MARKER_FONTS.has(font));
		setInto(firefox_user_prefs, "ui.useOverlayScrollbars", windows11 ? 1 : 0);
	} else {
		setInto(firefox_user_prefs, "ui.useOverlayScrollbars", 1);
	}

	// Headless Firefox answers system colors from stand-ins, and a virtual display
	// has no desktop theme. A ui.* pref comes before both, so it would also replace
	// a real desktop's own theme: only where the launch has none.
	if (headless || virtual_display) {
		const look = desktopLook(targetOs, utilsDeps.hostOsKey(), windows11);
		for (const [pref, value] of Object.entries(look)) {
			setInto(firefox_user_prefs, pref, value);
		}
	}

	// Stock doubles a wheel's lines on Windows and Linux and never on macOS, and
	// a page reads the result in deltaY (docs/input-dispatch.md).
	setInto(
		firefox_user_prefs,
		"mousewheel.system_scroll_override.enabled",
		targetOs !== "mac",
	);

	// Only macOS's build has -moz-osx-font-smoothing (and -webkit-font-smoothing),
	// and a page sees which properties a style declaration has.
	setInto(
		firefox_user_prefs,
		"layout.css.osx-font-smoothing.enabled",
		targetOs === "mac",
	);

	// A build's default monospace and Thai minimum sizes are its platform's.
	for (const [pref, value] of Object.entries(
		LAUNCHER_CONSTANTS.fontSizes.prefs[targetOs],
	)) {
		setInto(firefox_user_prefs, pref, value);
	}

	// A Windows identity on another host: answers that come from the host
	// build's platform code are set to what stock Windows Firefox gives.
	if (targetOs === "win" && utilsDeps.hostOsKey() !== "win") {
		// Math.sin/cos/tan/pow as the Windows CRT computes them, to the last bit
		// (windows-crt-math.patch).
		setInto(firefox_user_prefs, "javascript.options.use_ucrt_math", true);

		// Keyboard: Windows' shortcut tables instead of GTK's text bindings, and
		// AltGr as keyCode 18 rather than 225 (windows-keyboard.patch).
		setInto(config, "input:windowsKeyboard", true);

		for (const [pref, value] of Object.entries(WINDOWS_BEHAVIOUR_PREFS)) {
			setInto(firefox_user_prefs, pref, value);
		}

		// The scrollbars pinned above are drawn by the host build's theme (GTK's
		// 12 px where Windows 10 draws 17): draw Windows' own, 4 Windows 10 or
		// 5 Windows 11 (17 px: only Windows' build reads a system metric).
		const overlay = firefox_user_prefs["ui.useOverlayScrollbars"];
		setInto(
			firefox_user_prefs,
			"widget.non-native-theme.scrollbar.style",
			overlay ? 5 : 4,
		);
	}

	// Per-character font fallback, synchronous for a linux identity and for any
	// identity of another OS than the host's: with async fallback on, the first
	// measurement of a character only one bundled family provides returns the
	// primary family's .notdef (#165). A mac identity on a mac host must NOT get
	// this; see the same block in python/src/camoufox/utils.py.
	if (targetOs === "lin" || targetOs !== utilsDeps.hostOsKey()) {
		setInto(firefox_user_prefs, "gfx.font_rendering.fallback.async", false);
	}

	// Storage quota, from the host's own disk (see stockProfileDiskCapacityKb).
	const quotaLimitKb = utilsDeps.stockProfileDiskCapacityKb();
	if (quotaLimitKb) {
		setInto(firefox_user_prefs, QUOTA_FIXED_LIMIT_PREF, quotaLimitKb);
	}

	// navigator.doNotTrack and navigator.globalPrivacyControl are pref-backed in
	// Firefox; spoofing them anywhere else leaves the wire (or the worker)
	// contradicting the API (daijro/camoufox#760). A stock Firefox 152 reports
	// "unspecified" and false, so generated values are dropped unless the
	// caller set them explicitly. screen.colorDepth is left as drawn.
	if (!userSetDnt) {
		delete config["navigator.doNotTrack"];
	}
	if (!userSetGpc) {
		delete config["navigator.globalPrivacyControl"];
	}
	const dnt = config["navigator.doNotTrack"];
	firefox_user_prefs["privacy.donottrackheader.enabled"] =
		dnt != null && pyStr(dnt) === "1";
	const gpc = config["navigator.globalPrivacyControl"];
	firefox_user_prefs["privacy.globalprivacycontrol.enabled"] =
		gpc != null ? pyTruthy(gpc) : false;

	// Accept-Encoding: Firefox's own value is already what the identity claims,
	// so the generated header is dropped unless the caller set it.
	if (!userSetAcceptEncoding) {
		delete config["headers.Accept-Encoding"];
	}

	// A proxied launch is placed at its exit unless the caller turned geoip off,
	// placed it themselves or proxies through this machine: otherwise the
	// timezone and locale are this machine's, which a site compares with the
	// exit (#586, ci/tribal-rules.yml).
	if (
		geoip == null &&
		pyTruthy(proxy) &&
		!(proxy?.server ?? "").includes("localhost") &&
		!("geolocation:latitude" in config && "geolocation:longitude" in config)
	) {
		geoip = true;
	}

	// Set geolocation
	if (pyTruthy(geoip)) {
		// A position is a pair: filled from the exit, one coordinate alone names
		// a place that is neither the caller's nor the exit's (#793).
		const position = ["geolocation:latitude", "geolocation:longitude"];
		const given = position.filter((key) => key in config);
		if (given.length === 1) {
			const missing = position.find((key) => !(key in config));
			throw new InvalidPropertyType(
				`config sets ${given[0]} without ${missing}, and geoip runs. ` +
					`Set both, or drop ${given[0]}.`,
			);
		}
		let geoipIp: string;
		if (geoip === true) {
			// Find the user's IP address
			geoipIp = proxy
				? await utilsDeps.publicIp(ProxyHelper.asString(proxy))
				: await utilsDeps.publicIp();
		} else {
			geoipIp = geoip as string;
		}

		// Spoof WebRTC if not blocked
		if (!block_webrtc) {
			if (validIPv4(geoipIp)) {
				setInto(config, "webrtc:ipv4", geoipIp);
			} else if (validIPv6(geoipIp)) {
				setInto(config, "webrtc:ipv6", geoipIp);
			}
		}

		// The locale is one unit: a caller who set any of it gets none of geoip's, so the
		// territory draw is skipped, and a territory with no locale data fails nothing (#784).
		// A locale= is drawn once, after this: geoip adds no locale of its own to replace.
		const ownLocale =
			pyTruthy(locale) ||
			isDomainSet(
				config,
				"navigator.language",
				"headers.Accept-Language",
				"locale:",
			);
		let geolocation: Geolocation;
		try {
			geolocation = await utilsDeps.getGeolocation(
				geoipIp,
				geoip_db,
				localeSeed(config, salt),
				!ownLocale,
			);
		} catch (e) {
			if (!(e instanceof UnknownTerritory)) throw e;
			// Only an unset geoip skips the lookup for a position in config (#783).
			throw new UnknownTerritory(
				`${e.message} Pass locale, or leave geoip unset and set geolocation:latitude and ` +
					"geolocation:longitude in config, or pass geoip: false.",
			);
		}
		for (const [key, value] of Object.entries(geolocation.asConfig())) {
			// The caller's position replaces geoip's whole, accuracy included.
			if (given.length && key.startsWith("geolocation:")) continue;
			if (key === "timezone") {
				setInto(config, key, value);
			} else {
				config[key] = value;
			}
		}

		// Without a proxy, a site that has an IPv6 address sees this host's,
		// not the IPv4 address the identity was drawn from. Keep IPv6 only when
		// it places the host where the identity does; otherwise the browser
		// behaves as on an IPv4-only network.
		if (
			!proxy &&
			validIPv4(geoipIp) &&
			!(await keepsIPv6(geolocation, geoip_db, i_know_what_im_doing))
		) {
			config["network:ipv4Only"] = true;
		}
	}

	// A page that receives a position without a prompt must also see
	// permissions.query({name: 'geolocation'}) report "granted" (#769).
	if ("geolocation:latitude" in config && "geolocation:longitude" in config) {
		setInto(firefox_user_prefs, "permissions.default.geo", 1);
	} else if (
		// Raise a warning when a proxy is being used without spoofing
		// geolocation. This warning cannot be ignored with i_know_what_im_doing.
		pyTruthy(proxy) &&
		!(proxy?.server ?? "").includes("localhost") &&
		!isDomainSet(config, "geolocation")
	) {
		LeakWarning.warn("proxy_without_geoip");
	}

	// Set locale
	if (pyTruthy(locale)) {
		await handleLocales(
			locale as string | string[],
			config,
			localeSeed(config, salt),
		);
	}

	// Select the browser's UI locale to match the Intl locale. Always set: an
	// EMPTY value would follow the host OS locale.
	let requested: string;
	if (pyTruthy(config["locale:language"])) {
		requested = [
			config["locale:language"],
			config["locale:script"],
			config["locale:region"],
		]
			.filter((part) => pyTruthy(part))
			.join("-");
	} else {
		requested = "en-US";
	}
	setInto(firefox_user_prefs, "intl.locale.requested", requested);

	// Stock learns its home region from a network lookup this launch turns
	// off, and writes it here. Without it the search service offers the
	// region-less engine list and the DoH rollout never decides.
	if (pyTruthy(config["locale:region"])) {
		setInto(
			firefox_user_prefs,
			"browser.search.region",
			config["locale:region"],
		);
	}

	// Spoof the speech-synthesis voice list. This has to fail CLOSED: leaving
	// `voices` unset exposes every native voice on the box (#731). Drawn after
	// the locale is resolved: the Windows voice list is the display language's
	// pack.
	if (
		!userSetVoices ||
		(!("voices" in config) && !("voices:speechd" in config))
	) {
		// A preset's voices are its platform's, maybe not this OS's, and the
		// browser reads voices:speechd before voices.
		delete config.voices;
		delete config["voices:speechd"];
		const osNameV = OS_NAMES[targetOs] ?? "macos";
		let voiceLocale = config["navigator.language"];
		if (pyTruthy(config["locale:language"])) {
			voiceLocale = [config["locale:language"], config["locale:region"]]
				.filter((part) => pyTruthy(part))
				.join("-");
		}
		try {
			Object.assign(
				config,
				utilsDeps.drawVoiceConfig(
					osNameV,
					voiceLocale ?? null,
					utilsDeps.identitySeed(config, salt),
				),
			);
		} catch (e) {
			if (!isPyError(e, "OSError", "ValueError", "KeyError")) throw e;
			// An empty list still blocks the host's voices (see below), so a
			// generation failure degrades to "no voices" rather than "all of
			// the host's".
			FallbackWarning.warn(
				"Drawing the speech voices",
				"no speech voices",
				e,
				config["navigator.userAgent"],
			);
			config.voices = [];
		}
	}

	// Pin the block explicitly instead of relying on a non-empty list to imply
	// it. setInto leaves an explicit caller value alone.
	setInto(config, "voices:blockIfNotDefined", true);

	// humanize runs in the driver (_humanize_playwright.ts): checked here, and
	// nothing about it reaches the browser's config.
	normalize(humanize);

	// Enable the main world context creation
	if (main_world_eval) {
		setInto(config, "allowMainWorld", true);
	}

	// Allow addon open new tabs
	if (allow_addon_new_tab) {
		setInto(config, "allowAddonNewtab", true);
	}

	// Fresh profiles get a toggle's pref only when on. A persistent profile
	// may need the stock value written once to clear an earlier toggled value.
	if (block_images) {
		LeakWarning.warn("block_images", i_know_what_im_doing);
	}
	if (disable_coop) {
		LeakWarning.warn("disable_coop", i_know_what_im_doing);
	}
	const profileDir = (passthrough.user_data_dir ?? passthrough.userDataDir) as
		| string
		| undefined;
	for (const [on, pref, stock, toggled] of [
		[block_images, "permissions.default.image", 1, 2],
		[block_webrtc, "media.peerconnection.enabled", true, false],
		[
			disable_coop,
			"browser.tabs.remote.useCrossOriginOpenerPolicy",
			true,
			false,
		],
	] as [unknown, string, unknown, unknown][]) {
		setTogglePref(
			firefox_user_prefs,
			pref,
			Boolean(on),
			stock,
			toggled,
			profileDir,
		);
	}
	// A persistent context takes its context options here.
	if (passthrough.is_mobile || passthrough.isMobile) {
		LeakWarning.warn("is_mobile", i_know_what_im_doing);
	}

	// Drop values the source supplied that this identity cannot keep, before the
	// WebGL pool below defers to them. Here, not earlier, because the check
	// reads the core count and the screen, which the launch replaces above.
	warnKeptIncoherent(
		coherence.dropIncoherentSourceValues(config, targetOs, callerKeys),
	);

	const resolvedExecutable = executable_path
		? String(executable_path)
		: utilsDeps.launchPath();

	// block_webgl, or the caller's own pref: either turns WebGL off for the plan.
	const webglOff = Boolean(block_webgl) || webglPrefOff(firefox_user_prefs);
	// The names the caller or a preset gave. mergeInto keeps the config's over
	// webgl_config's device, so both must be the host's.
	const device: any[] = pyTruthy(webgl_config) ? (webgl_config as Gpu) : [];
	const claimed = [
		config["webGl:vendor"] ?? device[0],
		config["webGl:renderer"] ?? device[1],
	];
	const namedGpus = [device, claimed].filter(
		(pair) => pyTruthy(pair[0]) && pyTruthy(pair[1]),
	) as Gpu[];
	let probed = false;
	let read: Gpu | null = null;
	const card = `${automaticNode} ${resolvedExecutable}`;
	const plan = (planEnv: typeof env, automatic = false) =>
		planRendering(targetOs, canvas_noise, namedGpus, webglOff, async () => {
			probed = true;
			read = null;
			try {
				read = await utilsDeps.hostGpu(
					resolvedExecutable,
					headless,
					planEnv,
					firefox_user_prefs,
				);
			} catch (error) {
				if (!automatic) throw error;
				failedCards.add(card);
				FallbackWarning.warn(
					`Probing the host's GPU on ${automaticNode}`,
					"a launch that names no GPU",
					error,
				);
			}
			return read;
		});
	// A card nobody named never makes the claims worse than naming none does. It
	// is kept when the probe on it reads a GPU the identity can claim, or,
	// unprobed, when nothing claimed can contradict its pixels
	// (`headless-linux-draws-on-the-boot-card` in ci/tribal-rules.yml).
	let planned: [boolean, Gpu | null] | null = null;
	if (automaticNode !== null && !failedCards.has(card)) {
		planned = await plan({ ...env, [RENDER_NODE_ENV]: automaticNode }, true);
		const [covered, gpu] = planned;
		const kept = probed
			? rendersOnHardware(gpu) &&
				!coherence.cpuConflict(
					{ ...config, "webGl:renderer": gpu[1] },
					targetOs,
				)
			: covered || webglOff || !namedGpus.length;
		if (kept) env[RENDER_NODE_ENV] = automaticNode;
		else planned = null;
	}
	const [coverCanvas, host] = planned ?? (await plan(env));
	const drew = read as Gpu | null;
	if (env[RENDER_NODE_ENV] && drew && !rendersOnHardware(drew)) {
		LeakWarning.warn("headless_gpu_draws_in_software", undefined, {
			node: env[RENDER_NODE_ENV],
			renderer: drew[1],
		});
	}
	if (coverCanvas) {
		addCanvasPlaceholder(firefox_user_prefs);
		LeakWarning.warn("canvas_noise", i_know_what_im_doing);
	} else {
		// The fork's canvas noise (canvas-spoofing.patch), drawn per launch so two
		// launches on one host render different canvases. Only where the placeholder
		// does not cover the canvas: without a seed the patch is inert.
		setInto(config, "canvas:seed", random.randint(1, 4_294_967_295));
	}

	const gpuDrawn = !(
		pyTruthy(webgl_config) ||
		pyTruthy(config["webGl:renderer"]) ||
		host
	);
	if (webglOff) {
		firefox_user_prefs["webgl.disabled"] = true;
		if (block_webgl) {
			LeakWarning.warn("block_webgl", i_know_what_im_doing);
		}
	} else {
		let webglFp: Record<string, any>;
		const seed = () =>
			utilsDeps.identitySeed(config as Record<string, any>, salt);
		// A pair the caller named, or the preset's own GPU, keeps its name and
		// gets that device's recorded parameters. webglForGpu raises for a GPU
		// fpgen has never seen: the caller asked for something that does not exist.
		if (pyTruthy(webgl_config)) {
			const [vendor, renderer] = webgl_config as [string, string];
			webglFp = await utilsDeps.webglForGpu(targetOs, vendor, renderer, seed());
		} else if (
			pyTruthy(config["webGl:vendor"]) &&
			pyTruthy(config["webGl:renderer"])
		) {
			webglFp = await utilsDeps.webglForGpu(
				targetOs,
				config["webGl:vendor"],
				config["webGl:renderer"],
				seed(),
			);
		} else if (host) {
			// Claim the GPU the canvas really renders on.
			webglFp = await utilsDeps.webglForGpu(targetOs, ...host, seed());
		} else {
			// Synthetic path: keep the GPU coherent with the screen fpgen already
			// picked. Sampling the two independently yields pairs no real machine
			// ships -- a discrete desktop GPU behind a 1024x600 panel (#729).
			webglFp = await utilsDeps.sampleWebglForScreen(
				targetOs,
				config["screen.width"],
				config["screen.height"],
				seed(),
				config["navigator.hardwareConcurrency"],
				config,
			);
		}
		const enableWebgl2 = webglFp.webGl2Enabled;
		delete webglFp.webGl2Enabled;

		// Merge the WebGL fingerprint into the config
		mergeInto(config, webglFp);
		// Set the WebGL preferences
		mergeInto(firefox_user_prefs, {
			"webgl.enable-webgl2": enableWebgl2,
			"webgl.force-enabled": true,
		});
	}

	// The CPU follows the GPU, so it is drawn once the GPU is final. A CPU the
	// caller named that the GPU contradicts (a preset's, webgl_config's, the
	// host's) is no machine at all.
	if (cpu !== undefined && cpu !== null) {
		const conflict = coherence.cpuConflict(
			config,
			targetOs,
			coreCountNote(userSetNavigator, Boolean(pin_cpu_cores)),
		);
		if (conflict) throw new ValueError(`cpu=${pyRepr(cpu)}: ${conflict}`);
	}
	setCpuDefault(config, targetOs, salt);

	// Every identity passes the whole-identity checks, whatever built it. The
	// pools are sampled independently, so a machine that never existed can be
	// assembled from parts that are each fine on their own. See coherence.ts.
	const incoherent = coherence.apply(config, targetOs, callerKeys);
	warnKeptIncoherent(incoherent);
	warnOtherFirefox(config, callerKeys, executable_path);
	warnAppleSiliconOverHost(
		config,
		targetOs,
		callerKeys,
		gpuDrawn,
		utilsDeps.hostCpuCount(),
		i_know_what_im_doing,
	);
	if (incoherent.length && debug) {
		for (const violation of incoherent) {
			console.log(
				`Incoherent identity (${violation.rule}): ${violation.detail}`,
			);
		}
	}

	// The browser computes canvas, audio, Opus, wasm and NaNs as the claimed
	// CPU does (cpu-identity.patch). A build without the patch ignores the pref
	// and computes as the host does.
	const cpuPref = cpuIdentityPref(config);
	if (cpuPref && !("general.cpu_identity" in firefox_user_prefs)) {
		firefox_user_prefs["general.cpu_identity"] = cpuPref;
	}
	if (
		vpxRealtimeOnly(config, targetOs) &&
		!("media.libvpx.realtime_only" in firefox_user_prefs)
	) {
		firefox_user_prefs["media.libvpx.realtime_only"] = true;
	}

	// Render at the claimed display scale, so (resolution) and the CSS geometry
	// agree with devicePixelRatio as on the real machine (#933). That includes 1:
	// on a HiDPI host the host's own scale would otherwise reach (resolution).
	const dpr = Number(config["window.devicePixelRatio"]);
	if (dpr && !("layout.css.devPixelsPerPx" in firefox_user_prefs)) {
		firefox_user_prefs["layout.css.devPixelsPerPx"] = dprPref(dpr);
	}
	if (headless === false && !virtual_display && screenCons) {
		const fit = physicalScale(config, firefox_user_prefs);
		for (const [axis, cap] of [
			["Width", screenCons.maxWidth],
			["Height", screenCons.maxHeight],
		] as const) {
			const size = config[`window.outer${axis}`];
			if (
				axis === "Height" &&
				hostVisibleHeight &&
				(!cap || hostVisibleHeight < cap)
			) {
				if (size && size * fit > hostVisibleHeight) {
					throw new Error(
						`window.outerHeight ${size} at display scale ${fit} needs ${size * fit} pixels, ` +
							`but this monitor shows ${hostVisibleHeight} between the menu bar and the Dock. ` +
							"Pass a smaller screen and window, or run headless.",
					);
				}
			} else if (cap && size && size * fit > cap) {
				throw new Error(
					`window.outer${axis} ${size} at display scale ${fit} needs ${size * fit} pixels, ` +
						`but this monitor has ${cap}. Pass a smaller screen and window, or run headless.`,
				);
			}
		}
	}

	setWebgpu(
		firefox_user_prefs,
		targetOs,
		[config["webGl:vendor"], config["webGl:renderer"]],
		host,
	);

	// Cache previous pages, requests, etc (uses more memory)
	if (enable_cache) {
		mergeInto(firefox_user_prefs, CACHE_PREFS);
	}

	// Only the user agent this launch drew: a caller's, a preset's and a saved
	// fingerprint's stay theirs. After every seeded draw.
	if (
		!(usedPreset || passedFingerprint || callerKeys.has("navigator.userAgent"))
	) {
		const appVersion = config["navigator.appVersion"];
		presentUbuntuFirefox(config);
		if (callerKeys.has("navigator.appVersion")) {
			config["navigator.appVersion"] = appVersion;
		}
	}

	// Print the config if debug is enabled
	if (debug) {
		console.log("[DEBUG] Config:");
		console.log(inspect(config, { depth: null, sorted: true }));
	}

	// Validate the config
	warnIfExecutablePredatesPlaywright(executable_path);
	utilsDeps.validateConfig(config, executable_path);

	// A SOCKS5 proxy's credentials go to Juggler, not through Playwright, which
	// refuses them (socks5Auth).
	const [launchProxy, proxyAuth] = socks5Auth(proxy);

	// Prepare environment variables to pass to Camoufox
	const envVars: EnvVars = {
		...utilsDeps.getEnvVars(config, targetOs, executable_path),
		...getPrefEnvVars(firefox_user_prefs),
		...(proxyAuth ? proxyAuthEnv(proxyAuth) : {}),
		...env,
	};
	const hevcHost = utilsDeps.hostOsKey();
	if (ownsCodecs && hevcHost) hevcHosts.set(envVars, hevcHost);

	const result: Record<string, any> = {
		executablePath: resolvedExecutable,
		args,
		env: envVars,
		firefoxUserPrefs: firefox_user_prefs,
		headless,
		...passthrough,
	};
	// Only include proxy if it's set (Playwright validates this)
	// https://github.com/coryking/camoufox/commit/1336e8e509e8c12a896a09d9ee51f131f739f106
	// Thanks @coryking
	if (launchProxy != null) {
		result.proxy = launchProxy;
	}

	return result;
}
