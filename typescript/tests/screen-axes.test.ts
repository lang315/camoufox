/**
 * A Screen bound holds on both axes, and one nothing fits is dropped (#677).
 * Twin of python/tests/test_screen_bound.py.
 */
import { InvalidConstraints } from "fpgen-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
	configOf,
	fingerprints,
	HOME,
	quietly,
	restoreDeps,
	seedRandom,
	stubHost,
	utils,
} from "./launch-host.js";

const coherence = await import("../src/coherence.js");
const { MODEL } = await import("./fpgen-setup.js");

const SEEDS = Array.from({ length: 20 }, (_, i) => i);

beforeEach(() => stubHost());
afterEach(() => {
	restoreDeps();
	vi.restoreAllMocks();
});

function seededDraw(
	seed: number,
	options: Parameters<typeof fingerprints.generateFingerprint>[0],
) {
	seedRandom(seed);
	const drawn = fingerprints.generateFingerprint(options);
	vi.restoreAllMocks();
	return drawn;
}

async function launch(seed: number, options: Record<string, any>) {
	seedRandom(seed);
	const config = configOf(
		await quietly(() =>
			utils.launchOptions({
				env: { HOME },
				i_know_what_im_doing: true,
				...options,
			}),
		),
	);
	vi.restoreAllMocks();
	return config;
}

describe.skipIf(!MODEL.ok)("a screen bound", () => {
	it.each([
		[{ maxWidth: 1366, maxHeight: 1080 }],
		[{ minWidth: 1920, minHeight: 900 }],
	] as Record<string, number>[][])("holds on both axes: %j", (bound) => {
		for (const seed of SEEDS) {
			const { screen } = seededDraw(seed, {
				os: "windows",
				screen: new fingerprints.Screen(bound),
			});
			expect(screen.width).toBeGreaterThanOrEqual(bound.minWidth ?? 0);
			expect(screen.width).toBeLessThanOrEqual(bound.maxWidth ?? 1e9);
			expect(screen.height).toBeGreaterThanOrEqual(bound.minHeight ?? 0);
			expect(screen.height).toBeLessThanOrEqual(bound.maxHeight ?? 1e9);
		}
	});

	it.each([
		["macos", 1366, 768],
		["windows", 1024, 768],
		["linux", 1024, 768],
		[undefined, 1024, 768],
	])("is dropped whole when nothing of %s fits %ix%i", (os, width, height) => {
		const screen = new fingerprints.Screen({
			maxWidth: width,
			maxHeight: height,
		});
		for (const seed of SEEDS) {
			expect(seededDraw(seed, { os, screen })).toEqual(
				seededDraw(seed, { os }),
			);
		}
	});

	// A Windows screen fits this bound, so fpgen accepts it beside the two OSes
	// and then has nothing to sample for either.
	it.each([
		false,
		true,
	])("is dropped whole when none of several OSes fits (intelMac %s)", (intelMac) => {
		const screen = new fingerprints.Screen({ maxWidth: 1152, maxHeight: 864 });
		const os = ["macos", "linux"];
		for (const seed of SEEDS) {
			expect(seededDraw(seed, { os, screen, intelMac })).toEqual(
				seededDraw(seed, { os, intelMac }),
			);
		}
	});

	it("lets an error the bound did not cause reach the caller", () => {
		const screen = new fingerprints.Screen({ maxWidth: 1366, maxHeight: 768 });
		expect(() =>
			fingerprints.generateFingerprint({
				os: "macos",
				screen,
				navigator: { platform: "Win32" },
			}),
		).toThrow(InvalidConstraints);
	});

	it("is honoured by a headless launch", async () => {
		for (const seed of SEEDS) {
			const config = await launch(seed, {
				os: "windows",
				screen: { maxWidth: 1366, maxHeight: 1080 },
				headless: true,
			});
			expect(config["screen.width"]).toBeLessThanOrEqual(1366);
			expect(config["screen.height"]).toBeLessThanOrEqual(1080);
		}
	});

	it.each(
		[4, 10].flatMap((cores) =>
			[
				[1366, 768, undefined],
				[1366, 768, { arch: "x86" }],
				[1280, 720, undefined],
				[1280, 720, { arch: "x86" }],
			].map((c) => [cores, ...c] as const),
		),
	)("lets a %i-core headful Mac launch on %ix%i, cpu %j", async (cores, width, height, cpu) => {
		const { fixHardwareConcurrency } = utils.utilsDeps;
		utils.utilsDeps.fixHardwareConcurrency = (config, canPin) =>
			fixHardwareConcurrency(config, canPin, { cpuCount: cores as number });
		utils.utilsDeps.hasDisplay = () => true;
		utils.utilsDeps.getScreenCons = () =>
			new fingerprints.Screen({
				maxWidth: width as number,
				maxHeight: height as number,
			});
		utils.utilsDeps.visibleHeight = () => null;
		for (const seed of SEEDS) {
			const config = await launch(seed, {
				os: "macos",
				cpu,
				canvas_noise: true,
				headless: false,
			});
			expect(config["screen.width"]).toBeLessThanOrEqual(width);
			expect(config["screen.height"]).toBeLessThanOrEqual(height);
			expect(config["webGl:renderer"]).toBeTruthy();
			expect(coherence.validate(config, "mac")).toEqual([]);
		}
	});
});
