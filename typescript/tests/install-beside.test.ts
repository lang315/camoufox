/**
 * An install unpacks beside its target and never deletes another's (#862).
 * Mirrors python/tests/test_install_beside.py.
 */
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import * as fs from "node:fs";
import { createRequire } from "node:module";
import * as path from "node:path";
import { pathToFileURL } from "node:url";
import AdmZip from "adm-zip";
import {
	afterAll,
	afterEach,
	beforeAll,
	beforeEach,
	expect,
	it,
	vi,
} from "vitest";
import { freshCachePerTest } from "./cache-home.js";

const TYPESCRIPT = path.resolve(import.meta.dirname, "..");
const ACTIVE = "browsers/example/156.0.1-beta.33";

freshCachePerTest("beside");
let mv: typeof import("../src/multiversion.js");
let compiled: string;
let target: string;

beforeAll(() => {
	// The other process cannot run src/ as it is, and dist/ may be older than src/.
	const parent = path.join(TYPESCRIPT, "node_modules", ".cache");
	fs.mkdirSync(parent, { recursive: true });
	compiled = fs.mkdtempSync(path.join(parent, "install-beside-"));
	const tsc = createRequire(import.meta.url).resolve("typescript/bin/tsc");
	execFileSync(process.execPath, [tsc, "--outDir", compiled], {
		cwd: TYPESCRIPT,
	});
	fs.symlinkSync(
		path.join(TYPESCRIPT, "..", "python", "src", "camoufox"),
		path.join(compiled, "data-files"),
		"junction",
	);
}, 60_000);

afterAll(() => {
	fs.rmSync(compiled, { recursive: true, force: true });
});

beforeEach(async () => {
	mv = await import("../src/multiversion.js");
	target = path.join(mv.BROWSERS_DIR, "example", "156.0.1-beta.33");
});

afterEach(() => {
	vi.doUnmock("node:fs");
});

function zip(payload: string): Buffer {
	const archive = new AdmZip();
	archive.addFile("camoufox-bin", Buffer.from(payload));
	return archive.toBuffer();
}

/** One launcher process. argv: the browser's zip, where it fails, where it waits. */
function child(): string {
	const module = (name: string) =>
		JSON.stringify(pathToFileURL(path.join(compiled, name)).href);
	return `
	import * as fs from "node:fs";
	const { installVersioned } = await import(${module("multiversion.js")});
	const { CamoufoxFetcher } = await import(${module("pkgman.js")});
	const [payload, fail, wait, replace] = process.argv.slice(1);
	const say = (text) => fs.writeSync(1, text + "\\n");

	class Fake extends CamoufoxFetcher {
		static async downloadFile(file) {
			if (wait === "download") {
				say("@paused");
				await new Promise((go) => process.stdin.once("data", go));
				process.stdin.destroy();
			}
			if (fail === "download") throw new Error("the connection dropped");
			file.write(fail === "unpack" ? "not a zip" : Buffer.from(payload, "base64"));
		}
	}
	// Skip the constructor: it would query GitHub.
	const fetcher = Object.create(Fake.prototype);
	const own = (value) => ({ value, configurable: true });
	const metadata = () => {
		// Unpacked, and killed here before version.json is written.
		if (wait === "unpack") {
			say("@paused");
			Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0);
		}
		return { version: "156.0.1", build: "beta.33" };
	};
	Object.defineProperties(fetcher, {
		githubRepo: own("example/camoufox"),
		version: own("156.0.1"),
		build: own("beta.33"),
		verstr: own("156.0.1-beta.33"),
		url: own("https://example.invalid/x.zip"),
		installedSha8: own(""),
		installedSha256: own(fail === "digest" ? "0".repeat(64) : undefined),
		_selectedVersion: own(wait === "unpack" ? { toMetadata: metadata } : null),
	});
	await installVersioned(fetcher, replace === "replace");
	say("@installed");
	`;
}

class Launcher {
	output = "";
	process: ChildProcess;
	private exited: Promise<number | null>;

