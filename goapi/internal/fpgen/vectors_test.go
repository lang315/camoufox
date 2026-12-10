package fpgen

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
)

// TestMain keeps values.dat out of the user's cache.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fpgen-data")
	if err != nil {
		panic(err)
	}
	os.Setenv(dataEnv, dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type member struct {
	key string
	raw json.RawMessage
}

// members reads a JSON object in file order, which Go's maps lose.
func members(t *testing.T, raw json.RawMessage) []member {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var out []member
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, member{k.(string), v})
	}
	return out
}

func decodeRaw(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	v, err := decode(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type vectors struct {
	Generate []struct {
		Seed         uint64
		Conditions   json.RawMessage
		Target       string
		Sample       json.RawMessage
		Fingerprint  json.RawMessage
		ValuesSHA256 string `json:"values_sha256"`
		Error        string
		Message      *string
	}
	Trace []struct {
		Target  string
		Os      string
		Pins    [][2]string
		Results [][2]json.RawMessage
	}
	Base85 [][2]json.RawMessage
	Sum    []struct {
		Terms []float64
		Total float64
	}
}

func loadVectors(t *testing.T) vectors {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fpgen-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// condition builds what ci/tests/test_goapi_fpgen_vectors.py's _predicate does
// from a declarative spec.
func condition(t *testing.T, key string, raw json.RawMessage) Condition {
	t.Helper()
	if raw[0] != '{' {
		return Is(key, decodeRaw(t, raw))
	}
	spec := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if list, ok := spec["in"]; ok {
		allowed := decodeRaw(t, list).([]any)
		return Where(key, func(v any) bool {
			for _, a := range allowed {
				if pyEqual(v, a) {
					return true
				}
			}
			return false
		})
	}
	if pairs, ok := spec["pairs_not_in"]; ok {
		banned := decodeRaw(t, pairs).([]any)
		return Where(key, func(v any) bool {
			s := v.(map[string]any)
			for _, p := range banned {
				if pyEqual(s["width"], p.([]any)[0]) && pyEqual(s["height"], p.([]any)[1]) {
					return false
				}
			}
			return true
		})
	}
	bound := func(name string) (int64, bool) {
		b, ok := spec[name]
		if !ok {
			return 0, false
		}
		return decodeRaw(t, b).(int64), true
	}
	lo, hasLo := bound("min")
	hi, hasHi := bound("max")
	return Where(key, func(v any) bool {
		n, ok := v.(int64)
		return ok && (!hasLo || n >= lo) && (!hasHi || n <= hi)
	})
}

func errorClass(err error) string {
	var invalid *InvalidConstraints
	var restrictive *RestrictiveConstraints
	var node *InvalidNode
	switch {
	case errors.As(err, &invalid):
		return "InvalidConstraints"
	case errors.As(err, &restrictive):
		return "RestrictiveConstraints"
	case errors.As(err, &node):
		return "InvalidNode"
	}
	return err.Error()
}

func TestGenerateMatchesFpgen(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range loadVectors(t).Generate {
		conds := []Condition{Is("browser", "Firefox")}
		for _, kv := range members(t, c.Conditions) {
			conds = append(conds, condition(t, kv.key, kv.raw))
		}
		sample, err := m.Generate(pyrandom.New(c.Seed), conds, c.Target)
		if c.Error != "" {
			if err == nil {
				t.Errorf("seed %d: no error, want %s", c.Seed, c.Error)
			} else if got := errorClass(err); got != c.Error {
				t.Errorf("seed %d: %s (%v), want %s", c.Seed, got, err, c.Error)
			} else if c.Message != nil && err.Error() != *c.Message {
				t.Errorf("seed %d: message %q, want %q", c.Seed, err, *c.Message)
			}
			continue
		}
		if err != nil {
			t.Errorf("seed %d: %v", c.Seed, err)
			continue
		}
		want := members(t, c.Sample)
		if len(sample) != len(want) {
			t.Errorf("seed %d: %d nodes, want %d", c.Seed, len(sample), len(want))
			continue
		}
		for k, kv := range want {
			var index string
			if err := json.Unmarshal(kv.raw, &index); err != nil {
				t.Fatal(err)
			}
			if sample[k].Node != kv.key || sample[k].Index != index {
				t.Errorf("seed %d: node %d is %s=%s, want %s=%s", c.Seed, k, sample[k].Node, sample[k].Index, kv.key, index)
				break
			}
		}
		if c.ValuesSHA256 != "" {
			indices := make([]string, len(sample))
			for k, e := range sample {
				indices[k] = e.Index
			}
			texts, err := m.values(indices...)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(texts, "\x00")))); got != c.ValuesSHA256 {
				t.Errorf("seed %d: values.dat text hashes to %s, want %s", c.Seed, got, c.ValuesSHA256)
			}
		}
		if c.Fingerprint != nil {
			fp, err := m.Fingerprint(sample)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := fp[strings.ToLower(c.Target)], decodeRaw(t, c.Fingerprint); !reflect.DeepEqual(got, want) {
				t.Errorf("seed %d: fingerprint %v, want %v", c.Seed, got, want)
			}
		}
	}
}

