//go:build linux || windows

package camoufox_test

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #659: the browser and every process it starts run on as many cores as
// navigator.hardwareConcurrency reports. Skipped without CAMOUFOX_BIN; CI runs
// it.
func TestRuntimeThePinnedBrowserRunsOnTheCoresItReports(t *testing.T) {
	exe := browserBinary(t)
	own, err := camoufox.ProcessCores(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if len(own) < 3 {
		t.Fatalf("this test needs 3 cores to pin 2 of them, the host gives %d", len(own))
	}
	// A preset, so that every run draws the same identity.
	preset := camoufox.WithPreset(fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
			Platform:  "Win32", HardwareConcurrency: 4},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080},
	})
	for name, c := range map[string]struct {
		opt    camoufox.Option
		narrow bool
	}{
		// The preset draws the table's floor, which narrows only a host with more cores.
		"WithPinCPUCores": {camoufox.WithPinCPUCores(true), len(own) > 4},
		// Below the table's floor, so narrower than the host, whatever its size.
		"a count below the host's": {camoufox.WithConfig(&config.Config{NavigatorHardwareConcurrency: config.Uint32(2)}), true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithHeadless(true), preset, c.opt)
			if err != nil {
				t.Fatalf("launch: %v", err)
			}
			defer b.Close()
			bc, err := b.NewContext(ctx)
			if err != nil {
				t.Fatalf("new context: %v", err)
			}
			p, err := bc.NewPage(ctx)
			if err != nil {
				t.Fatalf("new page: %v", err)
			}
			reported := int(evalFloat(t, ctx, p, "navigator.hardwareConcurrency"))
			pid := camoufox.BrowserPID(b)
			cores, err := camoufox.ProcessCores(pid)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("host cores %d, browser cores %v, hardwareConcurrency %d", len(own), cores, reported)
			if len(cores) != reported || c.narrow && len(cores) >= len(own) {
				t.Errorf("the browser runs on cores %v of %d and reports %d", cores, len(own), reported)
			}
			children, err := camoufox.Descendants(pid)
			if err != nil {
				t.Fatal(err)
			}
			read := 0
			for _, child := range children {
				got, err := camoufox.ProcessCores(child)
				if err != nil {
					continue // exited since the listing
				}
				read++
				if !slices.Equal(got, cores) {
					t.Errorf("process %d of the browser runs on %v, want %v", child, got, cores)
				}
			}
			if read == 0 {
				t.Fatalf("no child process of the browser was read, of %v", children)
			}
		})
	}
}
