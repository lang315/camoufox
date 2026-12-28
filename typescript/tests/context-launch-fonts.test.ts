/**
 * A context of its launch's own OS takes the launch's font list (#790): the
 * launch's list decides which families load, for every context. Twin of
 * python/tests/test_context_launch_fonts.py.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { loadDataFile } from "../src/paths.js";
import { HOME, quietly, restoreDeps, stubHost, utils } from "./launch-host.js";

const { NewBrowser, NewContext } = await import("../src/sync_api.js");
const { generateContextFingerprint } = await import("../src/fingerprints.js");
const { MODEL } = await import("./fpgen-setup.js");

const DRAWS = 8;
const PRESET = {
	navigator: { platform: "Win32", hardwareConcurrency: 8 },
	screen: { width: 1920, height: 1080 },
	webgl: {
		unmaskedVendor: "Google Inc. (Intel)",
		unmaskedRenderer:
			"ANGLE (Intel, Intel(R) HD Graphics Direct3D11 vs_5_0 ps_5_0), or similar",
	},
};

const LINUX_PRESET = {
	navigator: {
		platform: "Linux x86_64",
		userAgent:
			"Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0",
	},
	screen: { width: 1920, height: 1080 },
	webgl: {
		unmaskedVendor: "Intel",
		unmaskedRenderer: "Intel(R) HD Graphics, or similar",
	},
};

beforeEach(stubHost);
afterEach(restoreDeps);

/** A Playwright browser that keeps the init scripts of its contexts. */
function fakeBrowser() {
	const scripts: string[] = [];
	return {
		scripts,
		version: () => "159.0",
		newContext: async () => ({
			addInitScript: async (script: string) => {
				scripts.push(script);
			},
		}),
	} as any;
}

/** A launch with those options: its config and its browser, with no process. */
async function launched(options: Record<string, any>) {
	const fromOptions = (await quietly(() =>
		utils.launchOptions({
			canvas_noise: true,
			headless: true,
			env: { HOME },
			i_know_what_im_doing: true,
			...options,
		}),
	)) as Record<string, any>;
	const chunks = Object.keys(fromOptions.env)
		.filter((k) => /^CAMOU_CONFIG_\d+$/.test(k))
		.sort((a, b) => Number(a.slice(13)) - Number(b.slice(13)));
	const config = JSON.parse(chunks.map((k) => fromOptions.env[k]).join(""));
	// The computed CPU is not under test.
	delete fromOptions.firefoxUserPrefs["general.cpu_identity"];
	const browser: any = await NewBrowser(
		{ launch: async () => fakeBrowser() } as any,
		{ from_options: fromOptions },
	);
	return { browser, config };
}

/** The argument a page of the context hands `setter`. */
const sent = (script: string, setter = "setFontList") =>
	JSON.parse(
		new RegExp(`w\\.${setter}\\(("(?:[^"\\\\]|\\\\.)*")\\)`).exec(
			script,
		)?.[1] ?? "null",
	);

async function contexts(
	browser: any,
	options: Record<string, any>,
	{ setter = "setFontList", draws = DRAWS } = {},
): Promise<string[]> {
	for (let i = 0; i < draws; i++) await NewContext(browser, options);
	return [
		...new Set<string>(browser.scripts.map((s: string) => sent(s, setter))),
	];
}

describe.skipIf(!MODEL.ok)("a context's font list", () => {
	it.each([
		"windows",
		"linux",
		"macos",
	])("is the launch's in a %s context of a launch of that OS", async (os) => {
		const { browser, config } = await launched({ os });
		expect(await contexts(browser, { os })).toEqual([config.fonts.join(",")]);
	});

	it.each([
		["drawn", { os: "linux" }],
		["preset", { preset: LINUX_PRESET }],
	])("brings the voices of its Ubuntu release to a %s context", async (_, options) => {
		// A launch whose caller set `voices` has no grid of its own to hand on, and
		// the contexts' draws name the commoner release.
		const rare = loadDataFile<any>("font-lists.json").lin.find(
			(e: any) => e.release !== "ubuntu2404",
		);
		const { speechd } = loadDataFile<any>("voice-manifests.json").lin.releases[
			rare.release
		];
		const { browser } = await launched({
			os: "linux",
			config: {
				fonts: [...rare.fonts, "Mine"],
				voices: [
					{
						lang: "en",
						name: "A",
						voiceUri: "urn:a",
						isDefault: true,
						isLocalService: true,
					},
				],
			},
		});
		const [got, ...others] = await contexts(browser, options, {
			setter: "setSpeechVoices",
		});
		expect(others).toEqual([]);
		expect(JSON.parse(got)).toEqual({ speechd });
	});

	it("is the caller's own, given at launch", async () => {
		const { browser } = await launched({
			os: "windows",
			fonts: ["Arial", "Tahoma"],
			custom_fonts_only: true,
		});
		expect(await contexts(browser, { os: "windows" })).toEqual([
			"Arial,Tahoma",
		]);
	});

	it("is its own draw in a context of another OS", async () => {
		const { browser, config } = await launched({ os: "windows" });
		const seen = await contexts(browser, { os: "linux" }, { draws: 30 });
		expect(seen.length).toBeGreaterThan(1);
		expect(seen).not.toContain(config.fonts.join(","));
	});

	it("is the caller's override", () => {
		const fp = generateContextFingerprint({
			os: "windows",
			config_overrides: { fonts: ["Arial"] },
			launch_fonts: { "navigator.platform": "Win32", fonts: ["Tahoma"] },
		});
		expect(sent(fp.init_script)).toBe("Arial");
	});

	it("is the launch's in a context from a preset of that OS", async () => {
		const { browser, config } = await launched({ os: "windows" });
		expect(await contexts(browser, { preset: PRESET })).toEqual([
			config.fonts.join(","),
		]);
	});

	it("is its own draw in a context from a preset of another OS", async () => {
		const { browser } = await launched({ os: "linux" });
		const seen = await contexts(browser, { preset: PRESET }, { draws: 30 });
		expect(seen.length).toBeGreaterThan(1);
	});

	it("is its own draw on a browser camoufox did not launch", async () => {
		const seen = await contexts(
			fakeBrowser(),
			{ os: "windows" },
			{ draws: 30 },
		);
		expect(seen.length).toBeGreaterThan(1);
	});
});
