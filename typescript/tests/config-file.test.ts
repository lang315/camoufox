/**
 * config.json keeps the user's choice while other launches use the cache (#858).
 * Mirrors python/tests/test_config_file.py, without the lock.
 */
import { execFileSync, spawn } from "node:child_process";
import * as fs from "node:fs";
import { createRequire } from "node:module";
import * as path from "node:path";
import { pathToFileURL } from "node:url";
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

const BUILD = "browsers/lang315/156.0.1-beta.33";
const TYPESCRIPT = path.resolve(import.meta.dirname, "..");

freshCachePerTest("config");
let mv: typeof import("../src/multiversion.js");
let compiled: string;

beforeAll(() => {
	// The other process cannot run src/ as it is, and dist/ may be older than src/.
	const parent = path.join(TYPESCRIPT, "node_modules", ".cache");
	fs.mkdirSync(parent, { recursive: true });
	compiled = fs.mkdtempSync(path.join(parent, "config-file-"));
	const tsc = createRequire(import.meta.url).resolve("typescript/bin/tsc");
	execFileSync(process.execPath, [tsc, "--outDir", compiled], {
		cwd: TYPESCRIPT,
	});
	fs.symlinkSync(
		path.join(TYPESCRIPT, "..", "python", "src", "camoufox"),
		path.join(compiled, "data-files"),
		"junction",
	);
});

afterAll(() => {
	fs.rmSync(compiled, { recursive: true, force: true });
});

beforeEach(async () => {
	mv = await import("../src/multiversion.js");
});

afterEach(() => {
	vi.doUnmock("node:fs");
	vi.doUnmock("../src/paths.js");
	vi.restoreAllMocks();
});

function install(): string {
	const dir = path.join(mv.BROWSERS_DIR, "lang315", "156.0.1-beta.33");
	fs.mkdirSync(dir, { recursive: true });
	fs.writeFileSync(
		path.join(dir, "version.json"),
		'{"version": "156.0.1", "build": "beta.33"}',
	);
	fs.writeFileSync(mv.COMPAT_FLAG, "");
	return dir;
}

it("a choice survives a launch that reads it while it is saved", async () => {
	const dir = install();
	const multiversion = pathToFileURL(path.join(compiled, "multiversion.js"));
	// `camoufox set` in a loop. It says so when a launch has dropped its choice.
	const child = spawn(
		process.execPath,
		[
			"--input-type=module",
			"-e",
			`const mv = await import(${JSON.stringify(multiversion.href)});
			for (let i = 0; ; i++) {
				mv.updateConfig((config) => {
					if (i && !config.pinned) { console.log("lost at", i); process.exit(1); }
					Object.assign(config, {
						channel: "lang315/stable",
						pinned: "156.0.1-beta.33",
						active_version: ${JSON.stringify(BUILD)},
						filler: "x".repeat(i % 2000),
					});
				});
				if (!i) console.log("ready", mv.CONFIG_FILE);
			}`,
		],
		{ stdio: ["ignore", "pipe", "inherit"] },
	);
	let output = "";
	child.stdout.on("data", (chunk) => {
		output += chunk;
	});
	const exited = new Promise((resolve) => child.on("exit", resolve));
	try {
		await vi.waitFor(() => expect(output).toContain("\n"), 20_000);
		expect(output).toBe(`ready ${mv.CONFIG_FILE}\n`);
		const end = Date.now() + 3000;
		let launches = 0;
		while (Date.now() < end) {
			expect(mv.getActivePath()).toBe(dir);
			expect(mv.loadConfig().pinned, `launch ${launches}`).toBe(
				"156.0.1-beta.33",
			);
			if (++launches % 100 === 0) await new Promise(setImmediate);
		}
		expect(output).not.toContain("lost");
		expect(child.exitCode).toBeNull();
	} finally {
		child.kill();
		await exited;
	}
});

it("a choice made before the first install survives the launch", async () => {
	mv.updateConfig((config) => {
		config.channel = "lang315/prerelease";
	});
	const { camoufoxPath } = await import("../src/pkgman.js");
	expect(() => camoufoxPath()).toThrow("lang315/prerelease is not installed");
	expect(mv.loadConfig()).toEqual({ channel: "lang315/prerelease" });
});

