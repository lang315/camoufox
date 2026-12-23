/**
 * The canvas renders on the host: an identity on the host's OS claims the
 * host's GPU, and one on another OS gets the canvas placeholder.
 * Twin of python/tests/test_host_rendering.py.
 */
import { firefox } from "playwright-core";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
	BUNDLE_EXE,
	configOf,
	HOME,
	quietly,
	restoreDeps,
	stubHost,
	utils,
	warnings,
} from "./launch-host.js";

const { NewContext } = await import("../src/sync_api.js");
const {
	BASELINE_OVERRIDES_PREF,
	CANVAS_PLACEHOLDER_TARGETS,
	FEATURE_BLOCKED_DEVICE,
	hasCanvasPlaceholder,
	HOST_GPU_PROBE_TIMEOUT_MS,
	hostGpu,
	setWebgpu,
	WEBGPU_BLOCKLIST_PREF,
} = await import("../src/host_rendering.js");
type Gpu = import("../src/host_rendering.js").Gpu;
// Imported after launch-host, which has to set the cache directory first.
const { MODEL } = await import("./fpgen-setup.js");

const deps = utils.utilsDeps;
const HOST_GPU: Gpu = ["AMD", "Radeon HD 3200 Graphics, or similar"];
const OTHER_GPU: Gpu = ["NVIDIA Corporation", "GeForce GTX 980, or similar"];
const SOFTWARE_GPU: Gpu = ["Mesa", "llvmpipe, or similar"];
const UNRECORDED_GPU: Gpu = ["AMD", "Radeon Unrecorded, or similar"];
const WINDOWS_GPU: Gpu = [
	"Google Inc. (NVIDIA)",
	"ANGLE (NVIDIA, NVIDIA GeForce GTX 980 Direct3D11 vs_5_0 ps_5_0), or similar",
];
const WINDOWS_SOFTWARE_GPU: Gpu = [
	"Google Inc. (Microsoft)",
	"ANGLE (Microsoft, Microsoft Basic Render Driver Direct3D11 vs_5_0 ps_5_0), or similar",
];

afterEach(() => {
	restoreDeps();
	vi.restoreAllMocks();
});
/** A host whose Firefox renders on `gpu`; records every probe. */
function onHost(
	gpu: Gpu | null,
	osKey: "lin" | "win" = "lin",
): Array<[string, boolean]> {
	const probes: Array<[string, boolean]> = [];
	stubHost();
	deps.hostOsKey = () => osKey;
	deps.hostGpu = async (executablePath, headless) => {
		probes.push([executablePath, headless]);
		return gpu;
	};
	return probes;
}

async function launch(opts: Record<string, any>) {
	const options = await quietly(() =>
		utils.launchOptions({ env: { HOME }, i_know_what_im_doing: true, ...opts }),
	);
	return { options, config: configOf(options) };
}

const placeholder = (options: Record<string, any>) =>
	hasCanvasPlaceholder(options.firefoxUserPrefs);

/** [navigator.gpu exposed, requestAdapter() blocked] for these launch options. */
const webgpu = (options: Record<string, any>) => [
	options.firefoxUserPrefs["dom.webgpu.enabled"],
	options.firefoxUserPrefs[WEBGPU_BLOCKLIST_PREF] === FEATURE_BLOCKED_DEVICE,
];

const gpuOf = (config: Record<string, any>) => [
	config["webGl:vendor"],
	config["webGl:renderer"],
];

