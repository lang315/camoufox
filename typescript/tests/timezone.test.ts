/**
 * A zone ICU cannot load crashes the browser without naming the value, so the
 * launcher refuses it before launch. Port of python/tests/test_timezone.py.
 */
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { InvalidPropertyType } from "../src/exceptions.js";
import {
	fromPreset,
	generateContextFingerprint,
	getRandomPreset,
} from "../src/fingerprints.js";
import { validateConfig } from "../src/utils.js";
import "./fpgen-setup.js";

// validateConfig reads properties.json from beside the executable.
const EXECUTABLE = path.resolve(
	path.dirname(fileURLToPath(import.meta.url)),
	"../../browser/settings/camoufox",
);

const message = (zone: string) =>
	`Invalid timezone '${zone}': expected an IANA name, spelled exactly, such as 'Europe/Paris' or 'UTC'.`;

describe("launch config", () => {
	it.each([
		"Mars/Olympus_Mons",
		"europe/paris",
		"GMT+24",
		"",
	])("refuses %j", (zone) => {
		const run = () => validateConfig({ timezone: zone }, EXECUTABLE);
		expect(run).toThrow(InvalidPropertyType);
		expect(run).toThrow(message(zone));
	});

	it.each(["Europe/Paris", "UTC", "GMT+5:30", "gmt-03"])("takes %j", (zone) => {
		expect(() => validateConfig({ timezone: zone }, EXECUTABLE)).not.toThrow();
	});
});

const contexts = {
	argument: (zone: string) =>
		generateContextFingerprint({ os: "linux", timezone: zone }),
	override: (zone: string) =>
		generateContextFingerprint({
			os: "linux",
			config_overrides: { timezone: zone },
		}),
	preset: (zone: string) =>
		generateContextFingerprint({
			preset: { ...getRandomPreset("linux")!, timezone: zone },
		}),
};

describe.each(Object.entries(contexts))("a context's %s zone", (_, context) => {
	it.each(["Mars/Olympus_Mons", "europe/paris"])("refuses %j", (zone) => {
		expect(() => context(zone)).toThrow(message(zone));
	});

	it.each(["Europe/Paris", "UTC", "GMT+5:30"])("takes %j", (zone) => {
		const fp = context(zone);
		expect(fp.context_options.timezoneId).toBe(zone);
		expect(fp.init_script).toContain(`w.setTimezone("${zone}")`);
	});

	// The browser would crash on it, so it must not reach the browser.
	it("claims none when empty", () => {
		const fp = context("");
		expect(fp.context_options).not.toHaveProperty("timezoneId");
		expect(fp.init_script).not.toContain("w.setTimezone(");
	});
});

it.each([
	{ timezone: "Europe/Paris" },
	{ config_overrides: { timezone: "Europe/Paris" } },
])("a preset's unknown zone does not matter once %j replaces it", (opts) => {
	const fp = generateContextFingerprint({
		preset: { ...getRandomPreset("linux")!, timezone: "Mars/Olympus_Mons" },
		...opts,
	});
	expect(fp.context_options.timezoneId).toBe("Europe/Paris");
	expect(fp.init_script).not.toContain("Mars/Olympus_Mons");
});

it("an empty zone in a launch preset claims none", () => {
	const config = fromPreset({ ...getRandomPreset("linux")!, timezone: "" });
	expect(config).not.toHaveProperty("timezone");
});
