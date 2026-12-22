package testbrowser

import "testing"

func TestLookup(t *testing.T) {
	env := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	for _, c := range []struct {
		name    string
		env     map[string]string
		want    string
		wantErr bool
	}{
		{"binary set", map[string]string{"CAMOUFOX_BIN": "/b", "CI": "true"}, "/b", false},
		{"developer machine skips", map[string]string{}, "", false},
		{"CI without a binary fails", map[string]string{"CI": "true"}, "", true},
		{"CI allows the gap by name", map[string]string{"CI": "true", "CAMOUFOX_TEST_ALLOW_MISSING": "packaged-locales, browser"}, "", false},
		{"CI with another name still fails", map[string]string{"CI": "true", "CAMOUFOX_TEST_ALLOW_MISSING": "packaged-locales"}, "", true},
	} {
		got, err := lookup(env(c.env))
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%s: got (%q, %v), want (%q, err=%v)", c.name, got, err, c.want, c.wantErr)
		}
	}
}
