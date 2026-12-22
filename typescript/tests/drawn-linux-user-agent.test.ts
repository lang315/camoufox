/** Port of test_drawn_linux_user_agent.py (#800). */
import { afterEach, describe, expect, it } from "vitest";
import {
	configOf,
	HOME,
	quietly,
	restoreDeps,
	stubHost,
	utils,
} from "./launch-host.js";

// Imported after launch-host, which has to set the cache directory first.
const { MODEL } = await import("./fpgen-setup.js");
const { generateContextFingerprint, generateFingerprint } = await import(
	"../src/fingerprints.js"
);

const UBUNTU = "(X11; Ubuntu; Linux x86_64; rv:";
const MOZILLA =
	"Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0";
const PRESET = {
	navigator: { userAgent: MOZILLA, platform: "Linux x86_64" },
};

afterEach(() => restoreDeps());

const launched = async (opts: Record<string, any> = {}) => {
	stubHost();
	utils.utilsDeps.addDefaultAddons = async () => undefined;
	return configOf(
		await quietly(() =>
			utils.launchOptions({
				os: "linux",
				headless: true,
				env: { HOME },
				i_know_what_im_doing: true,
				...opts,
			}),
		),
	);
};

describe.skipIf(!MODEL)("a drawn Linux identity is Ubuntu's Firefox", () => {
	it("at launch", async () => {
		const config = await launched();
		expect(config["navigator.userAgent"]).toContain(UBUNTU);
		expect(config["navigator.appVersion"]).toBe("5.0 (X11; Ubuntu)");
		expect(config["navigator.oscpu"]).toBe("Linux x86_64");
		expect(config["navigator.platform"]).toBe("Linux x86_64");
	});

	it("in a context", () => {
		const context = generateContextFingerprint({ os: "linux" });
		const ua = context.context_options.userAgent as string;
		expect(ua).toContain(UBUNTU);
		expect(context.init_script).toContain(
			`setNavigatorUserAgent(${JSON.stringify(ua)})`,
		);
		expect(context.init_script).toContain(
			'setNavigatorAppVersion("5.0 (X11; Ubuntu)")',
		);
	});

	it("keeps a user agent it did not draw", async () => {
		const saved = generateFingerprint({ os: "linux" }) as any;
		saved.navigator.userAgent = MOZILLA;
		for (const opts of [
			{ config: { "navigator.userAgent": MOZILLA } },
			{ fingerprint_preset: PRESET },
			{ fingerprint: saved },
		]) {
			expect((await launched(opts))["navigator.userAgent"]).not.toContain(
				"Ubuntu",
			);
		}
		for (const opts of [
			{ preset: PRESET },
			{ config_overrides: { "navigator.userAgent": MOZILLA } },
		]) {
			const context = generateContextFingerprint({ os: "linux", ...opts });
			expect(context.context_options.userAgent).not.toContain("Ubuntu");
		}
	});

	it("keeps a caller's appVersion", async () => {
		const config = await launched({
			config: { "navigator.appVersion": "5.0 (X11)" },
		});
		expect(config["navigator.appVersion"]).toBe("5.0 (X11)");
	});
});
