package camoufox

// The Xorg server of headless="virtual-gpu" and the proof that the browser
// renders on its card, python/src/camoufox/gpudisplay.py's GpuDisplay and prove_gpu.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

const (
	// gpuWait is how long the browser has to render on the GPU after the probe
	// page starts drawing. A card busy with other work took 5-10 s.
	gpuWait = 30 * time.Second
	// gpuSettle is how long after the display is reported a crash (a driver
	// fault under VRAM pressure) or a VT switch can still land.
	gpuSettle = time.Second
	// probePage draws one WebGL frame per animation frame: Firefox opens the GPU
	// only when something renders.
	probePage = "data:text/html,<canvas id=c width=32 height=32></canvas><script>" +
		"const gl=c.getContext('webgl2')||c.getContext('webgl');" +
		"function f(){if(gl){gl.clear(gl.COLOR_BUFFER_BIT);gl.flush();}requestAnimationFrame(f);}f();" +
		"</script>"
)

// -terminate: the server exits this many seconds after its last client leaves.
// -sharevts: never take a VT of its own, which blanks a live desktop.
var gpuServerFlags = []string{"-terminate", "2", "-nolisten", "tcp", "-sharevts", "-novtswitch"}

// An X11 connection setup request: little-endian, protocol 11.0, no auth.
var x11Setup = []byte{0x6C, 0, 11, 0, 0, 0, 0, 0, 0, 0, 0, 0}

// Variables so that tests can stand in for this machine.
var (
	gpuRoot  = "/"
	geteuid  = os.Geteuid
	activeVT = "/sys/class/tty/tty0/active"
	procDir  = "/proc"
	lookPath = exec.LookPath
	// runCommand is a host command's output (loginctl, chvt).
	runCommand = func(name string, args ...string) ([]byte, error) { return exec.Command(name, args...).Output() }
	isRegular  = func(path string) bool { fi, err := os.Stat(path); return err == nil && fi.Mode().IsRegular() }
)

func gpuError(kind *errs.Kind, format string, a ...any) error {
	return errs.Tag(kind, fmt.Errorf("camoufox: "+format, a...))
}

// xorgPath is the Xorg to run, or CannotFindXorg.
func xorgPath(g gpuDevice, root bool) (string, error) {
	path, err := lookPath("Xorg")
	if err != nil {
		return "", gpuError(errs.CannotFindXorg, "WithVirtualGPU needs the Xorg server. Set this machine up with:\n  %s", setupCommand(g, root))
	}
	return path, nil
}

// gpuDisplay is a headless Xorg server on one GPU, for WithVirtualGPU.
//
// As root, Xorg takes a temporary config and log. Otherwise it runs through the
// setuid Xorg.wrap, which accepts only a config name relative to /etc/X11 and
// no -logfile, so the config is installed there once.
type gpuDisplay struct {
	gpu        gpuDevice
	requireGPU bool
	root       bool
	debug      bool

	x         *virtualDisplay
	client    net.Conn
	tempFiles []string // the config and the log, as root
	vt        string   // the active VT before Xorg started
	once      sync.Once
}

func (d *gpuDisplay) name() string { return d.x.name() }

// startGPUDisplay starts Xorg on g and returns once it has settled.
func startGPUDisplay(ctx context.Context, g gpuDevice, debug, requireGPU bool) (*gpuDisplay, error) {
	if displayHostOS != "linux" {
		return nil, errs.Tag(errs.VirtualDisplayNotSupported, errors.New(displayNotSupported))
	}
	d := &gpuDisplay{gpu: g, requireGPU: requireGPU, root: geteuid() == 0, debug: debug}
	d.vt = readTrimmed(activeVT)
	args, err := d.command()
	if err != nil {
		d.kill()
		return nil, err
	}
	d.x, err = startX(ctx, xServer{
		name: "Xorg",
		// No parent-death signal: the setuid Xorg.wrap drops it on exec. The held
		// client and -terminate end the server instead (settle).
		prefix:   args[:1],
		args:     args[1:],
		debug:    debug,
		fail:     func(format string, a ...any) error { return d.failed(fmt.Sprintf(format, a...)) },
		starting: d.checkVT,
	})
	if err != nil {
		d.kill()
		return nil, err
	}
	if err := d.settle(ctx); err != nil {
		d.kill()
		return nil, err
	}
	return d, nil
}

// failed is a start that failed, with what the machine is missing when that is why.
func (d *gpuDisplay) failed(message string) error {
	if d.root {
		return d.failedWith(message, nil)
	}
	return d.failedWith(message, setupProblems())
}

