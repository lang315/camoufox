/**
 * headless: "virtual" where /tmp/.X11-unix is read-only (#833). Only under
 * ci/readonly_x11.sh, which tests.yml runs it in:
 *
 *   CAMOUFOX_EXECUTABLE=... ci/readonly_x11.sh pnpm exec vitest run tests/readonly-x11.test.ts
 */
import { execFileSync } from "node:child_process";
import * as path from "node:path";
import { inflateSync } from "node:zlib";
import { describe, expect, it } from "vitest";
import { type GpuDevice, GpuDisplay } from "../src/gpudisplay.js";
import { Camoufox } from "../src/sync_api.js";

/** RGB of the top left pixel: every PNG filter leaves it as stored. */
function firstPixel(png: Buffer): number[] {
	const data: Buffer[] = [];
	for (let at = 8; at < png.length; at += png.readUInt32BE(at) + 12) {
		if (png.toString("ascii", at + 4, at + 8) === "IDAT") {
			data.push(png.subarray(at + 8, at + 8 + png.readUInt32BE(at)));
		}
	}
	return [...inflateSync(Buffer.concat(data)).subarray(1, 4)];
}

describe.runIf(process.env.CAMOUFOX_READONLY_X11)(
	"a read-only socket folder",
	() => {
		it("draws on its own display and leaves :0 alone", {
			timeout: 180_000,
		}, async () => {
			// virtual-gpu refuses the mount before it looks at its GPU.
			await expect(new GpuDisplay({} as GpuDevice).get()).rejects.toThrow(
				"read-only mount",
			);
			const browser: any = await Camoufox({
				executable_path: process.env.CAMOUFOX_EXECUTABLE,
				headless: "virtual",
				os: "linux",
				i_know_what_im_doing: true,
			});
			try {
				const page = await browser.newPage();
				await page.setContent('<body style="background:#f00">');
				expect(firstPixel(await page.screenshot())).toEqual([255, 0, 0]);
				execFileSync(
					path.join(import.meta.dirname, "../../ci/readonly_x11.sh"),
					["check"],
				);
			} finally {
				await browser.close();
			}
		});
	},
);
