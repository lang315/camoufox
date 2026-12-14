package fingerprint

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #659: ci/tests/test_goapi_core_count_vectors.py's rows are what pythonlib's
// fix_hardware_concurrency answers for [host, can_pin, drawn, arch, maker, os].
func TestTheCoreCountMatchesPythonlib(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/core-count-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]any
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) == 0 {
		t.Fatalf("%d rows: %v", len(rows), err)
	}
	for _, r := range rows {
		var drawn *uint32
		if n := r[2].(float64); n > 0 {
			drawn = config.Uint32(uint32(n))
		}
		got := coreCount(drawn, int(r[0].(float64)), r[1].(bool), r[3].(string), r[4].(string), r[5].(string))
		if want := uint32(r[6].(float64)); got != want {
			t.Errorf("host, can_pin, drawn, arch, maker, os = %v: got %d, want %d", r[:6], got, want)
		}
	}
}
