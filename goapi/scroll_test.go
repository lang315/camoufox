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
// pixel grid there, while scrollHeight and innerHeight are rounded. The window's
// inner height is pinned too, four in a row, so that one of them puts the bottom
// between two CSS pixels wherever the window's edges snap.
func TestScrollToBottom(t *testing.T) {
	bin := browserBinary(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body style="height:5000px;margin:0">
<div id="top">top</div>
</body></html>`))
	}))
	defer srv.Close()

	for _, c := range []struct {
		ratio  float64
		height uint32
	}{{1, 600}, {1.25, 600}, {1.25, 601}, {1.25, 602}, {1.25, 603}} {
		t.Run(fmt.Sprintf("devicePixelRatio=%g/innerHeight=%d", c.ratio, c.height), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			b, err := camoufox.Launch(ctx,
				camoufox.WithExecutablePath(bin),
				camoufox.WithHeadless(true),
				camoufox.WithConfig(&config.Config{
					WindowDevicePixelRatio: config.Float64(c.ratio),
					WindowInnerHeight:      config.Uint32(c.height),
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
				MaxSteps:  20,
				IdleMs:    50 * time.Millisecond,
				StepDelta: 500,
			}); err != nil {
				t.Fatalf("ScrollToBottom: %v", err)
			}

			raw, err := p.Evaluate(ctx, `[devicePixelRatio, innerHeight, document.documentElement.scrollHeight, scrollY,
				(scrollTo({top: document.documentElement.scrollHeight, behavior: 'instant'}), scrollY)]`)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			t.Logf("[devicePixelRatio, innerHeight, scrollHeight, scrollY, scrollTo's scrollY] = %v", raw)
			got, _ := raw.([]any)
			if len(got) != 5 || got[0] != c.ratio || got[1] != float64(c.height) {
				t.Fatalf("got %v, want devicePixelRatio %g and innerHeight %d", raw, c.ratio, c.height)
			}
			scrollHeight, _ := got[2].(float64)
			scrollY, _ := got[3].(float64)
			bottom := scrollHeight - float64(c.height)
			if bottom <= 0 {
				t.Fatalf("the 5000px page is not scrollable: %v", raw)
			}
			if scrollY < bottom {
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
