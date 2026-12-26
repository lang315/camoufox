/**
 * Mirrors python/tests/test_virtdisplay.py: the screen-geometry
 * resolution and the Xvfb argument vector (no X server needed), plus the real
 * Xvfb lifecycle when Xvfb is installed (Linux only).
 *
 * VIRTDISPLAY_TEST_N controls the concurrent-launch count (default 50).
 */
import { execFileSync, spawn, spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
	CannotExecuteXorg,
	CannotExecuteXvfb,
	VirtualDisplayNotSupported,
} from "../src/exceptions.js";
import { type GpuDevice, GpuDisplay } from "../src/gpudisplay.js";
import {
	COMPOSITE_ENV_VAR,
	DEFAULT_SCREEN,
	DISPLAYFD_READ_TIMEOUT_MS,
	EXIT_REAP_TIMEOUT_MS,
	SCREEN_ENV_VAR,
	STDERR_TAIL_BYTES,
	VirtualDisplay,
	X11,
} from "../src/virtdisplay.js";
import { PYTHON } from "./golden-setup.js";
import { prerequisite } from "./prereq.js";

afterEach(() => {
	delete process.env[SCREEN_ENV_VAR];
	delete process.env[COMPOSITE_ENV_VAR];
});

describe("screen geometry", () => {
	it("defaults to 1x1x24", () => {
		expect(new VirtualDisplay().screen).toBe(DEFAULT_SCREEN);
		expect(DEFAULT_SCREEN).toBe("1x1x24");
	});

	it("accepts an explicit constructor override", () => {
		expect(new VirtualDisplay(false, "800x600x16").screen).toBe("800x600x16");
	});

	it("reads WxH from the env var and appends a depth of 24", () => {
		process.env[SCREEN_ENV_VAR] = "1920x1080";
		expect(new VirtualDisplay().screen).toBe("1920x1080x24");
	});

	it("reads WxHxD from the env var verbatim", () => {
		process.env[SCREEN_ENV_VAR] = "1920x1080x16";
		expect(new VirtualDisplay().screen).toBe("1920x1080x16");
	});

	it("falls back to the default for an empty env var", () => {
		process.env[SCREEN_ENV_VAR] = "   ";
		expect(new VirtualDisplay().screen).toBe(DEFAULT_SCREEN);
	});

	it("rejects malformed geometry rather than handing Xvfb junk", () => {
		for (const bad of ["1920", "1920x", "axb", "1920x1080x24x8", "0x1080"]) {
			process.env[SCREEN_ENV_VAR] = bad;
			expect(() => new VirtualDisplay()).toThrow(VirtualDisplayNotSupported);
		}
	});
});

describe("xvfbArgs", () => {
	it("passes the resolved screen through to -screen 0", () => {
		const args = new VirtualDisplay(false, "1280x720x24").xvfbArgs;
		const idx = args.indexOf("-screen");
		expect(idx).toBeGreaterThanOrEqual(0);
		expect(args[idx + 1]).toBe("0");
		expect(args[idx + 2]).toBe("1280x720x24");
	});

	it("enables COMPOSITE by default", () => {
		const args = new VirtualDisplay().xvfbArgs;
		expect(args[args.indexOf("COMPOSITE") - 1]).toBe("+extension");
	});

	it("disables COMPOSITE via the env escape hatch", () => {
		process.env[COMPOSITE_ENV_VAR] = "0";
		const args = new VirtualDisplay().xvfbArgs;
		expect(args[args.indexOf("COMPOSITE") - 1]).toBe("-extension");
	});

	it("disables COMPOSITE via the constructor", () => {
		const args = new VirtualDisplay(false, undefined, false).xvfbArgs;
		expect(args[args.indexOf("COMPOSITE") - 1]).toBe("-extension");
	});

	it("reads the COMPOSITE env var as pythonlib does", () => {
		const values = [null, "", "0", " 0 ", "false", "False", "1", "true", "no"];
		const python = spawnSync(
			PYTHON,
			[
				"-c",
				"import json, os, sys\n" +
					"from camoufox.virtdisplay import COMPOSITE_ENV_VAR, VirtualDisplay\n" +
					"out = []\n" +
					"for v in json.loads(sys.argv[1]):\n" +
					"    os.environ.pop(COMPOSITE_ENV_VAR, None)\n" +
					"    if v is not None: os.environ[COMPOSITE_ENV_VAR] = v\n" +
					"    out.append(VirtualDisplay().composite)\n" +
					"print(json.dumps(out))",
				JSON.stringify(values),
			],
			{ encoding: "utf-8" },
		);
		expect(python.status, python.stderr).toBe(0);
		const ours = values.map((v) => {
			if (v === null) delete process.env[COMPOSITE_ENV_VAR];
			else process.env[COMPOSITE_ENV_VAR] = v;
			return new VirtualDisplay().composite;
		});
		expect(ours).toEqual(JSON.parse(python.stdout));
	});

	it("keeps GLX on and the cursor off", () => {
		const args = new VirtualDisplay().xvfbArgs;
		expect(args[args.indexOf("GLX") - 1]).toBe("+extension");
		expect(args).toContain("-nocursor");
		expect(args).toContain("-nolisten");
	});
});

