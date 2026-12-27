//go:build !windows

package camoufox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// #593: GPU enumeration and selection, the Xorg config, the setup script, the
// errors of a host without Xorg and the prefs are pythonlib's
// (ci/tests/test_goapi_gpu_display_vectors.py). The fake hosts are built from
// the same device lists.
type vectorDevice struct {
	PCI, Vendor, Device, Driver, Render string
	Card                                *string
	NvidiaMinor                         *int    `json:"nvidia_minor"`
	BootVGA                             *string `json:"boot_vga"`
}

// vectorNode is the render node of a headless launch, or its error.
type vectorNode struct {
	Env            *string
	Node           *string
	Error, Message string
	Warnings       []string
}

type gpuVectors struct {
	Hosts []struct {
		Name    string
		Devices []vectorDevice
		GPUs    []struct {
			PCIAddress   string   `json:"pci_address"`
			RenderNode   string   `json:"render_node"`
			CardNode     *string  `json:"card_node"`
			VendorID     string   `json:"vendor_id"`
			DeviceID     string   `json:"device_id"`
			KernelDriver string   `json:"kernel_driver"`
			NvidiaNode   *string  `json:"nvidia_node"`
			BootVGA      bool     `json:"boot_vga"`
			DrmNodes     []string `json:"drm_nodes"`
			Vendor       string
			BusID        string `json:"bus_id"`
			XorgDriver   string `json:"xorg_driver"`
			Text         string
		}
		Selections []struct {
			Selector *string
			Env      *string
			GPU      string
			Error    string
			Message  string
		}
		Headless []struct {
			Closed    bool
			Named     []vectorNode
			Automatic vectorNode
		}
	}
	Configs []struct {
		PCIAddress string `json:"pci_address"`
		Screen     *string
		Config     string
	}
	Scripts []struct {
		PCIAddress string `json:"pci_address"`
		Root       bool
		Command    string
		Script     string
	}
	Errors   map[string]struct{ Error, Message string }
	Problems []string
	Prefs    map[string]any
	Fdinfo   []struct {
		Text string
		Drew bool
	}
	EnvVar        string   `json:"env_var"`
	DefaultScreen string   `json:"default_screen"`
	ServerFlags   []string `json:"server_flags"`
	WaitS         float64  `json:"wait_s"`
	WaitEnvVar    string   `json:"wait_env_var"`
	ProbePage     string   `json:"probe_page"`
}

func loadGPUVectors(t *testing.T) gpuVectors {
	t.Helper()
	data, err := os.ReadFile("testdata/gpu-display-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v gpuVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// buildGPUHost writes the sysfs, /dev and /proc tree of a host with devices.
func buildGPUHost(t *testing.T, devices []vectorDevice) string {
	t.Helper()
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "sys/class/drm"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "dev/dri"), 0o755))
	for _, d := range devices {
		pci := filepath.Join(root, "sys/devices/pci0000:00", d.PCI)
		must(os.MkdirAll(pci, 0o755))
		must(os.WriteFile(filepath.Join(pci, "vendor"), []byte(d.Vendor+"\n"), 0o644))
		must(os.WriteFile(filepath.Join(pci, "device"), []byte(d.Device+"\n"), 0o644))
		must(os.WriteFile(filepath.Join(pci, "uevent"), []byte("DRIVER="+d.Driver+"\nPCI_SLOT_NAME="+d.PCI+"\n"), 0o644))
		if d.BootVGA != nil {
			must(os.WriteFile(filepath.Join(pci, "boot_vga"), []byte(*d.BootVGA+"\n"), 0o644))
		}
		nodes := []string{d.Render}
		if d.Card != nil {
			nodes = append(nodes, *d.Card)
		}
		for _, n := range nodes {
			dir := filepath.Join(root, "sys/class/drm", n)
			must(os.Mkdir(dir, 0o755))
			must(os.Symlink(pci, filepath.Join(dir, "device")))
		}
		must(os.WriteFile(filepath.Join(root, "dev/dri", d.Render), nil, 0o644))
		if d.NvidiaMinor != nil {
			info := filepath.Join(root, "proc/driver/nvidia/gpus", d.PCI)
			must(os.MkdirAll(info, 0o755))
			must(os.WriteFile(filepath.Join(info, "information"),
				[]byte("Model: GPU\nDevice Minor:  "+strconv.Itoa(*d.NvidiaMinor)+"\n"), 0o644))
		}
	}
	return root
}

