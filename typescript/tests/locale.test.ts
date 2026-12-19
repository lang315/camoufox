import * as fs from "node:fs";
import * as path from "node:path";
import { describe, expect, it } from "vitest";
import { InvalidLocale, UnknownTerritory } from "../src/exceptions.js";
import { localeSeed } from "../src/fingerprints.js";
import {
	handleLocale,
	handleLocales,
	Locale,
	normalizeLocale,
	SELECTOR,
	SHIPPED_LANGUAGES,
} from "../src/locales.js";

describe("normalizeLocale", () => {
	it("splits language and region", () => {
		const locale = normalizeLocale("en-US");
		expect(locale.language).toBe("en");
		expect(locale.region).toBe("US");
		expect(locale.asString).toBe("en-US");
	});

	// Parity with pythonlib: the script is the LANGUAGE's Suppress-Script
	// (record['Suppress-Script']), not the tag's explicit script subtag.
	it("uses the language's suppress-script, not the tag's", () => {
		const locale = normalizeLocale("zh-Hans-CN");
		expect(locale.language).toBe("zh");
		expect(locale.script).toBeUndefined();
		expect(locale.region).toBe("CN");
	});

	it("adds the implicit suppress-script", () => {
		expect(normalizeLocale("en-US").script).toBe("Latn");
		expect(normalizeLocale("fr-FR").script).toBe("Latn");
	});

	it("rejects a locale with no region", () => {
		expect(() => normalizeLocale("en")).toThrow(InvalidLocale);
	});

	it("rejects nonsense", () => {
		expect(() => normalizeLocale("not a locale")).toThrow(InvalidLocale);
	});
});

describe("Locale.asConfig", () => {
	it("emits the intl config keys", () => {
		expect(normalizeLocale("fr-FR").asConfig()).toEqual({
			"locale:language": "fr",
			"locale:region": "FR",
			"locale:script": "Latn",
		});
	});

	it("omits the script when the language has no suppress-script", () => {
		expect(normalizeLocale("zh-Hant-TW").asConfig()).toEqual({
			"locale:language": "zh",
			"locale:region": "TW",
		});
	});
});

describe("the languages Firefox ships a build for (#783)", () => {
	const drawn = async (territory: string) => {
		const languages = new Set<string>();
		for (let seed = 0; seed < 2000; seed++) {
			languages.add((await SELECTOR.fromRegion(territory, seed)).language);
		}
		return languages;
	};

	it("keeps Germany to its shipped languages and Kenya to English", async () => {
		const de = await drawn("DE");
		expect(de.has("bar") || de.has("nds")).toBe(false);
		expect(de.has("de") && de.has("en")).toBe(true);
		const ke = await drawn("KE");
		expect(ke.has("en")).toBe(true);
		for (const language of ke)
			expect(["en", "ar", "pa", "gu"]).toContain(language);
	});

	it("matches on the base language", async () => {
		for (const language of ["zh", "pt", "hi", "sr"]) {
			expect(SHIPPED_LANGUAGES.has(language)).toBe(true);
		}
		expect(SHIPPED_LANGUAGES.has("yue")).toBe(false);
		expect((await SELECTOR.fromRegion("TW", 1)).language).toBe("zh");
	});

	it("refuses a territory none of whose languages is shipped", async () => {
		for (const territory of ["AQ", "BV", "FO", "LA"]) {
			await expect(SELECTOR.fromRegion(territory)).rejects.toThrow(
				UnknownTerritory,
			);
		}
	});

	it("still draws a language Firefox ships no build for when the caller chose it", async () => {
		expect((await SELECTOR.fromLanguage("sw", 1)).language).toBe("sw");
	});
});

