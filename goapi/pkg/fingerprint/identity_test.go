package fingerprint

import (
	"encoding/json"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// The expected values are pythonlib's, printed by:
//
//	d = {'b': 1, 'a': [1.5, 'é <&>\n\x01"\\', True, None], 'c': {'z': 2.0, 'y': 1e-05, 'x': 1e22}, 'é': 0}
//	identity_salt(d)
//	cfg = {'navigator.userAgent': 'Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0',
//	       'navigator.platform': 'Linux x86_64', 'screen.width': 1920, 'screen.height': 1080,
//	       'navigator.hardwareConcurrency': 16}
//	identity_seed(cfg, 1234567890123456789), identity_seed({}, 0)
func TestIdentitySaltMatchesPython(t *testing.T) {
	pinned := map[string]any{
		"b": 1,
		"a": []any{1.5, "é <&>\n\x01\"\\", true, nil},
		// A json.Number keeps Python's float spelling; a float64 2 would be the int 2.
		"c": map[string]any{"z": json.Number("2.0"), "y": 1e-05, "x": 1e22},
		"é": 0,
	}
	got, err := IdentitySalt(pinned)
	if err != nil {
		t.Fatal(err)
	}
	if want := uint64(727562315799167907); got != want {
		t.Fatalf("IdentitySalt = %d, want %d", got, want)
	}
}

func TestIdentitySeedMatchesPython(t *testing.T) {
	cfg := &config.Config{
		NavigatorUserAgent:           "Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0",
		NavigatorPlatform:            "Linux x86_64",
		ScreenWidth:                  config.Uint32(1920),
		ScreenHeight:                 config.Uint32(1080),
		NavigatorHardwareConcurrency: config.Uint32(16),
	}
	if got, want := IdentitySeed(cfg, 1234567890123456789), uint32(3106914158); got != want {
		t.Errorf("IdentitySeed = %d, want %d", got, want)
	}
	if got, want := IdentitySeed(&config.Config{}, 0), uint32(676456849); got != want {
		t.Errorf("IdentitySeed of an empty config = %d, want %d", got, want)
	}
}
