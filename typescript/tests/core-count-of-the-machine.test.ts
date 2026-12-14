/**
 * A drawn identity claims a core count its machine has (#707, #710). Twin of
 * python/tests/test_core_count_of_the_machine.py.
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

const host = vi.hoisted(() => ({ cores: 22 }));
vi.mock("../src/cpu_affinity.js", async (original) => ({
	...(await original<typeof import("../src/cpu_affinity.js")>()),
	hostCoreCount: () => host.cores,
	supported: () => true,
}));

const coherence = await import("../src/coherence.js");
const { recordWarnings } = await import("../src/warnings.js");
const { MODEL } = await import("./fpgen-setup.js");

beforeEach(stubHost);
afterEach(() => {
	restoreDeps();
	vi.restoreAllMocks();
});

/** The config of one seeded launch on a host of `cores` that can pin, and the count it pins to. */
async function launch(
	cores: number,
	seed: number,
	options: Record<string, any>,
): Promise<[Record<string, any>, number | null]> {
	host.cores = cores;
	seedRandom(seed);
	const launched = await quietly(() =>
		utils.launchOptions({
			canvas_noise: true,
			headless: true,
			env: { HOME },
			i_know_what_im_doing: true,
			...options,
		}),
	);
	return [configOf(launched), utils.pinnedCoreCount(launched)];
}

const count = (config: Record<string, any>) =>
	config["navigator.hardwareConcurrency"];

describe.skipIf(!MODEL.ok)("a core count the machine has", () => {
	const mac = { os: "macos", cpu: { arch: "arm" } };

	it.each([
		[18, 16],
		[22, 20],
	])("an Apple Silicon Mac on a %i-core host claims %i", async (cores, claimed) => {
		const [config, pinnedTo] = await launch(cores, 0, mac);
		expect(config["webGl:renderer"]).toContain("Apple M");
		expect([count(config), pinnedTo]).toEqual([claimed, claimed]);
	});

	// The seed draws more than 22 cores, which was capped to 22 and then raised to 24.
	it("a pinned Apple Silicon Mac claims no more than the host has", async () => {
		const [config, pinnedTo] = await launch(22, 100, {
			...mac,
			pin_cpu_cores: true,
		});
		expect(config["webGl:renderer"]).toContain("Apple M");
		expect([count(config), pinnedTo]).toEqual([20, 20]);
	});

	// The seed draws more than 22 cores, which failed with "No recorded mac GPU fits".
	it("a pinned x86 Mac capped by a 22-core host claims 20", async () => {
		const [config, pinnedTo] = await launch(22, 404, {
			cpu: { arch: "x86" },
			pin_cpu_cores: true,
		});
		expect(config["navigator.userAgent"]).toContain("Macintosh");
		expect([count(config), pinnedTo]).toEqual([20, 20]);
		expect(
			coherence.gpuFitsMachine(
				config["webGl:renderer"],
				"mac",
				count(config),
				config["screen.width"],
				config["screen.height"],
			),
		).toBe(true);
	});

	it.each([
		10, 14, 18, 22, 28,
	])("a %i-core count leaves an ARM identity ARM", async (cores) => {
		const [config] = await launch(cores, 0, {
			os: "linux",
			cpu: { arch: "arm" },
		});
		expect(count(config)).toBe(cores);
		expect(config["cpu:arch"]).toBe("arm");
		expect(config).not.toHaveProperty("cpu:manufacturer");
	});

	const K = "navigator.hardwareConcurrency";

	/** One launch on an 8-core host: its count and CPU, and what coherence warned about. */
	async function launchAndWarnings(options: Record<string, any>) {
		host.cores = 8;
		seedRandom(0);
		const { result, error, warnings } = await recordWarnings(() =>
			utils.launchOptions({
				os: "linux",
				canvas_noise: true,
				headless: true,
				env: { HOME },
				i_know_what_im_doing: true,
				...options,
			}),
		);
		if (error) throw error;
		const config = configOf(result as NonNullable<typeof result>);
		return [
			[count(config), config["cpu:arch"], config["cpu:manufacturer"]],
			warnings
				.map((w) => w.message)
				.filter((m) => m.includes("config sets cpu:")),
		];
	}

	it.each([
		14, 22,
	])("a caller's %i-core count leaves an ARM identity ARM", async (cores) => {
		const arm = [[cores, "arm", undefined], []];
		expect(
			await launchAndWarnings({ cpu: { arch: "arm" }, config: { [K]: cores } }),
		).toEqual(arm);
		expect(
			await launchAndWarnings({ config: { [K]: cores, "cpu:arch": "arm" } }),
		).toEqual(arm);
	});

	it.each([
		14, 22,
	])("a caller's %i-core count judges an x86 CPU as before", async (cores) => {
		expect(
			await launchAndWarnings({ cpu: { arch: "x86" }, config: { [K]: cores } }),
		).toEqual([[cores, "x86", "intel"], []]);
		const [cpu, warned] = await launchAndWarnings({
			config: { [K]: cores, "cpu:manufacturer": "amd" },
		});
		expect(cpu).toEqual([cores, "x86", "amd"]);
		expect(warned).toEqual([
			expect.stringContaining("only an Intel CPU reports"),
		]);
		await expect(
			launchAndWarnings({
				cpu: { manufacturer: "amd" },
				config: { [K]: cores },
			}),
		).rejects.toThrow("only an Intel CPU reports");
	});
});
