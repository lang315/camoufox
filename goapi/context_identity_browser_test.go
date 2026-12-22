package camoufox_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #583: on a browser whose canvas is covered, each context claims the OS it
// asks for. The two OSes have different navigator.platform values, so the
// contexts must differ; the page is read after a navigation, since the
// per-context setters are first called on about:blank.
func TestContextsClaimTheOSTheyAskFor(t *testing.T) {
	exe := browserBinary(t)
	headless := os.Getenv("CAMOUFOX_HEADLESS") == "1"
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<!doctype html><title>context</title>"))
	}))
	defer srv.Close()

	b, err := camoufox.Launch(ctx, camoufox.ContextsTestLaunch(exe, headless)...)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for os, platform := range map[string]string{"windows": "Win32", "macos": "MacIntel"} {
		c, err := b.NewContext(ctx, camoufox.WithContextOS(os))
		if err != nil {
			t.Fatal(err)
		}
		p, err := c.NewPage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Goto(ctx, srv.URL); err != nil {
			t.Fatal(err)
		}
		got, err := p.Evaluate(ctx, `[navigator.platform, navigator.userAgent]`)
		if err != nil {
			t.Fatal(err)
		}
		pair, _ := got.([]any)
		if len(pair) != 2 || pair[0] != platform {
			t.Errorf("a %s context reports %v, want navigator.platform %q", os, got, platform)
		}
	}
}

// A browser launched on its host's OS with the canvas mode left to the
// rendering plan renders its canvas as the host, so a context of another OS
// fails, as Python's context_identity raises, and one of the host's OS does not.
func TestAContextOfAnotherOSFailsOnAHostRenderedBrowser(t *testing.T) {
	exe := browserBinary(t)
	headless := os.Getenv("CAMOUFOX_HEADLESS") == "1"
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	hostOS := config.HostOS()
	// The rendering plan covers the canvas of a host whose GPU fpgen never
	// recorded, and a covered browser refuses no context (#648).
	host, err := camoufox.ProbeHostGPU(ctx, exe, headless)
	if err != nil {
		t.Fatal(err)
	}
	if reason := basicRenderDriverSkipReason(hostOS, host); reason != "" {
		t.Skip(reason)
	}
	if host != nil && !fingerprint.RecordedGPU(hostOS, host[0], host[1]) {
		t.Fatalf("this host's GPU %q is not one fpgen recorded on %s, so the browser covers its canvas and no refusal is due", host, hostOS)
	}

	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithOS(hostOS), camoufox.WithHeadless(headless))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	other := map[string]string{"linux": "windows", "windows": "macos", "macos": "linux"}[hostOS]
	_, err = b.NewContext(ctx, camoufox.WithContextOS(other))
	if err == nil || !strings.Contains(err.Error(), "renders its canvas as this "+hostOS+" machine") {
		t.Fatalf("a %s context on a %s browser rendering as its host: %v, want the refusal", other, hostOS, err)
	}
	if _, err := b.NewContext(ctx, camoufox.WithContextOS(hostOS)); err != nil {
		t.Fatalf("a %s context on the same browser: %v", hostOS, err)
	}
}

// #717: every context of a browser claims the core count its launch reports, to
// the page and to its workers.
func TestContextsClaimTheLaunchsCoreCount(t *testing.T) {
	exe := browserBinary(t)
	headless := os.Getenv("CAMOUFOX_HEADLESS") == "1"
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<!doctype html><title>cores</title><body><script>
new Worker(URL.createObjectURL(new Blob(['postMessage(navigator.hardwareConcurrency)']))).onmessage =
  e => document.body.dataset.cores = navigator.hardwareConcurrency + ' ' + e.data;
</script>`))
	}))
	defer srv.Close()

	// No Mac context has 22: it claims 16 or 20, which a worker reading the launch's config would not.
	count := uint32(22)
	b, err := camoufox.Launch(ctx, append(camoufox.ContextsTestLaunch(exe, headless),
		camoufox.WithConfig(&config.Config{NavigatorHardwareConcurrency: &count}))...)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for range 3 {
		c, err := b.NewContext(ctx, camoufox.WithContextOS("macos"))
		if err != nil {
			t.Fatal(err)
		}
		p, err := c.NewPage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Goto(ctx, srv.URL); err != nil {
			t.Fatal(err)
		}
		got, err := p.Evaluate(ctx, `new Promise(done => {
  const read = () => document.body.dataset.cores ? done(document.body.dataset.cores) : setTimeout(read, 20);
  read();
})`)
		if err != nil {
			t.Fatal(err)
		}
		if got != "16 16" && got != "20 20" {
			t.Errorf("a Mac context of a 22-core launch reports %q to its page and worker, want %q or %q", got, "16 16", "20 20")
		}
	}
}