describe("a region the registry lacks (#562)", () => {
	it("gives a Kosovo locale one of its languages, with no region", async () => {
		const shares: Record<string, number> = {};
		for (let seed = 0; seed < 4000; seed++) {
			const locale = await SELECTOR.fromRegion("XK", seed);
			expect(locale.region).toBeUndefined();
			shares[locale.language] = (shares[locale.language] ?? 0) + 1;
		}
		// territoryInfo.xml: sq 92, aln 74, sr 5, sr_Latn 5 (percent of the population).
		// Firefox ships no Albanian-Gheg build (#783): the draw is sq 92 against sr 10.
		expect(Object.keys(shares).sort()).toEqual(["sq", "sr"]);
		expect(shares.sq / 4000).toBeGreaterThan(0.88);
		expect(shares.sq / 4000).toBeLessThan(0.92);
	});

	it("keeps the language's suppress-script, as sq-AL does", async () => {
		let sq: Locale | undefined;
		for (let seed = 0; !sq; seed++) {
			const locale = await SELECTOR.fromRegion("XK", seed);
			if (locale.language === "sq") sq = locale;
		}
		expect(sq.script).toBe(normalizeLocale("sq-AL").script);
	});

	it("stays strict for a caller's tag", () => {
		expect(() => normalizeLocale("sq-XK")).toThrow(InvalidLocale);
	});

	it("is spoken to the browser through navigator.language", () => {
		expect(new Locale("sq", undefined, "Latn").asConfig()).toEqual({
			"locale:language": "sq",
			"locale:script": "Latn",
			"navigator.language": "sq",
		});
	});

	it("replaces a region the caller set", async () => {
		const config: Record<string, any> = { "locale:region": "FR" };
		await handleLocales("XK", config, 1);
		expect(config["locale:region"]).toBeUndefined();
		expect(config["navigator.language"]).toBe(config["locale:language"]);
	});

	it("keeps a navigator.language the caller set, over the carrier of the drawn one", async () => {
		const config: Record<string, any> = { "navigator.language": "de-DE" };
		await handleLocales("XK", config, 1);
		expect(config["navigator.language"]).toBe("de-DE");
	});

	it("keeps a navigator.language the caller set, whatever it equals", async () => {
		// It equals locale:language here, so a launcher that decided where the key came from
		// by comparing values would clear it.
		for (const locale of ["fr-FR", "XK"]) {
			const config: Record<string, any> = {
				"navigator.language": "sq",
				"locale:language": "sq",
			};
			await handleLocales(locale, config, 1);
			expect(config["navigator.language"], locale).toBe("sq");
		}
	});
});

describe("handleLocale", () => {
	it("resolves a bare region to a plausible language", async () => {
		const locale = await handleLocale("JP");
		expect(locale.region).toBe("JP");
		expect(locale.language).toBeTruthy();
	});

	it("passes a full tag straight through", async () => {
		expect((await handleLocale("pt-BR")).asString).toBe("pt-BR");
	});

	it("keeps a bare language when the region is not required", async () => {
		expect((await handleLocale("de", true)).asString).toBe("de");
	});

	it("says that no language of a territory has a Firefox build, rather than that it is no region (#783)", async () => {
		for (const territory of ["FO", "AQ"]) {
			await expect(handleLocale(territory, false, 1)).rejects.toThrow(
				new UnknownTerritory(
					`No language of ${territory} has a Firefox build.`,
				),
			);
		}
		await expect(handleLocale("QQ", false, 1)).rejects.toThrow(
			/Must be either a region/,
		);
	});
});

describe("handleLocales", () => {
	it("uses the first locale for the intl config", async () => {
		const config: Record<string, any> = {};
		await handleLocales("fr-FR", config);
		expect(config["locale:language"]).toBe("fr");
		expect(config["locale:region"]).toBe("FR");
		expect(config["locale:all"]).toBeUndefined();
	});

	it("writes locale:all for a comma-separated list, deduplicated", async () => {
		const config: Record<string, any> = {};
		await handleLocales("en-US, fr-FR, en-US, de", config);
		expect(config["locale:language"]).toBe("en");
		expect(config["locale:all"]).toBe("en-US, fr-FR, de");
	});

	it("accepts an array as well as a string", async () => {
		const config: Record<string, any> = {};
		await handleLocales(["es-ES", "ca-ES"], config);
		expect(config["locale:all"]).toBe("es-ES, ca-ES");
	});
});

