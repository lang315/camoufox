package camoufox_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
)

// #552, end to end: a Windows identity computes Math.sin/cos/tan as stock Windows
// Firefox does, to the last bit, on any host. It runs the windows-crt-math
// guard's probe against its reference. On a Windows host the CRT gives these
// natively; elsewhere only javascript.options.use_ucrt_math does, and the guard's
// control run shows the results differ without it.
func TestWindowsIdentityComputesMathAsWindows(t *testing.T) {
	exe := browserBinary(t)
	probe, err := os.ReadFile("../browser/tests/ucrt-math/probe.js")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../browser/tests/playwright/patches/assets/windows-crt-math.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Input    json.RawMessage `json:"input"`
		Expected struct {
			Results map[string][]string `json:"results"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b, err := camoufox.Launch(ctx,
		camoufox.WithExecutablePath(exe),
		camoufox.WithHeadless(true),
		camoufox.WithOS("windows"),
	)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	defer b.Close()
	bc, err := b.NewContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bc.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Evaluate(ctx, "JSON.stringify(("+string(probe)+")("+string(reference.Input)+").cold)")
	if err != nil {
		t.Fatal(err)
	}
	out, ok := res.(string)
	if !ok {
		t.Fatalf("the probe returned %T, not its JSON", res)
	}
	var cold map[string][]string
	if err := json.Unmarshal([]byte(out), &cold); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sin", "cos", "tan"} {
		want, got := reference.Expected.Results[name], cold[name]
		bad := max(len(want)-len(got), 0)
		for i := range min(len(want), len(got)) {
			if got[i] != want[i] {
				bad++
			}
		}
		if len(want) == 0 || bad > 0 {
			t.Errorf("Math.%s: %d of %d results differ from stock Windows Firefox", name, bad, len(want))
		}
	}
}
