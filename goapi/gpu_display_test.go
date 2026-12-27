//go:build !windows

package camoufox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

var (
	amdCard    = vectorDevice{PCI: "0000:03:00.0", Vendor: "0x1002", Device: "0x744c", Driver: "amdgpu", Render: "renderD128", Card: ptr("card1")}
	nvidiaCard = vectorDevice{PCI: "0000:01:00.0", Vendor: "0x10de", Device: "0x2204", Driver: "nvidia", Render: "renderD129", Card: ptr("card0"), NvidiaMinor: ptr(0)}
)

// fakeGPUHost makes the machine this test reads its GPUs from have devices.
func fakeGPUHost(t *testing.T, devices ...vectorDevice) {
	t.Helper()
	t.Setenv(gpuEnvVar, "")
	old := gpuRoot
	gpuRoot = buildGPUHost(t, devices)
	t.Cleanup(func() { gpuRoot = old })
}

// fakeXorg is fakeDisplayServer for Xorg, on a host that runs the launcher as a
// user. configFor, if not "", is the card whose installed config the host has.
// It returns the directory the fake writes to, the directory of the configs, and
// what a client of display :99 sends the X server, which closes when it leaves.
func fakeXorg(t *testing.T, xorg, configFor string) (dir, conf string, setup chan []byte) {
	t.Helper()
	// A socket's path holds about a hundred bytes, which t.TempDir's names for a
	// long test name exceed.
	dir, err := os.MkdirTemp("/tmp", "gpux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	conf = t.TempDir()
	if xorg != "" {
		writeScript(t, filepath.Join(dir, "Xorg"), xorg)
	}
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if configFor != "" {
		if err := os.WriteFile(filepath.Join(conf, configName(gpuDevice{pciAddress: configFor})), []byte("Section"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".X11-unix"), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(dir, ".X11-unix", "X99"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	setup = make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		b := make([]byte, len(x11Setup))
		n, _ := c.Read(b)
		setup <- b[:n]
		c.Read(b) // returns once the launcher lets go of the connection
		close(setup)
	}()

	// Nothing here reads or signals this machine's processes, wrapper, VT or sessions.
	host, x11, cfgDir, euid := displayHostOS, x11Dir, systemConfigDir, geteuid
	procs, wrappers, wrapperConf, run := procDir, xorgWrappers, xwrapperConfig, runCommand
	displayHostOS, x11Dir, systemConfigDir, geteuid = "linux", dir, conf, func() int { return 1000 }
	procDir, xorgWrappers, xwrapperConfig = t.TempDir(), []string{filepath.Join(conf, "Xorg.wrap")}, filepath.Join(conf, "Xwrapper.config")
	runCommand = func(string, ...string) ([]byte, error) { return nil, errors.New("not on this host") }
	t.Cleanup(func() {
		displayHostOS, x11Dir, systemConfigDir, geteuid = host, x11, cfgDir, euid
		procDir, xorgWrappers, xwrapperConfig, runCommand = procs, wrappers, wrapperConf, run
	})
	return dir, conf, setup
}

const fakeXorgScript = `#!/bin/sh
echo "$@" > "$FAKE_DIR/args"
echo $$ > "$FAKE_DIR/pid"
: > "$FAKE_DIR/.X99-lock"
echo 99 >&3
exec sleep 60
`

// #593: the option is refused, or the GPU named wrongly, before anything starts.
func TestLaunchVirtualGPURefusals(t *testing.T) {
	const wrapper = "camoufox gpu-setup %s | sudo sh"
	for name, tc := range map[string]struct {
		devices  []vectorDevice
		env      string
		host     string
		noXorg   bool
		noConfig bool
		opts     []Option
		want     error
		message  string // after "camoufox: ", with CONF for the config directory
		contains string
	}{
		"no GPU": {opts: []Option{WithVirtualGPU("")}, want: ErrNoGpuFound,
			message: "virtual-gpu: no GPU render node with a PCI address. Is a GPU present, is its driver loaded, " +
				"and are /dev/dri and /sys visible (--device /dev/dri in a container)?"},
		"a GPU that is not there": {devices: []vectorDevice{amdCard}, opts: []Option{WithVirtualGPU("nonexistent")}, want: ErrGpuNotFound,
			message: "virtual-gpu: no GPU matches 'nonexistent'. Available:\n  [0] 0000:03:00.0 AMD [0x1002:0x744c] driver=amdgpu /dev/dri/renderD128"},
		"one that CAMOUFOX_GPU does not name": {devices: []vectorDevice{amdCard}, env: "nvidia", opts: []Option{WithVirtualGPU("")},
			want:    ErrGpuNotFound,
			message: "virtual-gpu: no GPU matches 'nvidia'. Available:\n  [0] 0000:03:00.0 AMD [0x1002:0x744c] driver=amdgpu /dev/dri/renderD128"},
		"two GPUs and none named": {devices: []vectorDevice{amdCard, nvidiaCard}, opts: []Option{WithVirtualGPU("")}, want: ErrAmbiguousGpuSelection,
			message: "virtual-gpu: 2 GPUs found. Name one with WithVirtualGPU or CAMOUFOX_GPU, preferably by PCI address:\n" +
				"  [0] 0000:01:00.0 NVIDIA [0x10de:0x2204] driver=nvidia /dev/dri/renderD129\n" +
				"  [1] 0000:03:00.0 AMD [0x1002:0x744c] driver=amdgpu /dev/dri/renderD128"},
		"not Linux": {devices: []vectorDevice{amdCard}, host: "macos", opts: []Option{WithVirtualGPU("")},
			want: ErrVirtualDisplayNotSupported, message: "Virtual display is only supported on Linux."},
		"no Xorg": {devices: []vectorDevice{amdCard}, noXorg: true, opts: []Option{WithVirtualGPU("")}, want: ErrCannotFindXorg,
			message: "WithVirtualGPU needs the Xorg server. Set this machine up with:\n  " + strings.Replace(wrapper, "%s", "0000:03:00.0", 1)},
		"no config for a user": {devices: []vectorDevice{nvidiaCard}, noConfig: true, opts: []Option{WithVirtualGPU("")}, want: ErrCannotExecuteXorg,
			message: "WithVirtualGPU without root needs CONF/camoufox-gpu-0000_01_00_0.conf. Set this machine up with:\n  " +
				strings.Replace(wrapper, "%s", "0000:01:00.0", 1)},
		"headless":              {opts: []Option{WithVirtualGPU(""), WithHeadless(true)}, contains: "cannot be combined with WithHeadless(true), WithManagedDisplay or WithVirtualDisplay"},
		"a managed display":     {opts: []Option{WithVirtualGPU(""), WithManagedDisplay()}, contains: "cannot be combined with WithHeadless(true), WithManagedDisplay or WithVirtualDisplay"},
		"a caller's display":    {opts: []Option{WithVirtualGPU(""), WithVirtualDisplay(":5")}, contains: "cannot be combined with WithHeadless(true), WithManagedDisplay or WithVirtualDisplay"},
		"require_gpu alone":     {opts: []Option{WithRequireGPU(false)}, contains: "WithRequireGPU applies to WithVirtualGPU only"},
		"require_gpu with Xvfb": {opts: []Option{WithRequireGPU(true), WithManagedDisplay()}, contains: "WithRequireGPU applies to WithVirtualGPU only"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeGPUHost(t, tc.devices...)
			if tc.env != "" {
				t.Setenv(gpuEnvVar, tc.env)
			}
			configFor := ""
			if len(tc.devices) > 0 && !tc.noConfig {
				configFor = tc.devices[0].PCI
			}
			xorg := fakeXorgScript
			if tc.noXorg {
				xorg = ""
			}
			dir, conf, _ := fakeXorg(t, xorg, configFor)
			if tc.noXorg {
				t.Setenv("PATH", t.TempDir())
			}
			if tc.host != "" {
				displayHostOS = tc.host
			}
			opts := append([]Option{WithExecutablePath(plannedBuild(t))}, tc.opts...)
			_, err := Launch(context.Background(), opts...)
			if err == nil {
				t.Fatal("Launch succeeded")
			}
			// Xvfb's own errors are not a GPU display's.
			if tc.want != nil && (!errors.Is(err, tc.want) || errors.Is(err, ErrGpuDisplayError) != (tc.want != ErrVirtualDisplayNotSupported) ||
				err.Error() != "camoufox: "+strings.ReplaceAll(tc.message, "CONF", conf)) {
				t.Errorf("Launch: %v, want %q", err, tc.message)
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Errorf("Launch: %v, want it to say %q", err, tc.contains)
			}
			if _, err := os.Stat(filepath.Join(dir, "pid")); !os.IsNotExist(err) {
				t.Errorf("an Xorg was started (%v)", err)
			}
		})
	}
}

func TestStartGPUDisplayRefusesAReadOnlyMount(t *testing.T) {
	g := gpuDevice{pciAddress: "0000:03:00.0"}
	dir, _, _ := fakeXorg(t, fakeXorgScript, g.pciAddress)
	old := dirAccess
	dirAccess = func(string) error { return syscall.EROFS }
	t.Cleanup(func() { dirAccess = old })
	_, err := startGPUDisplay(context.Background(), g, false, true)
	if !errors.Is(err, ErrCannotExecuteXorg) || !strings.Contains(err.Error(), "is on a read-only mount") {
		t.Fatalf("startGPUDisplay: %v, want the read-only mount refusal", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "args")); !os.IsNotExist(err) {
		t.Errorf("Xorg was started (%v)", err)
	}
}

// A folder only root can write to is no refusal: Xorg.wrap starts Xorg as root.
func TestStartGPUDisplayWithAFolderOnlyRootWrites(t *testing.T) {
	g := gpuDevice{pciAddress: "0000:03:00.0"}
	dir, _, _ := fakeXorg(t, fakeXorgScript, g.pciAddress)
	folder := filepath.Join(dir, ".X11-unix")
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	d, err := startGPUDisplay(context.Background(), g, false, true)
	if err != nil {
		t.Fatal(err)
	}
	d.kill()
}

// The display starts as Python's does: Xorg takes its config by name as a user,
// reports its display, and a client of it is held until kill, which stops Xorg
// and clears what it left.
func TestStartGPUDisplay(t *testing.T) {
	g := gpuDevice{pciAddress: "0000:03:00.0", renderNode: "/dev/dri/renderD128", vendorID: "0x1002", deviceID: "0x744c", kernelDriver: "amdgpu"}
	dir, _, setup := fakeXorg(t, fakeXorgScript, g.pciAddress)
	d, err := startGPUDisplay(context.Background(), g, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if d.name() != ":99" {
		t.Errorf("display %q, want :99", d.name())
	}
	if got, want := readFile(t, filepath.Join(dir, "args")),
		"-displayfd 3 -config "+configName(g)+" -terminate 2 -nolisten tcp -sharevts -novtswitch"; got != want {
		t.Errorf("Xorg ran with %q, want %q", got, want)
	}
	select {
	case got := <-setup:
		if !bytes.Equal(got, x11Setup) {
			t.Errorf("the held client sent %x, want %x", got, x11Setup)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no client connected to the display")
	}
	d.kill()
	select {
	case _, open := <-setup:
		if open {
			t.Error("the client sent more than its setup request")
		}
	case <-time.After(5 * time.Second):
		t.Error("kill left the client connected")
	}
	checkDisplayStopped(t, dir)
	d.kill() // once
}

// As root Xorg takes a temporary config and log, which kill removes.
func TestStartGPUDisplayAsRoot(t *testing.T) {
	g := gpuDevice{pciAddress: "0000:01:00.0", renderNode: "/dev/dri/renderD129", vendorID: "0x10de", deviceID: "0x2204", kernelDriver: "nvidia"}
	dir, _, _ := fakeXorg(t, fakeXorgScript, "")
	geteuid = func() int { return 0 }
	d, err := startGPUDisplay(context.Background(), g, false, true)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Fields(readFile(t, filepath.Join(dir, "args")))
	if len(args) < 7 || args[2] != "-config" || args[4] != "-logfile" || args[5] != strings.TrimSuffix(args[3], ".conf")+".log" {
		t.Fatalf("Xorg ran with %q, want -config and -logfile temporary files", args)
	}
	config, err := os.ReadFile(args[3])
	if err != nil || string(config) != xorgConfig(g, gpuScreen) {
		t.Errorf("the config is %q (%v), want xorgConfig", config, err)
	}
	d.kill()
	if _, err := os.Stat(args[3]); !os.IsNotExist(err) {
		t.Errorf("kill left the config behind (%v)", err)
	}
	checkDisplayStopped(t, dir)
}

// Every way Xorg fails once started is Python's error and leaves no Xorg.
func TestStartGPUDisplayFailures(t *testing.T) {
	// Xorg takes the VT before it reports its display, so kill can come before the
	// number is known. Its files are then Xorg's to remove on SIGTERM, as here.
	const vtSwitch = "#!/bin/sh\ntrap 'rm -f \"$FAKE_DIR/.X11-unix/X99\"; kill $!; exit' TERM\n" +
		"echo $$ > \"$FAKE_DIR/pid\"\necho tty98 > \"$FAKE_DIR/vt\"\n"
	const vtTaken = "Xorg on 0000:03:00.0 AMD [0x1002:0x744c] driver=amdgpu /dev/dri/renderD128 switched the active VT away from tty99. Switch back with `sudo chvt 99`."
	g := gpuDevice{pciAddress: "0000:03:00.0", renderNode: "/dev/dri/renderD128", vendorID: "0x1002", deviceID: "0x744c", kernelDriver: "amdgpu"}
	for name, tc := range map[string]struct {
		xorg string
		want error
		text string
	}{
		"exits early": {xorg: "#!/bin/sh\nexit 1\n", want: ErrCannotExecuteXorg, text: "Xorg did not report a display (got '', exit status 1)"},
		"exits once started": {xorg: "#!/bin/sh\necho $$ > \"$FAKE_DIR/pid\"\necho 99 >&3\nexit 3\n", want: ErrCannotExecuteXorg,
			text: "Xorg exited (3) right after starting. See /var/log/Xorg.99.log."},
		"switches the VT": {xorg: vtSwitch + "echo 99 >&3\nsleep 60 & wait\n", want: ErrGpuVtTakeover, text: vtTaken},
		"switches the VT before it reports a display": {xorg: vtSwitch + "sleep 60 & wait\n", want: ErrGpuVtTakeover, text: vtTaken},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _, _ := fakeXorg(t, tc.xorg, g.pciAddress)
			// A VT no machine has, so putting it back reaches no session or console.
			vt := filepath.Join(dir, "vt")
			if err := os.WriteFile(vt, []byte("tty99\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			old := activeVT
			activeVT = vt
			t.Cleanup(func() { activeVT = old })
			_, err := startGPUDisplay(context.Background(), g, false, true)
			if !errors.Is(err, tc.want) || !strings.HasPrefix(err.Error(), "camoufox: "+tc.text) {
				t.Errorf("start: %v, want %s %q", err, tc.want, tc.text)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "pid")); statErr == nil {
				checkDisplayStopped(t, dir)
			}
		})
	}
}

// kill stops what runs on its display, and nothing else.
func TestGPUDisplayKillStopsTheDisplaysProcesses(t *testing.T) {
	g := gpuDevice{pciAddress: "0000:03:00.0", renderNode: "/dev/dri/renderD128", vendorID: "0x1002", deviceID: "0x744c", kernelDriver: "amdgpu"}
	_, _, _ = fakeXorg(t, fakeXorgScript, g.pciAddress)
	d, err := startGPUDisplay(context.Background(), g, false, true)
	if err != nil {
		t.Fatal(err)
	}
	spawn := func(display string) <-chan error {
		cmd := exec.Command("sleep", "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		dir := filepath.Join(procDir, strconv.Itoa(cmd.Process.Pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "environ"), "HOME=/\x00DISPLAY="+display+"\x00")
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		return done
	}
	victim, bystander := spawn(":99"), spawn(":98")
	d.kill()
	select {
	case <-victim:
	case <-time.After(10 * time.Second):
		t.Error("kill left a process on its display running")
	}
	select {
	case <-bystander:
		t.Error("kill stopped a process on another display")
	case <-time.After(200 * time.Millisecond):
	}
}

// A GPU display's launch runs the browser on it with Firefox's GPU prefs on,
// under the caller's own, and stops it when the launch fails.
func TestLaunchVirtualGPUSetsThePrefsAndStopsXorg(t *testing.T) {
	fakeGPUHost(t, amdCard)
	dir, _, _ := fakeXorg(t, fakeXorgScript, amdCard.PCI)
	t.Cleanup(SetHostGPU("Mesa", "llvmpipe"))
	exe, _ := fakeBundle(t)
	writeScript(t, exe, "#!/bin/sh\n")
	writeFile(t, filepath.Join(filepath.Dir(exe), "application.ini"), "[App]\nVersion=159.0\n")
	var prefs map[string]any
	var display string
	hostGPU = func(_ context.Context, lc *launchConfig) (*gpu, error) {
		prefs, display = lc.firefoxUserPrefs, lc.virtualDisplay
		return nil, errors.New("host GPU probe failed")
	}
	_, err := Launch(context.Background(), WithExecutablePath(exe), WithVirtualGPU("amd"), WithIKnowWhatImDoing(),
		WithOS(config.HostOS()), WithFirefoxUserPref("gfx.canvas.accelerated", false))
	if err == nil || !strings.Contains(err.Error(), "host GPU probe failed") {
		t.Fatalf("Launch: %v, want the probe's failure", err)
	}
	if display != ":99" {
		t.Errorf("the plan ran on %q, want :99", display)
	}
	for k, want := range gpuPrefs {
		if k == "gfx.canvas.accelerated" {
			want = false
		}
		if prefs[k] != want {
			t.Errorf("pref %s = %v, want %v", k, prefs[k], want)
		}
	}
	checkDisplayStopped(t, dir)
}

// Rendering on the card is a process on the display holding its DRM node with
// work accounted to an engine, or the NVIDIA driver's node open.
func TestGPUDisplayUsesGPU(t *testing.T) {
	display := &gpuDisplay{x: &virtualDisplay{number: 99, cmd: &exec.Cmd{Process: &os.Process{Pid: -1}}}}
	process := func(pid int, env string, fds map[string]string) {
		dir := filepath.Join(procDir, strconv.Itoa(pid))
		if err := os.MkdirAll(filepath.Join(dir, "fd"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "fdinfo"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "environ"), []byte(env), 0o644); err != nil {
			t.Fatal(err)
		}
		for fd, target := range fds {
			if err := os.Symlink(target, filepath.Join(dir, "fd", fd)); err != nil {
				t.Fatal(err)
			}
		}
	}
	info := func(pid int, fd, text string) {
		if err := os.WriteFile(filepath.Join(procDir, strconv.Itoa(pid), "fdinfo", fd), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		gpu  gpuDevice
		set  func()
		uses bool
	}{
		"nothing on the display": {gpu: gpuDevice{renderNode: "/dev/dri/renderD128"}, set: func() {}},
		"the node open, no work": {gpu: gpuDevice{renderNode: "/dev/dri/renderD128"}, set: func() {
			process(10, "A=1\x00DISPLAY=:99\x00", map[string]string{"7": "/dev/dri/renderD128"})
			info(10, "7", "drm-engine-gfx:\t0 ns\n")
		}},
		"work on the render node": {gpu: gpuDevice{renderNode: "/dev/dri/renderD128"}, uses: true, set: func() {
			process(10, "DISPLAY=:99\x00", map[string]string{"7": "/dev/dri/renderD128"})
			info(10, "7", "drm-engine-gfx:\t5 ns\n")
		}},
		"work on the card node": {gpu: gpuDevice{renderNode: "/dev/dri/renderD128", cardNode: "/dev/dri/card1"}, uses: true, set: func() {
			process(10, "DISPLAY=:99\x00", map[string]string{"7": "/dev/dri/card1"})
			info(10, "7", "drm-cycles-rcs:\t5\n")
		}},
		"work on another display": {gpu: gpuDevice{renderNode: "/dev/dri/renderD128"}, set: func() {
			process(10, "DISPLAY=:98\x00", map[string]string{"7": "/dev/dri/renderD128"})
			info(10, "7", "drm-engine-gfx:\t5 ns\n")
		}},
		"work on another card": {gpu: gpuDevice{renderNode: "/dev/dri/renderD128"}, set: func() {
			process(10, "DISPLAY=:99\x00", map[string]string{"7": "/dev/dri/renderD129"})
			info(10, "7", "drm-engine-gfx:\t5 ns\n")
		}},
		"the NVIDIA node open": {gpu: gpuDevice{renderNode: "/dev/dri/renderD129", nvidiaNode: "/dev/nvidia1"}, uses: true, set: func() {
			process(10, "DISPLAY=:99\x00", map[string]string{"9": "/dev/nvidia1"})
		}},
		"another NVIDIA node open": {gpu: gpuDevice{renderNode: "/dev/dri/renderD129", nvidiaNode: "/dev/nvidia1"}, set: func() {
			process(10, "DISPLAY=:99\x00", map[string]string{"9": "/dev/nvidia0"})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			old := procDir
			procDir = t.TempDir()
			t.Cleanup(func() { procDir = old })
			tc.set()
			display.gpu = tc.gpu
			if got := display.usesGPU(); got != tc.uses {
				t.Errorf("usesGPU = %v, want %v", got, tc.uses)
			}
		})
	}
}

// A browser that never rendered on the card fails the launch, or with
// require_gpu off warns.
func TestGPUDisplayCheckGPU(t *testing.T) {
	display := &gpuDisplay{gpu: gpuDevice{pciAddress: "0000:03:00.0", renderNode: "/dev/dri/renderD128"}, x: &virtualDisplay{number: 99},
		requireGPU: true}
	var out bytes.Buffer
	if err := display.checkGPU(true, &out); err != nil || out.Len() != 0 {
		t.Errorf("a browser on the GPU: %v, %q", err, out.String())
	}
	err := display.checkGPU(false, &out)
	if !errors.Is(err, ErrGpuSoftwareFallback) || out.Len() != 0 ||
		!strings.HasPrefix(err.Error(), "camoufox: The browser on :99 never rendered on 0000:03:00.0 ") {
		t.Errorf("a browser in software: %v, %q", err, out.String())
	}
	display.requireGPU = false
	if err := display.checkGPU(false, &out); err != nil {
		t.Fatal(err)
	}
	if want := "camoufox: LeakWarning: The browser on the WithVirtualGPU display never rendered on the GPU"; !strings.HasPrefix(out.String(), want) ||
		!strings.Contains(out.String(), "Pass `WithRequireGPU(true)` (the default) to fail the launch instead.") ||
		strings.Contains(out.String(), "WithIKnowWhatImDoing") {
		t.Errorf("warning %q", out.String())
	}
}

// What keeps Xorg.wrap from starting Xorg is named in the errors.
func TestGPUSetupProblems(t *testing.T) {
	dir := t.TempDir()
	wrapper, conf := filepath.Join(dir, "Xorg.wrap"), filepath.Join(dir, "Xwrapper.config")
	oldWrappers, oldConf := xorgWrappers, xwrapperConfig
	xorgWrappers, xwrapperConfig = []string{wrapper, filepath.Join(dir, "other")}, conf
	t.Cleanup(func() { xorgWrappers, xwrapperConfig = oldWrappers, oldConf })
	same := func(got, want []string) {
		t.Helper()
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("problems %q, want %q", got, want)
		}
	}
	same(setupProblems(), []string{
		"no setuid Xorg.wrap (" + wrapper + " or " + filepath.Join(dir, "other") + ")",
		conf + " has allowed_users=unset, needs allowed_users=anybody",
		conf + " has needs_root_rights=unset, needs needs_root_rights=yes",
	})
	writeFile(t, wrapper, "")
	writeFile(t, conf, "# stock\nallowed_users = console\nneeds_root_rights=auto\n")
	same(setupProblems(), []string{
		conf + " has allowed_users=console, needs allowed_users=anybody",
		conf + " has needs_root_rights=auto, needs needs_root_rights=yes",
	})
	writeFile(t, conf, "allowed_users=anybody\n needs_root_rights = yes\n")
	same(setupProblems(), nil)
}

// The wait is a finite, non-negative number of seconds: ParseFloat also reads
// inf and nan, which would wait forever or not at all.
func TestGPUWaitRefusesWhatIsNotASeconds(t *testing.T) {
	display := &gpuDisplay{}
	for _, v := range []string{"abc", "-1", "inf", "+Inf", "-inf", "nan", "NaN"} {
		t.Setenv(gpuWaitEnvVar, v)
		if _, err := display.waitForGPU(context.Background()); err == nil ||
			!strings.Contains(err.Error(), gpuWaitEnvVar+" must be a number of seconds") {
			t.Errorf("%s=%q: %v", gpuWaitEnvVar, v, err)
		}
	}
	t.Setenv(gpuWaitEnvVar, "0")
	if active, err := display.waitForGPU(context.Background()); active || err != nil {
		t.Errorf("a wait of 0 s: %v, %v", active, err)
	}
}

// Python's prove_gpu opens a page with browser.new_page(), a throwaway context
// that closes with the page, so the probe never opens a window in the caller's
// default context. A persistent profile has no other context to use.
func TestProbeContext(t *testing.T) {
	in := make(chan []byte, 16)
	sent := make(chan map[string]any, 16)
	conn := juggler.NewConnection(juggler.NewPipe(&scriptedReader{in: in}, &capturingWriter{out: sent}, nil))
	b := &Browser{conn: conn, root: conn.RootSession(), contexts: map[string]*BrowserContext{}}
	methods := make(chan string, 16)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case m := <-sent:
				methods <- m["method"].(string)
				result := `{}`
				if m["method"] == "Browser.createBrowserContext" {
					result = `{"browserContextId":"probe1"}`
				}
				in <- []byte(fmt.Sprintf(`{"id":%d,"result":%s}`+"\x00", int64(m["id"].(float64)), result))
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		conn.Close()
	})
	ctx := context.Background()

	bc, err := probeContext(ctx, b, true)
	if err != nil || bc != b.DefaultContext() {
		t.Fatalf("a persistent profile probes in its own context: %v, %v", bc, err)
	}
	bc, err = probeContext(ctx, b, false)
	if err != nil || bc.ID() != "probe1" {
		t.Fatalf("a probe of its own: %v, %v", bc, err)
	}
	if err := bc.Close(ctx); err != nil {
		t.Fatal(err)
	}
	var got []string
	for len(got) < 2 {
		select {
		case m := <-methods:
			got = append(got, m)
		case <-time.After(2 * time.Second):
			t.Fatalf("requests %q", got)
		}
	}
	if strings.Join(got, " ") != "Browser.createBrowserContext Browser.removeBrowserContext" {
		t.Errorf("requests %q", got)
	}
}

// `camoufox gpu-setup` and `gpu-xorg-config` print what the launch would use for
// the GPU the selector names, on the host's own device list, as root or not.
func TestGPUCommandsPrintForTheSelectedGPU(t *testing.T) {
	fakeGPUHost(t, amdCard, nvidiaCard)
	g, err := selectGPU(nvidiaCard.PCI, enumerateGPUs(gpuRoot))
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []bool{false, true} {
		oldEuid := geteuid
		geteuid = func() int {
			if root {
				return 0
			}
			return 1000
		}
		got, err := GPUSetupScript(nvidiaCard.PCI)
		geteuid = oldEuid
		if err != nil || got != setupScript(g, root) {
			t.Errorf("setup script (root %v): %q, %v", root, got, err)
		}
	}
	if got, err := GPUXorgConfig(nvidiaCard.PCI); err != nil || got != xorgConfig(g, gpuScreen) {
		t.Errorf("xorg config: %q, %v", got, err)
	}
	t.Setenv(gpuEnvVar, amdCard.PCI)
	if got, err := GPUXorgConfig(""); err != nil || !strings.Contains(got, "amdgpu") {
		t.Errorf("CAMOUFOX_GPU is not honoured: %q, %v", got, err)
	}
	if _, err := GPUXorgConfig("0000:ff:00.0"); err == nil {
		t.Error("a selector no GPU has was accepted")
	}
}
