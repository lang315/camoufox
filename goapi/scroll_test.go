package camoufox_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// The bottom is the one window.scrollTo reaches, not scrollHeight - innerHeight
// (#691): both of those are rounded, and at a fractional devicePixelRatio scrollY
// is not. At 1.25 a 603px window puts the bottom at 4396.8 (the rounded sizes
// say 4397). The window is pinned because SetViewportSize can hang there (Refs
// #693).
func TestScrollToBottom(t *testing.T) {
	bin := browserBinary(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body style="height:5000px;margin:0">
<div id="top">top</div>
</body></html>`))
	}))
	defer srv.Close()

	for _, ratio := range []float64{1, 1.25} {
		t.Run(fmt.Sprintf("devicePixelRatio=%g", ratio), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			b, err := camoufox.Launch(ctx,
				camoufox.WithExecutablePath(bin),
				camoufox.WithHeadless(true),
				camoufox.WithConfig(&config.Config{
					WindowDevicePixelRatio: config.Float64(ratio),
					WindowInnerHeight:      config.Uint32(603),
				}))
			if err != nil {
				t.Fatalf("launch: %v", err)
			}
			defer b.Close()

			bc, err := b.NewContext(ctx)
			if err != nil {
				t.Fatalf("context: %v", err)
			}
			p, err := bc.NewPage(ctx)
			if err != nil {
				t.Fatalf("page: %v", err)
			}
			defer p.Close(ctx)

			if err := p.Goto(ctx, srv.URL, camoufox.GotoOptions{WaitUntil: camoufox.WaitUntilLoad}); err != nil {
				t.Fatalf("goto: %v", err)
			}
			if err := p.ScrollToBottom(ctx, camoufox.ScrollToBottomOptions{
				MaxSteps:  2, // mutation: stops early (#236), reverted next
				IdleMs:    50 * time.Millisecond,
				StepDelta: 500,
			}); err != nil {
				t.Fatalf("ScrollToBottom: %v", err)
			}

			raw, err := p.Evaluate(ctx, `[devicePixelRatio, innerHeight, scrollY,
				(scrollTo({top: document.documentElement.scrollHeight, behavior: 'instant'}), scrollY)]`)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			got, _ := raw.([]any)
			if len(got) != 4 || got[0] != ratio || got[1] != 603.0 {
				t.Fatalf("[devicePixelRatio, innerHeight, scrollY, bottom] = %v, want devicePixelRatio %g and innerHeight 603", raw, ratio)
			}
			scrollY, _ := got[2].(float64)
			bottom, _ := got[3].(float64)
			if bottom <= 0 {
				t.Fatalf("the 5000px page is not scrollable: %v", raw)
			}
			// A whole bottom at 1.25 would pass the rounded comparison too.
			if ratio != 1 && bottom == math.Trunc(bottom) {
				t.Fatalf("the bottom %v is on a whole CSS pixel, so this is no fractional case", bottom)
			}
			if scrollY != bottom {
				t.Errorf("expected scrollY at the bottom (%v), got %v", bottom, scrollY)
			}
		})
	}
}

func TestScrollToAndBy(t *testing.T) {
	bin := browserBinary(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body style="height:3000px"></body></html>`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	b, err := camoufox.Launch(ctx,
		camoufox.WithExecutablePath(bin),
		camoufox.WithHeadless(true))
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	defer b.Close()

	bc, err := b.NewContext(ctx)

	if err != nil {

		t.Fatalf("context: %v", err)

	}
	p, err := bc.NewPage(ctx)
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	defer p.Close(ctx)

	if err := p.Goto(ctx, srv.URL, camoufox.GotoOptions{WaitUntil: camoufox.WaitUntilLoad}); err != nil {
		t.Fatalf("goto: %v", err)
	}

	if err := p.ScrollTo(ctx, camoufox.ScrollToOptions{Y: 500}); err != nil {
		t.Fatalf("ScrollTo: %v", err)
	}
	if err := p.ScrollBy(ctx, 0, 200); err != nil {
		t.Fatalf("ScrollBy: %v", err)
	}

	raw, _ := p.Evaluate(ctx, `window.scrollY`)
	scrollY, _ := raw.(float64)
	if scrollY < 600 {
		t.Errorf("expected scrollY >= 600 after ScrollTo(500)+ScrollBy(200), got %v", scrollY)
	}
}
