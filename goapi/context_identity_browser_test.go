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

	// The launch names an x86 OS: a drawn Apple Silicon Mac computes as ARM and refuses a Windows context.
	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithHeadless(headless), camoufox.WithCanvasPlaceholder(true),
		camoufox.WithOS("windows"))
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
