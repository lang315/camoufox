/**
 * Port of python/tests/test_host_hiding_config_keys.py (#612): the config keys that
 * keep the host's display and decoders out of an identity.
 */
import * as fs from "node:fs";
import { afterAll, afterEach, beforeEach, describe, expect, it } from "vitest";
import {
	HOME,
	isolateLaunch,
	quietly,
	restoreDeps,
	SCRATCH,
	utils,
} from "./launch-host.js";

const UA = {
	win: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:158.0) Gecko/20100101 Firefox/158.0",
	mac: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:158.0) Gecko/20100101 Firefox/158.0",
	lin: "Mozilla/5.0 (X11; Linux x86_64; rv:158.0) Gecko/20100101 Firefox/158.0",
};
type OS = keyof typeof UA;
const HEVC = ["hvc1", "hev1"];
const CODEC_KEYS = [
	"mediaCapabilities:canPlayType",
	"mediaCapabilities:decodingInfo",
];

beforeEach(() => isolateLaunch());
afterEach(() => restoreDeps());
afterAll(() => fs.rmSync(SCRATCH, { recursive: true, force: true }));

/** launchOptions' CAMOU_CONFIG, taken where it is handed to the environment. */
async function launch(
	identity: OS,
	host: OS,
	config: Record<string, any> = {},
): Promise<Record<string, any>> {
	let seen: Record<string, any> = {};
	utils.utilsDeps.hostOsKey = () => host;
	utils.utilsDeps.getEnvVars = ((launched: Record<string, any>) => {
		seen = { ...launched };
		return {};
	}) as any;
	await quietly(() =>
		utils.launchOptions({
			env: { HOME },
			i_know_what_im_doing: true,
			headless: true,
			config: { "navigator.userAgent": UA[identity], ...config },
		}),
	);
	return seen;
}

describe("gamut and dynamic range", () => {
	it.each([
		"win",
		"mac",
		"lin",
	] as OS[])("%s identity is the standard monitor", async (identity) => {
		const config = await launch(identity, "lin");
		expect(config["cssMedia:colorGamut"]).toBe("srgb");
		expect(config["cssMedia:dynamicRange"]).toBe("standard");
	});

	it("a caller's values are kept", async () => {
		const config = await launch("win", "lin", {
			"cssMedia:colorGamut": "p3",
			"cssMedia:dynamicRange": "high",
		});
		expect(config["cssMedia:colorGamut"]).toBe("p3");
		expect(config["cssMedia:dynamicRange"]).toBe("high");
	});
});

describe("screen orientation", () => {
	it("a landscape screen is landscape-primary at angle zero", async () => {
		const config = await launch("win", "lin", {
			"screen.width": 1920,
			"screen.height": 1080,
		});
		expect(config["screen:orientation"]).toBe("landscape-primary");
		expect(config["screen:orientationAngle"]).toBe(0);
	});

	it.each([
		[[1080, 1920], "portrait-primary"],
		[[1080, 1080], "landscape-primary"],
	])("is derived from the screen %j", (size, want) => {
		const config: Record<string, any> = {
			"screen.width": size[0],
			"screen.height": size[1],
		};
		utils.setHostHidingKeys(config, "win", "lin");
		expect(config["screen:orientation"]).toBe(want);
	});

	it("a caller's orientation is kept", async () => {
		const config = await launch("win", "lin", {
			"screen:orientation": "landscape-secondary",
			"screen:orientationAngle": 180,
		});
		expect(config["screen:orientation"]).toBe("landscape-secondary");
		expect(config["screen:orientationAngle"]).toBe(180);
	});
});

describe("decoders", () => {
	it.each([
		["win", "lin", "probably"],
		["mac", "lin", "probably"],
		["lin", "mac", ""],
		["lin", "win", ""],
		["win", "mac", "probably"],
		["mac", "win", "probably"],
	] as [
		OS,
		OS,
		string,
	][])("a %s identity on a %s host claims that OS's HEVC: %j", async (identity, host, hevc) => {
		const config = await launch(identity, host);
		for (const c of HEVC) {
			expect(config[CODEC_KEYS[0]][c]).toBe(hevc);
			expect(config[CODEC_KEYS[1]][c]).toEqual({
				supported: !!hevc,
				smooth: !!hevc,
				powerEfficient: !!hevc,
			});
		}
	});

	it.each([
		"win",
		"mac",
		"lin",
	] as OS[])("a %s identity on its own host keeps the host's decoders", async (identity) => {
		const config = await launch(identity, identity);
		for (const key of CODEC_KEYS) expect(config).not.toHaveProperty(key);
	});

	it("a caller's codecs are kept", async () => {
		const config = await launch("win", "lin", {
			"mediaCapabilities:canPlayType": { av01: "probably" },
		});
		expect(config["mediaCapabilities:canPlayType"]).toEqual({
			av01: "probably",
		});
		expect(config).not.toHaveProperty("mediaCapabilities:decodingInfo");
	});
});
