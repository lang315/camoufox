package fpgen

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
)

//go:embed data/fingerprint-network.json.zst
var networkZst []byte

//go:embed data/values.json.zst
var valuesJSONZst []byte

//go:embed data/values.dat.zst
var valuesDatZst []byte

//go:embed data/fpgen-model.json
var pinJSON []byte

// dataEnv names the directory holding values.dat, to keep tests out of the
// user cache.
const dataEnv = "CAMOUFOX_FPGEN_DATA"

// valueRef is one entry of values.json: where a value's JSON text sits in values.dat.
type valueRef struct {
	offset int64
	length int
}

func unzstd(z []byte) ([]byte, error) {
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	return dec.DecodeAll(z, nil)
}

// loadValueRefs reads values.json in file order: a lookup index is a position in it.
func loadValueRefs() ([]valueRef, error) {
	raw, err := unzstd(valuesJSONZst)
	if err != nil {
		return nil, fmt.Errorf("fpgen: values.json: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil { // {
		return nil, fmt.Errorf("fpgen: values.json: %w", err)
	}
	var refs []valueRef
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("fpgen: values.json: %w", err)
		}
		var length int
		if err := dec.Decode(&length); err != nil {
			return nil, fmt.Errorf("fpgen: values.json: %w", err)
		}
		offset, err := strconv.ParseInt(key.(string), 16, 64)
		if err != nil {
			return nil, fmt.Errorf("fpgen: values.json: %w", err)
		}
		refs = append(refs, valueRef{offset, length})
	}
	return refs, nil
}

const b85Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz!#$%&()*+-;<=>?@^_`{|}~"

// base85ToInt is unpacker.base85_to_int: base64.b85decode, then big-endian.
func base85ToInt(s string) (int, error) {
	padding := (5 - len(s)%5) % 5
	s += strings.Repeat("~", padding)
	var out []byte
	for i := 0; i < len(s); i += 5 {
		var acc uint64
		for _, c := range []byte(s[i : i+5]) {
			d := strings.IndexByte(b85Alphabet, c)
			if d < 0 {
				return 0, fmt.Errorf("fpgen: bad base85 character %q in %q", c, s)
			}
			acc = acc*85 + uint64(d)
		}
		if acc > math.MaxUint32 {
			return 0, fmt.Errorf("fpgen: base85 overflow in %q", s)
		}
		out = append(out, byte(acc>>24), byte(acc>>16), byte(acc>>8), byte(acc))
	}
	out = out[:len(out)-padding]
	if len(out) > 8 {
		return 0, fmt.Errorf("fpgen: base85 index %q is too large", s)
	}
	var n uint64
	for _, b := range out {
		n = n<<8 | uint64(b)
	}
	return int(n), nil
}

// values is lookup_value_list: the JSON text behind each lookup index.
func (m *Model) values(indices ...string) ([]string, error) {
	f, err := os.Open(m.datPath)
	if err != nil {
		return nil, fmt.Errorf("fpgen: %w", err)
	}
	defer f.Close()
	out := make([]string, len(indices))
	for n, index := range indices {
		pos, err := base85ToInt(index)
		if err != nil {
			return nil, err
		}
		if pos < 0 || pos >= len(m.refs) {
			return nil, fmt.Errorf("fpgen: lookup index %q is outside values.json", index)
		}
		ref := m.refs[pos]
		buf := make([]byte, ref.length)
		if _, err := f.ReadAt(buf, ref.offset); err != nil {
			return nil, fmt.Errorf("fpgen: read value %q: %w", index, err)
		}
		out[n] = string(buf)
	}
	return out, nil
}

// decode is orjson.loads: integers stay int64 and fractions float64, because
// callers tell "1920" from "1920.0".
func decode(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("fpgen: decode %q: %w", text, err)
	}
	return typedNumbers(v), nil
}

func typedNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if !strings.ContainsAny(string(x), ".eE") {
			if n, err := strconv.ParseInt(string(x), 10, 64); err == nil {
				return n
			}
		}
		f, _ := strconv.ParseFloat(string(x), 64)
		return f
	case []any:
		for i := range x {
			x[i] = typedNumbers(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = typedNumbers(x[k])
		}
	}
	return v
}

// dataDir is where values.dat lives. The TypeScript launcher uses the same
// directory, so the file is shared.
func dataDir() (string, error) {
	if dir := os.Getenv(dataEnv); dir != "" {
		return dir, nil
	}
	cache, err := cachedir.User()
	if err != nil {
		return "", fmt.Errorf("fpgen: %w", err)
	}
	return filepath.Join(cache, "fpgen"), nil
}

// rename is os.Rename; a test makes it fail as Windows does.
var rename = os.Rename

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ensureValues returns the path of a values.dat in dir whose hash is the
// pinned one, writing it from the embedded copy when the file is missing or
// differs.
func ensureValues(dir string) (string, error) {
	var pin struct {
		Decompressed map[string]string `json:"decompressed_sha256"`
	}
	if err := json.Unmarshal(pinJSON, &pin); err != nil {
		return "", fmt.Errorf("fpgen: fpgen-model.json: %w", err)
	}
	want := pin.Decompressed["values.dat"]
	path := filepath.Join(dir, "values.dat")
	if got, err := fileSHA256(path); err == nil && got == want {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("fpgen: %w", err)
	}
	// Rename into place so a launcher starting beside us never reads a partial file.
	tmp, err := os.CreateTemp(dir, "values-*.tmp")
	if err != nil {
		return "", fmt.Errorf("fpgen: %w", err)
	}
	defer os.Remove(tmp.Name())
	dec, err := zstd.NewReader(bytes.NewReader(valuesDatZst))
	if err != nil {
		tmp.Close()
		return "", fmt.Errorf("fpgen: %w", err)
	}
	defer dec.Close()
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), dec)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("fpgen: write values.dat: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", fmt.Errorf("fpgen: embedded values.dat hashes to %s, the pin says %s", got, want)
	}
	if err := rename(tmp.Name(), path); err != nil {
		// Windows refuses to replace a file another process has open: one that
		// raced us here put the same file in place and is reading it.
		if got, herr := fileSHA256(path); herr == nil && got == want {
			return path, nil
		}
		return "", fmt.Errorf("fpgen: %w", err)
	}
	return path, nil
}
