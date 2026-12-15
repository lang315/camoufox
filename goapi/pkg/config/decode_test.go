package config

import (
	"encoding/json"
	"maps"
	"slices"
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

// #705: Promote moves what a field holds, and leaves in Extra what it does not:
// a null, a value of another type, and an empty value Marshal would drop.
func TestPromoteKeepsInExtraWhatAFieldDoesNotHold(t *testing.T) {
	cfg := &Config{Extra: map[string]any{
		"screen.width": 1920.0, "screen.height": "tall", "timezone": "",
		"fonts": []string{}, "screen.colorDepth": nil, "no.field": 1,
	}}
	if err := cfg.Promote(); err != nil {
		t.Fatal(err)
	}
	if cfg.ScreenWidth == nil || *cfg.ScreenWidth != 1920 || cfg.ScreenHeight != nil || cfg.ScreenColorDepth != nil {
		t.Errorf("fields: %v %v %v, want 1920, nil, nil", cfg.ScreenWidth, cfg.ScreenHeight, cfg.ScreenColorDepth)
	}
	want := []string{"fonts", "no.field", "screen.colorDepth", "screen.height", "timezone"}
	if got := slices.Sorted(maps.Keys(cfg.Extra)); !slices.Equal(got, want) {
		t.Errorf("Extra keys %v, want %v", got, want)
	}
}
