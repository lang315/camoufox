/** Port of test_context_timezone.py (#803). */
import { describe, expect, it, vi } from "vitest";

vi.mock("impit", () => ({
	Impit: class {
		async fetch() {
			const body = {
				status: "success",
				query: "203.0.113.7",
				timezone: "Europe/Paris",
				countryCode: "FR",
				lat: 48.8566,
				lon: 2.3522,
			};
			return { ok: true, status: 200, json: async () => body };
		}
	},
}));

const { MODEL } = await import("./fpgen-setup.js");
const { NewContext } = await import("../src/sync_api.js");
const { generateContextFingerprint } = await import("../src/fingerprints.js");

const PRESET = {
	navigator: {
		userAgent:
			"Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0",
		platform: "Linux x86_64",
	},
	timezone: "UTC",
};

const newContext = async (opts: Record<string, any>) => {
	const calls = { options: {} as any, script: "" };
	const browser = {
		version: () => "152.0.4",
		newContext: async (options: any) => {
			calls.options = options;
			return {
				addInitScript: async (script: string) => {
					calls.script = script;
				},
			};
		},
	};
	await NewContext(browser as any, { os: "linux", preset: PRESET, ...opts });
	return calls;
};

const expectZone = (options: any, script: string, zone: string) => {
	expect(options.timezoneId).toBe(zone);
	expect(script).toContain(`setTimezone("${zone}")`);
};

describe.skipIf(!MODEL)("a context has one zone", () => {
	it.each([
		["preset", {}, "UTC"],
		["argument", { timezone: "Europe/Paris" }, "Europe/Paris"],
		[
			"override",
			{ config_overrides: { timezone: "Asia/Tokyo" } },
			"Asia/Tokyo",
		],
	])("from the %s", (_name, opts, zone) => {
		const context = generateContextFingerprint({ preset: PRESET, ...opts });
		expectZone(context.context_options, context.init_script, zone as string);
	});

	it("from the caller's timezoneId", async () => {
		const calls = await newContext({ timezoneId: "Europe/Paris" });
		expectZone(calls.options, calls.script, "Europe/Paris");
	});

	it("from the proxy's exit", async () => {
		const calls = await newContext({
			proxy: { server: "http://proxy.example.com:8080" },
		});
		expectZone(calls.options, calls.script, "Europe/Paris");
	});
});
