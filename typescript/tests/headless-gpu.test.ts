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

const { AmbiguousGpuSelection, GpuNotFound, NoGpuFound } = await import(
	"../src/exceptions.js"
);
const { enumerateGpus, headlessRenderNode, selectGpu } = await import(
	"../src/gpudisplay.js"
);
const deps = utils.utilsDeps;

const NODE = "CAMOU_HEADLESS_RENDER_NODE";
const X11 = { DISPLAY: ":0" };
/** PCI address, vendor, driver, render node, boot_vga (null where the kernel has no such file). */
type Card = [string, string, string, string, string | null];
const NVIDIA: Card = ["0000:01:00.0", "0x10de", "nvidia", "renderD129", "0"];
const AMD: Card = ["0000:6f:00.0", "0x1002", "amdgpu", "renderD128", "1"];
const COMPUTE: Card = ["0000:81:00.0", "0x10de", "nvidia", "renderD130", null];

let root: string;

function plug(cards: Card[]): void {
	fs.mkdirSync(path.join(root, "dev/dri"), { recursive: true });
	for (const [pci, vendor, driver, node, boot] of cards) {
		const device = path.join(root, "sys/devices/pci0000:00", pci);
		fs.mkdirSync(device, { recursive: true });
		fs.writeFileSync(path.join(device, "vendor"), `${vendor}\n`);
		fs.writeFileSync(path.join(device, "device"), "0x1234\n");
		fs.writeFileSync(path.join(device, "uevent"), `DRIVER=${driver}\n`);
		if (boot !== null)
			fs.writeFileSync(path.join(device, "boot_vga"), `${boot}\n`);
		fs.writeFileSync(path.join(root, "dev/dri", node), "");
		const drm = path.join(root, "sys/class/drm", node);
		fs.mkdirSync(drm, { recursive: true });
		fs.symlinkSync(device, path.join(drm, "device"));
	}
}

/** The environment the browser and the GPU probe get, and what was warned. */
async function launch(
	cards: Card[],
	env: Record<string, string>,
	options: Record<string, any> = {},
	headlessMode = true,
): Promise<[Record<string, any>, string[]]> {
	plug(cards);
	const probed: Record<string, any>[] = [];
	deps.hostGpu = async (_exe, _headless, probeEnv) => {
		probed.push({ ...probeEnv });
		return null;
	};
	const {
		result,
		error,
		warnings: caught,
	} = await warnings.recordWarnings(async () => {
		const launchArgs: Record<string, any> = {
			env: { HOME, ...env },
			...options,
		};
		const [, headless] = await utils.startVirtualDisplay(
			headlessMode,
			false,
			launchArgs,
		);
		return utils.launchOptions({
			...launchArgs,
			headless,
			os: "linux",
			i_know_what_im_doing: true,
		});
	});
	if (error) throw error;
	const [launched, probe] = [result?.env, ...probed].map((e) =>
		Object.fromEntries(
			Object.entries(e as Record<string, any>).filter(([key]) =>
				[NODE, "DISPLAY"].includes(key),
			),
		),
	);
	expect(probed).toHaveLength(1);
	expect(probe).toEqual(launched);
	return [launched, caught.map((w) => w.message)];
}

describe.skipIf(process.platform === "win32")(
	"headless on a Linux host (a PCI address is no Windows file name)",
	() => {
		beforeEach(() => {
			root = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-headless-gpu-"));
			vi.stubEnv("CAMOUFOX_GPU", "");
			stubHost();
			deps.hostOsKey = () => "lin";
			deps.selectGpu = (gpu) => selectGpu(gpu, enumerateGpus(root));
			deps.headlessRenderNode = () => headlessRenderNode(enumerateGpus(root));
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

		it("draws in software, with a warning, on several GPUs and no boot card", async () => {
			const [env, warned] = await launch([NVIDIA, COMPUTE], {});
			expect(env).toEqual({ [NODE]: "" });
			expect(warned).toHaveLength(1);
			expect(warned[0]).toMatch(
				/2 GPUs[\s\S]*CAMOUFOX_GPU[\s\S]*0000:01:00\.0 NVIDIA[\s\S]*0000:81:00\.0/,
			);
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

		it("keeps the caller's node over gpu", async () => {
			expect(
				(await launch([NVIDIA, AMD], { [NODE]: "" }, { gpu: "nvidia" }))[0],
			).toEqual({ [NODE]: "" });
		});

		it.each<[string, Card[], string, new (...args: any[]) => Error]>([
			["is not there", [AMD], "nvidia", GpuNotFound],
			["is two cards", [NVIDIA, COMPUTE], "nvidia", AmbiguousGpuSelection],
			["is on a host with none", [], "0", NoGpuFound],
		])("fails the launch when the named card %s", async (_name, cards, gpu, error) => {
			await expect(launch(cards, {}, { gpu })).rejects.toThrow(error);
		});

		it("names no card for a headful launch", async () => {
			expect((await launch([AMD], X11, {}, false))[0]).toEqual(X11);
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
