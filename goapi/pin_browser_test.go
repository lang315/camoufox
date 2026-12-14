//go:build linux || windows

package camoufox_test

import (
	"context"
	"slices"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #659: the browser and every process it starts run on as many cores as
// navigator.hardwareConcurrency reports. Skipped without CAMOUFOX_BIN; CI runs
// it.
func TestRuntimeThePinnedBrowserRunsOnTheCoresItReports(t *testing.T) {
	exe := browserBinary(t)
	for name, opt := range map[string]camoufox.Option{
		"WithPinCPUCores": camoufox.WithPinCPUCores(true),
		// Below the table's floor, so narrower than a runner of any size.
		"a count below the host's": camoufox.WithConfig(&config.Config{NavigatorHardwareConcurrency: config.Uint32(2)}),
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithHeadless(true), opt)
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
			if len(cores) != reported {
				t.Errorf("the browser runs on cores %v and reports %d", cores, reported)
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