describe.skipIf(!MODEL.ok)("the host's OS", () => {
	it("a drawn identity claims the host GPU without noise", async () => {
		const probes = onHost(HOST_GPU);
		const { options, config } = await launch({ os: "linux" });

		expect(gpuOf(config)).toEqual(HOST_GPU);
		expect(placeholder(options)).toBe(false);
		expect(probes).toEqual([[BUNDLE_EXE, false]]);
	});

	it("a software host claims its renderer without noise", async () => {
		onHost(SOFTWARE_GPU);
		const { options, config } = await launch({ os: "linux" });

		expect([config["webGl:vendor"], config["webGl:renderer"]]).toEqual(
			SOFTWARE_GPU,
		);
		expect(placeholder(options)).toBe(false);
	});

	it("a host GPU fpgen never recorded is not claimed, and the canvas is covered", async () => {
		onHost(UNRECORDED_GPU);
		const {
			result,
			error,
			warnings: caught,
		} = await warnings.recordWarnings(() =>
			utils.launchOptions({ env: { HOME }, os: "linux" }),
		);
		if (error) throw error;

		expect(gpuOf(configOf(result as any))).not.toEqual(UNRECORDED_GPU);
		expect(placeholder(result as any)).toBe(true);
		expect(
			caught.some(
				(w) =>
					w.category === "LeakWarning" &&
					w.message.includes("canvas_noise: false"),
			),
		).toBe(true);
	});

	it("an unrecorded host GPU stays uncovered on request", async () => {
		onHost(UNRECORDED_GPU);
		const { options } = await launch({ os: "linux", canvas_noise: false });

		expect(placeholder(options)).toBe(false);
	});

	// An NVIDIA GPU: a preset's AMD iGPU is dropped beside some core counts.
	it.each([
		["webgl_config", { webgl_config: OTHER_GPU }],
		[
			"config",
			{
				config: {
					"webGl:vendor": OTHER_GPU[0],
					"webGl:renderer": OTHER_GPU[1],
				},
			},
		],
		[
			"preset",
			{
				fingerprint_preset: {
					navigator: {
						platform: "Linux x86_64",
						userAgent:
							"Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0",
					},
					webgl: {
						unmaskedVendor: OTHER_GPU[0],
						unmaskedRenderer: OTHER_GPU[1],
					},
				},
			},
		],
	])("naming the host's own GPU (%s) claims it without noise", async (_, named) => {
		onHost(OTHER_GPU);
		const { result, warnings: caught } = await warnings.recordWarnings(() =>
			utils.launchOptions({ env: { HOME }, os: "linux", ...named }),
		);
		const options = result as Record<string, any>;

		expect(gpuOf(configOf(options))).toEqual(OTHER_GPU);
		expect(placeholder(options)).toBe(false);
		expect(
			caught.filter((w) => w.message.includes("canvas_noise=False")),
		).toEqual([]);
		expect(await utils.hostIdentity(options, undefined)).toEqual([
			"lin",
			OTHER_GPU,
		]);
	});

	it("a named GPU with no WebGL on the host covers the canvas", async () => {
		onHost(null);
		const { options } = await launch({ os: "linux", webgl_config: HOST_GPU });

		expect(placeholder(options)).toBe(true);
	});

	it("a failed probe covers a named GPU and says so", async () => {
		onHost(HOST_GPU);
		deps.hostGpu = async () => {
			throw new Error("Host GPU probe failed");
		};
		const { result, warnings: caught } = await warnings.recordWarnings(() =>
			utils.launchOptions({
				env: { HOME },
				os: "linux",
				webgl_config: HOST_GPU,
				i_know_what_im_doing: true,
			}),
		);

		expect(placeholder(result as Record<string, any>)).toBe(true);
		expect(caught.map((w) => w.category)).toContain("FallbackWarning");
	});

	it("two different names are not the host's GPU", async () => {
		// The config's names are the ones claimed, over webgl_config's device.
		onHost(HOST_GPU);
		const { options } = await launch({
			os: "linux",
			webgl_config: OTHER_GPU,
			config: { "webGl:vendor": HOST_GPU[0], "webGl:renderer": HOST_GPU[1] },
		});

		expect(placeholder(options)).toBe(true);
	});

	it("a pinned GPU that is not the host's covers the canvas", async () => {
		const probes = onHost(HOST_GPU);
		const { options, config } = await launch({
			os: "linux",
			webgl_config: OTHER_GPU,
		});

		expect(gpuOf(config)).toEqual(OTHER_GPU);
		expect(placeholder(options)).toBe(true);
		expect(probes).toEqual([[BUNDLE_EXE, false]]);
	});

	it("a named GPU in the config covers the canvas", async () => {
		const probes = onHost(HOST_GPU);
		const { options, config } = await launch({
			os: "linux",
			config: { "webGl:vendor": OTHER_GPU[0], "webGl:renderer": OTHER_GPU[1] },
		});

		expect(gpuOf(config)).toEqual(OTHER_GPU);
		expect(placeholder(options)).toBe(true);
		expect(probes).toEqual([[BUNDLE_EXE, false]]);
	});

	it("a pinned GPU stays uncovered on request", async () => {
		onHost(HOST_GPU);
		const { options } = await launch({
			os: "linux",
			webgl_config: OTHER_GPU,
			canvas_noise: false,
		});

		expect(placeholder(options)).toBe(false);
	});

	it("noise on request needs no probe", async () => {
		const probes = onHost(HOST_GPU);
		const { options } = await launch({ os: "linux", canvas_noise: true });

		expect(placeholder(options)).toBe(true);
		expect(probes).toEqual([]);
	});
});

