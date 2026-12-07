package camoufox

import (
	"bytes"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/geoip"
)

// The database's warnings read as pythonlib's, with their placeholders filled.
func TestGeoWarningsFillTheirPlaceholders(t *testing.T) {
	var w bytes.Buffer
	printGeoWarning(&w, geoip.Warning{Kind: geoip.Deprecated, Name: "Old", Default: "New"})
	printGeoWarning(&w, geoip.Warning{Kind: geoip.Frozen, Name: "Src", Days: 41})
	out := w.String()
	for _, want := range []string{
		`camoufox: FutureWarning: The GeoIP source "Old" is deprecated`,
		`"New" is the default`,
		`camoufox: RuntimeWarning: The newest "Src" GeoIP database was built 41 days ago`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
	if strings.ContainsAny(out, "{}") {
		t.Errorf("output %q has an unfilled placeholder", out)
	}
}
