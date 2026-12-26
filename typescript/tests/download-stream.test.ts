/**
 * The browser download writes through a file stream. A failed write (disk
 * full) must come back as an ordinary rejection that installVersioned() cleans
 * up after -- an 'error' event with no listener kills the process instead --
 * and a slow disk must hold the download back rather than queue it in memory.
 */
import * as fs from "node:fs";
import * as net from "node:net";
import * as path from "node:path";
import { Writable } from "node:stream";
import { afterEach, expect, it, vi } from "vitest";
import { freshCachePerTest } from "./cache-home.js";

freshCachePerTest("dl");

afterEach(() => {
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

it("a failed write rejects, and the partial install is removed", async () => {
	const { installVersioned, BROWSERS_DIR } = await import(
		"../src/multiversion.js"
	);
	const { CamoufoxFetcher } = await import("../src/pkgman.js");

	class DiskFull extends CamoufoxFetcher {
		static override async downloadFile(file: Writable): Promise<void> {
			file.write(Buffer.alloc(1024));
			file.destroy(
				Object.assign(new Error("ENOSPC: no space left"), { code: "ENOSPC" }),
			);
			await new Promise((r) => setTimeout(r, 20));
		}
	}
	// Skip the constructor: it would query GitHub.
	const fetcher = Object.create(DiskFull.prototype);
	const own = (value: unknown) => ({ value, configurable: true });
	Object.defineProperties(fetcher, {
		githubRepo: own("example/camoufox"),
		version: own("152.0.4"),
		build: own("beta.99"),
		verstr: own("152.0.4-beta.99"),
		url: own("https://example.invalid/camoufox.zip"),
		_selectedVersion: own(null),
	});

	await expect(installVersioned(fetcher)).rejects.toThrow(/ENOSPC/);
	expect(
		fs.existsSync(path.join(BROWSERS_DIR, "example", "152.0.4-beta.99")),
	).toBe(false);
	expect(fs.readdirSync(BROWSERS_DIR)).toEqual([]);
});

it("a second launch during the first install keeps it (#860)", async () => {
	const { installVersioned, BROWSERS_DIR } = await import(
		"../src/multiversion.js"
	);
	const { CamoufoxFetcher, camoufoxPath } = await import("../src/pkgman.js");
	const folder = path.join(BROWSERS_DIR, "example", "152.0.4-beta.99");
	const work = () => fs.readdirSync(BROWSERS_DIR).length;
	const seen: number[] = [];
	const notInstalled = () =>
		expect(() => camoufoxPath()).toThrow("not installed");

	class Interrupted extends CamoufoxFetcher {
		static override async downloadFile(): Promise<void> {
			seen.push(work());
			notInstalled(); // the second launch
			seen.push(work());
			throw new Error("enough");
		}
	}
	const fetcher = Object.create(Interrupted.prototype);
	const own = (value: unknown) => ({ value, configurable: true });
	Object.defineProperties(fetcher, {
		githubRepo: own("example/camoufox"),
		version: own("152.0.4"),
		build: own("beta.99"),
		verstr: own("152.0.4-beta.99"),
		url: own("https://example.invalid/camoufox.zip"),
		_selectedVersion: own(null),
	});

	await expect(installVersioned(fetcher)).rejects.toThrow("enough");
	expect(seen).toEqual([1, 1]);

	// One that was killed leaves its folder. It is no install: the next one runs.
	fs.mkdirSync(folder, { recursive: true });
	fs.writeFileSync(path.join(folder, "camoufox-bin"), "half");
	notInstalled();
	await expect(installVersioned(fetcher)).rejects.toThrow("enough");
	expect(seen).toHaveLength(4);
});

it("waits for a slow stream to drain instead of queueing the download", async () => {
	const { webdl } = await import("../src/pkgman.js");
	const chunks = 64;
	const size = 1024;
	vi.stubGlobal(
		"fetch",
		async () =>
			new Response(
				new ReadableStream({
					start(controller) {
						for (let i = 0; i < chunks; i++)
							controller.enqueue(new Uint8Array(size));
						controller.close();
					},
				}),
				{ headers: { "content-length": String(chunks * size) } },
			),
	);
	let peak = 0;
	let received = 0;
	const slow: Writable = new Writable({
		highWaterMark: size,
		write(chunk, _enc, done) {
			received += chunk.length;
			setTimeout(() => {
				// What is still queued behind this chunk once the disk catches up.
				peak = Math.max(peak, slow.writableLength);
				done();
			}, 2);
		},
	});
	await webdl("https://example.invalid/x.zip", "x", false, slow, {
		progressCallback: () => {},
	});
	await new Promise<void>((r) => slow.end(r));
	expect(received).toBe(chunks * size);
	// Without waiting for 'drain' all 64 KiB sit in the stream's buffer.
	expect(peak).toBeLessThanOrEqual(2 * size);
});

it("a network failure names the URL and its cause", async () => {
	// Node's own error is only "fetch failed".
	const { webdl } = await import("../src/pkgman.js");
	// A port that was just free, so nothing is listening on it.
	const server = net.createServer();
	await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
	const { port } = server.address() as net.AddressInfo;
	await new Promise((resolve) => server.close(resolve));
	const url = `http://127.0.0.1:${port}/geoip.zip`;
	// Node's real refusal, served again on every retry so the retry delays
	// (75 s in all) can run on fake timers.
	const refused = await fetch(url).catch((error: unknown) => error);
	const fetchMock = vi.fn().mockRejectedValue(refused);
	vi.stubGlobal("fetch", fetchMock);
	vi.useFakeTimers();
	const outcome = webdl(url, "x", false).then(
		() => "resolved",
		(error: Error) => error.message,
	);
	await vi.advanceTimersByTimeAsync(75_000);
	expect(await outcome).toContain(
		`Could not download ${url}: fetch failed (ECONNREFUSED`,
	);
	expect(fetchMock).toHaveBeenCalledTimes(5);
});

/** A fetch() answered by `head`, erroring as fetch() does when aborted. */
function stubFetch(head: (signal: AbortSignal) => Promise<Response>): void {
	vi.stubGlobal("fetch", (_url: string, init: RequestInit) =>
		head(init.signal as AbortSignal),
	);
}

/** Rejects when `signal` aborts, never otherwise. */
const silence = (signal: AbortSignal | undefined) =>
	new Promise<never>((_, reject) => {
		signal?.addEventListener("abort", () => reject(signal.reason));
	});

it.each([
	"no response",
	"headers and no body",
	"a body that stops",
])("fails a download with %s", async (stall) => {
	const { webdl } = await import("../src/pkgman.js");
	stubFetch(async (signal) => {
		if (stall === "no response") return silence(signal);
		return new Response(
			new ReadableStream({
				start(controller) {
					if (stall === "a body that stops") {
						controller.enqueue(new Uint8Array(10));
					}
					signal?.addEventListener("abort", () =>
						controller.error(signal.reason),
					);
				},
			}),
		);
	});
	vi.useFakeTimers();
	let failed: string | undefined;
	webdl("https://example.invalid/geoip.mmdb", "x", false).catch(
		(error: Error) => {
			failed = error.message;
		},
	);
	await vi.advanceTimersByTimeAsync(30_000);
	expect(failed).toContain("no data for 30 s");
});

it("does not cut a slow download that keeps arriving", async () => {
	const { webdl } = await import("../src/pkgman.js");
	stubFetch(async (signal) => {
		let sent = 0;
		return new Response(
			new ReadableStream({
				pull: (controller) =>
					new Promise<void>((resolve) => {
						setTimeout(() => {
							if (signal?.aborted) controller.error(signal.reason);
							else if (sent++ < 5) controller.enqueue(new Uint8Array(1));
							else controller.close();
							resolve();
						}, 20_000);
					}),
			}),
		);
	});
	vi.useFakeTimers();
	const done = webdl("https://example.invalid/geoip.mmdb", "x", false);
	// Two minutes in all, never 30 s without a byte
	await vi.advanceTimersByTimeAsync(120_000);
	expect((await done).length).toBe(5);
});

it("keeps the caller's own bound on a request that is not a download", async () => {
	const { RepoConfig, taggedVersions } = await import("../src/pkgman.js");
	let signal: AbortSignal | null | undefined;
	vi.stubGlobal("fetch", async (_url: string, init: RequestInit) => {
		signal = init.signal;
		return new Response("", { status: 404 });
	});
	await taggedVersions(RepoConfig.getDefault(), "v1-beta.1");
	expect(signal).toBeInstanceOf(AbortSignal);
});
