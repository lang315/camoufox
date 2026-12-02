package camoufox

import (
	"fmt"
	"os"
	"time"
)

// trace and captureDir are set by export_test.go when CAMOUFOX_TEST_BROWSER_LOGS
// names a directory, and are nil and empty in every other build (#454).
var (
	trace      func(format string, args ...any)
	captureDir string
)

// timed returns a func that reports how long the named step took once the step ends,
// so a Launch, NewContext or NewPage that hits its deadline says which one used the time.
func timed(step string) func(error) {
	if trace == nil {
		return func(error) {}
	}
	start := time.Now()
	return func(err error) {
		trace("%s took %s, err: %v", step, time.Since(start).Round(time.Millisecond), err)
	}
}

// createBrowserLog opens the file that receives one launched browser's output.
func createBrowserLog() (*os.File, error) {
	f, err := os.CreateTemp(captureDir, "browser-*.log")
	if err != nil {
		return nil, fmt.Errorf("camoufox: create browser log: %w", err)
	}
	trace("browser output: %s", f.Name())
	return f, nil
}

// traceRecent lists the last Juggler messages when a step failed, to show what the browser
// sent, or did not send, while the step waited.
func (b *Browser) traceRecent(step string, err error) {
	if err != nil && trace != nil {
		trace("%s failed (%v); last Juggler messages:\n%s", step, err, b.conn.Recent())
	}
}
