package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

// Schema is a build's browser/settings/properties.json: each key it reads, with
// the type it declares.
type Schema map[string]struct {
	Type    string `json:"type"`
	Removed string `json:"removed"`
}

// ReadSchema reads the properties.json at path, as utils.py _load_properties does.
func ReadSchema(path string) (Schema, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Property string `json:"property"`
		Type     string `json:"type"`
		Removed  string `json:"removed"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("config: %s: %w", path, err)
	}
	s := Schema{}
	for _, e := range entries {
		s[e.Property] = struct {
			Type    string `json:"type"`
			Removed string `json:"removed"`
		}{e.Type, e.Removed}
	}
	return s, nil
}

// Validate is utils.py validate_config: every key the build declares, and has
// not removed, holds a value of its type. A key it does not know, or has
// removed, is passed through unchecked. The error is errs.InvalidPropertyType.
func (s Schema) Validate(c *Config) error {
	raw, err := c.Marshal()
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var blob map[string]any
	if err := dec.Decode(&blob); err != nil {
		return err
	}
	keys := make([]string, 0, len(blob))
	for k := range blob {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry, ok := s[key]
		if !ok || entry.Removed != "" {
			continue
		}
		value := blob[key]
		if !hasType(value, entry.Type) {
			return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
				"config: invalid type for property %s. Expected %s, got %s", key, entry.Type, pyTypeName(value)))
		}
		if err := shapeError(key, value); err != nil {
			return err
		}
	}
	return nil
}

// hasType is utils.py validate_type: an integer key takes a float with no
// fraction, and a bool, which Python's is an int (the TypeScript port keeps this too).
func hasType(v any, typ string) bool {
	if _, isBool := v.(bool); isBool && (typ == "int" || typ == "uint" || typ == "double") {
		return true
	}
	switch typ {
	case "str":
		_, ok := v.(string)
		return ok
	case "int", "uint":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && f == math.Trunc(f) && (typ == "int" || f >= 0)
	case "double":
		_, ok := v.(json.Number)
		return ok
	case "bool":
		_, ok := v.(bool)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "dict":
		_, ok := v.(map[string]any)
		return ok
	}
	return false
}

// pyTypeName is the name of the Python type of the value, for Python's message.
func pyTypeName(v any) string {
	switch v := v.(type) {
	case string:
		return "str"
	case bool:
		return "bool"
	case []any:
		return "list"
	case map[string]any:
		return "dict"
	case json.Number:
		if strings.ContainsAny(v.String(), ".eE") {
			return "float"
		}
		return "int"
	}
	return "NoneType"
}

// voiceFields are the five fields MaskConfig::MVoices() requires of every
// voices entry (utils.py VOICE_FIELDS).
var voiceFields = []string{"lang", "name", "voiceUri", "isDefault", "isLocalService"}

// timezones.json is pythonlib's copy: the names ICU knows.
//
//go:embed data/timezones.json
var rawTimezones []byte

var timezones = sync.OnceValue(func() map[string]bool {
	var file struct{ Zones []string }
	if err := json.Unmarshal(rawTimezones, &file); err != nil {
		panic(err) // embedded at build time
	}
	zones := make(map[string]bool, len(file.Zones))
	for _, z := range file.Zones {
		zones[z] = true
	}
	return zones
})

var gmtOffset = regexp.MustCompile(`(?i)^GMT[+-]([01]?[0-9]|2[0-3])(:?[0-5][0-9])?$`)

// ValidateTimezone is utils.py validate_timezone: the browser crashes, without
// naming the value, on a zone ICU cannot load.
func ValidateTimezone(zone string) error {
	if timezones()[zone] || gmtOffset.MatchString(zone) {
		return nil
	}
	return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
		"config: invalid timezone '%s': expected an IANA name, spelled exactly, such as 'Europe/Paris' or 'UTC'", zone))
}

// shapeError is validate_timezone, validate_voices and validate_speechd_voices:
// a zone the browser cannot load, and the voices keys it skips, or leaves the
// host's voices exposed for, when they are not of the shape it reads.
func shapeError(key string, v any) error {
	switch key {
	case "timezone":
		if zone, ok := v.(string); ok { // hasType reports another type
			return ValidateTimezone(zone)
		}
	case "voices":
		list, ok := v.([]any)
		if !ok {
			return nil // hasType reports it
		}
		for i, e := range list {
			voice, ok := e.(map[string]any)
			if !ok {
				return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
					"config: invalid voices[%d]: expected an object with {%s}, got %s. Camoufox needs full voice objects, not names",
					i, strings.Join(voiceFields, ", "), pyTypeName(e)))
			}
			var missing []string
			for _, f := range voiceFields {
				if _, ok := voice[f]; !ok {
					missing = append(missing, f)
				}
			}
			if len(missing) > 0 {
				return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
					"config: invalid voices[%d]: missing %s. Every voice needs {%s}",
					i, strings.Join(missing, ", "), strings.Join(voiceFields, ", ")))
			}
		}
	case "voices:speechd":
		grid, _ := v.(map[string]any)
		if !pairs(grid["languages"]) || !allStrings(grid["variants"]) {
			return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
				`config: invalid voices:speechd: expected {"languages": [[name, lang], ...], "variants": [name, ...]}`))
		}
	}
	return nil
}

func pairs(v any) bool {
	list, ok := v.([]any)
	for _, e := range list {
		pair, isList := e.([]any)
		ok = ok && isList && len(pair) == 2 && allStrings(pair)
	}
	return ok
}

func allStrings(v any) bool {
	list, ok := v.([]any)
	for _, e := range list {
		_, isString := e.(string)
		ok = ok && isString
	}
	return ok
}
