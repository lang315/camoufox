/**
 * Every context of a launched browser is told what to answer for HEVC (#739).
 * Twin of python/tests/test_context_hevc.py.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { HOME, quietly, restoreDeps, stubHost, utils } from "./launch-host.js";

const { NewBrowser, NewContext } = await import("../src/sync_api.js");
const { MODEL } = await import("./fpgen-setup.js");

const HEVC_CALL = /setHevcSupport\("(\w+)"\)/g;
const CALLER_KEYS = { "mediaCapabilities:canPlayType": { hvc1: "maybe" } };
const DECODES = { supported: true, smooth: true, powerEfficient: true };
// Exactly what the launcher itself claims for a Windows identity on a Linux host.
const CALLER_KEYS_AS_THE_LAUNCHERS = {
	"mediaCapabilities:canPlayType": { hvc1: "probably", hev1: "probably" },
	"mediaCapabilities:decodingInfo": { hvc1: DECODES, hev1: DECODES },
};

/** A Playwright BrowserType whose browsers keep their contexts' init scripts. */
function fakePlaywright() {
	return {
		launch: async (options: Record<string, any>) => {
			const scripts: string[] = [];
			return {
				options,
				scripts,
				version: () => "156.0.1",
				newContext: async () => ({
					addInitScript: async (script: string) => {
						scripts.push(script);
					},
				}),
			};
		},
	} as any;
}

const host = (os: "lin" | "mac" | "win") => {
	utils.utilsDeps.hostOsKey = () => os;
};

async function launch(os: string, extra: Record<string, any> = {}) {
	const browser = (await quietly(() =>
		NewBrowser(fakePlaywright(), {
			os,
			headless: true,
			env: { HOME },
			i_know_what_im_doing: true,
			...extra,
		}),
	)) as any;
	// The CPU the launch drew would refuse some OSes, whatever HEVC says.
	browser._camoufoxCpuIdentity = undefined;
	return browser;
}

const sent = (browser: any) =>
	browser.scripts.map((script: string) =>
		[...script.matchAll(HEVC_CALL)].map((m) => m[1]),
	);

beforeEach(() => stubHost());
afterEach(() => restoreDeps());

describe.skipIf(!MODEL.ok)("a context's HEVC state", () => {
	it.each([
		["lin", "windows", "linux", "real"],
		["lin", "windows", "windows", "yes"],
		["lin", "windows", "macos", "yes"],
		["lin", "linux", "linux", "real"],
		["mac", "linux", "macos", "real"],
		["mac", "linux", "windows", "yes"],
		["mac", "windows", "linux", "no"],
		["win", "macos", "windows", "real"],
	] as const)("%s host, %s launch, %s context: %s", async (hostOs, launchOs, contextOs, want) => {
		host(hostOs);
		const browser = await launch(launchOs);
		await NewContext(browser, { os: contextOs });
		expect(sent(browser)).toEqual([[want]]);
	});

	it("a preset context states its preset's OS", async () => {
		host("mac");
		const browser = await launch("windows");
		await NewContext(browser, {
			preset: { navigator: { platform: "Linux x86_64" } },
		});
		expect(sent(browser)).toEqual([["no"]]);
	});

	it.each([
		["windows", CALLER_KEYS],
		["linux", CALLER_KEYS],
		["windows", CALLER_KEYS_AS_THE_LAUNCHERS],
	] as const)("a caller's codec keys are not overridden (%s launch)", async (launchOs, keys) => {
		host("lin");
		const browser = await launch(launchOs, { config: { ...keys } });
		await NewContext(browser, { os: launchOs });
		expect(sent(browser)).toEqual([[]]);
	});

	it("a preset context of no platform is sent nothing", async () => {
		host("mac");
		const browser = await launch("windows");
		await NewContext(browser, { preset: { navigator: {} } });
		expect(sent(browser)).toEqual([[]]);
	});

	it("copied launch options still tell their contexts", async () => {
		host("lin");
		const options = await quietly(() =>
			utils.launchOptions({
				os: "windows",
				headless: true,
				env: { HOME },
				i_know_what_im_doing: true,
			}),
		);
		const browser = (await NewBrowser(fakePlaywright(), {
			from_options: { ...options, slowMo: 1 },
		})) as any;
		browser._camoufoxCpuIdentity = undefined;
		await NewContext(browser, { os: "linux" });
		expect(sent(browser)).toEqual([["real"]]);
	});

	it("a browser launched without NewBrowser is sent nothing", async () => {
		host("lin");
		const options = await quietly(() =>
			utils.launchOptions({
				os: "windows",
				headless: true,
				env: { HOME },
				i_know_what_im_doing: true,
			}),
		);
		const browser = await fakePlaywright().launch(options);
		await NewContext(browser, { os: "linux" });
		expect(sent(browser)).toEqual([[]]);
	});
});
