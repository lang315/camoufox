package camoufox

import (
	"slices"
	"testing"
)

// The browser draws a headless page on CAMOU_HEADLESS_RENDER_NODE, so a probe
// without it read llvmpipe and the identity claimed the wrong GPU (#788).
func TestProbeKeepsTheRenderNodeACallerNames(t *testing.T) {
	node := "CAMOU_HEADLESS_RENDER_NODE=/dev/dri/renderD128"
	got := probeEnv(&launchConfig{env: []string{"CAMOU_CONFIG_1={}", node, "FONTCONFIG_FILE=/x"}})
	if !slices.Equal(got, []string{node}) {
		t.Fatalf("probe environment = %q, want only %q", got, node)
	}
}
