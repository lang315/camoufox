package config

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// #614: Overlay is encoding/json's own decoding, which the launch uses to write
// drawn values: a null clears a field, and a value a field cannot hold fails,
// where UnmarshalJSON keeps both in Extra for the caller's config.
func TestOverlayDecodesStrictly(t *testing.T) {
	cfg := &Config{ScreenWidth: Uint32(1920)}
	if err := Overlay([]byte(`{"screen.width": null}`), cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.ScreenWidth != nil || len(cfg.Extra) != 0 {
		t.Errorf("after null: ScreenWidth %v, Extra %v; want the field cleared and no Extra", cfg.ScreenWidth, cfg.Extra)
	}
	if err := Overlay([]byte(`{"screen.height": "tall"}`), cfg); err == nil {
		t.Error("a string for screen.height: no error, want one")
	}

	// The caller's decoding keeps the same two inputs.
	var lenient Config
	if err := json.Unmarshal([]byte(`{"screen.width": null, "screen.height": "tall"}`), &lenient); err != nil {
		t.Fatal(err)
	}
	if _, ok := lenient.Extra["screen.height"]; !ok {
		t.Errorf("json.Unmarshal: Extra %v, want screen.height kept for the launch to check", lenient.Extra)
	}
}

// #705: Promote moves what a field holds, and leaves in Extra a null, an empty
// value, a key the build removed and one with no field; a value the field does
// not hold is an error.
func TestPromote(t *testing.T) {
	schema := Schema{"navigator.buildID": {Type: "str", Removed: "FF150"}}
	cfg := &Config{Extra: map[string]any{
		"screen.width": 1920.0, "timezone": "", "fonts": []string{}, "screen.colorDepth": nil,
		"navigator.buildID": "x", "no.field": 1,
	}}
	if err := cfg.Promote(schema); err != nil {
		t.Fatal(err)
	}
	if cfg.ScreenWidth == nil || *cfg.ScreenWidth != 1920 || cfg.ScreenColorDepth != nil || cfg.NavigatorBuildID != "" {
		t.Errorf("fields: %v %v %q, want 1920, nil, empty", cfg.ScreenWidth, cfg.ScreenColorDepth, cfg.NavigatorBuildID)
	}
	want := []string{"fonts", "navigator.buildID", "no.field", "screen.colorDepth", "timezone"}
	if got := slices.Sorted(maps.Keys(cfg.Extra)); !slices.Equal(got, want) {
		t.Errorf("Extra keys %v, want %v", got, want)
	}

	both := &Config{Timezone: "Europe/Paris", ScreenWidth: Uint32(1), Extra: map[string]any{"timezone": "", "screen.width": 2}}
	if err := both.Promote(schema); err == nil || !strings.Contains(err.Error(), "Config.ScreenWidth") {
		t.Errorf("screen.width both ways: error %v, want one naming Config.ScreenWidth", err)
	}
	for key, value := range map[string]any{"fonts": []any{1}, "screen.width": true, "screen.height": 1 << 32} {
		if err := (&Config{Extra: map[string]any{key: value}}).Promote(schema); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v: error %v, want one naming the key", key, value, err)
		}
	}
}