// pyJSON reads Python's json.dumps output on its own terms, apart from the
// decoder under test: a number is a float exactly when it has a point or an exponent.
func pyJSON(t *testing.T, r io.Reader) any {
	t.Helper()
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	var typed func(any) any
	typed = func(v any) any {
		switch x := v.(type) {
		case json.Number:
			if strings.ContainsAny(string(x), ".eE") {
				f, err := x.Float64()
				if err != nil {
					t.Fatal(err)
				}
				return f
			}
			n, err := x.Int64()
			if err != nil {
				t.Fatal(err)
			}
			return n
		case []any:
			for i := range x {
				x[i] = typed(x[i])
			}
		case map[string]any:
			for k := range x {
				x[k] = typed(x[k])
			}
		}
		return v
	}
	return typed(v)
}

func TestFingerprintMatchesFpgen(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c := loadVectors(t).Generate[0]
	sample, err := m.Generate(pyrandom.New(c.Seed), []Condition{Is("browser", "Firefox")}, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Fingerprint(sample)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join("..", "..", "testdata", "fpgen-fingerprint.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if want := pyJSON(t, gz); !reflect.DeepEqual(any(got), want) {
		t.Errorf("seed %d: the decoded fingerprint differs from fpgen's", c.Seed)
	}
}

func TestTraceMatchesFpgen(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range loadVectors(t).Trace {
		pins := make([]Entry, len(c.Pins))
		for k, p := range c.Pins {
			pins[k] = Entry{p[0], p[1]}
		}
		got, err := m.Trace(c.Target, []Condition{Is("browser", "Firefox"), Is("os", c.Os)}, pins)
		if err != nil {
			t.Errorf("%s on %s: %v", c.Target, c.Os, err)
			continue
		}
		if len(got) != len(c.Results) {
			t.Errorf("%s on %s: %d results, want %d", c.Target, c.Os, len(got), len(c.Results))
			continue
		}
		for k, r := range c.Results {
			var index string
			if err := json.Unmarshal(r[0], &index); err != nil {
				t.Fatal(err)
			}
			if p := decodeRaw(t, r[1]); got[k].Index != index || got[k].Probability != toF(t, p) {
				t.Errorf("%s on %s: result %d is %s %v, want %s %v", c.Target, c.Os, k, got[k].Index, got[k].Probability, index, p)
				break
			}
		}
	}
}

func toF(t *testing.T, v any) float64 {
	t.Helper()
	f, ok := toFloat(v)
	if !ok {
		t.Fatalf("%v is not a number", v)
	}
	return f
}

func TestBase85MatchesFpgen(t *testing.T) {
	for _, p := range loadVectors(t).Base85 {
		var s string
		if err := json.Unmarshal(p[0], &s); err != nil {
			t.Fatal(err)
		}
		want := decodeRaw(t, p[1]).(int64)
		if got, err := base85ToInt(s); err != nil || int64(got) != want {
			t.Errorf("base85ToInt(%q) = %d, %v; want %d", s, got, err, want)
		}
	}
}

func TestSumMatchesCPython(t *testing.T) {
	for _, s := range loadVectors(t).Sum {
		terms := make([]prob, len(s.Terms))
		for i, x := range s.Terms {
			terms[i].p = x
		}
		if got := pySum(terms); got != s.Total {
			t.Errorf("pySum(%v) = %v, want %v", s.Terms, got, s.Total)
		}
	}
}

func TestValuesDatIsReusedWhenGood(t *testing.T) {
	dir := t.TempDir()
	path, err := ensureValues(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ensureValues(dir); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Error("a values.dat with the pinned hash was rewritten")
	}
}

func TestValuesDatIsReplacedWhenCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "values.dat")
	if err := os.WriteFile(path, []byte("not the model"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureValues(dir); err != nil {
		t.Fatal(err)
	}
	// A second call reuses the file only when its hash is the pinned one.
	replaced, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ensureValues(dir); err != nil {
		t.Fatal(err)
	}
	again, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(replaced, again) || replaced.Size() < 1<<20 {
		t.Error("the corrupt values.dat was not replaced by the pinned one")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("%s left in the data dir", e.Name())
		}
	}
}