describe("displayfd read timeout", () => {
	it("is the Python twin's bound", () => {
		const twin = fs.readFileSync(
			path.join(
				import.meta.dirname,
				"../../python/src/camoufox/virtdisplay.py",
			),
			"utf-8",
		);
		const seconds = twin.match(/^DISPLAYFD_READ_TIMEOUT_S = ([\d.]+)$/m)?.[1];
		expect(seconds).toBeDefined();
		expect(DISPLAYFD_READ_TIMEOUT_MS).toBe(Number(seconds) * 1000);
	});

	it("waits for the exit as long as the Python twin (#763)", () => {
		const twin = fs.readFileSync(
			path.join(
				import.meta.dirname,
				"../../python/src/camoufox/virtdisplay.py",
			),
			"utf-8",
		);
		const seconds = twin.match(/^EXIT_REAP_TIMEOUT_S = ([\d.]+)$/m)?.[1];
		expect(seconds).toBeDefined();
		expect(EXIT_REAP_TIMEOUT_MS).toBe(Number(seconds) * 1000);
	});
});

describe("kill", () => {
	it("is safe to call on a display that was never started", () => {
		expect(() => new VirtualDisplay().kill()).not.toThrow();
	});
});

function hasXvfb(): boolean {
	if (process.platform !== "linux") return false;
	try {
		execFileSync("which", ["Xvfb"], { stdio: "ignore" });
		return true;
	} catch {
		return false;
	}
}

/** True while `pid` runs; a zombie waiting for its new parent counts as dead. */
function alive(pid: number): boolean {
	try {
		const stat = fs.readFileSync(`/proc/${pid}/stat`, "utf-8");
		return stat.slice(stat.lastIndexOf(")") + 2)[0] !== "Z";
	} catch {
		return false;
	}
}

const DISPLAY_RE = /^:\d+$/;
const N = Number.parseInt(process.env.VIRTDISPLAY_TEST_N ?? "50", 10);

