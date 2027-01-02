/**
 * An x86 launch on a host whose core count no Intel Mac has draws no Mac
 * (#697): the launcher claims the host's count, and no Intel Mac GPU sits
 * beside 22. Twin of python/tests/test_intel_mac_core_count.py.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
	configOf,
	HOME,
	quietly,
	restoreDeps,
	seedRandom,
	stubHost,
	utils,
} from "./launch-host.js";

const host = vi.hoisted(() => ({ cores: 22, pin: false }));
vi.mock("../src/cpu_affinity.js", async (original) => ({
	...(await original<typeof import("../src/cpu_affinity.js")>()),
	hostCoreCount: () => host.cores,
	supported: () => host.pin,
}));

const coherence = await import("../src/coherence.js");
const { getRandomPreset } = await import("../src/fingerprints.js");
const { MODEL } = await import("./fpgen-setup.js");

beforeEach(() => {
	stubHost();
	host.cores = 22;
	host.pin = false;
});
afterEach(() => {
	restoreDeps();
	vi.restoreAllMocks();
});

async function launch(
	os: string | string[] | undefined,
	seed: number,
	options: Record<string, any> = {},
) {
	seedRandom(seed);
	return configOf(
		await quietly(() =>
			utils.launchOptions({
				os,
				cpu: { arch: "x86" },
				canvas_noise: true,
				headless: true,
				env: { HOME },
				i_know_what_im_doing: true,
				...options,
			}),
		),
	);
}

const fitsAnIntelMac = (config: Record<string, any>) =>
	config["navigator.userAgent"].includes("Macintosh") &&
	coherence.gpuFitsMachine(
		config["webGl:renderer"],
		"mac",
		config["navigator.hardwareConcurrency"],
		config["screen.width"],
		config["screen.height"],
	);

describe.skipIf(!MODEL.ok)("an x86 launch on a 22-core host", () => {
	// Each seed draws a Mac on a 16-core host, in a scaled launch.
	it.each([
		[undefined, 2],
		[undefined, 5],
		[["macos", "linux"], 6],
		[["macos", "linux"], 7],
	])("draws no Mac for os %j (seed %i)", async (os, seed) => {
		const scaled = { "layout.css.devPixelsPerPx": "2" };
		host.cores = 16;
		const config = await launch(os, seed, { firefox_user_prefs: scaled });
		expect(config["navigator.userAgent"]).toContain("Macintosh");
		for (const cores of [22, 23]) {
			host.cores = cores;
			const config = await launch(os, seed, { firefox_user_prefs: scaled });
			expect(config["navigator.userAgent"]).not.toContain("Macintosh");
		}
	});

	// A preset object's OS is its own, so `os` draws no Mac here to refuse.
	it("does not judge a source that fixes the OS", async () => {
		const preset = await getRandomPreset("windows", "152");
		const config = await launch("macos", 0, { fingerprint_preset: preset });
		expect(config["navigator.userAgent"]).toContain("Windows");
	});

	it.each([
		["macos"],
		[["macos"]],
	])("names the host's core count for os %j", async (os) => {
		host.cores = 23;
		await expect(launch(os, 0)).rejects.toThrow(/22 logical cores.*this host/);
	});

	it("judges a count the caller set", async () => {
		const config = await launch("macos", 0, {
			config: { "navigator.hardwareConcurrency": 8 },
		});
		expect(config["navigator.hardwareConcurrency"]).toBe(8);
		expect(fitsAnIntelMac(config)).toBe(true);
		host.cores = 10;
		await expect(
			launch("macos", 0, {
				config: { "navigator.hardwareConcurrency": 22 },
			}),
		).rejects.toThrow(/22 logical cores.*You set/);
	});

	it("keeps the drawn count beside another navigator key", async () => {
		const config = await launch("macos", 0, {
			config: { "navigator.language": "en-US" },
		});
		expect(fitsAnIntelMac(config)).toBe(true);
	});

	it("still draws a Mac when the launch pins the cores", async () => {
		host.pin = true;
		const config = await launch("macos", 0, { pin_cpu_cores: true });
		expect(fitsAnIntelMac(config)).toBe(true);
	});
});