it("unknown keys and the format stay, and no temporary file does", () => {
	install();
	const config = (active: string) =>
		`{\n  "later": {\n    "é": [\n      1.5,\n      null\n    ]\n  },\n  "active_version": "${active}"\n}`;
	fs.writeFileSync(mv.CONFIG_FILE, config("old"));
	mv.setActive(BUILD);
	expect(fs.readFileSync(mv.CONFIG_FILE, "utf-8")).toBe(config(BUILD));
	expect(fs.readdirSync(path.dirname(mv.CONFIG_FILE)).sort()).toEqual([
		".0.5_FLAG",
		"browsers",
		"config.json",
	]);
});

it("a launch with nothing to record writes nothing", () => {
	const dir = install();
	fs.writeFileSync(mv.CONFIG_FILE, `{"active_version": "${BUILD}"}`);
	const cache = path.dirname(mv.CONFIG_FILE);
	fs.chmodSync(cache, 0o555);
	try {
		expect(mv.getActivePath()).toBe(dir);
	} finally {
		fs.chmodSync(cache, 0o755);
	}
	expect(fs.readFileSync(mv.CONFIG_FILE, "utf-8")).toBe(
		`{"active_version": "${BUILD}"}`,
	);
});

it.each([
	"",
	'{"channel": "lang3',
	"[1]",
	"null",
])("a file that holds no object is empty: %j", (content) => {
	install();
	fs.writeFileSync(mv.CONFIG_FILE, content);
	expect(mv.loadConfig()).toEqual({});
});

/** Reload multiversion.ts as on Windows, with fs functions that fail first. */
async function onWindows(
	fail: Partial<Record<"readFileSync" | "renameSync", [string, number]>>,
) {
	vi.resetModules();
	vi.doMock("../src/paths.js", async (load) => ({
		...(await load<typeof import("../src/paths.js")>()),
		OS_NAME: "win",
	}));
	vi.doMock("node:fs", async (load) => {
		const actual = await load<typeof import("node:fs")>();
		const failing = Object.fromEntries(
			Object.entries(fail).map(([name, [code, times]]) => [
				name,
				(...args: unknown[]) => {
					const file = String(args[name === "renameSync" ? 1 : 0]);
					if (file.endsWith("config.json") && times-- > 0) {
						throw Object.assign(new Error(`${code}: ${file}`), { code });
					}
					return (actual as any)[name](...args);
				},
			]),
		);
		return { ...actual, ...failing };
	});
	return import("../src/multiversion.js");
}

it.each([
	"EPERM",
	"EACCES",
	"EBUSY",
	"ENOENT",
])("a read that fails for a moment on Windows goes through: %s", async (code) => {
	mv.setActive(BUILD);
	const windows = await onWindows({ readFileSync: [code, 3] });
	expect(windows.loadConfig()).toEqual({ active_version: BUILD });
});

it("a rename refused for a moment on Windows goes through", async () => {
	mv.setActive("old");
	const windows = await onWindows({ renameSync: ["EPERM", 3] });
	windows.setActive(BUILD);
	expect(windows.loadConfig()).toEqual({ active_version: BUILD });
});

it("a refused read is an error, not an empty config", async () => {
	mv.setActive(BUILD);
	const windows = await onWindows({ readFileSync: ["EPERM", 1e9] });
	expect(() => windows.getActivePath()).toThrow("EPERM");
	expect(() => windows.setActive("other")).toThrow("EPERM");
	expect(mv.loadConfig()).toEqual({ active_version: BUILD });
});

it("a launch waits neither in an empty cache nor for a missing repo cache", async () => {
	let waits = 0;
	const windows = await onWindows({});
	const wait = vi.spyOn(Atomics, "wait").mockImplementation(() => {
		waits++;
		return "timed-out";
	});
	expect(windows.getActivePath()).toBeNull();
	windows.setActive(BUILD);
	expect(windows.loadRepoCache()).toEqual({});
	expect(waits).toBe(0);
	wait.mockRestore();
});

it("removing a build moves active_version with Windows separators", async () => {
	const dir = install();
	mv.setActive(BUILD);
	vi.resetModules();
	vi.doMock("node:path", async (load) => {
		const actual = await load<typeof import("node:path")>();
		return {
			...actual,
			sep: "\\",
			relative: (from: string, to: string) =>
				actual.relative(from, to).split(actual.sep).join("\\"),
		};
	});
	vi.spyOn(process.stdout, "write").mockImplementation(() => true);
	try {
		const windows = await import("../src/multiversion.js");
		windows.removeVersion(dir);
	} finally {
		vi.doUnmock("node:path");
	}
	expect(mv.loadConfig()).toEqual({ active_version: null });
});

