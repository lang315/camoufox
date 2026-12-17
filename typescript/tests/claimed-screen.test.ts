/**
 * A headful launch shrinks the claimed screen to the monitor only when the
 * result is a size a desktop has (#699, #700); otherwise only the window is
 * fitted. On Linux the monitor is measured at the caller's page scale (#706).
 * The port of python/tests/test_claimed_screen.py.
 */
import * as fs from "node:fs";
import * as path from "node:path";
import * as random from "python-random";
import {
	afterEach,
	beforeAll,
	beforeEach,
	describe,
	expect,
	it,
	vi,
} from "vitest";

import {
	BUNDLE_EXE,
	configOf,
	fingerprints,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

const deps = utils.utilsDeps;

beforeEach(() => {
	stubHost();
	// Only a Linux host reports the monitor at the window's scale
	deps.osName = () => "lin";
	deps.visibleHeight = () => null;
});
afterEach(restoreDeps);

const DRAWN: Record<string, any> = {};
// The launcher's own draw, which installs the fpgen model first
beforeAll(async () => {
	for (const os of ["windows", "macos"] as const) {
		DRAWN[os] = await deps.generateFingerprint({ os });
	}
});

function fingerprint({
	os = "windows",
	screen = [1920, 1080],
	window = [1900, 1000],
	ratio = 1,
	x = 0,
} = {}): any {
	const fp: any = structuredClone(DRAWN[os]);
	Object.assign(fp.screen, {
		width: screen[0],
		height: screen[1],
		availWidth: screen[0],
		availHeight: screen[1] - 48,
	});
	Object.assign(fp.window, {
		outerWidth: window[0],
		outerHeight: window[1],
		devicePixelRatio: ratio,
		screenX: x,
		screenY: 0,
	});
	return fp;
}

async function launchHeadful(
	extra: Record<string, any>,
	monitor: [number, number] | null = [1920, 1080],
) {
	deps.hasDisplay = () => true;
	deps.getScreenCons = () =>
		monitor
			? new fingerprints.Screen({
					maxWidth: monitor[0],
					maxHeight: monitor[1],
				})
			: null;
	return utils.launchOptions({
		headless: false,
		i_know_what_im_doing: true,
		executable_path: BUNDLE_EXE,
		env: { DISPLAY: ":0" },
		...extra,
	});
}

async function headful(
	extra: Record<string, any>,
	monitor: [number, number] | null = [1920, 1080],
) {
	return configOf(await launchHeadful(extra, monitor));
}

const screen = (c: Record<string, any>) => [
	c["screen.width"],
	c["screen.height"],
];
const pref = (value: string) => ({
	firefox_user_prefs: { "layout.css.devPixelsPerPx": value },
});

function expectWindowOnMonitor(
	c: Record<string, any>,
	width: number,
	height: number,
) {
	const w = c["window.outerWidth"];
	const h = c["window.outerHeight"];
	expect(w).toBeLessThanOrEqual(Math.min(width, c["screen.availWidth"]));
	expect(h).toBeLessThanOrEqual(c["screen.availHeight"]);
	// Less the Windows taskbar
	expect(h).toBeLessThanOrEqual(height - 48);
	expect(c["window.screenX"]).toBeGreaterThanOrEqual(0);
	expect(c["window.screenX"]).toBeLessThanOrEqual(width - w);
	expect(c["window.screenY"]).toBeLessThanOrEqual(height - h);
}

// Nothing recorded fits 1080 wide; a bound of 1440 wide would be kept
const MONITORS: ([number, number] | null)[] = [
	null,
	[1080, 1920],
	[1440, 2560],
];

describe("the claimed screen on a monitor smaller than it", () => {
	it("is not made portrait by a portrait monitor", async () => {
		const got = await headful(
			{ fingerprint: fingerprint({ x: 15 }) },
			[1080, 1920],
		);
		expect(screen(got)).toEqual([1920, 1080]);
		expect(got["window.outerWidth"]).toBe(1080);
		expectWindowOnMonitor(got, 1080, 1920);
	});

	it("keeps a position inside the screen on the monitor", async () => {
		const got = await headful(
			{ fingerprint: fingerprint({ window: [1000, 900], x: 500 }) },
			[1080, 1920],
		);
		expect(got["window.screenX"]).toBe(80);
	});

	it("fits a window the caller asked for to a portrait monitor", async () => {
		// The pref pins the scale a drawn browser zoom would otherwise move
		const got = await headful(
			{ os: "windows", window: [1600, 900], ...pref("1") },
			[1080, 1920],
		);
		expect(got["screen.width"]).toBeGreaterThan(got["screen.height"]);
		expect(got["window.outerWidth"]).toBe(1080);
		expectWindowOnMonitor(got, 1080, 1920);
	});

	// #725: coherence moved the ratio to a display mode after the window was fitted
	it.each([
		["lin", "windows", 1.09091, [1760, 990], "1.09091", [1920, 1080], false],
		["lin", "windows", 1.09091, [1760, 990], "2.66667", [1920, 1080], false],
		["lin", "macos", 2.2, [1745, 982], "2.66667", [1920, 1080], false],
		["lin", "macos", 2.2, [1745, 982], "1.25", [1920, 1080], false],
		["lin", "windows", 1.09091, [1760, 990], "1.09091", [1080, 1920], false],
		// No outer size recorded: the launcher fills the window
		["lin", "windows", 1.09091, [1760, 990], "1.09091", [1920, 1080], true],
		// Windows and macOS report the monitor already scaled
		["win", "windows", 1.09091, [1760, 990], "1.09091", [1366, 768], false],
		["mac", "macos", 2.2, [1745, 982], "2.66667", [1366, 768], false],
	] as const)("leaves the ratio to the browser: %s host, %s drawn at %s on %s, pref %s", async (host, os, drawn, size, value, monitor, filled) => {
		deps.osName = () => host;
		const fp = fingerprint({
			os,
			screen: [size[0], size[1]],
			window: [size[0], size[1] - 48],
			ratio: drawn,
		});
		if (filled) {
			delete fp.window.outerWidth;
			delete fp.window.outerHeight;
		}
		const options = await launchHeadful({ fingerprint: fp, ...pref(value) }, [
			monitor[0],
			monitor[1],
		]);
		const got = configOf(options);

		expect(got).not.toHaveProperty(["window.devicePixelRatio"]);
		expect(options.firefoxUserPrefs["layout.css.devPixelsPerPx"]).toBe(value);
		const rendered = {
			"1.09091": 60 / 55,
			"2.66667": 60 / 22,
			"1.25": 1.25,
		}[value];
		const scale = host === "lin" ? rendered : 1;
		for (const [axis, position, cap] of [
			["Width", "X", monitor[0]],
			["Height", "Y", monitor[1]],
		] as const) {
			const start = got[`window.screen${position}`];
			expect(start).toBeGreaterThanOrEqual(0);
			expect((start + got[`window.outer${axis}`]) * scale).toBeLessThanOrEqual(
				cap,
			);
		}
	});

	it("leaves the ratio to the browser in a headless launch too", async () => {
		const got = await headful(
			{
				fingerprint: fingerprint({
					screen: [1760, 990],
					window: [1760, 942],
					ratio: 1.09091,
				}),
				headless: true,
				...pref("1.09091"),
			},
			null,
		);

		expect(got).not.toHaveProperty(["window.devicePixelRatio"]);
		expect(screen(got)).toEqual([1760, 990]);
	});

	it("moves a drawn zoom to the scale the pref renders at (#749)", async () => {
		const got = await headful(
			{
				fingerprint: fingerprint({
					screen: [3520, 1980],
					window: [3520, 1932],
					ratio: 1.09091,
				}),
				headless: true,
				...pref("2.66667"),
			},
			null,
		);

		// 3520 x 1.09091 device pixels, at 60/22
		expect(screen(got)).toEqual([1408, 792]);
	});

	it.each([
		// Windows at 175% renders at 60/34 (#762): a 3840x2160 monitor is 2176x1224
		["60/34", 60 / 34, [2176, 1224]],
		["a preset's 15 digits", 1.76470588235294, [2176, 1224]],
		["the nominal 1.75", 1.75, [2194, 1234]],
		["60/35, a zoom", 60 / 35, [2240, 1260]],
	] as const)("claims a Windows ratio at the scale the browser renders at: %s", async (_name, drawn, css) => {
		const fp = fingerprint({ screen: [3840, 2160], window: [3840, 2112] });
		Object.assign(fp.screen, {
			width: css[0],
			height: css[1],
			availWidth: css[0],
			availHeight: css[1] - 48,
		});
		Object.assign(fp.window, {
			devicePixelRatio: drawn,
			outerWidth: css[0],
			outerHeight: css[1] - 48,
		});
		const got = await headful({ fingerprint: fp, headless: true }, null);

		// an exact 60/34 is no repair: the config leaves the ratio to the browser
		expect(got["window.devicePixelRatio"] ?? 60 / 34).toBe(60 / 34);
		expect(screen(got)).toEqual([2176, 1224]);
	});

	it("still repairs a macOS zoom", async () => {
		const got = await headful(
			{
				fingerprint: fingerprint({
					os: "macos",
					screen: [1200, 750],
					window: [1200, 702],
					ratio: 2.4,
				}),
				headless: true,
			},
			null,
		);

		expect(got["window.devicePixelRatio"]).toBe(2);
		expect(screen(got)).toEqual([1440, 900]);
	});

	it.each([
		["windows", 1.09091, [1760, 990], "1.25"],
		["macos", 2.2, [1745, 982], "2"],
	] as const)("claims a pref that is a display mode: %s drawn at %s on %s, pref %s", async (os, drawn, size, value) => {
		const got = await headful({
			fingerprint: fingerprint({
				os,
				screen: [size[0], size[1]],
				window: [size[0], size[1] - 48],
				ratio: drawn,
			}),
			...pref(value),
		});
		expect(got["window.devicePixelRatio"]).toBe(Number(value));
	});

	it("is not halved by a ratio of 2", async () => {
		// 1745x982 at 2.2 is a 1920x1080 screen at 2 seen through a 110% zoom
		const got = await headful({
			fingerprint: fingerprint({
				os: "macos",
				screen: [1745, 982],
				window: [1600, 900],
				ratio: 2.2,
			}),
		});
		expect(got["window.devicePixelRatio"]).toBe(2);
		expect(screen(got)).toEqual([1920, 1080]);
		expect(got["window.outerWidth"]).toBe(960);
		expect(got["window.outerHeight"]).toBeLessThanOrEqual(540);
	});

	it.each([
		// 960x540 CSS pixels is no desktop's screen: kept
		["2", [2560, 1440], [2560, 1440]],
		// 1536x864 is
		["1.25", [1920, 1080], [1536, 864]],
	])("measures the monitor at a page scale of %s", async (value, drawn, want) => {
		const got = await headful({
			fingerprint: fingerprint({ screen: drawn }),
			...pref(value),
		});
		expect(screen(got)).toEqual(want);
		expectWindowOnMonitor(
			got,
			Math.trunc(1920 / Number(value)),
			Math.trunc(1080 / Number(value)),
		);
	});

	it.each([
		// Narrower than 1024, then square, each with the other condition met
		[
			[1023, 1000],
			[1920, 1080],
		],
		[
			[1080, 1080],
			[1920, 1080],
		],
		[
			[1024, 1023],
			[1024, 1023],
		],
	])("on a %s monitor is %s", async (monitor, want) => {
		const got = await headful(
			{ fingerprint: fingerprint() },
			monitor as [number, number],
		);
		expect(screen(got)).toEqual(want);
	});

	// Gecko rounds 60 app units per CSS pixel / the pref to a whole number, in
	// float32, so 2.66667 renders at 60/22 and 4.8 at 60/12 (#749)
	it.each([
		["2.66667", [3840, 2160], [1408, 792]],
		["4.8", [7680, 4320], [1536, 864]],
	])("is fitted at the scale %s renders at (#749)", async (pref, monitor, want) => {
		const got = await headful(
			{
				fingerprint: fingerprint({
					screen: [3840, 2160],
					window: [3840, 2112],
				}),
				firefox_user_prefs: { "layout.css.devPixelsPerPx": pref },
			},
			monitor as [number, number],
		);
		expect(screen(got)).toEqual(want);
	});

	const zoomedWithPref = (value: unknown) =>
		launchHeadful({
			fingerprint: fingerprint({
				screen: [1760, 990],
				window: [1760, 942],
				ratio: 1.09091,
			}),
			firefox_user_prefs: { "layout.css.devPixelsPerPx": value },
		});

	// Firefox reads <= 0 and an empty value as the system's scale (#750)
	it.each(["-1", "0", "", "-0.5"])("takes %j as no pref", async (value) => {
		const options = await zoomedWithPref(value);

		expect(configOf(options)["window.devicePixelRatio"]).toBe(1);
		expect(options.firefoxUserPrefs["layout.css.devPixelsPerPx"]).toBe("1");
	});

	it.each([
		"abc",
		"nan",
		"inf",
		"-inf",
		"1e39",
		"1e-40",
		"1e-50",
		"1e-400",
		" 2",
		"1_0",
		"0x2",
		2,
		1.5,
		true,
		null,
	])("refuses the scale pref %j", async (value) => {
		await expect(zoomedWithPref(value)).rejects.toThrow(
			/layout\.css\.devPixelsPerPx/,
		);
	});

	// The screen a caller's bound claims at a ratio no display mode offers,
	// reached by repairing a zoomed one
	async function launchAtRatio(ratio: number, bound: number[]) {
		// The instance launch-host reset, not one imported before it
		const { PLAUSIBLE_DPR } = await import("../src/coherence.js");
		const plausible = PLAUSIBLE_DPR as Record<string, number[]>;
		const saved = structuredClone(plausible);
		for (const os of Object.keys(plausible)) plausible[os] = [ratio];
		try {
			return await launchHeadful(
				{
					fingerprint: fingerprint({
						screen: [3840, 2160],
						window: [500, 300],
						ratio: ratio * 1.1,
					}),
					screen: { maxWidth: bound[0], maxHeight: bound[1] },
				},
				null,
			);
		} finally {
			Object.assign(plausible, saved);
		}
	}

	async function screenAtRatio(ratio: number, bound: number[]) {
		return screen(configOf(await launchAtRatio(ratio, bound)));
	}

	it.each([
		[5 / 3, [1152, 648]],
		[12 / 11, [1760, 990]],
	])("is cut at the scale the browser renders at, %s (#749)", async (ratio, want) => {
		expect(await screenAtRatio(ratio, [1920, 1080])).toEqual(want);
	});

	// goapi/testdata/display-scale-vectors.json is the pref and the screen
	// pythonlib gives each ratio and bound, checked by
	// ci/tests/test_goapi_display_scale_vectors.py
	const scaleVectors: {
		ratio: number;
		pref: string;
		bound: number[];
		screen: number[];
	}[] = JSON.parse(
		fs.readFileSync(
			path.join(__dirname, "../../goapi/testdata/display-scale-vectors.json"),
			"utf8",
		),
	);

	it("replays pythonlib's display scale", async () => {
		expect(scaleVectors.length).toBeGreaterThan(0);
		for (const v of scaleVectors) {
			const options = await launchAtRatio(v.ratio, v.bound);
			expect(
				options.firefoxUserPrefs["layout.css.devPixelsPerPx"],
				`pref of ${v.ratio}`,
			).toBe(v.pref);
			expect(
				screen(configOf(options)),
				`screen of ${v.ratio} on ${v.bound}`,
			).toEqual(v.screen);
		}
	});

	it("shrinks to a caller's screen bound whatever its shape", async () => {
		const got = await headful(
			{
				fingerprint: fingerprint(),
				screen: { maxWidth: 1080, maxHeight: 1920 },
			},
			null,
		);
		expect(screen(got)).toEqual([1080, 1080]);
	});

	it.each(
		// Each pref with the scale Gecko renders it at
		(
			[
				["1.09091", 60 / 55],
				["1.66667", 60 / 36],
				["2.66667", 60 / 22],
			] as const
		).flatMap(([value, scale]) =>
			[
				[1080, 1920],
				[1366, 768],
				[3840, 2160],
			].map((monitor) => [value, monitor, scale] as const),
		),
	)("never fails over a drawn window at %s on %s", async (value, monitor, scale) => {
		const got = await headful(
			{
				fingerprint: fingerprint({
					screen: [3840, 2160],
					window: [3840, 2112],
				}),
				...pref(value),
			},
			monitor as [number, number],
		);
		expect(got["window.outerWidth"] * scale).toBeLessThanOrEqual(monitor[0]);
		expect(got["window.outerHeight"] * scale).toBeLessThanOrEqual(monitor[1]);
	});

	it.each([
		"windows",
		"macos",
		"linux",
	])("does not bound the %s draw to a portrait monitor", async (os) => {
		// Each seed claims the screen it claims with no monitor at all
		for (let seed = 0; seed < 20; seed++) {
			const claimed = [];
			for (const monitor of MONITORS) {
				const r = new random.Random(seed);
				const spy = vi
					.spyOn(Math, "random")
					.mockImplementation(() => r.random());
				claimed.push(screen(await headful({ os }, monitor)));
				spy.mockRestore();
			}
			expect(claimed.slice(1), `seed ${seed}`).toEqual([
				claimed[0],
				claimed[0],
			]);
		}
	});

	// Each screen is wider than its monitor and short enough to stay landscape
	// when cut
	it.each([
		[
			[1080, 1920],
			[1366, 768],
		],
		[
			[1440, 2560],
			[1920, 1080],
		],
		[
			[1200, 1200],
			[1366, 768],
		],
	])("a %s monitor shrinks no %s screen", async (monitor, drawn) => {
		const got = await headful(
			{ fingerprint: fingerprint({ screen: drawn, window: [1300, 700] }) },
			monitor as [number, number],
		);
		expect(screen(got)).toEqual(drawn);
		expectWindowOnMonitor(got, monitor[0], monitor[1]);
	});

	it("keeps the window above a Dock that leaves less than a kept screen", async () => {
		// macOS's visible frame (#514)
		deps.osName = () => "mac";
		deps.visibleHeight = () => 600;
		const got = await headful(
			{ fingerprint: fingerprint({ os: "macos", window: [1700, 1000] }) },
			[1000, 900],
		);
		expect(screen(got)).toEqual([1920, 1080]);
		expect(got["window.outerWidth"]).toBe(1000);
		expect(got["window.outerHeight"]).toBe(600);
	});

	it("leaves no negative window on a monitor shorter than the taskbar", async () => {
		const got = await headful(
			{ fingerprint: fingerprint({ window: [1300, 700] }) },
			[1000, 40],
		);
		expect(got["window.outerHeight"]).toBe(40);
	});
});