const webglKeys = (config: Record<string, any>) =>
	Object.keys(config)
		.filter((k) => k.startsWith("webGl:") || k.startsWith("webGl2:"))
		.sort();

// #690: webgl.disabled set to true in the caller's prefs turns WebGL off for the
// launch as block_webgl does: no probe, no device, no refused GPU name.
describe.skipIf(!MODEL.ok)("WebGL off by pref", () => {
	it("the pref probes and draws nothing", async () => {
		const probes = onHost(HOST_GPU);
		const { options, config } = await launch({
			os: "linux",
			firefox_user_prefs: { "webgl.disabled": true },
		});

		expect(probes).toEqual([]);
		expect(webglKeys(config)).toEqual([]);
		expect(options.firefoxUserPrefs["webgl.disabled"]).toBe(true);
	});

	it("the pref matches block_webgl", async () => {
		onHost(HOST_GPU);
		const byPref = await launch({
			os: "linux",
			firefox_user_prefs: { "webgl.disabled": true },
		});
		const byOption = await launch({ os: "linux", block_webgl: true });

		expect(webglKeys(byPref.config)).toEqual(webglKeys(byOption.config));
		expect(webglKeys(byPref.config)).toEqual([]);
	});

	it("the pref does not refuse a GPU fpgen never recorded", async () => {
		onHost(HOST_GPU);
		const { config } = await launch({
			os: "linux",
			config: {
				"webGl:vendor": UNRECORDED_GPU[0],
				"webGl:renderer": UNRECORDED_GPU[1],
			},
			firefox_user_prefs: { "webgl.disabled": true },
		});

		expect(webglKeys(config)).toEqual(["webGl:renderer", "webGl:vendor"]);
	});

	it("the pref leaves webgl_config unused as block_webgl does", async () => {
		const probes = onHost(HOST_GPU);
		const byPref = await launch({
			os: "linux",
			webgl_config: OTHER_GPU,
			firefox_user_prefs: { "webgl.disabled": true },
		});
		const byOption = await launch({
			os: "linux",
			webgl_config: OTHER_GPU,
			block_webgl: true,
		});

		expect(probes).toEqual([]);
		expect(webglKeys(byPref.config)).toEqual([]);
		expect(webglKeys(byOption.config)).toEqual([]);
		expect(placeholder(byPref.options)).toBe(placeholder(byOption.options));
	});

	it("only a real true counts", async () => {
		const probes = onHost(HOST_GPU);
		const { config } = await launch({
			os: "linux",
			firefox_user_prefs: { "webgl.disabled": "true" },
		});

		expect(probes).toEqual([[BUNDLE_EXE, false]]);
		expect(gpuOf(config)).toEqual(HOST_GPU);
	});
});

describe.skipIf(!MODEL.ok)("another OS", () => {
	it("the canvas is covered without a probe", async () => {
		const probes = onHost(HOST_GPU);
		const { options } = await launch({ os: "windows" });

		expect(placeholder(options)).toBe(true);
		expect(probes).toEqual([]);
	});

	it("covering the canvas warns", async () => {
		onHost(HOST_GPU);
		const { error, warnings: caught } = await warnings.recordWarnings(() =>
			utils.launchOptions({ env: { HOME }, os: "windows" }),
		);
		if (error) throw error;

		expect(
			caught.some(
				(w) =>
					w.category === "LeakWarning" &&
					w.message.includes("canvas_noise: false"),
			),
		).toBe(true);
	});

	it("it can be turned off", async () => {
		onHost(HOST_GPU);
		const { options } = await launch({ os: "windows", canvas_noise: false });

		expect(placeholder(options)).toBe(false);
	});

	it("caller overrides are kept", async () => {
		onHost(HOST_GPU);
		const { options } = await launch({
			os: "windows",
			firefox_user_prefs: {
				[BASELINE_OVERRIDES_PREF]: "-MaxTouchPointsCollapse",
			},
		});

		expect(options.firefoxUserPrefs[BASELINE_OVERRIDES_PREF]).toBe(
			["-MaxTouchPointsCollapse", ...CANVAS_PLACEHOLDER_TARGETS].join(","),
		);
	});
});