	constructor(payload: string, { fail = "", wait = "", replace = false } = {}) {
		this.process = spawn(process.execPath, [
			"--input-type=module",
			"-e",
			child(),
			zip(payload).toString("base64"),
			fail,
			wait,
			replace ? "replace" : "",
		]);
		for (const stream of [this.process.stdout, this.process.stderr]) {
			stream?.on("data", (chunk) => {
				this.output += chunk;
			});
		}
		this.exited = new Promise((resolve) => this.process.on("close", resolve));
	}

	static async paused(
		payload: string,
		options: { fail?: string; wait: string },
	): Promise<Launcher> {
		const launcher = new Launcher(payload, options);
		await vi.waitFor(
			() => expect(launcher.output).toContain("@paused"),
			20_000,
		);
		return launcher;
	}

	/** Let it go on, and return whether it installed. */
	async finish(): Promise<boolean> {
		this.process.stdin?.end("\n");
		const code = await this.exited;
		expect(code === 0, this.output).toBe(this.output.includes("@installed"));
		return code === 0;
	}

	async kill(): Promise<void> {
		this.process.kill("SIGKILL");
		await this.exited;
	}
}

async function install(
	payload = "new",
	options: { replace?: boolean } = {},
): Promise<void> {
	expect(await new Launcher(payload, options).finish()).toBe(true);
}

function files(folder: string): Record<string, string> {
	if (!fs.existsSync(folder)) return {};
	return Object.fromEntries(
		fs
			.readdirSync(folder, { recursive: true, encoding: "utf-8" })
			.filter((name) => fs.statSync(path.join(folder, name)).isFile())
			.map((name) => [name, fs.readFileSync(path.join(folder, name), "hex")]),
	);
}

function expectOnlyInstall(payload: string): void {
	expect(Object.keys(files(target)).sort()).toEqual([
		"camoufox-bin",
		"version.json",
	]);
	expect(fs.readFileSync(path.join(target, "camoufox-bin"), "utf-8")).toBe(
		payload,
	);
	expect(mv.loadConfig().active_version).toBe(ACTIVE);
	expect(fs.readdirSync(mv.BROWSERS_DIR)).toEqual(["example"]);
}

/** What an older launcher that was cut off leaves. */
function leftover(): void {
	fs.mkdirSync(target, { recursive: true });
	fs.writeFileSync(path.join(target, "stale"), "half");
	fs.writeFileSync(mv.COMPAT_FLAG, "");
}

it.each([
	"download",
	"digest",
	"unpack",
])("a failed %s keeps the install another process finished", async (step) => {
	const second = await Launcher.paused("second", {
		fail: step,
		wait: "download",
	});
	await install("first");
	const installed = files(target);
	expect(await second.finish()).toBe(false);
	expect(files(target)).toEqual(installed);
	expectOnlyInstall("first");
});

it("two installs at once both succeed", async () => {
	const second = await Launcher.paused("second", { wait: "download" });
	await install("first");
	expect(await second.finish()).toBe(true);
	expectOnlyInstall("first");
});

it("an install that was killed while it unpacked is not installed", async () => {
	await (await Launcher.paused("cut off", { wait: "unpack" })).kill();
	expect(fs.existsSync(target)).toBe(false);
	expect(mv.listInstalled()).toEqual([]);
	await install();
	expect(mv.listInstalled()[0].path).toBe(target);
	expect(fs.readFileSync(path.join(target, "camoufox-bin"), "utf-8")).toBe(
		"new",
	);
});

it("a folder without version.json is replaced", async () => {
	leftover();
	await install();
	expectOnlyInstall("new");
});

it("replace installs the new build", async () => {
	await install("old");
	fs.writeFileSync(path.join(target, "stale"), "from the old build");
	await install("new", { replace: true });
	expectOnlyInstall("new");
});

it.each([
	"download",
	"digest",
	"unpack",
])("a replace whose %s fails keeps the old build", async (step) => {
	await install("old");
	const installed = files(target);
	const failing = new Launcher("new", { fail: step, replace: true });
	expect(await failing.finish()).toBe(false);
	expect(files(target)).toEqual(installed);
	expectOnlyInstall("old");
});

