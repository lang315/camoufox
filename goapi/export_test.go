package camoufox

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

func init() {
	defaultOS = os.Getenv("CAMOUFOX_TEST_OS")
	// A headful launch measures the host's monitor; a test that leaves that to the
	// machine it runs on draws a different identity on every machine.
	hostDisplay = func() *Display { return nil }
	// The quota pref names the disk a profile lives on: the one the goldens record, so a
	// test draws the same plan on every machine.
	stockProfileDiskKB = func() int32 { return 250_000_000 }
	// A launch with geoip and no proxy asks public hosts for this host's IPv6
	// address; a test must say what it finds, never ask them.
	hostIPv6Location = func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) {
		panic("a test made a real IPv6 lookup: replace it with SetHostIPv6Location")
	}
	// The goapi gate sets a directory to keep every launched browser's output in, and
	// the time each Launch, NewContext and NewPage took, for a stall that has no other trace (#454).
	if captureDir = os.Getenv("CAMOUFOX_TEST_BROWSER_LOGS"); captureDir != "" {
		trace = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "[goapi-trace] "+format+"\n", args...) }
	}
}

// PlannedConfig is the config a Launch with opts would hand the browser, planned
// for a macOS host with no GPU to probe, whatever the machine: a Linux host's
// plan needs a build with fontconfig files.
func PlannedConfig(opts ...Option) (*config.Config, error) {
	plan, err := plannedFor("macos", opts...)
	if err != nil {
		return nil, err
	}
	return plan.cfg, nil
}

func plannedFor(hostOS string, opts ...Option) (*launchPlan, error) {
	defer SetHostGPU("", "")()
	return planLaunch(context.Background(), newLaunchConfig(opts...), hostOS, io.Discard)
}

// CopyProperties gives a fake build the properties.json a launch checks the config against.
var CopyProperties = copyProperties

// SetDefaultOS pins the identity OS for Launch calls that pass no WithOS and returns the undo.
func SetDefaultOS(name string) func() {
	old := defaultOS
	defaultOS = name
	return func() { defaultOS = old }
}

// SetGeoLookup replaces the public-IP lookup WithGeoIP makes and returns the undo.
func SetGeoLookup(fn func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error)) func() {
	old := geoLookup
	geoLookup = fn
	return func() { geoLookup = old }
}

// SetLocate replaces the database lookup of a given IP and returns the undo.
func SetLocate(fn func(context.Context, string, string, io.Writer) (*proxy.GeoInfo, error)) func() {
	old := locate
	locate = fn
	return func() { locate = old }
}

// SetProxyExitGeo replaces the lookup of where a context's proxy exits and returns the undo.
func SetProxyExitGeo(fn func(context.Context, *proxy.Proxy, time.Duration) (*proxy.GeoInfo, error)) func() {
	old := proxyExitGeo
	proxyExitGeo = fn
	return func() { proxyExitGeo = old }
}

// SetHostIPv6Location replaces the lookup of where this host's public IPv6
// address is and returns the undo.
func SetHostIPv6Location(fn func(context.Context, string, time.Duration) (*proxy.GeoInfo, error)) func() {
	old := hostIPv6Location
	hostIPv6Location = fn
	return func() { hostIPv6Location = old }
}

// SetStockProfileDiskKB replaces the probe of the disk a stock profile lives on and returns the undo.
func SetStockProfileDiskKB(fn func() int32) func() {
	old := stockProfileDiskKB
	stockProfileDiskKB = fn
	return func() { stockProfileDiskKB = old }
}

// SetHostCPUCount replaces the host's core count and returns the undo.
func SetHostCPUCount(fn func() int) func() {
	old := hostCPUCount
	hostCPUCount = fn
	return func() { hostCPUCount = old }
}

// PageTargetCount is the number of page targets the browser has attached to b.
func PageTargetCount(b *Browser) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pages)
}

// SetHostGPU replaces the host GPU probe with a fixed vendor and renderer, or no
// WebGL when both are empty, and returns the undo.
func SetHostGPU(vendor, renderer string) func() {
	old := hostGPU
	hostGPU = func(context.Context, *launchConfig) (*gpu, error) {
		if vendor == "" && renderer == "" {
			return nil, nil
		}
		return &gpu{vendor, renderer}, nil
	}
	return func() { hostGPU = old }
}

// setCanvasSeed replaces the uncovered canvas's seed draw and returns the undo.
func setCanvasSeed(fn func() uint32) func() {
	old := canvasSeed
	canvasSeed = func(*rand.Rand) uint32 { return fn() }
	return func() { canvasSeed = old }
}

// ProbeHostGPU runs the host GPU probe for exe, as Launch does.
func ProbeHostGPU(ctx context.Context, exe string, headless bool) (*[2]string, error) {
	g, err := probeHostGPU(ctx, &launchConfig{executablePath: exe, headless: headless})
	if g == nil {
		return nil, err
	}
	pair := [2]string(*g)
	return &pair, err
}

// SetHostDisplay replaces the host display probe, which no test may leave to the
// machine it runs on, and returns the undo. A nil fn is a host that cannot be probed.
func SetHostDisplay(fn func() *Display) func() {
	old := hostDisplay
	hostDisplay = fn
	return func() { hostDisplay = old }
}
