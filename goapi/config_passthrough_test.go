package camoufox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #614: a config decoded from JSON reaches the browser whole, as launch_options
// passes the keys of its config dict: one this version has no field for, too.
func TestPlanLaunchPassesUnknownConfigKeysThrough(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): the host's own would probe its GPU.
	t.Cleanup(SetDefaultOS(""))
	exe := plannedBuild(t)
	var cfg config.Config
	in := `{"not.a.real.property": {"a": [1, "b", null, true]}, "also.unknown": "x"}`
	if err := json.Unmarshal([]byte(in), &cfg); err != nil {
		t.Fatal(err)
	}
	lc := &launchConfig{}
	for _, o := range []Option{
		WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), WithConfig(&cfg),
	} {
		o(lc)
	}
	plan, err := planLaunch(context.Background(), lc, "macos", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := plan.cfg.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["also.unknown"] != "x" {
		t.Errorf("also.unknown = %v, want x", got["also.unknown"])
	}
	if _, ok := got["not.a.real.property"].(map[string]any); !ok {
		t.Errorf("not.a.real.property = %v, want the object the caller set", got["not.a.real.property"])
	}
}

// copyProperties gives the build in dir the schema the repo ships, which a
// launch checks the config against.
func copyProperties(t *testing.T, dir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "browser", "settings", "properties.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "properties.json"), string(raw))
}

// planJSONConfig plans a launch of the config the JSON describes.
func planJSONConfig(t *testing.T, in string) (*launchPlan, error) {
	t.Helper()
	var cfg config.Config
	if err := json.Unmarshal([]byte(in), &cfg); err != nil {
		t.Fatal(err)
	}
	lc := &launchConfig{}
	for _, o := range []Option{
		WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), WithConfig(&cfg),
	} {
		o(lc)
	}
	return planLaunch(context.Background(), lc, "macos", io.Discard)
}

// #614: a value of another type than properties.json declares raises
// InvalidPropertyType, as validate_config does. An integer key takes a float
// with no fraction, and a key the build no longer reads is not checked.
func TestPlanLaunchChecksConfigValueTypes(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): the host's own would probe its GPU.
	t.Cleanup(SetDefaultOS(""))
	for in, wantErr := range map[string]bool{
		`{"screen.width": "wide"}`:            true,
		`{"screen.width": 1920.5}`:            true,
		`{"screen.width": -1}`:                true,
		`{"timezone": 5}`:                     true,
		`{"timezone": null}`:                  true,
		`{"fonts": "Arial"}`:                  true,
		`{"screen.width": 1920.0}`:            false,
		`{"screen.width": true}`:              true, // Python's bool is an int, which Config.ScreenWidth cannot hold (#705)
		`{"window.devicePixelRatio": 2}`:      false,
		`{"navigator.buildID": 5}`:            false, // removed in the build
		`{"not.a.real.property": {"a": [1]}}`: false,
	} {
		_, err := planJSONConfig(t, in)
		if got := errors.Is(err, ErrInvalidPropertyType); got != wantErr || err != nil && !got {
			t.Errorf("%s: error %v, want InvalidPropertyType: %v", in, err, wantErr)
		}
	}
}
