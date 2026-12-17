/**
 * launchOptions() returns Playwright's camelCase keys and spreads the caller's
 * unrecognised options after them (#759). A passthrough key that names one of
 * those keys would replace the launcher's value unchecked.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { isolateLaunch, quietly, restoreDeps, utils } from "./launch-host.js";

beforeEach(isolateLaunch);
afterEach(restoreDeps);

const launch = (extra: Record<string, any>) =>
	quietly(() => utils.launchOptions({ os: "linux", ...extra } as any));

describe("a passthrough key that collides with a returned key", () => {
	it.each([
		[
			"firefoxUserPrefs",
			{ "layout.css.devPixelsPerPx": "-1" },
			"firefox_user_prefs",
		],
		["executablePath", "/somewhere/else", "executable_path"],
	])("%s is refused", async (key, value, option) => {
		await expect(launch({ [key]: value })).rejects.toThrow(
			new RegExp(`${key}.*${option}`),
		);
	});

	it("does not refuse a key that only the prototype chain has", async () => {
		const options = await launch({ constructor: "kept", toString: 1 });
		expect(Object.hasOwn(options, "constructor")).toBe(true);
	});

	it("leaves the snake_case option and other passthrough keys alone", async () => {
		const options = await launch({
			firefox_user_prefs: { "a.b": 1 },
			timeout: 5000,
		});
		expect(options.firefoxUserPrefs["a.b"]).toBe(1);
		expect(options.timeout).toBe(5000);
	});
});
