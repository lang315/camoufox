package mcpbrowser

import (
	"context"
	"strings"
	"testing"
)

// --xvfb starts a display of its own, before anything else of the launch: with
// no Xvfb to find, or on a host that has none, that is what fails. A launch
// without it would use whatever display the host has.
func TestXvfbStartsAManagedDisplay(t *testing.T) {
	t.Setenv("PATH", "")
	b, err := New(Config{Xvfb: true, ExecutablePath: "no-such-browser"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	err = b.Start(context.Background())
	if err == nil {
		t.Fatal("the browser started")
	}
	if say := err.Error(); !strings.Contains(say, "Xvfb") && !strings.Contains(say, "Virtual display") {
		t.Errorf("no display was asked for: %v", err)
	}
}
