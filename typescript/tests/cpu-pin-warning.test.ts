/**
 * Mirrors python/tests/test_cpu_pin_warning.py: a CPU pin the system refuses is
 * a warning, not silence (#796). The host is faked, so this runs on any OS.
 */
import { afterEach, expect, it, vi } from "vitest";

const platform = process.platform;
const OPTIONS = {
	env: {
		CAMOU_CONFIG_1: JSON.stringify({ "navigator.hardwareConcurrency": 2 }),
	},
};

afterEach(() => {
	Object.defineProperty(process, "platform", { value: platform });
	vi.doUnmock("node:child_process");
	vi.doUnmock("node:fs");
	vi.resetModules();
});

/** The pin's warnings from one launch on a host of 8 cores, faked as `os`. */
async function launchOn(
	os: NodeJS.Platform,
	{
		command = (): string => "",
		status = "Cpus_allowed_list:\t0-7",
	}: { command?: (args: string[]) => string; status?: string } = {},
): Promise<string[]> {
	vi.resetModules();
	vi.doMock("node:child_process", async (importOriginal) => ({
		...(await importOriginal<typeof import("node:child_process")>()),
		execFileSync: (_file: string, args: string[]) => command(args),
	}));
	vi.doMock("node:fs", async (importOriginal) => {
		const fs = await importOriginal<typeof import("node:fs")>();
		return {
			...fs,
			readFileSync: (file: any, options: any) =>
				String(file).startsWith("/proc/")
					? status
					: fs.readFileSync(file, options),
		};
	});
	const { NewBrowser } = await import("../src/sync_api.js");
	const { recordWarnings } = await import("../src/warnings.js");
	// After the imports: native dependencies pick their binary by platform
	Object.defineProperty(process, "platform", { value: os });
	const firefox = { launchPersistentContext: async () => ({}) };
	const { error, warnings } = await recordWarnings(() =>
		NewBrowser(firefox as any, {
			from_options: OPTIONS,
			persistent_context: true,
		}),
	);
	if (error) throw error;
	return warnings
		.filter((w) => w.category === "LeakWarning")
		.map((w) => w.message);
}

const refuse = (flag: string) => (args: string[]) => {
	if (args.includes(flag)) throw new Error("Operation not permitted");
	return "";
};

it.each([
	["taskset refuses", { command: refuse("-p") }, "taskset could not change"],
	["the cores cannot be read", { status: "" }, "could not be read"],
])("warns once on Linux when %s", async (_, host, reason) => {
	const messages = await launchOn("linux", host);
	expect(messages).toHaveLength(1);
	expect(messages[0]).toContain(reason);
	expect(messages[0]).toContain(
		"measure more cores than navigator.hardwareConcurrency claims",
	);
});

it.each([
	["unread", "0", "could not be read"],
	["refused", "255", "refused the affinity mask"],
])("warns once on Windows when the mask is %s", async (_, mask, reason) => {
	const messages = await launchOn("win32", {
		command: (args) => {
			const script = args.at(-1) ?? "";
			if (script.includes("ProcessorAffinity =")) throw new Error("denied");
			return mask;
		},
	});
	expect(messages).toHaveLength(1);
	expect(messages[0]).toContain(reason);
});

it("is silent when the pin takes", async () => {
	expect(await launchOn("linux")).toEqual([]);
});

it("is silent on a host that cannot pin", async () => {
	expect(await launchOn("darwin", { command: refuse("-p") })).toEqual([]);
});
