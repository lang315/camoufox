package fingerprint

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/errs"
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
			l, err := TerritoryLocale(country, seed)
			if err != nil {
				t.Fatal(err)
			}
			drawn[[3]string{l.Language, l.Script, l.Region}] = true
		}
		if !maps.Equal(drawn, listed) {
			t.Errorf("%s: drew %v, lists %v", country, drawn, listed)
		}
	}
}

// A seed is a draw: the same one gives the same locale, and two draws share no generator.
func TestTerritoryLocaleIsAFunctionOfTheSeed(t *testing.T) {
	for seed := uint64(0); seed < 200; seed++ {
		l1, err := TerritoryLocale("CH", seed)
		l2, err2 := TerritoryLocale("CH", seed)
		if err != nil || err2 != nil || l1 != l2 {
			t.Fatalf("seed %d: %v then %v (%v, %v)", seed, l1, l2, err, err2)
		}
	}
}

// Python's from_region fails for these, so goapi must too: ZZ lists no language, an empty
// country is no territory, and AQ, BV (only und), FO (Faroese) and LA (Lao, Hmong, ...) have no
// language Firefox ships a build for (#783). The table is keyed in upper case, as from_region is; its caller
// upper-cases the code.
func TestTerritoryLocaleRefusesWhatFromRegionCannotDraw(t *testing.T) {
	for _, country := range []string{"ZZ", "", "fr"} {
		if _, err := TerritoryLocale(country, 0); err == nil || !strings.Contains(err.Error(), `"`+country+`"`) {
			t.Errorf("%q: got %v, want an error naming it", country, err)
		}
	}
	for _, country := range []string{"AQ", "BV", "FO", "LA"} {
		_, err := TerritoryLocale(country, 0)
		if !errors.Is(err, errs.UnknownTerritory) || !strings.Contains(err.Error(), "No language of "+country+" has a Firefox build") {
			t.Errorf("%q: got %v, want an UnknownTerritory saying no language has a Firefox build", country, err)
		}
	}
}

// #562: the language-tags registry has no region for XK, so from_region gives one of its
// languages with no region. Firefox ships no Albanian-Gheg build (aln, #783), so the draw is
// sq 92 against sr 10 (sr and sr_Latn), as territoryInfo.xml weighs them.
func TestTerritoryLocaleOfKosovoHasNoRegion(t *testing.T) {
	counts := map[string]int{}
	for seed := uint64(0); seed < 4000; seed++ {
		l, err := TerritoryLocale("XK", seed)
		if err != nil || l.Region != "" {
			t.Fatalf("seed %d: %+v, %v", seed, l, err)
		}
		counts[l.Language]++
	}
	if len(counts) != 2 || counts["sq"] < 3520 || counts["sq"] > 3700 {
		t.Errorf("XK drew %v, want sq 90%%, sr 10%%", counts)
	}
}

// #783: a territory draws only languages Firefox ships a build for. Germany loses bar and nds,
// Kenya loses Swahili and its other languages and keeps en.
func TestTerritoryLocaleDrawsOnlyShippedLanguages(t *testing.T) {
	for country, banned := range map[string][]string{"DE": {"bar", "nds"}, "KE": {"sw", "ki", "luy"}} {
		seen := map[string]bool{}
		for seed := uint64(0); seed < 2000; seed++ {
			l, err := TerritoryLocale(country, seed)
			if err != nil {
				t.Fatal(err)
			}
			seen[l.Language] = true
		}
		for _, language := range banned {
			if seen[language] {
				t.Errorf("%s drew %s, which Firefox ships no build for", country, language)
			}
		}
		if !seen["en"] {
			t.Errorf("%s never drew en: %v", country, seen)
		}
	}
}
