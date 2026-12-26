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

// #552, end to end: a Windows identity's scrollbars follow its font draw, as on a
// real machine. A Windows 11 list (a marker font) gets overlay scrollbars, no
// layout gutter, as stock Firefox on Windows 11 measures; a Windows 10 list gets
// Windows' classic 17 px ones. The two launches differ only in that font. Without
// the pref the host decides both alike: overlay on a macOS host (measured), classic
// on a Linux one (utils.py's note), so one of the two arms fails on each.
func TestWindowsScrollbarsFollowTheFontDraw(t *testing.T) {
	exe := browserBinary(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<!doctype html><style>body{margin:0;height:3000px}"+
			"#v,#f{position:fixed;top:0;height:1px}#v{width:100vw}#f{left:0;right:0}</style><div id=v></div><div id=f></div>")
	}))
	defer srv.Close()

	for _, c := range []struct {
		windows string
		fonts   []string
		gutter  float64
	}{
		{"10", []string{"Arial", "Segoe UI", "Times New Roman"}, 17},
		{"11", []string{"Arial", "Segoe UI", "Segoe UI Variable", "Times New Roman"}, 0},
	} {
		t.Run("Windows "+c.windows, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			b, err := camoufox.Launch(ctx,
				camoufox.WithExecutablePath(exe),
				camoufox.WithHeadless(true),
				camoufox.WithOS("windows"),
				camoufox.WithConfig(&config.Config{Fonts: c.fonts}),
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
			if err := p.Goto(ctx, srv.URL+"/"); err != nil {
				t.Fatal(err)
			}
			// Device px from two unrounded widths: innerWidth and clientWidth round
			// apart (#832). 100vw counts the scrollbar only while the root's overflow is auto.
			got, err := p.Evaluate(ctx, fmt.Sprintf(`(() => {
				const width = id => document.getElementById(id).getBoundingClientRect().width;
				const gutter = Math.round((width('v') - width('f')) * devicePixelRatio);
				const want = Math.round(%v * devicePixelRatio);
				return {ok: gutter === want, gutter, want, devicePixelRatio, inner: [innerWidth, innerHeight],
					outer: [outerWidth, outerHeight], screen: [screen.width, screen.height]};
			})()`, c.gutter))
			if err != nil {
				t.Fatal(err)
			}
			if m, ok := got.(map[string]any); !ok || m["ok"] != true {
				t.Errorf("scrollbar gutter in device px: %v", got)
			}
		})
	}
}
