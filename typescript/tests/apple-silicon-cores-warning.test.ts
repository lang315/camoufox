/**
 * A launch warns when its Apple Silicon Mac claims more cores than the host has
 * (#711). Twin of python/tests/test_apple_silicon_cores_warning.py.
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
import {
	configOf,
	HOME,
	restoreDeps,
	SCRATCH,
	stubHost,
	utils,
} from "./launch-host.js";

const host = vi.hoisted(() => ({ cores: 4 }));
vi.mock("../src/cpu_affinity.js", async (original) => ({
	...(await original<typeof import("../src/cpu_affinity.js")>()),
	hostCoreCount: () => host.cores,
}));

const { recordWarnings } = await import("../src/warnings.js");
const { MODEL } = await import("./fpgen-setup.js");

const K = "navigator.hardwareConcurrency";
const ARM_MAC = { os: "macos", cpu: { arch: "arm" } };
const APPLE_GPU: [string, string] = ["Apple", "Apple M1, or similar"];
const HINT = "cpu={'arch': 'x86'}";

beforeEach(stubHost);
afterEach(restoreDeps);
afterAll(() => fs.rmSync(SCRATCH, { recursive: true, force: true }));

/** A launch on a host of `cores` usable cores: its config and its #711 warnings. */
async function launch(
	cores: number,
	options: Record<string, any>,
): Promise<[Record<string, any>, string[]]> {
	host.cores = cores;
	const { result, warnings, error } = await recordWarnings(() =>
		utils.launchOptions({
			canvas_noise: true,
			headless: true,
			env: { HOME },
			...options,
		}),
	);
	if (error) throw error;
	return [
		configOf(result as Record<string, any>),
		warnings.map((w) => w.message).filter((m) => m.includes("Apple Silicon")),
	];
}

describe.skipIf(!MODEL.ok)("more cores than the host has", () => {
	it.each([4, 7])("warns on a %i-core host", async (cores) => {
		const [config, warned] = await launch(cores, ARM_MAC);
		expect(config[K]).toBe(8);
		expect(warned).toHaveLength(1);
		expect(warned[0]).toContain("claims 8 cores");
		expect(warned[0]).toContain(`has ${cores} usable`);
		expect(warned[0]).toContain(HINT);
		expect(warned[0]).toContain("i_know_what_im_doing");
		// The launch it suggests works and claims no more than the host has.
		const [x86, none] = await launch(cores, {
			os: "macos",
			cpu: { arch: "x86" },
		});
		expect(x86[K]).toBeLessThanOrEqual(cores);
		expect(none).toEqual([]);
	});

	it.each([8, 16])("does not warn on a %i-core host", async (cores) => {
		expect((await launch(cores, ARM_MAC))[1]).toEqual([]);
	});

	// The launcher claims 4 at the least, so an Intel Mac would not fit either.
	it("gives no x86 hint below every count", async () => {
		const [, warned] = await launch(2, ARM_MAC);
		expect(warned).toHaveLength(1);
		expect(warned[0]).not.toContain(HINT);
	});

	it("gives no x86 hint beside an Apple GPU the caller named", async () => {
		const [, warned] = await launch(4, {
			...ARM_MAC,
			webgl_config: APPLE_GPU,
		});
		expect(warned).toHaveLength(1);
		expect(warned[0]).not.toContain(HINT);
	});

	it("gives no x86 hint beside a renderer the caller named alone", async () => {
		const named = { os: "macos", config: { "webGl:renderer": APPLE_GPU[1] } };
		const [, warned] = await launch(4, { ...named, cpu: { arch: "arm" } });
		expect(warned).toHaveLength(1);
		expect(warned[0]).not.toContain(HINT);
		await expect(launch(4, { ...named, cpu: { arch: "x86" } })).rejects.toThrow(
			"CPU x86 beside",
		);
	});

	it("gives no x86 hint on an Apple Silicon host", async () => {
		utils.utilsDeps.hostOsKey = () => "mac";
		utils.utilsDeps.hostGpu = async () => APPLE_GPU;
		const [config, warned] = await launch(4, {
			os: "macos",
			canvas_noise: undefined,
		});
		expect(config["webGl:renderer"]).toBe(APPLE_GPU[1]);
		expect(warned).toHaveLength(1);
		expect(warned[0]).not.toContain(HINT);
		// Which is why: the launch claims the host's GPU, and no x86 CPU sits beside it.
		await expect(
			launch(4, { os: "macos", cpu: { arch: "x86" }, canvas_noise: undefined }),
		).rejects.toThrow("CPU x86 beside");
	});

	it.each([
		// The caller's own count has its own warning.
		["a caller's count", { config: { [K]: 8 }, ...ARM_MAC }],
		["i_know_what_im_doing", { i_know_what_im_doing: true, ...ARM_MAC }],
		["an Intel Mac", { os: "macos", cpu: { arch: "x86" } }],
		["ARM Linux", { os: "linux", cpu: { arch: "arm" } }],
	])("does not warn for %s", async (_, options) => {
		expect((await launch(4, options))[1]).toEqual([]);
	});
});