// goapiGPUNames is what the Python messages say in goapi's own words: its
// option, and its own `camoufox gpu-setup` in place of the Python package's.
var goapiGPUNames = strings.NewReplacer(`headless="virtual-gpu"`, "WithVirtualGPU", "gpu=", "WithGPU (for WithHeadless), WithVirtualGPU",
	"python -m camoufox gpu-setup", "camoufox gpu-setup")

// goapiSetupCommand is the setup command, and the script that names it, in goapi's words.
var goapiSetupCommand = strings.NewReplacer("python -m camoufox gpu-setup", "camoufox gpu-setup")

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestGPUEnumerationMatchesPythonlib(t *testing.T) {
	for _, host := range loadGPUVectors(t).Hosts {
		got := enumerateGPUs(buildGPUHost(t, host.Devices))
		if len(got) != len(host.GPUs) {
			t.Errorf("%s: %d GPUs, want %d", host.Name, len(got), len(host.GPUs))
			continue
		}
		for i, want := range host.GPUs {
			g := got[i]
			if g.pciAddress != want.PCIAddress || g.renderNode != want.RenderNode || g.cardNode != orEmpty(want.CardNode) ||
				g.vendorID != want.VendorID || g.deviceID != want.DeviceID || g.kernelDriver != want.KernelDriver ||
				g.nvidiaNode != orEmpty(want.NvidiaNode) || g.bootVGA != want.BootVGA {
				t.Errorf("%s [%d]: %+v, want %+v", host.Name, i, g, want)
			}
			if !reflect.DeepEqual(g.drmNodes(), want.DrmNodes) || g.vendor() != want.Vendor || g.busID() != want.BusID ||
				g.xorgDriver() != want.XorgDriver || g.String() != want.Text {
				t.Errorf("%s [%d]: derived values differ from %+v", host.Name, i, want)
			}
		}
	}
}

func TestGPUSelectionMatchesPythonlib(t *testing.T) {
	v := loadGPUVectors(t)
	exceptions := map[string]error{
		"NoGpuFound": ErrNoGpuFound, "GpuNotFound": ErrGpuNotFound, "AmbiguousGpuSelection": ErrAmbiguousGpuSelection,
	}
	for _, host := range v.Hosts {
		gpus := enumerateGPUs(buildGPUHost(t, host.Devices))
		for _, c := range host.Selections {
			t.Setenv(v.EnvVar, "")
			os.Unsetenv(v.EnvVar)
			if c.Env != nil {
				t.Setenv(v.EnvVar, *c.Env)
			}
			selector := orEmpty(c.Selector)
			got, err := selectGPU(selector, gpus)
			what := host.Name + " " + strconv.Quote(selector) + " env " + orEmpty(c.Env)
			switch {
			case c.Error == "" && (err != nil || got.pciAddress != c.GPU):
				t.Errorf("%s: %v %v, want %s", what, got.pciAddress, err, c.GPU)
			case c.Error != "" && (!errors.Is(err, exceptions[c.Error]) || !errors.Is(err, ErrGpuDisplayError) ||
				!errors.Is(err, ErrVirtualDisplayError) || err.Error() != "camoufox: "+goapiGPUNames.Replace(c.Message)):
				t.Errorf("%s: %v, want %s %q", what, err, c.Error, c.Message)
			}
		}
	}
}

