package fingerprint

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

// territory-locales.json is generated from pythonlib's own from_region by
// python/scripts/goapi-territory-locales.py, and checked against it in CI.
//
//go:embed data/territory-locales.json
var rawTerritoryLocales []byte

type territoryLocale struct {
	Language string  `json:"language"`
	Script   string  `json:"script"`
	Region   string  `json:"region"`
	Weight   float64 `json:"weight"`
}

var territoryLocales = sync.OnceValues(func() (map[string][]territoryLocale, error) {
	var table map[string][]territoryLocale
	if err := json.Unmarshal(rawTerritoryLocales, &table); err != nil {
		return nil, fmt.Errorf("fingerprint: territory-locales.json: %w", err)
	}
	return table, nil
})

// TerritoryLocale draws the locale of someone in country (an ISO 3166 code),
// as pythonlib's locales.SELECTOR.from_region does for geoip: a language
// weighted by its share of the territory's population, then normalized
// against the IANA registry. r is a uniform draw in [0, 1). A country
// from_region cannot draw for is an error.
func TerritoryLocale(country string, r float64) (language, script, region string, err error) {
	table, err := territoryLocales()
	if err != nil {
		return "", "", "", err
	}
	entries := table[country]
	if len(entries) == 0 {
		return "", "", "", errs.Tag(errs.UnknownTerritory, fmt.Errorf("fingerprint: no locale data for country %q", country))
	}
	// numpy.random.choice: the cumulative weights scaled to end at 1, and the
	// first entry whose bound exceeds r.
	cdf := make([]float64, len(entries))
	sum := 0.0
	for i, e := range entries {
		sum += e.Weight
		cdf[i] = sum
	}
	i := sort.Search(len(cdf), func(i int) bool { return cdf[i]/sum > r })
	e := entries[i]
	return e.Language, e.Script, e.Region, nil
}
