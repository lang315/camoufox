/**
 * headless: true on Linux draws on the host's GPU (#799): the launch names a
 * render node in CAMOU_HEADLESS_RENDER_NODE, and the identity's GPU probe runs
 * with it.
 *
 * Twin of python/tests/test_headless_gpu.py: the cards are read from fake /sys
 * and /dev trees.
 */
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { HOME, restoreDeps, stubHost, utils, warnings } from "./launch-host.js";

const { AmbiguousGpuSelection, GpuNotFound, GpuSoftwareFallback, NoGpuFound } =
	await import("../src/exceptions.js");
const { automaticRenderNode, namedRenderNode } = await import(
	"../src/gpudisplay.js"
);
const { hasCanvasPlaceholder } = await import("../src/host_rendering.js");
const { NewBrowser } = await import("../src/sync_api.js");
const deps = utils.utilsDeps;

const NODE = "CAMOU_HEADLESS_RENDER_NODE";
const X11 = { DISPLAY: ":0" };
/** PCI address, vendor, driver, render node, boot_vga (null where the kernel has no such file). */
type Card = [string, string, string, string, string | null];
const NVIDIA: Card = ["0000:01:00.0", "0x10de", "nvidia", "renderD129", "0"];
const AMD: Card = ["0000:6f:00.0", "0x1002", "amdgpu", "renderD128", "1"];
const COMPUTE: Card = ["0000:81:00.0", "0x10de", "nvidia", "renderD130", null];

type Gpu = [string, string];
/** What the probe reads: GPUs fpgen recorded on Linux, and one it never did. */
const RADEON: Gpu = ["AMD", "Radeon R9 200 Series, or similar"];
const INTEL: Gpu = ["Intel", "Intel(R) HD Graphics, or similar"];
const LLVMPIPE: Gpu = ["Mesa", "llvmpipe, or similar"];
const UNRECORDED: Gpu = ["Red Hat", "virgl"];

/** `closed`: this user cannot open the render nodes. `onCard` and `without` are
 * what the probe reads with a render node named and with none. */
interface Host {
	closed?: boolean;
	onCard?: Gpu | null | Error;
	without?: Gpu;
	headless?: boolean;
}

let root: string;

const shown = (env: Record<string, any>) =>
	Object.fromEntries(
		Object.entries(env).filter(([key]) => [NODE, "DISPLAY"].includes(key)),
	);

function plug(cards: Card[], closed: boolean): void {
	fs.mkdirSync(path.join(root, "dev/dri"), { recursive: true });
	for (const [pci, vendor, driver, node, boot] of cards) {
		const device = path.join(root, "sys/devices/pci0000:00", pci);
		fs.mkdirSync(device, { recursive: true });
		fs.writeFileSync(path.join(device, "vendor"), `${vendor}\n`);
		fs.writeFileSync(path.join(device, "device"), "0x1234\n");
		fs.writeFileSync(path.join(device, "uevent"), `DRIVER=${driver}\n`);
		if (boot !== null)
			fs.writeFileSync(path.join(device, "boot_vga"), `${boot}\n`);
		// A folder cannot be opened for writing, by root neither.
		if (closed) fs.mkdirSync(path.join(root, "dev/dri", node));
		else fs.writeFileSync(path.join(root, "dev/dri", node), "");
		const drm = path.join(root, "sys/class/drm", node);
		fs.mkdirSync(drm, { recursive: true });
		fs.symlinkSync(device, path.join(drm, "device"));
	}
}

/** The launch options, the environment of each GPU probe, and what was warned. */
async function host(
	cards: Card[],
	env: Record<string, string>,
	options: Record<string, any> = {},
	{
		closed = false,
		onCard = RADEON,
		without = LLVMPIPE,
		headless: mode = true,
	}: Host = {},
): Promise<[Record<string, any>, Record<string, any>[], string[]]> {
	plug(cards, closed);
	const probed: Record<string, any>[] = [];
	deps.hostGpu = async (_exe, _headless, probeEnv) => {
		probed.push(shown(probeEnv));
		const gpu = probeEnv[NODE] ? onCard : without;
		if (gpu instanceof Error) throw gpu;
		return gpu;
	};
	const {
		result,
		error,
		warnings: caught,
	} = await warnings.recordWarnings(async () => {
		const launchArgs: Record<string, any> = {
			env: { HOME, ...env },
			os: "linux",
			i_know_what_im_doing: true,
			...options,
		};
		const [, headless] = await utils.startVirtualDisplay(
			mode,
			false,
			launchArgs,
		);
		return utils.launchOptions({ ...launchArgs, headless });
	});
	if (error) throw error;
	return [
		result as Record<string, any>,
		probed,
		caught.map((w) => w.message).filter((m) => !m.startsWith("Setting ")),
	];
}