// closeNodes puts a folder in place of each render node: one nobody can open for
// writing, root neither.
func closeNodes(t *testing.T, root string, devices []vectorDevice) {
	t.Helper()
	for _, d := range devices {
		node := filepath.Join(root, "dev/dri", d.Render)
		if err := errors.Join(os.Remove(node), os.Mkdir(node, 0o755)); err != nil {
			t.Fatal(err)
		}
	}
}

// #799: the card a headless launch draws on, named or not.
func TestHeadlessRenderNodeMatchesPythonlib(t *testing.T) {
	v := loadGPUVectors(t)
	exceptions := map[string]error{
		"NoGpuFound": ErrNoGpuFound, "GpuNotFound": ErrGpuNotFound, "AmbiguousGpuSelection": ErrAmbiguousGpuSelection,
		"GpuSoftwareFallback": ErrGpuSoftwareFallback,
	}
	for _, host := range v.Hosts {
		for _, c := range host.Headless {
			root := buildGPUHost(t, host.Devices)
			if c.Closed {
				closeNodes(t, root, host.Devices)
			}
			for _, named := range c.Named {
				t.Setenv(v.EnvVar, orEmpty(named.Env))
				node, err := namedRenderNode("", root)
				what := fmt.Sprintf("%s, closed %v, env %s", host.Name, c.Closed, orEmpty(named.Env))
				if named.Error != "" {
					if !errors.Is(err, exceptions[named.Error]) || err.Error() != "camoufox: "+goapiGPUNames.Replace(named.Message) {
						t.Errorf("%s: %v, want %s %q", what, err, named.Error, named.Message)
					}
				} else if err != nil || node != orEmpty(named.Node) {
					t.Errorf("%s: %q %v, want %q", what, node, err, orEmpty(named.Node))
				}
			}
			var warn, want strings.Builder
			for _, w := range c.Automatic.Warnings {
				printLeak(&want, goapiNames.Replace(w))
			}
			if node := automaticRenderNode(root, &warn); node != orEmpty(c.Automatic.Node) || warn.String() != want.String() {
				t.Errorf("%s, closed %v: %q warning %q, want %q warning %q", host.Name, c.Closed, node, warn.String(), orEmpty(c.Automatic.Node), want.String())
			}
		}
	}
}

func TestXorgConfigAndSetupMatchPythonlib(t *testing.T) {
	v := loadGPUVectors(t)
	var every []gpuDevice
	for _, host := range v.Hosts {
		if host.Name == "three" {
			every = enumerateGPUs(buildGPUHost(t, append(host.Devices, vectorDevice{
				PCI: "0000:04:00.0", Vendor: "0x10de", Device: "0x1c82", Driver: "nvidia", Render: "renderD131",
				Card: ptr("card3"), NvidiaMinor: ptr(3)})))
		}
	}
	find := func(pci string) gpuDevice {
		for _, g := range every {
			if g.pciAddress == pci {
				return g
			}
		}
		t.Fatalf("no GPU %s", pci)
		return gpuDevice{}
	}
	for _, c := range v.Configs {
		screen := gpuScreen
		if c.Screen != nil {
			screen = *c.Screen
		}
		g := find(c.PCIAddress)
		if got := xorgConfig(g, screen); got != c.Config {
			t.Errorf("config of %s at %s differs:\n%s\nwant:\n%s", c.PCIAddress, screen, got, c.Config)
		}
	}
	for _, c := range v.Scripts {
		g := find(c.PCIAddress)
		if got, want := setupCommand(g, c.Root), goapiSetupCommand.Replace(c.Command); got != want {
			t.Errorf("command for %s (root %v): %q, want %q", c.PCIAddress, c.Root, got, want)
		}
		if got, want := setupScript(g, c.Root), goapiSetupCommand.Replace(c.Script); got != want {
			t.Errorf("script for %s (root %v) differs:\n%s\nwant:\n%s", c.PCIAddress, c.Root, got, want)
		}
	}
	if configName(every[0]) != "camoufox-gpu-0000_00_02_0.conf" {
		t.Errorf("config name %q", configName(every[0]))
	}
}