func (d *gpuDisplay) failedWith(message string, problems []string) error {
	if len(problems) > 0 {
		message += "\nWithVirtualGPU without root needs Xorg.wrap to start Xorg as root:\n"
		for _, p := range problems {
			message += "  - " + p + "\n"
		}
		message += "Set this machine up with:\n  " + setupCommand(d.gpu, d.root)
	}
	return gpuError(errs.CannotExecuteXorg, "%s", message)
}

// command is Xorg's argv, less -displayfd.
func (d *gpuDisplay) command() ([]string, error) {
	var files []string
	if d.root {
		xorg, err := xorgPath(d.gpu, d.root)
		if err != nil {
			return nil, err
		}
		cfg, err := os.CreateTemp("", "camoufox-xorg-*.conf")
		if err != nil {
			return nil, d.failed(fmt.Sprintf("Xorg's config: %v", err))
		}
		_, werr := cfg.WriteString(xorgConfig(d.gpu, gpuScreen))
		if err := errors.Join(werr, cfg.Close()); err != nil {
			return nil, d.failed(fmt.Sprintf("Xorg's config: %v", err))
		}
		log := strings.TrimSuffix(cfg.Name(), ".conf") + ".log"
		d.tempFiles = []string{cfg.Name(), log}
		files = []string{"-config", cfg.Name(), "-logfile", log}
		return append([]string{xorg}, append(files, gpuServerFlags...)...), nil
	}
	name := configName(d.gpu)
	if path := filepath.Join(systemConfigDir, name); !isRegular(path) {
		return nil, gpuError(errs.CannotExecuteXorg, "WithVirtualGPU without root needs %s. Set this machine up with:\n  %s",
			path, setupCommand(d.gpu, d.root))
	}
	xorg, err := xorgPath(d.gpu, d.root)
	if err != nil {
		return nil, err
	}
	return append([]string{xorg, "-config", name}, gpuServerFlags...), nil
}

func (d *gpuDisplay) logPath() string {
	if len(d.tempFiles) > 1 {
		return d.tempFiles[1]
	}
	return fmt.Sprintf("/var/log/Xorg.%d.log", d.x.number)
}

// checkVT is an error once Xorg has switched the active VT away from the one it started on.
func (d *gpuDisplay) checkVT() error {
	if d.vt != "" && readTrimmed(activeVT) != d.vt {
		return d.vtTaken()
	}
	return nil
}

// settle waits for a crash or a VT switch right after the display is reported,
// then holds one client on it. The server exits at its last client's
// disconnect (-terminate), and a server no client ever reached never does:
// holding one from here on means it always has a last client, closed by kill()
// or by the kernel when this process dies. An unprivileged launcher may not be
// able to signal a root Xorg, so this is the teardown that always works.
func (d *gpuDisplay) settle(ctx context.Context) error {
	deadline := time.Now().Add(gpuSettle)
	for time.Now().Before(deadline) {
		if err := d.checkVT(); err != nil {
			return err
		}
		select {
		case <-d.x.exited:
			return d.failed(fmt.Sprintf("Xorg exited (%d) right after starting. See %s.", d.x.cmd.ProcessState.ExitCode(), d.logPath()))
		case <-ctx.Done():
			return fmt.Errorf("camoufox: start Xorg: %w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	conn, err := net.Dial("unix", filepath.Join(x11Dir, ".X11-unix", "X"+strconv.Itoa(d.x.number)))
	if err == nil {
		_, err = conn.Write(x11Setup)
	}
	if err != nil {
		if conn != nil {
			conn.Close()
		}
		return d.failed(fmt.Sprintf("Could not connect to the Xorg display it reported: %v", err))
	}
	d.client = conn
	return nil
}

// vtTaken puts the VT back, and is the error for the switch.
func (d *gpuDisplay) vtTaken() error {
	number := strings.TrimPrefix(d.vt, "tty")
	if session := sessionOnVT(number); session != "" {
		_, _ = runCommand("loginctl", "activate", session)
	}
	if readTrimmed(activeVT) != d.vt {
		_, _ = runCommand("chvt", number)
	}
	back := "Switch back with `sudo chvt " + number + "`."
	if readTrimmed(activeVT) == d.vt {
		back = "It was switched back."
	}
	return gpuError(errs.GpuVtTakeover, "Xorg on %s switched the active VT away from %s. %s", d.gpu, d.vt, back)
}

// sessionOnVT is the logind session on VT vt, which its user may activate without root.
func sessionOnVT(vt string) string {
	out, err := runCommand("loginctl", "list-sessions", "--no-legend")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		n, _ := runCommand("loginctl", "show-session", fields[0], "-p", "VTNr", "--value")
		if strings.TrimSpace(string(n)) == vt {
			return fields[0]
		}
	}
	return ""
}

// displayProcesses is every process started with DISPLAY set to this display,
// except Xorg and this one.
func (d *gpuDisplay) displayProcesses() []int {
	needle := fmt.Sprintf("\x00DISPLAY=:%d\x00", d.x.number)
	skip := map[int]bool{os.Getpid(): true, d.x.cmd.Process.Pid: true}
	entries, _ := os.ReadDir(procDir)
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || skip[pid] {
			continue
		}
		env, err := os.ReadFile(filepath.Join(procDir, e.Name(), "environ"))
		if err == nil && strings.Contains("\x00"+string(env), needle) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// usesGPU is whether a process on this display renders on the GPU. Firefox
// opens the card's DRM nodes for DMABuf even when it renders in software, so an
// open render node proves nothing. Rendering is the NVIDIA driver's
// /dev/nvidia<minor> held open, or work the kernel accounted to a GPU engine
// on one of the card's DRM nodes.
func (d *gpuDisplay) usesGPU() bool {
	nodes := d.gpu.drmNodes()
	for _, pid := range d.displayProcesses() {
		fdDir := filepath.Join(procDir, strconv.Itoa(pid), "fd")
		fds, _ := os.ReadDir(fdDir)
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if d.gpu.nvidiaNode != "" && target == d.gpu.nvidiaNode {
				return true
			}
			if !slices.Contains(nodes, target) {
				continue
			}
			if info, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "fdinfo", fd.Name())); err == nil && drewOnGPU(string(info)) {
				return true
			}
		}
	}
	return false
}

