/**
 * Manager for handling multiple Camoufox versions side by side.
 *
 * TypeScript twin of python/src/camoufox/multiversion.py.
 */
import { randomUUID } from "node:crypto";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { finished } from "node:stream/promises";
import { effectivePin, pinMatches } from "./browser-pin.js";
import { INSTALL_DIR, OS_NAME, rprint } from "./paths.js";
// pkgman and multiversion are mutually dependent, exactly as the Python twin's
// function-local imports are. Every use of these sits inside a function body,
// so the ESM cycle resolves before any binding is read.
import {
	type AvailableVersion,
	type CamoufoxFetcher,
	formatAssetDate,
	makeExecutable,
	RepoConfig,
	unzip,
	Version,
	verifySha256,
} from "./pkgman.js";
import { comparePyStr } from "./pycompat.js";

export const BROWSERS_DIR: string = path.join(INSTALL_DIR, "browsers");
export const CONFIG_FILE: string = path.join(INSTALL_DIR, "config.json");
export const REPO_CACHE_FILE: string = path.join(
	INSTALL_DIR,
	"repo_cache.json",
);
export const COMPAT_FLAG: string = path.join(INSTALL_DIR, ".0.5_FLAG");

const POLL_EVERY_MS = 10;
/** For a file another process has open (Windows). */
const REFUSED_WAIT_MS = 2000;
/** For a file that does not parse: older launchers write it in place. */
const HALF_WRITTEN_WAIT_MS = 250;
/**
 * For a config.json that is not there. Windows can show none while another
 * launch replaces it, for up to 62 ms in #840's runs.
 */
const MISSING_WAIT_MS = 250;

export interface CamoufoxConfig {
	active_version?: string | null;
	channel?: string;
	pinned?: string;
	pinned_sha?: string;
	geoip?: string;
	[key: string]: unknown;
}

