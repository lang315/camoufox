package fingerprint

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The language-tags registry pythonlib validates a locale with, as
// python/scripts/goapi-territory-locales.py writes it.
//
//go:embed data/language-tags.json
var rawLanguageTags []byte

type tagRecord struct {
	Deprecated    bool   `json:"deprecated"`
	Grandfathered bool   `json:"grandfathered"` // of a whole tag
	Script        string `json:"script"`        // a language's Suppress-Script
}

// languageTags is the registry by subtag type, with "tag" for the grandfathered
// and redundant whole tags.
var languageTags = sync.OnceValues(func() (map[string]map[string]tagRecord, error) {
	var table map[string]map[string]tagRecord
	if err := json.Unmarshal(rawLanguageTags, &table); err != nil {
		return nil, fmt.Errorf("fingerprint: language-tags.json: %w", err)
	}
	return table, nil
})

// normalizeLocale is pythonlib's normalize_locale: a valid tag with a region,
// as its language, the language's Suppress-Script and the region.
func normalizeLocale(locale string) (territoryLocale, error) {
	language, region, err := checkTag(locale)
	if err != nil {
		return territoryLocale{}, err
	}
	if region == "" {
		return territoryLocale{}, invalidLocale(locale)
	}
	table, err := languageTags()
	if err != nil {
		return territoryLocale{}, err
	}
	return territoryLocale{
		Language: language,
		Script:   table["language"][language].Script,
		Region:   strings.ToUpper(region),
	}, nil
}

// pyStrip is Python's str.strip(), which also takes the separators U+001C to
// U+001F that unicode.IsSpace leaves.
func pyStrip(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f })
}

// checkTag is language_tags' Tag(tag).valid, and the first language and region
// subtags Tag.subtags reads, lowercased and empty where there is none.
func checkTag(locale string) (language, region string, err error) {
	table, err := languageTags()
	if err != nil {
		return "", "", err
	}
	// str.lower() keeps the dot of a Turkish İ, so no subtag matches it.
	tag := strings.ToLower(strings.ReplaceAll(pyStrip(locale), "İ", "i̇"))
	codes := strings.Split(tag, "-")
	has := func(kind, code string) bool {
		_, ok := table[kind][code]
		return ok
	}

	type subtag struct {
		priority int
		kind     string
		code     string
	}
	const langP, extlangP, scriptP, regionP, variantP = 4, 5, 6, 7, 8
	var subtags []subtag
	add := func(priority int, kind, code string) bool {
		if !has(kind, code) {
			return false
		}
		subtags = append(subtags, subtag{priority, kind, code})
		return true
	}
	for i, code := range codes {
		n := utf8.RuneCountInString(code)
		if n == 1 {
			break // singletons and what follows are not read
		}
		if i == 0 && add(langP, "language", code) {
			continue
		}
		switch n {
		case 2:
			_ = add(regionP, "region", code) || add(langP, "language", code)
		case 3:
			_ = add(regionP, "region", code) || add(extlangP, "extlang", code) || add(langP, "language", code)
		case 4:
			_ = add(variantP, "variant", code) || add(scriptP, "script", code)
		default:
			add(variantP, "variant", code)
		}
	}

	record, whole := table["tag"][tag]
	for _, s := range subtags {
		if record.Grandfathered {
			break // it has no subtags
		}
		if s.kind == "language" && language == "" {
			language = s.code
		}
		if s.kind == "region" && region == "" {
			region = s.code
		}
	}
	// A grandfathered or redundant tag is judged whole.
	if whole {
		if record.Deprecated {
			return "", "", invalidLocale(locale)
		}
		return language, region, nil
	}

	for i, code := range codes {
		if utf8.RuneCountInString(code) < 2 {
			for _, private := range codes[i+1:] {
				if utf8.RuneCountInString(private) > 8 {
					return "", "", invalidLocale(locale)
				}
			}
			break
		}
		if !has("language", code) && !has("extlang", code) && !has("script", code) &&
			!has("region", code) && !has("variant", code) {
			return "", "", invalidLocale(locale)
		}
	}
	if len(subtags) == 0 || subtags[0].kind != "language" {
		return "", "", invalidLocale(locale)
	}
	// One subtag of each type (Tag.errors' duplicate check matches a second
	// variant against itself), none deprecated, in registry order, and no
	// script the language already implies.
	seen := map[string]bool{}
	for i, s := range subtags {
		if seen[s.kind] || table[s.kind][s.code].Deprecated ||
			(i > 0 && subtags[i-1].priority > s.priority) ||
			(s.kind == "script" && strings.EqualFold(table["language"][subtags[0].code].Script, s.code)) {
			return "", "", invalidLocale(locale)
		}
		seen[s.kind] = true
	}
	return language, region, nil
}