describe.skipIf(!MODEL.ok)("WebGPU", () => {
	it("the host GPU on Windows keeps its adapter", async () => {
		onHost(WINDOWS_GPU, "win");
		const { options, config } = await launch({ os: "windows" });

		expect(gpuOf(config)).toEqual(WINDOWS_GPU);
		expect(webgpu(options)).toEqual([true, false]);
	});

	it("software rendering on Windows has no adapter", async () => {
		onHost(WINDOWS_SOFTWARE_GPU, "win");
		const { options } = await launch({ os: "windows" });

		expect(webgpu(options)).toEqual([true, true]);
	});

	it("Windows on another host has no adapter", async () => {
		onHost(HOST_GPU);
		const { options } = await launch({ os: "windows" });

		expect(webgpu(options)).toEqual([true, true]);
	});

	it("a pinned GPU has no adapter", async () => {
		onHost(WINDOWS_GPU, "win");
		const { options } = await launch({
			os: "windows",
			webgl_config: WINDOWS_SOFTWARE_GPU,
		});

		expect(webgpu(options)).toEqual([true, true]);
	});

	it("caller prefs are kept", async () => {
		onHost(HOST_GPU);
		const { options } = await launch({
			os: "linux",
			firefox_user_prefs: { "dom.webgpu.enabled": true },
		});

		expect(webgpu(options)).toEqual([true, false]);
	});

	it("a caller pref set to null is kept, as Python's setdefault keeps it", () => {
		const prefs: Record<string, any> = {
			"dom.webgpu.enabled": true,
			[WEBGPU_BLOCKLIST_PREF]: null,
		};
		setWebgpu(prefs, "win", WINDOWS_GPU, null);

		expect(prefs[WEBGPU_BLOCKLIST_PREF]).toBeNull();
	});

	it("Linux has no navigator.gpu", async () => {
		onHost(HOST_GPU);
		const { options } = await launch({ os: "linux" });

		expect(webgpu(options)).toEqual([false, false]);
	});

	it.each([
		[["Apple", "Apple M1, or similar"] as Gpu, true],
		[["Intel Inc.", "Intel(R) HD Graphics, or similar"] as Gpu, false],
	])("macOS has navigator.gpu on Apple Silicon only (%j)", async (gpu, exposed) => {
		onHost(HOST_GPU);
		const { options } = await launch({ os: "macos", webgl_config: gpu });

		expect(webgpu(options)).toEqual([exposed, exposed]);
	});
});

it("the probe keeps the render node a caller names", async () => {
	// The browser draws a headless page on CAMOU_HEADLESS_RENDER_NODE, so a probe
	// without it read llvmpipe and the identity claimed the wrong GPU (#788).
	const launch = vi.spyOn(firefox, "launch").mockResolvedValue({
		newPage: async () => ({ evaluate: async () => null }),
		close: async () => {},
	} as any);
	await hostGpu(
		"/nonexistent/camoufox-node",
		true,
		{
			CAMOU_CONFIG_1: "{}",
			CAMOU_HEADLESS_RENDER_NODE: "/dev/dri/renderD128",
		},
		{},
	);

	expect(launch.mock.calls[0]?.[0]?.env).toEqual({
		CAMOU_HEADLESS_RENDER_NODE: "/dev/dri/renderD128",
	});
});

it("the probe ignores what the launcher adds to the environment", async () => {
	// hostIdentity probes with the launch's env and prefs, which carry CAMOU_*,
	// FONTCONFIG_FILE and prefs that choose no device; that must hit
	// launchOptions' cached probe.
	let resolveLaunch: ((browser: any) => void) | undefined;
	const launch = vi.spyOn(firefox, "launch").mockImplementation(
		() =>
			new Promise((resolve) => {
				resolveLaunch = resolve;
			}),
	);
	const first = hostGpu("/nonexistent/camoufox", true, { DISPLAY: ":0" }, {});
	const second = hostGpu(
		"/nonexistent/camoufox",
		true,
		{
			DISPLAY: ":0",
			CAMOU_CONFIG_1: "{}",
			FONTCONFIG_FILE: "/x",
		},
		{ "webgl.force-enabled": true },
	);

	expect(second).toBe(first);
	expect(launch).toHaveBeenCalledTimes(1);
	resolveLaunch?.({
		newPage: async () => ({ evaluate: async () => null }),
		close: async () => undefined,
	});
	await expect(second).resolves.toBeNull();
});

