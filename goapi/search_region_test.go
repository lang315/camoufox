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
