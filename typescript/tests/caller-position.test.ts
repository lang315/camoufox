/**
 * #793: under geoip, the caller's coordinates win, and one coordinate alone is
 * refused. The port of python/tests/test_geoip_merge.py's cases.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
	BUNDLE_EXE,
	configOf,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

const deps = utils.utilsDeps;
const lookup = vi.fn();

beforeEach(() => {
	stubHost();
	lookup.mockReset();
	lookup.mockImplementation(async () => ({
		asConfig: () => ({
			timezone: "America/Chicago",
			"geolocation:latitude": 33.4,
			"geolocation:longitude": -112,
			"geolocation:accuracy": 50,
		}),
		timezone: "America/Chicago",
		territory: "US",
	}));
	deps.getGeolocation = lookup;
	deps.publicIp = vi.fn(async () => {
		lookup();
		return "203.0.113.7";
	});
	deps.publicIpv6 = async () => null;
});
afterEach(restoreDeps);

const launch = async (extra: Record<string, any>) =>
	configOf(
		await utils.launchOptions({
			os: "linux",
			headless: true,
			i_know_what_im_doing: true,
			executable_path: BUNDLE_EXE,
			...extra,
		}),
	);

it("keeps the caller's coordinates under geoip", async () => {
	const c = await launch({
		geoip: "203.0.113.7",
		config: { "geolocation:latitude": 0, "geolocation:longitude": 10 },
	});

	expect([c["geolocation:latitude"], c["geolocation:longitude"]]).toEqual([
		0, 10,
	]);
	expect(c["geolocation:accuracy"]).toBeUndefined();
	expect(c.timezone).toBe("America/Chicago");
});

describe.each([
	["geolocation:latitude", "geolocation:longitude"],
	["geolocation:longitude", "geolocation:latitude"],
])("only %s set", (key, missing) => {
	it.each([
		[{ geoip: true }],
		[{ geoip: "203.0.113.7" }],
		[{ proxy: { server: "http://proxy.example:8080" } }],
	])("fails before any lookup under %j", async (how) => {
		const failed = launch({ config: { [key]: 1 }, ...how });

		await expect(failed).rejects.toMatchObject({ name: "InvalidPropertyType" });
		await expect(failed).rejects.toThrow(missing);
		expect(lookup).not.toHaveBeenCalled();
	});

	it("launches without geoip", async () => {
		const c = await launch({ config: { [key]: 1 }, geoip: false });

		expect(c[key]).toBe(1);
	});
});
