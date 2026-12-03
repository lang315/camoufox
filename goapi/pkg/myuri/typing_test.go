package myuri

import (
	"context"
	"testing"
)

func typed(t *testing.T, settings map[string]any) [][]any {
	t.Helper()
	s, err := ResolveSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{g: &golden{Viewport: [2]float64{1280, 720}}, seen: map[string]int{}}
	if err := New(r, Options{OS: "linux", Seed: 3, Settings: &s}).Type(context.Background(), "speed check"); err != nil {
		t.Fatal(err)
	}
	return r.calls
}

func differ(a, b [][]any) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if !sameCall(a[i], b[i]) {
			return true
		}
	}
	return false
}

// typing.wpm is the typist's speed: the same stream types the same text at another pace.
func TestTypeSettingsWPM(t *testing.T) {
	slow, again := typed(t, map[string]any{"typing": map[string]any{"wpm": 40}}), typed(t, map[string]any{"typing": map[string]any{"wpm": 40}})
	if len(slow) == 0 || differ(slow, again) {
		t.Fatal("a seed and its settings did not type the same keys twice")
	}
	// The control: the default speed must plan something different.
	if !differ(slow, typed(t, nil)) {
		t.Fatal("wpm 40 and the default 80 planned the same keys")
	}
}

func TestTypeEmptyText(t *testing.T) {
	if err := New(&recorder{}, Options{OS: "linux"}).Type(context.Background(), ""); err == nil {
		t.Fatal("empty text typed without error")
	}
}
