package camoufox

import (
	"encoding/json"
	"os"
	"testing"
)

// #612: the quota pref's arithmetic is pythonlib's quota_limit_kb, replayed from
// testdata/quota-limit-vectors.json (generated and checked by
// ci/tests/test_goapi_quota_vectors.py).
func TestQuotaLimitMatchesPythonlib(t *testing.T) {
	raw, err := os.ReadFile("testdata/quota-limit-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Total uint64 `json:"total"`
		Want  int32  `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	for _, v := range vectors {
		if got := quotaLimitKB(v.Total); got != v.Want {
			t.Errorf("quotaLimitKB(%d) = %d, want %d", v.Total, got, v.Want)
		}
	}
}

// The probe reads a real disk on every OS goapi runs on: a profile lives on one.
func TestTheStockProfileDiskIsMeasured(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	if kb := probeStockProfileDiskKB(); kb <= 0 {
		t.Errorf("the disk a stock profile lives on measures %d KB", kb)
	}
}
