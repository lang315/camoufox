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

// slowStep is how long a step may take before its trace lists the Juggler messages
// around it: a newPage that came back after 20 s is the stall's near miss (#454).
const slowStep = 10 * time.Second

// timed returns a func that reports how long the named step took once the step ends,
// so a Launch, NewContext or NewPage that hits its deadline says which one used the time.
// With a browser, a step that failed or ran past slowStep also lists the last Juggler
// messages, to show what the browser sent, or did not send, while the step waited.
func timed(step string, b *Browser) func(error) {
	if trace == nil {
		return func(error) {}
	}
	start := time.Now()
	return func(err error) {
		took := time.Since(start)
		trace("%s took %s, err: %v", step, took.Round(time.Millisecond), err)
		if b != nil && (err != nil || took > slowStep) {
			trace("last Juggler messages of %s:\n%s", step, b.conn.Recent())
		}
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