// The timeout is above DISPLAYFD_READ_TIMEOUT_MS, so a stalled launch fails with
// its own error.
describe.skipIf(
	process.platform !== "linux" ||
		!prerequisite("xvfb", hasXvfb(), "apt-get install xvfb"),
)("Xvfb lifecycle", { timeout: 60_000 }, () => {
	const tracked: VirtualDisplay[] = [];
	const track = (vd: VirtualDisplay) => {
		tracked.push(vd);
		return vd;
	};
	afterEach(() => {
		for (const vd of tracked.splice(0)) {
			try {
				vd.kill();
			} catch {}
		}
	});

	async function waitForExit(
		proc: import("node:child_process").ChildProcess,
		timeoutMs = 5000,
	) {
		const deadline = Date.now() + timeoutMs;
		while (Date.now() < deadline) {
			if (proc.exitCode !== null || proc.signalCode !== null) return;
			await new Promise((r) => setTimeout(r, 25));
		}
	}

	it("single launch returns a valid display and kill terminates Xvfb", async () => {
		const vd = track(new VirtualDisplay());
		const display = await vd.get();
		expect(display).toMatch(DISPLAY_RE);
		const proc = vd.proc;
		expect(proc).not.toBeNull();
		expect(proc?.exitCode).toBeNull();

		vd.kill();
		expect(vd.proc).toBeNull();
		if (proc) await waitForExit(proc);
		expect(proc?.exitCode !== null || proc?.signalCode !== null).toBe(true);
	});

	it("get() is idempotent within one VirtualDisplay", async () => {
		const vd = track(new VirtualDisplay());
		expect(await vd.get()).toBe(await vd.get());
	});

	it("concurrent reservations all get unique displays", async () => {
		const vds = Array.from({ length: N }, () => track(new VirtualDisplay()));
		const displays = await Promise.all(vds.map((vd) => vd.get()));
		for (const d of displays) expect(d).toMatch(DISPLAY_RE);
		expect(new Set(displays).size).toBe(displays.length);
		for (const vd of vds) expect(vd.proc?.exitCode).toBeNull();
		const procs = vds.map((vd) => vd.proc);
		for (const vd of vds) vd.kill();
		for (const p of procs) if (p) await waitForExit(p);
		for (const p of procs) {
			expect(p?.exitCode !== null || p?.signalCode !== null).toBe(true);
		}
	}, 60_000);

	it("released display numbers can be reused on the next launch", async () => {
		const a = track(new VirtualDisplay());
		const aDisplay = await a.get();
		const aProc = a.proc;
		a.kill();
		if (aProc) await waitForExit(aProc);

		const b = track(new VirtualDisplay());
		expect(await b.get()).toMatch(DISPLAY_RE);
		b.kill();
		expect(aDisplay).toMatch(DISPLAY_RE);
	});

	it("Xvfb dies with the process that started it (#868)", async () => {
		// A SIGKILLed launcher never runs kill(), so the kernel must stop Xvfb,
		// and SIGTERM lets Xvfb remove its own lock and socket. The child loads
		// the source through Vite's module runner, as vitest does.
		const src = fileURLToPath(
			new URL("../src/virtdisplay.ts", import.meta.url),
		);
		const child = spawn(
			process.execPath,
			[
				"--input-type=module",
				"-e",
				`import { runnerImport } from "vite";
				const { module: m } = await runnerImport(${JSON.stringify(src)});
				const vd = new m.VirtualDisplay();
				console.log((await vd.get()).slice(1), vd.proc.pid);
				setInterval(() => {}, 60_000);`,
			],
			{
				cwd: path.dirname(path.dirname(src)),
				stdio: ["ignore", "pipe", "inherit"],
			},
		);
		const [display, pid] = await new Promise<string[]>((resolve) =>
			child.stdout.once("data", (d) => resolve(String(d).trim().split(" "))),
		);
		expect(alive(Number(pid))).toBe(true);

		child.kill("SIGKILL");
		const deadline = Date.now() + 5000;
		while (alive(Number(pid)) && Date.now() < deadline) {
			await new Promise((r) => setTimeout(r, 25));
		}
		expect(alive(Number(pid)), `Xvfb ${pid} outlived its launcher`).toBe(false);
		expect(fs.existsSync(`/tmp/.X${display}-lock`)).toBe(false);
		expect(fs.existsSync(`/tmp/.X11-unix/X${display}`)).toBe(false);
	}, 30_000);

	it("kill() removes the lock and socket even when Xvfb already died", async () => {
		const vd = track(new VirtualDisplay());
		const display = (await vd.get()).slice(1);
		const proc = vd.proc;
		// SIGKILL behind the wrapper's back: Xvfb never gets to clean up.
		proc?.kill("SIGKILL");
		if (proc) await waitForExit(proc);
		expect(fs.existsSync(`/tmp/.X11-unix/X${display}`)).toBe(true);

		vd.kill();
		expect(vd.proc).toBeNull();
		expect(fs.existsSync(`/tmp/.X${display}-lock`)).toBe(false);
		expect(fs.existsSync(`/tmp/.X11-unix/X${display}`)).toBe(false);
	});
});

describe.runIf(process.platform === "linux")(
	"an Xvfb that cannot start",
	() => {
		it("throws CannotExecuteXvfb instead of crashing the process", async () => {
			// Bypass the xvfbPath getter's up-front checks, as a binary that changes
			// between them and the spawn would: execve then fails with EACCES after
			// spawn() returns, as an 'error' event on the child.
			const dir = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-xvfb-"));
			const fake = path.join(dir, "Xvfb");
			fs.writeFileSync(fake, "#!/bin/sh\n");
			fs.chmodSync(fake, 0o644);
			const vd = new VirtualDisplay();
			Object.defineProperty(vd, "xvfbPath", { get: () => fake });
			try {
				await expect(vd.get()).rejects.toThrow(CannotExecuteXvfb);
			} finally {
				fs.rmSync(dir, { recursive: true, force: true });
			}
		});
	},
);

