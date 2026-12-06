package camoufox_test

import (
	"strings"
	"testing"
)

// A generated Windows identity on a non-Windows CI host must report the
// appVersion its own user agent implies, not the host's (#605). Skipped without
// CAMOUFOX_BIN; CI runs it.
func TestRuntimeAppVersionFollowsUserAgent(t *testing.T) {
	ctx, p, cfg, cleanup := launchForSpoofTest(t)
	defer cleanup()

	if !strings.Contains(cfg.NavigatorUserAgent, "Windows NT") {
		t.Fatalf("pinned identity is not Windows: %q", cfg.NavigatorUserAgent)
	}
	const want = "5.0 (Windows)"
	if got := evalString(t, ctx, p, "navigator.appVersion"); got != want {
		t.Errorf("navigator.appVersion = %q, want %q (UA %q)", got, want, cfg.NavigatorUserAgent)
	}
}
