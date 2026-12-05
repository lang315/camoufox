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

// PageTargetCount is the number of page targets the browser has attached to b.
func PageTargetCount(b *Browser) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pages)
}
