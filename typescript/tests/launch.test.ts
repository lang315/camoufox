/**
 * Ports of the pythonlib launch-layer tests:
 *   test_launch_environment.py, test_launch_geometry.py, test_humanize.py,
 *   test_viewport_default.py, test_executable_path_bundle.py,
 *   test_executable_path_version_warning.py, test_voices.py (launch half),
 *   test_identity_salt.py (launch half).
 *
 * The goldens (launch-golden.test.ts) pin exact output; these pin the
 * behaviours the Python suite names, with the same stubs.
 */
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
	BUNDLE,
	BUNDLE_EXE,
	configOf,
	fingerprints,
	HOME,
	isolateLaunch,
	quietly,
	restoreDeps,
	SCRATCH,
	stubHost,
	utils,
	warnings,
} from "./launch-host.js";

const { OSError } = await import("../src/pycompat.js");
const { Version } = await import("../src/pkgman.js");
const { cursory, myuri, normalize, raw } = await import("../src/humanize.js");
const { InvalidIP, InvalidPropertyType, UnknownIPLocation, UnknownTerritory } =
	await import("../src/exceptions.js");
const cpuAffinity = await import("../src/cpu_affinity.js");
const { attachDriverDefaults } = await import("../src/driver_defaults.js");

// Imported after launch-host, which has to set the cache directory first.
const { MODEL } = await import("./fpgen-setup.js");

const deps = utils.utilsDeps;
// The real disk probe, captured before any test stubs it.
const realQuotaProbe = deps.stockProfileDiskCapacityKb;
const LINUX_UA =
	"Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0";
const MAC_UA =
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0";
const WIN_UA =
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0";

afterEach(() => restoreDeps());
const launch = (opts: Record<string, any>) =>
	quietly(() => utils.launchOptions({ env: { HOME }, ...opts }));

/** The launch's config, and whether it emitted `category` containing `text`. */
async function launchWarning(
	opts: Record<string, any>,
	category: string,
	text: string,
): Promise<{ config: Record<string, any>; warned: boolean; message: string }> {
	const {
		result,
		error,
		warnings: caught,
	} = await warnings.recordWarnings(() =>
		utils.launchOptions({ env: { HOME }, ...opts }),
	);
	if (error) throw error;
	const match = caught.find(
		(w) => w.category === category && w.message.includes(text),
	);
	return {
		config: configOf(result as Record<string, any>),
		warned: match !== undefined,
		message: match?.message ?? "",
	};
}
const REPORT = "github.com/daijro/camoufox/issues/new";

describe("test_launch_environment: virtual display", () => {
	beforeEach(() => isolateLaunch());

	const withVirtualDisplay = (extra: Record<string, any> = {}) =>
		launch({
			virtual_display: ":4242",
			headless: true,
			block_webgl: true,
			i_know_what_im_doing: true,
			...extra,
		});

	it("does not mutate the process environment", async () => {
		const keys = [
			"DISPLAY",
			"GDK_BACKEND",
			"WAYLAND_DISPLAY",
			"MOZ_ENABLE_WAYLAND",
		];
		const saved = Object.fromEntries(keys.map((k) => [k, process.env[k]]));
		delete process.env.DISPLAY;
		process.env.GDK_BACKEND = "wayland";
		process.env.WAYLAND_DISPLAY = "wayland-0";
		process.env.MOZ_ENABLE_WAYLAND = "1";
		try {
			const before = Object.fromEntries(keys.map((k) => [k, process.env[k]]));
			const options = await quietly(() =>
				utils.launchOptions({
					virtual_display: ":4242",
					headless: true,
					block_webgl: true,
					i_know_what_im_doing: true,
				}),
			);
			expect(Object.fromEntries(keys.map((k) => [k, process.env[k]]))).toEqual(
				before,
			);
			expect(options.env.DISPLAY).toBe(":4242");
			expect(options.env.GDK_BACKEND).toBe("x11");
			expect("WAYLAND_DISPLAY" in options.env).toBe(false);
			expect(options.env.MOZ_ENABLE_WAYLAND).toBe("0");
		} finally {
			for (const [k, v] of Object.entries(saved)) {
				if (v === undefined) delete process.env[k];
				else process.env[k] = v;
			}
		}
	});

	it("does not mutate the caller's environment", async () => {
		const callerEnv = {
			UNCHANGED: "value",
			GDK_BACKEND: "wayland",
			WAYLAND_DISPLAY: "wayland-0",
			MOZ_ENABLE_WAYLAND: "1",
		};
		const before = { ...callerEnv };
		const options = await withVirtualDisplay({ env: callerEnv });
		expect(callerEnv).toEqual(before);
		expect(options.env.UNCHANGED).toBe("value");
		expect(options.env.DISPLAY).toBe(":4242");
		expect(options.env.GDK_BACKEND).toBe("x11");
		expect("WAYLAND_DISPLAY" in options.env).toBe(false);
		expect(options.env.MOZ_ENABLE_WAYLAND).toBe("0");
	});
});

describe("test_launch_environment: caller inputs", () => {
	beforeEach(() => isolateLaunch());

	// A caller's objects, reused for a second launch, must not carry the first
	// launch's identity in. The first launch's webGl:vendor left in a reused
	// config read as a GPU the caller named, so the second launch covered its
	// canvas.
	it("does not mutate the caller's inputs", async () => {
		deps.addDefaultAddons = async (addons: string[]) => {
			addons.push("/default-addon");
		};
		deps.confirmPaths = () => undefined;
		const inputs = {
			config: { "navigator.userAgent": WIN_UA },
			firefox_user_prefs: { "caller.pref": 1 },
			args: ["-caller-arg"],
			addons: ["/caller-addon"],
		};
		const before = structuredClone(inputs);
		const options = await launch({
			block_webgl: true,
			i_know_what_im_doing: true,
			ublock: true,
			...inputs,
		});
		expect(inputs).toEqual(before);
		expect(options.firefoxUserPrefs["caller.pref"]).toBe(1);
	});

	// #856: stock Firefox has no ad blocker, and a page can see one.
	it("loads uBlock Origin only when asked", async () => {
		deps.addDefaultAddons = async (addons: string[]) => {
			addons.push("/bundled-ublock");
		};
		deps.confirmPaths = () => undefined;
		let launched: Record<string, any> = {};
		deps.getEnvVars = (config) => {
			launched = config;
			return {};
		};
		const addons = async (opts: Record<string, any>) => {
			await launch({ i_know_what_im_doing: true, ...opts });
			return launched.addons;
		};
		expect(await addons({})).toBeUndefined();
		expect(await addons({ addons: ["/mine"], ublock: true })).toEqual([
			"/mine",
			"/bundled-ublock",
		]);
	});
});

