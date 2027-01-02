/**
 * A launch with no real display renders at devicePixelRatio 1, so the identity
 * it draws, and each of its contexts, claims a screen recorded at 1 (#887).
 * Twin of python/tests/test_unscaled_draw.py.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { attachLaunchWindow } from "../src/utils.js";
import {
	configOf,
	fingerprints,
	HOME,
	quietly,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

// Every macOS screen fpgen's model-2/2026 records for Firefox at a ratio of 1.
const MAC_AT_1 = [
	"2560x1440",
	"1920x1080",
	"3440x1440",
	"3840x2160",
	"1280x800",
];
const DRAWS = 12;

beforeEach(() => stubHost());
afterEach(restoreDeps);

// A small window, or a context claims the launch's screen because its own cannot hold it
const options = (extra: Record<string, any> = {}) =>
	quietly(() =>
		utils.launchOptions({
			env: { HOME },
			i_know_what_im_doing: true,
			os: "macos",
			headless: true,
			window: [1000, 700],
			...extra,
		}),
	);

const screenOf = (config: Record<string, any>) =>
	`${config["screen.width"]}x${config["screen.height"]}`;

const beyond = (screens: string[]) =>
	screens.filter((s) => !MAC_AT_1.includes(s));

async function launchScreens(extra: Record<string, any>) {
	const screens: string[] = [];
	for (let i = 0; i < DRAWS; i++)
		screens.push(screenOf(configOf(await options(extra))));
	return screens;
}

function contextScreens(fromOptions: Record<string, any>, virtual = false) {
	const browser: Record<string, any> = {};
	attachLaunchWindow(browser, fromOptions, virtual);
	return Array.from({ length: DRAWS }, () =>
		screenOf(
			fingerprints.generateContextFingerprint({
				os: "macos",
				launch_window: browser._camoufoxLaunchWindow,
			}).config,
		),
	);
}

describe("a launch with no real display", () => {
	it.each([
		{ headless: true },
		{ headless: false, virtual_display: ":99" },
	])("%o claims a screen recorded at 1", async (display) => {
		expect(beyond(await launchScreens(display))).toEqual([]);
	});

	it.each([
		false,
		true,
	])("has contexts that do too, virtual=%s", async (virtual) => {
		const from = await options({ headless: !virtual });
		expect(beyond(contextScreens(from, virtual))).toEqual([]);
	});

	it.each([
		{ firefox_user_prefs: { "layout.css.devPixelsPerPx": "2" } },
		{ config: { "window.devicePixelRatio": 2 } },
	])("draws as before when the caller set %o", async (ratio) => {
		expect(beyond(await launchScreens(ratio))).not.toEqual([]);
		expect(beyond(contextScreens(await options(ratio)))).not.toEqual([]);
	});
});

it("a screen bound comes before the ratio", async () => {
	// No Mac is recorded in it at 1, and several are at 2.
	const bound = {
		minWidth: 1400,
		maxWidth: 1600,
		minHeight: 850,
		maxHeight: 1000,
	};
	const config = configOf(await options({ screen: bound }));
	expect(config["screen.width"]).toBeGreaterThanOrEqual(1400);
	expect(config["screen.width"]).toBeLessThanOrEqual(1600);
});
