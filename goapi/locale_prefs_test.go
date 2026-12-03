package camoufox

import "testing"

// #538: the launchers set browser.search.region from locale:region
// (daijro/camoufox#1066); goapi launches the browser itself and must too.
func TestSearchRegionFollowsTheIdentityUnlessTheCallerSetIt(t *testing.T) {
	prefs := map[string]any{}
	setSearchRegion(prefs, "DE")
	if prefs["browser.search.region"] != "DE" {
		t.Fatalf("region DE: browser.search.region = %v", prefs["browser.search.region"])
	}
	prefs = map[string]any{}
	setSearchRegion(prefs, "")
	if _, set := prefs["browser.search.region"]; set {
		t.Fatalf("no region: browser.search.region set to %v", prefs["browser.search.region"])
	}
	prefs = map[string]any{"browser.search.region": "US"}
	setSearchRegion(prefs, "DE")
	if prefs["browser.search.region"] != "US" {
		t.Fatalf("the caller's pref was overwritten: %v", prefs["browser.search.region"])
	}
}

// #550: utils.py always sets intl.locale.requested, so the browser's own
// strings follow the identity's language and never the host's.
func TestRequestedLocaleFollowsTheIdentityUnlessTheCallerSetIt(t *testing.T) {
	for _, c := range []struct {
		lang, script, region, want string
	}{
		{"fr", "", "FR", "fr-FR"},
		{"zh", "Hant", "TW", "zh-Hant-TW"},
		{"de", "", "", "de"},
		{"", "", "", "en-US"},
		{"", "", "DE", "en-US"},
	} {
		prefs := map[string]any{}
		setRequestedLocale(prefs, c.lang, c.script, c.region)
		if prefs["intl.locale.requested"] != c.want {
			t.Fatalf("%q %q %q: intl.locale.requested = %v, want %q", c.lang, c.script, c.region, prefs["intl.locale.requested"], c.want)
		}
	}
	prefs := map[string]any{"intl.locale.requested": "ja"}
	setRequestedLocale(prefs, "fr", "", "FR")
	if prefs["intl.locale.requested"] != "ja" {
		t.Fatalf("the caller's pref was overwritten: %v", prefs["intl.locale.requested"])
	}
}
