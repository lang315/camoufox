/**
 * Port of python/tests/test_preset_window.py: a preset records no window size,
 * so launchOptions() fills window.outer* from the available screen (#671).
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
	BUNDLE_EXE,
	configOf,
	fingerprints,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

// After launch-host.js has moved the cache: the tests that draw an identity
// themselves must not depend on an earlier one having installed the model.
await import("./fpgen-setup.js");

const deps = utils.utilsDeps;
const windows = fingerprints.loadPresets("152")!.presets.windows;
// 1366x768 at devicePixelRatio 1, so headed and headless claim the same screen
const SMALL = windows[4];
// 1280x720 at 1.5, a size no device reports at ratio 1
const SCALED = windows[7];

afterEach(() => restoreDeps());

describe("a preset's window (#671)", () => {
	beforeEach(() => {
		stubHost();
		deps.osName = () => "lin";
		deps.visibleHeight = () => null;
	});

	const outer = async (
		extra: Record<string, any> = {},
		display?: { maxWidth: number; maxHeight: number },
		preset = SMALL,
	) => {
		if (display) {
			deps.hasDisplay = () => true;
			deps.getScreenCons = () => new fingerprints.Screen(display);
		}
		const config = configOf(
			await utils.launchOptions({
				fingerprint_preset: preset,
				headless: true,
				i_know_what_im_doing: true,
				executable_path: BUNDLE_EXE,
				env: { DISPLAY: ":0" },
				...extra,
			}),
		);
		return [config["window.outerWidth"], config["window.outerHeight"]];
	};

	it.each([true, false])("is the available screen (headless=%s)", async (h) => {
		// 1366x768 less the Windows taskbar, not the browser's 1280x1040
		expect(await outer({ headless: h })).toEqual([1366, 720]);
	});

	it("stays inside a small display", async () => {
		const display = { maxWidth: 1280, maxHeight: 720 };
		expect(await outer({ headless: false }, display)).toEqual([1280, 672]);
	});

	it("fits a caller's page scale", async () => {
		const got = await outer(
			{
				headless: false,
				firefox_user_prefs: { "layout.css.devPixelsPerPx": "2" },
			},
			{ maxWidth: 1920, maxHeight: 1080 },
		);
		expect(got).toEqual([960, 492]);
	});

	it("claims a ratio-1 screen headless for a scaled preset, Python's choice (#708)", async () => {
		// The host's core count would otherwise move the seed
		deps.fixHardwareConcurrency = () => undefined;
		const config = configOf(
			await utils.launchOptions({
				fingerprint_preset: SCALED,
				headless: true,
				i_know_what_im_doing: true,
				executable_path: BUNDLE_EXE,
			}),
		);
		// What python/ draws for this preset
		expect([config["screen.width"], config["screen.height"]]).toEqual([
			1920, 1080,
		]);
		expect([config["window.outerWidth"], config["window.outerHeight"]]).toEqual(
			[1920, 1032],
		);
	});

	it.each([
		["headed", { headless: false }],
		["with a screen bound", { screen: { maxWidth: 1920, maxHeight: 1080 } }],
	])("keeps a scaled preset's recorded screen %s (#708)", async (_, extra) => {
		deps.hasDisplay = () => true;
		deps.getScreenCons = () =>
			new fingerprints.Screen({ maxWidth: 1920, maxHeight: 1080 });
		const config = configOf(
			await utils.launchOptions({
				fingerprint_preset: SCALED,
				headless: true,
				i_know_what_im_doing: true,
				executable_path: BUNDLE_EXE,
				env: { DISPLAY: ":0" },
				...extra,
			}),
		);
		expect([config["screen.width"], config["screen.height"]]).toEqual([
			1280, 720,
		]);
	});

	// String(ratio) keeps every digit here, so these are a pixel above Python's
	// where its six-digit pref rounds up.
	it.each([
		[1.0909090909090908, [1760, 990]],
		[5 / 3, [1152, 648]],
		[8 / 3, [720, 405]],
	])("fits a caller's ratio %s", async (ratio, want) => {
		const got = await outer(
			{ headless: false, config: { "window.devicePixelRatio": ratio } },
			{ maxWidth: 1920, maxHeight: 1080 },
			windows[0],
		);
		expect(got).toEqual(want);
	});

	// A hand-written preset can carry part of a screen
	it.each([
		[{ width: 1600 }, true, [1600, undefined]],
		[{ width: 1600 }, false, [1600, undefined]],
		[{ availWidth: 1920, availHeight: 1040 }, true, [1920, 1040]],
		[{ availWidth: 1920, availHeight: 1040 }, false, [1920, 1032]],
	])("fills a partial screen %j (headless=%s)", async (part, headless, want) => {
		const got = await outer(
			{ headless },
			{ maxWidth: 1920, maxHeight: 1080 },
			{ ...windows[0], screen: part },
		);
		expect(got).toEqual(want);
	});

	it("survives the float product", async () => {
		const got = await outer(
			{
				headless: false,
				firefox_user_prefs: { "layout.css.devPixelsPerPx": "1.1" },
			},
			{ maxWidth: 1430, maxHeight: 1080 },
			windows[0],
		);
		expect(got[0]).toBe(1299);
	});

	const launched = async (
		extra: Record<string, any>,
		display = { maxWidth: 1920, maxHeight: 1080 },
	) => {
		deps.hasDisplay = () => true;
		deps.getScreenCons = () => new fingerprints.Screen(display);
		return configOf(
			await utils.launchOptions({
				headless: false,
				i_know_what_im_doing: true,
				executable_path: BUNDLE_EXE,
				env: { DISPLAY: ":0" },
				...extra,
			}),
		);
	};
	const pref = (value: string) => ({
		firefox_user_prefs: { "layout.css.devPixelsPerPx": value },
	});
	const screen = (c: Record<string, any>) => [
		c["screen.width"],
		c["screen.height"],
	];

	it("leaves a preset's screen alone at a caller's page scale", async () => {
		const got = await launched({ fingerprint_preset: SMALL, ...pref("2") });
		expect(screen(got)).toEqual([1366, 768]);
	});

	it("leaves a drawn screen alone at a caller's page scale", async () => {
		const drawn: any = fingerprints.generateFingerprint({ os: "windows" });
		// A window the 1100x700 CSS monitor holds, on a screen it does not. The
		// ratio is pinned: a drawn browser zoom moves to the pref's scale.
		Object.assign(drawn.window, {
			outerWidth: 1000,
			outerHeight: 600,
			devicePixelRatio: 1,
		});
		Object.assign(drawn.screen, {
			width: 1920,
			height: 1080,
			availWidth: 1920,
			availHeight: 1032,
		});
		const run = (extra: Record<string, any>) =>
			launched(
				{ fingerprint: structuredClone(drawn), ...extra },
				{ maxWidth: 2200, maxHeight: 1400 },
			);
		const plain = await run({});
		expect(screen(plain)).toEqual([1920, 1080]);
		expect(screen(await run(pref("2")))).toEqual([1920, 1080]);
	});

	it.each([
		true,
		false,
	])("launches with a non-numeric page scale (headless=%s)", async (h) => {
		const got = await launched({
			fingerprint_preset: SMALL,
			headless: h,
			...pref("abc"),
		});
		expect(got["window.outerHeight"]).toBe(720);
	});

	// 960x540 CSS pixels; a window holds its viewport plus 86px of chrome
	it.each([
		[800, 500, [960, undefined]],
		[1000, 400, [undefined, 540]],
		[960, 454, [960, 540]],
		[961, 455, [undefined, undefined]],
	])("leaves unset an axis that cannot hold a pinned %ix%i viewport", async (width, height, want) => {
		const got = await launched({
			fingerprint_preset: SMALL,
			config: { "window.innerWidth": width, "window.innerHeight": height },
			...pref("2"),
		});
		expect([got["window.outerWidth"], got["window.outerHeight"]]).toEqual(want);
	});

	it("fills a fingerprint= with no outer size", async () => {
		const fp: any = structuredClone(
			fingerprints.generateFingerprint({ os: "windows" }),
		);
		delete fp.window.outerWidth;
		delete fp.window.outerHeight;
		fp.window.screenX = 40;
		const got = await launched({ fingerprint: fp, headless: true });
		expect([got["window.outerWidth"], got["window.outerHeight"]]).toEqual([
			got["screen.availWidth"],
			got["screen.availHeight"],
		]);
		expect(got["window.screenX"]).toBe(0);
	});

	it.each([
		[{ "window.outerWidth": 1000, "window.outerHeight": 600 }, [1000, 600]],
		[{ "window.outerWidth": 1000 }, [1000, 720]],
		[{ "screen.width": 800 }, [800, 720]],
		[{ "screen.height": 600 }, [1366, 552]],
		[{ "screen.availWidth": 900 }, [900, 720]],
		[{ "window.screenX": 40 }, [1366, 720]],
	])("fills only what a caller's %j leaves open", async (config, want) => {
		expect(await outer({ config })).toEqual(want);
	});

	const small = { maxWidth: 1280, maxHeight: 720 };

	it.each([
		["window.screenX", 40, [1280, 720]],
		["window.innerWidth", 800, [1280, 720]],
		["window.outerHeight", 600, [1280, 600]],
	])("fills beside a caller's %s inside the monitor", async (k, v, want) => {
		const got = await outer({ headless: false, config: { [k]: v } }, small);
		expect(got).toEqual(want);
	});

	it("fills a height inside the visible frame", async () => {
		deps.visibleHeight = () => 640;
		const got = await outer(
			{ headless: false, config: { "window.screenX": 0 } },
			{ maxWidth: 1920, maxHeight: 1080 },
		);
		expect(got).toEqual([1366, 640]);
	});

	it("still refuses a pinned size that does not fit", async () => {
		await expect(
			outer({ headless: false, config: { "window.outerHeight": 900 } }, small),
		).rejects.toThrow(
			"window.outerHeight 900 at display scale 1 needs 900 pixels",
		);
	});

	it.each([
		{ headless: true },
		{ headless: false, virtual_display: ":99" },
	])("does not bound a window nobody sees (%j)", async (off) => {
		const got = await outer(
			{ ...off, config: { "window.screenX": 0 } },
			{ maxWidth: 800, maxHeight: 600 },
		);
		expect(got).toEqual([1366, 720]);
	});
});
