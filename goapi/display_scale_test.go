package camoufox

import (
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #552: utils.py renders at the claimed devicePixelRatio (#933), so (resolution)
// and the CSS geometry agree with it, keeping a caller's pref. The value is a
// string, as Python's f"{ratio:g}": camoufox.cfg applies no fractional number.
func TestDisplayScaleFollowsTheClaimedRatio(t *testing.T) {
	ratio := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		name   string
		ratio  *float64
		caller any
		want   any
	}{
		{"2.5", ratio(2.5), nil, "2.5"},
		{"1", ratio(1), nil, "1"},
		{"a zoomed ratio", ratio(1.0909090909090908), nil, "1.09091"},
		{"no ratio", nil, nil, nil},
		{"a caller's pref", ratio(2.5), "1.0", "1.0"},
	} {
		lc := &launchConfig{firefoxUserPrefs: map[string]any{}}
		if c.caller != nil {
			lc.firefoxUserPrefs["layout.css.devPixelsPerPx"] = c.caller
		}
		prefs := launchPrefs(lc, &config.Config{WindowDevicePixelRatio: c.ratio})
		if got := prefs["layout.css.devPixelsPerPx"]; got != c.want {
			t.Errorf("%s: layout.css.devPixelsPerPx %#v, want %#v", c.name, got, c.want)
		}
	}
}
