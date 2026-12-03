package myuri

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
)

// Settings are myuri's behavioural tuning (settings.ts), with its keys. The
// port has the mouse only: the trackpad scroll model is not ported, so
// Scroll.Device is "mouse", which is also the default here (myuri's is
// "trackpad"), as a Camoufox identity points with a mouse.
type Settings struct {
	// Variation is how far a seed's person may stray from the values below: each
	// trait is drawn within +-Variation of it. 0 plays them exactly.
	Variation float64 `json:"variation"`
	Mouse     struct {
		SpeedFactor float64 `json:"speedFactor"`
	} `json:"mouse"`
	Overshoot struct {
		Radius                float64 `json:"radius"`
		Threshold             float64 `json:"threshold"`
		CorrectionSpeedFactor float64 `json:"correctionSpeedFactor"`
		Dwell                 struct {
			MinMS float64 `json:"minMs"`
			MaxMS float64 `json:"maxMs"`
		} `json:"dwell"`
	} `json:"overshoot"`
	Scroll struct {
		SpeedFactor    float64 `json:"speedFactor"`
		FinishPosition float64 `json:"finishPosition"`
		Realism        struct {
			SpeedIrregularity float64 `json:"speedIrregularity"`
		} `json:"realism"`
		Device string `json:"device"`
		Wheel  struct {
			// Style is "notched" or "macos"; unnamed, it is the OS's.
			Style      string  `json:"style"`
			PxPerNotch float64 `json:"pxPerNotch"`
			PxPerLine  float64 `json:"pxPerLine"`
		} `json:"wheel"`
	} `json:"scroll"`
	Typing struct {
		WPM               float64 `json:"wpm"`
		MistakeMultiplier float64 `json:"mistakeMultiplier"`
		Pauses            struct {
			Rate   float64 `json:"rate"`
			Length float64 `json:"length"`
		} `json:"pauses"`
	} `json:"typing"`
}

// DefaultSettings are myuri's defaults.
func DefaultSettings() Settings {
	var s Settings
	s.Variation = 0.2
	s.Mouse.SpeedFactor = 1
	s.Overshoot.Radius = 120
	s.Overshoot.Threshold = 500
	s.Overshoot.CorrectionSpeedFactor = 1
	s.Overshoot.Dwell.MinMS, s.Overshoot.Dwell.MaxMS = 20, 60
	s.Scroll.SpeedFactor = 1
	s.Scroll.FinishPosition = 0.5
	s.Scroll.Realism.SpeedIrregularity = 0.08
	s.Scroll.Device = "mouse"
	s.Scroll.Wheel.PxPerNotch, s.Scroll.Wheel.PxPerLine = 100, 16
	s.Typing.WPM = defaultWPM
	s.Typing.MistakeMultiplier = 1
	s.Typing.Pauses.Rate, s.Typing.Pauses.Length = 1, 1
	return s
}

// ResolveSettings is myuri's resolveSettings: the defaults with override, a
// nested map of settings by their myuri names, merged on top. An unknown key,
// or a value of the wrong type, is an error; so is a scroll device other than
// "mouse" and a wheel style other than "notched" or "macos".
func ResolveSettings(override map[string]any) (Settings, error) {
	s := DefaultSettings()
	if len(override) == 0 {
		return s, nil
	}
	// encoding/json matches field names without regard to case; myuri does not.
	if err := checkKeys(override, reflect.TypeOf(s), ""); err != nil {
		return s, err
	}
	raw, err := json.Marshal(override)
	if err != nil {
		return s, fmt.Errorf("myuri: settings: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("myuri: settings: %w", err)
	}
	if s.Scroll.Device != "mouse" {
		return s, fmt.Errorf("myuri: settings: scroll.device %q: the Go port has the mouse model only", s.Scroll.Device)
	}
	if st := s.Scroll.Wheel.Style; st != "" && st != "notched" && st != "macos" {
		return s, fmt.Errorf("myuri: settings: scroll.wheel.style %q: use \"notched\" or \"macos\"", st)
	}
	return s, nil
}

// checkKeys refuses a key of override that is not exactly one of t's json
// names, at any depth.
func checkKeys(override map[string]any, t reflect.Type, path string) error {
	for key, value := range override {
		field, ok := fieldByJSONName(t, key)
		if !ok {
			return fmt.Errorf("myuri: settings: unknown setting '%s%s'", path, key)
		}
		if nested, isMap := value.(map[string]any); isMap && field.Type.Kind() == reflect.Struct {
			if err := checkKeys(nested, field.Type, path+key+"."); err != nil {
				return err
			}
		}
	}
	return nil
}

func fieldByJSONName(t reflect.Type, name string) (reflect.StructField, bool) {
	for i := 0; i < t.NumField(); i++ {
		if f := t.Field(i); f.Tag.Get("json") == name {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// wheelStyleFor is the wheel style a person has: the one named, else the OS's.
func wheelStyleFor(os, named string) string {
	switch {
	case named != "":
		return named
	case os == "macos":
		return "macos"
	}
	return "notched"
}

// Profile is myuri's generateProfile: the settings one person runs with.
// override is merged onto the defaults, then each trait is scaled by a factor
// drawn from seed, normal around 1 with sd Variation/2 and clamped to
// 1 +- Variation. The same seed and settings draw the same person, in
// TypeScript and Python too. The wheel and Variation itself are not drawn; the
// wheel style is the OS's unless override names one.
func Profile(seed uint64, override map[string]any, os string) (Settings, error) {
	p, err := ResolveSettings(override)
	if err != nil {
		return p, err
	}
	p.Scroll.Wheel.Style = wheelStyleFor(os, p.Scroll.Wheel.Style)
	rng := MakeRNG(seed)
	v := p.Variation
	vary := func(x float64) float64 {
		return float64(x * math.Min(1+v, math.Max(1-v, gaussian(rng, 1, v/2))))
	}
	p.Mouse.SpeedFactor = vary(p.Mouse.SpeedFactor)
	p.Overshoot.Radius = vary(p.Overshoot.Radius)
	p.Overshoot.Threshold = vary(p.Overshoot.Threshold)
	p.Overshoot.CorrectionSpeedFactor = vary(p.Overshoot.CorrectionSpeedFactor)
	p.Overshoot.Dwell.MinMS = vary(p.Overshoot.Dwell.MinMS)
	p.Overshoot.Dwell.MaxMS = vary(p.Overshoot.Dwell.MaxMS)
	p.Scroll.SpeedFactor = vary(p.Scroll.SpeedFactor)
	// Past 1 the element would end below the viewport.
	p.Scroll.FinishPosition = math.Min(1, vary(p.Scroll.FinishPosition))
	p.Scroll.Realism.SpeedIrregularity = vary(p.Scroll.Realism.SpeedIrregularity)
	p.Typing.WPM = vary(p.Typing.WPM)
	p.Typing.MistakeMultiplier = vary(p.Typing.MistakeMultiplier)
	p.Typing.Pauses.Rate = vary(p.Typing.Pauses.Rate)
	p.Typing.Pauses.Length = vary(p.Typing.Pauses.Length)
	return p, nil
}
