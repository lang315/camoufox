/**
 * A minimal virtual display implementation for Linux.
 *
 * TypeScript twin of python/src/camoufox/virtdisplay.py.
 */
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import {
	CannotExecuteXvfb,
	CannotFindXvfb,
	VirtualDisplayNotSupported,
} from "./exceptions.js";
import { OS_NAME } from "./paths.js";

/**
 * Safe timeout for Xvfb writing the display num; prevents an infinite hang.
 * 30 s for a cold first launch (#157); the measurements are on the Python twin.
 */
export const DISPLAYFD_READ_TIMEOUT_MS = 30_000;

/** How long to wait for a server whose -displayfd pipe closed to be reaped (#763). */
export const EXIT_REAP_TIMEOUT_MS = 5_000;

/**
 * WSLg mounts /tmp/.X11-unix read-only (#833). There Xvfb gets only its abstract socket, on an explicit number from
 * this range. See displayfd-not-lockfile-scan in ci/tribal-rules.yml.
 */
export const FIRST_READONLY_DISPLAY = 99;
export const LAST_READONLY_DISPLAY = 199;

/** What an X server says when another one holds the number it was given. */
const TAKEN_MESSAGE = "server already running";

/** How much of a server's stderr an early-exit error quotes. */
export const STDERR_TAIL_BYTES = 4096;

/** Where the X locks and sockets are; tests point it elsewhere. */
export const X11 = {
	dir: "/tmp",
	procNetUnix: "/proc/net/unix",
	access: fs.accessSync,
};

/** access(2)'s errno for writing the socket folder; "" if allowed or if there is none. */
function socketDirError(): string {
	const folder = `${X11.dir}/.X11-unix`;
	try {
		if (!fs.statSync(folder).isDirectory()) return "";
	} catch {
		return "";
	}
	try {
		X11.access(folder, fs.constants.W_OK);
		return "";
	} catch (error) {
		return (error as NodeJS.ErrnoException).code ?? "EACCES";
	}
}

/** A read-only mount, where not even root can create a socket. */
export function socketDirReadOnly(): boolean {
	return socketDirError() === "EROFS";
}

function abstractNameHeld(number: number): boolean {
	const name = `@/tmp/.X11-unix/X${number}`;
	let sockets: string;
	try {
		sockets = fs.readFileSync(X11.procNetUnix, "utf-8");
	} catch {
		return false; // the server's own error is then thrown
	}
	return sockets
		.split("\n")
		.some((line) => line.trim().split(/\s+/).at(-1) === name);
}

/** A file, not a pipe: the server can never block writing to it. */
function openStderr(): number {
	const dir = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-x-"));
	try {
		return fs.openSync(path.join(dir, "stderr"), "w+");
	} finally {
		fs.rmSync(dir, { recursive: true, force: true });
	}
}

function tail(fd: number | null): string {
	if (fd === null) return ""; // debug: it went to the terminal
	const size = fs.fstatSync(fd).size;
	const buf = Buffer.alloc(Math.min(size, STDERR_TAIL_BYTES));
	fs.readSync(fd, buf, 0, buf.length, size - buf.length);
	const text = buf.toString("utf-8").trim();
	return text ? `\nIts stderr ends:\n${text}` : "";
}

/** A server that exited before it reported a display. */
const EXITED = Symbol("exited");

/**
 * Xvfb root geometry for headless="virtual". The off-root occlusion and
 * claimed-screen patches keep its size unobservable, so 1x1x24 stays the
 * default; override it with CAMOUFOX_VIRTUAL_DISPLAY_SIZE="<width>x<height>[x<depth>]".
 */
export const DEFAULT_SCREEN = "1x1x24";
export const SCREEN_ENV_VAR = "CAMOUFOX_VIRTUAL_DISPLAY_SIZE";

/**
 * Composite is on by default: Playwright <=1.57 records video through the X11
 * capturer, which gets no frames without it (#136, #140; the measurement is on
 * the Python twin). CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE=0 disables it.
 */
export const COMPOSITE_ENV_VAR = "CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE";

