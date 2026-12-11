package config

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// #614: the checks match pythonlib's validate_type, validate_voices and
// validate_speechd_voices on the vectors ci/tests/test_goapi_config_validation_vectors.py
// records.
func TestValidationMatchesPythonlib(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/config-validation-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Types []struct {
			Type, Value string
			OK          bool `json:"ok"`
		}
		Voices  []struct{ Value, OK any }
		Speechd []struct{ Value, OK any }
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	decode := func(text string) any {
		dec := json.NewDecoder(bytes.NewReader([]byte(text)))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range vectors.Types {
		// Python's bool is an int, so it takes true for a number; Go refuses it.
		if _, isBool := decode(c.Value).(bool); isBool && (c.Type == "int" || c.Type == "uint" || c.Type == "double") {
			continue
		}
		if got := hasType(decode(c.Value), c.Type); got != c.OK {
			t.Errorf("hasType(%s, %s) = %v, Python says %v", c.Value, c.Type, got, c.OK)
		}
	}
	// A case's value is JSON already, so one round trip gives the decoded form.
	for key, cases := range map[string][]struct{ Value, OK any }{"voices": vectors.Voices, "voices:speechd": vectors.Speechd} {
		for _, c := range cases {
			text, _ := json.Marshal(c.Value)
			if got := shapeError(key, decode(string(text))) == nil; got != c.OK {
				t.Errorf("shapeError(%s, %s) ok = %v, Python says %v", key, text, got, c.OK)
			}
		}
	}
}
