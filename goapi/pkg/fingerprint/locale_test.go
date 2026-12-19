package fingerprint

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

// Every locale a territory lists is reachable by some seed, and no other is.
func TestTerritoryLocaleDrawsEachEntry(t *testing.T) {
	var table map[string][]territoryLocale
	if err := json.Unmarshal(rawTerritoryLocales, &table); err != nil {
		t.Fatal(err)
	}
	for _, country := range []string{"CH", "TW"} {
		listed := map[[3]string]bool{}
		for _, e := range table[country] {
			listed[[3]string{e.Language, e.Script, e.Region}] = true
		}
		drawn := map[[3]string]bool{}
		for seed := uint64(0); seed < 50000; seed++ {
			language, script, region, err := TerritoryLocale(country, seed)
			if err != nil {
				t.Fatal(err)
			}
			drawn[[3]string{language, script, region}] = true
		}
		if !maps.Equal(drawn, listed) {
			t.Errorf("%s: drew %v, lists %v", country, drawn, listed)
		}
	}
}

// A seed is a draw: the same one gives the same locale, and two draws share no generator.
func TestTerritoryLocaleIsAFunctionOfTheSeed(t *testing.T) {
	for seed := uint64(0); seed < 200; seed++ {
		l1, s1, r1, err := TerritoryLocale("CH", seed)
		l2, s2, r2, err2 := TerritoryLocale("CH", seed)
		if err != nil || err2 != nil || l1 != l2 || s1 != s2 || r1 != r2 {
			t.Fatalf("seed %d: %s-%s-%s then %s-%s-%s (%v, %v)", seed, l1, s1, r1, l2, s2, r2, err, err2)
		}
	}
}

// Python's from_region fails for these, so goapi must too: ZZ lists no language and an empty
// country is no territory. The table is keyed in upper case, as from_region is; its caller
// upper-cases the code.
func TestTerritoryLocaleRefusesWhatFromRegionCannotDraw(t *testing.T) {
	for _, country := range []string{"ZZ", "", "fr"} {
		if _, _, _, err := TerritoryLocale(country, 0); err == nil || !strings.Contains(err.Error(), `"`+country+`"`) {
			t.Errorf("%q: got %v, want an error naming it", country, err)
		}
	}
}

// #562: the language-tags registry has no region for XK, so from_region gives one of its
// languages with no region, weighted as territoryInfo.xml gives them.
func TestTerritoryLocaleOfKosovoHasNoRegion(t *testing.T) {
	counts := map[string]int{}
	for seed := uint64(0); seed < 4000; seed++ {
		language, _, region, err := TerritoryLocale("XK", seed)
		if err != nil || region != "" {
			t.Fatalf("seed %d: %q, region %q, %v", seed, language, region, err)
		}
		counts[language]++
	}
	if len(counts) != 3 || counts["sq"] <= counts["aln"] || counts["aln"] <= counts["sr"] || counts["sq"] < 2000 || counts["sq"] > 2200 {
		t.Errorf("XK drew %v, want sq 52%%, aln 42%%, sr 6%%", counts)
	}
}
