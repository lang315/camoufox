package camoufox

// headless="virtual-gpu": a headless Xorg server pinned to one GPU,
// python/src/camoufox/gpudisplay.py's twin. This file is the part that is data:
// which GPUs a host has, which one a selector names, and what Xorg and the
// machine's setup are told. gpudisplay_xorg.go starts and proves the server.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

const (
	// gpuEnvVar names the card when WithVirtualGPU is given none.
	gpuEnvVar = "CAMOUFOX_GPU"
	// gpuWaitEnvVar is how many seconds the browser has to render on the GPU.
	gpuWaitEnvVar = "CAMOUFOX_GPU_WAIT_S"
	// gpuScreen is not 1x1 like Xvfb's: the GPU compositor needs a real surface.
	gpuScreen = "1920x1080x24"
)

// The setuid Xorg.wrap must let any user start Xorg and keep it root, which a
// server with no VT of its own needs to open the card. A package var for tests.
var (
	systemConfigDir = "/etc/X11"
	xwrapperConfig  = "/etc/X11/Xwrapper.config"
	xorgWrappers    = []string{"/usr/lib/xorg/Xorg.wrap", "/usr/libexec/Xorg.wrap"}
)

var xwrapperSettings = [][2]string{{"allowed_users", "anybody"}, {"needs_root_rights", "yes"}}

// gpuPrefs are Firefox's GPU paths, on for this display only; the caller's prefs win.
var gpuPrefs = map[string]any{
	"gfx.webrender.all":                    true,
	"layers.acceleration.force-enabled":    true,
	"gfx.x11-egl.enabled":                  true,
	"gfx.canvas.accelerated":               true,
	"gfx.canvas.accelerated.force-enabled": true,
}

