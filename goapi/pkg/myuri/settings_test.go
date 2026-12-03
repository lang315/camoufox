package myuri

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// within reports whether two decoded JSON values are equal, floats within tol.
func within(want, got any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for k, v := range w {
			if !within(v, g[k]) {
				return false
			}
		}
		return true
	case float64:
		g, ok := got.(float64)
		return ok && math.Abs(w-g) <= tol*math.Max(1, math.Abs(w))
	}
	return want == got
}

// Profile draws the settings myuri's generateProfile draws, key for key.
func TestGoldenProfile(t *testing.T) {
	raw, err := os.ReadFile("testdata/profile.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Versions map[string]string `json:"versions"`
		Cases    []struct {
			Seed     uint64         `json:"seed"`
			Settings map[string]any `json:"settings"`
			OS       string         `json:"os"`
			Profile  map[string]any `json:"profile"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if g.Versions["myuri"] != "5.1.0" || len(g.Cases) == 0 {
		t.Fatalf("golden recorded from %v with %d cases, the port tracks myuri 5.1.0", g.Versions, len(g.Cases))
	}
	for _, c := range g.Cases {
		p, err := Profile(c.Seed, c.Settings, c.OS)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		b, _ := json.Marshal(p)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if !within(c.Profile, got) {
			t.Errorf("seed %d on %s: want %v, got %v", c.Seed, c.OS, c.Profile, got)
		}
	}
}

func TestResolveSettingsRefusesWhatMyuriDoesNot(t *testing.T) {
	for name, override := range map[string]map[string]any{
		"unknown key":             {"typing": map[string]any{"speed": 1}},
		"unknown group":           {"keyboard": map[string]any{}},
		"key in the wrong case":   {"typing": map[string]any{"WPM": 70}},
		"group in the wrong case": {"Mouse": map[string]any{"speedFactor": 2}},
		"wrong type":              {"typing": map[string]any{"wpm": "fast"}},
		"trackpad":                {"scroll": map[string]any{"device": "trackpad"}},
		"unknown style":           {"scroll": map[string]any{"wheel": map[string]any{"style": "smooth"}}},
	} {
		if _, err := ResolveSettings(override); err == nil || !strings.Contains(err.Error(), "settings") {
			t.Errorf("%s: err = %v, want a settings error", name, err)
		}
	}
	// The control: a known key is taken, and the rest keep their defaults.
	s, err := ResolveSettings(map[string]any{"typing": map[string]any{"wpm": 70}})
	if err != nil || s.Typing.WPM != 70 || s.Typing.MistakeMultiplier != 1 || s.Variation != 0.2 {
		t.Fatalf("typing.wpm 70: %+v, %v", s, err)
	}
}

// A seed draws one person: the same twice, another for another seed, and with
// variation 0 exactly the settings.
func TestProfileDrawsOnePerson(t *testing.T) {
	a, _ := Profile(5, nil, "linux")
	b, _ := Profile(5, nil, "linux")
	c, _ := Profile(6, nil, "linux")
	if a != b {
		t.Fatal("one seed drew two people")
	}
	if a == c {
		t.Fatal("two seeds drew the same person")
	}
	if a.Typing.WPM == 80 || math.Abs(a.Typing.WPM-80) > 0.2*80 {
		t.Fatalf("typing.wpm %v is not within 20%% of 80, and drawn", a.Typing.WPM)
	}
	exact, err := Profile(5, map[string]any{"variation": 0, "typing": map[string]any{"wpm": 70}}, "macos")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ResolveSettings(map[string]any{"variation": 0, "typing": map[string]any{"wpm": 70}})
	want.Scroll.Wheel.Style = "macos"
	if exact != want {
		t.Fatalf("variation 0 drew %+v, want exactly %+v", exact, want)
	}
}
