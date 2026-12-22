/**
 * Mirrors python/tests/test_geoip_config.py: which GeoIP source is active,
 * and when its database is refreshed.
 */
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { stringify as stringifyYaml } from "yaml";

const DEFAULT = "GeoIP AIO by daijro";
const DEPRECATED = "MaxMind GeoLite2";
const DAY_MS = 24 * 60 * 60 * 1000;

/** A MaxMind database (format 2) holding no address, built `ageDays` ago. */
function mmdb(ageDays = 0): Buffer {
	const text = (s: string) => Buffer.from([0x40 | s.length, ...Buffer.from(s)]);
	const uint = (type: number, value: number, size: number) => {
		const bytes = Buffer.alloc(size);
		for (let i = size - 1, v = value; i >= 0; i--, v = Math.floor(v / 256)) {
			bytes[i] = v % 256;
		}
		const head = type < 8 ? [(type << 5) | size] : [size, type - 7];
		return Buffer.concat([Buffer.from(head), bytes]);
	};
	const built = Math.floor((Date.now() - ageDays * DAY_MS) / 1000);
	const fields: [string, Buffer][] = [
		["node_count", uint(6, 1, 1)],
		["record_size", uint(5, 24, 1)],
		["ip_version", uint(5, 4, 1)],
		["binary_format_major_version", uint(5, 2, 1)],
		["binary_format_minor_version", uint(5, 0, 1)],
		["database_type", text("test")],
		["description", Buffer.from([0xe0])],
		["languages", Buffer.from([0x00, 0x04])],
		["build_epoch", uint(9, built, 8)],
	];
	return Buffer.concat([
		Buffer.from([0, 0, 1, 0, 0, 1]), // one node, both records "no data"
		Buffer.alloc(16),
		Buffer.from("abcdef4d61784d696e642e636f6d", "hex"),
		Buffer.from([0xe0 | fields.length]),
		...fields.flatMap(([k, v]) => [text(k), v]),
	]);
}

let tmp: string;
let g: typeof import("../src/geolocation.js");
let w: typeof import("../src/warnings.js");

beforeEach(async () => {
	tmp = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-geoip-"));
	vi.resetModules();
	// INSTALL_DIR is computed at import time
	vi.doMock("../src/paths.js", async (importOriginal) => ({
		...(await importOriginal<typeof import("../src/paths.js")>()),
		INSTALL_DIR: tmp,
	}));
	g = await import("../src/geolocation.js");
	w = await import("../src/warnings.js");
});

afterEach(() => {
	vi.doUnmock("../src/paths.js");
	fs.rmSync(tmp, { recursive: true, force: true });
});

function saved(fields: Record<string, unknown>) {
	fs.mkdirSync(g.GEOIP_DIR, { recursive: true });
	fs.writeFileSync(g.GEOIP_CONFIG, stringifyYaml(fields));
}

it("defaults to AIO", () => {
	expect(g.loadGeoipConfig().name).toBe(DEFAULT);
});

it("moves an implicit deprecated source to the default", () => {
	// What every cache written before the default changed holds
	saved({ name: DEPRECATED });
	expect(g.loadGeoipConfig().name).toBe(DEFAULT);
});

it("keeps an explicit deprecated source", () => {
	saved({ name: DEPRECATED, explicit: true });
	expect(g.loadGeoipConfig().name).toBe(DEPRECATED);
});

it("moves an implicit source missing from repos.yml to the default", () => {
	saved({ name: "Gone" });
	const config = g.loadGeoipConfig();
	expect(config.name).toBe(DEFAULT);
	expect(config).toHaveProperty("urls");
	expect(config).toHaveProperty("paths");
});

