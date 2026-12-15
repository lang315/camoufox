/**
 * A context claims the core count its browser's launch reports (#717). Every
 * context runs on the same cores, and a page measures them. Twin of
 * python/tests/test_context_core_count.py.
 */
import * as fs from "node:fs";
import {
	afterAll,
	afterEach,
	beforeEach,
	describe,
	expect,
	it,
	vi,
} from "vitest";
import { fitCoreCount } from "../src/coherence.js";
import {
	HOME,
	quietly,
	restoreDeps,
	SCRATCH,
	stubHost,
	utils,
} from "./launch-host.js";

const host = vi.hoisted(() => ({ cores: 12 }));
vi.mock("../src/cpu_affinity.js", async (original) => ({
	...(await original<typeof import("../src/cpu_affinity.js")>()),
	hostCoreCount: () => host.cores,
	supported: () => false,
}));

const { NewBrowser, NewContext } = await import("../src/sync_api.js");
const { generateContextFingerprint } = await import("../src/fingerprints.js");
const { MODEL } = await import("./fpgen-setup.js");

const ARM = 3;
const INTEL = 1; // general.cpu_identity: utils.cpuIdentityPref
const K = "navigator.hardwareConcurrency";
const DRAWS = 20;
const APPLE_PRESET = {
	navigator: { platform: "MacIntel", hardwareConcurrency: 24 },
	screen: { width: 1920, height: 1080 },
	webgl: {
		unmaskedVendor: "Apple",
		unmaskedRenderer: "Apple M1, or similar",
	},
};
const INTEL_MAC_PRESET = {
	...APPLE_PRESET,
	webgl: {
		unmaskedVendor: "Intel Inc.",
		unmaskedRenderer: "Intel(R) HD Graphics 400, or similar",
	},
};
const AMD_APU_PRESET = {
	navigator: { platform: "Win32", hardwareConcurrency: 8 },
	screen: { width: 1920, height: 1080 },
	webgl: {
		unmaskedVendor: "Google Inc. (AMD)",
		unmaskedRenderer:
			"ANGLE (AMD, Radeon HD 3200 Graphics Direct3D11 vs_5_0 ps_5_0), or similar",
	},
};

beforeEach(stubHost);
afterEach(restoreDeps);
afterAll(() => fs.rmSync(SCRATCH, { recursive: true, force: true }));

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

/** The launch options of a launch on a host of `cores` cores. */
async function launchOn(cores: number, options: Record<string, any>) {
	host.cores = cores;
	return quietly(() =>
		utils.launchOptions({
			canvas_noise: true,
			headless: true,
			env: { HOME },
			i_know_what_im_doing: true,
			...options,
		}),
	) as Promise<Record<string, any>>;
}

/** The browser NewBrowser makes of those options, with no process behind it. */
async function browserOf(
	fromOptions: Record<string, any>,
	cpuIdentity?: number,
): Promise<any> {
	if (cpuIdentity)
		fromOptions.firefoxUserPrefs["general.cpu_identity"] = cpuIdentity;
	return NewBrowser({ launch: async () => fakeBrowser() } as any, {
		from_options: fromOptions,
	});
}

/** The count a page of the context gets. */
const claimed = (script: string) =>
	Number(/setNavigatorHardwareConcurrency\((\d+)\)/.exec(script)?.[1]);

async function counts(
	browser: any,
	options: Record<string, any> = {},
	draws = DRAWS,
): Promise<number[]> {
	for (let i = 0; i < draws; i++) await NewContext(browser, options);
	return [...new Set<number>(browser.scripts.map(claimed))];
}

describe.skipIf(!MODEL.ok)("a context's core count", () => {
	it.each([
		"windows",
		"linux",
		"macos",
	])("every %s context claims the launch's", async (os) => {
		const browser = await browserOf(await launchOn(12, { os }));
		expect(await counts(browser, { os })).toEqual([12]);
	});

	it("a count the caller set is the launch's", async () => {
		const browser = await browserOf(
			await launchOn(16, { os: "windows", config: { [K]: 6 } }),
		);
		expect(await counts(browser, { os: "windows" })).toEqual([6]);
	});

	// The launch is Linux, whose count is the host's own.
	it.each([
		[22, ARM, 20],
		[22, INTEL, 20],
		[4, ARM, 8],
		[4, INTEL, 4],
	])("on a %i-core host, a macOS context of cpu_identity %i claims %i", async (cores, cpuIdentity, claim) => {
		const browser = await browserOf(
			await launchOn(cores, { os: "linux" }),
			cpuIdentity,
		);
		expect(await counts(browser, { os: "macos" })).toEqual([claim]);
	});

	it.each([
		["Apple", APPLE_PRESET, ARM, 12, 12],
		["Apple", APPLE_PRESET, ARM, 22, 20],
		["Apple", APPLE_PRESET, ARM, 6, 8],
		["Intel Mac", INTEL_MAC_PRESET, INTEL, 22, 16],
		// An AMD iGPU beside a count only Intel reports: the next count machines ship with.
		["AMD APU", AMD_APU_PRESET, INTEL, 18, 16],
		["AMD APU", AMD_APU_PRESET, INTEL, 22, 20],
	])("an %s preset's count is replaced (%#)", async (_, preset, cpuIdentity, cores, claim) => {
		const browser = await browserOf(
			await launchOn(cores, { os: "linux" }),
			cpuIdentity,
		);
		expect(await counts(browser, { preset }, 1)).toEqual([claim]);
	});

	it.each([
		null,
		APPLE_PRESET,
	])("the caller's override is kept (%#)", (preset) => {
		const fp = generateContextFingerprint({
			preset,
			os: "macos",
			config_overrides: { [K]: 14 },
			launch_cores: 8,
		});
		expect([claimed(fp.init_script), fp.config[K]]).toEqual([14, 14]);
	});

	it("a browser camoufox did not launch keeps the drawn count", async () => {
		expect(
			(await counts(fakeBrowser(), { os: "windows" }, 60)).length,
		).toBeGreaterThan(1);
	});
});

// ci/tests/test_goapi_core_count_vectors.py generates the rows from pythonlib.
it("fits every count as pythonlib does", () => {
	const rows: [number, string, string, string, number][] = JSON.parse(
		fs.readFileSync(
			new URL(
				"../../goapi/testdata/fit-core-count-vectors.json",
				import.meta.url,
			),
			"utf8",
		),
	);
	expect(rows.length).toBeGreaterThan(0);
	const got = rows.map(([cores, os, renderer, arch]) => [
		cores,
		os,
		renderer,
		arch,
		fitCoreCount(cores, os, renderer || undefined, arch || undefined),
	]);
	expect(got).toEqual(rows);
});
