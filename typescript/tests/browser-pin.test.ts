/**
 * Mirrors python/tests/test_browser_pin.py: a released library runs the
 * browser it was released with, and nothing else by default.
 *
 * INSTALL_DIR is computed at import, so every test gets a fresh cache
 * directory (cache-home.ts) and re-imports the modules.
 */
import * as fs from "node:fs";
import * as path from "node:path";
import AdmZip from "adm-zip";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { freshCachePerTest } from "./cache-home.js";

const PIN = {
	tag: "v156.0.1-beta.33",
	repo: "daijro/camoufox",
	repo_name: "Official",
	version: "156.0.1",
	build: "beta.33",
};

const cacheRoot = freshCachePerTest("pin");
let tmp: string;

beforeEach(() => {
	tmp = cacheRoot();
});

afterEach(() => {
	vi.restoreAllMocks();
});

async function setup(opts: {
	pin: object;
	installed: string[];
	config: Record<string, string>;
}) {
	const pinMod = await import("../src/browser-pin.js");
	const pkgman = await import("../src/pkgman.js");
	const multiversion = await import("../src/multiversion.js");
	const exc = await import("../src/exceptions.js");
	const root = (await import("../src/paths.js")).INSTALL_DIR;
	fs.mkdirSync(root, { recursive: true });
	fs.writeFileSync(path.join(root, ".0.5_FLAG"), "");
	fs.writeFileSync(path.join(root, "repo_cache.json"), "{}");
	fs.writeFileSync(path.join(root, "config.json"), JSON.stringify(opts.config));
	for (const spec of opts.installed) {
		const dash = spec.indexOf("-");
		const dir = path.join(root, "browsers", "official", spec);
		fs.mkdirSync(dir, { recursive: true });
		fs.writeFileSync(
			path.join(dir, "version.json"),
			JSON.stringify({
				version: spec.slice(0, dash),
				build: spec.slice(dash + 1),
			}),
		);
	}
	const pinFile = path.join(tmp, "browser-pin.json");
	fs.writeFileSync(pinFile, JSON.stringify(opts.pin));
	pinMod.browserPinDeps.file = pinFile;
	pinMod.resetUnpairedWarning();
	return { pinMod, pkgman, multiversion, exc, root };
}

describe("the pin file", () => {
	it.each([
		"{}",
		'{"tag": null}',
		"",
		"not json",
	])("an empty or unreadable pin (%j) pins nothing", async (content) => {
		const { loadPin } = await import("../src/browser-pin.js");
		const f = path.join(tmp, "p.json");
		fs.writeFileSync(f, content);
		expect(loadPin(f)).toBeNull();
		expect(loadPin(path.join(tmp, "absent.json"))).toBeNull();
	});

	it("the checked-in pin is empty: only the release workflow writes one", () => {
		const file = path.resolve(
			__dirname,
			"../../python/src/camoufox/browser-pin.json",
		);
		expect(JSON.parse(fs.readFileSync(file, "utf-8"))).toEqual({});
	});
});

describe("launch", () => {
	it("uses the paired build even when another is marked active", async () => {
		const { pkgman, multiversion, root } = await setup({
			pin: PIN,
			installed: ["156.0.1-beta.33", "157.0-beta.34"],
			config: { active_version: "browsers/official/157.0-beta.34" },
		});
		expect(multiversion.getActivePath()).toBe(
			path.join(root, "browsers/official/156.0.1-beta.33"),
		);
		expect(pkgman.installedVerStr()).toBe("156.0.1-beta.33");
	});

	it("does not fall back to a newer build when the paired one is missing", async () => {
		const { pkgman, multiversion, exc } = await setup({
			pin: PIN,
			installed: ["157.0-beta.34"],
			config: {},
		});
		expect(multiversion.getActivePath()).toBeNull();
		expect(() => pkgman.installedVerStr()).toThrow(exc.CamoufoxNotInstalled);
		expect(() => pkgman.installedVerStr()).toThrow(/156\.0\.1-beta\.33/);
	});

	it("reports a missing paired build as not installed, not outdated", async () => {
		const { pkgman, exc } = await setup({
			pin: PIN,
			installed: ["157.0-beta.34"],
			config: {},
		});
		expect(() => pkgman.camoufoxPath()).toThrow(exc.CamoufoxNotInstalled);
		expect(() => pkgman.camoufoxPath()).toThrow(/pairs with/);
	});

	it("keeps an explicit choice and warns about it once", async () => {
		const { pkgman, multiversion, root } = await setup({
			pin: PIN,
			installed: ["156.0.1-beta.33", "157.0-beta.34"],
			config: {
				channel: "official/stable",
				active_version: "browsers/official/157.0-beta.34",
			},
		});
		const emit = vi.spyOn(process, "emitWarning").mockImplementation(() => {});
		expect(multiversion.getActivePath()).toBe(
			path.join(root, "browsers/official/157.0-beta.34"),
		);
		expect(pkgman.installedVerStr()).toBe("157.0-beta.34");
		pkgman.installedVerStr();
		expect(emit).toHaveBeenCalledTimes(1);
		expect(String(emit.mock.calls[0][0])).toContain("v156.0.1-beta.33");
	});

	it("does not warn when the explicit choice is the paired build", async () => {
		const { pkgman } = await setup({
			pin: PIN,
			installed: ["156.0.1-beta.33"],
			config: {
				pinned: "156.0.1-beta.33",
				channel: "official/prerelease",
				active_version: "browsers/official/156.0.1-beta.33",
			},
		});
		const emit = vi.spyOn(process, "emitWarning").mockImplementation(() => {});
		expect(pkgman.installedVerStr()).toBe("156.0.1-beta.33");
		expect(emit).not.toHaveBeenCalled();
	});

	it("leaves the channel logic unchanged without a pin", async () => {
		const { multiversion, root } = await setup({
			pin: {},
			installed: ["156.0.1-beta.33", "157.0-beta.34"],
			config: { active_version: "browsers/official/157.0-beta.34" },
		});
		expect(multiversion.getActivePath()).toBe(
			path.join(root, "browsers/official/157.0-beta.34"),
		);
	});
});

