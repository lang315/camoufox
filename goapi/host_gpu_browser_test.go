package camoufox_test

import (
	"context"
	"os"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #581: an identity on the host's OS with no GPU named claims the GPU the
// browser reports on this machine, as plan_rendering does, and the page reports
// that pair. A host whose GPU fpgen never recorded cannot take the branch, so
// the test fails there rather than pass having checked nothing, Windows' software
// renderer in an unrecorded spelling apart (basicRenderDriverSkipReason).
func TestAnIdentityOnTheHostsOSClaimsTheHostsGPU(t *testing.T) {
	exe := browserBinary(t)
	headless := os.Getenv("CAMOUFOX_HEADLESS") == "1"
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	hostOS := config.HostOS()
	host, err := camoufox.ProbeHostGPU(ctx, exe, headless)
	if err != nil {
		t.Fatal(err)
	}
	if reason := basicRenderDriverSkipReason(hostOS, host); reason != "" {
		t.Skip(reason)
	}
	if host == nil {
		t.Fatalf("the browser reports no WebGL on this %s host, so the host branch cannot claim a GPU", hostOS)
	}
	if !fingerprint.RecordedGPU(hostOS, host[0], host[1]) {
		t.Fatalf("this host's GPU %q is not one fpgen recorded on %s, so the host branch cannot claim it", host, hostOS)
	}

	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithOS(hostOS), camoufox.WithHeadless(headless))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	p, err := b.DefaultContext().NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Evaluate(ctx, `(() => {
		const gl = document.createElement('canvas').getContext('webgl');
		const info = gl && gl.getExtension('WEBGL_debug_renderer_info');
		return info && [gl.getParameter(info.UNMASKED_VENDOR_WEBGL), gl.getParameter(info.UNMASKED_RENDERER_WEBGL)];
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	pair, _ := got.([]any)
	if len(pair) != 2 || pair[0] != host[0] || pair[1] != host[1] {
		t.Fatalf("the page reports the GPU %v, want the host's %q", got, host)
	}
	t.Logf("the %s identity claims the host's GPU %q", hostOS, host)
}