// waitForGPU reports whether the browser rendered on the GPU within the wait.
func (d *gpuDisplay) waitForGPU(ctx context.Context) (bool, error) {
	wait := gpuWait
	if v := strings.TrimSpace(os.Getenv(gpuWaitEnvVar)); v != "" {
		s, err := strconv.ParseFloat(v, 64)
		if err != nil || s < 0 {
			return false, fmt.Errorf("camoufox: %s must be a number of seconds, got %q", gpuWaitEnvVar, v)
		}
		wait = time.Duration(s * float64(time.Second))
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if d.usesGPU() {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return false, nil
}

// checkGPU is an error, or with requireGPU off a warning to w, when the
// browser did not render on the GPU.
func (d *gpuDisplay) checkGPU(active bool, w io.Writer) error {
	if active {
		return nil
	}
	if !d.requireGPU {
		printLeak(w, leakWarning("gpu_software_rendering").text())
		return nil
	}
	return gpuError(errs.GpuSoftwareFallback, "The browser on :%d never rendered on %s, so it renders in software. "+
		"Firefox may have blocklisted the driver or failed to create a GPU context. See %s.", d.x.number, d.gpu, d.logPath())
}

// prove draws in a page of b and checks the browser rendered on the GPU.
func (d *gpuDisplay) prove(ctx context.Context, b *Browser) error {
	page, err := b.DefaultContext().NewPage(ctx)
	if err != nil {
		return err
	}
	defer page.Close(ctx)
	if err := page.Goto(ctx, probePage); err != nil {
		return err
	}
	active, err := d.waitForGPU(ctx)
	if err != nil {
		return err
	}
	return d.checkGPU(active, os.Stderr)
}

// killDisplayProcesses stops what is left on the display: the browser's
// helpers (dbus, at-spi) are not in its process group.
func (d *gpuDisplay) killDisplayProcesses() {
	for _, sig := range []os.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		for _, pid := range d.displayProcesses() {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Signal(sig)
			}
		}
		deadline := time.Now().Add(1500 * time.Millisecond)
		for len(d.displayProcesses()) > 0 && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// kill stops the browser's helpers on the display, Xorg, and removes its
// files. It acts once.
func (d *gpuDisplay) kill() {
	if d == nil {
		return
	}
	d.once.Do(func() {
		if d.client != nil {
			d.client.Close()
		}
		if d.x != nil {
			if d.x.number >= 0 {
				d.killDisplayProcesses()
			}
			// SIGTERM lets Xorg remove its root-owned socket, which this process
			// cannot; the base kill SIGKILLs only a server still running after that.
			select {
			case <-d.x.exited:
			default:
				_ = d.x.cmd.Process.Signal(syscall.SIGTERM)
				select {
				case <-d.x.exited:
				case <-time.After(10 * time.Second):
				}
			}
			d.x.kill()
		}
		for _, path := range d.tempFiles {
			_ = os.Remove(path)
		}
	})
}