describe("test_launch_environment: prefs", () => {
	beforeEach(() => isolateLaunch());

	const prefsFor = async (opts: Record<string, any>) =>
		(await launch({ i_know_what_im_doing: true, ...opts })).firefoxUserPrefs;
	const ua = (u: string, config: Record<string, any> = {}) => ({
		config: { "navigator.userAgent": u, ...config },
	});

	// test_launch_environment.py TestFontFallbackAsyncPref (#165)
	describe("font fallback is synchronous unless the identity is the host's mac or win", () => {
		const PREF = "gfx.font_rendering.fallback.async";
		it.each([
			["mac", WIN_UA, false],
			["mac", LINUX_UA, false],
			["lin", LINUX_UA, false],
			["lin", MAC_UA, false],
			["mac", MAC_UA, undefined],
			["win", WIN_UA, undefined],
		])("%s host, %s", async (host, u, want) => {
			deps.hostOsKey = () => host as "mac" | "win" | "lin";
			expect((await prefsFor(ua(u)))[PREF]).toBe(want);
		});
		it("the caller's pref wins", async () => {
			const prefs = await prefsFor({
				...ua(LINUX_UA),
				firefox_user_prefs: { [PREF]: true },
			});
			expect(prefs[PREF]).toBe(true);
		});
	});

	describe("custom_fonts_only warning", () => {
		const TEXT = "Disabling OS-specific fonts";
		const launchWith = async (opts: Record<string, any>) => {
			const { error, warnings: caught } = await warnings.recordWarnings(() =>
				utils.launchOptions({
					env: { HOME },
					...ua(LINUX_UA),
					fonts: ["Arial"],
					custom_fonts_only: true,
					...opts,
				}),
			);
			if (error) throw error;
			return caught.filter((w) => w.message.includes(TEXT));
		};
		it("the flag silences it", async () => {
			expect(await launchWith({ i_know_what_im_doing: true })).toEqual([]);
		});
		it("without the flag it warns and names the flag", async () => {
			const caught = await launchWith({});
			expect(caught).toHaveLength(1);
			expect(caught[0].message).toContain("pass `i_know_what_im_doing: true`");
		});
	});

	describe("toggle settings (test_launch_environment.py)", () => {
		// Fresh profiles omit off toggles; persistent profiles clear old values.
		const TOGGLES: [string, string, unknown, unknown][] = [
			["block_webrtc", "media.peerconnection.enabled", true, false],
			["block_images", "permissions.default.image", 1, 2],
			[
				"disable_coop",
				"browser.tabs.remote.useCrossOriginOpenerPolicy",
				true,
				false,
			],
		];
		for (const [flag, pref, stock, toggled] of TOGGLES) {
			it(`${flag} off writes no ${pref}, as stock writes none`, async () => {
				expect(await prefsFor(ua(LINUX_UA))).not.toHaveProperty([pref]);
			});
			it(`${flag} off clears a ${pref} an earlier launch left in prefs.js`, () => {
				const dir = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-toggle-"));
				try {
					fs.writeFileSync(
						path.join(dir, "prefs.js"),
						`user_pref("${pref}", ${JSON.stringify(toggled)});\n`,
					);
					const prefs: Record<string, unknown> = {};
					utils.setTogglePref(prefs, pref, false, stock, toggled, dir);
					expect(prefs).toEqual({ [pref]: stock });
					fs.writeFileSync(
						path.join(dir, "prefs.js"),
						`user_pref("${pref}", ${JSON.stringify(stock)});\n`,
					);
					const clean: Record<string, unknown> = {};
					utils.setTogglePref(clean, pref, false, stock, toggled, dir);
					expect(clean).toEqual({});
				} finally {
					fs.rmSync(dir, { recursive: true, force: true });
				}
			});
			it(`${flag} on writes the toggled ${pref}`, async () => {
				expect((await prefsFor({ ...ua(LINUX_UA), [flag]: true }))[pref]).toBe(
					toggled,
				);
			});
			it(`the caller's ${pref} wins`, async () => {
				const prefs = await prefsFor({
					...ua(LINUX_UA),
					firefox_user_prefs: { [pref]: toggled },
				});
				expect(prefs[pref]).toBe(toggled);
			});
		}
	});

	describe("geoip and IPv6 (test_launch_environment.py)", () => {
		// network.dns.disableIPv6 broke IPv6-only sites (daijro/camoufox#849)
		// while IPv6 literals still connected. IPv6 is kept when the host's
		// address geolocates where the identity does; otherwise
		// network:ipv4Only makes the browser behave as on an IPv4-only network.
		const IPV4 = "203.0.113.7";
		const HERE = { timezone: "America/Chicago", territory: "US" };
		const PLACES: Record<string, Record<string, string>> = {
			[IPV4]: HERE,
			"2001:db8::1": HERE,
			"2001:db8::2": { timezone: "Europe/Berlin", territory: "DE" },
			"2001:db8::4": { timezone: "Atlantic/Faroe", territory: "FO" },
		};

		async function launchWith(
			hostIPv6: string | null | (() => Promise<string | null>),
			opts: Record<string, any>,
		) {
			let sent: Record<string, any> = {};
			deps.getGeolocation = async (
				ip: string,
				_db?: string,
				_seed?: number,
				drawLocale = true,
			) => {
				if (!(ip in PLACES)) {
					throw new UnknownIPLocation(ip);
				}
				if (drawLocale && PLACES[ip].territory === "FO") {
					throw new UnknownTerritory("No language of FO has a Firefox build.");
				}
				return { asConfig: () => ({}), ...PLACES[ip] } as any;
			};
			deps.publicIpv6 =
				typeof hostIPv6 === "function" ? hostIPv6 : async () => hostIPv6;
			deps.getEnvVars = (config) => {
				sent = config;
				return {};
			};
			const {
				result,
				error,
				warnings: caught,
			} = await warnings.recordWarnings(() =>
				utils.launchOptions({ env: { HOME }, ...ua(WIN_UA), ...opts }),
			);
			if (error) throw error;
			const prefs = (result as Record<string, any>).firefoxUserPrefs;
			expect("network.dns.disableIPv6" in prefs).toBe(false);
			const warned = caught.some(
				(w) =>
					w.category === "LeakWarning" &&
					w.message.includes("IPv6 address geolocates somewhere other"),
			);
			return { sent, warned };
		}

		it("keeps IPv6 in the same place", async () => {
			const { sent, warned } = await launchWith("2001:db8::1", { geoip: IPV4 });
			expect("network:ipv4Only" in sent).toBe(false);
			expect(sent["webrtc:ipv4"]).toBe(IPV4);
			expect(warned).toBe(false);
		});

		it("is an IPv4-only network with no IPv6 route", async () => {
			const { sent, warned } = await launchWith(null, { geoip: IPV4 });
			expect(sent["network:ipv4Only"]).toBe(true);
			expect(warned).toBe(false);
		});

		for (const [name, hostIPv6] of [
			["elsewhere", "2001:db8::2"],
			["unknown", "2001:db8::3"],
		]) {
			it(`drops IPv6 that disagrees (${name}) with a warning`, async () => {
				const { sent, warned } = await launchWith(hostIPv6, { geoip: IPV4 });
				expect(sent["network:ipv4Only"]).toBe(true);
				expect(warned).toBe(true);
			});
		}

		it("takes only the place of an IPv6 address in a country with no shipped language", async () => {
			const { sent, warned } = await launchWith("2001:db8::4", { geoip: IPV4 });
			expect(sent["network:ipv4Only"]).toBe(true);
			expect(warned).toBe(true);
		});

		it("leaves IPv6 alone behind a proxy", async () => {
			const { sent } = await launchWith(
				async () => {
					throw new Error(
						"the host's IPv6 address is not what a proxied site sees",
					);
				},
				{ geoip: IPV4, proxy: { server: "http://127.0.0.1:3128" } },
			);
			expect("network:ipv4Only" in sent).toBe(false);
		});

		it("leaves IPv6 alone for an IPv6 identity", async () => {
			const { sent } = await launchWith(null, { geoip: "2001:db8::1" });
			expect("network:ipv4Only" in sent).toBe(false);
			expect(sent["webrtc:ipv6"]).toBe("2001:db8::1");
		});
	});

	describe("a proxy is placed at its exit by default (#586)", () => {
		// Without it the timezone and locale are this machine's, which a site
		// can compare with where the proxy exits.
		const EXIT = "203.0.113.7";
		const PROXY = { server: "http://proxy.example:8080" };

		async function launchWith(opts: Record<string, any>) {
			const looked: (string | undefined)[] = [];
			let sent: Record<string, any> = {};
			deps.publicIp = async (proxy?: string) => {
				looked.push(proxy);
				return EXIT;
			};
			deps.getGeolocation = async () =>
				({
					asConfig: () => ({
						timezone: "America/Chicago",
						"geolocation:latitude": 41.9,
						"geolocation:longitude": -87.6,
					}),
				}) as any;
			deps.getEnvVars = (config) => {
				sent = config;
				return {};
			};
			const { error, warnings: caught } = await warnings.recordWarnings(() =>
				utils.launchOptions({ env: { HOME }, ...ua(WIN_UA), ...opts }),
			);
			if (error) throw error;
			const leaks = caught
				.filter((w) => w.category === "LeakWarning")
				.map((w) => w.message);
			return { looked, sent, leaks };
		}

		it("places a proxy at its exit", async () => {
			const { looked, sent, leaks } = await launchWith({ proxy: PROXY });
			expect(looked).toEqual(["http://proxy.example:8080"]);
			expect(sent.timezone).toBe("America/Chicago");
			expect(sent["webrtc:ipv4"]).toBe(EXIT);
			expect(leaks.some((w) => w.includes("proxy"))).toBe(false);
		});

		it("keeps the identity and warns with geoip false", async () => {
			const { looked, sent, leaks } = await launchWith({
				proxy: PROXY,
				geoip: false,
			});
			expect(looked).toEqual([]);
			expect("timezone" in sent).toBe(false);
			expect(leaks.some((w) => w.includes("`geoip: false`"))).toBe(true);
		});

		it("fails the launch when the lookup fails", async () => {
			deps.publicIp = async () => {
				throw new InvalidIP("Failed to get IP address");
			};
			await expect(
				utils.launchOptions({ env: { HOME }, ...ua(WIN_UA), proxy: PROXY }),
			).rejects.toThrow(InvalidIP);
		});

		it("does not place a localhost proxy", async () => {
			const { looked, sent } = await launchWith({
				proxy: { server: "http://localhost:8080" },
			});
			expect(looked).toEqual([]);
			expect("timezone" in sent).toBe(false);
		});

		it("does not replace a caller's position", async () => {
			const { looked, sent } = await launchWith({
				proxy: PROXY,
				...ua(WIN_UA, {
					"geolocation:latitude": 48.85,
					"geolocation:longitude": 2.35,
				}),
				i_know_what_im_doing: true,
			});
			expect(looked).toEqual([]);
			expect(sent["geolocation:latitude"]).toBe(48.85);
		});
	});

	describe("a caller's locale replaces geoip's as one unit (#557)", () => {
		it.each([
			[{ locale: "zh-TW" }, {}, undefined, "zh-TW"],
			[{ locale: "es-MX" }, {}, "Latn", "es-Latn-MX"],
			[
				{},
				{ "locale:language": "fr", "locale:region": "FR" },
				undefined,
				"fr-FR",
			],
			[{}, { "locale:language": "fr" }, undefined, "fr"],
			[{}, { "navigator.language": "fr-FR" }, undefined, "en-US"],
		])("%o %o", async (opts, config, script, requested) => {
			let sent: Record<string, any> = {};
			deps.getGeolocation = async (
				_ip: string,
				_db?: string,
				_seed?: number,
				drawLocale = true,
			) =>
				({
					asConfig: () =>
						drawLocale
							? {
									"locale:language": "en",
									"locale:region": "US",
									"locale:script": "Latn",
								}
							: {},
				}) as any;
			deps.publicIpv6 = async () => null;
			deps.getEnvVars = (cfg) => {
				sent = cfg;
				return {};
			};
			const prefs = await prefsFor({
				...ua(LINUX_UA, config),
				...opts,
				geoip: "203.0.113.7",
			});
			expect(sent["locale:script"]).toBe(script);
			expect(prefs["intl.locale.requested"]).toBe(requested);
		});
	});

	describe("a geoip locale with no region (#562)", () => {
		const geoLocale = {
			"locale:language": "sq",
			"locale:script": "Latn",
			"navigator.language": "sq",
		};
		const sentFor = async (
			config: Record<string, any>,
			extra: Record<string, any> = {},
		) => {
			let sent: Record<string, any> = {};
			deps.getGeolocation = async (
				_ip: string,
				_db?: string,
				_seed?: number,
				drawLocale = true,
			) => ({ asConfig: () => (drawLocale ? geoLocale : {}) }) as any;
			deps.publicIpv6 = async () => null;
			deps.getEnvVars = (cfg) => {
				sent = cfg;
				return {};
			};
			await prefsFor({
				...ua(LINUX_UA, config),
				geoip: "203.0.113.7",
				...extra,
			});
			return sent;
		};

		it("reaches the browser as navigator.language, when no step before geoip wrote one", async () => {
			expect((await sentFor({}))["navigator.language"]).toBe("sq");
		});
		it("keeps a navigator.language the caller set", async () => {
			const sent = await sentFor({ "navigator.language": "de-DE" });
			expect(sent["navigator.language"]).toBe("de-DE");
			expect(sent["locale:language"]).toBeUndefined();
		});
		it("leaves nothing of itself behind a locale=", async () => {
			const sent = await sentFor({}, { locale: "fr-FR" });
			expect(sent["locale:language"]).toBe("fr");
			expect(sent["locale:region"]).toBe("FR");
			expect(sent["navigator.language"]).toBeUndefined();
		});
		it("keeps a navigator.language the caller set, whatever it equals", async () => {
			for (const extra of [{ locale: "fr-FR" }, {}]) {
				const sent = await sentFor(
					{ "navigator.language": "sq", "locale:language": "sq" },
					extra,
				);
				expect(sent["navigator.language"]).toBe("sq");
			}
		});
	});

	describe("UI locale follows the Intl locale", () => {
		const PREF = "intl.locale.requested";
		it("a default identity pins en-US", async () => {
			expect((await prefsFor(ua(LINUX_UA)))[PREF]).toBe("en-US");
		});
		it("a spoofed locale selects the matching UI locale", async () => {
			// handle_locale adds the likely script (the language's Suppress-Script).
			expect((await prefsFor({ ...ua(LINUX_UA), locale: "fr-FR" }))[PREF]).toBe(
				"fr-Latn-FR",
			);
			expect((await prefsFor({ ...ua(LINUX_UA), locale: "pt-BR" }))[PREF]).toBe(
				"pt-Latn-BR",
			);
		});
		it("the first of several locales wins", async () => {
			expect(
				(await prefsFor({ ...ua(LINUX_UA), locale: "de-DE, en-US" }))[PREF],
			).toBe("de-Latn-DE");
		});
		it("a geoip-style config locale is used", async () => {
			const config = { "locale:language": "ja", "locale:region": "JP" };
			expect((await prefsFor(ua(LINUX_UA, config)))[PREF]).toBe("ja-JP");
		});
		it("keeps a script subtag", async () => {
			const config = {
				"locale:language": "zh",
				"locale:script": "Hant",
				"locale:region": "TW",
			};
			expect((await prefsFor(ua(LINUX_UA, config)))[PREF]).toBe("zh-Hant-TW");
		});
		it("the caller's pref wins", async () => {
			const prefs = await prefsFor({
				...ua(LINUX_UA),
				locale: "fr-FR",
				firefox_user_prefs: { [PREF]: "de" },
			});
			expect(prefs[PREF]).toBe("de");
		});
	});

	describe("search region follows the locale region", () => {
		const PREF = "browser.search.region";
		it("a locale with a region sets it", async () => {
			expect((await prefsFor({ ...ua(LINUX_UA), locale: "de-DE" }))[PREF]).toBe(
				"DE",
			);
		});
		it("no region sets nothing", async () => {
			const config = { "locale:language": "en" };
			expect(PREF in (await prefsFor(ua(LINUX_UA, config)))).toBe(false);
		});
		it("the caller's pref wins", async () => {
			const prefs = await prefsFor({
				...ua(LINUX_UA),
				locale: "de-DE",
				firefox_user_prefs: { [PREF]: "AT" },
			});
			expect(prefs[PREF]).toBe("AT");
		});
	});

	describe("prefs reach startup (CAMOU_PREFS_<n>)", () => {
		it("passes the prefs as env", async () => {
			const opts = await launch({
				...ua(WIN_UA),
				locale: "fr-FR",
				i_know_what_im_doing: true,
			});
			const keys = Object.keys(opts.env)
				.filter((k) => k.startsWith("CAMOU_PREFS_"))
				.sort(
					(a, b) => Number(a.split("_").pop()) - Number(b.split("_").pop()),
				);
			expect(keys[0]).toBe("CAMOU_PREFS_1");
			const prefs = JSON.parse(keys.map((k) => opts.env[k]).join(""));
			expect(prefs).toEqual(opts.firefoxUserPrefs);
			expect(prefs["intl.locale.requested"]).toBe("fr-Latn-FR");
		});

		it("chunks large prefs in order (2047 on Windows)", () => {
			deps.osName = () => "win";
			const prefs = Object.fromEntries(
				Array.from({ length: 200 }, (_, i) => [
					`camoufox.test.pref${i}`,
					"x".repeat(50),
				]),
			);
			const env = utils.getPrefEnvVars(prefs);
			const values = Object.values(env);
			expect(values.length).toBeGreaterThan(1);
			expect(values.every((v) => v.length <= 2047)).toBe(true);
			const joined = Array.from(
				{ length: values.length },
				(_, i) => env[`CAMOU_PREFS_${i + 1}`],
			).join("");
			expect(JSON.parse(joined)).toEqual(prefs);
		});

		it("no prefs, no env", () => {
			expect(utils.getPrefEnvVars({})).toEqual({});
		});

		it("is ASCII, and round-trips non-ASCII values (test_identity_salt)", () => {
			const prefs = {
				"font.name.serif.ja": "游明朝",
				"intl.accept_languages": "fr-FR, fr",
			};
			const env = utils.getPrefEnvVars(prefs);
			const joined = Array.from(
				{ length: Object.keys(env).length },
				(_, i) => env[`CAMOU_PREFS_${i + 1}`],
			).join("");
			expect([...joined].every((c) => c.charCodeAt(0) < 0x80)).toBe(true);
			expect(JSON.parse(joined)).toEqual(prefs);
			// json.dumps(ensure_ascii=True): lowercase \u escapes.
			expect(joined).toContain("\\u6e38\\u660e\\u671d");
		});
	});

	describe("renders at the claimed devicePixelRatio (test_display_scale.py)", () => {
		const PREF = "layout.css.devPixelsPerPx";
		const win = (dpr: number, opts: Record<string, any> = {}) =>
			prefsFor({
				...ua(WIN_UA, {
					"screen.width": 1382,
					"screen.height": 864,
					"window.outerWidth": 1280,
					"window.outerHeight": 900,
					"window.devicePixelRatio": dpr,
				}),
				headless: true,
				...opts,
			});
		it("sets the scale, and a caller's pref wins", async () => {
			expect((await win(2.5))[PREF]).toBe("2.5");
			expect((await win(1))[PREF]).toBe("1");
			expect(
				(await win(2.5, { firefox_user_prefs: { [PREF]: "1.0" } }))[PREF],
			).toBe("1.0");
		});
		it("refuses a window too large for the monitor", async () => {
			deps.osName = () => "lin";
			await expect(
				win(2.5, {
					headless: false,
					screen: new fingerprints.Screen({ maxWidth: 1920, maxHeight: 1080 }),
				}),
			).rejects.toThrow("needs 3200 pixels, but this monitor has 1920");
		});
		it("refuses a window taller than the visible frame (#514)", async () => {
			deps.osName = () => "lin";
			deps.hasDisplay = () => true;
			deps.visibleHeight = () => 674;
			const launchAt = (outerHeight: number) =>
				prefsFor({
					...ua(WIN_UA, {
						"screen.width": 1382,
						"screen.height": 864,
						"window.outerWidth": 1280,
						"window.outerHeight": outerHeight,
						"window.devicePixelRatio": 1,
					}),
					headless: false,
					screen: new fingerprints.Screen({ maxWidth: 1920, maxHeight: 768 }),
				});
			await expect(launchAt(723)).rejects.toThrow(
				"this monitor shows 674 between the menu bar and the Dock",
			);
			expect((await launchAt(674))[PREF]).toBe("1");
		});
	});

	describe("Windows scrollbars follow the version the fonts present", () => {
		const PREF = "ui.useOverlayScrollbars";
		const prefs = (fonts: string[], u = WIN_UA) => prefsFor(ua(u, { fonts }));
		it("Windows 11 fonts get overlay scrollbars", async () => {
			expect((await prefs(["Arial", "Segoe UI Variable Text"]))[PREF]).toBe(1);
		});
		it("Windows 10 fonts get classic ones", async () => {
			expect((await prefs(["Arial", "Segoe UI", "Calibri"]))[PREF]).toBe(0);
		});
		it("other OSes get overlay", async () => {
			expect((await prefs(["DejaVu Sans"], LINUX_UA))[PREF]).toBe(1);
		});
	});

	// test_generic_font_prefs.py (#162)
	describe("the spoofed OS's generic fonts are named in prefs", () => {
		const generics = (prefs: Record<string, any>) =>
			Object.fromEntries(
				Object.entries(prefs).filter(([k]) => k.startsWith("font.name-list.")),
			);
		const expected = (mono: string, serif: string, sans: string) =>
			Object.fromEntries(
				["x-western", "x-unicode"].flatMap((lang) => [
					[`font.name-list.monospace.${lang}`, mono],
					[`font.name-list.serif.${lang}`, serif],
					[`font.name-list.sans-serif.${lang}`, sans],
				]),
			);
		it.each([
			[
				"windows",
				WIN_UA,
				expected("Consolas, Courier New", "Times New Roman", "Arial"),
			],
			["macos", MAC_UA, expected("Menlo, Courier New", "Times", "Helvetica")],
		])("%s", async (_os, u, want) => {
			const got = generics(await prefsFor(ua(u)));
			expect(got).toEqual(want);
			// CAMOU_PREFS is compared byte for byte with Python's: same key order.
			expect(Object.keys(got)).toEqual(Object.keys(want));
		});
		it("linux names none: the browser has its own chains", async () => {
			expect(generics(await prefsFor(ua(LINUX_UA)))).toEqual({});
		});
		it("the test hook turns them off", async () => {
			process.env.CAMOUFOX_NO_GENERIC_PREFS = "1";
			try {
				expect(generics(await prefsFor(ua(WIN_UA)))).toEqual({});
			} finally {
				delete process.env.CAMOUFOX_NO_GENERIC_PREFS;
			}
		});
		it("a caller pref wins", async () => {
			const PREF = "font.name-list.monospace.x-western";
			const prefs = await prefsFor({
				...ua(WIN_UA),
				firefox_user_prefs: { [PREF]: "Courier New" },
			});
			expect(prefs[PREF]).toBe("Courier New");
		});
	});

	// test_headless_gnome_look.py (#883)
	describe("Ubuntu GNOME's look on a launch with no real desktop", () => {
		const SPOT = {
			"ui.accentcolor": "rgb(233, 84, 32)",
			"ui.-moz_menuhover": "rgb(221, 221, 221)",
			"ui.-moz-dialog.dark": "rgb(44, 44, 44)",
			"ui.dragThresholdX": 8,
			"ui.scrollToClick": 1,
			"ui.scrollbarFadeBeginDelay": 1000,
			"widget.non-native-theme.use-theme-accent": true,
		};
		const MODES = {
			headless: { headless: true },
			virtual: { headless: false, virtual_display: ":99" },
			headful: { headless: false },
		};
		it("follows the claim and the display, on either host", async () => {
			for (const host of ["lin", "win"] as const) {
				deps.hostOsKey = () => host;
				for (const [mode, options] of Object.entries(MODES)) {
					for (const u of [LINUX_UA, WIN_UA, MAC_UA]) {
						const prefs = await prefsFor({ ...ua(u), ...options });
						const set = Object.fromEntries(
							Object.keys(SPOT)
								// By value: a Windows claim sets ui.scrollToClick itself, to 0.
								.filter((k) => prefs[k] === SPOT[k as keyof typeof SPOT])
								.map((k) => [k, prefs[k]]),
						);
						expect([host, mode, u, set]).toEqual([
							host,
							mode,
							u,
							u === LINUX_UA && mode !== "headful" ? SPOT : {},
						]);
					}
				}
			}
		});
		it("a caller pref wins", async () => {
			const prefs = await prefsFor({
				...ua(LINUX_UA),
				headless: true,
				firefox_user_prefs: { "ui.accentcolor": "#000000" },
			});
			expect(prefs["ui.accentcolor"]).toBe("#000000");
		});
	});

	// test_headless_gnome_look.py (#898)
	describe("Windows' look for a Windows identity on a Linux host without a desktop", () => {
		const WINDOWS_11: Record<string, any> = {
			"ui.highlight": "rgb(0, 120, 212)",
			"ui.selecteditem": "rgb(0, 120, 212)",
			"ui.-moz_menuhover": "rgba(0, 0, 0, 0.118)",
			"ui.-moz_menuhover.dark": "rgba(255, 255, 255, 0.118)",
			"ui.-moz-dialog.dark": "rgb(35, 34, 43)",
			// NS_SAME_AS_FOREGROUND_COLOR, which a page reads as currentcolor.
			"ui.highlighttext.dark": "rgba(2, 0, 0, 0)",
			"ui.dragThresholdX": 3,
			"ui.dragThresholdY": 3,
			"ui.scrollbarFadeBeginDelay": 2500,
			"widget.non-native-theme.use-theme-accent": false,
		};
		const VERSIONS = [
			// Segoe Fluent Icons is one of windows11MarkerFonts.
			{ fonts: ["Arial", "Segoe Fluent Icons"], look: WINDOWS_11 },
			{
				fonts: ["Arial"],
				look: {
					...WINDOWS_11,
					"ui.highlight": "rgb(0, 120, 215)",
					"ui.selecteditem": "rgb(0, 120, 215)",
					"ui.-moz_menuhover": "rgb(224, 224, 230)",
					"ui.-moz_menuhover.dark": "rgb(82, 82, 94)",
				},
			},
		];
		const MODES = {
			headless: { headless: true },
			virtual: { headless: false, virtual_display: ":99" },
			headful: { headless: false },
		};
		it("is set on a Linux host only, by the version the fonts present", async () => {
			for (const host of ["lin", "win"] as const) {
				deps.hostOsKey = () => host;
				for (const [mode, options] of Object.entries(MODES)) {
					for (const { fonts, look } of VERSIONS) {
						const prefs = await prefsFor({
							...ua(WIN_UA, { fonts }),
							...options,
						});
						const set = Object.fromEntries(
							Object.keys(look)
								.filter((k) => k in prefs)
								.map((k) => [k, prefs[k]]),
						);
						expect([host, mode, fonts, set]).toEqual([
							host,
							mode,
							fonts,
							host === "lin" && mode !== "headful" ? look : {},
						]);
					}
				}
			}
		});
		it("a caller pref wins", async () => {
			const prefs = await prefsFor({
				...ua(WIN_UA),
				headless: true,
				firefox_user_prefs: { "ui.highlight": "#000000" },
			});
			expect(prefs["ui.highlight"]).toBe("#000000");
		});
	});

	// test_windows_identity.py
	describe("a Windows identity on another host behaves as Windows", () => {
		const STYLE = "widget.non-native-theme.scrollbar.style";
		const onHost = async (host: "lin" | "win", u: string, extra = {}) => {
			deps.hostOsKey = () => host;
			let config: Record<string, any> = {};
			deps.getEnvVars = ((c: Record<string, any>) => {
				config = { ...c };
				return {};
			}) as any;
			const prefs = await prefsFor({ ...ua(u), ...extra });
			return { config, prefs };
		};

		it("gets the CRT's math, Windows' keyboard and behaviour", async () => {
			const { config, prefs } = await onHost("lin", WIN_UA);
			expect(prefs["javascript.options.use_ucrt_math"]).toBe(true);
			expect(config["input:windowsKeyboard"]).toBe(true);
			for (const [pref, value] of Object.entries(
				utils.WINDOWS_BEHAVIOUR_PREFS,
			)) {
				expect(prefs[pref]).toEqual(value);
			}
			expect("media.eme.enabled" in prefs).toBe(false);
			expect(prefs["middlemouse.paste"]).toBe(false);
		});
		// Only macOS's build has -moz-osx-font-smoothing (#884).
		it("has macOS's font smoothing property on a macOS identity only", async () => {
			const PREF = "layout.css.osx-font-smoothing.enabled";
			for (const host of ["lin", "win", "mac"] as const) {
				for (const [u, enabled] of [
					[WIN_UA, false],
					[LINUX_UA, false],
					[MAC_UA, true],
				] as const) {
					const { prefs } = await onHost(host as any, u);
					expect(prefs[PREF]).toBe(enabled);
				}
			}
			const caller = await onHost("lin", WIN_UA, {
				firefox_user_prefs: { [PREF]: true },
			});
			expect(caller.prefs[PREF]).toBe(true);
		});
		// all.js sets these by build platform (#899).
		it("has the claimed OS's default monospace and Thai minimum sizes", async () => {
			const sizes = (monospace: number, thMinimum: number) => ({
				...Object.fromEntries(
					["x-western", "x-cyrillic", "x-unicode", "el", "ar", "he"].map(
						(lang) => [`font.size.monospace.${lang}`, monospace],
					),
				),
				"font.minimum-size.th": thMinimum,
			});
			for (const host of ["lin", "win", "mac"] as const) {
				for (const [u, want] of [
					[WIN_UA, sizes(13, 10)],
					[LINUX_UA, sizes(12, 13)],
					[MAC_UA, sizes(13, 10)],
				] as const) {
					const { prefs } = await onHost(host as any, u);
					expect(prefs).toMatchObject(want);
				}
			}
			const caller = await onHost("lin", WIN_UA, {
				firefox_user_prefs: { "font.size.monospace.x-western": 20 },
			});
			expect(caller.prefs["font.size.monospace.x-western"]).toBe(20);
		});
		it("doubles a wheel's lines as stock does on each OS", async () => {
			for (const [u, enabled] of [
				[WIN_UA, true],
				[LINUX_UA, true],
				[MAC_UA, false],
			] as const) {
				const { prefs } = await onHost("lin", u);
				expect(prefs["mousewheel.system_scroll_override.enabled"]).toBe(
					enabled,
				);
			}
		});
		it("draws Windows' scrollbars at Windows' size", async () => {
			const classic = await onHost("lin", WIN_UA, {
				firefox_user_prefs: { "ui.useOverlayScrollbars": 0 },
			});
			expect(classic.prefs[STYLE]).toBe(4);
			const overlay = await onHost("lin", WIN_UA, {
				firefox_user_prefs: { "ui.useOverlayScrollbars": 1 },
			});
			expect(overlay.prefs[STYLE]).toBe(5);
		});
		it("leaves other identities and a Windows host alone", async () => {
			for (const [host, u] of [
				["lin", LINUX_UA],
				["lin", MAC_UA],
				["win", WIN_UA],
			] as const) {
				const { config, prefs } = await onHost(host, u);
				expect("javascript.options.use_ucrt_math" in prefs).toBe(false);
				expect("input:windowsKeyboard" in config).toBe(false);
				expect("middlemouse.paste" in prefs).toBe(false);
				expect(STYLE in prefs).toBe(false);
			}
		});
		it("caller values win", async () => {
			const { config, prefs } = await onHost("lin", WIN_UA, {
				config: {
					"navigator.userAgent": WIN_UA,
					"input:windowsKeyboard": false,
				},
				firefox_user_prefs: {
					"javascript.options.use_ucrt_math": false,
					"middlemouse.paste": true,
					[STYLE]: 2,
				},
			});
			expect(config["input:windowsKeyboard"]).toBe(false);
			expect(prefs["javascript.options.use_ucrt_math"]).toBe(false);
			expect(prefs["middlemouse.paste"]).toBe(true);
			expect(prefs[STYLE]).toBe(2);
		});
		// Another OS's identity on a Windows host lost it before #345.
		it("keeps Firefox's site isolation in every launch", async () => {
			for (const host of ["win", "lin", "mac"] as const) {
				for (const u of [WIN_UA, LINUX_UA, MAC_UA]) {
					const { prefs } = await onHost(host, u);
					expect("fission.webContentIsolationStrategy" in prefs).toBe(false);
				}
			}
		});
	});

	describe("storage quota follows the host disk", () => {
		const PREF = "dom.quotaManager.temporaryStorage.fixedLimit";
		/** The real probe (isolateLaunch stubs it), over a stubbed disk. */
		const withDisk = (total: number | Error) => {
			deps.stockProfileDiskCapacityKb = realQuotaProbe;
			deps.diskTotal = () => {
				if (total instanceof Error) throw total;
				return total;
			};
		};
		const quotaPrefs = (extra: Record<string, any> = {}) =>
			prefsFor({ ...ua(LINUX_UA), ...extra });

		it("is half the host disk, in KB", async () => {
			const capacity = 512 * 1024 ** 3;
			withDisk(capacity);
			expect((await quotaPrefs())[PREF]).toBe(Math.floor(capacity / 2 / 1024));
		});

		it("a small disk reports less than the 10 GiB cap", async () => {
			const capacity = 40 * 1000 ** 3;
			withDisk(capacity);
			const limitKb = (await quotaPrefs())[PREF];
			const groupLimit = Math.min(
				Math.floor((limitKb * 1024) / 5),
				10 * 1024 ** 3,
			);
			expect(groupLimit).toBe(Math.floor(capacity / 2 / 5));
			expect(groupLimit).toBeLessThan(10 * 1024 ** 3);
		});

		it("a multi-terabyte disk stays in int32", async () => {
			withDisk(16 * 1024 ** 4);
			const limitKb = (await quotaPrefs())[PREF];
			expect(limitKb).toBeLessThanOrEqual(2 ** 31 - 1);
			expect(Math.floor((limitKb * 1024) / 5)).toBeGreaterThanOrEqual(
				10 * 1024 ** 3,
			);
		});

		it("an unreadable disk leaves Gecko to measure", async () => {
			withDisk(new Error("no such device"));
			expect(PREF in (await quotaPrefs())).toBe(false);
		});

		it("the caller's pref wins", async () => {
			withDisk(512 * 1024 ** 3);
			expect(
				(await quotaPrefs({ firefox_user_prefs: { [PREF]: 1234 } }))[PREF],
			).toBe(1234);
		});
	});
});

