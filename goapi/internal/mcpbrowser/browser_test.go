package mcpbrowser

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/mcp"
	"github.com/lang315/camoufox/goapi/internal/scratchcache"
	"github.com/lang315/camoufox/goapi/internal/testbrowser"
	hostconfig "github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// TestMain points the launcher cache at a scratch directory.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "camoufox-mcp-cache")
	if err != nil {
		panic(err)
	}
	if _, err := scratchcache.Point(root, func(k, v string) { os.Setenv(k, v) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}

// identityProbe is a JavaScript expression for what a page reads of the machine:
// the navigator, the screen, the window, the GPU and which fonts exist.
func identityProbe(t *testing.T) string {
	t.Helper()
	var names []string
	for _, osName := range []string{"windows", "macos", "linux"} {
		for seed := uint64(1); seed <= 3; seed++ {
			fonts, err := fingerprint.RandomFontSubset(osName, false, seed)
			if err != nil {
				t.Fatal(err)
			}
			names = fingerprint.AppendMissing(names, fonts)
		}
	}
	slices.Sort(names)
	list, err := json.Marshal(names)
	if err != nil {
		t.Fatal(err)
	}
	return `(() => {
		const c = document.createElement('canvas').getContext('2d');
		const width = f => { c.font = '72px ' + f; return c.measureText('mmmmmmmmmmlli').width; };
		const base = width('monospace');
		const gl = document.createElement('canvas').getContext('webgl');
		const info = gl && gl.getExtension('WEBGL_debug_renderer_info');
		return JSON.stringify([navigator.userAgent, navigator.platform, navigator.hardwareConcurrency, navigator.languages,
			screen.width, screen.height, devicePixelRatio, outerWidth, outerHeight, screenX, screenY,
			info && gl.getParameter(info.UNMASKED_RENDERER_WEBGL),
			` + string(list) + `.map(n => width('"' + n + '", monospace') !== base ? 1 : 0).join('')]);
	})()`
}

// canvasProbe hashes the pixels, not toDataURL's text: stock Firefox gives every
// session's PNG exports their own deBG chunk (ci/tribal-rules.yml).
const canvasProbe = `(() => {
	const canvas = document.createElement('canvas');
	const c = canvas.getContext('2d');
	const fill = c.createLinearGradient(0, 0, 300, 150);
	fill.addColorStop(0, '#f60'); fill.addColorStop(1, '#069');
	c.fillStyle = fill; c.fillRect(0, 0, 300, 150);
	c.font = '20px serif'; c.fillStyle = '#000'; c.fillText('camoufox', 10, 50);
	const data = c.getImageData(0, 0, 300, 150).data;
	let hash = 0;
	for (let i = 0; i < data.length; i++) hash = (hash * 31 + data[i]) | 0;
	return String(hash);
})()`

type visit struct {
	identity, canvas string
	covered          bool
	cookies          []mcp.Cookie
}

// run is one server's life: it reads the identity and the cookies the browser
// arrived with, then visits the page that sets one.
func run(t *testing.T, config Config, url, probe string) visit {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(b.Start(ctx))
	var v visit
	v.cookies, err = b.Cookies(ctx)
	must(err)
	_, err = b.Navigate(ctx, "", url)
	must(err)
	read := func(expression string) string {
		t.Helper()
		got, err := b.Evaluate(ctx, "", expression)
		must(err)
		return str(got)
	}
	v.identity, v.canvas = read(probe), read(canvasProbe)
	v.covered = b.browser.CanvasCovered()
	return v
}

func TestIdentityAndCookiesFollowTheProfile(t *testing.T) {
	bin := testbrowser.Binary(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "kept=1; Max-Age=3600; Path=/")
		fmt.Fprint(w, "<title>cookie</title>")
	}))
	defer srv.Close()
	probe := identityProbe(t)
	// The gate pins an OS (CAMOUFOX_TEST_OS, #345).
	config := Config{ExecutablePath: bin, OS: os.Getenv("CAMOUFOX_TEST_OS")}
	// Firefox answers a legacy family name ("Segoe UI Light") only once its font
	// loader has run, so two launches can differ by timing. A delay of 0 reads
	// the names at startup (docs/bug-fixes.md, the #513 entry).
	config.prefs = map[string]any{"gfx.font_loader.delay": 0}
	hasCookie := func(v visit) bool {
		return slices.ContainsFunc(v.cookies, func(c mcp.Cookie) bool { return c.Name == "kept" })
	}

	t.Run("with a profile", func(t *testing.T) {
		kept := config
		kept.Profile = t.TempDir()
		// The canvas of the host's OS is seeded, another OS's is covered: a
		// random draw would compare it on some runs only.
		kept.OS = cmp.Or(kept.OS, hostconfig.HostOS())
		first, second := run(t, kept, srv.URL, probe), run(t, kept, srv.URL, probe)
		if !strings.Contains(first.identity, "Firefox/") {
			t.Fatalf("probe read %q", first.identity)
		}
		if second.identity != first.identity {
			t.Errorf("another identity:\n%s\n%s", first.identity, second.identity)
		}
		// A covered canvas is random on every launch, of any identity. The
		// Linux runner's software GPU never covers it.
		if first.covered && runtime.GOOS == "linux" {
			t.Fatal("the canvas of a Linux identity on Linux is covered")
		}
		if !first.covered {
			if second.canvas != first.canvas {
				t.Error("the canvas moved")
			}
			// The control: the reading does follow the profile's seed.
			other := kept
			other.Profile = t.TempDir()
			if third := run(t, other, srv.URL, probe); third.canvas == first.canvas {
				t.Error("another profile reads the same canvas")
			}
		}
		if hasCookie(first) || !hasCookie(second) {
			t.Errorf("cookies: first %+v, second %+v", first.cookies, second.cookies)
		}
	})
	t.Run("without one", func(t *testing.T) {
		// Two draws can agree on everything the probe reads: each takes one
		// whole recorded font list (#790). The canvas seed is each launch's own,
		// and a covered canvas, random on every launch, shows nothing about it.
		thrown := config
		thrown.OS = cmp.Or(thrown.OS, hostconfig.HostOS())
		first, second := run(t, thrown, srv.URL, probe), run(t, thrown, srv.URL, probe)
		if !first.covered && second.canvas == first.canvas {
			t.Errorf("one canvas seed twice: %s", first.identity)
		}
		if hasCookie(second) {
			t.Error("the cookie outlived a throwaway profile")
		}
	})
}