/** Wait without yielding: the path helpers that read the config are synchronous. */
function sleepSync(ms: number): void {
	Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

/**
 * Repeat `op` while Windows refuses it because another process has the file open.
 */
export function whileRefused<T>(op: () => T): T {
	const deadline = performance.now() + REFUSED_WAIT_MS;
	for (;;) {
		try {
			return op();
		} catch (error) {
			const code = (error as NodeJS.ErrnoException).code ?? "";
			if (
				OS_NAME !== "win" ||
				!["EACCES", "EBUSY", "EPERM"].includes(code) ||
				performance.now() >= deadline
			) {
				throw error;
			}
		}
		sleepSync(POLL_EVERY_MS);
	}
}

/**
 * The JSON object in `file`, or an empty object when the file is missing or
 * holds something else. A file that cannot be read throws: taken for empty, it
 * would drop the user's choice.
 *
 * The Python twin looks for a missing file again under the cache's lock. There
 * is no lock here (see updateConfig), so this reads again for a short time, and
 * only where a launcher has written before: a first launch waits for nothing.
 */
function readJson(file: string, missingWaitMs = 0): Record<string, unknown> {
	const start = performance.now();
	for (;;) {
		let wait = HALF_WRITTEN_WAIT_MS;
		try {
			const data = JSON.parse(
				whileRefused(() => fs.readFileSync(file, "utf-8")),
			);
			return data && typeof data === "object" && !Array.isArray(data)
				? data
				: {};
		} catch (error) {
			if ((error as NodeJS.ErrnoException).code === "ENOENT") {
				if (OS_NAME !== "win" || !fs.existsSync(COMPAT_FLAG)) return {};
				wait = missingWaitMs;
			} else if (!(error instanceof SyntaxError)) {
				throw error;
			}
		}
		if (performance.now() - start >= wait) return {};
		sleepSync(POLL_EVERY_MS);
	}
}

/**
 * Write the compatibility flag. Without it, the next launch deletes a cache that
 * holds anything, so it goes in before anything else.
 */
function markCache(): void {
	fs.mkdirSync(INSTALL_DIR, { recursive: true });
	if (!fs.existsSync(COMPAT_FLAG)) fs.writeFileSync(COMPAT_FLAG, "");
}

/**
 * Replace `file` in one step, so a reader sees the whole file or the one before.
 */
function writeJson(file: string, data: object): void {
	markCache();
	const tmp = path.join(
		INSTALL_DIR,
		`.${path.basename(file)}.${randomUUID()}.tmp`,
	);
	try {
		fs.writeFileSync(tmp, JSON.stringify(data, null, 2));
		try {
			// The umask can hide a new file from the other users of the cache.
			fs.chmodSync(tmp, 0o644);
		} catch {
			// A filesystem without modes.
		}
		whileRefused(() => fs.renameSync(tmp, file));
	} finally {
		fs.rmSync(tmp, { force: true });
	}
}

/**
 * Load user config from disk, or return an empty object.
 */
export function loadConfig(): CamoufoxConfig {
	return readJson(CONFIG_FILE, MISSING_WAIT_MS);
}

/**
 * Load the user config, change it with `edit` and save it. Nothing is saved
 * when `edit` returns false.
 *
 * Unlike the Python twin and goapi, this holds no lock, because Node's standard
 * library has none. No launcher sees half a file, but two changes at the same
 * moment, one of them from here, can both start from the same config, and then
 * the one saved last drops the other. `edit` must not wait for anything: the
 * time between the load and the save is the time in which that can happen.
 */
export function updateConfig(edit: (config: CamoufoxConfig) => unknown): void {
	const config = loadConfig();
	if (edit(config) !== false) writeJson(CONFIG_FILE, config);
}

/**
 * Get the default repo's stable channel string (like official/stable).
 */
export function getDefaultChannel(): string {
	return `${RepoConfig.getDefaultName().toLowerCase()}/stable`;
}

export interface CachedVersion {
	version: string;
	build: string;
	url: string;
	is_prerelease?: boolean;
	asset_id?: number;
	asset_size?: number;
	asset_updated_at?: string;
	sha256?: string;
	created_at?: string;
	interface?: number;
}

export interface RepoCache {
	repos?: Array<{ name: string; versions?: CachedVersion[] }>;
	[key: string]: unknown;
}

/**
 * Load cached repo data from disk.
 */
export function loadRepoCache(): RepoCache {
	// Every launch reads it and most caches have none, so a missing one is no wait.
	return readJson(REPO_CACHE_FILE);
}

/**
 * Save repo cache to disk.
 */
export function saveRepoCache(cache: RepoCache): void {
	writeJson(REPO_CACHE_FILE, cache);
}

/**
 * Keep one cache entry per version-build, the newest by created_at.
 */
export function latestPerBuild(versions: CachedVersion[]): CachedVersion[] {
	const best = new Map<string, CachedVersion>();
	for (const v of versions) {
		const key = `${v.version}-${v.build}`;
		const cur = best.get(key);
		if (!cur || (v.created_at ?? "") > (cur.created_at ?? "")) {
			best.set(key, v);
		}
	}
	return [...best.values()].sort((a, b) => {
		const byVersion = comparePyStr(b.version, a.version);
		if (byVersion !== 0) return byVersion;
		return comparePyStr(b.created_at ?? "", a.created_at ?? "");
	});
}

/**
 * Get the display name for a repo from the repo config, lowercased.
 */
function getRepoName(githubRepo: string): string {
	for (const repo of RepoConfig.loadRepos()) {
		if (repo.repos.includes(githubRepo)) {
			return repo.name.toLowerCase();
		}
	}
	return githubRepo.split("/")[0].toLowerCase();
}

/**
 * Information about an installed Camoufox version.
 */
export class InstalledVersion {
	repoName: string;
	version: Version;
	path: string;
	isActive: boolean;
	isPrerelease: boolean;
	assetId?: number;
	assetSize?: number;
	assetUpdatedAt?: string;
	sha256?: string;
	createdAt?: string;

	constructor(init: {
		repoName: string;
		version: Version;
		path: string;
		isActive?: boolean;
		isPrerelease?: boolean;
		assetId?: number;
		assetSize?: number;
		assetUpdatedAt?: string;
		sha256?: string;
		createdAt?: string;
	}) {
		this.repoName = init.repoName;
		this.version = init.version;
		this.path = init.path;
		this.isActive = init.isActive ?? false;
		this.isPrerelease = init.isPrerelease ?? false;
		this.assetId = init.assetId;
		this.assetSize = init.assetSize;
		this.assetUpdatedAt = init.assetUpdatedAt;
		this.sha256 = init.sha256;
		this.createdAt = init.createdAt;
	}

	/** Folder name, e.g. 150.0.2-beta.25-8020db3b. */
	get folderName(): string {
		return path.basename(this.path);
	}

	/** Path relative to INSTALL_DIR, e.g. browsers/official/150.0.2-beta.25. */
	get relativePath(): string {
		return `browsers/${this.repoName}/${this.folderName}`;
	}

	/** Channel display string (like official/stable/134.0.2-beta.20). */
	get channelPath(): string {
		const ctype = this.isPrerelease ? "prerelease" : "stable";
		return `${this.repoName}/${ctype}/${this.version.fullString}`;
	}

	/**
	 * Compare with an available version and return change indicators.
	 */
	getChanges(available: AvailableVersion): string[] {
		const changes: string[] = [];
		if (this.isPrerelease && !available.isPrerelease) {
			changes.push("prerelease -> stable");
		} else if (!this.isPrerelease && available.isPrerelease) {
			changes.push("stable -> prerelease");
		}

		if (this.assetUpdatedAt && available.assetUpdatedAt) {
			if (this.assetUpdatedAt !== available.assetUpdatedAt) {
				changes.push("asset updated");
			}
		} else if (this.assetSize && available.assetSize) {
			if (this.assetSize !== available.assetSize) {
				changes.push("asset updated");
			}
		}

		return changes;
	}
}

/**
 * Install folder name with an optional sha8 suffix.
 */
function versionFolderName(
	version: string,
	build: string,
	sha8: string = "",
): string {
	const base = `${version}-${build}`;
	return sha8 ? `${base}-${sha8}` : base;
}

/**
 * The install folder for a catalog item: version-build-sha8/, else a legacy
 * version-build/ when its sha matches or `count` says the item is unambiguous.
 */
export function findInstall(
	versionBuild: string,
	sha256: string | undefined,
	installed: InstalledVersion[],
	count: number = 1,
): InstalledVersion | null {
	const byFolder = new Map(installed.map((iv) => [iv.folderName, iv]));
	const sha8 = (sha256 ?? "").slice(0, 8);
	if (sha8) {
		const exact = byFolder.get(`${versionBuild}-${sha8}`);
		if (exact) return exact;
	}
	const legacy = byFolder.get(versionBuild);
	if (!legacy) return null;
	if (legacy.sha256) {
		return legacy.sha256 === sha256 ? legacy : null;
	}
	return count <= 1 ? legacy : null;
}

/**
 * Find an installed version by its build string.
 */
function findInstalledByBuild(
	build: string,
	repoName?: string,
): InstalledVersion | null {
	for (const v of listInstalled()) {
		if (v.version.build === build && (!repoName || v.repoName === repoName)) {
			return v;
		}
	}
	return null;
}

/**
 * Scan browsers/ for installed versions, sorted by repo then version descending.
 * `config` is the loaded user config, for a caller that holds it.
 */
export function listInstalled(
	config: CamoufoxConfig = loadConfig(),
): InstalledVersion[] {
	const installed: InstalledVersion[] = [];
	const active = config.active_version;

	if (!fs.existsSync(BROWSERS_DIR)) return installed;

	for (const repoEntry of fs.readdirSync(BROWSERS_DIR, {
		withFileTypes: true,
	})) {
		if (!repoEntry.isDirectory() || repoEntry.name.startsWith(".")) continue;
		const repoDir = path.join(BROWSERS_DIR, repoEntry.name);

		for (const versionEntry of fs.readdirSync(repoDir, {
			withFileTypes: true,
		})) {
			if (!versionEntry.isDirectory()) continue;
			const versionDir = path.join(repoDir, versionEntry.name);
			const versionJson = path.join(versionDir, "version.json");
			if (!fs.existsSync(versionJson)) continue;

			try {
				const ver = Version.fromPath(versionDir);
				const versionData = JSON.parse(fs.readFileSync(versionJson, "utf-8"));
				const relPath = `browsers/${repoEntry.name}/${versionEntry.name}`;
				installed.push(
					new InstalledVersion({
						repoName: repoEntry.name,
						version: ver,
						path: versionDir,
						isActive: relPath === active,
						isPrerelease: versionData.prerelease ?? false,
						assetId: versionData.asset_id,
						assetSize: versionData.asset_size,
						assetUpdatedAt: versionData.asset_updated_at,
						sha256: versionData.sha256,
						createdAt: versionData.created_at,
					}),
				);
			} catch {
				// Missing/corrupt version.json: not an install we can use.
			}
		}
	}

	installed.sort((a, b) => {
		const byRepo = comparePyStr(b.repoName, a.repoName);
		if (byRepo !== 0) return byRepo;
		return b.version.compare(a.version);
	});

	// Under the pin a launch runs the paired build, whatever active_version names.
	const pin = effectivePin(config);
	if (pin) {
		const paired = installed.find((i) =>
			pinMatches(pin, i.repoName, i.version.version ?? "", i.version.build),
		);
		for (const inst of installed) inst.isActive = inst === paired;
	}
	return installed;
}

/**
 * Get the path to the active version, or null if no version is active.
 */
export function getActivePath(): string | null {
	let [found, record] = chooseActive(loadConfig());
	if (record) {
		// Decided again on the config the record goes into: the user may have
		// chosen another build since. No record, no write, so a cache the user
		// cannot write still launches.
		updateConfig((config) => {
			[found, record] = chooseActive(config);
			return record;
		});
	}
	return found;
}

/**
 * The install a launch runs, and whether config.active_version was changed to it.
 */
function chooseActive(config: CamoufoxConfig): [string | null, boolean] {
	// A released library launches the build it was released with, whatever
	// happens to be marked active, unless the user explicitly chose otherwise.
	// It records nothing: upstream's package shares the folder and launches
	// whatever active_version names.
	if (effectivePin(config)) {
		return [listInstalled(config).find((i) => i.isActive)?.path ?? null, false];
	}

	const active = config.active_version;
	if (active) {
		const activePath = path.join(INSTALL_DIR, active);
		if (
			fs.existsSync(activePath) &&
			fs.existsSync(path.join(activePath, "version.json"))
		) {
			return [activePath, false];
		}
	}

	// Only auto-select if the user didn't set a channel or pin
	if (!config.channel && !config.pinned) {
		const installed = listInstalled(config);
		if (installed.length) {
			config.active_version = installed[0].relativePath;
			return [installed[0].path, true];
		}
	}

	return [null, false];
}

/**
 * Record an install as the active version, unless the release's pin decides.
 */
export function setActive(relativePath: string): void {
	updateConfig((config) => {
		if (effectivePin(config)) return false;
		config.active_version = relativePath;
	});
}

/**
 * Find an installed version by path, build, full version, or repo/build.
 */
export function findInstalledVersion(specifier: string): string | null {
	const installed = listInstalled();
	if (!installed.length) return null;

	const lower = specifier.toLowerCase();

	for (const v of installed) {
		if (
			v.relativePath === specifier ||
			v.relativePath === `browsers/${specifier}`
		) {
			return v.path;
		}
		if (
			`browsers/${v.repoName}/${v.version.fullString}`.endsWith(specifier) ||
			`${v.repoName}/${v.version.build}`.toLowerCase() === lower ||
			v.version.build.toLowerCase() === lower ||
			v.version.fullString.toLowerCase() === lower ||
			v.version.version?.toLowerCase() === lower
		) {
			return v.path;
		}
	}

	return null;
}

/** Remove the work folders of installs that were killed. */
function removeAbandonedWork(): void {
	if (!fs.existsSync(BROWSERS_DIR)) return;
	for (const name of fs.readdirSync(BROWSERS_DIR)) {
		if (!name.startsWith(".fetch-")) continue;
		const work = path.join(BROWSERS_DIR, name);
		try {
			// A younger one can be a live install.
			if (Date.now() - fs.statSync(work).mtimeMs > 86_400_000) {
				fs.rmSync(work, { recursive: true, force: true });
			}
		} catch {
			// Gone, or it cannot be removed: no reason to stop the install.
		}
	}
}

/**
 * Rename the unpacked `tree` to `target`. An install another process finished
 * there stays, unless `replace`. What is moved aside goes beside `tree`.
 */
function moveIntoPlace(tree: string, target: string, replace: boolean): void {
	const old = path.join(path.dirname(tree), "old");
	const complete = path.join(target, "version.json");
	if (fs.existsSync(target)) {
		if (fs.existsSync(complete) && !replace) return;
		try {
			whileRefused(() => fs.renameSync(target, old));
		} catch (error) {
			// Another process moved it first.
			if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
		}
		// Finished since we looked.
		if (!replace && fs.existsSync(path.join(old, "version.json"))) {
			tree = old;
		}
	}
	try {
		fs.mkdirSync(path.dirname(target), { recursive: true });
		whileRefused(() => fs.renameSync(tree, target));
	} catch (error) {
		if (fs.existsSync(complete)) return; // another process was faster
		if (fs.existsSync(old)) whileRefused(() => fs.renameSync(old, target));
		throw error;
	}
}

/**
 * Install to browsers/{repoName}/{version}-{build}-{sha8}; the suffix is
 * omitted when the release carries no sha.
 */
export async function installVersioned(
	fetcher: CamoufoxFetcher,
	replace: boolean = false,
): Promise<boolean> {
	const repoName = getRepoName(fetcher.githubRepo);
	const sha8 = fetcher._selectedVersion?.sha256
		? fetcher._selectedVersion.sha8
		: fetcher.installedSha8;
	const versionFolder = versionFolderName(fetcher.version, fetcher.build, sha8);
	const installPath = path.join(BROWSERS_DIR, repoName, versionFolder);

	if (
		fs.existsSync(installPath) &&
		fs.existsSync(path.join(installPath, "version.json"))
	) {
		if (!replace) {
			const installedV = findInstalledByBuild(fetcher.build, repoName);
			let changeMsg = "";
			if (installedV && fetcher._selectedVersion) {
				const changes = installedV.getChanges(fetcher._selectedVersion);
				if (changes.length) changeMsg = ` (${changes.join(", ")})`;
			}

			rprint(
				`Version v${fetcher.verstr} already installed${changeMsg}.`,
				"yellow",
			);
			rprint(
				changeMsg
					? "Use --replace to update with the new release."
					: "Use --replace to reinstall.",
				"yellow",
			);
			if (!loadConfig().active_version) {
				updateConfig((config) => {
					if (config.active_version || effectivePin(config)) return false;
					config.active_version = `browsers/${repoName}/${versionFolder}`;
				});
			}
			return false;
		}
		rprint(`Replacing: ${installPath}`, "yellow");
	}

	const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-"));
	const tempFilePath = path.join(tempDir, "camoufox.zip");
	let work = "";

	try {
		markCache();
		removeAbandonedWork();
		// Unpacked beside the target, so that only a whole install is ever at it.
		fs.mkdirSync(BROWSERS_DIR, { recursive: true });
		work = fs.mkdtempSync(path.join(BROWSERS_DIR, ".fetch-"));
		const tree = path.join(work, "tree");

		const tempFileStream = fs.createWriteStream(tempFilePath);
		// finished() listens for the stream's 'error' from the start. Without a
		// listener, a failed write (disk full) is an uncaught 'error' event that
		// kills the process before the catch below can remove the partial
		// install.
		const written = finished(tempFileStream);
		written.catch(() => {}); // awaited below; a download error wins
		try {
			// Through the instance's class, as Python's fetcher.download_file(),
			// so a subclass can override it.
			await (fetcher.constructor as typeof CamoufoxFetcher).downloadFile(
				tempFileStream,
				fetcher.url,
			);
		} finally {
			tempFileStream.end();
		}
		await written;

		const expectedSha = fetcher._selectedVersion
			? fetcher._selectedVersion.sha256
			: fetcher.installedSha256;
		verifySha256(tempFilePath, expectedSha, `Camoufox v${fetcher.verstr}`);

		rprint(`Extracting Camoufox: ${installPath}`);
		fs.mkdirSync(tree, { recursive: true });
		unzip(tempFilePath, tree);

		const metadata = fetcher._selectedVersion
			? fetcher._selectedVersion.toMetadata()
			: {
					version: fetcher.version,
					build: fetcher.build,
					prerelease: fetcher.isPrerelease,
					sha256: fetcher.installedSha256 ?? null,
					created_at: fetcher.installedCreatedAt ?? null,
					interface: fetcher.installedInterface,
				};
		fs.writeFileSync(path.join(tree, "version.json"), JSON.stringify(metadata));

		if (OS_NAME !== "win") {
			makeExecutable(tree);
		}

		moveIntoPlace(tree, installPath, replace);

		setActive(`browsers/${repoName}/${versionFolder}`);

		rprint(`\nCamoufox v${fetcher.verstr} installed.`, "green");
		rprint(`Path: ${installPath}`, "green");
		return true;
	} catch (error) {
		rprint(`Error: ${error}`, "red");
		throw error;
	} finally {
		fs.rmSync(tempDir, { recursive: true, force: true });
		// An old install that could not be put back stays in the work folder.
		if (
			work &&
			(fs.existsSync(installPath) || !fs.existsSync(path.join(work, "old")))
		) {
			try {
				fs.rmSync(work, { recursive: true, force: true });
			} catch {
				// A file in use: a later install removes the folder.
			}
		}
	}
}

/**
 * Remove a specific version installation.
 */
export function removeVersion(versionPath: string): boolean {
	if (!fs.existsSync(versionPath)) return false;

	rprint(`Removing: ${versionPath}`);
	fs.rmSync(versionPath, { recursive: true, force: true });

	const parent = path.dirname(versionPath);
	if (
		fs.existsSync(parent) &&
		parent !== BROWSERS_DIR &&
		fs.readdirSync(parent).length === 0
	) {
		fs.rmdirSync(parent);
	}
	if (
		fs.existsSync(BROWSERS_DIR) &&
		fs.readdirSync(BROWSERS_DIR).length === 0
	) {
		fs.rmdirSync(BROWSERS_DIR);
	}

	const relPath = path
		.relative(INSTALL_DIR, versionPath)
		.split(path.sep)
		.join("/");
	// A build that is not in use changes no config.
	if (loadConfig().active_version !== relPath) return true;
	updateConfig((config) => {
		if (config.active_version !== relPath) return false;
		const remaining = listInstalled(config);
		config.active_version = remaining.length ? remaining[0].relativePath : null;
	});

	return true;
}

/**
 * Short tag to tell coexisting installs apart: date, else sha8.
 */
export function installedLabel(iv: InstalledVersion): string {
	if (iv.createdAt) {
		const date = formatAssetDate(iv.createdAt);
		if (date) return date;
	}
	return (iv.sha256 ?? "").slice(0, 8);
}

/**
 * Print installed versions as a tree.
 */
export function printTree(
	showHeader: boolean = true,
	showPaths: boolean = false,
): void {
	const installed = listInstalled();

	if (!installed.length) {
		rprint("No versions installed.", "yellow");
		rprint("Run `camoufox fetch` to install.", "yellow");
		return;
	}

	if (showHeader) {
		rprint("Installed versions:\n", "yellow");
	}

	let currentRepo: string | null = null;
	for (let i = 0; i < installed.length; i++) {
		const v = installed[i];
		const isLast =
			i === installed.length - 1 || installed[i + 1].repoName !== v.repoName;

		if (v.repoName !== currentRepo) {
			currentRepo = v.repoName;
			rprint(`${currentRepo}/`, "cyan", false);
			if (showPaths) {
				rprint(` -> ${path.join(BROWSERS_DIR, currentRepo)}`, "bright_black");
			} else {
				rprint("");
			}
		}

		rprint(`    ${isLast ? "└── " : "├── "}`, undefined, false);
		rprint(`v${v.version.fullString}`, v.isActive ? "green" : undefined, false);
		rprint(
			v.isPrerelease ? " (prerelease)" : " (stable)",
			v.isPrerelease ? "yellow" : "blue",
			false,
		);
		const tag = installedLabel(v);
		if (tag) rprint(` (${tag})`, "bright_black", false);
		if (v.isActive) rprint(" (active)", "green", false);
		rprint("");
	}
}