describe("test_launch_environment: stock media defaults", () => {
	it("defaults are the JS API's no-override (null)", () => {
		expect(utils.STOCK_MEDIA_DEFAULTS).toEqual({
			colorScheme: null,
			reducedMotion: null,
			forcedColors: null,
			contrast: null,
		});
	});

	class FakeBrowser {
		calls: Array<[string, Record<string, any>]> = [];
		newPage(opts: Record<string, any> = {}) {
			this.calls.push(["newPage", opts]);
		}
		newContext(opts: Record<string, any> = {}) {
			this.calls.push(["newContext", opts]);
		}
	}

	it("newPage and newContext get them", () => {
		const browser = utils.attachStockMediaDefaults(new FakeBrowser());
		browser.newPage();
		browser.newContext();
		for (const [, opts] of browser.calls) {
			expect(opts).toEqual({
				colorScheme: null,
				reducedMotion: null,
				forcedColors: null,
				contrast: null,
			});
		}
	});

	it("the caller's value wins", () => {
		const browser = utils.attachStockMediaDefaults(new FakeBrowser());
		browser.newContext({ colorScheme: "dark", forcedColors: "active" });
		const opts = browser.calls[0][1];
		expect(opts.colorScheme).toBe("dark");
		expect(opts.forcedColors).toBe("active");
		expect(opts.reducedMotion).toBeNull();
	});

	it("isMobile warns that Camoufox is desktop-only", async () => {
		const browser = utils.attachDesktopOnlyWarning(new FakeBrowser());
		for (const create of ["newPage", "newContext"] as const) {
			const { error, warnings: caught } = await warnings.recordWarnings(
				async () => browser[create]({ isMobile: true }),
			);
			if (error) throw error;
			expect(
				caught.some(
					(w) =>
						w.category === "LeakWarning" &&
						w.message.includes("built for desktops"),
				),
			).toBe(true);
		}
		const { error, warnings: none } = await warnings.recordWarnings(async () =>
			browser.newContext({ isMobile: false }),
		);
		if (error) throw error;
		expect(none).toEqual([]);
	});
});

