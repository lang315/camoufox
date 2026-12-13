package camoufox_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// A fractional devicePixelRatio is pinned (#691): scrollY stays on the device
// pixel grid there, while scrollHeight and innerHeight are rounded. Which
// viewport heights put the bottom between two CSS pixels depends on where the
// window's edges snap, so four consecutive heights are tried.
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
				camoufox.WithConfig(&config.Config{WindowDevicePixelRatio: config.Float64(ratio)}))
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

			for height := 600; height < 604; height++ {
				if err := p.SetViewportSize(ctx, 1000, height); err != nil {
					t.Fatalf("SetViewportSize %d: %v", height, err)
				}
				if err := p.Goto(ctx, srv.URL, camoufox.GotoOptions{WaitUntil: camoufox.WaitUntilLoad}); err != nil {
					t.Fatalf("goto: %v", err)
				}
				if err := p.ScrollTo(ctx, camoufox.ScrollToOptions{}); err != nil {
					t.Fatalf("ScrollTo: %v", err)
				}

				if err := p.ScrollToBottom(ctx, camoufox.ScrollToBottomOptions{
					MaxSteps:  20,
					IdleMs:    50 * time.Millisecond,
					StepDelta: 500,
				}); err != nil {
					t.Fatalf("ScrollToBottom: %v", err)
				}

				raw, err := p.Evaluate(ctx, `[devicePixelRatio, innerHeight, document.documentElement.scrollHeight, scrollY]`)
				if err != nil {
					t.Fatalf("evaluate: %v", err)
				}
				got, _ := raw.([]any)
				if len(got) != 4 || got[0] != ratio {
					t.Fatalf("[devicePixelRatio, innerHeight, scrollHeight, scrollY] = %v, want devicePixelRatio %g", raw, ratio)
				}
				inner, _ := got[1].(float64)
				scrollHeight, _ := got[2].(float64)
				scrollY, _ := got[3].(float64)
				bottom := scrollHeight - inner
				if bottom <= 0 {
					t.Fatalf("the 5000px page is not scrollable: %v", raw)
				}
				if scrollY < bottom {
					t.Errorf("height %d: expected scrollY at the bottom (%v), got %v", height, bottom, scrollY)
				}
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
