package config

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// fieldsByKey maps each CAMOU_CONFIG key to the Config field that holds it.
var fieldsByKey = sync.OnceValue(func() map[string]reflect.StructField {
	fields := map[string]reflect.StructField{}
	t := reflect.TypeFor[Config]()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			fields[name] = f
		}
	}
	return fields
})

// UnmarshalJSON reads each key into its field. A key with no field, and a value
// of another type than its field holds, go to Extra instead of being dropped or
// refused: the launch checks the caller's config against the build's
// properties.json, as launch_options does (#614).
func (c *Config) UnmarshalJSON(data []byte) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	v := reflect.ValueOf(c).Elem()
	for key, raw := range keys {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var val any
		if err := dec.Decode(&val); err != nil {
			return err
		}
		// A null is no value for a key the build reads, and a voices value of the
		// wrong shape is no Voice list: the fields would take both for the zero value.
		if f, ok := fieldsByKey()[key]; ok && val != nil && shapeError(key, val) == nil {
			p := reflect.New(f.Type)
			if json.Unmarshal(raw, p.Interface()) == nil || json.Unmarshal(integral(raw), p.Interface()) == nil {
				v.FieldByIndex(f.Index).Set(p.Elem())
				continue
			}
		}
		if c.Extra == nil {
			c.Extra = map[string]any{}
		}
		c.Extra[key] = val
	}
	return nil
}

// integral is a number written as a float with no fraction (1920.0) as the
// integer, which validate_type accepts for an integer key; any other value as it is.
func integral(raw json.RawMessage) json.RawMessage {
	var f float64
	if json.Unmarshal(raw, &f) != nil || f != math.Trunc(f) || math.Abs(f) >= 1<<53 {
		return raw
	}
	return json.RawMessage(strconv.FormatFloat(f, 'f', 0, 64))
}

// plain is Config without UnmarshalJSON.
type plain Config

// Overlay writes the keys of data into c as encoding/json does by default, for
// values the launch draws: a null clears a field, and a value a field cannot
// hold is an error, never a key passed on to the browser.
func Overlay(data []byte, c *Config) error { return json.Unmarshal(data, (*plain)(c)) }