describe("test_launch_environment: screenshot caret", () => {
	class Connection {
		_objects = new Map();
		sent: Array<[string, Record<string, any>]> = [];
		sendMessageToServer(_object: any, method: string, params: any) {
			this.sent.push([method, params]);
			return Promise.resolve();
		}
	}
	const owner = (parent: any, connection: Connection) => ({
		_parent: parent,
		_connection: connection,
	});

	it("pages under a Camoufox launch keep the caret", async () => {
		const connection = new Connection();
		const browser = attachDriverDefaults(owner(undefined, connection));
		// handle, frame, page, context
		const handle = owner(
			owner(owner(owner(browser, connection), connection), connection),
			connection,
		);
		await connection.sendMessageToServer(handle, "screenshot", {});
		await connection.sendMessageToServer(handle, "screenshot", {
			caret: "hide",
		});
		await connection.sendMessageToServer(handle, "click", {});
		expect(connection.sent).toEqual([
			["screenshot", { caret: "initial" }],
			["screenshot", { caret: "hide" }],
			["click", {}],
		]);
	});

	it("other browsers on the same connection are left alone", async () => {
		const connection = new Connection();
		attachDriverDefaults(owner(undefined, connection));
		attachDriverDefaults(owner(undefined, connection));
		await connection.sendMessageToServer(
			owner(owner(undefined, connection), connection),
			"screenshot",
			{},
		);
		expect(connection.sent).toEqual([["screenshot", {}]]);
	});
});

describe("test_viewport_default", () => {
	const opts = (blob: string) => {
		const chunks: string[] = [];
		for (let i = 0; i < blob.length; i += 10)
			chunks.push(blob.slice(i, i + 10));
		if (!chunks.length) chunks.push("");
		return {
			env: Object.fromEntries(
				chunks.map((c, i) => [`CAMOU_CONFIG_${i + 1}`, c]),
			),
		};
	};

	it.each([
		['{"window.outerWidth": 360}', true],
		['{"window.innerHeight": 740}', true],
		['{"screen.width": 360}', false],
		['{"navigator.userAgent": "x"}', false],
		["{}", false],
	])("detects window dimension spoofing in %s", (blob, expected) => {
		expect(utils.spoofsWindowDimensions(opts(blob))).toBe(expected);
	});

	it("reassembles chunks in index order", () => {
		const blob = `{"padding": "${"x".repeat(200)}", "window.outerWidth": 360}`;
		expect(utils.spoofsWindowDimensions(opts(blob))).toBe(true);
	});

	it("no env is not spoofed", () => {
		expect(utils.spoofsWindowDimensions({})).toBe(false);
	});

	class FakeBrowser {
		calls: Record<string, any>[] = [];
		newPage(o: Record<string, any> = {}) {
			this.calls.push(o);
			return "page";
		}
		newContext(o: Record<string, any> = {}) {
			this.calls.push(o);
			return "context";
		}
	}

	it("defaults to no viewport (viewport: null)", () => {
		const b = utils.attachNoViewportDefault(new FakeBrowser());
		b.newPage();
		b.newContext();
		expect(b.calls).toEqual([{ viewport: null }, { viewport: null }]);
	});

	it.each([
		[
			{ viewport: { width: 800, height: 600 } },
			{ viewport: { width: 800, height: 600 } },
		],
		[{ noViewport: false }, {}],
		[{ viewport: null }, { viewport: null }],
	])("the caller's explicit choice wins: %j", (override, expected) => {
		const b = utils.attachNoViewportDefault(new FakeBrowser());
		b.newPage(override);
		expect(b.calls).toEqual([expected]);
	});

	it("forwards other options", () => {
		const b = utils.attachNoViewportDefault(new FakeBrowser());
		b.newPage({ locale: "en-US" });
		expect(b.calls).toEqual([{ locale: "en-US", viewport: null }]);
	});
});

describe("test_humanize", () => {
	let captured: Record<string, any> = {};
	beforeEach(() => {
		isolateLaunch();
		deps.getEnvVars = (config) => {
			captured = { ...config };
			return {};
		};
	});

	const noop = () => undefined;
	const launchHumanize = (humanize: unknown) =>
		launch({
			humanize: humanize as any,
			block_webgl: true,
			i_know_what_im_doing: true,
		}).then(() => captured);

	it.each([
		null,
		false,
		true,
		{},
		{ mouse: raw() },
		{
			mouse: myuri({ move: noop }),
			keyboard: myuri({ type: noop }),
			scroll: myuri({ wheel: noop }),
			seed: 9,
			settings: { typing: { wpm: 70 } },
		},
		{ keyboard: raw(), seed: 2 ** 32 - 1 },
	])("no humanize key reaches the browser (%#)", async (humanize) => {
		const config = await launchHumanize(humanize);
		expect(Object.keys(config).filter((k) => k.startsWith("humanize"))).toEqual(
			[],
		);
	});

	it("no humanize is raw, and humanize is myuri", () => {
		for (const off of [null, false])
			expect(normalize(off)).toEqual({
				engines: { mouse: raw(), keyboard: raw(), scroll: raw() },
				settings: {},
			});
		expect(normalize(true)).toEqual({
			engines: { mouse: myuri(), keyboard: myuri(), scroll: myuri() },
			settings: {},
		});
		const { engines, seed, settings } = normalize({
			scroll: myuri({ intoView: noop }),
			keyboard: { engine: "myuri", options: {} },
			seed: 5,
			settings: { typing: { wpm: 70 } },
		});
		expect(engines.mouse).toEqual(myuri());
		expect(engines.keyboard).toEqual(myuri());
		expect(engines.scroll).toEqual(myuri({ intoView: noop }));
		expect(seed).toBe(5);
		expect(settings).toEqual({ typing: { wpm: 70 } });
	});

	it("takes cursory() as myuri()", () => {
		expect(cursory()).toEqual(myuri());
		expect(cursory({ move: noop })).toEqual(myuri({ move: noop }));
		expect(
			normalize({
				mouse: { engine: "cursory", options: { move: noop } },
				scroll: cursory(),
			}).engines,
		).toEqual({
			mouse: myuri({ move: noop }),
			keyboard: myuri(),
			scroll: myuri(),
		});
	});

	it.each([
		0,
		1.5,
		2,
		{ mouse: "cursory" },
		{ mouse: { engine: "auto", options: {} } },
		{ mouse: { engine: "custom", options: {} } },
	])("refuses in-browser humanization (%#)", async (humanize) => {
		expect(() => normalize(humanize)).toThrow(
			"the browser does not humanize input",
		);
		await expect(launchHumanize(humanize)).rejects.toThrow(
			"the browser does not humanize input",
		);
	});

	it.each([
		[{ touch: raw() }, "no channel"],
		[{ seed: -1 }, "seed"],
		[{ seed: 2 ** 32 }, "seed"],
		[{ seed: 1.5 }, "seed"],
		[{ seed: true }, "seed"],
		[{ seed: "1" }, "seed"],
		[{ mouse: 3 }, "is not an engine"],
		[
			{ mouse: { engine: "myuri", options: { speed: 1 } } },
			"myuri() has no part 'speed'",
		],
		[
			{ mouse: { engine: "cursory", options: { maxTime: 1 } } },
			"myuri() has no part 'maxTime'",
		],
		[
			{ mouse: myuri({ type: noop }) },
			'humanize["mouse"]: myuri({ type }) is not a mouse part',
		],
		[
			{ keyboard: { engine: "myuri", options: { wpm: 70 } } },
			"myuri() has no part 'wpm'",
		],
		[{ settings: 70 }, "humanize.settings must be an object"],
		[
			{ settings: { typing: { wpm: "fast" } } },
			"humanize.settings.typing.wpm must be a number",
		],
		[
			{ settings: { typing: { speed: 70 } } },
			"humanize.settings: myuri: unknown setting 'typing.speed'",
		],
		[
			{ keyboard: { engine: "myuri", options: { type: "fast" } } },
			"takes the function that replaces the part",
		],
		[{ mouse: { engine: "raw", options: { speed: 1 } } }, "takes no options"],
	])("refuses a malformed setting (%#)", (humanize, message) => {
		expect(() => normalize(humanize)).toThrow(message);
	});
});

