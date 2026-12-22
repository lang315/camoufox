/** A warning names options as a TypeScript caller writes them (#798). */
import { describe, expect, it } from "vitest";
import {
	FallbackWarning,
	LeakWarning,
	loadWarnings,
	recordWarnings,
} from "../src/warnings.js";

// A Python keyword argument: a name, "=", and a value with no space between.
const PYTHON_SYNTAX = /\w=(True|False|None|'|"|\{)/;

const warned = async (fn: () => void) =>
	(await recordWarnings(fn)).warnings.map((w) => w.message);

describe("warnings", () => {
	it("name no option in Python syntax", async () => {
		for (const [key, text] of Object.entries(loadWarnings())) {
			expect(text, key).not.toMatch(PYTHON_SYNTAX);
			expect(text, key).not.toMatch(/is_mobile|has_touch|device_scale_factor/);
		}
		const [message] = await warned(() => LeakWarning.warn("navigator", false));
		expect(message).toContain("pass `i_know_what_im_doing: true`.");
	});

	it("write each value as JavaScript does", () => {
		const w = loadWarnings();
		expect(w.geolocation).toContain('geoip: "123.45.67.89"');
		expect(w.apple_silicon_cores_x86).toContain('cpu: { arch: "x86" }');
		expect(w.gpu_software_rendering).toContain('headless: "virtual-gpu"');
		expect(w.proxy_without_geoip).toContain("`geoip: false`");
		expect(w.is_mobile).toContain("isMobile");
	});

	it("keep an interpolated error's own text", async () => {
		const [message] = await warned(() =>
			FallbackWarning.warn("x", "y", new Error("unexpected name='z'")),
		);
		expect(message).toContain("unexpected name='z'");
	});
});
