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
	for key, raw := range keys {
		val, ok, err := c.setField(key, raw)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		if c.Extra == nil {
			c.Extra = map[string]any{}
		}
		c.Extra[key] = val
	}
	return nil
}

// setField writes raw into the field key names, and reports whether it did: not
// for a key with no field, or a value the field does not hold. val is raw decoded.
func (c *Config) setField(key string, raw json.RawMessage) (val any, ok bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&val); err != nil {
		return nil, false, err
	}
	// A null is no value for a key the build reads, and a voices value of the
	// wrong shape is no Voice list: the fields would take both for the zero value.
	f, found := fieldsByKey()[key]
	if !found || val == nil || shapeError(key, val) != nil {
		return val, false, nil
	}
	p := reflect.New(f.Type)
	if json.Unmarshal(raw, p.Interface()) != nil && json.Unmarshal(integral(raw), p.Interface()) != nil {
		return val, false, nil
	}
	reflect.ValueOf(c).Elem().FieldByIndex(f.Index).Set(p.Elem())
	return val, true, nil
}

// Promote moves each key of Extra that has a field into it, so it is read and
// kept as the field is (#705). A value the field does not hold stays in Extra,
// as UnmarshalJSON leaves it, and so does an empty one, which Marshal would
// drop from the field. A key set both ways is an error.
func (c *Config) Promote() error {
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
		if !ok {
			continue
		}
		if _, set := named[key]; set {
			return fmt.Errorf("config: Config.%s and Config.Extra[%q] both set %s; set one", f.Name, key, key)
		}
		raw, err := json.Marshal(c.Extra[key])
		if err != nil {
			return fmt.Errorf("config: marshal extra %q: %w", key, err)
		}
		if _, ok, err := c.setField(key, raw); err != nil {
			return err
		} else if ok && !omitted(c, f) {
			delete(c.Extra, key)
		}
	}
	return nil
}

// omitted is whether Marshal leaves the field out: omitempty's empty values.
func omitted(c *Config, f reflect.StructField) bool {
	v := reflect.ValueOf(c).Elem().FieldByIndex(f.Index)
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