/** Screen geometry for Xvfb's -screen argument. */
function resolveScreen(): string {
	const value = (process.env[SCREEN_ENV_VAR] ?? "").trim();
	if (!value) return DEFAULT_SCREEN;
	const parts = value.toLowerCase().split("x");
	const valid =
		(parts.length === 2 || parts.length === 3) &&
		parts.every((p) => /^\d+$/.test(p) && Number.parseInt(p, 10) > 0);
	if (!valid) {
		throw new VirtualDisplayNotSupported(
			`${SCREEN_ENV_VAR} must look like '1920x1080' or '1920x1080x24', got '${value}'`,
		);
	}
	if (parts.length === 2) parts.push("24");
	return parts.join("x");
}

export class VirtualDisplay {
	debug: boolean;
	screen: string;
	composite: boolean;
	/** How long get() waits for the server's display number. */
	displayfdTimeoutMs = DISPLAYFD_READ_TIMEOUT_MS;
	proc: ChildProcess | null = null;
	protected _display: number | null = null;
	/** What get() calls the server in its errors. */
	protected serverName = "Xvfb";
	/** The server has no lock or socket file (the read-only folder path). */
	private abstractOnly = false;

	constructor(debug: boolean = false, screen?: string, composite?: boolean) {
		this.debug = debug;
		this.screen = screen || resolveScreen();
		this.composite =
			composite ??
			!["0", "false"].includes((process.env[COMPOSITE_ENV_VAR] ?? "1").trim());
	}

	get xvfbArgs(): string[] {
		return [
			"-screen",
			"0",
			this.screen,
			"-ac",
			"-nolisten",
			"tcp",
			"-extension",
			"RENDER",
			"+extension",
			"GLX",
			this.composite ? "+extension" : "-extension",
			"COMPOSITE",
			"-extension",
			"XVideo",
			"-extension",
			"XVideo-MotionCompensation",
			"-extension",
			"XINERAMA",
			"-fp",
			"built-ins",
			"-nocursor",
			"-br",
		];
	}

	get xvfbPath(): string {
		let resolved: string;
		try {
			resolved = execFileSync("which", ["Xvfb"], {
				encoding: "utf-8",
				stdio: ["ignore", "pipe", "ignore"],
			}).trim();
		} catch {
			throw new CannotFindXvfb("Please install Xvfb to use headless mode.");
		}
		if (!resolved) {
			throw new CannotFindXvfb("Please install Xvfb to use headless mode.");
		}
		try {
			fs.accessSync(resolved, fs.constants.X_OK);
		} catch {
			throw new CannotExecuteXvfb(
				`I do not have permission to execute Xvfb: ${resolved}`,
			);
		}
		return resolved;
	}

	get setprivPath(): string {
		try {
			return execFileSync("which", ["setpriv"], {
				encoding: "utf-8",
				stdio: ["ignore", "pipe", "ignore"],
			}).trim();
		} catch {
			throw new CannotFindXvfb(
				"Please install util-linux (for setpriv) to use headless mode.",
			);
		}
	}

	/** The error get() raises when the server fails. */
	protected error(message: string): Error {
		return new CannotExecuteXvfb(message);
	}

	/**
	 * What execs the server. setpriv's parent-death signal stops Xvfb when this
	 * process dies without reaching kill(), even by SIGKILL; SIGTERM lets Xvfb
	 * remove its own lock and socket. See xvfb-dies-with-its-launcher in
	 * ci/tribal-rules.yml.
	 */
	protected wrapper(): string[] {
		return [this.setprivPath, "--pdeathsig", "TERM"];
	}

	/** The server's argv, less -displayfd, which start() adds. */
	protected command(): string[] {
		return [this.xvfbPath, ...this.xvfbArgs];
	}

	protected serverEnv(): NodeJS.ProcessEnv {
		return {
			...process.env,
			// Force Mesa software GLX; we don't use the GPU anyway.
			__GLX_VENDOR_LIBRARY_NAME: "mesa",
			LIBGL_ALWAYS_SOFTWARE: "1",
		};
	}

	/** Called once the server has reported its display. */
	protected async ready(): Promise<void> {}