var (
	pciAddress = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-9a-f]$`)
	cardNode   = regexp.MustCompile(`^card\d+$`)
	// drm-engine-<engine>: <n> ns (amdgpu, i915) or drm-cycles-<engine>: <n> (xe).
	// drm-total-cycles counts the GPU's clock whether this client used it or not.
	drmBusy = regexp.MustCompile(`(?m)^drm-(?:engine-[\w-]+:\s*(\d+) ns|cycles-[\w-]+:\s*(\d+))$`)
	nvMinor = regexp.MustCompile(`(?m)^Device Minor:\s*(\d+)`)
)

var vendors = map[string]string{"0x10de": "NVIDIA", "0x1002": "AMD", "0x8086": "Intel"}

// gpuDevice is a GPU with a DRM render node, as sysfs describes it. cardNode
// and nvidiaNode are "" when it has none.
type gpuDevice struct {
	pciAddress, renderNode, cardNode string
	vendorID, deviceID, kernelDriver string
	// nvidiaNode is /dev/nvidia<minor> for the NVIDIA driver, which renders through it.
	nvidiaNode string
	// bootVGA: the card the firmware booted on, which a desktop on this machine draws with.
	bootVGA bool
}

// drmNodes are the card's render node and its primary node: Firefox's GPU work
// is accounted to whichever it was handed.
func (g gpuDevice) drmNodes() []string {
	var nodes []string
	for _, n := range []string{g.renderNode, g.cardNode} {
		if n != "" {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func (g gpuDevice) vendor() string {
	if v, ok := vendors[g.vendorID]; ok {
		return v
	}
	return g.vendorID
}

// busID is Xorg's BusID: decimal bus:device:function, without the domain.
func (g gpuDevice) busID() string {
	parts := strings.Split(g.pciAddress, ":")
	devFn := strings.Split(parts[2], ".")
	n := func(hex string) int64 { v, _ := strconv.ParseInt(hex, 16, 32); return v }
	return fmt.Sprintf("PCI:%d:%d:%d", n(parts[1]), n(devFn[0]), n(devFn[1]))
}

// xorgDriver is modesetting for any KMS device with glamor; NVIDIA needs its own.
func (g gpuDevice) xorgDriver() string {
	if g.kernelDriver == "nvidia" {
		return "nvidia"
	}
	return "modesetting"
}

func (g gpuDevice) String() string {
	return fmt.Sprintf("%s %s [%s:%s] driver=%s %s", g.pciAddress, g.vendor(), g.vendorID, g.deviceID, g.kernelDriver, g.renderNode)
}

// drewOnGPU is whether a DRM file's usage stats (its fdinfo) show work on a GPU engine.
func drewOnGPU(fdinfo string) bool {
	for _, m := range drmBusy.FindAllStringSubmatch(fdinfo, -1) {
		if strings.Trim(m[1]+m[2], "0") != "" {
			return true
		}
	}
	return false
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func uevent(path string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(readTrimmed(path), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			out[k] = v
		}
	}
	return out
}

// enumerateGPUs lists the GPUs under root with a render node and a PCI address,
// in PCI address order: render nodes are numbered in the order the drivers
// loaded, which can change from one boot to the next.
func enumerateGPUs(root string) []gpuDevice {
	drm := filepath.Join(root, "sys/class/drm")
	cards := map[string]string{}
	entries, _ := os.ReadDir(drm)
	for _, e := range entries {
		if !cardNode.MatchString(e.Name()) {
			continue
		}
		if real, err := filepath.EvalSymlinks(filepath.Join(drm, e.Name(), "device")); err == nil {
			cards[real] = "/dev/dri/" + e.Name()
		}
	}

	var gpus []gpuDevice
	nodes, _ := os.ReadDir(filepath.Join(root, "dev/dri"))
	for _, n := range nodes {
		if !strings.HasPrefix(n.Name(), "renderD") {
			continue
		}
		device := filepath.Join(drm, n.Name(), "device")
		real, err := filepath.EvalSymlinks(device)
		if err != nil || !pciAddress.MatchString(filepath.Base(real)) {
			continue
		}
		g := gpuDevice{
			pciAddress:   filepath.Base(real),
			renderNode:   "/dev/dri/" + n.Name(),
			cardNode:     cards[real],
			vendorID:     strings.ToLower(readTrimmed(filepath.Join(device, "vendor"))),
			deviceID:     strings.ToLower(readTrimmed(filepath.Join(device, "device"))),
			kernelDriver: uevent(filepath.Join(device, "uevent"))["DRIVER"],
			bootVGA:      readTrimmed(filepath.Join(device, "boot_vga")) == "1",
		}
		if g.kernelDriver == "nvidia" {
			info := readTrimmed(filepath.Join(root, "proc/driver/nvidia/gpus", g.pciAddress, "information"))
			if m := nvMinor.FindStringSubmatch(info); m != nil {
				g.nvidiaNode = "/dev/nvidia" + m[1]
			}
		}
		gpus = append(gpus, g)
	}
	slices.SortFunc(gpus, func(a, b gpuDevice) int { return strings.Compare(a.pciAddress, b.pciAddress) })
	return gpus
}

func (g gpuDevice) matches(index int, selector string) bool {
	if isDigits(selector) {
		n, err := strconv.Atoi(selector)
		return err == nil && n == index
	}
	ids := strings.ReplaceAll(g.vendorID+":"+g.deviceID, "0x", "")
	names := []string{g.renderNode, filepath.Base(g.renderNode), strings.ToLower(g.vendor()), ids}
	if g.cardNode != "" {
		names = append(names, g.cardNode, filepath.Base(g.cardNode))
	}
	want := strings.ReplaceAll(selector, "0x", "")
	for _, n := range names {
		if strings.ToLower(n) == want {
			return true
		}
	}
	return strings.Contains(g.pciAddress, selector)
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func gpuListing(gpus []gpuDevice, shown []bool) string {
	var lines []string
	for i, g := range gpus {
		if shown == nil || shown[i] {
			lines = append(lines, fmt.Sprintf("  [%d] %s", i, g))
		}
	}
	return strings.Join(lines, "\n")
}

func gpuError(kind *errs.Kind, format string, a ...any) error {
	return errs.Tag(kind, fmt.Errorf("camoufox: "+format, a...))
}

// selectGPU is the one GPU of gpus that selector (or CAMOUFOX_GPU, when it is
// empty) names. A selector is an index into gpus, a render or card node (name
// or /dev/dri path), a PCI address or part of one, vendor:device ids, or a
// vendor name. Without one, the host must have exactly one GPU.
func selectGPU(selector string, gpus []gpuDevice) (gpuDevice, error) {
	if len(gpus) == 0 {
		return gpuDevice{}, gpuError(errs.NoGpuFound, "no GPU render node with a PCI address. "+
			"Is a GPU present, is its driver loaded, and are /dev/dri and /sys visible (--device /dev/dri in a container)?")
	}
	if selector == "" {
		selector = os.Getenv(gpuEnvVar)
	}
	selector = strings.ToLower(strings.TrimSpace(selector))
	if selector == "" {
		if len(gpus) == 1 {
			return gpus[0], nil
		}
		return gpuDevice{}, gpuError(errs.AmbiguousGpuSelection,
			"%d GPUs found. Name one with WithGPU (for WithHeadless), WithVirtualGPU or %s, preferably by PCI address:\n%s",
			len(gpus), gpuEnvVar, gpuListing(gpus, nil))
	}
	matched := make([]bool, len(gpus))
	var found []int
	for i, g := range gpus {
		if g.matches(i, selector) {
			matched[i] = true
			found = append(found, i)
		}
	}
	switch len(found) {
	case 0:
		return gpuDevice{}, gpuError(errs.GpuNotFound, "no GPU matches %s. Available:\n%s",
			pyRepr(selector), gpuListing(gpus, nil))
	case 1:
		return gpus[found[0]], nil
	}
	return gpuDevice{}, gpuError(errs.AmbiguousGpuSelection, "%s matches %d GPUs:\n%s",
		pyRepr(selector), len(found), gpuListing(gpus, matched))
}

// opensNode reports whether this user can open g's render node for reading and
// writing, as the browser has to. Opened, not asked: a container's device rules
// refuse a node whose file mode allows it.
func opensNode(root string, g gpuDevice) bool {
	f, err := os.OpenFile(filepath.Join(root, g.renderNode), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// namedRenderNode is the render node of the card a WithHeadless(true) launch on
// Linux names with selector (or CAMOUFOX_GPU). One this user cannot open is an
// error: the browser would draw in software instead.
func namedRenderNode(selector, root string) (string, error) {
	g, err := selectGPU(selector, enumerateGPUs(root))
	if err != nil {
		return "", err
	}
	if !opensNode(root, g) {
		return "", gpuError(errs.GpuSoftwareFallback, "this user cannot open %s for reading and writing, so a headless browser "+
			"would render in software instead of on %s. Add the user to the group that owns the "+
			"node (usually render), or give the container the device.", g.renderNode, g)
	}
	return g.renderNode, nil
}

// automaticRenderNode is the render node of the card for a WithHeadless(true)
// launch on Linux that named none: the only GPU, else the boot card. "" without
// one that this user can open. Several GPUs and no boot card are a warning: a
// card is never guessed.
func automaticRenderNode(root string, warn io.Writer) string {
	gpus := enumerateGPUs(root)
	found := gpus
	if len(gpus) > 1 {
		found = slices.DeleteFunc(slices.Clone(gpus), func(g gpuDevice) bool { return !g.bootVGA })
	}
	if len(found) == 1 {
		if opensNode(root, found[0]) {
			return found[0].renderNode
		}
		return ""
	}
	if len(gpus) > 0 {
		printLeak(warn, strings.NewReplacer("{count}", strconv.Itoa(len(gpus)), "{gpus}", gpuListing(gpus, nil)).
			Replace(leakWarning("headless_gpu_not_named").text()))
	}
	return ""
}

// renderNodeOf is CAMOU_HEADLESS_RENDER_NODE in the browser's environment,
// or nil when it is not set.
func renderNodeOf(lc *launchConfig) (node *string) {
	for _, e := range baseEnv(lc) {
		if v, ok := strings.CutPrefix(e, renderNodeEnv); ok {
			node = &v
		}
	}
	return node
}

// warnGPUDrawsInSoftware warns when the browser's environment names a render
// node, whoever set it, and the GPU probe read a software renderer.
func warnGPUDrawsInSoftware(warn io.Writer, lc *launchConfig, renderer string) {
	if node := renderNodeOf(lc); node != nil && *node != "" {
		printLeak(warn, strings.NewReplacer("{node}", *node, "{renderer}", renderer).
			Replace(leakWarning("headless_gpu_draws_in_software").text()))
	}
}

// nameHeadlessGPU names the GPU a headless launch on Linux draws on, for the
// browser's environment and the host GPU probe's (baseEnv). A value the caller
// set there wins over CAMOUFOX_GPU, and contradicts another card in WithGPU. An
// automatic choice waits in lc.automaticNode for the rendering plan, which can
// refuse it; a launch WithNoFingerprint plans nothing, and so gets none.
func nameHeadlessGPU(lc *launchConfig, hostOS string, warn io.Writer) error {
	if !lc.headless || hostOS != "linux" {
		if lc.headlessGPU != nil {
			return errors.New("camoufox: WithGPU applies to WithHeadless(true) on Linux only; WithVirtualGPU takes its own GPU")
		}
		return nil
	}
	set := renderNodeOf(lc)
	selector := ""
	switch {
	case lc.headlessGPU != nil:
		selector = *lc.headlessGPU
	case set != nil:
		return nil
	case strings.TrimSpace(os.Getenv(gpuEnvVar)) == "":
		if !lc.skipFingerprint {
			lc.automaticNode = automaticRenderNode(gpuRoot, warn)
		}
		return nil
	}
	node, err := namedRenderNode(selector, gpuRoot)
	if err != nil {
		return err
	}
	if set == nil {
		lc.renderNode = renderNodeEnv + node
	} else if *set != node {
		return fmt.Errorf("camoufox: WithGPU(%q) is %s, but the environment has %s%s. Pass one of them", selector, node, renderNodeEnv, pyRepr(*set))
	}
	return nil
}

// pyRepr quotes s as Python's repr does, which the messages quote a selector with.
func pyRepr(s string) string {
	quote := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = `"`
	}
	var b strings.Builder
	b.WriteString(quote)
	for _, r := range s {
		switch {
		case string(r) == quote || r == '\\':
			b.WriteString(`\` + string(r))
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString(quote)
	return b.String()
}

// xorgConfig is an xorg.conf that drives g with a virtual screen and no outputs.
// UseDisplayDevice "None" keeps the NVIDIA driver off every connector, so it
// needs no DRM master and coexists with a desktop on the same card.
func xorgConfig(g gpuDevice, screen string) string {
	dims := strings.Split(screen, "x")
	width, height, depth := dims[0], dims[1], dims[2]
	offscreen := ""
	if g.xorgDriver() == "nvidia" {
		offscreen = "\tOption      \"UseDisplayDevice\" \"None\"\n"
	}
	return fmt.Sprintf(`# Generated by camoufox for headless="virtual-gpu".
# GPU: %[1]s %[2]s [%[3]s:%[4]s] driver=%[5]s
Section "ServerFlags"
	Option      "AutoAddDevices" "false"
	Option      "AutoAddGPU"     "false"
	Option      "DontVTSwitch"   "true"
	Option      "AllowMouseOpenFail" "true"
EndSection

Section "Device"
	Identifier  "camoufox-gpu"
	Driver      "%[6]s"
	BusID       "%[7]s"
%[8]s	Option      "AllowEmptyInitialConfiguration" "true"
EndSection

Section "Monitor"
	Identifier  "camoufox-monitor"
	HorizSync   5.0 - 1000.0
	VertRefresh 5.0 - 200.0
EndSection

Section "Screen"
	Identifier  "camoufox-screen"
	Device      "camoufox-gpu"
	Monitor     "camoufox-monitor"
	DefaultDepth %[9]s
	SubSection "Display"
		Depth   %[9]s
		Virtual %[10]s %[11]s
	EndSubSection
EndSection

Section "ServerLayout"
	Identifier  "camoufox-layout"
	Screen      "camoufox-screen"
EndSection
`, g.pciAddress, g.vendor(), g.vendorID, g.deviceID, g.kernelDriver, g.xorgDriver(), g.busID(), offscreen, depth, width, height)
}

// configName is the config's file name in /etc/X11, keyed by PCI address.
func configName(g gpuDevice) string {
	return "camoufox-gpu-" + strings.NewReplacer(":", "_", ".", "_").Replace(g.pciAddress) + ".conf"
}

// setupCommand is the one command that sets this machine up for g.
func setupCommand(g gpuDevice, root bool) string {
	sudo := "sudo "
	if root {
		sudo = ""
	}
	return fmt.Sprintf("camoufox gpu-setup %s | %ssh", g.pciAddress, sudo)
}

// selectedGPU is selectGPU over the GPUs of this host.
func selectedGPU(selector string) (gpuDevice, error) {
	return selectGPU(selector, enumerateGPUs(gpuRoot))
}

// GPUXorgConfig is `camoufox gpu-xorg-config`: the Xorg config WithVirtualGPU
// needs for the GPU selector names (or CAMOUFOX_GPU, or the host's only GPU).
func GPUXorgConfig(selector string) (string, error) {
	g, err := selectedGPU(selector)
	if err != nil {
		return "", err
	}
	return xorgConfig(g, gpuScreen), nil
}

// GPUSetupScript is `camoufox gpu-setup`: a root script that sets this machine
// up for WithVirtualGPU on the GPU selector names.
func GPUSetupScript(selector string) (string, error) {
	g, err := selectedGPU(selector)
	if err != nil {
		return "", err
	}
	return setupScript(g, geteuid() == 0), nil
}

// setupScript is a root shell script that sets this machine up for
// headless="virtual-gpu" on g: Xorg and its setuid wrapper, the wrapper's
// settings, and the card's config. Safe to run again.
func setupScript(g gpuDevice, root bool) string {
	var settings, deletes []string
	for _, kv := range xwrapperSettings {
		settings = append(settings, kv[0]+"="+kv[1]+`\n`)
		deletes = append(deletes, "-e '/^[[:space:]]*"+kv[0]+"[[:space:]]*=/d'")
	}
	nvidia := ""
	if g.xorgDriver() == "nvidia" {
		nvidia = "\nif ! find /usr/lib /usr/lib64 -name nvidia_drv.so 2>/dev/null | grep -q .; then\n" +
			"\techo 'camoufox gpu-setup: no nvidia_drv.so found. Install the NVIDIA driver'\\''s Xorg " +
			"module, matching the kernel driver (on Ubuntu, xserver-xorg-video-nvidia-<version>).' >&2\n" +
			"fi\n"
	}
	config := filepath.Join(systemConfigDir, configName(g))
	return fmt.Sprintf(`#!/bin/sh
# Generated by camoufox gpu-setup for headless="virtual-gpu".
# GPU: %[1]s
# Run once as root: %[2]s
set -e
if [ "$(id -u)" -ne 0 ]; then
	echo 'camoufox gpu-setup: run this as root (pipe it to sudo sh).' >&2
	exit 1
fi

# 1. The Xorg server and its setuid wrapper, Xorg.wrap.
if command -v apt-get >/dev/null 2>&1; then
	dpkg -s xserver-xorg-core xserver-xorg-legacy >/dev/null 2>&1 \
		|| DEBIAN_FRONTEND=noninteractive apt-get install -y xserver-xorg-core xserver-xorg-legacy
elif ! command -v Xorg >/dev/null 2>&1; then
	echo 'camoufox gpu-setup: install the Xorg server and its setuid wrapper (Xorg.wrap), then run this again.' >&2
	exit 1
fi
%[3]s
# 2. Let Xorg.wrap start Xorg as root for any user. A launch from ssh, systemd
#    or a container is not a console login. Any local user can then start a
#    root X server.
touch %[4]s
sed -i %[5]s %[4]s
printf '%[6]s' >> %[4]s

# 3. The card's config, bound by PCI address.
cat > %[7]s <<'CAMOUFOX_XORG_CONF'
%[8]sCAMOUFOX_XORG_CONF

echo 'headless="virtual-gpu" is set up for %[9]s.'
`, g, setupCommand(g, root), nvidia, xwrapperConfig, strings.Join(deletes, " "), strings.Join(settings, ""),
		config, xorgConfig(g, gpuScreen), g.pciAddress)
}

// setupProblems is what keeps Xorg.wrap from starting Xorg for this user, if
// anything. A variable so that the vectors can name problems, as they patch pythonlib's.
var setupProblems = func() []string {
	var problems []string
	if !slices.ContainsFunc(xorgWrappers, func(p string) bool { _, err := os.Stat(p); return err == nil }) {
		problems = append(problems, "no setuid Xorg.wrap ("+strings.Join(xorgWrappers, " or ")+")")
	}
	have := map[string]string{}
	for _, line := range strings.Split(readTrimmed(xwrapperConfig), "\n") {
		k, v, _ := strings.Cut(line, "=")
		have[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	for _, kv := range xwrapperSettings {
		got := have[kv[0]]
		if got == "" {
			got = "unset"
		}
		if got != kv[1] {
			problems = append(problems, fmt.Sprintf("%s has %s=%s, needs %s=%s", xwrapperConfig, kv[0], got, kv[0], kv[1]))
		}
	}
	return problems
}