// Two processes unpacking values.dat at once: Windows refuses the second's
// rename over the file the first put in place and is reading, and that file
// is the pinned one, so it is used. Any other file in place still fails.
func TestValuesDatInPlaceIsUsedWhenTheRenameFails(t *testing.T) {
	dir := t.TempDir()
	path, err := ensureValues(dir)
	if err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(t.TempDir(), "values.dat")
	if err := os.Rename(path, good); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rename = os.Rename })
	refused := &os.LinkError{Op: "rename", Err: os.ErrPermission}
	for _, raced := range []bool{false, true} {
		if err := os.WriteFile(path, []byte("not the model"), 0o644); err != nil {
			t.Fatal(err)
		}
		rename = func(_, target string) error {
			if raced {
				// The other process's rename, which lands first.
				if err := os.Rename(good, target); err != nil {
					t.Fatal(err)
				}
			}
			return refused
		}
		_, err := ensureValues(dir)
		if raced && err != nil {
			t.Errorf("the pinned file in place was refused: %v", err)
		}
		if !raced && err == nil {
			t.Error("a rename that left a corrupt values.dat in place succeeded")
		}
	}
}

// The directory is the one the TypeScript launcher installs the model in
// (fpgen-js). It deletes values.dat to reinstall unless the .pinned-model
// stamp names the pinned archive beside its three members, so goapi leaves
// the same install: a TypeScript launch then finds the model in place,
// rather than downloading it and pulling values.dat from under a goapi draw.
func TestTheDataDirHoldsThePinnedInstall(t *testing.T) {
	dir := t.TempDir()
	if _, err := ensureValues(dir); err != nil {
		t.Fatal(err)
	}
	var pin struct {
		SHA256 string            `json:"sha256"`
		Files  map[string]string `json:"file_sha256"`
	}
	if err := json.Unmarshal(pinJSON, &pin); err != nil {
		t.Fatal(err)
	}
	stamp, err := os.ReadFile(filepath.Join(dir, ".pinned-model"))
	if err != nil || string(stamp) != pin.SHA256+"\n" {
		t.Errorf(".pinned-model %q (%v), want the archive's sha256", stamp, err)
	}
	for name, want := range pin.Files {
		if got, err := fileSHA256(filepath.Join(dir, name)); err != nil || got != want {
			t.Errorf("%s: sha256 %s (%v), want the pinned %s", name, got, err, want)
		}
	}
	// Windows has no group or other bits to check.
	if runtime.GOOS != "windows" {
		for _, name := range []string{"values.dat", ".pinned-model", "values.json.zst"} {
			if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != 0o644 {
				t.Errorf("%s: mode %v (%v), want 0644 as the other launchers write it", name, fi.Mode().Perm(), err)
			}
		}
	}
}
