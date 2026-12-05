package camoufox_test

import (
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
)

func drawnPlatform(t *testing.T, opts ...camoufox.Option) string {
	t.Helper()
	return drawnConfig(t, fakeBuild(t, "159.0"), opts...).NavigatorPlatform
}

func TestDefaultOSPinsTheIdentity(t *testing.T) {
	t.Cleanup(camoufox.SetDefaultOS("windows"))
	for i := 0; i < 20; i++ {
		if got := drawnPlatform(t); got != "Win32" {
			t.Fatalf("default OS windows drew navigator.platform %q on draw %d", got, i)
		}
	}
	if got := drawnPlatform(t, camoufox.WithOS("macos")); got != "MacIntel" {
		t.Fatalf("WithOS(macos) under default OS windows drew %q; the option must win", got)
	}
}