describe("test_executable_path_bundle", () => {
	it("reads the fontconfig from the supplied bundle", () => {
		deps.getPath = (() => {
			throw new Error(
				"resolved against the managed install despite executable_path",
			);
		}) as any;
		deps.osName = () => "lin";
		const env = utils.getEnvVars({}, "lin", BUNDLE_EXE);
		const generated = String(env.FONTCONFIG_FILE);
		expect(fs.existsSync(generated)).toBe(true);
		// The bundled conf's cwd-relative <dir> is rewritten to this bundle's fonts.
		expect(fs.readFileSync(generated, "utf-8")).toContain(
			path.join(BUNDLE, "fonts"),
		);
	});

	it("uses the managed install when no path is given", () => {
		const calls: string[] = [];
		deps.osName = () => "lin";
		deps.getPath = ((file: string) => {
			calls.push(file);
			return "/nonexistent";
		}) as any;
		expect(() => utils.getEnvVars({}, "lin")).toThrow();
		expect(calls.length).toBeGreaterThan(0);
	});
});

// The macOS app finds libxul from the path it is started with and exits with
// "Couldn't load XPCOM." for a ".." or a symlink to the binary (#378).
describe("executable_path resolution", () => {
	beforeEach(() => isolateLaunch());

	const real = fs.realpathSync(BUNDLE_EXE);
	const spellings: Record<string, () => string> = {
		symlink: () => {
			const link = path.join(SCRATCH, "exe-link", "camoufox-bin");
			fs.mkdirSync(path.dirname(link), { recursive: true });
			fs.rmSync(link, { force: true });
			fs.symlinkSync(BUNDLE_EXE, link);
			return link;
		},
		dotdot: () =>
			`${path.dirname(BUNDLE_EXE)}/../${path.basename(path.dirname(BUNDLE_EXE))}/${path.basename(BUNDLE_EXE)}`,
	};

	it.each(
		Object.keys(spellings),
	)("hands Playwright the real path of a %s", async (name) => {
		const options = await launch({
			executable_path: spellings[name](),
			os: "linux",
			canvas_noise: false,
			block_webgl: true,
			headless: true,
			i_know_what_im_doing: true,
		});
		expect(options.executablePath).toBe(real);
	});

	it("leaves a missing binary to the read of its files", async () => {
		await expect(
			launch({
				executable_path: path.join(SCRATCH, "missing", "camoufox-bin"),
				os: "linux",
				headless: true,
				i_know_what_im_doing: true,
			}),
		).rejects.toThrow("application.ini");
	});
});

describe("the browser option", () => {
	beforeEach(() => vi.stubEnv("CAMOUFOX_EXECUTABLE_PATH", ""));
	afterEach(() => vi.unstubAllEnvs());

	// Where a build keeps its executable and application.ini on each OS.
	const LAYOUTS: Record<string, [string, string]> = {
		lin: ["camoufox-bin", "application.ini"],
		mac: [
			"Camoufox.app/Contents/MacOS/camoufox",
			"Camoufox.app/Contents/Resources/application.ini",
		],
	};

	it.each(
		Object.keys(LAYOUTS),
	)("launches the selected build and never the paired one (#843, %s)", async (layout) => {
		isolateLaunch();
		const dir = path.join(SCRATCH, `selected-${layout}`);
		const [exe, ini] = LAYOUTS[layout].map((part) => path.join(dir, part));
		for (const file of [exe, ini]) {
			fs.mkdirSync(path.dirname(file), { recursive: true });
		}
		fs.writeFileSync(exe, "");
		fs.writeFileSync(ini, "[App]\nVersion=152.0.4\n");
		const paired = () => {
			throw new Error("resolved the paired build despite `browser`");
		};
		deps.ensureCamoufoxInstalled = paired as any;
		deps.launchPath = paired as any;
		deps.installedVerStr = paired;
		deps.selectedLaunchPath = (spec: string) => {
			expect(spec).toBe("152.0.4-beta.31");
			return exe;
		};
		const read: (string | null | undefined)[] = [];
		deps.validateConfig = (_config, p) => {
			read.push(p);
		};
		deps.getEnvVars = (_config, _os, p) => {
			read.push(p);
			return {};
		};
		let ffVersion: string | undefined;
		deps.fromFpgen = ((_fp: unknown, version: string) => {
			ffVersion = version;
			return {};
		}) as any;
		const options = await launch({
			browser: "152.0.4-beta.31",
			os: "linux",
			block_webgl: true,
			canvas_noise: false,
			headless: true,
			i_know_what_im_doing: true,
		});
		// The launcher hands Playwright the real path (#378); a temp dir on macOS is a symlink.
		const real = fs.realpathSync(exe);
		expect(options.executablePath).toBe(real);
		expect(read).toEqual([real, real]);
		expect(ffVersion).toBe("152");
	});

	it("refuses an executable_path too", async () => {
		isolateLaunch();
		await expect(
			launch({ browser: "beta.31", executable_path: BUNDLE_EXE, os: "linux" }),
		).rejects.toThrow("executable_path");
	});

	it("refuses CAMOUFOX_EXECUTABLE_PATH too", async () => {
		isolateLaunch();
		vi.stubEnv("CAMOUFOX_EXECUTABLE_PATH", BUNDLE_EXE);
		await expect(launch({ browser: "beta.31", os: "linux" })).rejects.toThrow(
			"CAMOUFOX_EXECUTABLE_PATH",
		);
	});

	it("never borrows the installed version for a named executable without application.ini", () => {
		deps.installedVerStr = () => "156.0.1-beta.33";
		expect(() =>
			utils.resolveVerstr(path.join(SCRATCH, "no-ini", "camoufox-bin")),
		).toThrow("application.ini");
	});
});

describe("test_executable_path_version_warning", () => {
	const bundle = (build: string) => {
		const dir = path.join(SCRATCH, `bundle-${build}`);
		fs.mkdirSync(dir, { recursive: true });
		fs.writeFileSync(
			path.join(dir, "version.json"),
			JSON.stringify({ version: "152.0.4", build }),
		);
		return path.join(dir, "camoufox-bin");
	};
	beforeEach(() => {
		deps.effectiveVersionMin = () => new Version("beta.30");
	});
	const runtimeWarnings = async (exe: string | null) => {
		const { error, warnings: caught } = await warnings.recordWarnings(() =>
			utils.warnIfExecutablePredatesPlaywright(exe),
		);
		if (error) throw error;
		return caught.filter((w) => w.category === "RuntimeWarning");
	};

	it("warns when the supplied build is too old, naming the symptom", async () => {
		const caught = await runtimeWarnings(bundle("beta.29"));
		expect(caught).toHaveLength(1);
		expect(caught[0].message).toMatch(/beta\.29.*beta\.30/);
		expect(caught[0].message).toContain("Browser.setDefaultViewport");
	});

	it.each([
		"beta.30",
		"beta.31",
	])("is silent when the build (%s) is new enough", async (build) => {
		expect(await runtimeWarnings(bundle(build))).toEqual([]);
	});

	it("is silent for a custom build with no version.json", async () => {
		fs.mkdirSync(path.join(SCRATCH, "dist"), { recursive: true });
		expect(
			await runtimeWarnings(path.join(SCRATCH, "dist", "camoufox-bin")),
		).toEqual([]);
	});

	it("is silent when no executable path was given", async () => {
		expect(await runtimeWarnings(null)).toEqual([]);
	});
});

describe("test_voices (launch half)", () => {
	beforeEach(() => stubHost());
	const cfgOptions = (extra: Record<string, any> = {}) => ({
		headless: true,
		i_know_what_im_doing: true,
		executable_path: BUNDLE_EXE,
		os: "macos",
		fingerprint_preset: fingerprints.getRandomPreset("macos", "152"),
		...extra,
	});
	const cfg = async (extra: Record<string, any> = {}) =>
		configOf(await launch(cfgOptions(extra)));

	it("pins the block flag by default", async () => {
		expect((await cfg())["voices:blockIfNotDefined"]).toBe(true);
	});

	it("lets the caller override the block flag", async () => {
		expect(
			(await cfg({ config: { "voices:blockIfNotDefined": false } }))[
				"voices:blockIfNotDefined"
			],
		).toBe(false);
	});

	it("keeps a caller's speech-dispatcher grid", async () => {
		const grid = {
			languages: [["English (America)", "en-US"]],
			variants: ["Adam"],
		};
		const c = await cfg({
			os: "linux",
			fingerprint_preset: undefined,
			config: { "voices:speechd": grid },
		});
		expect(c["voices:speechd"]).toEqual(grid);
		expect(c.voices).toBeUndefined();
	});

	it("fails closed when voice generation fails", async () => {
		deps.drawVoiceConfig = () => {
			throw new OSError("voice-manifests.json unreadable");
		};
		const { config, warned } = await launchWarning(
			cfgOptions(),
			"FallbackWarning",
			REPORT,
		);
		expect(warned).toBe(true);
		// An empty list plus the block flag means "no voices" -- never "all of
		// the host's".
		expect(config.voices).toEqual([]);
		expect(config["voices:blockIfNotDefined"]).toBe(true);
	});

	it.each([
		[["Alex:en-US:local"]],
		[[{ name: "Alex", lang: "en-US" }]],
		["Alex"],
	])("validateVoices rejects %j", (value) => {
		expect(() => utils.validateVoices(value)).toThrow(InvalidPropertyType);
	});

	it.each([
		[[]],
		[
			[
				{
					lang: "en-US",
					name: "Alex",
					voiceUri: "urn:moz-tts:osx:alex",
					isDefault: true,
					isLocalService: true,
				},
			],
		],
	])("validateVoices accepts %j", (value) => {
		expect(() => utils.validateVoices(value)).not.toThrow();
	});
});

