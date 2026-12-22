package mcpbrowser

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/testbrowser"
)

// Temporary: which part of the canvas moves between launches of one profile.
func TestDiagCanvas(t *testing.T) {
	bin := testbrowser.Binary(t)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	probe := `(() => {
		const draw = (gradient, text) => {
			const canvas = document.createElement('canvas');
			const c = canvas.getContext('2d');
			if (gradient) {
				const fill = c.createLinearGradient(0, 0, 300, 150);
				fill.addColorStop(0, '#f60'); fill.addColorStop(1, '#069');
				c.fillStyle = fill; c.fillRect(0, 0, 300, 150);
			}
			if (text) { c.font = '20px serif'; c.fillStyle = '#000'; c.fillText('camoufox', 10, 50); }
			return canvas.toDataURL();
		};
		const all = () => [draw(true, false), draw(false, true), draw(true, true)];
		return all().concat(all()).join(' ');
	})()`
	config := Config{ExecutablePath: bin, OS: os.Getenv("CAMOUFOX_TEST_OS"), Profile: t.TempDir()}
	config.prefs = map[string]any{"gfx.font_loader.delay": 0}
	names := []string{"gradient", "text", "both", "gradient again", "text again", "both again"}
	var first []string
	for i := range 8 {
		v := run(t, config, srv.URL, probe)
		parts := strings.Fields(v.identity)
		if len(parts) != len(names) {
			t.Fatalf("probe read %d values", len(parts))
		}
		t.Logf("launch %d covered=%v", i, v.covered)
		if first == nil {
			first = parts
			for n, p := range parts {
				t.Logf("launch 0 %s %s", names[n], p)
			}
			continue
		}
		for n, p := range parts {
			if p != first[n] {
				t.Errorf("launch %d %s moved: %s", i, names[n], p)
			}
		}
	}
}
