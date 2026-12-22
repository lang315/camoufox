/**
 * #792: the launch never claims an available area outside the screen, or a
 * screen no Mac reports. The port of python/tests/test_launch_geometry.py's
 * TestScreensNoMachineHas.
 */
import { afterEach, beforeAll, beforeEach, describe, expect, it } from "vitest";

import {
	BUNDLE_EXE,
	configOf,
	fingerprints,
	restoreDeps,
	stubHost,
	utils,
	warnings,
} from "./launch-host.js";

const deps = utils.utilsDeps;

beforeEach(() => {
	stubHost();
	deps.osName = () => "lin";
	deps.visibleHeight = () => null;
	deps.hasDisplay = () => true;
	deps.getScreenCons = () =>
		new fingerprints.Screen({ maxWidth: 2560, maxHeight: 1440 });
});
afterEach(restoreDeps);

const DRAWN: Record<string, any> = {};
beforeAll(async () => {
	for (const os of ["windows", "macos"] as const) {
		DRAWN[os] = await deps.generateFingerprint({ os });
	}
});

function drawn(
	os: string,
	[width, height]: number[],
	[left, top]: number[] = [0, 0],
): any {
	const fp = structuredClone(DRAWN[os]);
	Object.assign(fp.screen, {
		width,
		height,
		availWidth: width,
		availHeight: height - 40,
		availLeft: left,
		availTop: top,
	});
	// A drawn browser zoom would rescale the screen named above (#820).
	fp.window.devicePixelRatio = 1;
	return fp;
}

async function launch(extra: Record<string, any>) {
	return configOf(
		await utils.launchOptions({
			os: "windows",
			headless: false,
			i_know_what_im_doing: true,
			executable_path: BUNDLE_EXE,
			env: { DISPLAY: ":0" },
			...extra,
		}),
	);
}

describe("screens no machine has", () => {
	it.each([
		[1920, 0],
		[0, 1080],
		[-1920, 0],
		[0, -40],
	])("a drawn available area at %i,%i moves inside the screen", async (...at) => {
		const c = await launch({ fingerprint: drawn("windows", [1920, 1080], at) });

		expect(c["screen.availLeft"] ?? 0).toBeGreaterThanOrEqual(0);
		expect(c["screen.availTop"] ?? 0).toBeGreaterThanOrEqual(0);
		expect(c["screen.availLeft"] ?? 0).toBeLessThanOrEqual(
			c["screen.width"] - c["screen.availWidth"],
		);
		expect(c["screen.availTop"] ?? 0).toBeLessThanOrEqual(
			c["screen.height"] - c["screen.availHeight"],
		);
	});

	it("a caller's available area is kept and warned about", async () => {
		const {
			result,
			error,
			warnings: seen,
		} = await warnings.recordWarnings(() =>
			launch({
				headless: true,
				config: {
					"screen.width": 1920,
					"screen.height": 1080,
					"screen.availWidth": 1920,
					"screen.availLeft": 1920,
				},
			}),
		);

		expect(error).toBeUndefined();
		expect(result?.["screen.availLeft"]).toBe(1920);
		expect(seen.map((w) => w.message).join("\n")).toContain("screen.availLeft");
	});

	it.each([
		[[1280, 800]],
		[[1280, 832]],
		[[1296, 810]],
	])("a recorded Mac screen %j is not lifted", async (screen) => {
		const c = await launch({
			os: "macos",
			fingerprint: drawn("macos", screen),
		});

		expect([c["screen.width"], c["screen.height"]]).toEqual(screen);
	});

	it("a Mac screen below any recorded one becomes a recorded one", async () => {
		const c = await launch({
			os: "macos",
			fingerprint: drawn("macos", [1440, 700]),
		});

		expect([c["screen.width"], c["screen.height"]]).toEqual([1280, 800]);
	});
});