describe.skipIf(!MODEL.ok)(
	"test_launch_geometry / test_identity_salt (fpgen draws)",
	() => {
		beforeEach(() => stubHost());

		const launchConfig = async (extra: Record<string, any>) =>
			configOf(
				await launch({
					os: "windows",
					i_know_what_im_doing: true,
					executable_path: BUNDLE_EXE,
					...extra,
				}),
			);
		const withDisplay = (
			screen: { maxWidth: number; maxHeight: number } | null,
		) => {
			deps.hasDisplay = () => true;
			deps.getScreenCons = () =>
				screen ? new fingerprints.Screen(screen) : null;
		};

		it("a virtual display is not a screen: the fingerprint is not shrunk to the 1x1 Xvfb", async () => {
			withDisplay({ maxWidth: 1, maxHeight: 1 });
			const config = await launchConfig({
				headless: false,
				virtual_display: ":99",
			});
			expect(config["screen.width"]).toBeGreaterThan(1);
			expect(config["screen.height"]).toBeGreaterThan(1);
			expect(config["window.outerWidth"]).toBeGreaterThan(1);
			for (const [key, value] of Object.entries(config)) {
				if (key.startsWith("screen.") || key.startsWith("window.outer")) {
					expect(value as number, key).toBeGreaterThanOrEqual(0);
				}
			}
		});

		const zoomedWindows = (dpr: number) => {
			// fpgen's 1920x1080 monitor recorded at a 110% browser zoom: every CSS
			// size shrunk by the zoom folded into the ratio.
			const fp = fingerprints.generateFingerprint({ os: "windows" }) as Record<
				string,
				any
			>;
			Object.assign(fp.screen, {
				width: 1760,
				height: 990,
				availWidth: 1760,
				availHeight: 946,
				availLeft: 0,
				availTop: 0,
			});
			Object.assign(fp.window, {
				devicePixelRatio: dpr,
				outerWidth: 1760,
				outerHeight: 953,
				screenX: -7,
				screenY: -7,
			});
			return fp;
		};

		it("a zoomed fpgen ratio claims the display it was recorded on", async () => {
			// A ratio no display offers is a zoom: repaired to the display's scale
			// with the geometry rescaled (test_launch_geometry.py).
			withDisplay({ maxWidth: 1920, maxHeight: 1080 });
			const config = await launchConfig({
				headless: true,
				fingerprint: zoomedWindows(1.0909090909090908),
			});
			expect(config["window.devicePixelRatio"]).toBe(1);
			expect([config["screen.width"], config["screen.height"]]).toEqual([
				1920, 1080,
			]);
			expect(config["screen.availHeight"]).toBe(1032);
		});

		it("a zoomed fpgen ratio follows the caller's render scale", async () => {
			// A caller's layout.css.devPixelsPerPx is the scale the page renders
			// at: the repair targets it, not the nearest step (1.75 for 1.818),
			// or the page reports one ratio and matches another in matchMedia.
			withDisplay({ maxWidth: 3840, maxHeight: 2160 });
			const drawn = 1.8181818181818181;
			const config = await launchConfig({
				headless: true,
				fingerprint: zoomedWindows(drawn),
				firefox_user_prefs: { "layout.css.devPixelsPerPx": "1" },
			});
			expect(config["window.devicePixelRatio"]).toBe(1);
			expect(config["screen.width"]).toBe(Math.round(1760 * drawn));
		});

		it("a real display scale from fpgen stays unmapped", async () => {
			withDisplay({ maxWidth: 1920, maxHeight: 1080 });
			const config = await launchConfig({
				headless: true,
				fingerprint: zoomedWindows(1.25),
			});
			expect("window.devicePixelRatio" in config).toBe(false);
			expect(config["screen.width"]).toBe(1760);
		});

		it("headful generated geometry never exceeds the display (15 draws)", async () => {
			withDisplay({ maxWidth: 1280, maxHeight: 720 });
			for (let attempt = 0; attempt < 15; attempt++) {
				// A drawn browser zoom would move the scale a Linux host measures the
				// display at, and past 1.25 the screen is kept (#700): pin it
				const config = await launchConfig({
					headless: false,
					firefox_user_prefs: { "layout.css.devPixelsPerPx": "1" },
				});
				for (const [key, bound] of [
					["screen.width", 1280],
					["screen.height", 720],
					["window.outerWidth", 1280],
					["window.outerHeight", 720],
				] as const) {
					expect(config[key], key).toBeLessThanOrEqual(bound);
				}
				expect(config["screen.availWidth"]).toBeLessThanOrEqual(
					config["screen.width"],
				);
				expect(config["screen.availHeight"]).toBeLessThan(
					config["screen.height"],
				);
				expect(config["window.outerWidth"]).toBeLessThanOrEqual(
					config["screen.availWidth"],
				);
				expect(config["window.outerHeight"]).toBeLessThanOrEqual(
					config["screen.availHeight"],
				);
			}
		});

		it("an unprobeable display is not clamped", async () => {
			withDisplay(null);
			let clamped = false;
			deps.clampScreenToDisplay = () => {
				clamped = true;
			};
			await launchConfig({ headless: false });
			expect(clamped).toBe(false);
		});

		it("never spoofs the inner window dimensions", async () => {
			for (const osName of ["linux", "windows", "macos"]) {
				for (let i = 0; i < 5; i++) {
					const config = await launchConfig({ os: osName });
					expect("window.innerWidth" in config, osName).toBe(false);
					expect("window.innerHeight" in config, osName).toBe(false);
				}
			}
		});

		it("a fixed fingerprint reproduces every draw", async () => {
			const fp = fingerprints.generateFingerprint({ os: "linux" });
			const drawn = (c: Record<string, any>) =>
				JSON.stringify(["fonts", "voices", "webGl:renderer"].map((k) => c[k]));
			const first = await launchConfig({ os: "linux", fingerprint: fp });
			const second = await launchConfig({ os: "linux", fingerprint: fp });
			expect(drawn(first)).toBe(drawn(second));
		});

		it("a fixed fingerprint claims one language behind one country (#628)", async () => {
			const { SELECTOR } = await import("../src/locales.js");
			const { Geolocation } = await import("../src/locales.js");
			deps.publicIpv6 = async () => null;
			deps.getGeolocation = async (_ip: string, _db?: string, seed?: number) =>
				new Geolocation(
					await SELECTOR.fromRegion("CH", seed),
					8.54,
					47.37,
					"Europe/Zurich",
				);
			const fp = fingerprints.generateFingerprint({ os: "linux" });
			const languages = new Set<string>();
			for (let i = 0; i < 40; i++) {
				const config = await launchConfig({
					os: "linux",
					fingerprint: fp,
					geoip: "203.0.113.7",
				});
				languages.add(config["locale:language"]);
			}
			expect(languages.size).toBe(1);
		});

		describe("at an exit with no shipped language (#783, #784)", () => {
			const EXIT = "203.0.113.7";
			const POSITION = {
				"geolocation:latitude": 62.01,
				"geolocation:longitude": -6.77,
			};
			beforeEach(async () => {
				const { SELECTOR, Geolocation } = await import("../src/locales.js");
				deps.publicIpv6 = async () => null;
				deps.getGeolocation = async (
					_ip: string,
					_db?: string,
					seed?: number,
					drawLocale = true,
				) =>
					new Geolocation(
						drawLocale ? await SELECTOR.fromRegion("FO", seed) : undefined,
						-6.77,
						62.01,
						"Atlantic/Faroe",
						undefined,
						"FO",
					);
			});

			it("names the ways out", async () => {
				// An explicit geoip looks the exit up whatever the config holds.
				for (const config of [undefined, POSITION]) {
					const failure = launchConfig({ os: "linux", geoip: EXIT, config });
					await expect(failure).rejects.toThrow(UnknownTerritory);
					await expect(failure).rejects.toThrow(
						/No language of FO has a Firefox build\. Pass locale, or leave geoip unset and set geolocation:latitude and geolocation:longitude in config, or pass geoip: false\./,
					);
				}
			});

			it.each([
				["locale", { locale: "fr-FR" }, "locale:language", "fr"],
				[
					"locale:language",
					{ config: { "locale:language": "fr" } },
					"locale:language",
					"fr",
				],
				[
					"navigator.language",
					{ config: { "navigator.language": "fr-FR" } },
					"navigator.language",
					"fr-FR",
				],
				[
					"headers.Accept-Language",
					{ config: { "headers.Accept-Language": "fr-FR" } },
					"headers.Accept-Language",
					"fr-FR",
				],
			])("a caller's %s gets the launch past it", async (_form, opts, key, value) => {
				const config = await launchConfig({
					os: "linux",
					geoip: EXIT,
					...opts,
				});
				expect(config[key]).toBe(value);
				expect(config.timezone).toBe("Atlantic/Faroe");
				expect(config["geolocation:latitude"]).toBe(62.01);
				expect(config["geolocation:longitude"]).toBe(-6.77);
				expect(config["webrtc:ipv4"]).toBe(EXIT);
			});

			it("a bare territory as the caller's locale still raises", async () => {
				const failure = launchConfig({
					os: "linux",
					geoip: EXIT,
					locale: "FO",
				});
				await expect(failure).rejects.toThrow(UnknownTerritory);
				await expect(failure).rejects.toThrow(
					/^No language of FO has a Firefox build\.$/,
				);
			});

			it("skipping the draw moves no other draw", async () => {
				// The draw has its own seed stream (localeSeed), so a launch that skips
				// it is the launch without geoip plus the exit's position, key for key.
				const fp = fingerprints.generateFingerprint({ os: "linux" });
				const placed = await launchConfig({
					os: "linux",
					fingerprint: fp,
					geoip: EXIT,
					locale: "fr-FR",
				});
				const plain = await launchConfig({
					os: "linux",
					fingerprint: fp,
					locale: "fr-FR",
				});
				// canvas:seed is drawn at random for every launch on a host that noises its canvas.
				const geoKeys = [
					"canvas:seed",
					"timezone",
					"geolocation:latitude",
					"geolocation:longitude",
					"webrtc:ipv4",
					"network:ipv4Only",
				];
				const without = (c: Record<string, any>) =>
					Object.fromEntries(
						Object.entries(c).filter(([k]) => !geoKeys.includes(k)),
					);
				expect(without(placed)).toEqual(without(plain));
				expect(placed.timezone).toBe("Atlantic/Faroe");
				expect("timezone" in plain).toBe(false);
			});
		});

		it("a caller user agent alone still fixes the drawn platform", async () => {
			// A Linux draw can carry another OS's platform beside its Linux oscpu.
			// The caller set only the user agent, so platform and oscpu follow it.
			const fp = fingerprints.generateFingerprint({ os: "linux" });
			fp.navigator.platform = "Win32";
			const config = await launchConfig({
				os: undefined,
				fingerprint: fp,
				config: { "navigator.userAgent": LINUX_UA },
			});
			expect(config["navigator.platform"]).toBe("Linux x86_64");
			expect(config["navigator.oscpu"]).toBe("Linux x86_64");
		});

		it("the caller's platform is kept when the user agent is set", async () => {
			const config = await launchConfig({
				os: undefined,
				config: {
					"navigator.userAgent": LINUX_UA,
					"navigator.platform": "Linux i686",
				},
			});
			expect(config["navigator.platform"]).toBe("Linux i686");
		});

		it("a fixed preset reproduces its fonts", async () => {
			const preset = fingerprints.getRandomPreset("windows", "150");
			const first = await launchConfig({ fingerprint_preset: preset });
			const second = await launchConfig({ fingerprint_preset: preset });
			expect(first.fonts).toEqual(second.fonts);
		});

		describe("fonts adds to the identity's list (#684)", () => {
			const MINE = "My Font";
			const preset = () => fingerprints.getRandomPreset("windows", "150");
			it("adds to the drawn list", async () => {
				const p = preset();
				const drawn = (await launchConfig({ fingerprint_preset: p })).fonts;
				expect(drawn.length).toBeGreaterThan(1);
				const added = await launchConfig({
					fingerprint_preset: p,
					fonts: [MINE],
				});
				expect(added.fonts).toEqual([...drawn, MINE]);
			});
			it("lists a family the draw holds once", async () => {
				const p = preset();
				const drawn = (await launchConfig({ fingerprint_preset: p })).fonts;
				const added = await launchConfig({
					fingerprint_preset: p,
					fonts: [MINE, drawn[0], MINE],
				});
				expect(added.fonts).toEqual([...drawn, MINE]);
			});
			it("custom_fonts_only claims the caller's alone", async () => {
				const added = await launchConfig({
					fingerprint_preset: preset(),
					fonts: [MINE],
					custom_fonts_only: true,
				});
				expect(added.fonts).toEqual([MINE]);
			});
			it("config fonts is a manual identity key and skips the draw", async () => {
				const config = await launchConfig({
					fingerprint_preset: preset(),
					config: { fonts: ["Menlo"] },
				});
				expect(config.fonts).toEqual(["Menlo"]);
			});
			it("fonts adds to the config's fonts", async () => {
				const config = await launchConfig({
					fingerprint_preset: preset(),
					config: { fonts: ["Menlo"] },
					fonts: [MINE],
				});
				expect(config.fonts).toEqual(["Menlo", MINE]);
			});
		});

		it("generates no audio seed", async () => {
			// Audio renders as stock: one value per CPU architecture
			// (ci/tribal-rules.yml: audio-is-not-noised).
			expect("audio:seed" in (await launchConfig({}))).toBe(false);
			const preset = fingerprints.getRandomPreset("windows", "150");
			for (const p of [undefined, preset]) {
				const context = fingerprints.generateContextFingerprint({
					os: "windows",
					preset: p,
				});
				expect("audio:seed" in context.config).toBe(false);
				expect(context.init_script).not.toContain("setAudioFingerprintSeed");
			}
		});

		it("warns once and drops an audio seed", async () => {
			const removed = (ws: { category: string; message: string }[]) =>
				ws.filter(
					(w) =>
						w.category === "FutureWarning" && w.message.includes("audio:seed"),
				);
			const launched = await warnings.recordWarnings(() =>
				utils.launchOptions({
					env: { HOME },
					os: "linux",
					i_know_what_im_doing: true,
					executable_path: BUNDLE_EXE,
					config: { "audio:seed": 9 },
				}),
			);
			expect(launched.error).toBeUndefined();
			const config = configOf(launched.result as Record<string, any>);
			expect("audio:seed" in config).toBe(false);
			expect(config.fonts.length).toBeGreaterThan(0);
			expect(removed(launched.warnings)).toHaveLength(1);
			expect(removed(launched.warnings)[0].message).toContain(
				"rendered exactly as stock Firefox",
			);

			const overrides = { "audio:seed": 7, timezone: "Pacific/Chatham" };
			const context = await warnings.recordWarnings(() =>
				fingerprints.generateContextFingerprint({
					os: "linux",
					config_overrides: overrides,
				}),
			);
			if (context.error) throw context.error;
			expect(removed(context.warnings)).toHaveLength(1);
			expect("audio:seed" in (context.result?.config ?? {})).toBe(false);
			expect(context.result?.config.timezone).toBe("Pacific/Chatham");
			expect(overrides).toEqual({
				"audio:seed": 7,
				timezone: "Pacific/Chatham",
			});
		});

		it.each([
			undefined,
			false,
		])("fingerprint_preset=%s never draws a preset", async (off) => {
			// False used to be checked with `!= null`, so it drew a random preset.
			deps.getRandomPreset = () => {
				throw new Error("preset drawn");
			};
			await launchConfig({ os: "linux", fingerprint_preset: off });
		});

		it("generates no glyph-spacing seed", async () => {
			// The noise was itself a fingerprint; the browser no longer has it.
			expect("fonts:spacing_seed" in (await launchConfig({}))).toBe(false);
			const context = fingerprints.generateContextFingerprint({ os: "linux" });
			expect("fonts:spacing_seed" in context.config).toBe(false);
			expect(context.init_script).not.toContain("setFontSpacingSeed");
		});

		it("every uncovered launch draws its own canvas seed", async () => {
			const seeds = new Set<number>();
			for (let i = 0; i < 40; i++) {
				const config = await launchConfig({
					os: "linux",
					headless: true,
					canvas_noise: false,
				});
				seeds.add(config["canvas:seed"]);
			}
			expect(seeds.size).toBe(40);
		});

		it("seeds the canvas setter in a context fingerprint", () => {
			const context = fingerprints.generateContextFingerprint({
				os: "linux",
				config_overrides: { "canvas:seed": 7 },
			});
			expect(context.config["canvas:seed"]).toBe(7);
			expect(context.init_script).toContain("setCanvasSeed(7)");
			const drawn = fingerprints.generateContextFingerprint({ os: "linux" });
			expect(drawn.init_script).toContain(
				`setCanvasSeed(${drawn.config["canvas:seed"]})`,
			);
		});

		it("config_overrides reach the config and the init script", () => {
			const context = fingerprints.generateContextFingerprint({
				os: "linux",
				config_overrides: { timezone: "Pacific/Chatham" },
			});
			expect(context.config.timezone).toBe("Pacific/Chatham");
			expect(context.init_script).toContain("Pacific/Chatham");
		});

		it("a failed font draw warns and uses the OS's font list", async () => {
			deps.generateRandomFontSubset = () => {
				throw new OSError("font-lists.json missing");
			};
			const { config, warned } = await launchWarning(
				{
					os: "windows",
					i_know_what_im_doing: true,
					executable_path: BUNDLE_EXE,
				},
				"FallbackWarning",
				"OSError: font-lists.json missing",
			);
			expect(warned).toBe(true);
			expect(config.fonts.length).toBeGreaterThan(0);
		});

		it("a preset keeps its own GPU (test_webgl.py)", async () => {
			const preset = fingerprints.loadPresets("152")?.presets.linux[0];
			const config = await launchConfig({
				os: "linux",
				fingerprint_preset: preset,
			});
			expect([config["webGl:vendor"], config["webGl:renderer"]]).toEqual([
				preset.webgl.unmaskedVendor,
				preset.webgl.unmaskedRenderer,
			]);
		});

		it("a preset GPU is checked against the host core count (test_coherence.py)", async () => {
			// The launch replaces the preset's cores with the host's after the
			// preset's GPU is read: the GPU has to fit the count that ships.
			const base = fingerprints.loadPresets("152")?.presets.macos[0];
			const preset = {
				...base,
				navigator: { ...base.navigator, hardwareConcurrency: 8 },
				screen: {
					...base.screen,
					width: 1440,
					height: 900,
					availWidth: 1440,
					availHeight: 875,
				},
				webgl: {
					...base.webgl,
					unmaskedVendor: "Intel Inc.",
					unmaskedRenderer: "Intel(R) HD Graphics 400, or similar",
				},
			};
			deps.fixHardwareConcurrency = (config, canPin) =>
				fingerprints.fixHardwareConcurrency(config, canPin, { cpuCount: 20 });
			const config = await launchConfig({
				os: "macos",
				fingerprint_preset: preset,
			});
			expect(config["navigator.hardwareConcurrency"]).toBe(20);
			expect(config["webGl:renderer"]).not.toContain("Intel");
		});

		it("a preset GPU fpgen has never seen raises", async () => {
			const preset = {
				...fingerprints.loadPresets("152")?.presets.windows[0],
				webgl: {
					unmaskedVendor: "Google Inc. (Acme)",
					unmaskedRenderer:
						"ANGLE (Acme, Acme GPU 9000 Direct3D11 vs_5_0 ps_5_0)",
				},
			};
			await expect(
				launchConfig({ os: "windows", fingerprint_preset: preset }),
			).rejects.toThrow(/Acme GPU 9000/);
		});

		it("an unknown webgl_config raises", async () => {
			await expect(
				launchConfig({
					os: "windows",
					webgl_config: ["Apple", "Apple M1, or similar"],
				}),
			).rejects.toThrow(/No recorded WebGL data/);
		});

		it("a device without WebGL2 turns WebGL2 off", async () => {
			const options = await launch({
				os: "windows",
				headless: true,
				i_know_what_im_doing: true,
				executable_path: BUNDLE_EXE,
				webgl_config: [
					"Google Inc. (Microsoft)",
					"ANGLE (Microsoft, Microsoft Basic Render Driver Direct3D11 vs_5_0 ps_5_0), or similar",
				],
			});
			expect(options.firefoxUserPrefs["webgl.enable-webgl2"]).toBe(false);
		});

		it("instantAnimations warns that it is detectable", async () => {
			const { warned } = await launchWarning(
				{
					os: "windows",
					executable_path: BUNDLE_EXE,
					config: { instantAnimations: true },
					i_know_what_im_doing: false,
				},
				"LeakWarning",
				"getComputedTiming",
			);
			expect(warned).toBe(true);
		});

		it("is_mobile warns that Camoufox is desktop-only", async () => {
			const { warned } = await launchWarning(
				{
					os: "windows",
					executable_path: BUNDLE_EXE,
					is_mobile: true,
					i_know_what_im_doing: false,
				},
				"LeakWarning",
				"built for desktops",
			);
			expect(warned).toBe(true);
		});

		it("keeps the caller's canvas seed", async () => {
			const config = await launchConfig({
				os: "linux",
				config: { "canvas:seed": 11 },
			});
			expect(config["canvas:seed"]).toBe(11);
		});

		it("a Windows fr-FR identity has French voices", async () => {
			for (let i = 0; i < 5; i++) {
				const config = await launchConfig({ os: "windows", locale: "fr-FR" });
				expect(
					new Set(config.voices.map((v: any) => v.lang)).has("fr-FR"),
				).toBe(true);
			}
		});

		it.each([
			"windows",
			"macos",
			"linux",
		])("every bundled %s preset launches with its own GPU", async (osName) => {
			const presets = fingerprints.loadPresets("150")?.presets[osName] ?? [];
			expect(presets.length).toBeGreaterThan(0);
			for (const [i, preset] of presets.entries()) {
				// The host reports the preset's own core count: the launch replaces
				// the preset's cores with the host's, and coherence drops an Intel Mac
				// IGP beside a count outside intelMacIgpCores, so the result would
				// follow the machine running the test (#271). The drop itself is
				// covered by "a preset GPU is checked against the host core count".
				deps.fixHardwareConcurrency = (config, canPin) =>
					fingerprints.fixHardwareConcurrency(config, canPin, {
						cpuCount: preset.navigator.hardwareConcurrency,
					});
				const config = await launchConfig({
					os: osName,
					fingerprint_preset: preset,
				});
				expect(config["webGl:parameters"], `${osName} ${i}`).toBeTruthy();
				expect(config["webGl:renderer"], `${osName} ${i}`).toBe(
					preset.webgl.unmaskedRenderer,
				);
			}
		}, 120_000);
	},
);