it("old work folders go and young ones stay", async () => {
	const [old, young] = [".fetch-old", ".fetch-young"].map((name) =>
		path.join(mv.BROWSERS_DIR, name),
	);
	for (const [folder, hours] of [
		[old, 25],
		[young, 23],
	] as const) {
		fs.mkdirSync(path.join(folder, "tree"), { recursive: true });
		const then = new Date(Date.now() - hours * 3_600_000);
		fs.utimesSync(folder, then, then);
	}
	fs.writeFileSync(mv.COMPAT_FLAG, "");
	await install();
	expect(fs.existsSync(old)).toBe(false);
	expect(fs.existsSync(young)).toBe(true);
});

/** Reload multiversion.ts with a rename that `before` sees first and `after` last. */
async function withRename(
	before: (from: string, to: string) => void,
	after: (from: string) => void = () => {},
) {
	vi.resetModules();
	vi.doMock("node:fs", async (load) => {
		const actual = await load<typeof import("node:fs")>();
		return {
			...actual,
			renameSync: (from: string, to: string) => {
				before(from, to);
				actual.renameSync(from, to);
				after(from);
			},
		};
	});
	const { installVersioned } = await import("../src/multiversion.js");
	const { CamoufoxFetcher } = await import("../src/pkgman.js");
	class Fake extends CamoufoxFetcher {
		static override async downloadFile(
			file: import("node:stream").Writable,
		): Promise<void> {
			file.write(zip("new"));
		}
	}
	const fetcher = Object.create(Fake.prototype);
	const own = (value: unknown) => ({ value, configurable: true });
	Object.defineProperties(fetcher, {
		githubRepo: own("example/camoufox"),
		version: own("156.0.1"),
		build: own("beta.33"),
		verstr: own("156.0.1-beta.33"),
		url: own("https://example.invalid/x.zip"),
		installedSha8: own(""),
		_selectedVersion: own(null),
	});
	return (replace?: boolean) => installVersioned(fetcher, replace);
}

it("an install finished just before it is moved aside is put back", async () => {
	leftover();
	const run = await withRename((from) => {
		if (from === target) {
			fs.writeFileSync(path.join(target, "version.json"), "{}");
		}
	});
	expect(await run()).toBe(true);
	expect(Object.keys(files(target)).sort()).toEqual(["stale", "version.json"]);
});

it("an install that lands while another is put back is no failure", async () => {
	leftover();
	const finish = (from: string) => {
		if (from !== target) return;
		fs.mkdirSync(target, { recursive: true });
		fs.writeFileSync(path.join(target, "version.json"), "{}");
	};
	const run = await withRename(finish, finish);
	expect(await run()).toBe(true);
	expect(Object.keys(files(target))).toEqual(["version.json"]);
	expect(fs.readdirSync(mv.BROWSERS_DIR)).toEqual(["example"]);
});

it("a leftover another process moved first is no failure", async () => {
	leftover();
	const run = await withRename((from) => {
		if (from === target) fs.rmSync(target, { recursive: true });
	});
	expect(await run()).toBe(true);
	expect(Object.keys(files(target)).sort()).toEqual([
		"camoufox-bin",
		"version.json",
	]);
});

it("a replace whose new build cannot move in puts the old one back", async () => {
	await install("old");
	const installed = files(target);
	const run = await withRename((from, to) => {
		if (path.basename(from) === "tree") {
			throw Object.assign(new Error(`EPERM: rename '${from}' -> '${to}'`), {
				code: "EPERM",
			});
		}
	});
	await expect(run(true)).rejects.toThrow("156.0.1-beta.33");
	expect(files(target)).toEqual(installed);
	expectOnlyInstall("old");
});

it.runIf(process.platform === "win32")(
	"a replace of a build in use leaves it and names its folder",
	async () => {
		await install("old");
		const installed = files(target);
		// A running browser refuses the rename as this does (winerror 32). An
		// executable alone, running from the folder, does not.
		const holder = spawn(
			process.execPath,
			["-e", "setTimeout(() => {}, 120000)"],
			{
				cwd: target,
				stdio: "ignore",
			},
		);
		const second = new Launcher("new", { replace: true });
		try {
			await new Promise((resolve) => holder.once("spawn", resolve));
			expect(await second.finish()).toBe(false);
		} finally {
			holder.kill();
			await new Promise((resolve) => holder.once("close", resolve));
		}
		expect(second.output).toContain(path.basename(target));
		expect(files(target)).toEqual(installed);
	},
);