describe("the browser option", () => {
	async function selected(versionJson: Record<string, unknown> = {}) {
		const ctx = await setup({
			pin: PIN,
			installed: ["152.0.4-beta.31"],
			config: {},
		});
		const { LAUNCH_FILE, OS_NAME } = await import("../src/paths.js");
		const dir = path.join(ctx.root, "browsers", "official", "152.0.4-beta.31");
		const exe =
			OS_NAME === "mac"
				? path.resolve(dir, "Camoufox.app/Contents/Resources", LAUNCH_FILE.mac)
				: path.join(dir, LAUNCH_FILE[OS_NAME]);
		fs.mkdirSync(path.dirname(exe), { recursive: true });
		fs.writeFileSync(exe, "");
		fs.writeFileSync(
			path.join(dir, "version.json"),
			JSON.stringify({ version: "152.0.4", build: "beta.31", ...versionJson }),
		);
		return { ...ctx, exe };
	}

	it.each([
		"152.0.4-beta.31",
		"official/beta.31",
		"beta.31",
	])("resolves %s to the installed build, warning that it is not the paired one", async (spec) => {
		const { pkgman, exe } = await selected();
		const emit = vi.spyOn(process, "emitWarning").mockImplementation(() => {});
		expect(pkgman.selectedLaunchPath(spec)).toBe(exe);
		expect(String(emit.mock.calls[0]?.[0])).toContain("selected explicitly");
	});

	it("refuses a build this package cannot drive", async () => {
		const { pkgman, exc } = await selected({ interface: 1_000 });
		expect(() => pkgman.selectedLaunchPath("beta.31")).toThrow(
			exc.UnsupportedVersion,
		);
	});
});

describe("the fetcher", () => {
	it.each([
		[{}, false],
		[{ channel: "official/stable" }, true],
	])("with config %j accepts only the paired asset unless chosen otherwise", async (config, acceptsNewer) => {
		const { pkgman } = await setup({ pin: PIN, installed: [], config });
		const fetcher = Object.create(pkgman.CamoufoxFetcher.prototype);
		fetcher.repoConfig = pkgman.RepoConfig.findByName("Official");
		fetcher.pattern = fetcher.repoConfig.buildPattern("lin", "x86_64");
		const asset = (version: string, build: string) => ({
			name: `camoufox-${version}-${build}-lin.x86_64.zip`,
			browser_download_url: `https://example.invalid/${version}-${build}.zip`,
		});
		expect(
			fetcher.checkAsset(asset("156.0.1", "beta.33"), { prerelease: true }),
		).not.toBeNull();
		const newer = fetcher.checkAsset(asset("157.0", "beta.34"), {
			prerelease: false,
		});
		expect(newer !== null).toBe(acceptsNewer);
	});
});

