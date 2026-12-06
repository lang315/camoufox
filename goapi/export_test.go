package camoufox

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

func init() {
	defaultOS = os.Getenv("CAMOUFOX_TEST_OS")
	// A launch with geoip and no proxy asks public hosts for this host's IPv6
	// address; a test must say what it finds, never ask them.
	hostIPv6Location = func(context.Context, time.Duration) (*proxy.GeoInfo, error) {
		panic("a test made a real IPv6 lookup: replace it with SetHostIPv6Location")
	}
	// The goapi gate sets a directory to keep every launched browser's output in, and
	// the time each Launch, NewContext and NewPage took, for a stall that has no other trace (#454).
	if captureDir = os.Getenv("CAMOUFOX_TEST_BROWSER_LOGS"); captureDir != "" {
		trace = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "[goapi-trace] "+format+"\n", args...) }
	}
}

// SetDefaultOS pins the identity OS for Launch calls that pass no WithOS and returns the undo.
func SetDefaultOS(name string) func() {
	old := defaultOS
	defaultOS = name
	return func() { defaultOS = old }
}

// SetGeoLookup replaces the public-IP lookup WithGeoIP makes and returns the undo.
func SetGeoLookup(fn func(context.Context, *proxy.Proxy, time.Duration) (*proxy.GeoInfo, error)) func() {
	old := geoLookup
	geoLookup = fn
	return func() { geoLookup = old }
}

// SetHostIPv6Location replaces the lookup of where this host's public IPv6
// address is and returns the undo.
func SetHostIPv6Location(fn func(context.Context, time.Duration) (*proxy.GeoInfo, error)) func() {
	old := hostIPv6Location
	hostIPv6Location = fn
	return func() { hostIPv6Location = old }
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