it("raises, naming it, for an explicit source missing from repos.yml", () => {
	saved({ name: "Gone", explicit: true });
	expect(() => g.loadGeoipConfig()).toThrow(
		/'Gone' not found. Available: \[.*GeoIP AIO by daijro/,
	);
});

it("the CLI reports an explicit source missing from repos.yml", async () => {
	saved({ name: "Gone", explicit: true });
	const savedArgv = process.argv;
	let output = "";
	const write = vi
		.spyOn(process.stdout, "write")
		.mockImplementation((chunk) => {
			output += String(chunk);
			return true;
		});
	try {
		for (const command of ["version", "list"]) {
			vi.resetModules();
			process.argv = ["node", "camoufox", command];
			await import("../src/__main__.js");
			await new Promise((resolve) => setTimeout(resolve, 0));
		}
	} finally {
		write.mockRestore();
		process.argv = savedArgv;
	}
	expect(process.exitCode ?? 0).toBe(0);
	expect(output.match(/'Gone' not found/g)).toHaveLength(2);
});

it("records an explicit choice", () => {
	const config = g.getGeoipConfigByName(DEPRECATED);
	g.saveGeoipConfig(config, true);
	expect(g.loadGeoipConfig().name).toBe(DEPRECATED);
	g.saveGeoipConfig(config);
	expect(g.loadGeoipConfig().name).toBe(DEFAULT);
});

it("keeps an explicit choice through a refresh", async () => {
	// `camoufox fetch` and the weekly refresh download without naming a source
	saved({ name: DEPRECATED, explicit: true });
	const database = mmdb();
	vi.doMock("../src/pkgman.js", async (importOriginal) => ({
		...(await importOriginal<typeof import("../src/pkgman.js")>()),
		webdl: async () => database,
	}));
	try {
		await g.downloadMmdb();
	} finally {
		vi.doUnmock("../src/pkgman.js");
	}
	expect(g.loadGeoipConfig().name).toBe(DEPRECATED);
	// The stubbed download, not a real one
	expect(fs.readFileSync(g.getMmdbPath("ipv4"))).toEqual(database);
});

it("unpacks the archive beside the database, not in os.tmpdir()", async () => {
	// Renaming out of a tmpfs /tmp into the cache fails with EXDEV, which made
	// `camoufox fetch` fail on the default (zipped) source.
	let unpackedIn = "";
	const database = mmdb();
	vi.doMock("../src/pkgman.js", async (importOriginal) => ({
		...(await importOriginal<typeof import("../src/pkgman.js")>()),
		webdl: async () => Buffer.from("zip"),
		unzip: (_buffer: Buffer, dir: string) => {
			unpackedIn = dir;
			fs.writeFileSync(path.join(dir, "geoip.mmdb"), database);
		},
	}));
	try {
		await g.downloadMmdb();
	} finally {
		vi.doUnmock("../src/pkgman.js");
	}
	expect(path.relative(g.GEOIP_DIR, unpackedIn).startsWith("..")).toBe(false);
	expect(fs.readFileSync(g.getMmdbPath("ipv4"))).toEqual(database);
	expect(fs.existsSync(unpackedIn)).toBe(false);
});

it("warns on a deprecated source", async () => {
	const { error, warnings } = await w.recordWarnings(() => {
		g.warnIfDeprecated(g.getGeoipConfigByName(DEPRECATED));
		g.warnIfDeprecated(g.getGeoipConfigByName(DEFAULT));
	});
	if (error) throw error;
	expect(warnings.map((x) => x.category)).toEqual(["FutureWarning"]);
	expect(warnings[0].message).toContain(DEFAULT);
});

it.each([
	[0.5, 400, false], // checked today: wait, even for an old build
	[2, 3, false], // this week's build
	[2, 9, true], // a release has been missed
	[40, 3, false], // an old file holding a new build is not stale
	[2, null, true], // unreadable database
])("checked %s days ago, built %s days ago: stale=%s", async (checked, built, stale) => {
	const config = g.loadGeoipConfig();
	const mmdb = g.getMmdbPath("ipv4", config);
	fs.mkdirSync(path.dirname(mmdb), { recursive: true });
	fs.writeFileSync(mmdb, "");
	const stamp = new Date(Date.now() - checked * DAY_MS);
	fs.utimesSync(mmdb, stamp, stamp);
	g.geoipDeps.openDatabase = async () => {
		if (built === null) throw new Error("unreadable");
		return {
			get: () => null,
			metadata: { buildEpoch: new Date(Date.now() - built * DAY_MS) },
		};
	};
	expect(await g.needsUpdate(config)).toBe(stale);
});

it("needs an update when the database is missing", async () => {
	expect(await g.needsUpdate()).toBe(true);
});

/** The data section separator, then the metadata marker and the three fields Reader needs. */
function emptyMmdb(): Buffer {
	const str = (s: string) => Buffer.from([0x40 | s.length, ...Buffer.from(s)]);
	return Buffer.concat([
		Buffer.alloc(16),
		Buffer.from("abcdef4d61784d696e642e636f6d", "hex"),
		Buffer.from([0xe3]),
		str("record_size"),
		Buffer.from([0xa1, 24]),
		str("ip_version"),
		Buffer.from([0xa1, 4]),
		str("node_count"),
		Buffer.from([0xc0]),
	]);
}

it("opens a database with the installed maxmind", async () => {
	// The tests above fake openDatabase; this one constructs maxmind's Reader as
	// imported, over an empty database.
	const mmdb = path.join(tmp, "empty.mmdb");
	fs.writeFileSync(mmdb, emptyMmdb());
	const reader = await g.geoipDeps.openDatabase(mmdb);
	expect(reader.get("1.2.3.4")).toBeNull();
});

it("reads a database once, until the file changes (#798)", async () => {
	const file = staleDatabase(emptyMmdb());
	const first = await g.geoipDeps.openDatabase(file);
	expect(await g.geoipDeps.openDatabase(file)).toBe(first);
	fs.utimesSync(file, new Date(), new Date());
	expect(await g.geoipDeps.openDatabase(file)).not.toBe(first);
});

/** The default source's database holding `data`, due for a refresh. */
function staleDatabase(data: Buffer): string {
	const file = g.getMmdbPath("ipv4", g.loadGeoipConfig());
	fs.mkdirSync(path.dirname(file), { recursive: true });
	fs.writeFileSync(file, data);
	const stamp = new Date(Date.now() - 2 * DAY_MS);
	fs.utimesSync(file, stamp, stamp);
	return file;
}

/** Run a lookup with the download answering as `webdl` does. */
async function lookup(webdl: () => Promise<Buffer>) {
	vi.doMock("../src/pkgman.js", async (importOriginal) => ({
		...(await importOriginal<typeof import("../src/pkgman.js")>()),
		webdl,
		unzip: (buffer: Buffer, dir: string) => {
			fs.writeFileSync(path.join(dir, "geoip.mmdb"), buffer);
		},
	}));
	try {
		return await w.recordWarnings(() => g.getGeolocation("203.0.113.7"));
	} finally {
		vi.doUnmock("../src/pkgman.js");
	}
}

const offline = async (): Promise<Buffer> => {
	throw new Error("source unavailable");
};

it("keeps the local database when a refresh fails, and says how old it is", async () => {
	const database = mmdb(20);
	const file = staleDatabase(database);

	const { error, warnings } = await lookup(offline);

	// The lookup reached the local database, which holds no address
	expect(String(error)).toContain("IP not found in database");
	expect(warnings.map((x) => x.category)).toEqual(["RuntimeWarning"]);
	expect(warnings[0].message).toContain("source unavailable");
	expect(warnings[0].message).toContain("built 20 days ago");
	expect(fs.readFileSync(file)).toEqual(database);
	// The source is tried again in a day, not by every launch
	expect(await g.needsUpdate()).toBe(false);
});

it.each([
	["none", null],
	["unreadable", Buffer.from("half a database")],
])("raises when the download fails and the local database is %s", async (_, local) => {
	if (local) staleDatabase(local);
	const { error } = await lookup(offline);
	expect(String(error)).toContain("source unavailable");
});

it.each([
	["not a database", Buffer.from("<html>Service unavailable</html>")],
	["truncated", mmdb().subarray(0, 30)],
])("never replaces the database with a download that is %s", async (_, served) => {
	const database = mmdb(20);
	const file = staleDatabase(database);

	const { warnings } = await lookup(async () => served);

	expect(fs.readFileSync(file)).toEqual(database);
	expect(warnings.map((x) => x.category)).toEqual(["RuntimeWarning"]);
});
