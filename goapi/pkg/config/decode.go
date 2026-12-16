package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lang315/camoufox/goapi/internal/errs"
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

// UnmarshalJSON reads each key into its field. A key with no field, a value of
// another type than its field holds, and an empty value (which its field would
// read as unset) go to Extra instead of being dropped or refused: the launch
// checks the caller's config against the build's properties.json, as
// launch_options does (#614), and keeps an empty value the caller set (#728).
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
			if held, ok := decodeField(f, raw); ok && !omitted(held) {
				v.FieldByIndex(f.Index).Set(held)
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

// decodeField is raw as a value of the field f, or false for one it does not hold.
func decodeField(f reflect.StructField, raw json.RawMessage) (reflect.Value, bool) {
	p := reflect.New(f.Type)
	if json.Unmarshal(raw, p.Interface()) != nil && json.Unmarshal(integral(raw), p.Interface()) != nil {
		return reflect.Value{}, false
	}
	return p.Elem(), true
}

// Promote moves each key of Extra that has a field into it (#705), so it is read
// and kept as the field is; s says which keys the build has removed, which stay
// in Extra. A value the field does not hold is an error naming both. A key set
// as a field and in Extra is an error too, unless the Extra value is empty,
// which is as unset as the field's own empty value (#728). An empty value stays
// in Extra, where Has reads it as a key the caller set, as Python does; an empty
// list or map a field holds is recorded there too, so both ways behave the same.
func (c *Config) Promote(s Schema) error {
	raw, err := structCopy(c).Marshal()
	if err != nil {
		return err
	}
	var named map[string]json.RawMessage
	if err := json.Unmarshal(raw, &named); err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(c.Extra)) {
		f, ok := fieldsByKey()[key]
		if !ok || s[key].Removed != "" {
			continue
		}
		raw, err := json.Marshal(c.Extra[key])
		if err != nil {
			return fmt.Errorf("config: marshal extra %q: %w", key, err)
		}
		if string(raw) == "null" {
			continue // validate_config reports a null of a key the build reads
		}
		held, ok := decodeField(f, raw)
		if !ok {
			return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
				"config: invalid value for property %s: Config.Extra[%q] is %s, which Config.%s (%s) does not hold",
				key, key, raw, f.Name, f.Type))
		}
		if omitted(held) {
			continue
		}
		if _, set := named[key]; set {
			return fmt.Errorf("config: Config.%s and Config.Extra[%q] both set %s; set one", f.Name, key, key)
		}
		reflect.ValueOf(c).Elem().FieldByIndex(f.Index).Set(held)
		delete(c.Extra, key)
	}
	v := reflect.ValueOf(c).Elem()
	for key, f := range fieldsByKey() {
		fv := v.FieldByIndex(f.Index)
		if k := fv.Kind(); (k == reflect.Slice || k == reflect.Map) && !fv.IsNil() && fv.Len() == 0 {
			if c.Extra == nil {
				c.Extra = map[string]any{}
			}
			if k == reflect.Slice {
				c.Extra[key] = []any{}
			} else {
				c.Extra[key] = map[string]any{}
			}
		}
	}
	return nil
}

// Has is whether the caller set key, even to an empty value, which stays in
// Extra (#728): a draw that fills an unset field leaves such a key as set, as
// utils.py's presence tests do.
func (c *Config) Has(key string) bool {
	_, ok := c.Extra[key]
	return ok
}

// omitted is whether Marshal leaves a field holding v out: omitempty's empty values.
func omitted(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String, reflect.Slice, reflect.Map:
		return v.Len() == 0
	}
	return v.IsZero()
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