/**
 * Reload multiversion.ts so that another launch sets active_version after the
 * first `reads` reads of config.json. `count` says how many there were.
 */
async function userChoosesMeanwhile(reads: number, active: string) {
	let count = 0;
	// Without a file, Windows reads more than once per load.
	if (!fs.existsSync(mv.CONFIG_FILE)) fs.writeFileSync(mv.CONFIG_FILE, "{}");
	vi.resetModules();
	vi.doMock("node:fs", async (load) => {
		const actual = await load<typeof import("node:fs")>();
		return {
			...actual,
			readFileSync: (...args: unknown[]) => {
				const isConfig = args[0] === mv.CONFIG_FILE;
				if (isConfig && count++ === reads) {
					actual.writeFileSync(
						mv.CONFIG_FILE,
						JSON.stringify({ active_version: active }),
					);
				}
				return (actual as any).readFileSync(...args);
			},
		};
	});
	vi.spyOn(process.stdout, "write").mockImplementation(() => true);
	const multiversion = await import("../src/multiversion.js");
	return { multiversion, count: () => count };
}

it("a choice made while a launch decides wins", async () => {
	install();
	const chosen = path.join(mv.BROWSERS_DIR, "lang315", "1.0-b.1");
	fs.mkdirSync(chosen);
	fs.writeFileSync(
		path.join(chosen, "version.json"),
		'{"version": "1.0", "build": "b.1"}',
	);
	const active = "browsers/lang315/1.0-b.1";
	const launch = await userChoosesMeanwhile(1, active);
	expect(launch.multiversion.getActivePath()).toBe(chosen);
	expect(launch.count()).toBe(2);
	expect(mv.loadConfig()).toEqual({ active_version: active });
});

it("an installed build does not replace one activated meanwhile", async () => {
	const dir = install();
	const repo = path.join(mv.BROWSERS_DIR, "example");
	fs.renameSync(path.dirname(dir), repo);
	const fetcher = {
		githubRepo: "example/camoufox",
		version: "156.0.1",
		build: "beta.33",
		verstr: "156.0.1-beta.33",
		installedSha8: "",
	} as import("../src/pkgman.js").CamoufoxFetcher;
	const launch = await userChoosesMeanwhile(2, "other");
	expect(await launch.multiversion.installVersioned(fetcher)).toBe(false);
	expect(launch.count()).toBe(3);
	expect(mv.loadConfig()).toEqual({ active_version: "other" });
});

it("removing a build keeps one activated meanwhile", async () => {
	const dir = install();
	mv.setActive(BUILD);
	const launch = await userChoosesMeanwhile(1, "other");
	launch.multiversion.removeVersion(dir);
	expect(launch.count()).toBe(2);
	expect(mv.loadConfig()).toEqual({ active_version: "other" });
});

it("a launch ignores a repo cache it cannot read", async () => {
	fs.mkdirSync(mv.REPO_CACHE_FILE, { recursive: true }); // a read of a folder fails for every user
	expect(() => mv.loadRepoCache()).toThrow();
	const { warnIfPackageOutdated } = await import("../src/pkgman.js");
	warnIfPackageOutdated();
});

// Windows has no umask, and does not replace a file that a process has open.
it.skipIf(process.platform === "win32")(
	"a save replaces the file, readable by every user whatever the umask",
	() => {
		mv.setActive("old");
		const before = fs.readFileSync(mv.CONFIG_FILE, "utf-8");
		const reader = fs.openSync(mv.CONFIG_FILE, "r");
		const umask = process.umask(0o077);
		try {
			mv.setActive(BUILD);
			mv.saveRepoCache({});
			expect(fs.readFileSync(reader, "utf-8")).toBe(before);
		} finally {
			process.umask(umask);
			fs.closeSync(reader);
		}
		expect(mv.loadConfig()).toEqual({ active_version: BUILD });
		for (const file of [mv.CONFIG_FILE, mv.REPO_CACHE_FILE]) {
			expect(fs.statSync(file).mode & 0o777).toBe(0o644);
		}
	},
);
