package fingerprint

import (
	"math/rand/v2"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #610: navigator.hardwareConcurrency is the host's core count snapped down into
// the plausible counts, as fix_hardware_concurrency sets it: a page measures the
// cores it can use, so a drawn count other than the host's is a tell.
func TestTheCoreCountIsTheHostsSnappedDown(t *testing.T) {
	for host, want := range map[int]uint32{16: 16, 26: 24, 64: 32, 3: 4, 1: 4} {
		for seed := range uint64(8) {
			cfg := &config.Config{}
			if err := Generate(cfg, Options{OS: "windows", HostCPUs: host, Rand: rand.New(rand.NewPCG(seed, 610))}); err != nil {
				t.Fatal(err)
			}
			if got := *cfg.NavigatorHardwareConcurrency; got != want {
				t.Fatalf("host %d cores, draw %d: hardwareConcurrency = %d, want %d", host, seed, got, want)
			}
		}
	}
}

func TestACallersNavigatorKeepsItsCoreCount(t *testing.T) {
	// Any navigator. key is the caller driving navigator, as _user_set_navigator reads it.
	cfg := &config.Config{NavigatorDoNotTrack: "1"}
	if err := Generate(cfg, Options{OS: "windows", HostCPUs: 16, Rand: rand.New(rand.NewPCG(1, 610))}); err != nil {
		t.Fatal(err)
	}
	cfg2 := &config.Config{NavigatorDoNotTrack: "1"}
	if err := Generate(cfg2, Options{OS: "windows", Rand: rand.New(rand.NewPCG(1, 610))}); err != nil {
		t.Fatal(err)
	}
	if *cfg.NavigatorHardwareConcurrency != *cfg2.NavigatorHardwareConcurrency {
		t.Fatalf("a caller-set navigator lost the drawn count: %d, drawn %d", *cfg.NavigatorHardwareConcurrency, *cfg2.NavigatorHardwareConcurrency)
	}
}
