//go:build linux || windows

package camoufox

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

const affinityHelper = "CAMOUFOX_TEST_AFFINITY_HELPER"

type affinity struct {
	NumCPU int   // as the runtime read it before any code of the test ran
	Cores  []int // as the process reads it now
}

// TestAffinityHelper is the process TestStartBrowserPinsTheChild starts: it
// writes the cores it runs on to the file the variable names.
func TestAffinityHelper(t *testing.T) {
	out := os.Getenv(affinityHelper)
	if out == "" {
		return
	}
	cores, err := ProcessCores(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(affinity{runtime.NumCPU(), cores})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// #659: the browser runs on the pinned cores from its first instruction, and
// this process keeps its own.
func TestStartBrowserPinsTheChild(t *testing.T) {
	all, err := ProcessCores(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	n := len(all)
	if n < 3 {
		t.Fatalf("this test needs 3 cores to pin 2 of them, the host gives %d", n)
	}
	old := pinStart
	t.Cleanup(func() { pinStart = old })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name         string
		count, start int
		want         []int
	}{
		{"one core", 1, 1, []int{all[1]}},
		{"adjacent, wrapping", 2, n - 1, []int{all[0], all[n-1]}},
		{"unpinned", 0, 1, all},
		{"as many as the host has", n, 1, all},
	} {
		t.Run(c.name, func(t *testing.T) {
			pinStart = func(int) int { return c.start }
			out := filepath.Join(t.TempDir(), "affinity.json")
			cmd := exec.Command(exe, "-test.run=^TestAffinityHelper$")
			cmd.Env = append(os.Environ(), affinityHelper+"="+out)
			cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
			_, _, closePipes, err := setupPipes(cmd)
			if err != nil {
				t.Fatal(err)
			}
			defer closePipes()
			proc, err := startBrowser(cmd, c.count)
			if err != nil {
				t.Fatal(err)
			}
			if err := proc.Wait(); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			var got affinity
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if got.NumCPU != len(c.want) || !slices.Equal(got.Cores, c.want) {
				t.Errorf("the child runs on %d cores %v, want %v", got.NumCPU, got.Cores, c.want)
			}
			threads, err := ThreadCores()
			if err != nil {
				t.Fatal(err)
			}
			for _, cores := range threads {
				if !slices.Equal(cores, all) {
					t.Errorf("a thread of this process was left on %v, want %v", cores, all)
				}
			}
		})
	}
}