describe("an Xvfb that does not report a display (#722)", () => {
	// A fake Xvfb and a pass-through setpriv lead PATH, and the platform check
	// is stubbed, so this runs on any host. The fake keeps its socket in a temp
	// dir; nothing here touches /tmp/.X11-unix.
	beforeEach(({ skip }) =>
		skip(
			process.platform === "win32",
			"Xvfb and Xorg are Linux subjects; the fakes need a Unix shell and fd inheritance",
		),
	);
	let dir = "";
	const savedPath = process.env.PATH;
	afterEach(() => {
		delete process.env.TAKEN;
		delete process.env.HELD;
		delete process.env.BROKEN;
		try {
			fs.chmodSync(path.join(X11.dir, ".X11-unix"), 0o755);
		} catch {}
		Object.assign(X11, x11);
		vi.restoreAllMocks();
		process.env.PATH = savedPath;
		delete process.env.FAKE_DIR;
		fs.rmSync(dir, { recursive: true, force: true });
	});

	function install(xvfb: string): void {
		dir = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-fake-xvfb-"));
		fs.mkdirSync(path.join(dir, "bin"));
		fs.writeFileSync(
			path.join(dir, "bin", "setpriv"),
			'#!/bin/sh\nshift 2\nexec "$@"\n',
			{ mode: 0o755 },
		);
		fs.writeFileSync(path.join(dir, "bin", "Xvfb"), xvfb, { mode: 0o755 });
		process.env.PATH = `${path.join(dir, "bin")}${path.delimiter}${savedPath}`;
		process.env.FAKE_DIR = dir;
		vi.spyOn(VirtualDisplay, "assertLinux").mockImplementation(() => {});
	}

	it("raises the launcher's error", async () => {
		install("#!/bin/sh\nexit 1\n");
		const vd = new VirtualDisplay();
		await expect(vd.get()).rejects.toThrow(CannotExecuteXvfb);
		expect(vd.proc).toBeNull();
	});

	it("names the exit code of an Xvfb that closes the pipe before it exits (#763)", async () => {
		install("#!/bin/sh\nexec 3>&-\nsleep 0.5\nexit 1\n");
		const vd = new VirtualDisplay();
		await expect(vd.get()).rejects.toThrow(/did not report a display .*exit=1/);
	});

	// A read-only /tmp/.X11-unix (WSLg, #833). The fake takes the number it is
	// given (7 when it is given none) and records it. A TAKEN number exits with
	// Xvfb's line for a number already bound; a HELD one exits silently with its
	// abstract name listed in the fake /proc/net/unix.
	const NUMBERED = `#!/bin/sh
case $3 in :*) number=\${3#:};; *) number=7;; esac
echo "$3 $*" >> "$FAKE_DIR/starts"
case " $TAKEN " in *" $number "*) echo "_XSERVTransMakeAllCOTSServerListeners: server already running" >&2; exit 1;; esac
case " $HELD " in *" $number "*) echo "0: 2 0 10000 1 1 8 @/tmp/.X11-unix/X$number" >> "$FAKE_DIR/proc_net_unix"; exit 1;; esac
if [ -n "$BROKEN" ]; then
	head -c 100000 /dev/zero | tr '\\0' x >&2
	echo "Fatal server error: no fonts" >&2
	exit 1
fi
echo "$number" >&3
exec sleep 60
`;

	const x11 = { ...X11 };

	function readOnlyX11(sockets: string[] = []): void {
		install(NUMBERED);
		X11.dir = dir;
		X11.procNetUnix = path.join(dir, "proc_net_unix");
		fs.writeFileSync(
			X11.procNetUnix,
			"Num RefCount Protocol Flags Type St Inode Path\n0: 2 0 10000 1 1 7 @/tmp/.X11-unix/X101\n",
		);
		const folder = path.join(dir, ".X11-unix");
		fs.mkdirSync(folder);
		for (const name of sockets) fs.writeFileSync(path.join(folder, name), "");
		fs.chmodSync(folder, 0o555);
	}

	const starts = () =>
		fs
			.readFileSync(path.join(dir, "starts"), "utf-8")
			.trim()
			.split("\n")
			.map((line) => line.split(" ")[0]);

	it("starts an abstract-only server on a free number under a read-only folder", async () => {
		// :99 has a lock, :100 a path socket only (WSLg's X0), :101 an abstract one.
		readOnlyX11(["X100"]);
		fs.writeFileSync(path.join(dir, ".X99-lock"), "");
		process.env.TAKEN = "102";
		process.env.HELD = "103";
		const vd = new VirtualDisplay();
		const lock = path.join(dir, ".X104-lock");
		try {
			expect(await vd.get()).toBe(":104");
			expect(starts()).toEqual([":102", ":103", ":104"]);
			expect(fs.readFileSync(path.join(dir, "starts"), "utf-8")).toMatch(
				/-nolisten unix\n$/,
			);
			// Another server's file under our number: none there is ours.
			fs.writeFileSync(lock, "");
		} finally {
			vd.kill();
		}
		expect(fs.existsSync(lock)).toBe(true);

		// Started again once the folder is writable, its files are its own.
		fs.chmodSync(path.join(dir, ".X11-unix"), 0o755);
		expect(await vd.get()).toBe(":7");
		const own = path.join(dir, ".X7-lock");
		fs.writeFileSync(own, "");
		vd.kill();
		expect(fs.existsSync(own)).toBe(false);
	});

	it("starts a broken Xvfb once and shows the tail of its stderr", async () => {
		readOnlyX11();
		process.env.BROKEN = "1";
		const error = await new VirtualDisplay().get().then(
			() => undefined,
			(e: Error) => e,
		);
		expect(error).toBeInstanceOf(CannotExecuteXvfb);
		expect(error?.message).toContain("Fatal server error: no fonts");
		expect(error?.message.length).toBeLessThan(STDERR_TAIL_BYTES + 200);
		expect(starts()).toEqual([":99"]);
	});

	it("refuses virtual-gpu on a read-only mount", async () => {
		readOnlyX11();
		X11.access = () => {
			throw Object.assign(new Error("EROFS"), { code: "EROFS" });
		};
		const get = new GpuDisplay({} as GpuDevice).get();
		await expect(get).rejects.toThrow(CannotExecuteXorg);
		await expect(new GpuDisplay({} as GpuDevice).get()).rejects.toThrow(
			"/tmp/.X11-unix is on a read-only mount",
		);
		expect(fs.existsSync(path.join(dir, "starts"))).toBe(false);
	});

	it("leaves a folder only root can write to Xorg", async () => {
		readOnlyX11(); // 0555 on a normal mount, as root's 0755 is to a user
		const proto = GpuDisplay.prototype as any;
		vi.spyOn(proto, "command").mockReturnValue([path.join(dir, "bin", "Xvfb")]);
		vi.spyOn(proto, "ready").mockResolvedValue(undefined);
		const gpu = new GpuDisplay({} as GpuDevice);
		try {
			expect(await gpu.get()).toBe(":7");
			expect(fs.readFileSync(path.join(dir, "starts"), "utf-8")).not.toContain(
				"-nolisten",
			);
		} finally {
			gpu.kill();
		}
	});

	it("lets a timed-out Xvfb remove its own socket", async () => {
		// Creates its socket, never reports a display, and removes the socket on
		// SIGTERM as Xvfb does. SIGKILL leaves it behind.
		install(`#!/bin/sh
: > "$FAKE_DIR/socket"
echo $$ > "$FAKE_DIR/pid"
trap 'rm -f "$FAKE_DIR/socket"; kill $child; exit 0' TERM
sleep 60 &
child=$!
wait $child
`);
		const vd = new VirtualDisplay();
		vd.displayfdTimeoutMs = 1000;
		await expect(vd.get()).rejects.toThrow(CannotExecuteXvfb);
		const pid = Number(fs.readFileSync(path.join(dir, "pid"), "utf-8"));
		const deadline = Date.now() + 5000;
		while (Date.now() < deadline) {
			try {
				process.kill(pid, 0);
			} catch {
				break;
			}
			await new Promise((r) => setTimeout(r, 25));
		}
		expect(fs.existsSync(path.join(dir, "socket"))).toBe(false);
	});
});