describe("cpu_affinity", () => {
	it("picks adjacent cores from a random start (test_identity_salt.TestAffinityPick)", () => {
		const cores = Array.from({ length: 16 }, (_, i) => i);
		const seen = new Set<string>();
		for (let n = 0; n < 200; n++) {
			const picked = cpuAffinity.pick(cores, 4);
			expect(picked).toHaveLength(4);
			expect(picked.every((c) => cores.includes(c))).toBe(true);
			expect(
				picked.some((s) =>
					[0, 1, 2, 3].every((i) => picked.includes((s + i) % 16)),
				),
			).toBe(true);
			seen.add(picked.join(","));
		}
		expect(seen.size).toBeGreaterThan(4);
	});

	it("parses a Linux cpu list", () => {
		expect(cpuAffinity.parseCpuList("0-3,8,10-11\n")).toEqual([
			0, 1, 2, 3, 8, 10, 11,
		]);
	});

	it("round-trips a Windows affinity mask", () => {
		expect(
			cpuAffinity.maskToCores(cpuAffinity.coresToMask([0, 2, 5, 63])),
		).toEqual([0, 2, 5, 63]);
	});

	it("pins only to a count the host can honour", () => {
		const options = (hc: number) => ({
			env: utils.getEnvVars(
				{ "navigator.hardwareConcurrency": hc },
				"win",
				BUNDLE_EXE,
			),
		});
		const cores = cpuAffinity.hostCores() ?? [];
		if (!cpuAffinity.supported() || cores.length < 3) return;
		expect(utils.pinnedCoreCount(options(2))).toBe(2);
		expect(utils.pinnedCoreCount(options(cores.length))).toBeNull();
		expect(utils.pinnedCoreCount({})).toBeNull();
	});

	it.runIf(process.platform === "linux")(
		"pins and restores this process on Linux",
		() => {
			if (!cpuAffinity.supported()) return;
			const before = cpuAffinity.hostCores() ?? [];
			if (before.length < 2) return;
			const previous = cpuAffinity.pin(process.pid, 1);
			try {
				expect(previous).toEqual(before);
				expect(cpuAffinity.hostCores()).toHaveLength(1);
			} finally {
				cpuAffinity.restore(process.pid, previous);
			}
			expect(cpuAffinity.hostCores()).toEqual(before);
		},
	);

	it.runIf(process.platform === "linux")(
		"a concurrent launch sees the host's cores, not another launch's pin",
		() => {
			if (!cpuAffinity.supported()) return;
			const host = cpuAffinity.hostCores() ?? [];
			if (host.length < 3) return;
			const options = utils.getEnvVars(
				{ "navigator.hardwareConcurrency": 2 },
				"win",
				BUNDLE_EXE,
			);
			const previous = cpuAffinity.pin(process.pid, 1);
			try {
				expect(cpuAffinity.hostCores()).toHaveLength(1);
				expect(cpuAffinity.hostCoreCount()).toBe(host.length);
				expect(fingerprints.hostCpuCount()).toBe(host.length);
				expect(utils.pinnedCoreCount({ env: options })).toBe(2);
			} finally {
				cpuAffinity.restore(process.pid, previous);
			}
		},
	);

	it("an unpinned launch waits for a pinned one to spawn and restore", async () => {
		const order: string[] = [];
		const pinned = cpuAffinity.withPinLock(async () => {
			await new Promise((r) => setTimeout(r, 30));
			order.push("pinned launch restored");
		});
		const unpinned = cpuAffinity.withUnpinnedLaunch(async () => {
			order.push("unpinned launch spawned");
		});
		await Promise.all([pinned, unpinned]);
		expect(order).toEqual([
			"pinned launch restored",
			"unpinned launch spawned",
		]);
	});
});

