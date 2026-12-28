/**
 * Port of python/tests/test_caller_screen_fit.py: a caller's screen or window in
 * `config` — the drawn values fit it, and no value the caller set changes (#881).
 */
import { afterEach, beforeAll, beforeEach, describe, expect, it } from "vitest";
import {
	BUNDLE_EXE,
	configOf,
	fingerprints,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

const deps = utils.utilsDeps;
const SCREEN = { "screen.width": 1280, "screen.height": 800 };
const OSES = { windows: "win", macos: "mac", linux: "lin" } as const;
type Os = keyof typeof OSES;

const DRAWN: Record<string, any> = {};
// The launcher's own draw, which installs the fpgen model first
beforeAll(async () => {
	for (const os of Object.keys(OSES) as Os[])
		DRAWN[os] = await deps.generateFingerprint({ os });
});

beforeEach(() => {
	stubHost();
	deps.visibleHeight = () => null;
});
afterEach(restoreDeps);

/** A machine larger than the caller's screen, its window on a second monitor. */
function drawn(os: Os): any {
	const fp: any = structuredClone(DRAWN[os]);
	Object.assign(fp.screen, {
		width: 2560,
		height: 1440,
		availWidth: 2560,
		availHeight: 1400,
	});
	Object.assign(fp.window, {
		outerWidth: 2576,
		outerHeight: 1416,
		screenX: -8,
		screenY: -1088,
	});
	return fp;
}

async function launched(
	os: Os,
	config: Record<string, number>,
	headless: boolean,
) {
	return configOf(
		await utils.launchOptions({
			fingerprint: drawn(os),
			config: { ...config },
			headless,
			i_know_what_im_doing: true,
			executable_path: BUNDLE_EXE,
		}),
	);
}

const CASES: [string, Record<string, number>][] = [
	["screen", {}],
	["avail", { "screen.availHeight": 700 }],
	["outer", { "window.outerWidth": 2000 }],
	["inner", { "window.innerWidth": 1200, "window.innerHeight": 600 }],
];

describe.each(Object.keys(OSES) as Os[])("a caller's screen on %s", (os) => {
	const taskbar = fingerprints.BASELINE_TASKBAR_HEIGHT[OSES[os]];

	it.each(
		CASES.flatMap(([n, c]) => [true, false].map((h) => [n, h, c] as const)),
	)("holds the drawn values (%s, headless=%s)", async (_name, headless, extra) => {
		const caller: Record<string, number> = { ...SCREEN, ...extra };
		const config = await launched(os, caller, headless);

		for (const [key, value] of Object.entries(caller))
			expect(config[key], key).toBe(value);
		const availHeight = caller["screen.availHeight"] ?? 800 - taskbar;
		expect(config["screen.availWidth"]).toBe(1280);
		expect(config["screen.availHeight"]).toBe(availHeight);
		const width = config["window.outerWidth"];
		const height = config["window.outerHeight"];
		expect(width).toBe(caller["window.outerWidth"] ?? 1280);
		expect(height).toBeLessThanOrEqual(availHeight);
		expect(config["window.screenX"]).toBeGreaterThanOrEqual(0);
		expect(config["window.screenX"]).toBeLessThanOrEqual(
			Math.max(0, 1280 - width),
		);
		expect(config["window.screenY"]).toBeGreaterThanOrEqual(0);
		expect(config["window.screenY"]).toBeLessThanOrEqual(800 - height);
	});

	it("puts a drawn position on the screen beside a caller's window", async () => {
		const config = await launched(
			os,
			{ "window.outerWidth": 1600, "window.outerHeight": 900 },
			true,
		);

		expect([config["window.outerWidth"], config["window.outerHeight"]]).toEqual(
			[1600, 900],
		);
		expect(config["screen.availHeight"]).toBe(1440 - taskbar);
		expect(config["window.screenX"]).toBeGreaterThanOrEqual(0);
		expect(config["window.screenX"]).toBeLessThanOrEqual(2560 - 1600);
		expect(config["window.screenY"]).toBeGreaterThanOrEqual(0);
		expect(config["window.screenY"]).toBeLessThanOrEqual(1440 - 900);
	});
});

it("keeps a window asked for beside a caller's screen", async () => {
	const config = configOf(
		await utils.launchOptions({
			os: "windows",
			config: { ...SCREEN },
			window: [1600, 900],
			headless: true,
			i_know_what_im_doing: true,
			executable_path: BUNDLE_EXE,
		}),
	);

	expect([config["window.outerWidth"], config["window.outerHeight"]]).toEqual([
		1600, 900,
	]);
});

it("still launches on a monitor smaller than the caller's screen", async () => {
	const fp = drawn("windows");
	Object.assign(fp.window, { outerWidth: 1000, outerHeight: 600 });
	deps.hasDisplay = () => true;
	deps.getScreenCons = () =>
		new fingerprints.Screen({ maxWidth: 1280, maxHeight: 720 });
	const config = configOf(
		await utils.launchOptions({
			fingerprint: fp,
			config: { "screen.width": 1920, "screen.height": 1080 },
			headless: false,
			i_know_what_im_doing: true,
			executable_path: BUNDLE_EXE,
			env: { DISPLAY: ":0" },
		}),
	);

	expect([config["screen.width"], config["screen.height"]]).toEqual([
		1920, 1080,
	]);
	expect([config["window.outerWidth"], config["window.outerHeight"]]).toEqual([
		1000, 600,
	]);
});

it.each(
	Object.keys(OSES) as Os[],
)("still launches on %s with a screen shorter than the taskbar", async (os) => {
	const config = await launched(
		os,
		{ "screen.width": 800, "screen.height": 40 },
		true,
	);

	expect(config["screen.availHeight"]).toBeGreaterThanOrEqual(1);
});
