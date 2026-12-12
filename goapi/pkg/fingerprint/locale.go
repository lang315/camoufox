package fingerprint

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

// The tables are generated from pythonlib's own locales.py and the
// language-tags registry by python/scripts/goapi-territory-locales.py, and
// checked against them in CI.
var (
	//go:embed data/territory-locales.json
	rawTerritoryLocales []byte
	//go:embed data/language-locales.json
	rawLanguageLocales []byte
)

// territoryLocale is one locale a table draws, for a territory or a language.
type territoryLocale struct {
	Language string  `json:"language"`
	Script   string  `json:"script"`
	Region   string  `json:"region"`
	Weight   float64 `json:"weight"`
	// Invalid is the tag a draw raises InvalidLocale for, with no locale.
	Invalid string `json:"invalid"`
}

func localeTable(name string, raw []byte) func() (map[string][]territoryLocale, error) {
	return sync.OnceValues(func() (map[string][]territoryLocale, error) {
		var table map[string][]territoryLocale
		if err := json.Unmarshal(raw, &table); err != nil {
			return nil, fmt.Errorf("fingerprint: %s: %w", name, err)
		}
		return table, nil
	})
}

var (
	territoryLocales = localeTable("territory-locales.json", rawTerritoryLocales)
	languageLocales  = localeTable("language-locales.json", rawLanguageLocales)
)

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
	var e territoryLocale
	if len(entries) > 0 {
		e = drawLocale(entries, r)
	}
	if e.Language == "" {
		return "", "", "", errs.Tag(errs.UnknownTerritory, fmt.Errorf("fingerprint: no locale data for country %q", country))
	}
	return e.Language, e.Script, e.Region, nil
}

// drawLocale is numpy.random.choice: the cumulative weights scaled to end at 1,
// and the first entry whose bound exceeds r.
func drawLocale(entries []territoryLocale, r float64) territoryLocale {
	cdf := make([]float64, len(entries))
	sum := 0.0
	for i, e := range entries {
		sum += e.Weight
		cdf[i] = sum
	}
	return entries[sort.Search(len(cdf), func(i int) bool { return cdf[i]/sum > r })]
}

// Locales are the locale:* values pythonlib's handle_locales writes for a
// locale= input. Script and All are empty where it writes none.
type Locales struct {
	Language, Script, Region, All string
	// NoRegion counts the bare languages a region was drawn for, each of which
	// pythonlib warns about (no_region).
	NoRegion int
}

// HandleLocales is pythonlib's locales.handle_locales. A single string is split
// on commas, as Python splits a str; several are taken as a list. The first
// locale is the Intl one, and needs a region: a bare language or territory
// draws the rest, each draw taking a uniform r in [0, 1) from draw. Where
// Python raises a plain ValueError (no share to draw from), the error here is
// an InvalidLocale.
func HandleLocales(locales []string, draw func() float64) (Locales, error) {
	var out Locales
	if len(locales) == 0 {
		return out, nil
	}
	if len(locales) == 1 {
		locales = strings.Split(locales[0], ",")
		for i := range locales {
			locales[i] = pyStrip(locales[i])
		}
	}
	first, err := out.handleLocale(locales[0], false, draw)
	if err != nil {
		return Locales{}, err
	}
	out.Language, out.Script, out.Region = first.Language, first.Script, first.Region
	if len(locales) < 2 {
		return out, nil
	}
	var all []string
	for _, l := range locales {
		e, err := out.handleLocale(l, true, draw)
		if err != nil {
			return Locales{}, err
		}
		s := e.Language
		if e.Region != "" {
			s += "-" + e.Region
		}
		if !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	out.All = strings.Join(all, ", ")
	return out, nil
}

// handleLocale is pythonlib's handle_locale. A territory and a language code
// are told apart by case, as Python's: "CA" is Canada and "ca" Catalan.
func (out *Locales) handleLocale(locale string, ignoreRegion bool, draw func() float64) (territoryLocale, error) {
	if utf8.RuneCountInString(locale) > 3 {
		return normalizeLocale(locale)
	}
	territories, err := territoryLocales()
	if err != nil {
		return territoryLocale{}, err
	}
	if entries := territories[locale]; len(entries) > 0 {
		e := drawLocale(entries, draw())
		if e.Invalid != "" {
			return territoryLocale{}, invalidLocale(e.Invalid)
		}
		return e, nil
	}
	if ignoreRegion {
		if _, _, err := checkTag(locale); err != nil {
			return territoryLocale{}, err
		}
		return territoryLocale{Language: locale}, nil
	}
	languages, err := languageLocales()
	if err != nil {
		return territoryLocale{}, err
	}
	entries := languages[locale]
	if len(entries) == 0 {
		return territoryLocale{}, invalidLocale(locale)
	}
	e := drawLocale(entries, draw())
	if e.Invalid != "" {
		return territoryLocale{}, invalidLocale(e.Invalid)
	}
	out.NoRegion++
	return e, nil
}

func invalidLocale(locale string) error {
	return errs.Tag(errs.InvalidLocale, fmt.Errorf("camoufox: Invalid locale: '%s'. Must be either a region, "+
		"language, language-region, or language-script-region.", locale))
}