it("a per-launch log file does not run another probe", async () => {
	// A caller that logs each launch to its own MOZ_LOG_FILE chooses no device;
	// every launch used to run its own probe browser (#497).
	const launch = vi
		.spyOn(firefox, "launch")
		.mockImplementation(() => new Promise(() => undefined));
	const first = hostGpu(
		"/nonexistent/logged-camoufox",
		true,
		{ DISPLAY: ":0", MOZ_LOG: "nsHttp:3", MOZ_LOG_FILE: "/logs/0.txt" },
		{},
	);
	const second = hostGpu(
		"/nonexistent/logged-camoufox",
		true,
		{ DISPLAY: ":0", MOZ_LOG: "nsHttp:3", MOZ_LOG_FILE: "/logs/1.txt" },
		{},
	);

	expect(second).toBe(first);
	expect(launch).toHaveBeenCalledTimes(1);
	expect(launch.mock.calls[0][0]?.env).toEqual({ DISPLAY: ":0" });
});

it.each([
	["linux", true],
	["win32", false],
	["darwin", false],
])("a timed-out probe names a display only where there is one (%s)", async (platform, namesX) => {
	vi.useFakeTimers();
	const real = Object.getOwnPropertyDescriptor(process, "platform")!;
	Object.defineProperty(process, "platform", { value: platform });
	try {
		vi.spyOn(firefox, "launch").mockImplementation(
			() => new Promise(() => undefined),
		);
		const pending = hostGpu(`/nonexistent/${platform}-camoufox`, true, {}, {});
		const rejected = pending.catch((error: Error) => error.message);

		await vi.advanceTimersByTimeAsync(HOST_GPU_PROBE_TIMEOUT_MS);
		const message = await rejected;
		expect(message).toContain("did not answer the WebGL probe");
		expect(message.includes("X connections")).toBe(namesX);
	} finally {
		Object.defineProperty(process, "platform", real);
		vi.useRealTimers();
	}
});

it("a host GPU probe that never answers times out and says so", async () => {
	// Healthy probes took up to 80 s on a loaded hosted Windows runner (#497).
	expect(HOST_GPU_PROBE_TIMEOUT_MS).toBeGreaterThanOrEqual(120_000);
	vi.useFakeTimers();
	try {
		vi.spyOn(firefox, "launch").mockImplementation(
			() => new Promise(() => undefined),
		);
		const pending = hostGpu(
			"/nonexistent/timed-out-camoufox",
			true,
			{ DISPLAY: ":99" },
			{},
		);
		const rejected = expect(pending).rejects.toThrow(
			`Host GPU probe timed out after ${HOST_GPU_PROBE_TIMEOUT_MS} ms`,
		);

		await vi.advanceTimersByTimeAsync(HOST_GPU_PROBE_TIMEOUT_MS);
		await rejected;
	} finally {
		vi.useRealTimers();
	}
});

it("a timed-out page read closes its browser", async () => {
	// Healthy probes took up to 80 s on a loaded hosted Windows runner (#497).
	expect(HOST_GPU_PROBE_TIMEOUT_MS).toBeGreaterThanOrEqual(120_000);
	vi.useFakeTimers();
	try {
		const close = vi.fn(async () => undefined);
		vi.spyOn(firefox, "launch").mockResolvedValue({
			newPage: async () => ({ evaluate: () => new Promise(() => undefined) }),
			close,
		} as any);
		const pending = hostGpu("/nonexistent/hung-page-camoufox", true, {}, {});
		const rejected = expect(pending).rejects.toThrow(
			`Host GPU probe timed out after ${HOST_GPU_PROBE_TIMEOUT_MS} ms`,
		);

		await vi.advanceTimersByTimeAsync(HOST_GPU_PROBE_TIMEOUT_MS);
		await rejected;
		expect(close).toHaveBeenCalledOnce();
	} finally {
		vi.useRealTimers();
	}
});