func TestGPUDisplayErrorsMatchPythonlib(t *testing.T) {
	v := loadGPUVectors(t)
	var devices []vectorDevice
	for _, host := range v.Hosts {
		if host.Name == "three" {
			devices = host.Devices
		}
	}
	g := enumerateGPUs(buildGPUHost(t, devices))[0]
	defer func(l func(string) (string, error), f func(string) bool, dir string) {
		lookPath, isRegular, systemConfigDir = l, f, dir
	}(lookPath, isRegular, systemConfigDir)
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	isRegular = func(string) bool { return false }
	systemConfigDir = "/etc/X11"
	check := func(name string, err error, kind error) {
		t.Helper()
		want := v.Errors[name]
		if !errors.Is(err, kind) || !errors.Is(err, ErrGpuDisplayError) || err.Error() != "camoufox: "+goapiGPUNames.Replace(want.Message) {
			t.Errorf("%s: %v, want %s %q", name, err, want.Error, want.Message)
		}
	}
	_, err := xorgPath(g, true)
	check("no Xorg as root", err, ErrCannotFindXorg)
	_, err = xorgPath(g, false)
	check("no Xorg as user", err, ErrCannotFindXorg)
	d := &gpuDisplay{gpu: g}
	_, err = d.command()
	check("no config as user", err, ErrCannotExecuteXorg)

	const exited = "Xorg exited (3) right after starting. See /var/log/Xorg.3.log."
	on3 := func(root bool) *gpuDisplay { return &gpuDisplay{gpu: g, root: root, x: &virtualDisplay{number: 3}} }
	defer func(f func() []string) { setupProblems = f }(setupProblems)
	setupProblems = func() []string { return v.Problems }
	check("a start that failed as a user, Xorg.wrap not set up", on3(false).failed(exited), ErrCannotExecuteXorg)
	setupProblems = func() []string { return nil }
	check("a start that failed as a user, Xorg.wrap set up", on3(false).failed(exited), ErrCannotExecuteXorg)
	check("a start that failed as root", on3(true).failed(exited), ErrCannotExecuteXorg)
	check("a browser in software", func() error { d := on3(false); d.requireGPU = true; return d.checkGPU(false, io.Discard) }(),
		ErrGpuSoftwareFallback)

	for name, restored := range map[string]bool{"a VT switch, put back": true, "a VT switch, not put back": false} {
		vt := filepath.Join(t.TempDir(), "active")
		writeFile(t, vt, "tty2\n")
		defer func(vt string, run func(string, ...string) ([]byte, error)) { activeVT, runCommand = vt, run }(activeVT, runCommand)
		activeVT = vt
		runCommand = func(name string, args ...string) ([]byte, error) {
			if name == "chvt" && restored {
				writeFile(t, vt, "tty1\n")
			}
			return nil, errors.New("not on this host")
		}
		d := on3(false)
		d.vt = "tty1"
		check(name, d.vtTaken(), ErrGpuVtTakeover)
	}
}

func TestGPUDataMatchesPythonlib(t *testing.T) {
	v := loadGPUVectors(t)
	if !reflect.DeepEqual(gpuPrefs, v.Prefs) {
		t.Errorf("GPU prefs %v, want %v", gpuPrefs, v.Prefs)
	}
	if gpuEnvVar != v.EnvVar || gpuScreen != v.DefaultScreen || gpuWaitEnvVar != v.WaitEnvVar ||
		gpuWait.Seconds() != v.WaitS || probePage != v.ProbePage || !reflect.DeepEqual(gpuServerFlags, v.ServerFlags) {
		t.Error("a constant differs from pythonlib's")
	}
	for _, c := range v.Fdinfo {
		if got := drewOnGPU(c.Text); got != c.Drew {
			t.Errorf("drewOnGPU(%q) = %v, want %v", c.Text, got, c.Drew)
		}
	}
}

func ptr[T any](v T) *T { return &v }
