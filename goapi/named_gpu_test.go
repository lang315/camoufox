package camoufox

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #794: an identity on the host's OS that names the host's own GPU renders its
// canvas as that GPU, so it claims it uncovered; any other name is covered.
func TestNamingTheHostsGPUClaimsItWithoutThePlaceholder(t *testing.T) {
	exe := plannedBuild(t)
	host := gpu{"Apple", "Apple M1, or similar"}
	other := gpu{"ATI Technologies Inc.", "Radeon R9 200 Series, or similar"}
	named := func(g gpu) Option { return WithConfig(&config.Config{WebGLVendor: g[0], WebGLRenderer: g[1]}) }
	pinned := func(g gpu) Option { return WithWebGLConfig(g[0], g[1]) }
	probeErr := errors.New("probe failed")

	for _, c := range []struct {
		name    string
		opts    []Option
		probe   *gpu
		err     error
		covered bool
		warns   string
	}{
		{name: "WithWebGLConfig", opts: []Option{pinned(host)}, probe: &host},
		{name: "config", opts: []Option{named(host)}, probe: &host},
		{name: "another GPU", opts: []Option{pinned(other)}, probe: &host, covered: true},
		{name: "no WebGL on the host", opts: []Option{pinned(host)}, covered: true},
		{name: "a failed probe", opts: []Option{pinned(host)}, err: probeErr, covered: true, warns: probeErr.Error()},
		{name: "two different names", opts: []Option{pinned(other), named(host)}, probe: &host, covered: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			old := hostGPU
			t.Cleanup(func() { hostGPU = old })
			hostGPU = func(context.Context, *launchConfig) (*gpu, error) { return c.probe, c.err }
			lc := &launchConfig{geoIPTimeout: time.Second}
			for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithOS("macos"),
				WithRand(rand.New(rand.NewPCG(1, 2)))}, c.opts...) {
				o(lc)
			}
			var warned bytes.Buffer
			p, err := planLaunch(context.Background(), lc, "macos", &warned)
			if err != nil {
				t.Fatal(err)
			}
			if lc.canvasCovered != c.covered {
				t.Fatalf("canvas covered = %v, want %v", lc.canvasCovered, c.covered)
			}
			if !c.covered && (p.contextHost == nil || p.contextHost.gpu == nil || *p.contextHost.gpu != host) {
				t.Errorf("contexts claim %+v, want the host's GPU", p.contextHost)
			}
			if !strings.Contains(warned.String(), c.warns) {
				t.Errorf("warnings %q, want %q", warned.String(), c.warns)
			}
		})
	}
}