describe("StatisticalLocaleSelector", () => {
	it("sums like numpy (pairwise)", async () => {
		const { pairwiseSum } = await import("../src/locales.js");
		// Values from numpy: 200 x 0.1 sums to 20.0 pairwise (20.000000000000014
		// sequentially); the 115-element one exercises the 8-way unroll + tail.
		expect(pairwiseSum(Array.from({ length: 200 }, () => 0.1))).toBe(20);
		const mixed = Array.from({ length: 23 }, () => [
			0.3, 0.7, 1.1, 2.9, 0.01,
		]).flat();
		expect(pairwiseSum(mixed)).toBe(115.22999999999999);
		expect(pairwiseSum([1, 2, 3])).toBe(6);
	});

	// CPython's, printed by:
	//   from camoufox.locales import SELECTOR, handle_locales
	//   [SELECTOR.from_region('CH', s).as_string for s in seeds]
	//   [SELECTOR.from_language('en', s).as_string for s in seeds]
	//   handle_locales(['CH', 'de'], config, 7)
	const SEEDS = [0, 1, 2, 3, 12345, 4294967295];

	it("draws a territory's language as pythonlib does for a seed", async () => {
		const drawn = await Promise.all(
			SEEDS.map(async (s) => (await SELECTOR.fromRegion("CH", s)).asString),
		);
		expect(drawn).toEqual([
			"fr-CH",
			"de-CH",
			"it-CH",
			"de-CH",
			"de-CH",
			"en-CH",
		]);
	});

	it("draws a language's region as pythonlib does for a seed", async () => {
		const drawn = await Promise.all(
			SEEDS.map(async (s) => (await SELECTOR.fromLanguage("en", s)).asString),
		);
		expect(drawn).toEqual([
			"en-US",
			"en-DE",
			"en-US",
			"en-GB",
			"en-IT",
			"en-PK",
		]);
	});

	it("draws every locale of a list from the one seed", async () => {
		const config: Record<string, any> = {};
		await handleLocales(["CH", "de"], config, 7);
		expect(config).toEqual({
			"locale:region": "CH",
			"locale:language": "de",
			"locale:script": "Latn",
			"locale:all": "de-CH, de",
		});
	});

	it("draws a new locale each time without a seed", async () => {
		const drawn = new Set<string>();
		for (let i = 0; i < 60; i++) {
			drawn.add((await SELECTOR.fromRegion("CH")).asString);
		}
		expect(drawn.size).toBeGreaterThan(1);
	});
});

// goapi/testdata/locale-seed-vectors.json is the seed pythonlib's launch_options
// draws the locale with for an identity, and what it draws (#628);
// ci/tests/test_goapi_locale_vectors.py regenerates it and fails on drift.
describe("the identity's locale seed (pythonlib parity)", () => {
	const cases: Array<{
		userAgent: string;
		platform: string;
		width: number;
		height: number;
		cores: number;
		salt: string;
		seed: number;
		input: string;
		config: Record<string, string>;
	}> = JSON.parse(
		fs.readFileSync(
			path.join(__dirname, "../../goapi/testdata/locale-seed-vectors.json"),
			"utf-8",
		),
	);

	it("hashes the same seed and draws the same locale", async () => {
		expect(cases.length).toBeGreaterThan(0);
		for (const c of cases) {
			const seed = localeSeed(
				{
					"navigator.userAgent": c.userAgent,
					"navigator.platform": c.platform,
					"screen.width": c.width,
					"screen.height": c.height,
					"navigator.hardwareConcurrency": c.cores,
				},
				BigInt(c.salt),
			);
			expect(seed, `${c.platform} ${c.salt}`).toBe(c.seed);
			const drawn: Record<string, any> = {};
			await handleLocales(c.input, drawn, seed);
			expect(drawn, `${c.input} at seed ${seed}`).toEqual(c.config);
		}
	});
});