function browserOnHost(gpu: Gpu | null) {
	const calls: { script?: string } = {};
	const browser = {
		version: () => "150.0.2",
		newContext: async () => ({
			addInitScript: async (script: string) => {
				calls.script = script;
			},
		}),
		_camoufoxHostIdentity: ["lin", gpu],
	};
	return { browser: browser as any, calls };
}

const rendererOf = (script?: string) =>
	/setWebGLRenderer\("([^"]+)"\)/.exec(script ?? "")?.[1];

describe.skipIf(!MODEL.ok)("contexts of a browser on the host", () => {
	it("a context claims the host OS and GPU", async () => {
		const { browser, calls } = browserOnHost(HOST_GPU);
		await NewContext(browser);

		expect(calls.script).toContain('setNavigatorPlatform("Linux');
		expect(rendererOf(calls.script)).toBe(HOST_GPU[1]);
	});

	it("a context of a software host claims its renderer", async () => {
		const { browser, calls } = browserOnHost(SOFTWARE_GPU);
		await NewContext(browser);

		expect(rendererOf(calls.script)).toBe(SOFTWARE_GPU[1]);
	});

	it("a host without WebGL leaves the GPU to the draw", async () => {
		const { browser, calls } = browserOnHost(null);
		await NewContext(browser);

		expect(rendererOf(calls.script)).not.toContain("llvmpipe");
	});

	it("another OS throws", async () => {
		const { browser } = browserOnHost(HOST_GPU);
		await expect(NewContext(browser, { os: "windows" })).rejects.toThrow(
			"canvas_noise: true",
		);
	});

	it("a preset with another GPU throws", async () => {
		const { browser } = browserOnHost(HOST_GPU);
		const preset = {
			navigator: { platform: "Linux x86_64" },
			webgl: { unmaskedVendor: OTHER_GPU[0], unmaskedRenderer: OTHER_GPU[1] },
		};
		await expect(NewContext(browser, { preset })).rejects.toThrow(
			"canvas_noise: true",
		);
	});
});

describe("hostIdentity", () => {
	const identity = (
		noised: boolean,
		canvasNoise: boolean | undefined,
		gpu: Gpu = HOST_GPU,
		extraPrefs: Record<string, any> = {},
	) => {
		const prefs: Record<string, any> = { ...extraPrefs };
		if (noised)
			prefs[BASELINE_OVERRIDES_PREF] = CANVAS_PLACEHOLDER_TARGETS.join(",");
		deps.hostOsKey = () => "lin";
		deps.hostGpu = async () => gpu;
		deps.firefoxGpus = async () => [HOST_GPU, SOFTWARE_GPU];
		return utils.hostIdentity(
			{
				executablePath: "/nonexistent/camoufox",
				headless: true,
				env: {},
				firefoxUserPrefs: prefs,
			},
			canvasNoise,
		);
	};

	it("a browser without noise records the host", async () => {
		expect(await identity(false, undefined)).toEqual(["lin", HOST_GPU]);
	});

	it("a software host records its renderer", async () => {
		expect(await identity(false, undefined, SOFTWARE_GPU)).toEqual([
			"lin",
			SOFTWARE_GPU,
		]);
	});

	it("an unrecorded host GPU binds no context", async () => {
		// Its launch claims a drawn GPU behind the placeholder, so its contexts
		// may claim any GPU instead of one fpgen has no data for.
		expect(await identity(false, undefined, UNRECORDED_GPU)).toBeNull();
	});

	it("a noised browser records nothing", async () => {
		expect(await identity(true, undefined)).toBeNull();
	});

	it("a browser with WebGL off by pref records no GPU", async () => {
		expect(
			await identity(false, undefined, HOST_GPU, { "webgl.disabled": true }),
		).toEqual(["lin", null]);
	});

	it("only a real true turns WebGL off", async () => {
		// The launch plan reads the pref the same way (#690).
		expect(
			await identity(false, undefined, HOST_GPU, { "webgl.disabled": "true" }),
		).toEqual(["lin", HOST_GPU]);
	});

	it.each([
		false,
		true,
	])("a caller's explicit choice (%s) records nothing", async (canvasNoise) => {
		expect(await identity(false, canvasNoise)).toBeNull();
	});
});
