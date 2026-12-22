/** A warning names options as a TypeScript caller writes them (#798). */
import { describe, expect, it } from "vitest";
import {
	LeakWarning,
	loadWarnings,
	recordWarnings,
	warn,
} from "../src/warnings.js";

// A Python keyword argument: a name, "=", and a value with no space between.
const PYTHON_SYNTAX = /\w=(True|False|None|'|"|\{)/;

const warned = async (fn: () => void) =>
	(await recordWarnings(fn)).warnings.map((w) => w.message);

describe("warnings", () => {
	it("name no option in Python syntax", async () => {
		const messages = await warned(() => {
			for (const key of Object.keys(loadWarnings())) warn(loadWarnings()[key]);
			LeakWarning.warn("navigator", false);
		});
		for (const message of messages) expect(message).not.toMatch(PYTHON_SYNTAX);
		expect(messages.at(-1)).toContain("pass `i_know_what_im_doing: true`.");
	});

	it("write each value as JavaScript does", async () => {
		const messages = await warned(() =>
			warn(
				`geoip='123.45.67.89', cpu={'arch': 'x86'}, headless="virtual-gpu", \`geoip=False\``,
			),
		);
		expect(messages).toEqual([
			'geoip: "123.45.67.89", cpu: { arch: "x86" }, headless: "virtual-gpu", `geoip: false`',
		]);
	});
});
