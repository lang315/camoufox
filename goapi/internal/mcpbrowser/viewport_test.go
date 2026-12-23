package mcpbrowser

import "testing"

// A read that gave no viewport is an error: an empty clip is drawn as 1280x720.
func TestViewport(t *testing.T) {
	got, err := viewport(map[string]any{"x": 0.0, "y": 500.0, "width": 800.0, "height": 600.0})
	if err != nil || got.X != 0 || got.Y != 500 || got.Width != 800 || got.Height != 600 {
		t.Errorf("%+v %v", got, err)
	}
	for _, bad := range []any{nil, "x", map[string]any{}, map[string]any{"x": 0.0, "y": 0.0, "width": 0.0, "height": 600.0},
		map[string]any{"x": 0.0, "width": 800.0, "height": 600.0}} {
		if clip, err := viewport(bad); err == nil {
			t.Errorf("%v: %+v", bad, clip)
		}
	}
}