/** The environment the browser and the last GPU probe get, and what was warned. */
async function launch(
	...args: Parameters<typeof host>
): Promise<[Record<string, any>, string[]]> {
	const [launched, probed, caught] = await host(...args);
	expect(probed.at(-1)).toEqual(shown(launched.env));
	return [shown(launched.env), caught];
}

function claimed(launched: Record<string, any>): Gpu {
	const config = JSON.parse(
		Object.entries(launched.env)
			.filter(([key]) => /^CAMOU_CONFIG_\d+$/.test(key))
			.sort(([a], [b]) => Number(a.slice(13)) - Number(b.slice(13)))
			.map(([, chunk]) => chunk)
			.join(""),
	);
	return [config["webGl:vendor"], config["webGl:renderer"]];
}

describe.skipIf(process.platform === "win32")(
	"headless on a Linux host (a PCI address is no Windows file name)",
	() => {
		beforeEach(() => {
			root = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-headless-gpu-"));
			vi.stubEnv("CAMOUFOX_GPU", "");
			stubHost();
			deps.hostOsKey = () => "lin";
			deps.namedRenderNode = (gpu) => namedRenderNode(gpu, root);
			deps.automaticRenderNode = () => automaticRenderNode(root);
			utils.failedCards?.clear();
		});
		afterEach(() => {
			restoreDeps();
			vi.unstubAllEnvs();
			fs.rmSync(root, { recursive: true, force: true });
		});

		it.each<[string, Card[], Record<string, string>, Record<string, string>]>([
			["the only GPU", [AMD], {}, { [NODE]: "/dev/dri/renderD128" }],
			[
				"the only GPU, not the boot card",
				[COMPUTE],
				{},
				{ [NODE]: "/dev/dri/renderD130" },
			],
			[
				"the boot card of several",
				[NVIDIA, AMD, COMPUTE],
				{},
				{ [NODE]: "/dev/dri/renderD128" },
			],
			[
				"the boot card, with a display, which stays",
				[NVIDIA, AMD],
				X11,
				{ ...X11, [NODE]: "/dev/dri/renderD128" },
			],
			[
				"the caller's node",
				[NVIDIA, AMD],
				{ [NODE]: "/dev/dri/renderD129" },
				{ [NODE]: "/dev/dri/renderD129" },
			],
			["the caller's empty node", [AMD], { [NODE]: "" }, { [NODE]: "" }],
			["nothing without a GPU", [], {}, {}],
			["nothing without a GPU, on a display", [], X11, X11],
		])("names %s", async (_name, cards, env, expected) => {
			expect(await launch(cards, env)).toEqual([expected, []]);
		});

		it.each([
			{},
			X11,
		])("names none, with a warning, on several GPUs and no boot card (%o)", async (env) => {
			const [got, warned] = await launch([NVIDIA, COMPUTE], env);
			expect(got).toEqual(env);
			expect(warned).toHaveLength(1);
			expect(warned[0]).toMatch(
				/2 GPUs[\s\S]*display[\s\S]*CAMOUFOX_GPU[\s\S]*0000:01:00\.0 NVIDIA[\s\S]*0000:81:00\.0/,
			);
		});

		it.each([
			{},
			X11,
		])("does not choose a card this user cannot open (%o)", async (env) => {
			expect(await launch([AMD], env, {}, { closed: true })).toEqual([env, []]);
		});

		// The automatic choice never makes a launch worse than one that names no card.
		it.each<[string, Host, Record<string, any>]>([
			[
				"an ARM CPU beside an x86 GPU",
				{ onCard: INTEL },
				{ cpu: { arch: "arm" } },
			],
			[
				"an AMD CPU beside an Intel GPU",
				{ onCard: INTEL },
				{
					cpu: { manufacturer: "amd" },
					config: { "navigator.hardwareConcurrency": 8 },
				},
			],
			["a GPU fpgen never recorded", { onCard: UNRECORDED }, {}],
			[
				"one never recorded, canvas_noise: false",
				{ onCard: UNRECORDED },
				{ canvas_noise: false },
			],
			["a pinned llvmpipe", {}, { webgl_config: LLVMPIPE }],
			[
				"a node EGL has no device for",
				{ onCard: LLVMPIPE, without: RADEON },
				{},
			],
			["no WebGL on the card", { onCard: null }, {}],
		])("does not name a card that means %s", async (_name, gpus, options) => {
			const [launched, probed] = await host([AMD], X11, options, gpus);
			expect(probed).toEqual([{ ...X11, [NODE]: "/dev/dri/renderD128" }, X11]);
			expect(shown(launched.env)).toEqual(X11);
			expect(hasCanvasPlaceholder(launched.firefoxUserPrefs)).toBe(false);
			expect(claimed(launched)).toEqual(gpus.without ?? LLVMPIPE);
		});

		it("launches without the card when the probe fails on it", async () => {
			const [env, warned] = await launch(
				[AMD],
				X11,
				{},
				{ onCard: new Error("no answer") },
			);
			expect(env).toEqual(X11);
			expect(warned.join()).toContain("renderD128");
		});

		it.each([
			{},
			{ webgl_config: RADEON },
		])("does not probe a card again whose probe failed (%o)", async (options) => {
			const failure = { onCard: new Error("no answer") };
			const [, first, warned] = await host([AMD], X11, options, failure);
			const [launched, second, later] = await host([], X11, options, failure);
			expect(first).toEqual([{ ...X11, [NODE]: "/dev/dri/renderD128" }, X11]);
			expect(second).toEqual([X11]);
			expect(shown(launched.env)).toEqual(X11);
			const failed = warned.filter((m) => m.includes("Probing the host's GPU"));
			// Of the launch as it is, not of a canvas placeholder it may not have.
			expect(failed).toHaveLength(1);
			expect(failed[0]).toMatch(/names no GPU[\s\S]*no answer/);
			expect(later.join()).not.toContain("no answer");
		});

		it.each<[string, Record<string, any>]>([
			["gpu", {}],
			["CAMOUFOX_GPU", {}],
			[NODE, {}],
			[NODE, { webgl_config: RADEON }],
		])("warns when the card %s names draws in software (%o)", async (by, pinned) => {
			const node = "/dev/dri/renderD128";
			if (by === "CAMOUFOX_GPU") vi.stubEnv(by, "amd");
			const [env, warned] = await launch(
				[AMD],
				by === NODE ? { [NODE]: node } : {},
				{ ...(by === "gpu" && { gpu: "amd" }), ...pinned },
				{ onCard: LLVMPIPE },
			);
			expect(env).toEqual({ [NODE]: node });
			expect(
				warned.filter((m) => /renderD128.*llvmpipe/s.test(m)),
			).toHaveLength(1);
		});

		it("does not warn of software nobody named a card for", async () => {
			const software = { onCard: LLVMPIPE };
			expect((await launch([AMD], {}, {}, software))[1]).toEqual([]);
			expect((await launch([], { [NODE]: "" }, {}, software))[1]).toEqual([]);
		});

		it("claims the card's GPU, uncovered, after one probe", async () => {
			const [launched, probed] = await host([AMD], X11);
			expect(probed).toHaveLength(1);
			expect(hasCanvasPlaceholder(launched.firefoxUserPrefs)).toBe(false);
			expect(claimed(launched)).toEqual(RADEON);
		});

		it.each([
			{ webgl_config: LLVMPIPE },
			{ webgl_config: RADEON },
			{
				config: { "webGl:vendor": LLVMPIPE[0], "webGl:renderer": LLVMPIPE[1] },
			},
		])("does not give the card to a GPU named over an uncovered canvas (%o)", async (named) => {
			const options = { canvas_noise: false, ...named };
			const [launched, probed] = await host([AMD], X11, options);
			expect(probed).toEqual([]);
			expect(shown(launched.env)).toEqual(X11);
		});

		it.each([
			{ os: "windows" },
			{ os: "windows", canvas_noise: false },
			{ canvas_noise: true },
			{ block_webgl: true },
			{ canvas_noise: true, webgl_config: LLVMPIPE },
			{ canvas_noise: false, webgl_config: LLVMPIPE, block_webgl: true },
		])("keeps the card unprobed with %o", async (options) => {
			const [launched, probed] = await host([AMD], {}, options);
			expect(probed).toEqual([]);
			expect(shown(launched.env)).toEqual({ [NODE]: "/dev/dri/renderD128" });
		});

		it("keeps a named card whatever it costs the identity", async () => {
			vi.stubEnv("CAMOUFOX_GPU", "amd");
			const [launched, probed] = await host(
				[AMD],
				{},
				{},
				{ onCard: UNRECORDED },
			);
			expect(probed).toEqual([{ [NODE]: "/dev/dri/renderD128" }]);
			expect(shown(launched.env)).toEqual(probed[0]);
			expect(hasCanvasPlaceholder(launched.firefoxUserPrefs)).toBe(true);
		});

		it("takes the card from CAMOUFOX_GPU, and gpu over it", async () => {
			vi.stubEnv("CAMOUFOX_GPU", "01:00.0");
			expect(await launch([NVIDIA, AMD], {})).toEqual([
				{ [NODE]: "/dev/dri/renderD129" },
				[],
			]);
			expect((await launch([], {}, { gpu: "amd" }))[0]).toEqual({
				[NODE]: "/dev/dri/renderD128",
			});
		});

		it("keeps the caller's node over CAMOUFOX_GPU, and beside the same gpu", async () => {
			vi.stubEnv("CAMOUFOX_GPU", "amd");
			const env = { [NODE]: "/dev/dri/renderD129" };
			expect((await launch([NVIDIA, AMD], env))[0]).toEqual(env);
			expect((await launch([], env, { gpu: "nvidia" }))[0]).toEqual(env);
		});

		it.each([
			"",
			"/dev/dri/renderD128",
		])("refuses gpu against the caller's node '%s'", async (node) => {
			await expect(
				launch([NVIDIA, AMD], { [NODE]: node }, { gpu: "nvidia" }),
			).rejects.toThrow(
				new RegExp(`gpu='nvidia'.*renderD129.*${NODE}='${node}'`),
			);
		});

		it("fails the launch when this user cannot open the named card", async () => {
			const why = /cannot open \/dev\/dri\/renderD128/;
			const failed = launch([AMD], X11, { gpu: "amd" }, { closed: true });
			await expect(failed).rejects.toThrow(GpuSoftwareFallback);
			await expect(failed).rejects.toThrow(why);
			vi.stubEnv("CAMOUFOX_GPU", "amd");
			await expect(launch([], X11)).rejects.toThrow(why);
		});

		it.each<[string, Card[], string, new (...args: any[]) => Error]>([
			["is not there", [AMD], "nvidia", GpuNotFound],
			["is two cards", [NVIDIA, COMPUTE], "nvidia", AmbiguousGpuSelection],
			["is on a host with none", [], "0", NoGpuFound],
		])("fails the launch when the named card %s", async (_name, cards, gpu, error) => {
			await expect(launch(cards, {}, { gpu })).rejects.toThrow(error);
		});

		it("names no card for a headful launch", async () => {
			expect((await launch([AMD], X11, {}, { headless: false }))[0]).toEqual(
				X11,
			);
		});
	},
);

it.each([
	["mac", true, "gpu"],
	["win", true, "gpu"],
	["lin", false, "gpu"],
	["lin", "virtual", "gpu"],
	["lin", true, "require_gpu"],
] as const)("on %s with headless=%s refuses %s", async (host, headless, option) => {
	deps.hostOsKey = () => host;
	try {
		await expect(
			utils.startVirtualDisplay(headless, false, { [option]: "0" } as any),
		).rejects.toThrow(
			new RegExp(`^${option} applies to .*headless='virtual-gpu'`),
		);
	} finally {
		restoreDeps();
	}
});

it("refuses gpu with from_options", async () => {
	deps.hostOsKey = () => "lin";
	try {
		await expect(
			NewBrowser(null as any, {
				headless: true,
				gpu: "0",
				from_options: { executablePath: "/nonexistent" },
			}),
		).rejects.toThrow(/gpu .*from_options/);
	} finally {
		restoreDeps();
	}
});