	/**
	 * Spawn the server (if it isn't already running) and return its ":N" display.
	 *
	 * Uses `-displayfd` so the server itself picks a free display number
	 * atomically and reports it back, avoiding userspace races. Python's
	 * `pass_fds` keeps the fd at its parent number; Node's `stdio` array
	 * renumbers extra pipes from 3 upward, so we hand the server fd 3 and read
	 * the pipe at index 3.
	 */
	async get(): Promise<string> {
		VirtualDisplay.assertLinux();

		if (this.proc === null) {
			const deadline = Date.now() + this.displayfdTimeoutMs;
			this.abstractOnly = this.needsAbstractOnly();
			if (this.abstractOnly) {
				await this.startAbstract(deadline);
			} else {
				await this.start(deadline);
			}
			await this.ready();
		} else if (this.debug) {
			console.log(`Using virtual display: ${this._display}`);
		}

		return `:${this._display}`;
	}

	/** Whether the server cannot create its socket file, running as this user. */
	protected needsAbstractOnly(): boolean {
		return socketDirError() !== "";
	}

	/**
	 * Start on the first free number. The server binds its abstract socket
	 * atomically, and that bind decides; the checks before it only save a failed
	 * start and avoid shadowing a server that has a path socket alone.
	 */
	private async startAbstract(deadline: number): Promise<void> {
		for (let n = FIRST_READONLY_DISPLAY; n <= LAST_READONLY_DISPLAY; n++) {
			if (
				abstractNameHeld(n) ||
				fs.existsSync(`${X11.dir}/.X11-unix/X${n}`) ||
				fs.existsSync(`${X11.dir}/.X${n}-lock`)
			) {
				continue;
			}
			try {
				await this.start(deadline, [`:${n}`], ["-nolisten", "unix"]);
				return;
			} catch (error) {
				// The server's own line has no race: the holder may have stopped by
				// now. With debug on it went to the terminal, leaving the name.
				const taken =
					EXITED in (error as object) &&
					((error as Error).message.includes(TAKEN_MESSAGE) ||
						abstractNameHeld(n));
				if (!taken) throw error;
			}
		}
		throw this.error(
			`${this.serverName} found no free display from :${FIRST_READONLY_DISPLAY} to ` +
				`:${LAST_READONLY_DISPLAY} (/tmp/.X11-unix is not writable)`,
		);
	}

	private async start(
		deadline: number,
		before: string[] = [],
		after: string[] = [],
	): Promise<void> {
		const [program, ...args] = this.command();
		const cmd = [
			...this.wrapper(),
			program,
			"-displayfd",
			"3",
			...before,
			...args,
			...after,
		];
		if (this.debug) {
			console.log("Starting virtual display:", cmd.join(" "));
		}
		const stderr = this.debug ? null : openStderr();
		try {
			this.proc = spawn(cmd[0], cmd.slice(1), {
				stdio: [
					"ignore",
					this.debug ? "inherit" : "ignore",
					stderr ?? "inherit",
					"pipe",
				],
				detached: true,
				env: this.serverEnv(),
			});

			// A spawn that fails after spawn() returns (EACCES, ENOEXEC, a noexec
			// mount) is an 'error' event on the child; with no listener Node
			// treats it as uncaught and exits. readDisplayNumber() turns it into
			// this.error(); this keeps any later one from killing the process.
			this.proc.on("error", () => {});

			const displayFd = this.proc.stdio[3] as NodeJS.ReadableStream | null;
			if (!displayFd) {
				this.kill();
				throw this.error(`Could not open ${this.serverName}'s -displayfd pipe`);
			}

			const raw = await this.readDisplayNumber(displayFd, deadline, stderr);
			const parsed = Number.parseInt(raw.trim(), 10);
			if (Number.isNaN(parsed)) {
				this.kill();
				throw this.error(
					`${this.serverName} wrote non-integer display: '${raw}'`,
				);
			}
			this._display = parsed;
		} finally {
			if (stderr !== null) fs.closeSync(stderr);
		}
	}

