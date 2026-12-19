package fingerprint

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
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

// localeStream is pythonlib's _LOCALE_STREAM (rule geoip-locale-is-seeded-by-the-identity).
const localeStream = 0x10CA1E

// LocaleSeed is the seed of the identity's locale draw: pythonlib's locale_seed
// (tribal rule geoip-locale-is-seeded-by-the-identity).
func LocaleSeed(cfg *config.Config, salt uint64) uint64 {
	return uint64(IdentitySeed(cfg, salt) ^ localeStream)
}

// TerritoryLocale draws the locale of someone in country (an ISO 3166 code),
// as pythonlib's locales.SELECTOR.from_region does for geoip: a language
// weighted by its share of the territory's population, then normalized
// against the IANA registry. The same seed draws the same locale. A country
// from_region cannot draw for is an error.
func TerritoryLocale(country string, seed uint64) (Locale, error) {
	table, err := territoryLocales()
	if err != nil {
		return Locale{}, err
	}
	entries, known := table[country]
	if known && len(entries) == 0 {
		return Locale{}, noShippedLanguage("fingerprint", country)
	}
	var e territoryLocale
	if len(entries) > 0 {
		if e, err = drawLocale(entries, seed); err != nil {
			return Locale{}, err
		}
	}
	if e.Language == "" {
		return Locale{}, errs.Tag(errs.UnknownTerritory, fmt.Errorf("fingerprint: no locale data for country %q", country))
	}
	return Locale{e.Language, e.Script, e.Region}, nil
}

// drawLocale is random.Random(seed).choices(entries, weights)[0], pythonlib's
// StatisticalLocaleSelector._choose: each draw has a generator of its own.
func drawLocale(entries []territoryLocale, seed uint64) (territoryLocale, error) {
	weights := make([]float64, len(entries))
	for i, e := range entries {
		weights[i] = e.Weight
	}
	i, err := pyrandom.New(seed).Choice(weights)
	if err != nil {
		return territoryLocale{}, err
	}
	return entries[i], nil
}

// Locale is a language with the script and region pythonlib's Locale holds, each empty where it
// has none.
type Locale struct{ Language, Script, Region string }

// NavigatorLanguage is the navigator.language pythonlib's Locale.as_config writes for the locale:
// its language when it has no region, empty when it has one (tribal rule
// region-the-registry-lacks-gives-a-region-less-locale).
func (l Locale) NavigatorLanguage() string {
	if l.Region == "" {
		return l.Language
	}
	return ""
}

// Locales are the locale:* values pythonlib's handle_locales writes for a
// locale= input. Script and All are empty where it writes none.
type Locales struct {
	Locale
	All string
	// NoRegion counts the bare languages a region was drawn for, each of which
	// pythonlib warns about (no_region).
	NoRegion int
}

// HandleLocales is pythonlib's locales.handle_locales. A single string is split
// on commas, as Python splits a str; several are taken as a list. The first
// locale is the Intl one, and needs a region: a bare language or territory
// draws the rest, every draw from seed with a generator of its own. Where
// Python raises a plain ValueError (no share to draw from), the error here is
// an InvalidLocale.
func HandleLocales(locales []string, seed uint64) (Locales, error) {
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
	first, err := out.handleLocale(locales[0], false, seed)
	if err != nil {
		return Locales{}, err
	}
	out.Locale = Locale{first.Language, first.Script, first.Region}
	if len(locales) < 2 {
		return out, nil
	}
	var all []string
	for _, l := range locales {
		e, err := out.handleLocale(l, true, seed)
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
func (out *Locales) handleLocale(locale string, ignoreRegion bool, seed uint64) (territoryLocale, error) {
	if utf8.RuneCountInString(locale) > 3 {
		return normalizeLocale(locale)
	}
	territories, err := territoryLocales()
	if err != nil {
		return territoryLocale{}, err
	}
	entries, known := territories[locale]
	if known && len(entries) == 0 {
		return territoryLocale{}, noShippedLanguage("camoufox", locale)
	}
	if len(entries) > 0 {
		e, err := drawLocale(entries, seed)
		if err != nil {
			return territoryLocale{}, err
		}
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
	entries = languages[locale]
	if len(entries) == 0 {
		return territoryLocale{}, invalidLocale(locale)
	}
	e, err := drawLocale(entries, seed)
	if err != nil {
		return territoryLocale{}, err
	}
	if e.Invalid != "" {
		return territoryLocale{}, invalidLocale(e.Invalid)
	}
	out.NoRegion++
	return e, nil
}

// noShippedLanguage is from_region's UnknownTerritory for a territory none of whose
// languages Firefox ships a build for (#783).
func noShippedLanguage(prefix, country string) error {
	return errs.Tag(errs.UnknownTerritory, fmt.Errorf("%s: No language of %s has a Firefox build.", prefix, country))
}

func invalidLocale(locale string) error {
	return errs.Tag(errs.InvalidLocale, fmt.Errorf("camoufox: Invalid locale: '%s'. Must be either a region, "+
		"language, language-region, or language-script-region.", locale))
}