describe("test_caller_config_kept", () => {
	beforeEach(() => stubHost());
	const MAC = {
		"navigator.userAgent": MAC_UA,
		"navigator.platform": "MacIntel",
		"webGl:vendor": "Apple",
		"webGl:renderer": "Apple M1, or similar",
		"screen.width": 1512,
		"screen.height": 982,
	};
	const launchMac = (config: Record<string, any>, key: string) =>
		launchWarning(
			{
				headless: true,
				i_know_what_im_doing: true,
				executable_path: BUNDLE_EXE,
				os: "macos",
				config,
			},
			"LeakWarning",
			`LEAK: config sets ${key}`,
		);

	it("keeps an incoherent caller value and warns", async () => {
		const depth = await launchMac(
			{ ...MAC, "screen.colorDepth": 24 },
			"screen.colorDepth",
		);
		expect(depth.config["screen.colorDepth"]).toBe(24);
		expect(depth.config["screen.pixelDepth"] ?? 24).toBe(24);
		expect(depth.warned).toBe(true);
		const dpr = await launchMac(
			{ ...MAC, "window.devicePixelRatio": 1.5 },
			"window.devicePixelRatio",
		);
		expect(dpr.config["window.devicePixelRatio"]).toBe(1.5);
		expect(dpr.warned).toBe(true);
		// An Intel Mac GPU behind a notched panel only Apple Silicon Macs have.
		const intel = "Intel(R) HD Graphics 400, or similar";
		const gpu = await launchMac(
			{ ...MAC, "webGl:vendor": "Intel Inc.", "webGl:renderer": intel },
			"webGl:renderer",
		);
		expect(gpu.config["webGl:renderer"]).toBe(intel);
		expect(gpu.warned).toBe(true);
	});

	it("keeps a nominal 175% ratio and warns with the rendered one (#762)", async () => {
		const launchWin = (ratio: number) =>
			launchWarning(
				{
					headless: true,
					i_know_what_im_doing: true,
					executable_path: BUNDLE_EXE,
					os: "windows",
					config: {
						"navigator.userAgent": WIN_UA,
						"navigator.platform": "Win32",
						"window.devicePixelRatio": ratio,
					},
				},
				"LeakWarning",
				"LEAK: config sets window.devicePixelRatio",
			);
		const nominal = await launchWin(1.75);
		expect(nominal.config["window.devicePixelRatio"]).toBe(1.75);
		expect(nominal.warned).toBe(true);
		expect(nominal.message).toContain(String(60 / 34));
		const rendered = await launchWin(60 / 34);
		expect(rendered.config["window.devicePixelRatio"]).toBe(60 / 34);
		expect(rendered.warned).toBe(false);
	});

	it("is silent when the caller's values are coherent", async () => {
		const kept = await launchMac(
			{
				...MAC,
				"screen.colorDepth": 30,
				"screen.pixelDepth": 30,
				"window.devicePixelRatio": 2,
			},
			"",
		);
		expect(kept.config["screen.colorDepth"]).toBe(30);
		expect(kept.warned).toBe(false);
	});

	it("draws colorDepth 30 for an Apple Silicon identity", async () => {
		const drawn = await launchMac(
			{
				"navigator.userAgent": MAC_UA,
				"webGl:vendor": "Apple",
				"webGl:renderer": "Apple M1, or similar",
			},
			"",
		);
		expect(drawn.config["screen.colorDepth"]).toBe(30);
		expect(drawn.config["screen.pixelDepth"]).toBe(30);
		expect(drawn.warned).toBe(false);
	});
});

// python/tests/test_cpu.py, an empty key the caller set (#744).
describe.each([
	["cpu:arch", "cpu:arch must be one of ('x86', 'arm'), not ''"],
	["cpu:manufacturer", "cpu:manufacturer must name a CPU maker, not ''"],
])("an empty %s", (key, message) => {
	it("is refused by a launch", async () => {
		await expect(
			launch({
				config: { [key]: "" },
				os: "linux",
				headless: true,
				executable_path: BUNDLE_EXE,
			}),
		).rejects.toThrow(message);
	});

	it("is refused in a context's overrides", () => {
		expect(() =>
			fingerprints.generateContextFingerprint({
				os: "linux",
				config_overrides: { [key]: "" },
			}),
		).toThrow(message);
	});
});

describe("a caller's user agent of another Firefox (#885)", () => {
	beforeEach(() => {
		stubHost();
		deps.installedVerStr = () => "159.0-beta.1";
	});
	const ua = (major: number) =>
		`Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:${major}.0) Gecko/20100101 Firefox/${major}.0`;
	const run = async (options: Record<string, any>) => {
		const {
			result,
			error,
			warnings: caught,
		} = await warnings.recordWarnings(() =>
			utils.launchOptions({
				env: { HOME },
				os: "macos",
				headless: true,
				i_know_what_im_doing: true,
				...options,
			}),
		);
		if (error) throw error;
		const messages = caught
			.filter((w) => w.category === "LeakWarning")
			.map((w) => w.message);
		return {
			config: configOf(result as Record<string, any>),
			messages,
			other: messages.filter((m) => m.startsWith("LEAK: config sets")),
		};
	};

	it.each([
		"navigator.userAgent",
		"headers.User-Agent",
	])("keeps %s and warns, naming both", async (key) => {
		const { config, other } = await run({
			config: { "navigator.userAgent": ua(159), [key]: ua(150) },
		});
		expect(config[key]).toBe(ua(150));
		expect(other).toHaveLength(1);
		for (const text of [key, "Firefox 150", "Firefox 159"])
			expect(other[0]).toContain(text);
	});

	it("is silent for the running Firefox and for a drawn launch", async () => {
		const same = {
			"navigator.userAgent": ua(159),
			"headers.User-Agent": ua(159),
		};
		expect((await run({ config: same })).other).toEqual([]);
		expect((await run({})).other).toEqual([]);
	});

	it("leaves ff_version with its own warning and its user agent", async () => {
		// The drawn user agent, rewritten to ff_version as fromFpgen does it.
		deps.fromFpgen = (_fp: unknown, ffVersion?: string) => ({
			"navigator.userAgent": ua(Number(ffVersion)),
		});
		const drawn = await run({ ff_version: 150, i_know_what_im_doing: false });
		expect(drawn.config["navigator.userAgent"]).toBe(ua(150));
		expect(drawn.other).toEqual([]);
		expect(
			drawn.messages.some((m) => m.startsWith("Spoofing the Firefox version")),
		).toBe(true);
	});

	it("neither warns nor fails when the version is unknown", async () => {
		deps.installedVerStr = () => {
			throw new OSError("no version");
		};
		const { config, other } = await run({
			ff_version: 159,
			config: { "navigator.userAgent": ua(150) },
		});
		expect(config["navigator.userAgent"]).toBe(ua(150));
		expect(other).toEqual([]);
	});
});

describe("an empty cpu:arch beside other launch options", () => {
	const refusal = "cpu:arch must be one of ('x86', 'arm'), not ''";

	it("is refused by a preset launch", async () => {
		await expect(
			launch({
				config: { "cpu:arch": "" },
				fingerprint_preset: fingerprints.getRandomPreset("windows", "150"),
				os: "windows",
				headless: true,
				executable_path: BUNDLE_EXE,
			}),
		).rejects.toThrow(refusal);
	});

	it("is refused before any leak warning", async () => {
		const { error, warnings: caught } = await warnings.recordWarnings(() =>
			utils.launchOptions({
				env: { HOME },
				config: { "cpu:arch": "", timezone: "Asia/Tokyo" },
				os: "linux",
				headless: true,
				executable_path: BUNDLE_EXE,
			}),
		);
		expect((error as Error).message).toBe(refusal);
		expect(caught.filter((w) => w.category === "LeakWarning")).toEqual([]);
	});
});

describe("a navigator.userAgent of another OS than the preset's", () => {
	beforeEach(() => stubHost());
	const MAC_UA =
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0";
	const opts = (config: Record<string, any>) => ({
		config,
		fingerprint_preset: true,
		os: "windows",
		headless: true,
		i_know_what_im_doing: true,
		executable_path: BUNDLE_EXE,
	});

	it("is kept, with the OS's fonts and voices, and warned about", async () => {
		const { config, warned } = await launchWarning(
			opts({ "navigator.userAgent": MAC_UA }),
			"LeakWarning",
			"which no real machine presents",
		);
		expect(warned).toBe(true);
		expect(config.fonts).toContain("Helvetica Neue");
		expect(config["navigator.platform"]).toBe("Win32");
		expect(config.voices[0].voiceUri).toMatch(/^urn:moz-tts:osx:/);
	});

	it.each([
		[
			"a fingerprint",
			() => ({
				fingerprint: fingerprints.generateFingerprint({ os: "windows" }),
			}),
		],
		["a drawn identity", () => ({})],
	])("is kept and warned about beside %s", async (_, source) => {
		const { fingerprint_preset: _preset, ...rest } = opts({
			"navigator.userAgent": MAC_UA,
		});
		const { config, warned } = await launchWarning(
			{ ...rest, ...source() },
			"LeakWarning",
			"which no real machine presents",
		);
		expect(warned).toBe(true);
		expect(config.fonts).toContain("Helvetica Neue");
		expect(config["navigator.platform"]).toBe("Win32");
	});

	it("keeps a voice list the caller set", async () => {
		const mine = [
			{
				lang: "en-US",
				name: "Mine",
				voiceUri: "urn:mine",
				isDefault: true,
				isLocalService: true,
			},
		];
		const { config } = await launchWarning(
			opts({ voices: mine }),
			"LeakWarning",
			"",
		);
		expect(config.voices).toEqual(mine);
		expect(config["voices:speechd"]).toBeUndefined();
	});
});

describe("an empty navigator.userAgent", () => {
	const refusal = "navigator.userAgent must be a user agent string, not ''";
	const config = () => ({ "navigator.userAgent": "" });

	it.each([
		["a drawn", () => undefined],
		["a preset", () => fingerprints.getRandomPreset("windows", "150")],
	])("is refused by %s launch", async (_, preset) => {
		await expect(
			launch({
				config: config(),
				fingerprint_preset: preset(),
				os: "windows",
				headless: true,
				executable_path: BUNDLE_EXE,
			}),
		).rejects.toThrow(refusal);
	});

	it("is refused in a context's overrides", () => {
		expect(() =>
			fingerprints.generateContextFingerprint({
				os: "linux",
				config_overrides: config(),
			}),
		).toThrow(refusal);
	});

	const emptyUaPreset = () => {
		const preset = fingerprints.getRandomPreset("windows", "150") as any;
		return { ...preset, navigator: { ...preset.navigator, userAgent: "" } };
	};

	it("is refused in a launch's preset", async () => {
		await expect(
			launch({
				fingerprint_preset: emptyUaPreset(),
				os: "windows",
				headless: true,
				executable_path: BUNDLE_EXE,
			}),
		).rejects.toThrow(refusal);
	});

	it("is refused in a context's preset", () => {
		expect(() =>
			fingerprints.generateContextFingerprint({ preset: emptyUaPreset() }),
		).toThrow(refusal);
	});

	it("is refused before any leak warning", async () => {
		const { error, warnings: caught } = await warnings.recordWarnings(() =>
			utils.launchOptions({
				env: { HOME },
				config: config(),
				os: "linux",
				headless: true,
				executable_path: BUNDLE_EXE,
			}),
		);
		expect((error as Error | undefined)?.message).toBe(refusal);
		expect(caught.filter((w) => w.category === "LeakWarning")).toEqual([]);
	});
});
