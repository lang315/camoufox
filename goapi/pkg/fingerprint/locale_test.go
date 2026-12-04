package fingerprint

import (
	"encoding/json"
	"strings"
	"testing"
)

// The draw is numpy.random.choice's: the first entry whose cumulative weight
// exceeds r. The midpoint of each entry's interval must draw that entry, so
// every locale a territory lists is reachable and none other is.
func TestTerritoryLocaleDrawsEachEntryOverItsShare(t *testing.T) {
	var table map[string][]territoryLocale
	if err := json.Unmarshal(rawTerritoryLocales, &table); err != nil {
		t.Fatal(err)
	}
	for _, country := range []string{"FR", "CH", "IN", "TW", "US"} {
		entries := table[country]
		if len(entries) < 2 {
			t.Fatalf("%s: want several entries, got %d", country, len(entries))
		}
		cum := 0.0
		for _, e := range entries {
			r := cum + e.Weight/2
			cum += e.Weight
			lang, script, region, err := TerritoryLocale(country, r)
			if err != nil {
				t.Fatal(err)
			}
			if lang != e.Language || script != e.Script || region != e.Region {
				t.Errorf("%s r=%v: got %s-%s-%s, want %s-%s-%s", country, r, lang, script, region, e.Language, e.Script, e.Region)
			}
		}
	}
}

func TestTerritoryLocaleEnds(t *testing.T) {
	if lang, script, region, err := TerritoryLocale("FR", 0); err != nil || lang != "fr" || script != "Latn" || region != "FR" {
		t.Errorf("FR r=0: got %s-%s-%s, %v; want fr-Latn-FR", lang, script, region, err)
	}
	if _, _, region, err := TerritoryLocale("FR", 0.9999999999999999); err != nil || region != "FR" {
		t.Errorf("FR r just under 1: got region %q, %v", region, err)
	}
}

// Python's from_region fails for these, so goapi must too: XK's languages do not
// normalize, ZZ lists none, and an empty country is no territory. The table is
// keyed in upper case, as from_region is; its caller upper-cases the code.
func TestTerritoryLocaleRefusesWhatFromRegionCannotDraw(t *testing.T) {
	for _, country := range []string{"XK", "ZZ", "", "fr"} {
		if _, _, _, err := TerritoryLocale(country, 0.5); err == nil || !strings.Contains(err.Error(), `"`+country+`"`) {
			t.Errorf("%q: got %v, want an error naming it", country, err)
		}
	}
}