	/**
	 * How the server ended. The pipe's EOF can come before the exit (#763), so
	 * this waits a bounded time for it rather than reading exitCode at once.
	 */
	private exitStatus(
		proc: ChildProcess,
	): Promise<{ text: string; exited: boolean }> {
		const status = () => ({
			text:
				proc.exitCode !== null
					? `exit=${proc.exitCode}`
					: `signal=${proc.signalCode}`,
			exited: true,
		});
		if (proc.exitCode !== null || proc.signalCode !== null) {
			return Promise.resolve(status());
		}
		return new Promise((resolve) => {
			const timer = setTimeout(
				() =>
					resolve({
						text: `still running ${EXIT_REAP_TIMEOUT_MS}ms after closing the pipe`,
						exited: false,
					}),
				EXIT_REAP_TIMEOUT_MS,
			);
			proc.once("exit", () => {
				clearTimeout(timer);
				resolve(status());
			});
			// A failed spawn never exits; its 'error' ends the wait.
			proc.once("error", () => {
				clearTimeout(timer);
				resolve({ text: "did not start", exited: false });
			});
		});
	}

	private readDisplayNumber(
		stream: NodeJS.ReadableStream,
		deadline: number,
		stderr: number | null,
	): Promise<string> {
		return new Promise<string>((resolve, reject) => {
			let buf = "";
			let settled = false;

			const finish = (fn: () => void) => {
				if (settled) return;
				settled = true;
				clearTimeout(timer);
				stream.removeAllListeners("data");
				stream.removeAllListeners("end");
				stream.removeAllListeners("error");
				stream.on("error", () => {}); // a late pipe error is not fatal
				proc.removeListener("error", onSpawnError);
				fn();
			};

			const proc = this.proc as ChildProcess; // get() spawned it
			const onSpawnError = (error: Error) =>
				finish(() => {
					this.kill();
					reject(this.error(`Could not start ${this.serverName}: ${error}`));
				});
			proc.once("error", onSpawnError);

			const timer = setTimeout(() => {
				finish(() => {
					this.kill();
					reject(
						this.error(
							`${this.serverName} did not report a display within ${this.displayfdTimeoutMs}ms`,
						),
					);
				});
			}, deadline - Date.now());

			stream.on("data", (chunk) => {
				buf += chunk.toString();
				if (buf.includes("\n")) {
					finish(() => resolve(buf));
				}
			});
			stream.on("end", () => {
				finish(() => {
					if (buf.includes("\n")) {
						resolve(buf);
						return;
					}
					void this.exitStatus(proc).then((status) => {
						this.kill();
						const error = this.error(
							`${this.serverName} did not report a display (got '${buf}', ${status.text})${tail(stderr)}`,
						);
						if (status.exited) {
							Object.assign(error, { [EXITED]: true });
						}
						reject(error);
					});
				});
			});
			stream.on("error", (error) => {
				finish(() => {
					this.kill();
					reject(
						this.error(`Failed to read ${this.serverName}'s display: ${error}`),
					);
				});
			});
		});
	}

	/**
	 * Stop Xvfb if it is running, and remove its lock and socket either way (on
	 * the abstract path neither is ours): a
	 * killed Xvfb leaves its socket behind, and every stranded one pushes
	 * -displayfd's next display number higher. Before the server has reported its
	 * number those paths cannot be named, so SIGTERM comes first and Xvfb removes
	 * them itself; a SIGKILL follows after 5 s if it is still running.
	 */
	kill(): void {
		if (!this.proc) return;

		if (this.proc.exitCode === null && this.proc.signalCode === null) {
			if (this.debug) {
				console.log("Terminating virtual display:", this._display);
			}
			try {
				if (this._display === null) {
					const proc = this.proc;
					proc.kill("SIGTERM");
					const hard = setTimeout(() => proc.kill("SIGKILL"), 5000);
					hard.unref();
					proc.once("exit", () => clearTimeout(hard));
				} else {
					this.proc.kill("SIGKILL");
				}
			} catch {
				// Already gone.
			}
		} else if (this.debug) {
			console.log("Virtual display already exited:", this._display);
		}

		// On the abstract path neither file is ours, whoever made it.
		for (const stale of this.abstractOnly
			? []
			: [
					`${X11.dir}/.X${this._display}-lock`,
					`${X11.dir}/.X11-unix/X${this._display}`,
				]) {
			try {
				fs.unlinkSync(stale);
			} catch {
				// Missing is the normal case; anything else (a permission error
				// from a number another user has since claimed) must not take
				// down a teardown path.
			}
		}

		this.proc = null;
	}

	static assertLinux(): void {
		if (OS_NAME !== "lin") {
			throw new VirtualDisplayNotSupported(
				"Virtual display is only supported on Linux.",
			);
		}
	}
}