// #886: the cache is shared with upstream's package, which launches whatever
// active_version names, so a copy under its pin leaves that alone.
describe("active_version under a pin", () => {
	const OTHER = "browsers/official/157.0-beta.34";

	async function twoBuilds(config: Record<string, string>) {
		const ctx = await setup({
			pin: PIN,
			installed: ["156.0.1-beta.33", "157.0-beta.34"],
			config,
		});
		const file = path.join(ctx.root, "config.json");
		return { ...ctx, file, before: fs.readFileSync(file, "utf-8") };
	}

	async function cli(...args: string[]): Promise<string> {
		const argv = process.argv;
		let output = "";
		vi.spyOn(process.stdout, "write").mockImplementation((chunk) => {
			output += String(chunk);
			return true;
		});
		process.argv = ["node", "camoufox", ...args];
		vi.resetModules();
		const paths = await import("../src/paths.js");
		const { browserPinDeps } = await import("../src/browser-pin.js");
		browserPinDeps.file = path.join(tmp, "browser-pin.json");
		expect(paths.INSTALL_DIR).toContain("pin");
		await import("../src/__main__.js");
		await new Promise((resolve) => setTimeout(resolve, 0));
		process.argv = argv;
		vi.mocked(process.stdout.write).mockRestore();
		return output;
	}

	it.each([
		["another is active", { active_version: OTHER }],
		["none is", {}],
	])("a launch runs the paired build and writes nothing (%s)", async (_, config) => {
		const { multiversion, root, file, before } = await twoBuilds(config);
		const files = fs.readdirSync(root).sort();
		expect(multiversion.getActivePath()).toBe(
			path.join(root, "browsers/official/156.0.1-beta.33"),
		);
		expect(fs.readFileSync(file, "utf-8")).toBe(before);
		expect(fs.readdirSync(root).sort()).toEqual(files); // no lock file either
	});

	it("list and active show the paired build", async () => {
		const { multiversion } = await twoBuilds({ active_version: OTHER });
		expect(
			multiversion
				.listInstalled()
				.filter((v) => v.isActive)
				.map((v) => v.folderName),
		).toEqual(["156.0.1-beta.33"]);
		const listed = (await cli("list")).split("\n");
		expect(listed.filter((line) => line.includes("(active)"))).toEqual(
			listed.filter((line) => line.includes("156.0.1-beta.33")),
		);
		expect(await cli("active")).toContain(
			"156.0.1-beta.33 (paired with this release)",
		);
	});

	it.each([
		["another is active", "156.0.1", "beta.33", { active_version: OTHER }],
		["another is active", "158.0", "beta.35", { active_version: OTHER }],
		["none is", "156.0.1", "beta.33", {}],
		["none is", "158.0", "beta.35", {}],
	])("an install leaves config.json alone (%s, %s-%s)", async (_, version, build, config) => {
		const { pkgman, multiversion, root, file, before } =
			await twoBuilds(config);
		const archive = new AdmZip();
		archive.addFile("camoufox-bin", Buffer.from("browser"));
		class Fake extends pkgman.CamoufoxFetcher {
			static async downloadFile(out: fs.WriteStream) {
				out.write(archive.toBuffer());
			}
		}
		// Skip the constructor: it would query GitHub.
		const fetcher = Object.create(Fake.prototype);
		const own = (value: unknown) => ({ value, configurable: true });
		Object.defineProperties(fetcher, {
			githubRepo: own("daijro/camoufox"),
			version: own(version),
			build: own(build),
			verstr: own(`${version}-${build}`),
			url: own("https://example.invalid/camoufox.zip"),
			installedSha8: own(""),
			installedSha256: own(undefined),
			_selectedVersion: own(null),
		});
		vi.spyOn(process.stdout, "write").mockImplementation(() => true);
		await multiversion.installVersioned(fetcher);
		const dir = path.join(root, "browsers/official", `${version}-${build}`);
		expect(fs.existsSync(path.join(dir, "version.json"))).toBe(true);
		expect(fs.readFileSync(file, "utf-8")).toBe(before);
	});

	it.each([
		"official/stable",
		"official/stable/157.0-beta.34",
	])("`set %s` still writes active_version, and it decides", async (spec) => {
		const { root, file } = await twoBuilds({});
		fs.writeFileSync(
			path.join(root, "repo_cache.json"),
			JSON.stringify({
				repos: [
					{
						name: "Official",
						versions: [
							{ version: "157.0", build: "beta.34", is_prerelease: false },
						],
					},
				],
			}),
		);
		const output = await cli("set", spec);
		expect(
			JSON.parse(fs.readFileSync(file, "utf-8")).active_version,
			output,
		).toBe(OTHER);
		const multiversion = await import("../src/multiversion.js");
		expect(multiversion.getActivePath()).toBe(path.join(root, OTHER));
		expect(
			multiversion
				.listInstalled()
				.filter((v) => v.isActive)
				.map((v) => v.folderName),
		).toEqual(["157.0-beta.34"]);
	});
});
