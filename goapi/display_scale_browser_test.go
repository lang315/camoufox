package camoufox_test

import (
	"context"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #552, end to end: a claimed devicePixelRatio is the scale the page renders at,
// so matchMedia('(resolution)') agrees with the getter. The config key alone moves
// only the getter (fingerprints.py's resample_screen_for_dpr1 note): headless
// renders at 1, never 2, so the media query is the half that needs the pref.
func TestClaimedPixelRatioIsTheRenderingScale(t *testing.T) {
	exe := browserBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ratio := 2.0
	b, err := camoufox.Launch(ctx,
		camoufox.WithExecutablePath(exe),
		camoufox.WithHeadless(true),
		camoufox.WithConfig(&config.Config{WindowDevicePixelRatio: &ratio}),
	)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	defer b.Close()
	bc, err := b.NewContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bc.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Evaluate(ctx, "[devicePixelRatio, matchMedia('(resolution: 2dppx)').matches]")
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := got.([]any); !ok || len(r) != 2 || r[0] != 2.0 || r[1] != true {
		t.Errorf("[devicePixelRatio, (resolution: 2dppx)] = %v, want [2 true]", got)
	}
}
