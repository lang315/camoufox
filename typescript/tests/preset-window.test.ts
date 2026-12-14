/**
 * Port of python/tests/test_preset_window.py: a preset records no window size,
 * so launchOptions() fills window.outer* from the available screen (#671).
 */
import { afterAll, afterEach, beforeEach, describe, expect, it } from "vitest";
import {
	BUNDLE_EXE,
	configOf,
	fingerprints,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

const deps = utils.utilsDeps;
const windows = fingerprints.loadPresets("152")!.presets.windows;
// 1366x768 at devicePixelRatio 1, so headed and headless claim the same screen
const SMALL = windows[4];

afterAll(() => restoreDeps());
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
	) => {
		if (display) {
			deps.hasDisplay = () => true;
			deps.getScreenCons = () => new fingerprints.Screen(display);
		}
		const config = configOf(
			await utils.launchOptions({
				fingerprint_preset: SMALL,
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
