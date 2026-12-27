/**
 * A context of its launch's own OS takes the launch's font list (#790): the
 * launch's list decides which families load, for every context. Twin of
 * python/tests/test_context_launch_fonts.py.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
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
async function launched(
	options: Record<string, any>,
	extra: Record<string, any> = {},
) {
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
	const config = {
		...JSON.parse(chunks.map((k) => fromOptions.env[k]).join("")),
		...extra,
	};
	for (const k of chunks) delete fromOptions.env[k];
	fromOptions.env.CAMOU_CONFIG_1 = JSON.stringify(config);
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

	it("brings the launch's Linux voices", async () => {
		const speechd = {
			languages: [["Of the launch", "en"]],
			variants: ["none"],
		};
		const { browser } = await launched(
			{ os: "linux" },
			{ "voices:speechd": speechd },
		);
		expect(
			await contexts(browser, { os: "linux" }, { setter: "setSpeechVoices" }),
		).toEqual([JSON.stringify({ speechd })]);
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
